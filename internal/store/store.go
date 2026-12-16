// Package store defines persistence for venues, bookings, blocks and
// allocations, with an in-memory implementation (tests, demo) and a Eurobase
// REST implementation.
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// ErrNotFound is returned when a record does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned when inserting a record whose id already exists.
var ErrConflict = errors.New("already exists")

// ErrLocked: another writer holds the lock.
var ErrLocked = errors.New("locked")

// LockRow is one generation of a named lock (see Store.Lock). Row ids are
// key + "-" + generation; the highest generation of a key is the lock.
type LockRow struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"`
	Gen       int64     `json:"gen"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Status of a booking.
type Status string

const (
	// PendingPayment: allocations are held until HoldExpires while the guest pays the deposit.
	PendingPayment Status = "pending_payment"
	// Requested: waits for staff confirmation (request-only offers).
	Requested Status = "requested"
	Confirmed Status = "confirmed"
	Cancelled Status = "cancelled"
)

// Stage: what happened at the venue (confirmed bookings) or why a booking
// was cancelled. Empty: nothing recorded.
const (
	StageNoShow   = "no_show"  // nobody came
	StageDeclined = "declined" // staff turned the request down (with Cancelled)
)

// Booking is one guest intent: one confirmation, one payment.
type Booking struct {
	ID        string           `json:"id"`
	VenueID   string           `json:"venue_id"`
	OfferID   string           `json:"offer_id"`
	Status    Status           `json:"status"`
	Channel   engine.Channel   `json:"channel"`
	Guests    int              `json:"guests"`
	Date      string           `json:"date"`
	Duration  engine.Minutes   `json:"duration"`
	Start     time.Time        `json:"start_at"`
	End       time.Time        `json:"end_at"`
	Name      string           `json:"name"`
	Email     string           `json:"email"`
	Phone     string           `json:"phone"`
	Notes     string           `json:"notes"`
	Lang      string           `json:"lang"`
	Price     int64            `json:"price"`
	Deposit   int64            `json:"deposit"`
	Lines     []engine.Line    `json:"lines"`
	Selection engine.Selection `json:"selection"`
	// Seating: the resource type the guest chose (terrace rather than
	// inside); kept when the booking moves. Empty = no preference.
	Seating string `json:"seating,omitempty"`
	// Fields: the venue's own fields (engine.Field) answered for the booking.
	Fields map[string]string `json:"fields,omitempty"`
	// RefundDue: deposit amount to pay back after a cancellation (paid out
	// through the payment provider).
	RefundDue int64 `json:"refund_due"`
	// Stage: no_show (confirmed) or declined (cancelled request).
	Stage string `json:"stage"`
	// SeriesID links the occurrences of a recurring booking.
	SeriesID string `json:"series_id"`
	// SeriesNo is the date's position in its series (0, 1, …); it stays
	// when a single date is moved.
	SeriesNo int `json:"series_no"`
	// GuestKey groups a guest's bookings (see booking.GuestKey); set from the
	// contact details when they are written.
	GuestKey    string     `json:"guest_key"`
	HoldExpires *time.Time `json:"hold_expires_at"`
	ManageToken string     `json:"manage_token"`
	PaymentID   string     `json:"payment_id"`
	CreatedAt   time.Time  `json:"created_at"`
	// PayMethod: how the guest pays the deposit; PayTransfer = by bank
	// transfer (TransferDue: by when; TransferReminded: reminder sent).
	PayMethod        string     `json:"pay_method,omitempty"`
	TransferDue      *time.Time `json:"transfer_due_at,omitempty"`
	TransferReminded *time.Time `json:"transfer_reminded_at,omitempty"`
	// Source: "centralplanner" for a booking imported from there (no
	// reminder emails; set once, never updated).
	Source string `json:"source,omitempty"`
}

// PayTransfer: the deposit comes by bank transfer.
const PayTransfer = "transfer"

// Block is a non-guest occupation (private event, maintenance).
type Block struct {
	ID          string    `json:"id"`
	VenueID     string    `json:"venue_id"`
	ResourceIDs []string  `json:"resource_ids"`
	Start       time.Time `json:"start_at"`
	End         time.Time `json:"end_at"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"created_at"`
}

// Allocation is a stored claim on a resource by a booking or a block.
type Allocation struct {
	ID         string     `json:"id"`
	VenueID    string     `json:"venue_id"`
	BookingID  string     `json:"booking_id"`
	BlockID    string     `json:"block_id"`
	ResourceID string     `json:"resource_id"`
	Start      time.Time  `json:"start_at"`
	End        time.Time  `json:"end_at"`
	Units      int        `json:"units"`
	ExpiresAt  *time.Time `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Active reports whether the allocation occupies its resource at now.
func (a Allocation) Active(now time.Time) bool {
	return a.ExpiresAt == nil || a.ExpiresAt.After(now)
}

// Engine converts to the engine's allocation type.
func (a Allocation) Engine() engine.Allocation {
	return engine.Allocation{ResourceID: a.ResourceID, Start: a.Start, End: a.End, Units: a.Units}
}

