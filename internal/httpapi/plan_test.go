package httpapi_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webhook"
)

// UC: the plans' limits hold in the app, not only on the website. The
// API (keys) and webhooks need Pro; a key stops working after a downgrade;
// the website's demo venue has everything.
func TestPlanLimits(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"},
		Webhooks: &webhook.Service{Store: svc.Store, Now: svc.Now, AllowPrivate: true}}))
	defer ts.Close()
	const venue = "schwarzlicht-insel"
	adm := ts.URL + "/v1/admin/venues/" + venue
	plan := func(tier string) {
		t.Helper()
		p := store.Plan{ID: venue, Plan: store.PlanPaid, Tier: tier}
		if tier == "trial" {
			end := svc.Now().Add(72 * time.Hour)
			p = store.Plan{ID: venue, Plan: store.PlanTrial, TrialEnds: &end}
		}
		if err := svc.Store.PutPlan(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	type apiErr struct {
		Error   string
		Details map[string]any
	}
	needsPro := func(what string, code int, e apiErr, feature string) {
		t.Helper()
		if code != 403 || e.Error != "plan_required" || e.Details["feature"] != feature {
			t.Fatalf("%s: %d %+v", what, code, e)
		}
	}
	hook := map[string]any{"url": "http://127.0.0.1:9/in", "events": []string{"booking.created"}}
	key := map[string]any{"name": "Kasse", "scope": "view"}

	for _, tier := range []string{"trial", "basic"} {
		plan(tier)
		var e apiErr
		needsPro(tier+" api key", call(t, "POST", adm+"/api-keys", "secret", key, &e), e, "api")
		e = apiErr{}
		needsPro(tier+" webhook", call(t, "POST", adm+"/webhooks", "secret", hook, &e), e, "webhooks")
		var cfg struct{ Assistant bool }
		call(t, "GET", ts.URL+"/v1/venues/"+venue+"/config", "", nil, &cfg)
		if cfg.Assistant {
			t.Fatalf("%s: the widget offers the AI search", tier)
		}
	}

	plan("pro")
	var created struct{ Secret string }
	if code := call(t, "POST", adm+"/api-keys", "secret", key, &created); code != 201 {
		t.Fatalf("pro api key: %d", code)
	}
	if code := call(t, "POST", adm+"/webhooks", "secret", hook, nil); code != 201 {
		t.Fatalf("pro webhook: %d", code)
	}
	if code := call(t, "GET", adm+"/bookings?date=2026-12-05", created.Secret, nil, nil); code != 200 {
		t.Fatalf("pro: the key works: %d", code)
	}

	// downgraded: the key and webhooks stop, but can be listed and removed
	plan("basic")
	var e apiErr
	needsPro("key after downgrade", call(t, "GET", adm+"/bookings?date=2026-12-05", created.Secret, nil, &e), e, "api")
	if code := call(t, "GET", adm+"/webhooks", "secret", nil, nil); code != 200 {
		t.Fatalf("list webhooks on basic: %d", code)
	}
	if code := call(t, "GET", adm+"/api-keys", "secret", nil, nil); code != 200 {
		t.Fatalf("list keys on basic: %d", code)
	}
}

// The website's demo venue shows everything, whatever its plan.
func TestPlanLimitsDemoVenue(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.PutPlan(context.Background(), store.Plan{ID: "schwarzlicht-insel", Plan: store.PlanTrial}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, DemoVenue: "schwarzlicht-insel"}))
	defer ts.Close()
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/api-keys", "secret", map[string]any{"name": "x", "scope": "view"}, nil); code != 201 {
		t.Fatalf("demo venue: %d", code)
	}
}
