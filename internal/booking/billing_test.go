package booking_test

import (
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

func TestAccess(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	in := func(d time.Duration) *time.Time { x := now.Add(d); return &x }
	day := 24 * time.Hour
	for name, c := range map[string]struct {
		p      store.Plan
		state  string
		reason string
		lockAt *time.Time
	}{
		"trial running":          {store.Plan{Plan: store.PlanTrial, TrialEnds: in(day)}, booking.AccessOK, "", nil},
		"trial without end":      {store.Plan{Plan: store.PlanTrial}, booking.AccessOK, "", nil},
		"trial over":             {store.Plan{Plan: store.PlanTrial, TrialEnds: ago(time.Minute)}, booking.AccessFrozen, "trial_ended", nil},
		"paid by the platform":   {store.Plan{Plan: store.PlanPaid}, booking.AccessOK, "", nil},
		"paid subscription":      {store.Plan{Plan: store.PlanPaid, Tier: "basic", PaidUntil: in(20 * day), MollieSubscription: "sub_1"}, booking.AccessOK, "", nil},
		"charge failed, day 1":   {store.Plan{Plan: store.PlanPaid, PastDueSince: ago(day)}, booking.AccessGrace, "payment_failed", in(4 * day)},
		"charge failed, day 4.9": {store.Plan{Plan: store.PlanPaid, PastDueSince: ago(4*day + 23*time.Hour)}, booking.AccessGrace, "payment_failed", in(time.Hour)},
		"charge failed, day 5":   {store.Plan{Plan: store.PlanPaid, PastDueSince: ago(5 * day)}, booking.AccessLocked, "payment_failed", nil},
		"cancelled, paid period": {store.Plan{Plan: store.PlanPaid, CanceledAt: ago(day), PaidUntil: in(day)}, booking.AccessOK, "", nil},
		"cancelled, period over": {store.Plan{Plan: store.PlanPaid, CanceledAt: ago(10 * day), PaidUntil: ago(time.Minute)}, booking.AccessFrozen, "cancelled", nil},
	} {
		a := booking.AccessOf(c.p, now)
		if a.State != c.state || a.Reason != c.reason || (a.LockAt == nil) != (c.lockAt == nil) || a.LockAt != nil && !a.LockAt.Equal(*c.lockAt) {
			t.Errorf("%s: %+v", name, a)
		}
		if open := a.State == booking.AccessOK || a.State == booking.AccessGrace; open != a.Open() {
			t.Errorf("%s: open %v", name, a.Open())
		}
	}
}
