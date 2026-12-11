package httpapi_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
	"net/http/httptest"
)

// A venue whose trial ended, or whose payment is overdue past the grace
// days, is closed: its team gets 402 (billing stays open), the widget and
// the API are paused, existing bookings stay and guests can still cancel.
func TestClosedVenue(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	clock := now
	svc.Now = func() time.Time { return clock }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.PutMembership(context.Background(), store.Membership{VenueID: "schwarzlicht-insel", UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}, SimulatePayments: true}))
	defer ts.Close()
	base := ts.URL + "/v1"
	adminURL := base + "/admin/venues/schwarzlicht-insel"

	// a booking made while open
	day := "2026-12-12"
	b, err := svc.Book(context.Background(), "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 4, Date: day, Duration: 60,
		Start: time.Date(2026, 12, 12, 16, 0, 0, 0, berlin), Name: "Anna", Email: "anna@example.com", Lang: "de", Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}

	setPlan := func(p store.Plan) {
		t.Helper()
		p.ID, p.UpdatedAt = "schwarzlicht-insel", now
		if err := svc.Store.PutPlan(context.Background(), p); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(time.Minute) // past the access cache
	}
	ended := now.Add(-time.Hour)
	setPlan(store.Plan{Plan: store.PlanTrial, TrialEnds: &ended})

	var pw map[string]any
	if code := call(t, "GET", adminURL+"/bookings?from=2026-12-12&to=2026-12-13", "tok-owner", nil, &pw); code != 402 || pw["error"] != "payment_required" ||
		pw["access"].(map[string]any)["reason"] != "trial_ended" {
		t.Fatalf("team: %d %v", code, pw)
	}
	// billing stays reachable
	var bv httpapi.BillingView
	if code := call(t, "GET", adminURL+"/billing", "tok-owner", nil, &bv); code != 200 || bv.Access.Reason != "trial_ended" || len(bv.Tiers) != 2 || bv.Online {
		t.Fatalf("billing: %d %+v", code, bv)
	}
	// what a closed venue still needs: guests' GDPR requests, getting its
	// data out, its team
	for _, u := range []string{"/guests", "/bookings/export?from=2026-12-01&to=2026-12-31", "/backups", "/members"} {
		if code := call(t, "GET", adminURL+u, "tok-owner", nil, nil); code == 402 {
			t.Fatalf("%s behind the paywall", u)
		}
	}
	if code := call(t, "GET", adminURL+"/billingx", "tok-owner", nil, nil); code != 402 && code != 404 {
		t.Fatalf("billingx: %d", code)
	}
	// the platform still gets in (with a logged reason)
	call(t, "POST", strings.Replace(adminURL, "/admin/venues/", "/platform/venues/", 1)+"/access", "tok-boss", map[string]string{"reason": "Zahlung prüfen"}, nil)
	if code := call(t, "GET", adminURL+"/bookings?from=2026-12-12&to=2026-12-13", "tok-boss", nil, nil); code != 200 {
		t.Fatalf("superuser: %d", code)
	}
	// the venue list says why
	var me struct{ Venues []booking.MyVenue }
	call(t, "GET", base+"/me", "tok-owner", nil, &me)
	if len(me.Venues) != 1 || me.Venues[0].Access.State != booking.AccessFrozen {
		t.Fatalf("me: %+v", me)
	}
	// the widget is paused
	var pv map[string]any
	if code := call(t, "GET", base+"/venues/schwarzlicht-insel", "", nil, &pv); code != 200 || pv["paused"] != true {
		t.Fatalf("venue: %d %v", code, pv["paused"])
	}
	var e map[string]any
	if code := call(t, "GET", base+"/venues/schwarzlicht-insel/availability?offer=bowling&guests=4&duration=60&date="+day, "", nil, &e); code != 403 || e["error"] != "venue_paused" {
		t.Fatalf("availability: %d %v", code, e)
	}
	if code := call(t, "POST", base+"/venues/schwarzlicht-insel/bookings", "", map[string]any{"offerId": "bowling"}, &e); code != 403 || e["error"] != "venue_paused" {
		t.Fatalf("book: %d %v", code, e)
	}
	// the guest can still look at and cancel their booking, not move it
	if code := call(t, "GET", base+"/bookings/"+b.ID+"?token="+b.ManageToken, "", nil, nil); code != 200 {
		t.Fatalf("guest view: %d", code)
	}
	if code := call(t, "PATCH", base+"/bookings/"+b.ID+"?token="+b.ManageToken, "", map[string]any{"guests": 3}, &e); code != 403 {
		t.Fatalf("guest change: %d %v", code, e)
	}
	if code := call(t, "POST", base+"/bookings/"+b.ID+"/cancel?token="+b.ManageToken, "", nil, nil); code != 200 {
		t.Fatalf("guest cancel: %d", code)
	}

	// paid, a charge failed two days ago: open, with the lock date
	failed := now.Add(-48 * time.Hour)
	setPlan(store.Plan{Plan: store.PlanPaid, Tier: "basic", PastDueSince: &failed})
	if code := call(t, "GET", adminURL+"/bookings?from=2026-12-12&to=2026-12-13", "tok-owner", nil, nil); code != 200 {
		t.Fatalf("grace: %d", code)
	}
	call(t, "GET", base+"/me", "tok-owner", nil, &me)
	if a := me.Venues[0].Access; a.State != booking.AccessGrace || a.LockAt == nil || !a.LockAt.Equal(failed.Add(5*24*time.Hour)) {
		t.Fatalf("grace access: %+v", a)
	}
	// five days after: locked
	long := now.Add(-5 * 24 * time.Hour)
	setPlan(store.Plan{Plan: store.PlanPaid, Tier: "basic", PastDueSince: &long})
	if code := call(t, "GET", adminURL+"/bookings?from=2026-12-12&to=2026-12-13", "tok-owner", nil, &pw); code != 402 || !strings.Contains(pw["message"].(string), "locked") {
		t.Fatalf("locked: %d %v", code, pw)
	}
}