// Store persists everything for all venues.
type Store interface {
	GetVenue(ctx context.Context, id string) (engine.Venue, error)
	PutVenue(ctx context.Context, v engine.Venue) error

	// Allocations overlapping [from, to) for a venue, including expired holds.
	Allocations(ctx context.Context, venueID string, from, to time.Time) ([]Allocation, error)
	InsertAllocations(ctx context.Context, as []Allocation) error
	// DeleteBookingAllocations removes all allocations of a booking.
	DeleteBookingAllocations(ctx context.Context, bookingID string) error
	// DeleteAllocations removes allocations by id.
	DeleteAllocations(ctx context.Context, ids []string) error
	// DeleteBlockAllocations removes all allocations of a block.
	DeleteBlockAllocations(ctx context.Context, blockID string) error
	// ReassignAllocations moves allocations written under a temporary owner
	// id to a booking and sets their expiry (nil = permanent).
	ReassignAllocations(ctx context.Context, fromOwner, toBooking string, expires *time.Time) error
	// ClearExpiry makes a booking's held allocations permanent.
	ClearExpiry(ctx context.Context, bookingID string) error

	InsertBooking(ctx context.Context, b Booking) error
	GetBooking(ctx context.Context, id string) (Booking, error)
	// UpdateBooking writes the booking's mutable fields, or only the named
	// ones (JSON names, see BookingFields) so that concurrent writers on other
	// instances don't overwrite each other's changes.
	UpdateBooking(ctx context.Context, b Booking, fields ...string) error
	// Bookings starting in [from, to).
	Bookings(ctx context.Context, venueID string, from, to time.Time) ([]Booking, error)
	// BookingsCreated lists every venue's bookings made in [from, to)
	// (created_at; the platform's figures), oldest first.
	BookingsCreated(ctx context.Context, from, to time.Time) ([]Booking, error)
	// GuestBookings lists every booking of a guest (any date, any status).
	GuestBookings(ctx context.Context, venueID, guestKey string) ([]Booking, error)
	// BookingsByIDPrefix: a venue's bookings whose id starts with prefix
	// (4–24 lowercase letters and digits; anything else matches nothing),
	// any status, by id. Booking references are the start of the id.
	BookingsByIDPrefix(ctx context.Context, venueID, prefix string) ([]Booking, error)
	// SeriesBookings lists all occurrences of a recurring booking.
	SeriesBookings(ctx context.Context, venueID, seriesID string) ([]Booking, error)

	InsertBlock(ctx context.Context, b Block) error
	GetBlock(ctx context.Context, id string) (Block, error)
	DeleteBlock(ctx context.Context, id string) error
	Blocks(ctx context.Context, venueID string, from, to time.Time) ([]Block, error)

	// Guest notes: staff notes about a guest (by guest key, see
	// booking.GuestKey). GetGuestNote returns ErrNotFound if there is none.
	GetGuestNote(ctx context.Context, venueID, key string) (GuestNote, error)
	PutGuestNote(ctx context.Context, n GuestNote) error
	DeleteGuestNote(ctx context.Context, venueID, key string) error

	// Files: object storage (attachments, backups). Keys are paths like
	// "attachments/<venue>/<booking>/<id>"; GetFile answers ErrNotFound for a
	// missing key, DeleteFile ignores one.
	PutFile(ctx context.Context, key, contentType string, data []byte) error
	GetFile(ctx context.Context, key string) ([]byte, string, error)
	DeleteFile(ctx context.Context, key string) error
	ListFiles(ctx context.Context, prefix string) ([]FileInfo, error)

	// Attachments: files staff attach to a booking (metadata; the bytes are
	// a file under FileKey).
	InsertAttachment(ctx context.Context, a Attachment) error
	Attachments(ctx context.Context, venueID, bookingID string) ([]Attachment, error)
	GetAttachment(ctx context.Context, id string) (Attachment, error)
	DeleteAttachment(ctx context.Context, id string) error

	// Backups: everything of a venue, and wiping it before a restore.
	VenueIDs(ctx context.Context) ([]string, error)
	GuestNotes(ctx context.Context, venueID string) ([]GuestNote, error)
	VenueAttachments(ctx context.Context, venueID string) ([]Attachment, error)
	// DeleteVenueData removes the venue's bookings, blocks, allocations,
	// guest notes and attachment metadata (not the config, not files).
	DeleteVenueData(ctx context.Context, venueID string) error
	// DeleteVenue removes all of a venue: its data, team, plan and config
	// (not files).
	DeleteVenue(ctx context.Context, venueID string) error

	// Lock takes a named lock shared by all instances until ttl passes or
	// Unlock is called with the same token; ErrLocked if someone holds it.
	Lock(ctx context.Context, key, token string, ttl time.Duration) error
	Unlock(ctx context.Context, key, token string) error
	// Locked reports whether someone currently holds the lock.
	Locked(ctx context.Context, key string) (bool, error)
	// Memberships: PutMembership creates or replaces one.
	PutMembership(ctx context.Context, m Membership) error
	DeleteMembership(ctx context.Context, venueID, userID string) error
	VenueMembers(ctx context.Context, venueID string) ([]Membership, error)
	UserMemberships(ctx context.Context, userID string) ([]Membership, error)
	// Invites for people without an account yet: PutInvite creates or
	// replaces one (one per venue and address).
	PutInvite(ctx context.Context, i Invite) error
	DeleteInvite(ctx context.Context, venueID, id string) error
	VenueInvites(ctx context.Context, venueID string) ([]Invite, error)
	EmailInvites(ctx context.Context, email string) ([]Invite, error)
	// PutPushSub stores (or replaces) a device's push subscription for a
	// venue; PushSubs lists a venue's; DeletePushSub removes one.
	PutPushSub(ctx context.Context, p PushSub) error
	PushSubs(ctx context.Context, venueID string) ([]PushSub, error)
	DeletePushSub(ctx context.Context, id string) error
	// InsertAudit records who did what on a booking; BookingAudit lists a
	// booking's entries, oldest first. Kept through restores, deleted with
	// the venue.
	InsertAudit(ctx context.Context, e AuditEntry) error
	BookingAudit(ctx context.Context, venueID, bookingID string) ([]AuditEntry, error)
	// PutErasure records a deletion (again: its time is moved to the later
	// one); Erasures lists a venue's.
	PutErasure(ctx context.Context, e Erasure) error
	Erasures(ctx context.Context, venueID string) ([]Erasure, error)
	// PutOptOut records a newsletter withdrawal (again: its time moves to
	// the later one); OptOuts lists a venue's. Kept outside backups and
	// when a venue's data is wiped, like erasures.
	PutOptOut(ctx context.Context, o OptOut) error
	OptOuts(ctx context.Context, venueID string) ([]OptOut, error)
	// API keys for integrators: InsertAPIKey (ErrConflict for an existing
	// id), GetAPIKey by id (the secret's hash), a venue's keys, and
	// UpdateAPIKey of the named fields (revoked_at, last_used_at).
	InsertAPIKey(ctx context.Context, k APIKey) error
	GetAPIKey(ctx context.Context, id string) (APIKey, error)
	APIKeys(ctx context.Context, venueID string) ([]APIKey, error)
	UpdateAPIKey(ctx context.Context, k APIKey, fields ...string) error

	// The marketing site's waiting list: InsertWaitlist (ErrConflict for an
	// existing id), GetWaitlist by id (hash of the email) or by the hash of
	// its confirmation token (current or previous), UpdateWaitlist of the named fields
	// (token_hash, prev_token_hash, token_sent_at, sends, sends_since,
	// confirmed_at, lang, kind), DeleteWaitlist,
	// and all entries (for the purge and the platform's list).
	InsertWaitlist(ctx context.Context, e WaitlistEntry) error
	GetWaitlist(ctx context.Context, id string) (WaitlistEntry, error)
	WaitlistByToken(ctx context.Context, tokenHash string) (WaitlistEntry, error)
	UpdateWaitlist(ctx context.Context, e WaitlistEntry, fields ...string) error
	DeleteWaitlist(ctx context.Context, id string) error
	WaitlistEntries(ctx context.Context) ([]WaitlistEntry, error)

	// Questions people trying the app send with "Ask us!" (newest first).
	InsertQuestion(ctx context.Context, q Question) error
	Questions(ctx context.Context) ([]Question, error)
	UpdateQuestion(ctx context.Context, q Question, fields ...string) error
	DeleteQuestion(ctx context.Context, id string) error

	// One-time keys (the robot check's used answers), shared by all
	// instances: ClaimOnce reports false when key is already claimed;
	// PurgeClaims deletes those that expired before now.
	ClaimOnce(ctx context.Context, key string, until time.Time) (bool, error)
	PurgeClaims(ctx context.Context, now time.Time) (int, error)

	// Emails: the delivery log (kept when a venue's data is wiped).
	// InsertEmail answers ErrConflict for an existing id, which makes
	// deterministic ids (e.g. one reminder per booking and start) a
	// guard against sending twice.
	InsertEmail(ctx context.Context, e Email) error
	UpdateEmail(ctx context.Context, e Email) error
	// BookingEmails lists a booking's emails, oldest first.
	BookingEmails(ctx context.Context, venueID, bookingID string) ([]Email, error)
	// OpenEmails lists a venue's pending and failed emails.
	OpenEmails(ctx context.Context, venueID string) ([]Email, error)
	// CountEmails counts a venue's emails recorded since a time (send caps).
	CountEmails(ctx context.Context, venueID string, since time.Time) (int, error)

	// Webhooks: the venue's endpoints (kept when a venue's data is wiped,
	// left out of backups: they hold secrets). PutWebhook inserts or
	// replaces by id.
	Webhooks(ctx context.Context, venueID string) ([]Webhook, error)
	PutWebhook(ctx context.Context, w Webhook) error
	DeleteWebhook(ctx context.Context, venueID, id string) error
	// Webhook deliveries: the log, like emails. InsertDelivery answers
	// ErrConflict for an existing id.
	InsertDelivery(ctx context.Context, d Delivery) error
	UpdateDelivery(ctx context.Context, d Delivery) error
	// OpenDeliveries: a venue's pending and failed deliveries, oldest first.
	OpenDeliveries(ctx context.Context, venueID string) ([]Delivery, error)
	// WebhookDeliveries: one endpoint's deliveries, newest first.
	WebhookDeliveries(ctx context.Context, venueID, webhookID string) ([]Delivery, error)
	// DeleteDeliveries removes a venue's deliveries created before a time.
	DeleteDeliveries(ctx context.Context, venueID string, before time.Time) error

	// Mollie Connect: a venue's connected Mollie account (tokens kept
	// encrypted by the caller). GetMollieLink answers ErrNotFound when
	// none is connected.
	GetMollieLink(ctx context.Context, venueID string) (MollieLink, error)
	PutMollieLink(ctx context.Context, l MollieLink) error
	DeleteMollieLink(ctx context.Context, venueID string) error

	// Plans: GetPlan answers ErrNotFound for a venue without one.
	GetPlan(ctx context.Context, venueID string) (Plan, error)
	PutPlan(ctx context.Context, p Plan) error
	Plans(ctx context.Context) ([]Plan, error)

	// Billing payments: the venues' payments to the platform (Mollie), kept
	// for accounting even after a venue is deleted. PutBillingPayment
	// creates or replaces one; GetBillingPayment answers ErrNotFound.
	PutBillingPayment(ctx context.Context, p BillingPayment) error
	GetBillingPayment(ctx context.Context, id string) (BillingPayment, error)
	VenueBillingPayments(ctx context.Context, venueID string) ([]BillingPayment, error)

	// Invoices: one register, numbered without gaps. InsertInvoice answers
	// ErrConflict when the number is taken (take the next one);
	// LastInvoiceNumber is 0 without any.
	InsertInvoice(ctx context.Context, inv Invoice) error
	UpdateInvoice(ctx context.Context, inv Invoice) error // the status only
	// MarkInvoiceMailed sets mailed_at and/or copied_at (the non-nil ones)
	// and nothing else.
	MarkInvoiceMailed(ctx context.Context, id string, mailed, copied *time.Time) error
	LastInvoiceNumber(ctx context.Context) (int64, error)
	InvoiceByPayment(ctx context.Context, paymentID string) (Invoice, error)
	VenueInvoices(ctx context.Context, venueID string) ([]Invoice, error)

	// Inbox: conversations between the platform and a venue's admins
	// (VenueID "" for announcements to every venue). PutThread inserts or
	// replaces; Threads(venueID) lists a venue's (or, with "", the
	// announcements), AllThreads every one; newest first.
	PutThread(ctx context.Context, t Thread) error
	GetThread(ctx context.Context, id string) (Thread, error)
	Threads(ctx context.Context, venueID string) ([]Thread, error)
	AllThreads(ctx context.Context) ([]Thread, error)
	InsertThreadMessage(ctx context.Context, m ThreadMessage) error
	// ThreadMessages lists a thread's messages, oldest first.
	ThreadMessages(ctx context.Context, threadID string) ([]ThreadMessage, error)
	// Read marks: when a party (a venue id, or PlatformParty) last read a
	// thread. ThreadReads: the party's marks by thread id.
	PutThreadRead(ctx context.Context, r ThreadRead) error
	ThreadReads(ctx context.Context, party string) (map[string]time.Time, error)

	// Access log: a superuser opening a venue they don't belong to says
	// why; the venue's admins see the log. VenueAccessLog: newest first.
	InsertAccessLog(ctx context.Context, e AccessLogEntry) error
	VenueAccessLog(ctx context.Context, venueID string) ([]AccessLogEntry, error)

	// Settings: platform-wide JSON values by key (e.g. the platform's email
	// texts); GetSetting answers ErrNotFound for a missing key.
	GetSetting(ctx context.Context, key string) ([]byte, error)
	PutSetting(ctx context.Context, key string, value []byte) error
	// Leases are shared, many at a time: PutLease registers one under a
	// scope until ttl or DeleteLease; Leases counts the unexpired ones.
	PutLease(ctx context.Context, scope, id string, ttl time.Duration) error
	DeleteLease(ctx context.Context, id string) error
	Leases(ctx context.Context, scope string) (int, error)
}

