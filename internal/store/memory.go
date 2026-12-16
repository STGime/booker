package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Memory is an in-memory Store for tests and local demos.
type Memory struct {
	// Now: the time files get as modified (tests set a clock); nil = time.Now.
	Now       func() time.Time
	accessLog map[string]AccessLogEntry
	threads   map[string]Thread
	tmsgs     map[string]ThreadMessage
	treads    map[string]ThreadRead
	mu        sync.Mutex
	venues    map[string][]byte
	allocs    []Allocation
	bookings  map[string]Booking
	blocks    map[string]Block
	locks     map[string]LockRow
	notes     map[string]GuestNote
	erasures  map[string]Erasure
	audit     map[string]AuditEntry
	push      map[string]PushSub
	optOuts   map[string]OptOut
	apiKeys   map[string]APIKey
	waitlist  map[string]WaitlistEntry
	claims    map[string]time.Time
	questions map[string]Question
	emails    map[string]Email
	hooks     map[string]Webhook
	invites   map[string]Invite
	hookLog   map[string]Delivery
	plans     map[string]Plan
	mollie    map[string]MollieLink
	payments  map[string]BillingPayment
	invoices  map[string]Invoice
	settings  map[string][]byte
	members   map[string]Membership
	files     map[string]memFile
	atts      map[string]Attachment
	// BeforeInsertAllocations lets tests simulate a concurrent writer.
	BeforeInsertAllocations func()
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{venues: map[string][]byte{}, bookings: map[string]Booking{}, blocks: map[string]Block{}, locks: map[string]LockRow{}, notes: map[string]GuestNote{}, files: map[string]memFile{}, atts: map[string]Attachment{}, erasures: map[string]Erasure{}, audit: map[string]AuditEntry{}, push: map[string]PushSub{}, optOuts: map[string]OptOut{}, apiKeys: map[string]APIKey{}, waitlist: map[string]WaitlistEntry{}, claims: map[string]time.Time{}, questions: map[string]Question{}, emails: map[string]Email{}, hooks: map[string]Webhook{}, invites: map[string]Invite{}, hookLog: map[string]Delivery{}, plans: map[string]Plan{}, mollie: map[string]MollieLink{}, payments: map[string]BillingPayment{}, invoices: map[string]Invoice{}, settings: map[string][]byte{}, members: map[string]Membership{},
		threads: map[string]Thread{}, accessLog: map[string]AccessLogEntry{}, tmsgs: map[string]ThreadMessage{}, treads: map[string]ThreadRead{}}
}

func (m *Memory) GetVenue(_ context.Context, id string) (engine.Venue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var v engine.Venue
	b, ok := m.venues[id]
	if !ok {
		return v, ErrNotFound
	}
	err := json.Unmarshal(b, &v)
	return v, err
}

func (m *Memory) PutVenue(_ context.Context, v engine.Venue) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.venues[v.ID] = b
	return nil
}

