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
)

// UC: no guest data before the data processing agreement is accepted.
// The widget shows the venue as paused, online and staff bookings are
// refused (dpa_required), the admin sees it in /me; once accepted,
// everything works. The access log answers [] when empty.
func TestBookingsNeedTheDPA(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, RequireDPA: true}))
	defer ts.Close()
	const venue = "schwarzlicht-insel"
	pub := ts.URL + "/v1/venues/" + venue
	var pv struct{ Paused bool }
	call(t, "GET", pub, "", nil, &pv)
	if !pv.Paused {
		t.Fatal("the widget must show the venue as paused before the DPA")
	}
	online := map[string]any{"offer": "bowling", "guests": 4, "duration": 60, "date": "2026-12-05",
		"start": "2026-12-05T16:00:00+01:00", "name": "Anna", "email": "anna@example.com", "phone": "030 1", "lang": "de"}
	var e struct{ Error string }
	if code := call(t, "POST", pub+"/bookings", "", online, &e); code != 403 || e.Error != "dpa_required" {
		t.Fatalf("online booking: %d %+v", code, e)
	}
	staff := map[string]any{"offer": "bowling", "guests": 4, "duration": 60, "date": "2026-12-05", "start": "2026-12-05T17:00:00+01:00", "name": "Ben", "phone": "030 2"}
	e.Error = ""
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/"+venue+"/bookings", "secret", staff, &e); code != 403 || e.Error != "dpa_required" {
		t.Fatalf("staff booking: %d %+v", code, e)
	}
	raw := map[string]any{}
	call(t, "GET", ts.URL+"/v1/admin/venues/"+venue+"/access-log", "secret", nil, &raw)
	if ents, ok := raw["entries"].([]any); !ok || len(ents) != 0 {
		t.Fatalf("empty access log must be []: %#v", raw["entries"])
	}

	if _, err := svc.AcceptDPA(context.Background(), venue, booking.DPAVersion, "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	pv.Paused = false // left out when false
	call(t, "GET", pub, "", nil, &pv)
	if pv.Paused {
		t.Fatal("open after the DPA")
	}
	if code := call(t, "POST", pub+"/bookings", "", online, nil); code != 201 {
		t.Fatalf("online after DPA: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/"+venue+"/bookings", "secret", staff, nil); code != 201 {
		t.Fatalf("staff after DPA: %d", code)
	}
}

// The website's demo venue needs no DPA.
func TestDemoVenueNeedsNoDPA(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, RequireDPA: true, DemoVenue: "schwarzlicht-insel"}))
	defer ts.Close()
	var pv struct{ Paused bool }
	call(t, "GET", ts.URL+"/v1/venues/schwarzlicht-insel", "", nil, &pv)
	if pv.Paused {
		t.Fatal("demo venue paused")
	}
}