// Groups of booking fields for partial updates.
var (
	StatusFields   = []string{"status", "hold_expires_at", "payment_id", "refund_due", "stage"}
	TransferFields = []string{"pay_method", "transfer_due_at", "transfer_reminded_at"}
	ScheduleFields = []string{"date", "start_at", "end_at", "duration", "guests", "price", "lines", "selection"}
)

// BookingFields returns the mutable fields of b by JSON name, limited to
// only when given.
func BookingFields(b Booking, only ...string) (map[string]any, error) {
	all := map[string]any{
		"status": b.Status, "hold_expires_at": b.HoldExpires, "payment_id": b.PaymentID,
		"name": b.Name, "email": b.Email, "phone": b.Phone, "notes": b.Notes,
		"date": b.Date, "start_at": b.Start, "end_at": b.End, "duration": b.Duration, "guests": b.Guests,
		"price": b.Price, "deposit": b.Deposit, "lines": b.Lines, "selection": b.Selection, "fields": b.Fields,
		"refund_due": b.RefundDue, "stage": b.Stage, "series_id": b.SeriesID, "guest_key": b.GuestKey, "manage_token": b.ManageToken,
		"pay_method": b.PayMethod, "transfer_due_at": b.TransferDue, "transfer_reminded_at": b.TransferReminded,
	}
	if len(only) == 0 {
		return all, nil
	}
	out := make(map[string]any, len(only))
	for _, f := range only {
		v, ok := all[f]
		if !ok {
			return nil, fmt.Errorf("store: unknown booking field %q", f)
		}
		out[f] = v
	}
	return out, nil
}

