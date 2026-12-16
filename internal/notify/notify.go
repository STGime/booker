// Package notify sends the venue's emails about bookings (confirmations,
// requests, changes, cancellations, reminders, staff notices), keeps a
// delivery log per booking and retries failed sends.
package notify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Event: what happened to a booking.
type Event string

const (
	Booked    Event = "booked"    // new booking (any status)
	Paid      Event = "paid"      // deposit paid: the booking is confirmed
	Accepted  Event = "accepted"  // staff confirmed a request
	Changed   Event = "changed"   // moved or resized
	Cancelled Event = "cancelled" // cancelled (or a request declined)
	// Recurring bookings (staff): one email for all dates, sent about the
	// first date concerned.
	SeriesBooked    Event = "series_booked"
	SeriesChanged   Event = "series_changed"
	SeriesCancelled Event = "series_cancelled"
	// TransferChosen: the guest pays the deposit by bank transfer (the
	// booking is reserved until it arrives).
	TransferChosen Event = "transfer_chosen"
)

// Notifier sends booking emails. A nil *Notifier sends nothing.
type Notifier struct {
	Svc    *booking.Service
	Sender Sender
	// From: the sending address (e.g. reservations@<domain>); the display
	// name is the venue's.
	From string
	Now  func() time.Time
	// DailyLimit: emails per venue and 24 hours (0 = DefaultDailyLimit), a
	// brake on a venue account abused to send mail to anyone.
	DailyLimit int
	// AppURL: the admin app, for buttons in platform emails ("" = none).
	AppURL string
	// PublicURL: where the API is reached from outside (e.g.
	// https://<brand domain>), for the images in emails. "" = no images, the
	// venue's name instead.
	PublicURL string
}

// inlineImageID: the Content-ID of the venue's image inside an email;
// MaxInlineImage: the largest image carried inside emails.
const (
	inlineImageID  = "venue-image"
	MaxInlineImage = 300 << 10
)

// inlineImage: the venue's logo or banner to send inside the email, so it
// shows in clients that block images from the web (mailbox.org, Outlook,
// Thunderbird). False when there is none or it can't be read; the email
// then links it (withImage).
func (n *Notifier) inlineImage(ctx context.Context, v engine.Venue) (Attachment, bool) {
	l := v.Emails.Look
	if (l.Header != "logo" && l.Header != "banner") || !engine.EmailImageName(l.Image) {
		return Attachment{}, false
	}
	data, ct, err := n.Svc.Store.GetFile(ctx, store.EmailImageKey(v.ID, l.Image))
	// images uploaded before they were made smaller can be large: those
	// are linked rather than carried in every email
	if err != nil || len(data) == 0 || len(data) > MaxInlineImage {
		return Attachment{}, false
	}
	if ct == "" || !strings.HasPrefix(ct, "image/") {
		ct = map[string]string{"png": "image/png", "jpg": "image/jpeg", "gif": "image/gif"}[l.Image[len(l.Image)-3:]]
	}
	name := map[string]string{"logo": "logo.", "banner": "banner."}[l.Header] + l.Image[len(l.Image)-3:]
	return Attachment{Filename: name, ContentType: ct, Content: data, ContentID: inlineImageID}, true
}

// withImage adds the address of the venue's email image, if there is one
// and images can be served, and the page guests manage their bookings on.
func (n *Notifier) withImage(v engine.Venue, x Extras) Extras {
	x.ManagePage = v.ManagePage(n.PublicURL)
	if n.PublicURL != "" && v.Emails.Look.Image != "" && (v.Emails.Look.Header == "logo" || v.Emails.Look.Header == "banner") {
		x.ImageURL = strings.TrimSuffix(n.PublicURL, "/") + "/v1/venues/" + url.PathEscape(v.ID) + "/email-image/" + v.Emails.Look.Image
	}
	return x
}

// Limits against abuse of the shared sending domain.
const (
	DefaultDailyLimit = 500
	// MaxBookingEmails: emails about one booking per 24 hours.
	MaxBookingEmails = 10
)

// ErrLimit: the venue or the booking has reached its email limit.
var ErrLimit = errors.New("email limit reached, try again later")

// SendError: the email provider refused or failed.
type SendError struct{ Err error }

func (e SendError) Error() string { return e.Err.Error() }
func (e SendError) Unwrap() error { return e.Err }

func (n *Notifier) now() time.Time {
	if n.Now != nil {
		return n.Now()
	}
	return time.Now()
}

