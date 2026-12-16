package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

func server(t *testing.T) (*httptest.Server, *booking.Service) {
	t.Helper()
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	// every feature, whatever the plan (the plan limits: plan_test.go)
	svc.FullFeatures = func(string) bool { return true }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, SimulatePayments: true}))
	t.Cleanup(ts.Close)
	return ts, svc
}

func call(t *testing.T, method, url, token string, body any, out any) int {
	t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, url, rd)
	// "?token=…" in tests means the guest's manage token, which the API
	// only takes as a header
	if q := req.URL.Query(); q.Has("token") {
		req.Header.Set("X-Manage-Token", q.Get("token"))
		q.Del("token")
		req.URL.RawQuery = q.Encode()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://schwarzlicht-insel.de")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

const v = "/v1/venues/schwarzlicht-insel"
const v_ = v

func TestPublicVenueAndAvailability(t *testing.T) {
	ts, _ := server(t)
	var pv httpapi.PublicVenue
	if code := call(t, "GET", ts.URL+v, "", nil, &pv); code != 200 || len(pv.Offers) == 0 || pv.DefaultLang != "de" || pv.TimeFormat != "24h" {
		t.Fatalf("venue: %d %+v", code, pv)
	}
	var av struct{ Slots []httpapi.Slot }
	code := call(t, "GET", ts.URL+v+"/availability?offer=kids-party&guests=9&date=2026-12-05&duration=120", "", nil, &av)
	if code != 200 || len(av.Slots) == 0 {
		t.Fatalf("availability: %d %+v", code, av)
	}
	for _, s := range av.Slots {
		if s.Start.Minute() != 0 {
			t.Fatalf("off-grid slot %s", s.Start)
		}
	}
	var e map[string]any
	if code := call(t, "GET", ts.URL+v+"/availability?offer=kids-party&guests=99&date=2026-12-05&duration=120", "", nil, &e); code != 400 || e["error"] != "invalid_guests" {
		t.Fatalf("bad guests: %d %v", code, e)
	}
	if code := call(t, "GET", ts.URL+"/v1/venues/nope", "", nil, nil); code != 404 {
		t.Fatalf("unknown venue: %d", code)
	}
}

func TestBookPayManageCancel(t *testing.T) {
	ts, _ := server(t)
	body := map[string]any{"offer": "kids-party", "guests": 9, "date": "2026-12-05", "duration": 120,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "Stefan", "email": "stefan@example.com", "lang": "de",
		"selection": map[string]any{"categories": map[string]int{"kids": 9}}}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 || b.Status != store.PendingPayment || b.ManageToken == "" {
		t.Fatalf("book: %d %+v", code, b)
	}
	var paid httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/pay?token="+b.ManageToken, "", nil, &paid); code != 200 || paid.Status != store.Confirmed {
		t.Fatalf("pay: %d %+v", code, paid)
	}
	var got httpapi.GuestBooking
	if code := call(t, "GET", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", nil, &got); code != 200 || got.ManageToken != "" {
		t.Fatalf("manage view must not echo the token: %d %+v", code, got)
	}
	if code := call(t, "GET", ts.URL+"/v1/bookings/"+b.ID+"?token=wrong", "", nil, nil); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/bookings/doesnotexist?token=x", "", nil, nil); code != 403 {
		t.Fatalf("unknown id must look like wrong token: %d", code)
	}
	var c httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/cancel?token="+b.ManageToken, "", nil, &c); code != 200 || c.Status != store.Cancelled {
		t.Fatalf("cancel: %d %+v", code, c)
	}
}

func TestConflictReturnsAlternatives(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	// Block all 6 lanes 16–18 via admin, then try to book.
	block := map[string]any{"resource_ids": []string{"lane-1", "lane-2", "lane-3", "lane-4", "lane-5", "lane-6"},
		"start": start, "end": start.Add(2 * time.Hour), "reason": "Christmas party"}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/blocks", "secret", block, nil); code != 201 {
		t.Fatalf("block: %d", code)
	}
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60,
		"start": start, "name": "A", "email": "a@example.com"}
	var e struct {
		Error   string
		Details struct{ Alternatives []httpapi.Slot }
	}
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &e); code != 409 || e.Error != "unavailable" || len(e.Details.Alternatives) == 0 {
		t.Fatalf("want 409 with alternatives: %d %+v", code, e)
	}
	if e.Details.Alternatives[0].Start.Hour() != 15 && e.Details.Alternatives[0].Start.Hour() != 18 {
		t.Fatalf("nearest alternative: %s", e.Details.Alternatives[0].Start)
	}
}

func TestAdminRequiresToken(t *testing.T) {
	ts, _ := server(t)
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", "", nil, nil); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", "wrong", nil, nil); code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	var d booking.Day
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", "secret", nil, &d); code != 200 || d.Date != "2026-12-05" {
		t.Fatalf("day: %d", code)
	}
}

func TestStaffBookingAndBlockOverlap(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 17, 0, 0, 0, berlin)
	staff := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": start, "name": "Phone: Müller"}
	var b store.Booking
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings", "secret", staff, &b); code != 201 || b.Status != store.Confirmed {
		t.Fatalf("staff booking: %d %+v", code, b)
	}
	block := map[string]any{"resource_ids": []string{"lane-1"}, "start": start, "end": start.Add(time.Hour)}
	var e struct {
		Error   string
		Details struct{ Conflicts []booking.Conflict }
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/blocks", "secret", block, &e); code != 409 || len(e.Details.Conflicts) != 1 {
		t.Fatalf("overlap: %d %+v", code, e)
	}
}