// GuestNote is what staff keep about one guest of a venue: a note and the
// guest record (salutation, company, address …). A row with MergedInto
// only says that this guest was merged into another one: bookings that
// would get this key go to that guest instead.
type GuestNote struct {
	ID         string        `json:"id"` // venue id + "-" + guest key
	VenueID    string        `json:"venue_id"`
	Key        string        `json:"guest_key"`
	Note       string        `json:"note"`
	Profile    *GuestProfile `json:"profile,omitempty"`
	MergedInto string        `json:"merged_into,omitempty"`
	UpdatedAt  time.Time     `json:"updated_at"`
}

// GuestProfile: the guest's details staff keep beyond what bookings carry.
// Email and phone are for guests created by hand (bookings carry their own).
type GuestProfile struct {
	Manual     bool   `json:"manual,omitempty"`     // created by staff, not from a booking
	Salutation string `json:"salutation,omitempty"` // mr, ms, mx
	Name       string `json:"name,omitempty"`       // overrides the name from bookings
	Company    string `json:"company,omitempty"`
	Street     string `json:"street,omitempty"`
	Zip        string `json:"zip,omitempty"`
	City       string `json:"city,omitempty"`
	Country    string `json:"country,omitempty"`
	Email      string `json:"email,omitempty"`
	Phone      string `json:"phone,omitempty"`
	Phone2     string `json:"phone2,omitempty"`
	// Tags: staff's labels for the guest (VIP, regular, company …).
	Tags []string `json:"tags,omitempty"`
	// Fields: the venue's own guest fields (engine.Field).
	Fields map[string]string `json:"fields,omitempty"`
	// Newsletter: the guest's newsletter consent (set by the guest only:
	// asked in the widget, confirmed by email; staff can only withdraw it).
	Newsletter *Consent `json:"newsletter,omitempty"`
}

