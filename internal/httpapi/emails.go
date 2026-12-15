package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// emailGuest: staff actions email the guest unless ?notify=0.
func emailGuest(r *http.Request) bool { return r.URL.Query().Get("notify") != "0" }

// notify sends the emails for an event in the background: the response
// doesn't wait for the email provider. Failures are logged on the booking
// and retried by the emails cron job.
func (a *API) notify(ctx context.Context, ev notify.Event, b store.Booking, by engine.Channel, before store.Status, guest bool) {
	a.fireHooks(ctx, b.VenueID, hookEvent(ev, before), b.ID)
	a.audit(ctx, auditAction(ev, b, by, before), actor(ctx, by), b)
	// booked straight onto a bank transfer (no online payment): the guest
	// gets the bank details
	if ev == notify.Booked && b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer {
		ev = notify.TransferChosen
	}
	a.pushTeam(ctx, notify.PushKind(notify.Kinds(ev, b, by, before, true), b), b)
	// a cancelled paid deposit goes back through the venue's Mollie account
	if ev == notify.Cancelled && before != store.Cancelled && b.RefundDue > 0 && a.cfg.Connect != nil {
		a.mails.Add(1)
		go func() {
			defer a.mails.Done()
			a.refundDeposit(context.WithoutCancel(ctx), b)
		}()
	}
	n := a.cfg.Notifier
	if n == nil {
		return
	}
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		n.Notify(context.WithoutCancel(ctx), ev, b, by, before, guest)
	}()
}

// notifySeries sends the one email about a recurring booking, about its
// first date that worked.
func (a *API) notifySeries(r *http.Request, ev notify.Event, res booking.SeriesResult, id string) {
	a.seriesHooks(r.Context(), ev, res)
	var only []string
	if ev == notify.SeriesCancelled {
		only = res.CancelledIDs()
	}
	n := a.cfg.Notifier
	if n == nil {
		return
	}
	var first string
	for _, o := range res.Occurrences {
		if o.Error == "" && o.BookingID != "" {
			first = o.BookingID
			break
		}
	}
	if first == "" {
		return
	}
	guest := emailGuest(r)
	ctx := context.WithoutCancel(r.Context())
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		b, err := a.svc.Store.GetBooking(ctx, first)
		if err != nil {
			return
		}
		var dates []store.Booking
		for _, oid := range only {
			if x, err := a.svc.Store.GetBooking(ctx, oid); err == nil {
				dates = append(dates, x)
			}
		}
		if len(only) > 0 && len(dates) > 0 {
			b = dates[0]
		}
		n.NotifySeries(ctx, ev, b, guest, id, dates)
	}()
}

// WaitEmails waits for background sends (tests, shutdown).
func (a *API) WaitEmails() { a.mails.Wait() }

func (a *API) notifier(w http.ResponseWriter) (*notify.Notifier, bool) {
	if a.cfg.Notifier == nil {
		writeJSON(w, 503, apiError{Code: "email_disabled", Message: "email is not set up"})
		return nil, false
	}
	return a.cfg.Notifier, true
}

// EmailDefaults: what the admin's email editor needs.
type EmailDefaults struct {
	Kinds        []string                          `json:"kinds"`
	Langs        []string                          `json:"langs"`
	Placeholders []string                          `json:"placeholders"`
	OffByDefault []string                          `json:"offByDefault"`
	Defaults     map[string]map[string]notify.Text `json:"defaults"`
}

func (a *API) emailDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, EmailDefaults{Kinds: engine.EmailKinds, Langs: engine.EmailLangs,
		Placeholders: notify.Placeholders, Defaults: notify.Defaults(), OffByDefault: []string{"staff_daily", "thank_you"}})
}

type emailDraft struct {
	Kind     string                `json:"kind"`
	Lang     string                `json:"lang"`
	Template *engine.EmailTemplate `json:"template"`
	// Look: an unsaved email look to preview
	Look *engine.EmailLook `json:"look"`
	// To: test recipient; only for the developer admin token (signed-in
	// users get the test at their own address).
	To string `json:"to"`
}

func (a *API) emailPreview(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var d emailDraft
	if err := decode(r, &d); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	out, err := n.Preview(r.Context(), r.PathValue("venue"), d.Kind, notify.Lang(d.Lang, "en"), d.Template, d.Look)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) emailTest(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var d emailDraft
	if err := decode(r, &d); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	p := who(r)
	to := p.Email
	if p.Dev {
		to = d.To
	}
	err := n.Test(r.Context(), r.PathValue("venue"), d.Kind, notify.Lang(d.Lang, "en"), to, d.Template, d.Look)
	var se notify.SendError
	if errors.As(err, &se) {
		writeJSON(w, 502, apiError{Code: "email_failed", Message: notify.Redact(err.Error())})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"to": to})
}

// BookingEmails: a booking's email log and the emails staff can send again.
type BookingEmails struct {
	Emails     []store.Email `json:"emails"`
	Resendable []string      `json:"resendable"`
}

func (a *API) bookingEmails(w http.ResponseWriter, r *http.Request) {
	b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	es, err := a.svc.Store.BookingEmails(r.Context(), b.VenueID, b.ID)
	if err != nil {
		fail(w, err)
		return
	}
	var resend []string
	if engine.ValidEmail(b.Email) {
		resend = notify.Resendable(b, time.Now())
	}
	writeJSON(w, 200, BookingEmails{Emails: append([]store.Email{}, es...), Resendable: append([]string{}, resend...)})
}

func (a *API) resendEmail(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var in struct {
		Kind string `json:"kind"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	allowed := false
	for _, k := range notify.Resendable(b, time.Now()) {
		allowed = allowed || k == in.Kind
	}
	if !allowed || !engine.ValidEmail(b.Email) {
		writeJSON(w, 409, apiError{Code: "wrong_state", Message: "this email does not fit the booking (or it has no email address)"})
		return
	}
	rec, err := n.Send(r.Context(), b, in.Kind, "")
	if errors.Is(err, notify.ErrSkipped) {
		writeJSON(w, 409, apiError{Code: "email_off", Message: "this email is switched off in the settings"})
		return
	}
	if errors.Is(err, notify.ErrNotPaid) {
		writeJSON(w, 402, apiError{Code: "plan_required", Message: "emails are sent on a paid plan"})
		return
	}
	if errors.Is(err, notify.ErrLimit) {
		writeJSON(w, 429, apiError{Code: "email_limit", Message: err.Error()})
		return
	}
	if err != nil && rec.ID == "" {
		fail(w, err)
		return
	}
	// a failed send is logged and retried: report the record either way
	writeJSON(w, 200, rec)
}