func TestRejectsUnknownFieldsAndCORS(t *testing.T) {
	ts, _ := server(t)
	req, _ := http.NewRequest("POST", ts.URL+v+"/bookings", strings.NewReader(`{"offer":"bowling","channel":"staff"}`))
	req.Header.Set("Origin", "https://schwarzlicht-insel.de")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatalf("a guest must not be able to set channel=staff: %d", res.StatusCode)
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "https://schwarzlicht-insel.de" {
		t.Fatal("CORS header missing")
	}
}

func TestStatusMappingAndIDValidation(t *testing.T) {
	ts, _ := server(t)
	var e map[string]any
	if code := call(t, "GET", ts.URL+"/v1/venues/schwarzlicht-insel%2Cx/availability?offer=bowling&guests=2&date=2026-12-05&duration=60", "", nil, &e); code != 404 {
		t.Fatalf("odd venue id: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/nope/confirm", "secret", nil, &e); code != 404 {
		t.Fatalf("unknown booking: %d", code)
	}
	body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "A", "email": "a@example.com"}
	var b httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", body, &b)
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/confirm", "secret", nil, &e); code != 409 || e["error"] != "wrong_state" {
		t.Fatalf("confirm a non-request booking: %d %v", code, e)
	}
	// manage token via header
	req, _ := http.NewRequest("GET", ts.URL+"/v1/bookings/"+b.ID, nil)
	req.Header.Set("X-Manage-Token", b.ManageToken)
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("header token: %d", res.StatusCode)
	}
	// unencoded + in start
	if code := call(t, "GET", ts.URL+v+"/suggest?offer=bowling&guests=2&date=2026-12-05&duration=60&start=2026-12-05T16:00:00+01:00", "", nil, nil); code != 200 {
		t.Fatalf("unencoded plus: %d", code)
	}
	// admin token without Bearer prefix rejected
	req, _ = http.NewRequest("GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", nil)
	req.Header.Set("Authorization", "secret")
	res, _ = http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("token without Bearer: %d", res.StatusCode)
	}
}

func TestConfigEndpoints(t *testing.T) {
	ts, _ := server(t)
	const cfg = "/v1/admin/venues/schwarzlicht-insel/config"
	var v map[string]any
	if code := call(t, "GET", ts.URL+cfg, "secret", nil, &v); code != 200 || v["id"] != "schwarzlicht-insel" || v["resources"] == nil {
		t.Fatalf("get config: %d", code)
	}
	var res struct {
		Valid bool
		Error struct {
			Code string
			Args map[string]any
		}
	}
	if code := call(t, "POST", ts.URL+cfg+"/validate", "secret", v, &res); code != 200 || !res.Valid {
		t.Fatalf("valid config: %d %+v", code, res)
	}
	offers := v["offers"].([]any)
	offers[0].(map[string]any)["maxGuests"] = 99
	if code := call(t, "POST", ts.URL+cfg+"/validate", "secret", v, &res); code != 200 || res.Valid || res.Error.Code != "count_max_too_low" {
		t.Fatalf("invalid config: %d %+v", code, res)
	}
	var e struct {
		Error   string
		Details struct{ Code string }
	}
	if code := call(t, "PUT", ts.URL+cfg, "secret", v, &e); code != 400 || e.Error != "invalid_config" || e.Details.Code != "count_max_too_low" {
		t.Fatalf("put invalid: %d %+v", code, e)
	}
	offers[0].(map[string]any)["maxGuests"] = 30
	v["name"] = "Schwarzlicht-Insel Lichterfelde"
	if code := call(t, "PUT", ts.URL+cfg, "secret", v, nil); code != 200 {
		t.Fatalf("put valid: %d", code)
	}
	var pv httpapi.PublicVenue
	call(t, "GET", ts.URL+v_, "", nil, &pv)
	if pv.Name != "Schwarzlicht-Insel Lichterfelde" {
		t.Fatalf("public venue not updated: %s", pv.Name)
	}
	if code := call(t, "GET", ts.URL+cfg, "", nil, nil); code != 401 {
		t.Fatalf("config needs admin: %d", code)
	}
}

func TestQuoteEndpoint(t *testing.T) {
	ts, _ := server(t)
	var q struct {
		Total   int64
		Deposit int64
		Lines   []map[string]any
	}
	body := map[string]any{"offer": "kids-party", "guests": 9, "duration": 120,
		"selection": map[string]any{"categories": map[string]int{"kids": 7, "adults": 2}, "addOns": map[string]int{"drinks": 1}}}
	if code := call(t, "POST", ts.URL+v+"/quote", "", body, &q); code != 200 || q.Total != (7*1250+2*1590)*2+9*290 || len(q.Lines) != 3 {
		t.Fatalf("quote: %d %+v", code, q)
	}
	var e map[string]any
	body["selection"] = map[string]any{"categories": map[string]int{"kids": 3}}
	if code := call(t, "POST", ts.URL+v+"/quote", "", body, &e); code != 400 || e["error"] != "invalid_selection" {
		t.Fatalf("bad selection: %d %v", code, e)
	}
}

func TestQuoteEndpointValidatesAndLimits(t *testing.T) {
	ts, _ := server(t)
	var e map[string]any
	body := map[string]any{"offer": "kids-party", "guests": -4, "duration": -60}
	if code := call(t, "POST", ts.URL+v+"/quote", "", body, &e); code != 400 || e["error"] != "invalid_guests" {
		t.Fatalf("negative guests: %d %v", code, e)
	}
	body = map[string]any{"offer": "kids-party", "guests": 9, "duration": 90}
	if code := call(t, "POST", ts.URL+v+"/quote", "", body, &e); code != 400 || e["error"] != "invalid_duration" {
		t.Fatalf("duration not offered: %d %v", code, e)
	}
	body = map[string]any{"offer": "kids-party", "guests": 9, "duration": 120, "selection": map[string]any{"addOns": map[string]any{"snacks": 1 << 62}}}
	if code := call(t, "POST", ts.URL+v+"/quote", "", body, &e); code != 400 || e["error"] != "invalid_selection" {
		t.Fatalf("huge add-on quantity: %d %v", code, e)
	}
}

