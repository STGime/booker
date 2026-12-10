package httpapi

import (
	"net/http"
	"time"

	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/booking"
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
}

func (a *API) billingView(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	p, err := a.svc.Plan(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, BillingView{Access: booking.AccessOf(p, a.svc.Now()), Plan: p.Plan, Tier: p.Tier, TrialEnds: p.TrialEnds,
		PaidUntil: p.PaidUntil, CanceledAt: p.CanceledAt, Subscribed: p.MollieSubscription != "", Tiers: billing.Tiers, Online: a.cfg.Mollie != nil})
}