// Kinds returns the emails an event sends. by: who caused it; before: the
// booking's status before the event; guest: false when staff chose not to
// email the guest.
func Kinds(ev Event, b store.Booking, by engine.Channel, before store.Status, guest bool) []string {
	var g, staff string
	switch ev {
	case Booked:
		switch b.Status {
		case store.Confirmed:
			g = "confirmation"
		case store.Requested:
			g = "request_received"
		}
		if by == engine.Online && b.Status != store.PendingPayment {
			staff = "staff_new"
		}
	case Paid:
		g, staff = "confirmation", "staff_new"
	case Accepted:
		g = "request_accepted"
	case Changed:
		switch b.Status {
		case store.Confirmed:
			g = "changed"
		case store.Requested:
			g = "request_received"
		}
		if by == engine.Online {
			staff = "staff_changed"
		}
	case TransferChosen:
		g, staff = "transfer_details", "staff_new"
	case SeriesBooked:
		g = "series_confirmation"
	case SeriesChanged:
		g = "series_changed"
	case SeriesCancelled:
		g = "series_cancelled"
	case Cancelled:
		if before == store.Cancelled {
			return nil
		}
		reserved := before == store.PendingPayment && b.PayMethod == store.PayTransfer // told it is reserved
		switch {
		case before == store.PendingPayment && !reserved:
			// an unpaid hold: nothing was confirmed
		case before == store.Requested && by == engine.Staff:
			g = "request_declined"
		default:
			g = "cancelled"
		}
		if by == engine.Online && (before != store.PendingPayment || reserved) {
			staff = "staff_cancelled"
		}
	}
	var out []string
	if g != "" && guest {
		out = append(out, g)
	}
	if staff != "" {
		out = append(out, staff)
	}
	return out
}

// Notify sends the emails for an event. It waits for the sends (a few
// seconds at most) but never fails the caller: failures are logged on the
// booking and retried by Retry.
func (n *Notifier) Notify(ctx context.Context, ev Event, b store.Booking, by engine.Channel, before store.Status, guest bool) {
	if n == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	for _, k := range Kinds(ev, b, by, before, guest) {
		if _, err := n.Send(ctx, b, k, ""); err != nil && !errors.Is(err, ErrSkipped) && !errors.Is(err, ErrNotPaid) {
			slog.Warn("email", "kind", k, "booking", b.ID, "err", err)
		}
	}
	if ev == Booked && by == engine.Online && guest {
		n.newsletter(ctx, b)
	}
}

// newsletter sends the email that confirms a newsletter consent asked with
// this booking (double opt-in), once.
func (n *Notifier) newsletter(ctx context.Context, b store.Booking) {
	if n.PublicURL == "" {
		return
	}
	if ok, err := n.Svc.NewsletterPending(ctx, b); err != nil || !ok {
		return
	}
	if _, err := n.Send(ctx, b, "newsletter_confirm", "nl-"+b.ID); err != nil &&
		!errors.Is(err, ErrSkipped) && !errors.Is(err, ErrNotPaid) && !errors.Is(err, store.ErrConflict) {
		slog.Warn("email", "kind", "newsletter_confirm", "booking", b.ID, "err", err)
	}
}

// ResendNewsletter sends the newsletter confirmation of a pending consent
// again (staff, when the guest says it never arrived). At most once per
// ResendEvery: a repeat within it answers ErrTooSoon.
// A send that failed is logged (the returned record) and retried later.
func (n *Notifier) ResendNewsletter(ctx context.Context, b store.Booking) (store.Email, error) {
	if n == nil || n.PublicURL == "" {
		return store.Email{}, ErrSkipped
	}
	if e, err := n.Svc.Engine(ctx, b.VenueID); err != nil {
		return store.Email{}, err
	} else if !e.Venue().NewsletterOn() {
		return store.Email{}, ErrSkipped
	}
	if ok, err := n.Svc.NewsletterPending(ctx, b); err != nil {
		return store.Email{}, err
	} else if !ok {
		return store.Email{}, booking.ErrNotPending
	}
	es, err := n.Svc.Store.BookingEmails(ctx, b.VenueID, b.ID)
	if err != nil {
		return store.Email{}, err
	}
	prefix := "nl-" + b.ID + "-r"
	sent := 0
	for _, e := range es {
		if e.Kind != "newsletter_confirm" || !strings.HasPrefix(e.ID, prefix) {
			continue
		}
		sent++
		if n.now().Sub(e.CreatedAt) < ResendEvery {
			return store.Email{}, ErrTooSoon
		}
	}
	if sent >= MaxResends {
		return store.Email{}, ErrResendLimit
	}
	return n.Send(ctx, b, "newsletter_confirm", fmt.Sprintf("%s%d", prefix, sent+1))
}

// MaxResends: re-sends of one confirmation email in all.
const MaxResends = 3

// ErrResendLimit: the confirmation was sent again often enough.
var ErrResendLimit = errors.New("sent again often enough; the guest can ask again by booking")