func TestGuestChangeAndStaffMove(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": start, "name": "A", "email": "a@example.com"}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 || b.ChangeDeadline == nil || !b.ChangeDeadline.Equal(start) {
		t.Fatalf("book: %d %+v", code, b)
	}
	// guest moves to 18:00 with the manage token, and cannot choose lanes
	var nb httpapi.GuestBooking
	if code := call(t, "PATCH", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", map[string]any{"start": start.Add(2 * time.Hour)}, &nb); code != 200 || !nb.Start.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("guest change: %d %+v", code, nb)
	}
	if code := call(t, "PATCH", ts.URL+"/v1/bookings/"+b.ID+"?token=wrong", "", map[string]any{"start": start}, nil); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	if code := call(t, "PATCH", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", map[string]any{"start": start, "channel": "staff"}, nil); code != 400 {
		t.Fatalf("guest must not set unknown fields: %d", code)
	}
	// staff move onto lane 4
	var sb store.Booking
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/change", "secret", map[string]any{"resources": []string{"lane-4"}}, &sb); code != 200 {
		t.Fatalf("staff move: %d", code)
	}
	var d booking.Day
	call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", "secret", nil, &d)
	if len(d.Allocations) != 1 || d.Allocations[0].ResourceID != "lane-4" {
		t.Fatalf("allocations after move: %+v", d.Allocations)
	}
	// unknown lanes or lanes of another type are a bad request
	for _, res := range []string{"lane-99", "table-1"} {
		if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/change", "secret", map[string]any{"resources": []string{res}}, nil); code != 400 {
			t.Fatalf("move to %s: %d", res, code)
		}
	}
	// moving onto an off-grid time fails and leaves the booking
	var e map[string]any
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/change", "secret", map[string]any{"start": start.Add(15 * time.Minute)}, &e); code != 409 || e["error"] != "unavailable" {
		t.Fatalf("off-grid move: %d %v", code, e)
	}
}

func TestSeriesEndpoints(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 8, 19, 0, 0, 0, berlin)
	body := map[string]any{"offer": "bowling", "guests": 8, "date": "2026-12-08", "duration": 120, "start": start,
		"name": "Kegelclub", "resources": []string{"lane-1", "lane-2"}, "everyWeeks": 1, "count": 3, "dryRun": true}
	var res booking.SeriesResult
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/series", "secret", body, &res); code != 200 || len(res.Occurrences) != 3 || res.OK != 3 {
		t.Fatalf("dry run: %d %+v", code, res)
	}
	body["dryRun"] = false
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/series", "", body, nil); code != 401 {
		t.Fatalf("needs admin: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/series", "secret", body, &res); code != 201 || res.OK != 3 {
		t.Fatalf("book: %d %+v", code, res)
	}
	second := res.Occurrences[1].BookingID
	var ch booking.SeriesResult
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+second+"/change?scope=following", "secret",
		map[string]any{"start": start.AddDate(0, 0, 7).Add(-time.Hour)}, &ch); code != 200 || ch.OK != 2 {
		t.Fatalf("change following: %d %+v", code, ch)
	}
	var cn booking.SeriesResult
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+second+"/cancel?scope=following", "secret", nil, &cn); code != 200 || cn.OK != 2 {
		t.Fatalf("cancel following: %d %+v", code, cn)
	}
	var d booking.Day
	call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-08", "secret", nil, &d)
	if len(d.Bookings) != 1 || d.Bookings[0].SeriesID != res.SeriesID {
		t.Fatalf("first date stays: %+v", d.Bookings)
	}
	// the public booking endpoint ignores lane choices
	pub := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-08", "duration": 60, "start": start.Add(-3 * time.Hour),
		"name": "G", "email": "g@example.com", "resources": []string{"lane-6"}}
	var gb httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", pub, &gb); code != 201 {
		t.Fatalf("public: %d", code)
	}
	call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-08", "secret", nil, &d)
	for _, a := range d.Allocations {
		if a.BookingID == gb.ID && a.ResourceID == "lane-6" {
			t.Fatal("guest picked a lane")
		}
	}
}

// The widget runs on the venue's site: every method it uses must pass the
// CORS preflight (PATCH is the guest's change).
func TestCORSPreflightAllowsWidgetMethods(t *testing.T) {
	ts, _ := server(t)
	for _, m := range []string{"GET", "POST", "PATCH"} {
		req, _ := http.NewRequest("OPTIONS", ts.URL+"/v1/bookings/x", nil)
		req.Header.Set("Origin", "https://venue.example")
		req.Header.Set("Access-Control-Request-Method", m)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if !strings.Contains(res.Header.Get("Access-Control-Allow-Methods"), m) {
			t.Fatalf("%s not allowed: %q", m, res.Header.Get("Access-Control-Allow-Methods"))
		}
	}
}

