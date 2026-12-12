package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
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

// UC: the venue decides per offer whether guests may change or cancel online
// at all, and which parts of a booking they may change.
func TestPolicyNoOnline(t *testing.T) {
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	early := start.Add(-1000 * time.Hour)
	p := engine.Policy{NoChange: true}
	if p.GuestChanges() || p.CanChange(start, early, false) || !p.CanCancel(start, early) {
		t.Fatal("no online change, cancel still allowed")
	}
	p = engine.Policy{NoCancel: true, RefundUntil: 48 * 60}
	if p.CanCancel(start, early) || p.Refunds(start, early) {
		t.Fatal("no online cancel")
	}
	// guests can't cancel anyway: the change deadline isn't capped by
	// cancel or refund deadlines
	if !p.CanChange(start, start.Add(-time.Hour), true) {
		t.Fatal("no cancel: change until the start")
	}
	// all parts fixed: nothing left to change
	p = engine.Policy{Fixed: []string{"time", "duration", "guests"}}
	if p.GuestChanges() || p.CanChange(start, early, false) {
		t.Fatal("everything fixed")
	}
	p = engine.Policy{Fixed: []string{"guests"}}
	if !p.GuestChanges() || !p.CanChange(start, early, false) || !p.IsFixed("guests") || p.IsFixed("time") {
		t.Fatal("guests fixed")
	}
}

func TestPolicyValidation(t *testing.T) {
	v := newVenueWithPartyOffer()
	v.Offers[0].Policy = engine.Policy{ChangeUntil: -60}
	var ce *engine.ConfigError
	if _, err := engine.New(v); !errors.As(err, &ce) || ce.Code != "negative_policy" {
		t.Fatalf("got %v", err)
	}
	v.Offers[0].Policy = engine.Policy{Fixed: []string{"colour"}}
	if _, err := engine.New(v); !errors.As(err, &ce) || ce.Code != "policy_fixed" {
		t.Fatalf("unknown fixed part: %v", err)
	}
	v.Offers[0].Policy = engine.Policy{Fixed: []string{"time", "guests"}}
	if _, err := engine.New(v); err != nil {
		t.Fatal(err)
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

func TestThemeValidation(t *testing.T) {
	r := func(n int) *int { return &n }
	ok := []engine.Theme{{}, {Mode: "dark", Primary: "#FFD23F", OnPrimary: "#121117", Radius: r(0), Font: "inherit"}, {Radius: r(24), Font: "rounded"}}
	for _, th := range ok {
		v := fixture.Schwarzlicht()
		v.Theme = th
		if err := v.Validate(); err != nil {
			t.Fatalf("%+v: %v", th, err)
		}
	}
	if v := fixture.Schwarzlicht(); true {
		v.Theme = engine.Theme{Texts: map[string]engine.I18n{"title": {"de": "Bahn reservieren", "en": "Reserve a lane"}, "note": {"de": ""}}}
		if err := v.Validate(); err != nil {
			t.Fatalf("own widget texts: %v", err)
		}
	}
	bad := map[string]engine.Theme{
		"widget_text":      {Texts: map[string]engine.I18n{"footer": {"en": "x"}}},
		"widget_text_long": {Texts: map[string]engine.I18n{"book": {"en": strings.Repeat("x", 41)}}},
		"theme_mode":       {Mode: "neon"},
		"theme_color":      {Primary: "red; background:url(x)"},
		"theme_radius":     {Radius: r(25)},
		"theme_font":       {Font: "Comic Sans"},
	}
	for code, th := range bad {
		v := fixture.Schwarzlicht()
		v.Theme = th
		var ce *engine.ConfigError
		if err := v.Validate(); !errors.As(err, &ce) || ce.Code != code {
			t.Fatalf("%s: %v", code, err)
		}
	}
	if v := fixture.Schwarzlicht(); true {
		v.Theme = engine.Theme{Line: "#12345"}
		if err := v.Validate(); err == nil {
			t.Fatal("short hex accepted")
		}
		v.Theme = engine.Theme{Texts: map[string]engine.I18n{"title": {"xx": "Hallo"}}}
		if err := v.Validate(); err == nil {
			t.Fatal("unknown language accepted")
		}
		v.Theme = engine.Theme{Texts: map[string]engine.I18n{"title": {"en": "<b>Hi</b>"}}}
		if err := v.Validate(); err == nil {
			t.Fatal("markup accepted")
		}
	}
}

// Pictures (logo, offer photos) are referred to by the id the upload gave.
func TestPictureRefs(t *testing.T) {
	ok := "0123456789abcdef0123.jpg"
	v := fixture.Schwarzlicht()
	v.Theme.Logo = "0123456789abcdef0123.png"
	v.Offers[0].Picture = ok
	if err := v.Validate(); err != nil {
		t.Fatalf("valid pictures: %v", err)
	}
	if got := v.PictureIDs(); len(got) != 2 {
		t.Fatalf("PictureIDs: %v", got)
	}
	for _, bad := range []string{"../x.jpg", "0123456789abcdef0123.gif", "https://evil.example/x.jpg", "0123456789ABCDEF0123.jpg"} {
		v := fixture.Schwarzlicht()
		v.Offers[0].Picture = bad
		var ce *engine.ConfigError
		if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "picture" {
			t.Fatalf("%q: %v", bad, err)
		}
		v = fixture.Schwarzlicht()
		v.Theme.Logo = bad
		if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "picture" {
			t.Fatalf("logo %q: %v", bad, err)
		}
	}
}
