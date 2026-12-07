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
	case Cancelled:
		if before == store.Cancelled {
			return nil
		}
		switch {
		case before == store.PendingPayment:
			// an unpaid hold: nothing was confirmed
		case before == store.Requested && by == engine.Staff:
			g = "request_declined"
		default:
			g = "cancelled"
		}
		if by == engine.Online && before != store.PendingPayment {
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
		if _, err := n.Send(ctx, b, k, ""); err != nil && !errors.Is(err, ErrSkipped) {
			slog.Warn("email", "kind", k, "booking", b.ID, "err", err)
		}
	}
}

// ErrSkipped: the email is switched off or has no recipient.
var ErrSkipped = errors.New("email not sent: switched off or no recipient")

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
	e, err := n.Svc.Engine(ctx, b.VenueID)
	if err != nil {
		return store.Email{}, err
	}
	v := e.Venue()
	if _, _, ok := n.recipients(v, b, kind); !ok || v.Emails.Templates[kind].Off {
		return store.Email{}, ErrSkipped
	}
	if err := n.withinLimits(ctx, b); err != nil {
		return store.Email{}, err
	}
	if id == "" {
		id = newID()
	}
	rec := store.Email{ID: id, VenueID: b.VenueID, BookingID: b.ID, Kind: kind, Status: store.EmailPending, CreatedAt: n.now().UTC()}
	if err := n.Svc.Store.InsertEmail(ctx, rec); err != nil {
		return store.Email{}, err
	}
	return n.deliver(ctx, e, rec, b)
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

func (n *Notifier) message(e *engine.Engine, b store.Booking, kind string, test bool, stamp time.Time) (Message, bool) {
	v := e.Venue()
	to, replyTo, ok := n.recipients(v, b, kind)
	lang := Lang(b.Lang, v.DefaultLang)
	if strings.HasPrefix(kind, "staff_") {
		lang = Lang(v.DefaultLang, "")
	}
	r := Render(v, e.Location(), b, kind, lang, test)
	m := Message{From: fromHeader(v.Name, n.From), To: to, ReplyTo: replyTo, Subject: r.Subject, HTML: r.HTML, Text: r.Text}
	switch kind {
	case "confirmation", "request_accepted", "changed", "reminder":
		if b.Status == store.Confirmed {
			m.Attachments = []Attachment{{Filename: "booking.ics", ContentType: "text/calendar", Content: calendar(v, b, lang, stamp)}}
		}
	}
	return m, ok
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

func (n *Notifier) deliver(ctx context.Context, e *engine.Engine, rec store.Email, b store.Booking) (store.Email, error) {
	// the same message on every try (the provider's idempotency key
	// rejects a different payload)
	m, ok := n.message(e, b, rec.Kind, false, rec.CreatedAt)
	rec.Attempts++
	if !ok {
		rec.Status, rec.Error = store.EmailGaveUp, "no recipient"
		_ = n.Svc.Store.UpdateEmail(ctx, rec)
		return rec, ErrSkipped
	}
	m.IdempotencyKey = rec.ID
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
		return b.Status == store.Confirmed || kind == "staff_new" && b.Status == store.Requested
	case "changed", "staff_changed":
		return b.Status == store.Confirmed || b.Status == store.Requested
	case "request_received":
		return b.Status == store.Requested
	case "reminder":
		return b.Status == store.Confirmed && now.Before(b.Start)
	case "cancelled", "request_declined", "staff_cancelled":
		return b.Status == store.Cancelled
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
	for _, vid := range ids {
		if err := n.retryVenue(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: retry: %w", vid, err))
		}
		if err := n.remind(ctx, vid); err != nil {
			errs = append(errs, fmt.Errorf("%s: reminders: %w", vid, err))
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
		b, err := n.Svc.Store.GetBooking(ctx, rec.BookingID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err // try again next time
		}
		if err != nil || now.Sub(rec.CreatedAt) > 24*time.Hour || !stillTrue(rec.Kind, b, now) {
			rec.Status, rec.Error = store.EmailGaveUp, "outdated"
			_ = n.Svc.Store.UpdateEmail(ctx, rec)
			continue
		}
		if _, err := n.deliver(ctx, e, rec, b); err != nil && !errors.Is(err, ErrSkipped) {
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
	if v.Emails.Templates["reminder"].Off {
		return nil
	}
	lead := time.Duration(v.Emails.Reminder()) * time.Hour
	now := n.now()
	bs, err := n.Svc.Store.Bookings(ctx, venueID, now, now.Add(lead+time.Nanosecond)) // due when start-lead <= now
	if err != nil {
		return err
	}
	for _, b := range bs {
		if b.Status != store.Confirmed || !engine.ValidEmail(b.Email) || !b.CreatedAt.Before(b.Start.Add(-lead)) {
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

// Preview renders kind for an example booking; t (optional) replaces the
// venue's saved text, so unsaved edits can be previewed.
func (n *Notifier) Preview(ctx context.Context, venueID, kind, lang string, t *engine.EmailTemplate) (Rendered, error) {
	e, v, err := n.withTemplate(ctx, venueID, kind, t)
	if err != nil {
		return Rendered{}, err
	}
	return Render(v, e.Location(), Sample(e, lang, n.now()), kind, lang, false), nil
}

// Test sends kind for an example booking to one address.
func (n *Notifier) Test(ctx context.Context, venueID, kind, lang, to string, t *engine.EmailTemplate) error {
	if !engine.ValidEmail(to) {
		return fmt.Errorf("%w: no valid address to send the test to", booking.ErrInvalid)
	}
	e, v, err := n.withTemplate(ctx, venueID, kind, t)
	if err != nil {
		return err
	}
	r := Render(v, e.Location(), Sample(e, lang, n.now()), kind, lang, true)
	if _, err = n.Sender.Send(ctx, Message{From: fromHeader(v.Name, n.From), To: []string{to}, ReplyTo: v.Emails.ReplyTo,
		Subject: r.Subject, HTML: r.HTML, Text: r.Text}); err != nil {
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