// A guest at a full venue can still change party size at their own time.
func TestAvailabilityForOwnBooking(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var mine httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": start, "name": "A", "email": "a@example.com"}, &mine)
	// the other 5 lanes are taken
	call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings", "secret", map[string]any{"offer": "bowling", "guests": 30, "date": "2026-12-05", "duration": 60, "start": start, "name": "Big"}, nil)
	has16 := func(extra string, token string) (int, bool) {
		req, _ := http.NewRequest("GET", ts.URL+v+"/availability?offer=bowling&guests=5&date=2026-12-05&duration=60"+extra, nil)
		if token != "" {
			req.Header.Set("X-Manage-Token", token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct{ Slots []engine.Option }
		_ = json.NewDecoder(res.Body).Decode(&out)
		for _, s := range out.Slots {
			if s.Start.Equal(start) {
				return res.StatusCode, true
			}
		}
		return res.StatusCode, false
	}
	if _, ok := has16("", ""); ok {
		t.Fatal("16:00 is full for everyone else")
	}
	if code, ok := has16("&booking="+mine.ID, mine.ManageToken); code != 200 || !ok {
		t.Fatalf("own slot must be offered: %d %v", code, ok)
	}
	if code, _ := has16("&booking="+mine.ID, "wrong"); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	if mine.Date != "2026-12-05" {
		t.Fatalf("guest view date %q", mine.Date)
	}
}

// What the team switched off online (and why) stays with the team.
func TestPublicVenueHidesOnlineOffNotes(t *testing.T) {
	ts, svc := server(t)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	vv := e.Venue()
	vv.ResourceTypes[0].OnlineOff = &engine.OnlineOff{Note: "staff shortage"}
	if err := svc.SetVenue(ctx, vv); err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(ts.URL + "/v1/venues/schwarzlicht-insel")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(b), "staff shortage") || strings.Contains(string(b), "onlineOff") {
		t.Fatalf("leaked: %s", b)
	}
}

func TestPublicVenueOfflineOffers(t *testing.T) {
	ts, svc := server(t)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	vv := e.Venue()
	vv.Offers[0].OnlineOff = &engine.OnlineOff{Note: "league season"}                // open-ended: hidden
	vv.Offers[1].OnlineOff = &engine.OnlineOff{Until: "2026-12-06", Note: "repairs"} // until a date: shown, no note
	if err := svc.SetVenue(ctx, vv); err != nil {
		t.Fatal(err)
	}
	var pv struct {
		Offers []struct {
			ID        string
			OnlineOff *engine.OnlineOff
		}
	}
	call(t, "GET", ts.URL+v, "", nil, &pv)
	for _, o := range pv.Offers {
		if o.ID == vv.Offers[0].ID {
			t.Fatal("open-ended offline offer shown")
		}
		if o.ID == vv.Offers[1].ID && (o.OnlineOff == nil || o.OnlineOff.Until != "2026-12-06" || o.OnlineOff.Note != "") {
			t.Fatalf("dated offline offer: %+v", o.OnlineOff)
		}
	}
	// its times are not offered online, staff still book
	var av struct{ Slots []any }
	call(t, "GET", ts.URL+v+"/availability?offer="+vv.Offers[0].ID+"&guests=4&date=2026-12-05&duration=60", "", nil, &av)
	if len(av.Slots) != 0 {
		t.Fatalf("offline offer has times: %d", len(av.Slots))
	}
}

func TestPublicVenueCarriesTheme(t *testing.T) {
	ts, _ := server(t)
	var cfg map[string]any
	call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/config", "secret", nil, &cfg)
	cfg["theme"] = map[string]any{"mode": "dark", "primary": "#ff4d8d", "radius": 0}
	if code := call(t, "PUT", ts.URL+"/v1/admin/venues/schwarzlicht-insel/config", "secret", cfg, nil); code != 200 {
		t.Fatalf("save: %d", code)
	}
	var pv struct{ Theme engine.Theme }
	call(t, "GET", ts.URL+v, "", nil, &pv)
	if pv.Theme.Mode != "dark" || pv.Theme.Primary != "#ff4d8d" || pv.Theme.Radius == nil || *pv.Theme.Radius != 0 {
		t.Fatalf("%+v", pv.Theme)
	}
	cfg["theme"] = map[string]any{"primary": "url(x)"}
	var e map[string]any
	if code := call(t, "PUT", ts.URL+"/v1/admin/venues/schwarzlicht-insel/config", "secret", cfg, &e); code != 400 {
		t.Fatalf("bad colour: %d %v", code, e)
	}
}

func TestGuestEndpoints(t *testing.T) {
	ts, svc := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b store.Booking
	call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings", "secret", map[string]any{"offer": "bowling", "guests": 2,
		"date": "2026-12-05", "duration": 60, "start": start, "name": "Anna", "email": "anna@example.com"}, &b)
	var list struct{ Guests []booking.Guest }
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/guests?q=ann", "secret", nil, &list); code != 200 || len(list.Guests) != 1 {
		t.Fatalf("list: %d %+v", code, list)
	}
	key := list.Guests[0].Key
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/guests", "", nil, nil); code != 401 {
		t.Fatalf("needs admin: %d", code)
	}
	g := ts.URL + "/v1/admin/venues/schwarzlicht-insel/guests/" + key
	if code := call(t, "PUT", g+"/note", "secret", map[string]any{"note": "VIP"}, nil); code != 204 {
		t.Fatalf("note: %d", code)
	}
	var d struct {
		Guest    booking.Guest
		Bookings []store.Booking
	}
	if code := call(t, "GET", g, "secret", nil, &d); code != 200 || d.Guest.Note != "VIP" || len(d.Bookings) != 1 {
		t.Fatalf("detail: %d %+v", code, d)
	}
	var e map[string]any
	if code := call(t, "DELETE", g, "secret", nil, &e); code != 409 || e["error"] != "future_bookings" {
		t.Fatalf("forget with upcoming: %d %v", code, e)
	}
	// cancel, restore, cancel again → forget works
	call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel", "secret", nil, nil)
	var rb store.Booking
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/restore", "secret", nil, &rb); code != 200 || rb.Status != store.Confirmed {
		t.Fatalf("restore: %d %+v", code, rb)
	}
	call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel", "secret", nil, nil)
	req, _ := http.NewRequest("GET", g+"/export", nil)
	req.Header.Set("Authorization", "Bearer secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %v %v", err, res)
	}
	res.Body.Close()
	// the same as an Excel file, for sending to the guest
	req, _ = http.NewRequest("GET", g+"/export?format=xlsx&lang=de", nil)
	req.Header.Set("Authorization", "Bearer secret")
	res, err = http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		!strings.Contains(res.Header.Get("Content-Disposition"), `filename*=UTF-8''Schwarzlicht-Insel-Daten-Anna.xlsx`) {
		t.Fatalf("xlsx export: %v %v", err, res)
	}
	if body, _ := io.ReadAll(res.Body); !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatal("not a zip")
	}
	res.Body.Close()
	// a cancelled booking that hasn't happened yet still blocks deletion
	if code := call(t, "DELETE", g, "secret", nil, &e); code != 409 {
		t.Fatalf("forget with a cancelled future booking: %d", code)
	}
	svc.Now = func() time.Time { return start.Add(24 * time.Hour) }
	var out map[string]any
	if code := call(t, "DELETE", g, "secret", nil, &out); code != 200 || out["anonymised"] != float64(1) {
		t.Fatalf("forget: %d %v", code, out)
	}
	if code := call(t, "GET", g, "secret", nil, nil); code != 404 {
		t.Fatalf("gone: %d", code)
	}
}

