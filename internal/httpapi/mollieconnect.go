package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/connect"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// Mollie Connect: a venue connects its own Mollie account (Settings →
// Payments); guests then pay deposits online into it.

// MollieStatus: the venue's connection, for the admin.
type MollieStatus struct {
	// Available: Mollie Connect is set up on this server.
	Available bool `json:"available"`
	// Locked: this venue can't take deposits online: not in its plan
	// (Pro), or the website's demo. The admin shows what it would do.
	Locked      bool       `json:"locked,omitempty"`
	Connected   bool       `json:"connected"`
	Failed      bool       `json:"failed,omitempty"` // Mollie refused the token: reconnect
	OrgName     string     `json:"orgName,omitempty"`
	ProfileID   string     `json:"profileId,omitempty"`
	Testmode    bool       `json:"testmode,omitempty"`
	ConnectedAt *time.Time `json:"connectedAt,omitempty"`
	ConnectedBy string     `json:"connectedBy,omitempty"`
}

func (a *API) mollieStatus(w http.ResponseWriter, r *http.Request) {
	c := a.cfg.Connect
	venueID := r.PathValue("venue")
	out := MollieStatus{Available: c.On(), Locked: a.paymentsLocked(r.Context(), venueID)}
	if out.Available && !a.noConnect(venueID) {
		l, err := c.Link(r.Context(), r.PathValue("venue"))
		if err != nil && !errors.Is(err, connect.ErrNotConnected) {
			fail(w, err)
			return
		}
		if err == nil {
			out.Connected, out.Failed, out.OrgName, out.ProfileID, out.Testmode, out.ConnectedBy = l.FailedAt == nil, l.FailedAt != nil, l.OrgName, l.ProfileID, l.Testmode, l.ConnectedBy
			out.ConnectedAt = &l.ConnectedAt
		}
	}
	writeJSON(w, 200, out)
}

// paymentsLocked: the venue can't take deposits online: the website's
// demo, or a plan without them.
func (a *API) paymentsLocked(ctx context.Context, venueID string) bool {
	return a.noConnect(venueID) || a.svc.NeedFeature(ctx, venueID, booking.FeaturePayments) != nil
}

// noConnect: the website's demo and demo sessions don't take money.
func (a *API) noConnect(venueID string) bool {
	return venueID == "" || venueID == a.cfg.DemoVenue || store.IsSandbox(venueID)
}

func (a *API) mollieConnect(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	if !a.cfg.Connect.On() || a.noConnect(venueID) {
		writeJSON(w, 409, apiError{Code: "mollie_unavailable", Message: "Mollie Connect is not available here"})
		return
	}
	if err := a.svc.NeedFeature(r.Context(), venueID, booking.FeaturePayments); err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Lang string `json:"lang"`
	}
	_ = decode(r, &in)
	u, err := a.cfg.Connect.AuthURL(venueID, who(r).Email, in.Lang)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": u})
}

func (a *API) mollieDisconnect(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Connect == nil {
		writeJSON(w, 200, MollieStatus{})
		return
	}
	if err := a.cfg.Connect.Disconnect(r.Context(), r.PathValue("venue")); err != nil {
		fail(w, err)
		return
	}
	a.mollieStatus(w, r)
}

// mollieCallback: back from Mollie; on to the admin's settings (where
// the connection is shown), ?mollie= saying how it went.
func (a *API) mollieCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	result := "connected"
	switch {
	case !a.cfg.Connect.On():
		result = "error"
	case q.Get("error") != "":
		result = "declined"
		if q.Get("error") != "access_denied" {
			result = "error"
			slog.Warn("mollie connect: refused", "error", q.Get("error"), "description", q.Get("error_description"))
		}
	default:
		if venueID, err := a.cfg.Connect.Finish(r.Context(), q.Get("code"), q.Get("state")); err != nil {
			slog.Error("mollie connect: finish", "venue", venueID, "err", err)
			result = "error"
			if strings.Contains(err.Error(), "profile") {
				result = "no_profile"
			}
		}
	}
	app := strings.TrimRight(a.cfg.AppURL, "/")
	if app == "" {
		app = "/app"
	}
	http.Redirect(w, r, app+"/?mollie="+url.QueryEscape(result)+"#settings/general", http.StatusSeeOther)
}