// Clone: a copy that shares nothing with p.
func (p *GuestProfile) Clone() GuestProfile {
	c := *p
	c.Tags = append([]string(nil), p.Tags...)
	if p.Fields != nil {
		c.Fields = make(map[string]string, len(p.Fields))
		for k, v := range p.Fields {
			c.Fields[k] = v
		}
	}
	if p.Newsletter != nil {
		n := *p.Newsletter
		c.Newsletter = &n
	}
	return c
}

// NewsletterConsent: the record's consent, or nil.
func (p *GuestProfile) NewsletterConsent() *Consent {
	if p == nil {
		return nil
	}
	return p.Newsletter
}

// Consent states of a newsletter consent.
const (
	ConsentPending      = "pending"      // asked online, not confirmed yet
	ConsentConfirmed    = "confirmed"    // confirmed by the link in the email
	ConsentUnsubscribed = "unsubscribed" // withdrawn by the guest or staff
)

// Consent records a guest's newsletter consent and its proof: when it was
// asked, with which text, and when it was confirmed.
type Consent struct {
	Status string `json:"status"`
	Email  string `json:"email"`
	Name   string `json:"name,omitempty"` // as given with the booking
	// BookingID: the online booking it was asked with; its email holds
	// the confirmation link.
	BookingID string `json:"bookingId"`
	Lang      string `json:"lang,omitempty"`
	Text      string `json:"text"` // the consent text the guest ticked
	// Source: "centralplanner" for a consent taken over from a
	// CentralPlanner export (the venue confirmed it there; Text says so
	// and the proof covers Text); empty for one given here.
	Source string `json:"source,omitempty"`
	// Nonce: with the server's newsletter key it gives the link's secret
	// (booking.Service.NewsletterToken); useless without that key.
	Nonce string `json:"nonce,omitempty"`
	// Proof: a MAC over the confirmation (booking.Service.ConsentValid).
	Proof          string     `json:"proof,omitempty"`
	AskedAt        time.Time  `json:"askedAt"`
	ConfirmedAt    *time.Time `json:"confirmedAt,omitempty"`
	UnsubscribedAt *time.Time `json:"unsubscribedAt,omitempty"`
}

// Empty: nothing recorded.
func (p *GuestProfile) Empty() bool {
	if p == nil {
		return true
	}
	return len(p.Tags) == 0 && len(p.Fields) == 0 && p.Newsletter == nil && !p.Manual && p.Salutation == "" && p.Name == "" && p.Company == "" && p.Street == "" &&
		p.Zip == "" && p.City == "" && p.Country == "" && p.Email == "" && p.Phone == "" && p.Phone2 == ""
}

func GuestNoteID(venueID, key string) string { return venueID + "-" + key }

// MembershipID can't collide across venues (venue ids may contain "-").
func MembershipID(venueID, userID string) string {
	h := sha256.Sum256([]byte(venueID + "\x00" + userID))
	return "m" + hex.EncodeToString(h[:16])
}

// Membership gives a signed-in user (Eurobase Auth) a role at a venue.
type Membership struct {
	ID        string    `json:"id"` // MembershipID
	VenueID   string    `json:"venue_id"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"` // view, book or admin (see NormRole)
	CreatedAt time.Time `json:"created_at"`
}