func TestManageTokenNotInURLNorStaffViews(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60, "start": start, "name": "A", "email": "a@example.com"}, &b)
	// a token in the query string is not accepted
	res, err := http.Get(ts.URL + "/v1/bookings/" + b.ID + "?token=" + b.ManageToken)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 403 {
		t.Fatalf("query token: %d", res.StatusCode)
	}
	var sb store.Booking
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/change", "secret", map[string]any{"start": start.Add(time.Hour)}, &sb); code != 200 || sb.ManageToken != "" {
		t.Fatalf("staff view leaks the token: %d %q", code, sb.ManageToken)
	}
}

func TestAttachmentEndpoints(t *testing.T) {
	ts, _ := server(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b store.Booking
	call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings", "secret", map[string]any{"offer": "bowling", "guests": 2,
		"date": "2026-12-05", "duration": 60, "start": start, "name": "Anna"}, &b)
	upload := func(name string, data []byte, token string) (*http.Response, store.Attachment) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", name)
		_, _ = fw.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var a store.Attachment
		_ = json.NewDecoder(res.Body).Decode(&a)
		res.Body.Close()
		return res, a
	}
	if res, _ := upload("v.pdf", []byte("%PDF-1.4 x"), ""); res.StatusCode != 401 {
		t.Fatalf("needs admin: %d", res.StatusCode)
	}
	res, a := upload("Vertrag.pdf", []byte("%PDF-1.4 x"), "secret")
	if res.StatusCode != 201 || a.ID == "" {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	// a normal-sized document (several MB) goes through
	five := append([]byte("%PDF-1.4\n"), make([]byte, 5<<20)...)
	if res, a5 := upload("Speisekarte.pdf", five, "secret"); res.StatusCode != 201 || a5.Size != int64(len(five)) {
		t.Fatalf("5 MB upload: %d", res.StatusCode)
	}
	if res, _ := upload("x.html", []byte("<html>"), "secret"); res.StatusCode != 415 {
		t.Fatalf("html: %d", res.StatusCode)
	}
	if res, _ := upload("big.pdf", append([]byte("%PDF-"), make([]byte, 22<<20)...), "secret"); res.StatusCode != 413 && res.StatusCode != 400 {
		t.Fatalf("too big: %d", res.StatusCode)
	}
	var list struct{ Attachments []store.Attachment }
	if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments", "secret", nil, &list); code != 200 || len(list.Attachments) != 2 {
		t.Fatalf("list: %d %+v", code, list)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments/"+a.ID, nil)
	req.Header.Set("Authorization", "Bearer secret")
	dl, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(dl.Body)
	dl.Body.Close()
	if dl.StatusCode != 200 || string(body) != "%PDF-1.4 x" || !strings.HasPrefix(dl.Header.Get("Content-Disposition"), "attachment") ||
		dl.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(dl.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %d %v", dl.StatusCode, dl.Header)
	}
	if code := call(t, "DELETE", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments/"+a.ID, "secret", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments/"+a.ID, "secret", nil, nil); code != 404 {
		t.Fatalf("gone: %d", code)
	}
}

func TestOtherRequestsKeepTheSmallBodyLimit(t *testing.T) {
	ts, _ := server(t)
	big := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60, "name": strings.Repeat("x", 2<<20)}
	if code := call(t, "POST", ts.URL+v+"/bookings", "", big, nil); code != 400 && code != 413 {
		t.Fatalf("2 MB JSON body accepted: %d", code)
	}
}