func (m *Memory) Allocations(_ context.Context, venueID string, from, to time.Time) ([]Allocation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Allocation
	for _, a := range m.allocs {
		if a.VenueID == venueID && a.Start.Before(to) && from.Before(a.End) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *Memory) InsertAllocations(_ context.Context, as []Allocation) error {
	if m.BeforeInsertAllocations != nil {
		m.BeforeInsertAllocations()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range as {
		for _, x := range m.allocs {
			if x.ID == a.ID {
				return ErrConflict
			}
		}
	}
	m.allocs = append(m.allocs, as...)
	return nil
}

func (m *Memory) deleteWhere(match func(Allocation) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.allocs[:0]
	for _, a := range m.allocs {
		if !match(a) {
			kept = append(kept, a)
		}
	}
	m.allocs = kept
}

func (m *Memory) DeleteBookingAllocations(_ context.Context, id string) error {
	if id == "" {
		return nil
	}
	m.deleteWhere(func(a Allocation) bool { return a.BookingID == id })
	return nil
}

func (m *Memory) DeleteBlockAllocations(_ context.Context, id string) error {
	if id == "" {
		return nil
	}
	m.deleteWhere(func(a Allocation) bool { return a.BlockID == id })
	return nil
}

func (m *Memory) ReassignAllocations(_ context.Context, from, to string, expires *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.allocs {
		if m.allocs[i].BookingID == from {
			m.allocs[i].BookingID = to
			m.allocs[i].ExpiresAt = expires
		}
	}
	return nil
}

func (m *Memory) ClearExpiry(_ context.Context, bookingID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.allocs {
		if m.allocs[i].BookingID == bookingID {
			m.allocs[i].ExpiresAt = nil
		}
	}
	return nil
}

func (m *Memory) InsertBooking(_ context.Context, b Booking) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bookings[b.ID]; ok {
		return ErrConflict
	}
	m.bookings[b.ID] = b
	return nil
}

func (m *Memory) GetBooking(_ context.Context, id string) (Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.bookings[id]
	if !ok {
		return b, ErrNotFound
	}
	return b, nil
}

func (m *Memory) UpdateBooking(_ context.Context, b Booking, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.bookings[b.ID]
	if !ok {
		return ErrNotFound
	}
	if len(fields) == 0 {
		m.bookings[b.ID] = b
		return nil
	}
	// Overlay only the named fields, like a PATCH.
	patch, err := BookingFields(b, fields...)
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(cur)
	var row map[string]any
	_ = json.Unmarshal(raw, &row)
	pj, _ := json.Marshal(patch)
	_ = json.Unmarshal(pj, &patch)
	for k, v := range patch {
		row[k] = v
	}
	raw, _ = json.Marshal(row)
	var out Booking
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	m.bookings[b.ID] = out
	return nil
}

func (m *Memory) DeleteAllocations(_ context.Context, ids []string) error {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	m.deleteWhere(func(a Allocation) bool { return set[a.ID] })
	return nil
}

func (m *Memory) Bookings(_ context.Context, venueID string, from, to time.Time) ([]Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if b.VenueID == venueID && !b.Start.Before(from) && b.Start.Before(to) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (m *Memory) BookingsCreated(_ context.Context, from, to time.Time) ([]Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if !b.CreatedAt.Before(from) && b.CreatedAt.Before(to) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Memory) GuestBookings(_ context.Context, venueID, guestKey string) ([]Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if guestKey != "" && b.VenueID == venueID && b.GuestKey == guestKey {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Start.After(out[j].Start) || out[i].Start.Equal(out[j].Start) && out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) BookingsByIDPrefix(_ context.Context, venueID, prefix string) ([]Booking, error) {
	if !IDPrefixOK(prefix) {
		return nil, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if b.VenueID == venueID && strings.HasPrefix(b.ID, prefix) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) SeriesBookings(_ context.Context, venueID, seriesID string) ([]Booking, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Booking
	for _, b := range m.bookings {
		if seriesID != "" && b.VenueID == venueID && b.SeriesID == seriesID {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SeriesNo < out[j].SeriesNo })
	return out, nil
}

func (m *Memory) InsertBlock(_ context.Context, b Block) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blocks[b.ID]; ok {
		return ErrConflict
	}
	m.blocks[b.ID] = b
	return nil
}

func (m *Memory) GetBlock(_ context.Context, id string) (Block, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.blocks[id]
	if !ok {
		return b, ErrNotFound
	}
	return b, nil
}

func (m *Memory) DeleteBlock(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.blocks[id]; !ok {
		return ErrNotFound
	}
	delete(m.blocks, id)
	return nil
}

func (m *Memory) Blocks(_ context.Context, venueID string, from, to time.Time) ([]Block, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Block
	for _, b := range m.blocks {
		if b.VenueID == venueID && b.Start.Before(to) && from.Before(b.End) {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (m *Memory) Lock(_ context.Context, key, token string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.locks[key]; ok && time.Now().Before(l.ExpiresAt) {
		return ErrLocked
	}
	m.locks[key] = LockRow{ID: key, Token: token, ExpiresAt: time.Now().Add(ttl)}
	return nil
}

func (m *Memory) PutMembership(_ context.Context, x Membership) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	x.ID = MembershipID(x.VenueID, x.UserID)
	x.Role = NormRole(x.Role)
	m.members[x.ID] = x
	return nil
}

func (m *Memory) DeleteMembership(_ context.Context, venueID, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.members, MembershipID(venueID, userID))
	return nil
}

func (m *Memory) VenueMembers(_ context.Context, venueID string) ([]Membership, error) {
	return m.memberships(func(x Membership) bool { return x.VenueID == venueID }), nil
}

func (m *Memory) UserMemberships(_ context.Context, userID string) ([]Membership, error) {
	return m.memberships(func(x Membership) bool { return x.UserID == userID }), nil
}

func (m *Memory) memberships(keep func(Membership) bool) []Membership {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Membership{}
	for _, x := range m.members {
		if keep(x) {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].VenueID != out[j].VenueID {
			return out[i].VenueID < out[j].VenueID
		}
		return out[i].UserID < out[j].UserID
	})
	return out
}

func (m *Memory) PutErasure(_ context.Context, e Erasure) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.ID = GuestNoteID(e.VenueID, e.Key)
	if old, ok := m.erasures[e.ID]; !ok || e.CreatedAt.After(old.CreatedAt) {
		m.erasures[e.ID] = e
	}
	return nil
}

func (m *Memory) Erasures(_ context.Context, venueID string) ([]Erasure, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Erasure{}
	for _, e := range m.erasures {
		if e.VenueID == venueID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) PutOptOut(_ context.Context, o OptOut) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	o.ID = o.VenueID + "-" + o.EmailHash
	if old, ok := m.optOuts[o.ID]; !ok || o.CreatedAt.After(old.CreatedAt) {
		m.optOuts[o.ID] = o
	}
	return nil
}

func (m *Memory) OptOuts(_ context.Context, venueID string) ([]OptOut, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []OptOut{}
	for _, o := range m.optOuts {
		if o.VenueID == venueID {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) PutLease(_ context.Context, scope, id string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.locks["lease-"+id] = LockRow{ID: "lease-" + id, Key: "lease-" + scope, Token: id, ExpiresAt: time.Now().Add(ttl)}
	return nil
}

func (m *Memory) DeleteLease(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.locks, "lease-"+id)
	return nil
}

func (m *Memory) Leases(_ context.Context, scope string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, l := range m.locks {
		if l.Key == "lease-"+scope && time.Now().Before(l.ExpiresAt) {
			n++
		}
	}
	return n, nil
}

func (m *Memory) Locked(_ context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.locks[key]
	return ok && time.Now().Before(l.ExpiresAt), nil
}

func (m *Memory) Unlock(_ context.Context, key, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.locks[key]; ok && l.Token == token {
		delete(m.locks, key)
	}
	return nil
}

func (m *Memory) GetGuestNote(_ context.Context, venueID, key string) (GuestNote, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n, ok := m.notes[GuestNoteID(venueID, key)]
	if !ok {
		return GuestNote{}, ErrNotFound
	}
	return n.clone(), nil
}

func (n GuestNote) clone() GuestNote {
	if n.Profile != nil {
		p := n.Profile.Clone()
		n.Profile = &p
	}
	return n
}

func (m *Memory) PutGuestNote(_ context.Context, n GuestNote) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n.ID = GuestNoteID(n.VenueID, n.Key)
	if n.Profile != nil { // a copy: callers keep theirs
		p := n.Profile.Clone()
		n.Profile = &p
	}
	if cur, ok := m.notes[n.ID]; ok && n.MergedInto == "" {
		n.MergedInto = cur.MergedInto // like Eurobase: an update never un-merges
	}
	m.notes[n.ID] = n
	return nil
}

func (m *Memory) DeleteGuestNote(_ context.Context, venueID, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.notes, GuestNoteID(venueID, key))
	return nil
}

type memFile struct {
	data []byte
	ct   string
	at   time.Time
}

func (m *Memory) PutFile(_ context.Context, key, ct string, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	m.files[key] = memFile{append([]byte(nil), data...), ct, now()}
	return nil
}

func (m *Memory) GetFile(_ context.Context, key string) ([]byte, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[key]
	if !ok {
		return nil, "", ErrNotFound
	}
	return append([]byte(nil), f.data...), f.ct, nil
}

func (m *Memory) DeleteFile(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

func (m *Memory) ListFiles(_ context.Context, prefix string) ([]FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []FileInfo
	for k, f := range m.files {
		if strings.HasPrefix(k, prefix) {
			out = append(out, FileInfo{Key: k, Size: int64(len(f.data)), Modified: f.at})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (m *Memory) InsertAttachment(_ context.Context, a Attachment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.atts[a.ID]; ok {
		return ErrConflict
	}
	m.atts[a.ID] = a
	return nil
}

func (m *Memory) Attachments(_ context.Context, venueID, bookingID string) ([]Attachment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Attachment
	for _, a := range m.atts {
		if a.VenueID == venueID && a.BookingID == bookingID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt) || out[i].CreatedAt.Equal(out[j].CreatedAt) && out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) GetAttachment(_ context.Context, id string) (Attachment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.atts[id]
	if !ok {
		return a, ErrNotFound
	}
	return a, nil
}

func (m *Memory) DeleteAttachment(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.atts, id)
	return nil
}

func (m *Memory) VenueIDs(_ context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for id := range m.venues {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func (m *Memory) GuestNotes(_ context.Context, venueID string) ([]GuestNote, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []GuestNote
	for _, n := range m.notes {
		if n.VenueID == venueID {
			out = append(out, n.clone())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) VenueAttachments(_ context.Context, venueID string) ([]Attachment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Attachment
	for _, a := range m.atts {
		if a.VenueID == venueID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) DeleteVenueData(_ context.Context, venueID string) error {
	m.mu.Lock()
	for id, b := range m.bookings {
		if b.VenueID == venueID {
			delete(m.bookings, id)
		}
	}
	for id, b := range m.blocks {
		if b.VenueID == venueID {
			delete(m.blocks, id)
		}
	}
	for id, n := range m.notes {
		if n.VenueID == venueID {
			delete(m.notes, id)
		}
	}
	for id, a := range m.atts {
		if a.VenueID == venueID {
			delete(m.atts, id)
		}
	}
	m.mu.Unlock()
	m.deleteWhere(func(a Allocation) bool { return a.VenueID == venueID })
	return nil
}

func (m *Memory) InsertEmail(_ context.Context, e Email) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.emails[e.ID]; ok {
		return ErrConflict
	}
	m.emails[e.ID] = e
	return nil
}

func (m *Memory) UpdateEmail(_ context.Context, e Email) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.emails[e.ID]
	if !ok {
		return ErrNotFound
	}
	old.Status, old.Attempts, old.Error, old.ProviderID, old.SentAt = e.Status, e.Attempts, e.Error, e.ProviderID, e.SentAt
	m.emails[e.ID] = old
	return nil
}

func (m *Memory) emailsWhere(keep func(Email) bool) []Email {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Email{}
	for _, e := range m.emails {
		if keep(e) {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Memory) BookingEmails(_ context.Context, venueID, bookingID string) ([]Email, error) {
	return m.emailsWhere(func(e Email) bool { return e.VenueID == venueID && e.BookingID == bookingID }), nil
}

func (m *Memory) OpenEmails(_ context.Context, venueID string) ([]Email, error) {
	return m.emailsWhere(func(e Email) bool {
		return e.VenueID == venueID && (e.Status == EmailPending || e.Status == EmailFailed)
	}), nil
}

func (m *Memory) CountEmails(_ context.Context, venueID string, since time.Time) (int, error) {
	return len(m.emailsWhere(func(e Email) bool { return e.VenueID == venueID && !e.CreatedAt.Before(since) })), nil
}

func (m *Memory) GetPlan(_ context.Context, venueID string) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.plans[venueID]
	if !ok {
		return Plan{}, ErrNotFound
	}
	return p, nil
}

func (m *Memory) PutPlan(_ context.Context, p Plan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plans[p.ID] = p
	return nil
}

func (m *Memory) Plans(_ context.Context) ([]Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Plan{}
	for _, p := range m.plans {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) PutBillingPayment(_ context.Context, p BillingPayment) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.payments[p.ID] = p
	return nil
}

func (m *Memory) GetBillingPayment(_ context.Context, id string) (BillingPayment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.payments[id]
	if !ok {
		return BillingPayment{}, ErrNotFound
	}
	return p, nil
}

func (m *Memory) VenueBillingPayments(_ context.Context, venueID string) ([]BillingPayment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []BillingPayment{}
	for _, p := range m.payments {
		if p.VenueID == venueID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) InsertInvoice(_ context.Context, inv Invoice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, dup := m.invoices[inv.ID]; dup {
		return ErrConflict
	}
	m.invoices[inv.ID] = inv
	return nil
}

func (m *Memory) UpdateInvoice(_ context.Context, inv Invoice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.invoices[inv.ID]
	if !ok {
		return ErrNotFound
	}
	old.Status = inv.Status
	m.invoices[inv.ID] = old
	return nil
}

func (m *Memory) MarkInvoiceMailed(_ context.Context, id string, mailed, copied *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.invoices[id]
	if !ok {
		return ErrNotFound
	}
	if mailed != nil {
		old.MailedAt = mailed
	}
	if copied != nil {
		old.CopiedAt = copied
	}
	m.invoices[id] = old
	return nil
}

func (m *Memory) LastInvoiceNumber(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var n int64
	for _, inv := range m.invoices {
		n = max(n, inv.Number)
	}
	return n, nil
}

func (m *Memory) InvoiceByPayment(_ context.Context, paymentID string) (Invoice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, inv := range m.invoices {
		if inv.PaymentID == paymentID {
			return inv, nil
		}
	}
	return Invoice{}, ErrNotFound
}

func (m *Memory) VenueInvoices(_ context.Context, venueID string) ([]Invoice, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Invoice{}
	for _, inv := range m.invoices {
		if inv.VenueID == venueID {
			out = append(out, inv)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number > out[j].Number })
	return out, nil
}

func (m *Memory) GetSetting(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.settings[key]
	if !ok {
		return nil, ErrNotFound
	}
	return append([]byte(nil), v...), nil
}

func (m *Memory) PutSetting(_ context.Context, key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[key] = append([]byte(nil), value...)
	return nil
}

func (m *Memory) InsertAPIKey(_ context.Context, k APIKey) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.apiKeys[k.ID]; ok {
		return ErrConflict
	}
	k.Scope = NormRole(k.Scope)
	m.apiKeys[k.ID] = k
	return nil
}

func (m *Memory) GetAPIKey(_ context.Context, id string) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k, ok := m.apiKeys[id]
	if !ok {
		return APIKey{}, ErrNotFound
	}
	return k, nil
}

func (m *Memory) APIKeys(_ context.Context, venueID string) ([]APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []APIKey{}
	for _, k := range m.apiKeys {
		if k.VenueID == venueID {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) UpdateAPIKey(_ context.Context, k APIKey, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.apiKeys[k.ID]
	if !ok {
		return ErrNotFound
	}
	for _, f := range fields {
		switch f {
		case "revoked_at":
			cur.RevokedAt = k.RevokedAt
		case "last_used_at":
			cur.LastUsedAt = k.LastUsedAt
		default:
			return fmt.Errorf("store: unknown api key field %q", f)
		}
	}
	m.apiKeys[k.ID] = cur
	return nil
}

func (m *Memory) InsertWaitlist(_ context.Context, e WaitlistEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.waitlist[e.ID]; ok {
		return ErrConflict
	}
	m.waitlist[e.ID] = e
	return nil
}

func (m *Memory) GetWaitlist(_ context.Context, id string) (WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.waitlist[id]
	if !ok {
		return WaitlistEntry{}, ErrNotFound
	}
	return e, nil
}

func (m *Memory) WaitlistByToken(_ context.Context, tokenHash string) (WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.waitlist {
		if e.TokenHash != nil && *e.TokenHash == tokenHash || e.PrevTokenHash != nil && *e.PrevTokenHash == tokenHash {
			return e, nil
		}
	}
	return WaitlistEntry{}, ErrNotFound
}

func (m *Memory) UpdateWaitlist(_ context.Context, e WaitlistEntry, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.waitlist[e.ID]
	if !ok {
		return ErrNotFound
	}
	for _, f := range fields {
		switch f {
		case "token_hash":
			cur.TokenHash = e.TokenHash
		case "token_sent_at":
			cur.TokenSentAt = e.TokenSentAt
		case "prev_token_hash":
			cur.PrevTokenHash = e.PrevTokenHash
		case "sends":
			cur.Sends = e.Sends
		case "sends_since":
			cur.SendsSince = e.SendsSince
		case "confirmed_at":
			cur.ConfirmedAt = e.ConfirmedAt
		case "lang":
			cur.Lang = e.Lang
		case "kind":
			cur.Kind = e.Kind
		case "demo_hash":
			cur.DemoHash = e.DemoHash
		case "demo_prev_hash":
			cur.DemoPrevHash = e.DemoPrevHash
		case "demo_venue":
			cur.DemoVenue = e.DemoVenue
		default:
			return fmt.Errorf("store: unknown waitlist field %q", f)
		}
	}
	m.waitlist[e.ID] = cur
	return nil
}

func (m *Memory) DeleteWaitlist(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.waitlist, id)
	return nil
}

func (m *Memory) WaitlistEntries(_ context.Context) ([]WaitlistEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []WaitlistEntry{}
	for _, e := range m.waitlist {
		out = append(out, e)
	}
	sortWaitlist(out)
	return out, nil
}

func (m *Memory) ClaimOnce(_ context.Context, key string, until time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.claims[key]; ok {
		return false, nil
	}
	m.claims[key] = until
	return true, nil
}

func (m *Memory) PurgeClaims(_ context.Context, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, until := range m.claims {
		if until.Before(now) {
			delete(m.claims, k)
			n++
		}
	}
	return n, nil
}

func (m *Memory) DeleteVenue(ctx context.Context, venueID string) error {
	if err := m.DeleteVenueData(ctx, venueID); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.venues, venueID)
	delete(m.plans, venueID)
	for k, x := range m.members {
		if x.VenueID == venueID {
			delete(m.members, k)
		}
	}
	for k, x := range m.apiKeys {
		if x.VenueID == venueID {
			delete(m.apiKeys, k)
		}
	}
	for k, x := range m.emails {
		if x.VenueID == venueID {
			delete(m.emails, k)
		}
	}
	for k, x := range m.erasures {
		if x.VenueID == venueID {
			delete(m.erasures, k)
		}
	}
	for k, x := range m.audit {
		if x.VenueID == venueID {
			delete(m.audit, k)
		}
	}
	for k, x := range m.push {
		if x.VenueID == venueID {
			delete(m.push, k)
		}
	}
	for k, x := range m.optOuts {
		if x.VenueID == venueID {
			delete(m.optOuts, k)
		}
	}
	for k, x := range m.hooks {
		if x.VenueID == venueID {
			delete(m.hooks, k)
		}
	}
	for k, x := range m.invites {
		if x.VenueID == venueID {
			delete(m.invites, k)
		}
	}
	for k, x := range m.hookLog {
		if x.VenueID == venueID {
			delete(m.hookLog, k)
		}
	}
	return nil
}

func (m *Memory) InsertQuestion(_ context.Context, q Question) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.questions[q.ID]; ok {
		return ErrConflict
	}
	m.questions[q.ID] = q
	return nil
}

func (m *Memory) Questions(_ context.Context) ([]Question, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Question, 0, len(m.questions))
	for _, q := range m.questions {
		out = append(out, q)
	}
	sortQuestions(out)
	return out, nil
}

func (m *Memory) UpdateQuestion(_ context.Context, q Question, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.questions[q.ID]
	if !ok {
		return ErrNotFound
	}
	for _, f := range fields {
		switch f {
		case "answered_at":
			cur.AnsweredAt = q.AnsweredAt
		default:
			return fmt.Errorf("store: unknown question field %q", f)
		}
	}
	m.questions[q.ID] = cur
	return nil
}

func (m *Memory) DeleteQuestion(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.questions, id)
	return nil
}

func sortQuestions(qs []Question) {
	sort.Slice(qs, func(i, j int) bool {
		if !qs[i].CreatedAt.Equal(qs[j].CreatedAt) {
			return qs[i].CreatedAt.After(qs[j].CreatedAt)
		}
		return qs[i].ID < qs[j].ID
	})
}

func (m *Memory) Webhooks(_ context.Context, venueID string) ([]Webhook, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Webhook{}
	for _, w := range m.hooks {
		if w.VenueID == venueID {
			w.Events = append([]string(nil), w.Events...)
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) PutWebhook(_ context.Context, w Webhook) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if old, ok := m.hooks[w.ID]; ok && old.VenueID != w.VenueID {
		return ErrConflict
	}
	w.Events = append([]string(nil), w.Events...)
	m.hooks[w.ID] = w
	return nil
}

func (m *Memory) DeleteWebhook(_ context.Context, venueID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.hooks[id]; !ok || w.VenueID != venueID {
		return ErrNotFound
	}
	delete(m.hooks, id)
	return nil
}

func (m *Memory) InsertDelivery(_ context.Context, d Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.hookLog[d.ID]; ok {
		return ErrConflict
	}
	m.hookLog[d.ID] = d
	return nil
}

func (m *Memory) UpdateDelivery(_ context.Context, d Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.hookLog[d.ID]
	if !ok {
		return ErrNotFound
	}
	old.Status, old.Attempts, old.Code, old.Error, old.TriedAt, old.SentAt = d.Status, d.Attempts, d.Code, d.Error, d.TriedAt, d.SentAt
	m.hookLog[d.ID] = old
	return nil
}

func (m *Memory) deliveriesWhere(keep func(Delivery) bool, newest bool) []Delivery {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Delivery{}
	for _, d := range m.hookLog {
		if keep(d) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if newest {
			a, b = b, a
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
	return out
}

func (m *Memory) OpenDeliveries(_ context.Context, venueID string) ([]Delivery, error) {
	return m.deliveriesWhere(func(d Delivery) bool {
		return d.VenueID == venueID && (d.Status == EmailPending || d.Status == EmailFailed)
	}, false), nil
}

func (m *Memory) WebhookDeliveries(_ context.Context, venueID, webhookID string) ([]Delivery, error) {
	return m.deliveriesWhere(func(d Delivery) bool { return d.VenueID == venueID && d.WebhookID == webhookID }, true), nil
}

func (m *Memory) DeleteDeliveries(_ context.Context, venueID string, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, d := range m.hookLog {
		if d.VenueID == venueID && d.CreatedAt.Before(before) {
			delete(m.hookLog, k)
		}
	}
	return nil
}

func (m *Memory) PutInvite(_ context.Context, i Invite) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i.ID, i.EmailKey = InviteID(i.VenueID, i.Email), InviteEmailKey(i.Email)
	m.invites[i.ID] = i
	return nil
}

func (m *Memory) DeleteInvite(_ context.Context, venueID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i, ok := m.invites[id]; !ok || i.VenueID != venueID {
		return ErrNotFound
	}
	delete(m.invites, id)
	return nil
}

func (m *Memory) invitesWhere(keep func(Invite) bool) []Invite {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Invite{}
	for _, i := range m.invites {
		if keep(i) {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if !out[a].CreatedAt.Equal(out[b].CreatedAt) {
			return out[a].CreatedAt.Before(out[b].CreatedAt)
		}
		return out[a].ID < out[b].ID
	})
	return out
}

func (m *Memory) VenueInvites(_ context.Context, venueID string) ([]Invite, error) {
	return m.invitesWhere(func(i Invite) bool { return i.VenueID == venueID }), nil
}

func (m *Memory) EmailInvites(_ context.Context, email string) ([]Invite, error) {
	k := InviteEmailKey(email)
	return m.invitesWhere(func(i Invite) bool { return i.EmailKey == k }), nil
}

func (m *Memory) InsertAudit(_ context.Context, e AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.audit[e.ID]; ok {
		return ErrConflict
	}
	m.audit[e.ID] = e
	return nil
}

func (m *Memory) BookingAudit(_ context.Context, venueID, bookingID string) ([]AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AuditEntry{}
	for _, e := range m.audit {
		if e.VenueID == venueID && e.BookingID == bookingID {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.Before(out[j].At)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Memory) PutPushSub(_ context.Context, p PushSub) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.push[p.ID] = p
	return nil
}

func (m *Memory) PushSubs(_ context.Context, venueID string) ([]PushSub, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []PushSub{}
	for _, p := range m.push {
		if p.VenueID == venueID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Memory) DeletePushSub(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.push, id)
	return nil
}

func (m *Memory) PutThread(_ context.Context, t Thread) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.threads[t.ID] = t
	return nil
}

func (m *Memory) GetThread(_ context.Context, id string) (Thread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.threads[id]
	if !ok {
		return t, ErrNotFound
	}
	return t, nil
}

func (m *Memory) threadList(keep func(Thread) bool) []Thread {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Thread{}
	for _, t := range m.threads {
		if keep(t) {
			out = append(out, t)
		}
	}
	sortThreads(out)
	return out
}

func (m *Memory) Threads(_ context.Context, venueID string) ([]Thread, error) {
	return m.threadList(func(t Thread) bool { return t.VenueID == venueID }), nil
}

func (m *Memory) AllThreads(_ context.Context) ([]Thread, error) {
	return m.threadList(func(Thread) bool { return true }), nil
}

func (m *Memory) InsertThreadMessage(_ context.Context, x ThreadMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tmsgs[x.ID]; ok {
		return ErrConflict
	}
	m.tmsgs[x.ID] = x
	return nil
}

func (m *Memory) ThreadMessages(_ context.Context, threadID string) ([]ThreadMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ThreadMessage{}
	for _, x := range m.tmsgs {
		if x.ThreadID == threadID {
			out = append(out, x)
		}
	}
	sortMessages(out)
	return out, nil
}

func (m *Memory) PutThreadRead(_ context.Context, r ThreadRead) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.treads[r.ID] = r
	return nil
}

func (m *Memory) ThreadReads(_ context.Context, party string) (map[string]time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]time.Time{}
	for _, r := range m.treads {
		if r.Party == party {
			out[r.ThreadID] = r.ReadAt
		}
	}
	return out, nil
}

// newest first (ties: id)
func sortThreads(ts []Thread) {
	sort.Slice(ts, func(i, j int) bool {
		if !ts[i].UpdatedAt.Equal(ts[j].UpdatedAt) {
			return ts[i].UpdatedAt.After(ts[j].UpdatedAt)
		}
		return ts[i].ID < ts[j].ID
	})
}

// oldest first (ties: id)
func sortMessages(ms []ThreadMessage) {
	sort.Slice(ms, func(i, j int) bool {
		if !ms[i].CreatedAt.Equal(ms[j].CreatedAt) {
			return ms[i].CreatedAt.Before(ms[j].CreatedAt)
		}
		return ms[i].ID < ms[j].ID
	})
}

func (m *Memory) InsertAccessLog(_ context.Context, e AccessLogEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.accessLog[e.ID]; ok {
		return ErrConflict
	}
	m.accessLog[e.ID] = e
	return nil
}

func (m *Memory) VenueAccessLog(_ context.Context, venueID string) ([]AccessLogEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []AccessLogEntry{}
	for _, e := range m.accessLog {
		if e.VenueID == venueID {
			out = append(out, e)
		}
	}
	sortAccessLog(out)
	return out, nil
}

// newest first (ties: id)
func sortAccessLog(es []AccessLogEntry) {
	sort.Slice(es, func(i, j int) bool {
		if !es[i].At.Equal(es[j].At) {
			return es[i].At.After(es[j].At)
		}
		return es[i].ID < es[j].ID
	})
}

func (m *Memory) GetMollieLink(_ context.Context, venueID string) (MollieLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.mollie[venueID]
	if !ok {
		return MollieLink{}, ErrNotFound
	}
	return l, nil
}

func (m *Memory) PutMollieLink(_ context.Context, l MollieLink) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mollie[l.ID] = l
	return nil
}

func (m *Memory) DeleteMollieLink(_ context.Context, venueID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.mollie, venueID)
	return nil
}