// ResendEvery: the shortest time between two re-sends of a confirmation.
const ResendEvery = 10 * time.Minute

// ErrTooSoon: the same email was just sent again.
var ErrTooSoon = errors.New("sent again a moment ago")

// newsletterURL: the guest's page to confirm (or withdraw) the newsletter.
func (n *Notifier) newsletterURL(ctx context.Context, b store.Booking) (string, error) {
	t, err := n.Svc.NewsletterToken(ctx, b)
	if err != nil || n.PublicURL == "" || t == "" {
		return "", err
	}
	return strings.TrimRight(n.PublicURL, "/") + "/v1/newsletter/" + url.PathEscape(b.ID) + "?" + url.Values{"t": {t}, "lang": {Lang(b.Lang, "")}}.Encode(), nil
}

// NotifySeries sends the one email about a recurring booking. first: the
// first date concerned; id: "" or a fixed id that makes retries of the
// same request send nothing more.
func (n *Notifier) NotifySeries(ctx context.Context, ev Event, first store.Booking, guest bool, id string, only []store.Booking) {
	if n == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	for _, k := range Kinds(ev, first, engine.Staff, "", guest) {
		var x *Extras
		if len(only) > 0 {
			x = &Extras{Series: only}
		}
		if _, err := n.SendWith(ctx, first, k, id, x); err != nil && !errors.Is(err, ErrSkipped) && !errors.Is(err, ErrNotPaid) && !errors.Is(err, store.ErrConflict) {
			slog.Warn("email", "kind", k, "booking", first.ID, "err", err)
		}
	}
}

// ErrSkipped: the email is switched off or has no recipient.
var ErrSkipped = errors.New("email not sent: switched off or no recipient")

// ErrNotPaid: the venue is on trial; emails need a paid plan.
var ErrNotPaid = errors.New("emails need a paid plan")

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return "em-" + hex.EncodeToString(b[:])
}

// reminderID: one reminder per booking and start time.
func reminderID(b store.Booking) string {
	return fmt.Sprintf("rem-%s-%d", b.ID, b.Start.Unix())
}

// Send records and sends one email of kind about b. id: "" for a new
// random id. It answers store.ErrConflict when an email with that id was
// recorded before (so it is never sent twice).
func (n *Notifier) Send(ctx context.Context, b store.Booking, kind, id string) (store.Email, error) {
	return n.SendWith(ctx, b, kind, id, nil)
}

// SendWith sends like Send; x (optional) fixes what the first try shows
// (e.g. exactly the dates a cancel touched). Retries load them again.
func (n *Notifier) SendWith(ctx context.Context, b store.Booking, kind, id string, x *Extras) (store.Email, error) {
	e, err := n.Svc.Engine(ctx, b.VenueID)
	if err != nil {
		return store.Email{}, err
	}
	v := e.Venue()
	if _, _, ok := n.recipients(v, b, kind); !ok || !Enabled(v, kind) {
		return store.Email{}, ErrSkipped
	}
	if id == "" {
		id = newID()
	}
	rec := store.Email{ID: id, VenueID: b.VenueID, BookingID: b.ID, Kind: kind, Status: store.EmailPending, CreatedAt: n.now().UTC()}
	// emails need a paid plan (trials can look at everything else)
	paid, err := n.Svc.Paid(ctx, b.VenueID)
	if err != nil {
		// can't tell now: keep it pending, the emails job tries again
		if ierr := n.Svc.Store.InsertEmail(ctx, rec); ierr != nil {
			return store.Email{}, ierr
		}
		return rec, err
	}
	if !paid {
		// a trial sends no guest emails, but the team hears about new,
		// changed and cancelled bookings: only at addresses of people on
		// the team, so a trial can't mail strangers
		to, err := n.teamStaffTo(ctx, v, kind)
		if err != nil || len(to) == 0 {
			return store.Email{}, ErrNotPaid
		}
		var fx Extras
		if x != nil {
			fx = *x
		} else if fx, err = n.extras(ctx, kind, b); err != nil {
			return store.Email{}, err
		}
		fx.StaffTo = to
		x = &fx
	}
	if err := n.withinLimits(ctx, b); err != nil {
		return store.Email{}, err
	}
	if err := n.Svc.Store.InsertEmail(ctx, rec); err != nil {
		return store.Email{}, err
	}
	return n.deliver(ctx, e, rec, b, x)
}