func TestBackupEndpoints(t *testing.T) {
	ts, _ := server(t)
	base := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b store.Booking
	call(t, "POST", base+"/bookings", "secret", map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60, "start": start, "name": "Anna"}, &b)
	if code := call(t, "POST", base+"/backups", "", nil, nil); code != 401 {
		t.Fatalf("needs admin: %d", code)
	}
	var info booking.BackupInfo
	if code := call(t, "POST", base+"/backups", "secret", nil, &info); code != 201 || info.Kind != "manual" {
		t.Fatalf("create: %d %+v", code, info)
	}
	var list struct {
		Backups  []booking.BackupInfo
		KeepDays int
	}
	if code := call(t, "GET", base+"/backups", "secret", nil, &list); code != 200 || len(list.Backups) != 1 || list.KeepDays != 30 {
		t.Fatalf("list: %d %+v", code, list)
	}
	req, _ := http.NewRequest("GET", base+"/backups/"+info.Name, nil)
	req.Header.Set("Authorization", "Bearer secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/gzip" || len(file) == 0 {
		t.Fatalf("download: %d", res.StatusCode)
	}
	// cancel the booking, then restore the stored backup → it is back
	call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel", "secret", nil, nil)
	var out struct {
		Restored     bool
		SafetyBackup booking.BackupInfo
	}
	if code := call(t, "POST", base+"/backups/"+info.Name+"/restore", "secret", nil, &out); code != 200 || !out.Restored || out.SafetyBackup.Kind != "pre-restore" {
		t.Fatalf("restore: %d %+v", code, out)
	}
	var d booking.Day
	call(t, "GET", base+"/day?date=2026-12-05", "secret", nil, &d)
	if len(d.Bookings) != 1 || d.Bookings[0].Status != store.Confirmed {
		t.Fatalf("after restore: %+v", d.Bookings)
	}
	// upload a file: the downloaded one works, a random one is refused
	upload := func(data []byte) int {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", "backup.json.gz")
		_, _ = fw.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest("POST", base+"/restore", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer secret")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if code := upload([]byte("nope")); code != 400 {
		t.Fatalf("bad file: %d", code)
	}
	if code := upload(file); code != 200 {
		t.Fatalf("upload restore: %d", code)
	}
	if code := call(t, "GET", base+"/backups/..%2F..%2Fattachments", "secret", nil, nil); code != 404 && code != 400 {
		t.Fatalf("path in name: %d", code)
	}
	if code := call(t, "DELETE", base+"/backups/"+info.Name, "secret", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
}

func TestRestoreUploadTooLarge(t *testing.T) {
	ts, _ := server(t)
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		fw, _ := mw.CreateFormFile("file", "big.json.gz")
		_, _ = io.CopyN(fw, zeroReader{}, booking.MaxBackupSize+(4<<20))
		_ = mw.Close()
		_ = pw.Close()
	}()
	req, _ := http.NewRequest("POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/restore", pr)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 413 {
		t.Fatalf("want 413, got %d", res.StatusCode)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestCronJobs(t *testing.T) {
	svc := booking.New(store.NewMemory())
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	off := httptest.NewServer(httpapi.New(svc, httpapi.Config{}))
	defer off.Close()
	if code := call(t, "POST", off.URL+"/", "", map[string]any{"job": "daily-backups", "secret": ""}, nil); code != 404 {
		t.Fatalf("without CRON_SECRET: %d", code)
	}
	on := httptest.NewServer(httpapi.New(svc, httpapi.Config{CronSecret: "s3cret", CronBackupHour: 0}))
	defer on.Close()
	if code := call(t, "POST", on.URL+"/", "", map[string]any{"job": "daily-backups", "secret": "wrong"}, nil); code != 401 {
		t.Fatalf("wrong secret: %d", code)
	}
	if code := call(t, "POST", on.URL+"/", "", map[string]any{"job": "nope", "secret": "s3cret"}, nil); code != 400 {
		t.Fatalf("unknown job: %d", code)
	}
	for i := 0; i < 2; i++ { // twice: still one daily backup
		if code := call(t, "POST", on.URL+"/", "", map[string]any{"job": "daily-backups", "secret": "s3cret"}, nil); code != 200 {
			t.Fatalf("backups: %d", code)
		}
	}
	list, _ := svc.Backups(context.Background(), "schwarzlicht-insel")
	if len(list) != 1 || list[0].Kind != "daily" {
		t.Fatalf("daily backup: %+v", list)
	}
	if code := call(t, "GET", on.URL+"/", "", nil, nil); code != 404 && code != 405 {
		t.Fatalf("GET /: %d", code)
	}
}

func TestRateLimitPerClientBehindProxy(t *testing.T) {
	svc := booking.New(store.NewMemory())
	_ = httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht())
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{ProxySecret: "ps", BookingsPerMinute: 2}))
	defer ts.Close()
	post := func(h map[string]string) int {
		req, _ := http.NewRequest("POST", ts.URL+"/v1/venues/schwarzlicht-insel/bookings", strings.NewReader("{}"))
		for k, v := range h {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	viaProxy := func(ip string) map[string]string { return map[string]string{"X-Proxy-Secret": "ps", "X-Client-IP": ip} }
	post(viaProxy("192.0.2.1"))
	post(viaProxy("192.0.2.1"))
	if code := post(viaProxy("192.0.2.1")); code != 429 {
		t.Fatalf("third from one guest: %d", code)
	}
	if code := post(viaProxy("192.0.2.2")); code == 429 {
		t.Fatal("another guest behind the same proxy is limited")
	}
	// without the secret the header is ignored: counted by the caller's address
	post(map[string]string{"X-Client-IP": "192.0.2.3"})
	post(map[string]string{"X-Client-IP": "192.0.2.4"})
	if code := post(map[string]string{"X-Client-IP": "192.0.2.5"}); code != 429 {
		t.Fatalf("forged client address accepted: %d", code)
	}
}

func TestGuestRecordEndpoints(t *testing.T) {
	ts, _ := server(t)
	gb := ts.URL + "/v1/admin/venues/schwarzlicht-insel/guests"
	var g map[string]any
	if code := call(t, "POST", gb, "secret", map[string]any{"profile": map[string]any{"name": "Kegelclub", "email": "k@example.com", "salutation": "mx"}, "note": "Tue"}, &g); code != 201 || g["name"] != "Kegelclub" {
		t.Fatalf("create: %d %v", code, g)
	}
	key := g["key"].(string)
	var e map[string]any
	if code := call(t, "POST", gb, "secret", map[string]any{"profile": map[string]any{"name": "X", "email": "K@example.com"}}, &e); code != 409 || e["error"] != "guest_exists" || e["details"].(map[string]any)["key"] != key {
		t.Fatalf("duplicate: %d %v", code, e)
	}
	if code := call(t, "PUT", gb+"/"+key+"/profile", "secret", map[string]any{"name": "Kegelclub", "company": "KC e.V.", "city": "Berlin"}, &g); code != 200 || g["company"] != "KC e.V." {
		t.Fatalf("profile: %d %v", code, g)
	}
	var other map[string]any
	call(t, "POST", gb, "secret", map[string]any{"profile": map[string]any{"name": "Kegelclub (Telefon)", "phone": "030 999999"}}, &other)
	if code := call(t, "POST", gb+"/"+key+"/merge", "secret", map[string]any{"from": other["key"]}, &g); code != 200 || g["phone"] != "030 999999" {
		t.Fatalf("merge: %d %v", code, g)
	}
	if code := call(t, "POST", gb, "", map[string]any{"profile": map[string]any{"name": "X"}}, nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}

func TestStageAndDeclineEndpoints(t *testing.T) {
	ts, _ := server(t)
	var e map[string]any
	body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "A", "email": "a@example.com"}
	var b httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", body, &b)
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/decline", "secret", nil, &e); code != 409 || e["error"] != "wrong_state" {
		t.Fatalf("decline a confirmed booking: %d %v", code, e)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/stage", "secret", map[string]any{"stage": "dancing"}, &e); code != 400 {
		t.Fatalf("unknown stage: %d %v", code, e)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/stage", "", map[string]any{"stage": "no_show"}, &e); code != 401 {
		t.Fatalf("guests can't set stages: %d", code)
	}
}

// Booking fields: guests see and answer only the online ones; staff set
// the rest.
func TestFieldsEndpoints(t *testing.T) {
	ts, svc := server(t)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	vv := e.Venue()
	vv.Fields = []engine.Field{
		{ID: "occasion", For: engine.ForBooking, Type: engine.FieldText, Name: engine.I18n{"en": "Occasion"}, Online: true, Required: true},
		{ID: "invoice", For: engine.ForBooking, Type: engine.FieldText, Name: engine.I18n{"en": "Invoice number"}},
		{ID: "member", For: engine.ForGuest, Type: engine.FieldCheck, Name: engine.I18n{"en": "Club member"}},
	}
	if err := svc.SetVenue(ctx, vv); err != nil {
		t.Fatal(err)
	}
	var pv httpapi.PublicVenue
	call(t, "GET", ts.URL+v, "", nil, &pv)
	if len(pv.Fields) != 1 || pv.Fields[0].ID != "occasion" {
		t.Fatalf("public fields: %+v", pv.Fields)
	}
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": "2026-12-05T16:00:00+01:00",
		"name": "Anna", "email": "anna@example.com"}
	var e1 struct{ Error string }
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &e1); code != 400 || e1.Error != "invalid_fields" {
		t.Fatalf("required: %d %+v", code, e1)
	}
	body["fields"] = map[string]string{"occasion": "Birthday"}
	var b struct {
		ID     string            `json:"id"`
		Fields map[string]string `json:"fields"`
	}
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	var sb struct{ Fields map[string]string }
	if code := call(t, "PUT", ts.URL+"/v1/admin/bookings/"+b.ID+"/fields", "secret", map[string]any{"fields": map[string]string{"occasion": "Birthday", "invoice": "R-1"}}, &sb); code != 200 || sb.Fields["invoice"] != "R-1" {
		t.Fatalf("staff fields: %d %+v", code, sb)
	}
	if code := call(t, "PUT", ts.URL+"/v1/admin/bookings/"+b.ID+"/fields", "", map[string]any{"fields": map[string]string{}}, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}
}

