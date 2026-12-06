package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Moving a booking to specific lanes: preferred resources are tried first.
func TestPreferredResources(t *testing.T) {
	e := newEngine(t)
	qq := q("bowling", 12, 60)
	qq.Prefer = []string{"lane-5", "lane-4"}
	opt, err := e.Check(qq, at(sat, 16, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{opt.Allocations[0].ResourceID, opt.Allocations[1].ResourceID}
	if got[0] != "lane-5" || got[1] != "lane-4" {
		t.Fatalf("got %v, want preferred lanes in order", got)
	}
	// a busy preferred lane is skipped, the rest is filled from the normal order
	occ := []engine.Allocation{block("lane-5", at(sat, 16, 0), at(sat, 17, 0))}
	opt, _ = e.Check(qq, at(sat, 16, 0), occ)
	if opt.Allocations[0].ResourceID != "lane-4" || opt.Allocations[1].ResourceID != "lane-1" {
		t.Fatalf("got %+v", opt.Allocations)
	}
	// preferring a resource of another type changes nothing
	qq.Prefer = []string{"table-3"}
	opt, _ = e.Check(qq, at(sat, 16, 0), nil)
	if opt.Allocations[0].ResourceID != "lane-1" {
		t.Fatalf("got %+v", opt.Allocations)
	}
}

func TestPolicyDeadlines(t *testing.T) {
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	p := engine.Policy{ChangeUntil: 24 * 60, CancelUntil: 12 * 60, RefundUntil: 72 * 60}
	if !p.CanChange(start, start.Add(-25*time.Hour), false) || p.CanChange(start, start.Add(-23*time.Hour), false) {
		t.Fatal("change deadline 24 h")
	}
	// a paid refundable deposit: no changes after the refund deadline, so
	// moving the booking can't win the refund back
	if !p.CanChange(start, start.Add(-73*time.Hour), true) || p.CanChange(start, start.Add(-71*time.Hour), true) {
		t.Fatal("change limited by refund deadline")
	}
	// never later than the cancel deadline
	p2 := engine.Policy{CancelUntil: 48 * 60}
	if p2.CanChange(start, start.Add(-47*time.Hour), false) || !p2.CanChange(start, start.Add(-49*time.Hour), false) {
		t.Fatal("change limited by cancel deadline")
	}
	p.CancelUntil = 48 * 60
	if !p.CanCancel(start, start.Add(-49*time.Hour)) || p.CanCancel(start, start.Add(-47*time.Hour)) {
		t.Fatal("cancel deadline 48 h")
	}
	if !p.Refunds(start, start.Add(-73*time.Hour)) || p.Refunds(start, start.Add(-71*time.Hour)) {
		t.Fatal("refund deadline 72 h")
	}
	// defaults: change and cancel until the start, deposit refunded until the start
	var d engine.Policy
	if !d.CanChange(start, start.Add(-time.Minute), true) || d.CanChange(start, start, false) || !d.Refunds(start, start.Add(-time.Minute)) {
		t.Fatal("defaults")
	}
	if (engine.Policy{NoRefund: true}).Refunds(start, start.Add(-1000*time.Hour)) {
		t.Fatal("no refund")
	}
}

func TestPolicyValidation(t *testing.T) {
	v := newVenueWithPartyOffer()
	v.Offers[0].Policy = engine.Policy{ChangeUntil: -60}
	var ce *engine.ConfigError
	if _, err := engine.New(v); !errors.As(err, &ce) || ce.Code != "negative_policy" {
		t.Fatalf("got %v", err)
	}
}

func TestExactResourcesRaiseTheCount(t *testing.T) {
	e := newEngine(t)
	q := engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60, Channel: engine.Staff, Exact: []string{"lane-2", "lane-5"}}
	opt, err := e.Check(q, at(sat, 16, 0), nil)
	if err != nil || len(opt.Allocations) != 2 || opt.Allocations[0].ResourceID != "lane-2" || opt.Allocations[1].ResourceID != "lane-5" {
		t.Fatalf("%+v %v", opt.Allocations, err)
	}
	// an exact lane that is taken fails, even though other lanes are free
	if _, err := e.Check(q, at(sat, 16, 0), []engine.Allocation{block("lane-5", at(sat, 16, 0), at(sat, 17, 0))}); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatalf("taken exact lane: %v", err)
	}
	// more guests than the chosen lanes hold: the rest are added
	q.Guests, q.Exact = 14, []string{"lane-6"}
	opt, _ = e.Check(q, at(sat, 16, 0), nil)
	if len(opt.Allocations) != 3 || opt.Allocations[0].ResourceID != "lane-6" {
		t.Fatalf("%+v", opt.Allocations)
	}
}
