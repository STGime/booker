package billing_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/billing/mollietest"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

var ctx = context.Background()

type rig struct {
	svc   *booking.Service
	bill  *billing.Service
	mol   *mollietest.Fake
	now   time.Time
	mails []string
	paid  []store.BillingPayment
	venue string
	payer billing.Payer
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{mol: mollietest.New(),
		now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), venue: "schwarzlicht-insel", payer: billing.Payer{Email: "owner@x.test", Lang: "de"}}
	r.svc = booking.New(store.NewMemory())
	r.svc.Now = func() time.Time { return r.now }
	if err := r.svc.SetVenue(ctx, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	end := r.now.Add(-time.Hour) // trial over: frozen
	if err := r.svc.Store.PutPlan(ctx, store.Plan{ID: r.venue, Plan: store.PlanTrial, TrialEnds: &end}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(r.mol)
	t.Cleanup(ts.Close)
	r.bill = &billing.Service{Svc: r.svc, Mollie: mollie.NewClient(mollie.Config{APIKey: "test_x", Env: mollie.EnvTest, BaseURL: ts.URL}),
		WebhookURL: "https://api.test/v1/billing/mollie", ReturnURL: "https://app.test/app/",
		Notify: func(_ context.Context, v, kind string) { r.mails = append(r.mails, kind) },
		Paid:   func(_ context.Context, p store.BillingPayment) { r.paid = append(r.paid, p) }}
	return r
}

func (r *rig) plan(t *testing.T) store.Plan {
	t.Helper()
	p, err := r.svc.Plan(ctx, r.venue)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (r *rig) lastPayment() string { return r.mol.LastPayment() }

func TestSubscriptionLifecycle(t *testing.T) {
	r := setup(t)
	if _, err := r.bill.Checkout(ctx, r.venue, "gold", r.payer); err != billing.ErrUnknownTier {
		t.Fatalf("unknown tier: %v", err)
	}
	url, err := r.bill.Checkout(ctx, r.venue, "basic", r.payer)
	if err != nil || url != "https://mollie.test/checkout" {
		t.Fatalf("checkout: %q %v", url, err)
	}
	first := r.lastPayment()
	if p := r.mol.Payments[first]; p.Amount.Value != "29.00" || p.SequenceType != mollie.SequenceTypeFirst || p.Metadata["venue"] != r.venue {
		t.Fatalf("first payment: %+v", p)
	}
	// abandoned: nothing changes
	r.mol.Set(first, "expired", "")
	if err := r.bill.Webhook(ctx, first); err != nil || r.plan(t).Plan != store.PlanTrial {
		t.Fatalf("expired: %v %+v", err, r.plan(t))
	}

	// paid: the subscription starts a month later, the venue is open
	r.bill.Checkout(ctx, r.venue, "basic", r.payer)
	first = r.lastPayment()
	r.mol.Set(first, "paid", "mdt_1")
	for i := 0; i < 2; i++ { // twice: once
		if err := r.bill.Webhook(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	p := r.plan(t)
	if p.Plan != store.PlanPaid || p.Tier != "basic" || p.MollieSubscription == "" || p.MollieMandate != "mdt_1" || p.TrialEnds != nil ||
		p.PaidUntil == nil || p.PaidUntil.Format("2006-01-02") != "2027-01-09" || !booking.AccessOf(p, r.now).Open() {
		t.Fatalf("after checkout: %+v %v", p, p.PaidUntil)
	}
	if len(r.paid) != 1 || r.paid[0].Purpose != "checkout" || r.paid[0].Amount != 2900 || r.paid[0].PayerEmail != "owner@x.test" {
		t.Fatalf("paid hook: %+v", r.paid)
	}
	if sub := r.mol.Subs[p.MollieSubscription]; sub.StartDate != "2027-01-10" || sub.MandateID != "mdt_1" || sub.Amount.Value != "29.00" {
		t.Fatalf("subscription: %+v", sub)
	}
	// a second checkout while it runs: refused
	if _, err := r.bill.Checkout(ctx, r.venue, "pro", r.payer); err != billing.ErrWrongState {
		t.Fatalf("second checkout: %v", err)
	}

	// a month later: charged
	r.now = r.now.AddDate(0, 1, 0)
	ch := r.mol.Charge(p.MollieSubscription, "paid")
	if err := r.bill.Webhook(ctx, ch); err != nil {
		t.Fatal(err)
	}
	if p = r.plan(t); p.PaidUntil.Format("2006-01-02") != "2027-02-09" || len(r.paid) != 2 || r.paid[1].Purpose != "recurring" || r.paid[1].PayerEmail != "owner@x.test" {
		t.Fatalf("renewed: %+v %+v", p.PaidUntil, r.paid)
	}

	// the next charge fails: past due, an email right away
	r.now = r.now.AddDate(0, 1, 0)
	ch = r.mol.Charge(p.MollieSubscription, "failed")
	r.bill.Webhook(ctx, ch)
	r.bill.Webhook(ctx, ch)
	p = r.plan(t)
	if p.PastDueSince == nil || len(r.mails) != 1 || r.mails[0] != "platform_payment_failed" || booking.AccessOf(p, r.now).State != booking.AccessGrace {
		t.Fatalf("failed: %+v %v", p, r.mails)
	}
	if _, err := r.bill.UpdateMethod(ctx, r.venue, r.payer); err != billing.ErrWrongState {
		t.Fatalf("new method while overdue: %v", err)
	}
	// pay now with a new card: a new subscription on it, the old one ends
	old := p.MollieSubscription
	if _, err := r.bill.PayNow(ctx, r.venue, r.payer); err != nil {
		t.Fatal(err)
	}
	pn := r.lastPayment()
	r.mol.Set(pn, "paid", "mdt_2")
	if err := r.bill.Webhook(ctx, pn); err != nil {
		t.Fatal(err)
	}
	p = r.plan(t)
	if p.PastDueSince != nil || p.MollieSubscription == old || p.MollieMandate != "mdt_2" || r.mol.Subs[old].Status != "canceled" || len(r.paid) != 3 {
		t.Fatalf("pay now: %+v", p)
	}
	// a late success of the old charge is refunded
	late := r.mol.Charge(old, "paid")
	r.bill.Webhook(ctx, late)
	if len(r.mol.Refunds) != 1 || r.mol.Refunds[0] != late || len(r.paid) != 3 {
		t.Fatalf("late charge: %v", r.mol.Refunds)
	}

	// a new payment method: nothing charged, the subscription moves
	if _, err := r.bill.UpdateMethod(ctx, r.venue, r.payer); err != nil {
		t.Fatal(err)
	}
	pm := r.lastPayment()
	if r.mol.Payments[pm].Amount.Value != "0.00" {
		t.Fatalf("method payment: %+v", r.mol.Payments[pm])
	}
	r.mol.Set(pm, "paid", "mdt_3")
	r.bill.Webhook(ctx, pm)
	if p = r.plan(t); p.MollieMandate != "mdt_3" || r.mol.Subs[p.MollieSubscription].MandateID != "mdt_3" || len(r.paid) != 3 {
		t.Fatalf("method: %+v", p)
	}

	// cancel: open until the paid period ends, then frozen; resume before
	p, err = r.bill.Cancel(ctx, r.venue)
	if err != nil || p.CanceledAt == nil || r.mol.Subs[p.MollieSubscription].Status != "canceled" || !booking.AccessOf(p, r.now).Open() {
		t.Fatalf("cancel: %+v %v", p, err)
	}
	p, err = r.bill.Resume(ctx, r.venue)
	if err != nil || p.CanceledAt != nil || r.mol.Subs[p.MollieSubscription].StartDate != p.PaidUntil.In(time.UTC).Add(2*time.Hour).Format("2006-01-02") {
		t.Fatalf("resume: %+v %v", p, err)
	}
	r.bill.Cancel(ctx, r.venue)
	r.now = r.plan(t).PaidUntil.Add(time.Minute)
	if a := booking.AccessOf(r.plan(t), r.now); a.State != booking.AccessFrozen || a.Reason != "cancelled" {
		t.Fatalf("after the period: %+v", a)
	}
	// starting again works from a frozen, cancelled plan
	if _, err := r.bill.Checkout(ctx, r.venue, "pro", r.payer); err != nil {
		t.Fatalf("again: %v", err)
	}
}

func TestChargebackAndForeignIDs(t *testing.T) {
	r := setup(t)
	r.bill.Checkout(ctx, r.venue, "pro", r.payer)
	first := r.lastPayment()
	r.mol.Set(first, "paid", "mdt_1")
	r.bill.Webhook(ctx, first)
	p := r.plan(t)
	// the bank takes the first payment back
	r.mol.Mu.Lock()
	r.mol.Payments[first].AmountChargedBack = &mollie.Amount{Currency: "EUR", Value: "59.00"}
	r.mol.Mu.Unlock()
	r.bill.Webhook(ctx, first)
	r.bill.Webhook(ctx, first)
	got, _ := r.svc.Store.GetBillingPayment(ctx, first)
	if p2 := r.plan(t); p2.PastDueSince == nil || r.mol.Subs[p.MollieSubscription].Status != "canceled" || got.Status != "charged_back" || len(r.mails) != 1 {
		t.Fatalf("chargeback: %+v %+v %v", p2, got, r.mails)
	}

	// ids that aren't ours change nothing: unknown, another product's, another venue's customer
	before := r.plan(t)
	r.bill.Webhook(ctx, "tr_999")
	r.mol.Mu.Lock()
	r.mol.Payments["tr_x1"] = &mollie.Payment{ID: "tr_x1", Status: "paid", CustomerID: "cst_other", Metadata: map[string]string{"venue": r.venue, "product": brand.Get().Slug, "purpose": "checkout", "tier": "pro"}}
	r.mol.Payments["tr_x2"] = &mollie.Payment{ID: "tr_x2", Status: "paid", CustomerID: before.MollieCustomer, Metadata: map[string]string{"project_id": "p1"}}
	r.mol.Mu.Unlock()
	r.bill.Webhook(ctx, "tr_x1")
	r.bill.Webhook(ctx, "tr_x2")
	if after := r.plan(t); after.MollieSubscription != before.MollieSubscription || after.PastDueSince == nil {
		t.Fatalf("foreign ids changed the plan: %+v", after)
	}

	// offline: no Mollie key
	off := &billing.Service{Svc: r.svc, Mollie: mollie.NewClient(mollie.Config{})}
	if _, err := off.Checkout(ctx, r.venue, "basic", r.payer); err != billing.ErrOffline {
		t.Fatalf("offline: %v", err)
	}
}

// A chargeback of a payment we refunded (a late charge of a replaced
// subscription) leaves the running plan alone; a new checkout while a
// cancelled plan is still paid for is refused (that's Resume).
func TestChargebackOfRefundedAndCheckoutWhilePaid(t *testing.T) {
	r := setup(t)
	r.bill.Checkout(ctx, r.venue, "basic", r.payer)
	first := r.lastPayment()
	r.mol.Set(first, "paid", "mdt_1")
	r.bill.Webhook(ctx, first)
	old := r.plan(t).MollieSubscription
	// fail, pay now: a new subscription
	r.bill.Webhook(ctx, r.mol.Charge(old, "failed"))
	r.bill.PayNow(ctx, r.venue, r.payer)
	pn := r.lastPayment()
	r.mol.Set(pn, "paid", "mdt_2")
	r.bill.Webhook(ctx, pn)
	cur := r.plan(t)
	// the old charge comes through late: refunded; then the bank takes it back too
	late := r.mol.Charge(old, "paid")
	r.bill.Webhook(ctx, late)
	r.mol.Mu.Lock()
	r.mol.Payments[late].AmountChargedBack = &mollie.Amount{Currency: "EUR", Value: "29.00"}
	r.mol.Mu.Unlock()
	r.bill.Webhook(ctx, late)
	if p := r.plan(t); p.PastDueSince != nil || p.MollieSubscription != cur.MollieSubscription || r.mol.Subs[cur.MollieSubscription].Status != "active" {
		t.Fatalf("running plan touched: %+v", p)
	}

	if _, err := r.bill.Cancel(ctx, r.venue); err != nil {
		t.Fatal(err)
	}
	if _, err := r.bill.Checkout(ctx, r.venue, "pro", r.payer); err != billing.ErrWrongState {
		t.Fatalf("checkout while paid up: %v", err)
	}
}

// Plan changes wait for each other across instances (a store lock).
func TestPlanLockAcrossInstances(t *testing.T) {
	r := setup(t)
	other := booking.New(r.svc.Store) // a second instance on the same store
	unlock, err := r.svc.LockPlan(ctx, r.venue)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan time.Time)
	go func() {
		u, err := other.LockPlan(ctx, r.venue)
		if err != nil {
			t.Error(err)
		}
		got <- time.Now()
		u()
	}()
	time.Sleep(400 * time.Millisecond)
	released := time.Now()
	unlock()
	if at := <-got; at.Before(released) {
		t.Fatal("the other instance didn't wait")
	}
}