func (n *Notifier) withinLimits(ctx context.Context, b store.Booking) error {
	day := n.now().Add(-24 * time.Hour)
	limit := n.DailyLimit
	if limit <= 0 {
		limit = DefaultDailyLimit
	}
	count, err := n.Svc.Store.CountEmails(ctx, b.VenueID, day)
	if err != nil {
		return err
	}
	if count >= limit {
		slog.Warn("email limit reached", "venue", b.VenueID, "limit", limit)
		return ErrLimit
	}
	es, err := n.Svc.Store.BookingEmails(ctx, b.VenueID, b.ID)
	if err != nil {
		return err
	}
	recent := 0
	for _, e := range es {
		if e.CreatedAt.After(day) {
			recent++
		}
	}
	if recent >= MaxBookingEmails {
		return ErrLimit
	}
	return nil
}

func (n *Notifier) recipients(v engine.Venue, b store.Booking, kind string) (to []string, replyTo string, ok bool) {
	if strings.HasPrefix(kind, "staff_") {
		if engine.ValidEmail(b.Email) {
			replyTo = b.Email
		}
		return v.Emails.StaffTo, replyTo, len(v.Emails.StaffTo) > 0
	}
	if !engine.ValidEmail(b.Email) {
		return nil, "", false
	}
	return []string{b.Email}, v.Emails.ReplyTo, true
}