func TestDayLoads(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	for _, h := range []int{16, 17, 18} {
		body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60,
			"start": time.Date(2026, 12, 5, h, 0, 0, 0, berlin), "name": "Anna", "email": "anna@example.com"}
		if code := call(t, "POST", adm+"/bookings", "secret", body, nil); code != 201 {
			t.Fatalf("book: %d", code)
		}
	}
	var res struct {
		Days []struct {
			Date     string
			Open     bool
			Rate     float64
			Bookings int
			Guests   int
		}
	}
	if code := call(t, "GET", adm+"/load?from=2026-12-04&to=2026-12-06", "secret", nil, &res); code != 200 || len(res.Days) != 3 {
		t.Fatalf("load: %d %+v", code, res)
	}
	sat := res.Days[1]
	if sat.Date != "2026-12-05" || sat.Bookings != 3 || sat.Guests != 12 || sat.Rate <= 0 || sat.Rate >= 1 {
		t.Fatalf("saturday: %+v", sat)
	}
	if res.Days[0].Rate != 0 || res.Days[0].Bookings != 0 {
		t.Fatalf("friday: %+v", res.Days[0])
	}
	if code := call(t, "GET", adm+"/load?from=2026-12-01&to=2027-02-01", "secret", nil, nil); code != 400 {
		t.Fatalf("too long: %d", code)
	}
	if code := call(t, "GET", adm+"/load?from=2026-12-01&to=2026-12-07", "", nil, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}
}

// the team downloads all bookings as an Excel file
func TestBookingsExport(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "Anna", "email": "anna@example.com"}
	if code := call(t, "POST", adm+"/bookings", "secret", body, nil); code != 201 {
		t.Fatalf("book: %d", code)
	}
	get := func(q string) *http.Response {
		req, _ := http.NewRequest("GET", adm+"/bookings/export"+q, nil)
		req.Header.Set("Authorization", "Bearer secret")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := get("?lang=de")
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Type"), "spreadsheetml") ||
		!strings.Contains(res.Header.Get("Content-Disposition"), ".xlsx") || res.Header.Get("Cache-Control") != "no-store" || len(data) < 100 || string(data[:2]) != "PK" {
		t.Fatalf("export: %d %v", res.StatusCode, res.Header)
	}
	if res := get("?from=2026-12-06&to=2026-12-05"); res.StatusCode != 400 {
		t.Fatalf("bad period: %d", res.StatusCode)
	}
	if code := call(t, "GET", adm+"/bookings/export", "", nil, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}
}

