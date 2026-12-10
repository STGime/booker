package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/notify"
)

// BillingView is what a venue's admins see about its plan and payments.
type BillingView struct {
	Access     booking.Access `json:"access"`
	Plan       string         `json:"plan"` // trial | paid
	Tier       string         `json:"tier,omitempty"`
	TrialEnds  *time.Time     `json:"trialEnds,omitempty"`
	PaidUntil  *time.Time     `json:"paidUntil,omitempty"`
	CanceledAt *time.Time     `json:"canceledAt,omitempty"`
	// Subscribed: paid by Mollie subscription (else trial, or paid set by
	// the platform).
	Subscribed bool           `json:"subscribed"`
	Tiers      []billing.Tier `json:"tiers"`
	// Online: payments through Mollie are set up on this server.
	Online bool `json:"online"`
	// Payments: the venue's payments, newest first (the last 24).
	Payments []BillingPaymentView `json:"payments"`
}

// BillingPaymentView: one payment as the venue sees it.
type BillingPaymentView struct {
	ID        string     `json:"id"`
	Purpose   string     `json:"purpose"`
	Tier      string     `json:"tier"`
	Amount    int        `json:"amount"`
	Currency  string     `json:"currency"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"createdAt"`
	PaidAt    *time.Time `json:"paidAt,omitempty"`
}

func (a *API) billingView(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	p, err := a.svc.Plan(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	ps, err := a.svc.Store.VenueBillingPayments(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	out := BillingView{Access: booking.AccessOf(p, a.svc.Now()), Plan: p.Plan, Tier: p.Tier, TrialEnds: p.TrialEnds, PaidUntil: p.PaidUntil,
		CanceledAt: p.CanceledAt, Subscribed: p.MollieSubscription != "", Tiers: billing.Tiers, Online: a.cfg.Billing.Online(), Payments: []BillingPaymentView{}}
	for _, x := range ps {
		if len(out.Payments) == 24 {
			break
		}
		if x.Purpose == billing.PurposeMethod || x.Status == "open" && a.svc.Now().Sub(x.CreatedAt) > time.Hour {
			continue // setting up a method, abandoned checkouts
		}
		out.Payments = append(out.Payments, BillingPaymentView{ID: x.ID, Purpose: x.Purpose, Tier: x.Tier, Amount: x.Amount, Currency: x.Currency,
			Status: x.Status, CreatedAt: x.CreatedAt, PaidAt: x.PaidAt})
	}
	writeJSON(w, 200, out)
}

func (a *API) payer(r *http.Request) billing.Payer {
	p := who(r)
	return billing.Payer{Email: p.Email, Lang: r.URL.Query().Get("lang")}
}

func billingFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrOffline):
		writeJSON(w, 503, apiError{Code: "billing_offline", Message: err.Error()})
	case errors.Is(err, billing.ErrWrongState):
		writeJSON(w, 409, apiError{Code: "wrong_state", Message: err.Error()})
	case errors.Is(err, billing.ErrUnknownTier):
		bad(w, err.Error())
	default:
		slog.Error("billing", "err", err)
		fail(w, err)
	}
}

func (a *API) billingCheckout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tier string `json:"tier"`
		Lang string `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	pay := a.payer(r)
	pay.Lang = in.Lang
	url, err := a.cfg.Billing.Checkout(r.Context(), r.PathValue("venue"), in.Tier, pay)
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *API) billingPayNow(w http.ResponseWriter, r *http.Request) {
	url, err := a.cfg.Billing.PayNow(r.Context(), r.PathValue("venue"), a.payer(r))
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *API) billingMethod(w http.ResponseWriter, r *http.Request) {
	url, err := a.cfg.Billing.UpdateMethod(r.Context(), r.PathValue("venue"), a.payer(r))
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *API) billingCancel(w http.ResponseWriter, r *http.Request) {
	if _, err := a.cfg.Billing.Cancel(r.Context(), r.PathValue("venue")); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

func (a *API) billingResume(w http.ResponseWriter, r *http.Request) {
	if _, err := a.cfg.Billing.Resume(r.Context(), r.PathValue("venue")); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

// mollieID: a payment id as Mollie writes them.
var mollieID = regexp.MustCompile(`^tr_[A-Za-z0-9]{4,40}$`)

// mollieWebhook: Mollie posts an id (form field "id"). Always 200: Mollie
// retries anything else, and an id that isn't ours changes nothing.
func (a *API) mollieWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	id := ""
	if err := r.ParseForm(); err == nil {
		id = r.PostForm.Get("id")
	}
	if !a.mollieLim.allow(a.clientIP(r)) {
		w.WriteHeader(429)
		return
	}
	if mollieID.MatchString(id) && a.cfg.Billing.Online() {
		if err := a.cfg.Billing.Webhook(context.WithoutCancel(r.Context()), id); err != nil {
			slog.Error("billing webhook", "id", id, "err", err)
			w.WriteHeader(500) // Mollie retries (state changes are idempotent)
			return
		}
	}
	w.WriteHeader(200)
}

// billingNotify emails a venue's admins (platform email).
func (a *API) billingNotify(ctx context.Context, venueID, kind string) {
	e, err := a.svc.Engine(ctx, venueID)
	if err != nil {
		return
	}
	v := e.Venue()
	ms, err := a.svc.Members(ctx, venueID)
	if err != nil {
		return
	}
	loc, _ := time.LoadLocation(v.TimeZone)
	d := notify.PlatformData{Venue: v.Name, Loc: loc}
	if p, err := a.svc.Plan(ctx, venueID); err == nil {
		d.LockAt = booking.AccessOf(p, a.svc.Now()).LockAt
	}
	for _, m := range ms {
		if m.Role == booking.RoleAdmin {
			a.sendPlatform(ctx, kind, v.DefaultLang, m.Email, venueID, d)
		}
	}
}