// teamStaffTo: the venue's staff addresses that belong to people on its
// team, for the booking emails a trial sends (none for other kinds).
func (n *Notifier) teamStaffTo(ctx context.Context, v engine.Venue, kind string) ([]string, error) {
	switch kind {
	case "staff_new", "staff_changed", "staff_cancelled":
	default:
		return nil, nil
	}
	ms, err := n.Svc.Store.VenueMembers(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	team := map[string]bool{}
	for _, m := range ms {
		team[strings.ToLower(m.Email)] = true
	}
	var to []string
	for _, a := range v.Emails.StaffTo {
		if team[strings.ToLower(a)] {
			to = append(to, a)
		}
	}
	return to, nil
}

// Enabled reports whether the venue sends this kind of email.
func Enabled(v engine.Venue, kind string) bool { return v.Emails.Enabled(kind) }

func (n *Notifier) message(ctx context.Context, e *engine.Engine, b store.Booking, kind string, test bool, stamp time.Time, x Extras) (Message, bool) {
	v := e.Venue()
	to, replyTo, ok := n.recipients(v, b, kind)
	if ok && len(x.StaffTo) > 0 && strings.HasPrefix(kind, "staff_") {
		to = x.StaffTo
	}
	lang := Lang(b.Lang, v.DefaultLang)
	if strings.HasPrefix(kind, "staff_") {
		lang = Lang(v.DefaultLang, "")
	}
	img, inline := n.inlineImage(ctx, v)
	x = n.withImage(v, x)
	if inline {
		x.ImageURL = "cid:" + inlineImageID
	}
	r := RenderWith(v, e.Location(), b, kind, lang, test, x)
	m := Message{From: fromHeader(v.Name, n.From), To: to, ReplyTo: replyTo, Subject: r.Subject, HTML: r.HTML, Text: r.Text}

	// guests get a calendar invitation with every confirmation (and its
	// cancellation when the booking goes)
	organizer := v.Contact.Email
	if organizer == "" {
		organizer = v.Emails.ReplyTo
	}
	if organizer == "" {
		organizer = n.From
	}
	manage := func(bk store.Booking) string { return manageLink(v, bk, x.ManagePage) }
	ics := func(bs []store.Booking, cancel bool) {
		if len(bs) > 0 {
			m.Attachments = Invite{Venue: v, Bookings: bs, Lang: lang, Stamp: stamp, Cancel: cancel, Organizer: organizer, Manage: manage}.Attachments()
		}
	}
	switch kind {
	case "confirmation", "request_accepted", "changed", "reminder":
		if b.Status == store.Confirmed {
			ics([]store.Booking{b}, false)
		}
	case "series_confirmation", "series_changed":
		ics(x.Series, false)
	case "cancelled":
		// only an invitation that went out needs cancelling
		if x.Invited {
			ics([]store.Booking{b}, true)
		}
	case "series_cancelled":
		ics(x.Series, true)
	}
	if inline {
		m.Attachments = append(m.Attachments, img)
	}
	return m, ok
}

// extras loads what a kind shows besides its booking: a recurring
// booking's dates from b on (the cancelled ones for series_cancelled).
func (n *Notifier) extras(ctx context.Context, kind string, b store.Booking) (Extras, error) {
	if kind == "newsletter_confirm" {
		u, err := n.newsletterURL(ctx, b)
		if err == nil && u == "" {
			err = ErrSkipped // no link: nothing to confirm with
		}
		return Extras{NewsletterURL: u}, err
	}
	if kind == "cancelled" {
		es, err := n.Svc.Store.BookingEmails(ctx, b.VenueID, b.ID)
		if err != nil {
			return Extras{}, err
		}
		// recurring dates were invited with the series email (logged on the
		// first date): a calendar cancel for them is due
		x := Extras{Invited: b.SeriesID != ""}
		for _, e := range es {
			switch e.Kind {
			case "confirmation", "request_accepted", "changed", "reminder", "series_confirmation", "series_changed":
				x.Invited = x.Invited || e.Status == store.EmailSent
			}
		}
		return x, nil
	}
	if !strings.HasPrefix(kind, "series_") || b.SeriesID == "" {
		return Extras{}, nil
	}
	all, err := n.Svc.Store.SeriesBookings(ctx, b.VenueID, b.SeriesID)
	if err != nil {
		return Extras{}, err
	}
	var x Extras
	for _, s := range all {
		if s.SeriesNo < b.SeriesNo || (s.Status == store.Cancelled) != (kind == "series_cancelled") {
			continue
		}
		x.Series = append(x.Series, s)
	}
	sort.Slice(x.Series, func(i, j int) bool { return x.Series[i].Start.Before(x.Series[j].Start) })
	return x, nil
}

// fromHeader: "Venue Name <address>", with characters that would break
// the header removed from the name.
func fromHeader(name, addr string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune("\"<>\\,;:@\r\n", r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" {
		return addr
	}
	return name + " <" + addr + ">"
}

func (n *Notifier) deliver(ctx context.Context, e *engine.Engine, rec store.Email, b store.Booking, fixed *Extras) (store.Email, error) {
	// the same message on every try (the provider's idempotency key
	// rejects a different payload)
	var x Extras
	if fixed != nil {
		x = *fixed
	} else {
		var err error
		if x, err = n.extras(ctx, rec.Kind, b); err != nil {
			return rec, err // stays pending: retried later
		}
	}
	m, ok := n.message(ctx, e, b, rec.Kind, false, rec.CreatedAt, x)
	rec.Attempts++
	if !ok {
		rec.Status, rec.Error = store.EmailGaveUp, "no recipient"
		_ = n.Svc.Store.UpdateEmail(ctx, rec)
		return rec, ErrSkipped
	}
	// series dates are loaded on every try and may change: no key then
	// (the provider refuses a key reused with another payload)
	if !strings.HasPrefix(rec.Kind, "series_") {
		m.IdempotencyKey = rec.ID
	}
	id, err := n.Sender.Send(ctx, m)
	if err != nil {
		rec.Status, rec.Error = store.EmailFailed, Redact(err.Error())
		var pe PermanentError
		if errors.As(err, &pe) || rec.Attempts >= store.MaxEmailAttempts {
			rec.Status = store.EmailGaveUp
		}
	} else {
		t := n.now().UTC()
		rec.Status, rec.Error, rec.ProviderID, rec.SentAt = store.EmailSent, "", id, &t
	}
	if uerr := n.Svc.Store.UpdateEmail(ctx, rec); uerr != nil && err == nil {
		err = uerr
	}
	return rec, err
}

// stillTrue: whether an email still describes the booking (a failed
// confirmation must not go out after the booking was cancelled).
func stillTrue(kind string, b store.Booking, now time.Time) bool {
	switch kind {
	case "confirmation", "request_accepted", "staff_new":
		return b.Status == store.Confirmed || kind == "staff_new" && (b.Status == store.Requested || b.PayMethod == store.PayTransfer && b.Status == store.PendingPayment)
	case "changed", "staff_changed":
		return b.Status == store.Confirmed || b.Status == store.Requested
	case "request_received":
		return b.Status == store.Requested
	case "transfer_details", "transfer_reminder":
		return b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer
	case "transfer_cancelled":
		return b.Status == store.Cancelled
	case "reminder":
		return b.Status == store.Confirmed && now.Before(b.Start)
	case "cancelled", "request_declined", "staff_cancelled", "series_cancelled":
		return b.Status == store.Cancelled
	case "series_confirmation", "series_changed":
		return b.Status != store.Cancelled
	case "thank_you":
		return b.Status == store.Confirmed && !now.Before(b.End)
	case "newsletter_confirm":
		return b.ManageToken != "" // the consent itself is checked by the retry
	}
	return false
}

// Retry sends failed and stuck emails again (attempts permitting) and
// sends due reminders. Call it every few minutes (the "emails" cron job).
func (n *Notifier) Retry(ctx context.Context) []error {
	ids, err := n.Svc.Store.VenueIDs(ctx)
	if err != nil {
		return []error{err}
	}
	var errs []error
	if err := n.trialReminders(ctx); err != nil {
		errs = append(errs, fmt.Errorf("trial reminders: %w", err))
	}
	if err := n.billingNotices(ctx); err != nil {
		errs = append(errs, fmt.Errorf("billing notices: %w", err))
	}
	for _, vid := range ids {
		if paid, err := n.Svc.Paid(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: plan: %w", vid, err))
			continue
		} else if !paid {
			continue
		}
		if err := n.retryVenue(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: retry: %w", vid, err))
		}
		if err := n.remind(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: reminders: %w", vid, err))
		}
		if err := n.thankYou(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: thank-you: %w", vid, err))
		}
		if err := n.summary(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: daily summary: %w", vid, err))
		}
	}
	return errs
}

func (n *Notifier) retryVenue(ctx context.Context, venueID string) error {
	open, err := n.Svc.Store.OpenEmails(ctx, venueID)
	if err != nil || len(open) == 0 {
		return err
	}
	e, err := n.Svc.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	now := n.now()
	for _, rec := range open {
		// a pending record younger than this may still be sending
		if rec.Attempts >= store.MaxEmailAttempts {
			rec.Status = store.EmailGaveUp
			_ = n.Svc.Store.UpdateEmail(ctx, rec)
			continue
		}
		if rec.Status == store.EmailPending && now.Sub(rec.CreatedAt) < 10*time.Minute {
			continue
		}
		if rec.Kind == "staff_daily" {
			date := strings.TrimPrefix(rec.ID, "day-"+venueID+"-")
			if date != now.In(e.Location()).Format("2006-01-02") || !Enabled(e.Venue(), "staff_daily") {
				rec.Status, rec.Error = store.EmailGaveUp, "outdated"
				_ = n.Svc.Store.UpdateEmail(ctx, rec)
				continue
			}
			if err := n.deliverSummary(ctx, e, rec, date); err != nil {
				slog.Warn("daily summary retry", "venue", venueID, "err", err)
			}
			continue
		}
		b, err := n.Svc.Store.GetBooking(ctx, rec.BookingID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err // try again next time
		}
		if err != nil || now.Sub(rec.CreatedAt) > 24*time.Hour || !stillTrue(rec.Kind, b, now) {
			rec.Status, rec.Error = store.EmailGaveUp, "outdated"
			_ = n.Svc.Store.UpdateEmail(ctx, rec)
			continue
		}
		if rec.Kind == "newsletter_confirm" {
			if ok, err := n.Svc.NewsletterPending(ctx, b); err != nil {
				return err
			} else if !ok {
				rec.Status, rec.Error = store.EmailGaveUp, "outdated"
				_ = n.Svc.Store.UpdateEmail(ctx, rec)
				continue
			}
		}
		if !Enabled(e.Venue(), rec.Kind) {
			rec.Status, rec.Error = store.EmailGaveUp, "switched off"
			_ = n.Svc.Store.UpdateEmail(ctx, rec)
			continue
		}
		if _, err := n.deliver(ctx, e, rec, b, nil); err != nil && !errors.Is(err, ErrSkipped) {
			slog.Warn("email retry", "kind", rec.Kind, "booking", b.ID, "err", err)
		}
	}
	return nil
}

// remind sends the reminders that are due: confirmed bookings starting
// within the venue's reminder time that were booked before it began.
func (n *Notifier) remind(ctx context.Context, venueID string) error {
	e, err := n.Svc.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	v := e.Venue()
	if !Enabled(v, "reminder") {
		return nil
	}
	lead := time.Duration(v.Emails.Reminder()) * time.Hour
	now := n.now()
	bs, err := n.Svc.Store.Bookings(ctx, venueID, now, now.Add(lead+time.Nanosecond)) // due when start-lead <= now
	if err != nil {
		return err
	}
	for _, b := range bs {
		// imported bookings: the guest booked elsewhere and heard from there
		if b.Status != store.Confirmed || !engine.ValidEmail(b.Email) || !b.CreatedAt.Before(b.Start.Add(-lead)) || b.Source != "" {
			continue
		}
		if _, err := n.Send(ctx, b, "reminder", reminderID(b)); err != nil &&
			!errors.Is(err, store.ErrConflict) && !errors.Is(err, ErrSkipped) && !errors.Is(err, ErrLimit) {
			slog.Warn("reminder", "booking", b.ID, "err", err)
		}
	}
	return nil
}

// Sample is an example booking for previews and test emails.
func Sample(e *engine.Engine, lang string, now time.Time) store.Booking {
	v := e.Venue()
	l := catalog[Lang(lang, v.DefaultLang)].Labels
	b := store.Booking{ID: "a1b2c3d4e5f6a7b8c9d0e1f2", VenueID: v.ID, Status: store.Confirmed, Name: l["sample_name"],
		Email: "guest@example.com", Phone: "+49 30 1234567", Notes: l["sample_notes"], Lang: lang, ManageToken: "example", Guests: 4}
	// next Saturday, 16:00 venue time
	loc := e.Location()
	d := now.In(loc)
	days := (int(time.Saturday) - int(d.Weekday()) + 7) % 7
	if days == 0 {
		days = 7
	}
	d = time.Date(d.Year(), d.Month(), d.Day(), 16, 0, 0, 0, loc).AddDate(0, 0, days)
	b.Start, b.End = d, d.Add(2*time.Hour)
	if len(v.Offers) > 0 {
		o := v.Offers[0]
		b.OfferID = o.ID
		b.Guests = max(o.MinGuests, min(4, o.MaxGuests))
		if len(o.Durations) > 0 {
			b.Duration = o.Durations[0]
			b.End = d.Add(time.Duration(o.Durations[0]) * time.Minute)
		}
		if q, err := e.Quote(o, b.Guests, b.Duration, engine.Selection{}, nil); err == nil {
			b.Lines, b.Price = q.Lines, q.Total
		}
		b.Deposit = o.Price.Deposit
	}
	b.Date = b.Start.Format("2006-01-02")
	return b
}

// Preview renders kind for an example booking; t and look (optional)
// replace the venue's saved text and look, so unsaved edits can be
// previewed.
func (n *Notifier) Preview(ctx context.Context, venueID, kind, lang string, t *engine.EmailTemplate, look *engine.EmailLook) (Rendered, error) {
	e, v, err := n.withTemplate(ctx, venueID, kind, t)
	if err != nil {
		return Rendered{}, err
	}
	if look != nil {
		if err := look.Validate(); err != nil {
			return Rendered{}, fmt.Errorf("%w: %w", booking.ErrInvalid, err)
		}
		v.Emails.Look = *look
	}
	b := Sample(e, lang, n.now())
	return RenderWith(v, e.Location(), b, kind, lang, false, n.withImage(v, sampleExtras(kind, b))), nil
}

// sampleExtras: three weekly dates, or a day with the sample booking.
func sampleExtras(kind string, b store.Booking) Extras {
	var x Extras
	if strings.HasPrefix(kind, "series_") {
		for i := 0; i < 3; i++ {
			o := b
			o.Start, o.End = b.Start.AddDate(0, 0, 7*i), b.End.AddDate(0, 0, 7*i)
			x.Series = append(x.Series, o)
		}
	}
	if kind == "staff_daily" {
		x.Day, x.Date = []store.Booking{b}, b.Start
	}
	if kind == "newsletter_confirm" {
		x.NewsletterURL = "https://example.com/newsletter" // a sample: goes nowhere
	}
	return x
}

// Test sends kind for an example booking to one address.
func (n *Notifier) Test(ctx context.Context, venueID, kind, lang, to string, t *engine.EmailTemplate, look *engine.EmailLook) error {
	if !engine.ValidEmail(to) {
		return fmt.Errorf("%w: no valid address to send the test to", booking.ErrInvalid)
	}
	e, v, err := n.withTemplate(ctx, venueID, kind, t)
	if err != nil {
		return err
	}
	if look != nil {
		if err := look.Validate(); err != nil {
			return fmt.Errorf("%w: %w", booking.ErrInvalid, err)
		}
		v.Emails.Look = *look
	}
	sb := Sample(e, lang, n.now())
	x := n.withImage(v, sampleExtras(kind, sb))
	img, inline := n.inlineImage(ctx, v)
	var atts []Attachment
	if inline {
		x.ImageURL = "cid:" + inlineImageID
		atts = []Attachment{img}
	}
	r := RenderWith(v, e.Location(), sb, kind, lang, true, x)
	if _, err = n.Sender.Send(ctx, Message{From: fromHeader(v.Name, n.From), To: []string{to}, ReplyTo: v.Emails.ReplyTo,
		Subject: r.Subject, HTML: r.HTML, Text: r.Text, Attachments: atts}); err != nil {
		return SendError{err}
	}
	return nil
}

func (n *Notifier) withTemplate(ctx context.Context, venueID, kind string, t *engine.EmailTemplate) (*engine.Engine, engine.Venue, error) {
	if !engine.IsEmailKind(kind) {
		return nil, engine.Venue{}, fmt.Errorf("%w: unknown email %q", booking.ErrInvalid, kind)
	}
	e, err := n.Svc.Engine(ctx, venueID)
	if err != nil {
		return nil, engine.Venue{}, err
	}
	v := e.Venue()
	if t != nil {
		ts := map[string]engine.EmailTemplate{}
		for k, x := range v.Emails.Templates {
			ts[k] = x
		}
		ts[kind] = *t
		v.Emails.Templates = ts
		probe := v
		if err := probe.Validate(); err != nil {
			return nil, v, fmt.Errorf("%w: %w", booking.ErrInvalid, err)
		}
	}
	return e, v, nil
}

// Resendable: the guest emails staff can send again for a booking in its
// current state.
func Resendable(b store.Booking, now time.Time) []string {
	var out []string
	for _, k := range []string{"confirmation", "request_received", "request_accepted", "changed", "cancelled", "request_declined", "reminder"} {
		if stillTrue(k, b, now) {
			out = append(out, k)
		}
	}
	return out
}

// thankYou sends the thank-you emails that are due: confirmed visits that
// ended the venue's delay ago (not older than a day beyond it, so switching
// the email on doesn't write to last month's guests).
func (n *Notifier) thankYou(ctx context.Context, venueID string) error {
	e, err := n.Svc.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	v := e.Venue()
	if !Enabled(v, "thank_you") {
		return nil
	}
	delay := time.Duration(v.Emails.ThankYou()) * time.Hour
	now := n.now()
	bs, err := n.Svc.Store.Bookings(ctx, venueID, now.Add(-delay-48*time.Hour), now)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if b.Status != store.Confirmed || b.Stage == store.StageNoShow || !engine.ValidEmail(b.Email) || b.End.After(now.Add(-delay)) || b.End.Before(now.Add(-delay-24*time.Hour)) {
			continue
		}
		if _, err := n.Send(ctx, b, "thank_you", "thx-"+b.ID); err != nil &&
			!errors.Is(err, store.ErrConflict) && !errors.Is(err, ErrSkipped) && !errors.Is(err, ErrLimit) {
			slog.Warn("thank-you", "booking", b.ID, "err", err)
		}
	}
	return nil
}