// Invite lets someone join a venue's team once they have an account with
// this address (accepted when they first sign in).
type Invite struct {
	ID        string    `json:"id"` // InviteID
	VenueID   string    `json:"venue_id"`
	Email     string    `json:"email"`     // lower case
	EmailKey  string    `json:"email_key"` // InviteEmailKey (filterable)
	Role      string    `json:"role"`
	InvitedBy string    `json:"invited_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// InviteEmailKey: a hash of the address to look invites up by.
func InviteEmailKey(email string) string {
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(h[:16])
}

// InviteID: one invite per venue and address.
func InviteID(venueID, email string) string {
	h := sha256.Sum256([]byte(venueID + "\x00" + strings.ToLower(strings.TrimSpace(email))))
	return "i" + hex.EncodeToString(h[:16])
}

// Erasure records that a guest's personal data was deleted (GDPR), so a
// restore of an older backup can delete it again. It holds only the
// guest key (a hash), never contact details. Kept outside backups and
// never wiped with the venue's data.
type Erasure struct {
	ID        string    `json:"id"` // venue id + "-" + guest key
	VenueID   string    `json:"venue_id"`
	Key       string    `json:"guest_key"`
	CreatedAt time.Time `json:"created_at"`
}

// OptOut records that an email address withdrew its newsletter consent at
// a venue, so a restore of an older backup can't bring the subscription
// back. It holds only a keyed hash of the address (booking.Service.optOutHash).
type OptOut struct {
	ID        string    `json:"id"` // venue id + "-" + email hash
	VenueID   string    `json:"venue_id"`
	EmailHash string    `json:"email_hash"`
	CreatedAt time.Time `json:"created_at"`
}

// Email statuses.
const (
	EmailPending = "pending" // recorded, not sent yet (or the sender crashed)
	EmailSent    = "sent"
	EmailFailed  = "failed"  // retried by the emails job until MaxEmailAttempts
	EmailGaveUp  = "gave_up" // not sent and not retried any more
)

// MaxEmailAttempts: sends tried before an email is given up.
const MaxEmailAttempts = 5

// Email is the delivery log of one email about a booking. It holds no
// contact details (the address is the booking's, or the venue's staff
// addresses) so erasing a guest needs no change here.
type Email struct {
	ID        string `json:"id"`
	VenueID   string `json:"venue_id"`
	BookingID string `json:"booking_id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts"`
	// Error: the last failure, without addresses.
	Error      string     `json:"error"`
	ProviderID string     `json:"provider_id"`
	CreatedAt  time.Time  `json:"created_at"`
	SentAt     *time.Time `json:"sent_at"`
}

// Webhook is an endpoint a venue's bookings are reported to.
type Webhook struct {
	ID      string `json:"id"`
	VenueID string `json:"venue_id"`
	URL     string `json:"url"`
	// Events: the booking events it gets (webhook.Events).
	Events      []string `json:"events"`
	Description string   `json:"description"`
	// Secret signs the deliveries ("whsec_" + base64); shown once.
	Secret    string    `json:"secret"`
	Disabled  bool      `json:"disabled"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Delivery is the log of one event sent to one webhook. It holds no
// booking data (the payload is built from the booking when sent), so
// erasing a guest needs no change here.
type Delivery struct {
	ID        string `json:"id"` // the event id the receiver sees
	VenueID   string `json:"venue_id"`
	WebhookID string `json:"webhook_id"`
	Event     string `json:"event"`
	BookingID string `json:"booking_id"`
	Status    string `json:"status"` // EmailPending, EmailSent, EmailFailed, EmailGaveUp
	Attempts  int    `json:"attempts"`
	// Code: the receiver's last HTTP status (0: no answer).
	Code      int        `json:"code"`
	Error     string     `json:"error"`
	CreatedAt time.Time  `json:"created_at"`
	TriedAt   *time.Time `json:"tried_at"`
	SentAt    *time.Time `json:"sent_at"`
}

// Plans of a venue account.
const (
	PlanTrial = "trial" // a test period: everything but emails to guests and teams
	PlanPaid  = "paid"
)

// Plan is a venue's account plan: a trial, or paid (by Mollie
// subscription, or set by the platform without one). A venue without one
// is on trial.
type Plan struct {
	ID        string     `json:"id"` // the venue id
	Plan      string     `json:"plan"`
	TrialEnds *time.Time `json:"trial_ends"`
	UpdatedAt time.Time  `json:"updated_at"`
	// Tier of a paid plan: basic or pro.
	Tier string `json:"tier,omitempty"`
	// PaidUntil: the end of the period paid for (the next charge).
	PaidUntil *time.Time `json:"paid_until,omitempty"`
	// PastDueSince: a charge failed (or was charged back) and isn't paid
	// yet; the venue is locked GraceDays later.
	PastDueSince *time.Time `json:"past_due_since,omitempty"`
	// CanceledAt: the owner cancelled; the plan ends at PaidUntil.
	CanceledAt *time.Time `json:"canceled_at,omitempty"`
	// Mollie: the customer, the subscription and the mandate it charges.
	MollieCustomer     string `json:"mollie_customer,omitempty"`
	MollieSubscription string `json:"mollie_subscription,omitempty"`
	MollieMandate      string `json:"mollie_mandate,omitempty"`
	// VATID: the venue's VAT number (invoices; an EU business outside
	// Estonia pays no VAT, reverse charge).
	VATID string `json:"vat_id,omitempty"`
	// Country: where the venue's business is (ISO code; VAT).
	Country string `json:"country,omitempty"`
	// Who invoices are made out to: the company (optional), the person,
	// and the address (asked before the first payment).
	BillingCompany string `json:"billing_company,omitempty"`
	BillingName    string `json:"billing_name,omitempty"`
	BillingStreet  string `json:"billing_street,omitempty"`
	BillingZip     string `json:"billing_zip,omitempty"`
	BillingCity    string `json:"billing_city,omitempty"`
	// The data processing agreement the venue accepted: its version, when
	// and by whom (an admin's email).
	DPAVersion    string     `json:"dpa_version,omitempty"`
	DPAAcceptedAt *time.Time `json:"dpa_accepted_at,omitempty"`
	DPAAcceptedBy string     `json:"dpa_accepted_by,omitempty"`
}

// BillingPayment is a payment of a venue to the platform: the first one of
// a subscription, a monthly charge, settling an overdue one, or setting up
// a new payment method (amount 0).
type BillingPayment struct {
	ID      string `json:"id"` // Mollie's payment id (tr_…)
	VenueID string `json:"venue_id"`
	// Purpose: checkout, recurring, pay_now, method.
	Purpose  string `json:"purpose"`
	Tier     string `json:"tier"`
	Amount   int    `json:"amount"` // cents
	Currency string `json:"currency"`
	// Status: open, paid, failed (also canceled/expired), charged_back,
	// refunded.
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	PaidAt    *time.Time `json:"paid_at,omitempty"`
	// The month it pays for (paid ones).
	PeriodStart *time.Time `json:"period_start,omitempty"`
	PeriodEnd   *time.Time `json:"period_end,omitempty"`
	// Payer: the venue and the address the invoice goes to.
	VenueName  string `json:"venue_name"`
	PayerEmail string `json:"payer_email"`
	// The amount's split (Amount is the gross charged): net, VAT, the rate
	// in basis points, reverse charge.
	Net           int  `json:"net"`
	VAT           int  `json:"vat"`
	VATRate       int  `json:"vat_rate"`
	ReverseCharge bool `json:"reverse_charge"`
	// As charged (the invoice is built from these, not from the plan's
	// details later): the buyer's VAT number, our VAT number ("" while
	// not registered), the invoice's tax note.
	BuyerVATID  string `json:"buyer_vat_id"`
	SellerVATID string `json:"seller_vat_id"`
	TaxNote     string `json:"tax_note"`
}

// Invoice is an invoice for a billing payment. The register outlives the
// venue (accounting), and an invoice never changes but its status.
type Invoice struct {
	// ID: the number, zero-padded (the key keeps numbers unique).
	ID        string `json:"id"`
	Number    int64  `json:"number"`
	PaymentID string `json:"payment_id"`
	VenueID   string `json:"venue_id"`
	BuyerName string `json:"buyer_name"`
	// BuyerContact: the person, when the invoice is made out to a company.
	BuyerContact string    `json:"buyer_contact,omitempty"`
	BuyerEmail   string    `json:"buyer_email"`
	BuyerStreet  string    `json:"buyer_street"`
	BuyerCity    string    `json:"buyer_city"` // zip and city
	BuyerCountry string    `json:"buyer_country"`
	Description  string    `json:"description"`
	PeriodFrom   time.Time `json:"period_from"`
	PeriodTo     time.Time `json:"period_to"`
	Amount       int       `json:"amount"` // cents
	Currency     string    `json:"currency"`
	IssuedAt     time.Time `json:"issued_at"`
	PaidAt       time.Time `json:"paid_at"`
	// Status: paid, charged_back, refunded (our records; the issued
	// document doesn't change).
	Status   string     `json:"status"`
	MailedAt *time.Time `json:"mailed_at,omitempty"`
	// As issued: the product on top, the seller's lines, the tax note (a
	// later change of the company's details doesn't change old invoices).
	Product string `json:"product"`
	Seller  string `json:"seller"` // lines, newline separated
	TaxNote string `json:"tax_note"`
	// CopiedAt: the accounting copy (with the PDF) went out.
	CopiedAt *time.Time `json:"copied_at,omitempty"`
	// VAT: Amount is the gross; net and VAT, the rate in basis points,
	// reverse charge, both VAT numbers ("" when none). Invoices issued
	// before these were kept have Net 0: the amount is the net, no VAT.
	Net           int    `json:"net"`
	VAT           int    `json:"vat"`
	VATRate       int    `json:"vat_rate"`
	ReverseCharge bool   `json:"reverse_charge"`
	BuyerVATID    string `json:"buyer_vat_id"`
	SellerVATID   string `json:"seller_vat_id"`
}

// InvoiceID: the key of invoice number n.
func InvoiceID(n int64) string { return fmt.Sprintf("%012d", n) }

// FileInfo describes a stored file.
type FileInfo struct {
	Key      string    `json:"key"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"last_modified"`
}

// Attachment is a file attached to a booking.
type Attachment struct {
	ID          string    `json:"id"`
	VenueID     string    `json:"venue_id"`
	BookingID   string    `json:"booking_id"`
	Name        string    `json:"name"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	FileKey     string    `json:"file_key"`
	CreatedAt   time.Time `json:"created_at"`
}

// AllTime is the range for "every row" queries (backups, wiping).
var (
	AllFrom = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	AllTo   = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
)

// WaitlistEntry is someone on the marketing site's waiting list (double
// opt-in: it counts once ConfirmedAt is set). The id is the hex SHA-256 of
// the lower-cased email, so one address has one entry.
type WaitlistEntry struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	Lang      string  `json:"lang"`
	Kind      string  `json:"kind"`   // kind of venue they run (bowling, …), may be ""
	Source    string  `json:"source"` // the page they signed up on
	Consent   string  `json:"consent"`
	TokenHash *string `json:"token_hash"`
	// PrevTokenHash: the link sent before the latest one keeps working
	// until it expires (a resend must not break the first email's link).
	PrevTokenHash *string    `json:"prev_token_hash"`
	TokenSentAt   *time.Time `json:"token_sent_at"`
	// Sends and SendsSince: confirmation emails in the current 24 hours
	// (at most 3 per address and day).
	Sends       int        `json:"sends"`
	SendsSince  *time.Time `json:"sends_since"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	// DemoHash: the hash of the password for trying the app (sent after
	// confirming); DemoPrevHash: the one sent before it, which keeps
	// working (so signing up again with someone's address doesn't lock
	// them out); DemoVenue: the copy of the demo venue of the session
	// signed in now, if any.
	DemoHash     *string `json:"demo_hash"`
	DemoPrevHash *string `json:"demo_prev_hash"`
	DemoVenue    *string `json:"demo_venue"`
}

// APIKey lets an integrator's system use a venue's admin API. Only the
// SHA-256 of the secret is stored (as the id); the secret is shown once.
type APIKey struct {
	ID         string     `json:"id"` // hex SHA-256 of the secret
	VenueID    string     `json:"venue_id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"` // the secret's first characters, to tell keys apart
	Scope      string     `json:"scope"`  // view, book or admin, like a member
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// sortWaitlist: oldest first, then by id.
func sortWaitlist(es []WaitlistEntry) {
	sort.Slice(es, func(i, j int) bool {
		if !es[i].CreatedAt.Equal(es[j].CreatedAt) {
			return es[i].CreatedAt.Before(es[j].CreatedAt)
		}
		return es[i].ID < es[j].ID
	})
}

// EmailImageKey: where a venue's email image (logo or banner) is stored.
func EmailImageKey(venue, name string) string { return "email-images/" + venue + "/" + name }

// SandboxPrefix starts the ids of the demo copies that people trying the
// app get for one session (see booking.CreateSandbox).
const SandboxPrefix = "sbx-"

// IsSandbox reports whether a venue is such a copy: not a customer, no
// backups, not in platform lists, deleted when the session ends.
func IsSandbox(venueID string) bool { return strings.HasPrefix(venueID, SandboxPrefix) }

// Question: a message to the platform from someone trying the app.
type Question struct {
	ID         string     `json:"id"`
	Email      string     `json:"email"`
	Message    string     `json:"message"`
	Page       string     `json:"page"` // where in the app they were
	Lang       string     `json:"lang"`
	CreatedAt  time.Time  `json:"created_at"`
	AnsweredAt *time.Time `json:"answered_at"`
}

// AuditEntry: one thing someone did to a booking. Actor is the person's
// email, "API key …", "guest" or "system"; Detail describes the booking
// after the change (times, guests, no guest data).
type AuditEntry struct {
	ID        string    `json:"id"`
	VenueID   string    `json:"venue_id"`
	BookingID string    `json:"booking_id"`
	At        time.Time `json:"at"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	Detail    string    `json:"detail"`
}

// PushSub: one device of a team member that gets push notifications for a
// venue's new online bookings. ID: PushSubID(venue, endpoint).
type PushSub struct {
	ID        string    `json:"id"`
	VenueID   string    `json:"venue_id"`
	UserID    string    `json:"member_id"`
	Endpoint  string    `json:"endpoint"`
	P256dh    string    `json:"p256dh"`
	Auth      string    `json:"auth"`
	Lang      string    `json:"lang"`
	CreatedAt time.Time `json:"created_at"`
}

// PushSubID: one subscription per venue and device (endpoint).
func PushSubID(venueID, endpoint string) string {
	sum := sha256.Sum256([]byte(venueID + "\x00" + endpoint))
	return hex.EncodeToString(sum[:16])
}

// Thread: a conversation between the platform and a venue's admins, or an
// announcement (VenueID "", Announcement) every venue sees.
type Thread struct {
	ID           string `json:"id"`
	VenueID      string `json:"venue_id"`
	Subject      string `json:"subject"`
	Announcement bool   `json:"announcement"`
	// Status: open (waits for the platform), waiting (for the venue),
	// closed.
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	CreatedBy string    `json:"created_by"` // an email
	UpdatedAt time.Time `json:"updated_at"` // the last message
	// LastFrom: who wrote the last message the venue sees (venue | platform).
	LastFrom string `json:"last_from"`
}

// Thread statuses.
const (
	ThreadOpen    = "open"
	ThreadWaiting = "waiting"
	ThreadClosed  = "closed"
)

// ThreadMessage: one message; Internal ones are notes only superusers see.
type ThreadMessage struct {
	ID        string    `json:"id"`
	ThreadID  string    `json:"thread_id"`
	VenueID   string    `json:"venue_id"`
	From      string    `json:"from_side"` // venue | platform
	Author    string    `json:"author"`    // an email
	Body      string    `json:"body"`
	Internal  bool      `json:"internal"`
	CreatedAt time.Time `json:"created_at"`
}

// ThreadRead: when a party last read a thread.
type ThreadRead struct {
	ID       string    `json:"id"` // ThreadReadID(thread, party)
	ThreadID string    `json:"thread_id"`
	Party    string    `json:"party"`
	ReadAt   time.Time `json:"read_at"`
}

// PlatformParty: the superusers' read marks.
const PlatformParty = "_platform"

// ThreadReadID: the key of a party's read mark on a thread.
func ThreadReadID(thread, party string) string { return thread + "|" + party }

// AccessLogEntry: a superuser's access to a venue's data, with the reason;
// it lasts until Until.
type AccessLogEntry struct {
	ID      string    `json:"id"`
	VenueID string    `json:"venue_id"`
	UserID  string    `json:"actor_id"` // not user_id: that column is the RLS owner
	Email   string    `json:"email"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until"`
}

// MollieLink: a venue's own Mollie account, connected through OAuth
// (Mollie Connect). Guests' deposits are paid into it. The tokens are
// stored encrypted (AccessToken, RefreshToken: ciphertext).
type MollieLink struct {
	ID           string     `json:"id"` // the venue
	AccessToken  string     `json:"access_token"`
	RefreshToken string     `json:"refresh_token"`
	ExpiresAt    time.Time  `json:"expires_at"`
	ProfileID    string     `json:"profile_id"`
	OrgName      string     `json:"org_name"`
	Testmode     bool       `json:"testmode"`
	ConnectedAt  time.Time  `json:"connected_at"`
	ConnectedBy  string     `json:"connected_by"`
	FailedAt     *time.Time `json:"failed_at,omitempty"`
}

// IDPrefixOK: a prefix to search ids by: 4–24 lowercase letters and digits.
func IDPrefixOK(p string) bool {
	if len(p) < 4 || len(p) > 24 {
		return false
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
