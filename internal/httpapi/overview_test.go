package httpapi_test

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

// Use case #53: key figures and what needs attention, snoozable.
func TestPlatformOverview(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	const v = "schwarzlicht-insel"
	svc.Store.PutMembership(ctx, store.Membership{VenueID: v, UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now.AddDate(0, 0, -40)})
	ends := now.Add(3 * 24 * time.Hour)
	svc.Store.PutPlan(ctx, store.Plan{ID: v, Plan: store.PlanTrial, TrialEnds: &ends})
	mk := func(id string, venue string, ago time.Duration, ch engine.Channel, guest, source string) {
		b := store.Booking{ID: id, VenueID: venue, Status: store.Confirmed, Channel: ch, Guests: 2, Date: "2026-12-20",
			Start: now.AddDate(0, 0, 10), End: now.AddDate(0, 0, 10).Add(time.Hour), CreatedAt: now.Add(-ago), GuestKey: guest, Source: source}
		if err := svc.Store.InsertBooking(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	mk("b1", v, time.Hour, engine.Online, "g1", "")
	mk("b2", v, 5*24*time.Hour, engine.Staff, "g1", "")
	mk("b3", v, 20*24*time.Hour, engine.Online, "g2", "")
	mk("b4", v, 2*24*time.Hour, engine.Staff, "g3", "centralplanner") // imported: not counted
	mk("b5", v, 40*24*time.Hour, engine.Online, "g4", "")              // older than 30 days
	svc.Store.InsertQuestion(ctx, store.Question{ID: "q1", Email: "who@x.test", Message: "?", CreatedAt: now.Add(-time.Hour)})
	conf := now.Add(-time.Hour)
	svc.Store.InsertWaitlist(ctx, store.WaitlistEntry{ID: "w1", Email: "a@x.test", CreatedAt: now, ConfirmedAt: &conf})
	svc.Store.InsertWaitlist(ctx, store.WaitlistEntry{ID: "w2", Email: "b@x.test", CreatedAt: now})

	api := httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}})
	api.Housekeeping(ctx) // runs: not overdue
	ts := httptest.NewServer(api)
	defer ts.Close()
	url := ts.URL + "/v1/platform/overview"

	if code := call(t, "GET", url, "tok-owner", nil, nil); code != 403 {
		t.Fatalf("not a superuser: %d", code)
	}
	var o httpapi.Overview
	if code := call(t, "GET", url, "tok-boss", nil, &o); code != 200 {
		t.Fatalf("overview: %d", code)
	}
	if o.Venues.Total != 1 || o.Venues.Trial != 1 || o.Venues.TrialEnding != 1 || o.Venues.Paid != 0 {
		t.Fatalf("venues: %+v", o.Venues)
	}
	if b := o.Bookings; b.Today != 1 || b.Days7 != 2 || b.Days30 != 3 || b.Online7 != 1 || b.Online30 != 2 {
		t.Fatalf("bookings: %+v", b)
	}
	if o.Guests30 != 2 || o.Waitlist.Confirmed != 1 || o.Waitlist.Pending != 1 || o.FreeText.Cap == 0 {
		t.Fatalf("guests, waitlist, free text: %d %+v %+v", o.Guests30, o.Waitlist, o.FreeText)
	}
	kinds := map[string]httpapi.Attention{}
	for _, x := range o.Attention {
		kinds[x.Kind] = x
	}
	for _, k := range []string{"trial_ending", "dpa", "backup", "question"} {
		if _, ok := kinds[k]; !ok {
			t.Fatalf("missing %s: %+v", k, o.Attention)
		}
	}
	for _, k := range []string{"inactive", "housekeeping", "payment", "closed"} {
		if _, ok := kinds[k]; ok {
			t.Fatalf("unexpected %s: %+v", k, o.Attention)
		}
	}
	if x := kinds["trial_ending"]; x.Venue != v || x.Since == nil || !x.Since.Equal(ends) || x.Key != "trial_ending:"+v {
		t.Fatalf("trial ending: %+v", x)
	}

	// snoozed for a week: hidden and counted; then shown again
	o = httpapi.Overview{}
	if code := call(t, "POST", ts.URL+"/v1/platform/attention/snooze", "tok-boss", map[string]any{"key": "trial_ending:" + v, "days": 7}, &o); code != 200 || o.Snoozed != 1 {
		t.Fatalf("snooze: %d %+v", code, o)
	}
	for _, x := range o.Attention {
		if x.Kind == "trial_ending" {
			t.Fatal("still listed")
		}
	}
	if code := call(t, "POST", ts.URL+"/v1/platform/attention/snooze", "tok-boss", map[string]any{"key": "x", "days": 100}, nil); code != 400 {
		t.Fatalf("too long: %d", code)
	}
	o = httpapi.Overview{}
	call(t, "POST", ts.URL+"/v1/platform/attention/snooze", "tok-boss", map[string]any{"key": "trial_ending:" + v, "days": 0}, &o)
	if o.Snoozed != 0 {
		t.Fatalf("unsnoozed: %+v", o)
	}

	// no new bookings for two weeks: inactive; housekeeping stopped: overdue
	now = now.AddDate(0, 0, 15)
	o = httpapi.Overview{}
	call(t, "GET", url, "tok-boss", nil, &o)
	kinds = map[string]httpapi.Attention{}
	for _, x := range o.Attention {
		kinds[x.Kind] = x
	}
	if _, ok := kinds["inactive"]; !ok {
		t.Fatalf("inactive: %+v", o.Attention)
	}
	if _, ok := kinds["housekeeping"]; !ok || o.Attention[0].Kind != "housekeeping" {
		t.Fatalf("housekeeping first: %+v", o.Attention)
	}
	if _, ok := kinds["closed"]; !ok { // the trial ended meanwhile
		t.Fatalf("closed: %+v", o.Attention)
	}
}