// summary sends the team's daily summary once a day, after the venue's
// summary hour (venue time).
func (n *Notifier) summary(ctx context.Context, venueID string) error {
	e, err := n.Svc.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	v := e.Venue()
	if !Enabled(v, "staff_daily") || len(v.Emails.StaffTo) == 0 {
		return nil
	}
	local := n.now().In(e.Location())
	if local.Hour() < v.Emails.Summary() {
		return nil
	}
	date := local.Format("2006-01-02")
	rec := store.Email{ID: "day-" + venueID + "-" + date, VenueID: venueID, Kind: "staff_daily", Status: store.EmailPending, CreatedAt: n.now().UTC()}
	if err := n.Svc.Store.InsertEmail(ctx, rec); errors.Is(err, store.ErrConflict) {
		return nil // sent (or being sent) today
	} else if err != nil {
		return err
	}
	if err := n.withinLimits(ctx, store.Booking{VenueID: venueID, ID: rec.ID}); err != nil {
		rec.Status, rec.Error = store.EmailGaveUp, err.Error()
		_ = n.Svc.Store.UpdateEmail(ctx, rec)
		return nil
	}
	return n.deliverSummary(ctx, e, rec, date)
}

func (n *Notifier) deliverSummary(ctx context.Context, e *engine.Engine, rec store.Email, date string) error {
	day, err := time.ParseInLocation("2006-01-02", date, e.Location())
	if err != nil {
		return err
	}
	// bookings of the business day (late ones may start after midnight)
	bs, err := n.Svc.Store.Bookings(ctx, rec.VenueID, day, day.Add(36*time.Hour))
	if err != nil {
		return err
	}
	var list []store.Booking
	for _, b := range bs {
		if b.Date == date && (b.Status == store.Confirmed || b.Status == store.Requested) {
			list = append(list, b)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Start.Before(list[j].Start) })
	m, ok := n.message(ctx, e, store.Booking{VenueID: rec.VenueID}, "staff_daily", false, rec.CreatedAt, Extras{Day: list, Date: day})
	rec.Attempts++
	if !ok {
		rec.Status, rec.Error = store.EmailGaveUp, "no recipient"
		return n.Svc.Store.UpdateEmail(ctx, rec)
	}
	// no idempotency key: the day's list may change between tries
	id, err := n.Sender.Send(ctx, m)
	if err != nil {
		rec.Status, rec.Error = store.EmailFailed, Redact(err.Error())
		var pe PermanentError
		if errors.As(err, &pe) || rec.Attempts >= store.MaxEmailAttempts {
			rec.Status = store.EmailGaveUp
		}
	} else {
		t := n.now().UTC()
		rec.Status, rec.Error, rec.ProviderID, rec.SentAt = store.EmailSent, "", id, &t
	}
	if uerr := n.Svc.Store.UpdateEmail(ctx, rec); uerr != nil && err == nil {
		err = uerr
	}
	return err
}

// FromHeader is the From line with a display name ("Name <addr>").
func FromHeader(name, addr string) string { return fromHeader(name, addr) }