// UC: the guest sees what they can't do online; refused changes say not_online.
func TestGuestViewNotOnline(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	vn := fixture.Schwarzlicht()
	for i := range vn.Offers {
		if vn.Offers[i].ID == "bowling" {
			vn.Offers[i].Policy = engine.Policy{NoCancel: true, Fixed: []string{"guests"}}
		}
	}
	if err := httpapi.Seed(context.Background(), svc, vn); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, SimulatePayments: true}))
	t.Cleanup(ts.Close)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": start, "name": "A", "email": "a@example.com"}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 || b.ChangeDeadline == nil || b.CancelDeadline != nil || !slices.Equal(b.Fixed, []string{"guests"}) {
		t.Fatalf("book: %d %+v", code, b)
	}
	var e map[string]any
	if code := call(t, "PATCH", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", map[string]any{"guests": 6}, &e); code != 409 || e["error"] != "not_online" {
		t.Fatalf("fixed guests: %d %v", code, e)
	}
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/cancel?token="+b.ManageToken, "", nil, &e); code != 409 || e["error"] != "not_online" {
		t.Fatalf("no online cancel: %d %v", code, e)
	}
}

// UC: phone call "space for 8 for bowling Saturday 16:00, one hour?"
func TestQuickCheck(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	type opt struct {
		Start     time.Time
		Resources []string
	}
	var res struct {
		Fits      bool
		Open      bool
		Option    *opt
		SameDay   []opt
		OtherDays []opt
	}
	q := "/check?offer=bowling&guests=8&date=2026-12-05&duration=60&start=16:00"
	if code := call(t, "GET", adm+q, "secret", nil, &res); code != 200 || !res.Fits || res.Option == nil || len(res.Option.Resources) != 2 {
		t.Fatalf("check: %d %+v", code, res)
	}
	if !res.Option.Start.Equal(time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)) || res.SameDay == nil || res.OtherDays == nil {
		t.Fatalf("option: %+v", res)
	}
	for _, bad := range []string{"guests=8&start=25:00", "guests=8&start=", "guests=8&start=4pm", "guests=x&start=16:00"} {
		if code := call(t, "GET", adm+"/check?offer=bowling&date=2026-12-05&duration=60&"+bad, "secret", nil, nil); code != 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
	if code := call(t, "GET", adm+q, "", nil, nil); code != 401 {
		t.Fatalf("no sign-in: %d", code)
	}
	// lanes chosen by hand: the answer uses exactly those
	if code := call(t, "GET", adm+q+"&resources=lane-3,lane-4", "secret", nil, &res); code != 200 || !res.Fits || strings.Join(res.Option.Resources, ",") != "lane-3,lane-4" {
		t.Fatalf("chosen lanes: %d %+v", code, res.Option)
	}
	if code := call(t, "GET", adm+q+"&resources=nope", "secret", nil, nil); code != 400 {
		t.Fatalf("unknown resource: %d", code)
	}
}

// UC: the venue uploads a logo; the widget shows it from a public, cached URL.
func TestPictureEndpoints(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	upload := func(data []byte, token string) (int, string) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		fw, _ := w.CreateFormFile("file", "logo.png")
		_, _ = fw.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest("POST", adm+"/pictures", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out struct{ ID string }
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out.ID
	}
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	var png1 bytes.Buffer
	_ = png.Encode(&png1, img) // fully transparent: stays PNG
	if code, _ := upload(png1.Bytes(), ""); code != 401 {
		t.Fatalf("needs sign-in: %d", code)
	}
	code, id := upload(png1.Bytes(), "secret")
	if code != 201 || !strings.HasSuffix(id, ".png") {
		t.Fatalf("upload: %d %q", code, id)
	}
	if code, _ := upload([]byte("<svg onload=alert(1)>"), "secret"); code != 400 {
		t.Fatalf("svg: %d", code)
	}
	res, err := http.Get(ts.URL + "/v1/venues/schwarzlicht-insel/pictures/" + id)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("get: %d %v", res.StatusCode, res.Header)
	}
	for _, p := range []string{"0123456789abcdef0123.png", "x.js", "..%2Fbackups"} {
		res, _ := http.Get(ts.URL + "/v1/venues/schwarzlicht-insel/pictures/" + p)
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Fatalf("%s: %d", p, res.StatusCode)
		}
	}
}

// The quick check's answer says whether the asked time has gone by, so
// the admin can say "already passed" instead of "not free".
func TestQuickCheckSaysPast(t *testing.T) {
	ts, _ := server(t)
	var raw map[string]any
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/check?offer=bowling&guests=8&date=2026-12-05&duration=60&start=16:00", "secret", nil, &raw); code != 200 {
		t.Fatalf("check: %d", code)
	}
	if _, ok := raw["past"]; !ok {
		t.Fatalf("no past field: %v", raw)
	}
}

// "I have a question about E6EAE1E4": staff find the booking by the
// reference in the guest's email, cancelled ones too.
func TestFindBookingByReference(t *testing.T) {
	ts, svc := server(t)
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "Stefan", "email": "stefan@example.com"}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	if _, err := svc.Cancel(context.Background(), b.ID); err != nil {
		t.Fatal(err)
	}
	ref := booking.Reference(b.ID)
	var page booking.BookingPage
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings?ref="+url.QueryEscape(" #"+strings.ToLower(ref)), "secret", nil, &page); code != 200 ||
		len(page.Bookings) != 1 || page.Bookings[0].ID != b.ID || page.Bookings[0].Status != store.Cancelled || page.Bookings[0].ManageToken != "" {
		t.Fatalf("%d %+v", code, page)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings?ref=ZZZZ0000", "secret", nil, &page); code != 200 || len(page.Bookings) != 0 {
		t.Fatalf("unknown: %d %+v", code, page)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings?ref=x*", "secret", nil, nil); code != 400 {
		t.Fatalf("invalid: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings?ref="+ref, "", nil, nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
}
