package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	altcha "github.com/altcha-org/altcha-lib-go/v2"
)

// Use case #64, Find my booking: a guest who lost the link types their
// email address in the widget; each of their upcoming bookings at the
// venue is emailed to that address (manage_link) with its manage link.
// The answer is the same whether there are bookings or not. A robot check
// (GET …/challenge?for=find), then limits per client address and per
// address and venue.

func (a *API) findBooking(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	var in struct {
		Email string         `json:"email"`
		Proof altcha.Payload `json:"proof"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !engine.ValidEmail(email) {
		writeJSON(w, 400, apiError{Code: "invalid_email", Message: "an email address is needed"})
		return
	}
	if why := a.cfg.Robot.Verify(r.Context(), in.Proof, venueID+"/find"); why != "" {
		writeJSON(w, 403, apiError{Code: "robot_check", Message: "the robot check failed (" + why + "); fetch a new challenge"})
		return
	}
	if !a.findIP.allow(a.clientIP(r)) || !a.findAddr.allow(venueID+"|"+email) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "please try again later"})
		return
	}
	a.cfg.Robot.Record()
	// the same answer either way; the emails go in the background
	ctx := r.Context()
	e, err := a.svc.Engine(ctx, venueID)
	if err != nil {
		fail(w, err)
		return
	}
	bs, err := a.svc.Store.GuestBookings(ctx, venueID, booking.GuestKey(store.Booking{Email: email}, e.Venue().Contact.Country))
	if err != nil {
		fail(w, err)
		return
	}
	now := a.svc.Now()
	day := now.UTC().Format("2006-01-02")
	var found []store.Booking
	for _, b := range bs {
		if !strings.EqualFold(strings.TrimSpace(b.Email), email) || !b.End.After(now) || b.ManageToken == "" ||
			b.Status != store.Confirmed && b.Status != store.Requested && b.Status != store.PendingPayment {
			continue
		}
		found = append(found, b)
		if len(found) == 10 {
			break
		}
	}
	// without a manage page there is no link to send
	if n := a.cfg.Notifier; n != nil && len(found) > 0 && e.Venue().ManagePage(a.cfg.PublicURL) != "" {
		a.mails.Add(1)
		go func() {
			defer a.mails.Done()
			ctx := r.Context()
			for _, b := range found {
				// once per booking and day, however often someone asks
				if _, err := n.Send(context.WithoutCancel(ctx), b, "manage_link", "find-"+b.ID+"-"+day); err != nil &&
					!errors.Is(err, store.ErrConflict) && !errors.Is(err, notify.ErrSkipped) && !errors.Is(err, notify.ErrNotPaid) {
					slog.Warn("find booking: email", "venue", venueID, "booking", b.ID, "err", err)
				}
			}
		}()
	}
	writeJSON(w, 202, map[string]string{"status": "sent_if_found"})
}