// The testing phase (production until launch): no venues by sign-up, no
// paywall even when a trial has ended.
func TestTestingOnly(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	httpapi.Seed(ctx, svc, fixture.Schwarzlicht())
	svc.Store.PutMembership(ctx, store.Membership{VenueID: "schwarzlicht-insel", UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now})
	ended := now.Add(-time.Hour)
	svc.Store.PutPlan(ctx, store.Plan{ID: "schwarzlicht-insel", Plan: store.PlanTrial, TrialEnds: &ended})
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}, TestingOnly: true}))
	defer ts.Close()

	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-12", "tok-owner", nil, nil); code != 200 {
		t.Fatalf("no paywall while testing: %d", code)
	}
	var e struct {
		Code string `json:"error"`
	}
	if code := call(t, "POST", ts.URL+"/v1/me/venues", "tok-owner", map[string]string{"name": "Neu"}, &e); code != 403 || e.Code != "signups_closed" {
		t.Fatalf("sign-up closed: %d %+v", code, e)
	}
	var me struct {
		SignupsClosed bool `json:"signupsClosed"`
		Testing       bool `json:"testing"`
	}
	if call(t, "GET", ts.URL+"/v1/me", "tok-owner", nil, &me); !me.SignupsClosed || !me.Testing {
		t.Fatalf("me: %+v", me)
	}
	if call(t, "GET", ts.URL+"/v1/me", "tok-boss", nil, &me); me.SignupsClosed {
		t.Fatalf("superuser: %+v", me)
	}
	if code := call(t, "POST", ts.URL+"/v1/me/venues", "tok-boss", map[string]any{"name": "Pilot", "timeZone": "Europe/Berlin", "lang": "de"}, nil); code != 201 {
		t.Fatalf("superuser creates venues: %d", code)
	}
}