// payDeposit: the guest pays the deposit online. With Mollie Connect the
// answer carries the checkout URL (the guest comes back to returnUrl); in
// development payments are simulated.
func (a *API) payDeposit(w http.ResponseWriter, r *http.Request) {
	if a.cfg.SimulatePayments {
		a.simulatePay(w, r)
		return
	}
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden
	}
	if err != nil {
		fail(w, err)
		return
	}
	if b.Status != store.PendingPayment || b.PayMethod == store.PayTransfer || b.Deposit <= 0 {
		writeJSON(w, 409, apiError{Code: "wrong_state", Message: "nothing to pay online for this booking"})
		return
	}
	if !a.cfg.Connect.Connected(r.Context(), b.VenueID) || a.svc.NeedFeature(r.Context(), b.VenueID, booking.FeaturePayments) != nil {
		writeJSON(w, 404, apiError{Code: "not_found", Message: "this venue takes no online payments"})
		return
	}
	var in struct {
		ReturnURL string `json:"returnUrl"`
	}
	_ = decode(r, &in)
	ret, err := url.Parse(in.ReturnURL)
	if err != nil || ret.Scheme != "https" && !(ret.Scheme == "http" && (ret.Hostname() == "localhost" || ret.Hostname() == "127.0.0.1")) || ret.Host == "" {
		bad(w, "returnUrl: the https page the guest booked on")
		return
	}
	// back on the page: the widget picks the booking up from the address
	rq := ret.Query()
	rq.Set("paid_booking", b.ID)
	ret.RawQuery = rq.Encode()
	e, err := a.svc.Engine(r.Context(), b.VenueID)
	if err != nil {
		fail(w, err)
		return
	}
	v := e.Venue()
	offer, _ := e.Offer(b.OfferID)
	desc := v.Name + " – " + offer.Name.Get(b.Lang) + " " + b.Start.In(e.Location()).Format("02.01.2006 15:04")
	locale := map[string]string{"de": "de_DE", "fr": "fr_FR", "en": "en_US"}[b.Lang]
	hook := strings.TrimRight(a.cfg.PublicURL, "/") + "/v1/mollie/deposits?venue=" + url.QueryEscape(b.VenueID)
	checkout, err := a.cfg.Connect.Deposit(r.Context(), b, currencyOf(v), desc, locale, ret.String(), hook)
	if err != nil {
		slog.Error("mollie connect: deposit", "booking", b.ID, "err", err)
		writeJSON(w, 502, apiError{Code: "payment_unavailable", Message: "the payment could not be started; please try again"})
		return
	}
	writeJSON(w, 200, map[string]string{"checkoutUrl": checkout})
}

// currencyOf: the venue's currency (prices are in euros).
func currencyOf(engine.Venue) string { return "EUR" }

// mollieDeposit: Mollie's webhook for a deposit (only the id; the status
// comes from the venue's account). Paid: the booking is confirmed.
func (a *API) mollieDeposit(w http.ResponseWriter, r *http.Request) {
	venueID, id := r.URL.Query().Get("venue"), r.FormValue("id")
	if a.cfg.Connect == nil || venueID == "" || !strings.HasPrefix(id, "tr_") {
		w.WriteHeader(200) // nothing for us
		return
	}
	status, bookingID, err := a.cfg.Connect.Payment(r.Context(), venueID, id)
	if err != nil {
		slog.Error("mollie connect: webhook", "venue", venueID, "payment", id, "err", err)
		w.WriteHeader(500) // Mollie retries
		return
	}
	if status != "paid" || bookingID == "" {
		w.WriteHeader(200) // open, expired, failed, canceled: the hold runs out by itself
		return
	}
	before, err := a.svc.Store.GetBooking(r.Context(), bookingID)
	if err != nil || before.VenueID != venueID {
		w.WriteHeader(200)
		return
	}
	b, err := a.svc.ConfirmPayment(r.Context(), bookingID, id)
	switch {
	case errors.Is(err, booking.ErrWrongState), errors.Is(err, booking.ErrUnavailable):
		// cancelled meanwhile, or the slot is gone after the hold ran out:
		// the money goes back
		slog.Warn("mollie connect: paid but not bookable, refunding", "booking", bookingID, "err", err)
		before.PaymentID, before.RefundDue = id, before.Deposit
		a.refundDeposit(r.Context(), before)
	case err != nil:
		slog.Error("mollie connect: confirm", "booking", bookingID, "err", err)
		w.WriteHeader(500)
		return
	case before.Status == store.PendingPayment:
		a.notify(r.Context(), notify.Paid, b, engine.Online, before.Status, true)
	}
	w.WriteHeader(200)
}

// refundDeposit pays a cancelled booking's deposit back through the
// venue's Mollie account (best effort: staff see the amount due).
func (a *API) refundDeposit(ctx context.Context, b store.Booking) {
	if a.cfg.Connect == nil || b.RefundDue <= 0 || !strings.HasPrefix(b.PaymentID, "tr_") {
		return
	}
	e, err := a.svc.Engine(ctx, b.VenueID)
	if err != nil {
		return
	}
	if err := a.cfg.Connect.Refund(ctx, b, currencyOf(e.Venue())); err != nil {
		slog.Error("mollie connect: refund", "booking", b.ID, "err", err)
		return
	}
	slog.Info("mollie connect: refunded", "booking", b.ID, "amount", b.RefundDue)
	// paid back: nothing left for staff to pay out
	if cur, err := a.svc.Store.GetBooking(ctx, b.ID); err == nil && cur.RefundDue > 0 {
		cur.RefundDue = 0
		if err := a.svc.Store.UpdateBooking(ctx, cur, "refund_due"); err != nil {
			slog.Error("mollie connect: refund recorded", "booking", b.ID, "err", err)
		}
	}
}
