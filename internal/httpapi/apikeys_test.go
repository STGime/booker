package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/fixture"
)

// An owner creates keys; a read key reads its venue's bookings, a write key
// books; neither reaches settings, the team, other venues or /me; a revoked
// key stops.
func TestAPIKeys(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	var created struct {
		Key    map[string]any `json:"key"`
		Secret string         `json:"secret"`
	}
	if code := call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Kasse", "scope": "read"}, &created); code != 201 || len(created.Secret) < 40 || created.Key["scope"] != "view" {
		t.Fatalf("create: %d %+v", code, created)
	}
	read := created.Secret
	call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Website", "scope": "book"}, &created)
	write := created.Secret
	if created.Key["scope"] != "book" {
		t.Fatalf("book key: %+v", created.Key)
	}
	call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Setup", "scope": "admin"}, &created)
	admin := created.Secret
	if code := call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "X", "scope": "owner"}, nil); code != 201 {
		t.Fatalf("legacy scope owner: %d", code)
	}
	if code := call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "X", "scope": "root"}, nil); code != 400 {
		t.Fatalf("bad scope: %d", code)
	}
	var list struct{ Keys []map[string]any }
	call(t, "GET", adm+"/api-keys", "secret", nil, &list)
	if len(list.Keys) != 4 || list.Keys[0]["prefix"] == "" {
		t.Fatalf("list: %+v", list)
	}
	for _, k := range list.Keys {
		if fmt.Sprint(k) == read || k["secret"] != nil {
			t.Fatal("list shows a secret")
		}
	}
	body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "API", "email": "api@example.com"}
	cases := []struct {
		method, url, key string
		body             any
		want             int
	}{
		// view: sees bookings and the day plan, nothing else
		{"GET", adm + "/bookings?from=2026-12-05&to=2026-12-05", read, nil, 200},
		{"GET", adm + "/day?date=2026-12-05", read, nil, 200},
		{"GET", adm + "/config", read, nil, 200},
		{"GET", adm + "/guests", read, nil, 403},
		{"POST", adm + "/bookings", read, body, 403},
		{"POST", adm + "/blocks", read, map[string]any{}, 403},
		// book: bookings and the day's work, no settings
		{"POST", adm + "/bookings", write, body, 201},
		{"GET", adm + "/guests", write, nil, 200},
		{"PUT", adm + "/config", write, map[string]any{}, 403},
		{"GET", adm + "/backups", write, nil, 403},
		{"GET", adm + "/guests/x/export", write, nil, 403},
		// admin: settings too, but never team, keys, backups or GDPR
		{"GET", adm + "/backups", admin, nil, 403},
		{"GET", adm + "/guests/x/export", admin, nil, 403},
		{"GET", adm + "/bookings/export", admin, nil, 403},
		{"DELETE", adm + "/guests/x", admin, nil, 403},
		{"POST", adm + "/config/validate", admin, map[string]any{}, 400},
		{"GET", adm + "/members", admin, nil, 403},
		{"GET", adm + "/api-keys", admin, nil, 403},
		{"POST", adm + "/api-keys", admin, map[string]any{"name": "more", "scope": "admin"}, 403},
		{"POST", adm + "/emails/test", admin, map[string]any{}, 403},
		{"GET", ts.URL + "/v1/me", admin, nil, 403},
		{"GET", ts.URL + "/v1/platform/venues", write, nil, 403},
		{"GET", ts.URL + "/v1/admin/venues/other/bookings", read, nil, 403},
		{"GET", adm + "/bookings", "vk_unknown", nil, 401},
	}
	for _, c := range cases {
		if code := call(t, c.method, c.url, c.key, c.body, nil); code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.url, code, c.want)
		}
	}
	// revoke the read key (its id from the list, by name: both share a created time)
	id := ""
	for _, k := range list.Keys {
		if k["name"] == "Kasse" {
			id = k["id"].(string)
		}
	}
	if code := call(t, "DELETE", adm+"/api-keys/"+id, "secret", nil, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code := call(t, "GET", adm+"/day?date=2026-12-05", read, nil, nil); code != 401 {
		t.Fatalf("revoked key: %d", code)
	}
	if code := call(t, "GET", adm+"/guests", write, nil, nil); code != 200 {
		t.Fatalf("other key after revoke: %d", code)
	}
	// an admin key changes settings, but not where guest emails link to
	var cfg map[string]any
	call(t, "GET", adm+"/config", admin, nil, &cfg)
	if code := call(t, "PUT", adm+"/config", admin, cfg, nil); code != 200 {
		t.Fatalf("admin key saves config: %d", code)
	}
	cfg["emails"] = map[string]any{"manageUrl": "https://evil.example/manage"}
	if code := call(t, "PUT", adm+"/config", admin, cfg, nil); code != 403 {
		t.Fatalf("admin key changes the manage link: %d", code)
	}
	if code := call(t, "PUT", adm+"/config", "secret", cfg, nil); code != 200 {
		t.Fatalf("person changes the manage link: %d", code)
	}
	_ = http.MethodGet
}

func TestBookingListPaging(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	for h := 14; h < 20; h++ {
		body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
			"start": time.Date(2026, 12, 5, h, 0, 0, 0, berlin), "name": fmt.Sprint("G", h), "email": "g@example.com"}
		if code := call(t, "POST", adm+"/bookings", "secret", body, nil); code != 201 {
			t.Fatalf("book %d: %d", h, code)
		}
	}
	var seen []string
	cursor := ""
	for page := 0; page < 5; page++ {
		var p struct {
			Bookings []struct {
				Name    string    `json:"name"`
				StartAt time.Time `json:"start_at"`
			}
			Total      *int
			NextCursor string
		}
		code := call(t, "GET", adm+"/bookings?from=2026-12-05&to=2026-12-05&limit=4&cursor="+cursor, "secret", nil, &p)
		if code != 200 || page == 0 && (p.Total == nil || *p.Total != 6) || page > 0 && p.Total != nil {
			t.Fatalf("page %d: %d %+v", page, code, p)
		}
		for _, b := range p.Bookings {
			seen = append(seen, b.Name)
		}
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
	}
	if fmt.Sprint(seen) != "[G14 G15 G16 G17 G18 G19]" {
		t.Fatalf("pages: %v", seen)
	}
	for _, q := range []string{"limit=0", "limit=501", "cursor=bad", "from=x", "status=gone", "from=2026-01-01&to=2027-06-01"} {
		if code := call(t, "GET", adm+"/bookings?"+q, "secret", nil, nil); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
}

func TestAvailabilityRange(t *testing.T) {
	ts, _ := server(t)
	var r struct {
		Days []struct {
			Date  string
			Slots []map[string]any
		}
	}
	url := ts.URL + v + "/availability/range?offer=bowling&guests=4&duration=60&from=2026-12-05&to=2026-12-11"
	if code := call(t, "GET", url, "", nil, &r); code != 200 || len(r.Days) != 7 || r.Days[0].Date != "2026-12-05" || len(r.Days[0].Slots) == 0 {
		t.Fatalf("%d %+v", code, r)
	}
	for _, q := range []string{"from=2026-12-05&to=2026-12-25", "from=2026-12-10&to=2026-12-05", "from=x&to=y"} {
		if code := call(t, "GET", ts.URL+v+"/availability/range?offer=bowling&guests=4&duration=60&"+q, "", nil, nil); code != 400 {
			t.Errorf("%s: %d", q, code)
		}
	}
}

func TestDocsPage(t *testing.T) {
	ts, _ := server(t)
	for path, want := range map[string]string{"/v1/docs": "text/html", "/v1/docs/swagger-ui-bundle.js": "text/javascript", "/v1/docs/swagger-ui.css": "text/css", "/v1/docs/init.js": "text/javascript"} {
		res, err := http.Get(ts.URL + path)
		if err != nil || res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), want) {
			t.Errorf("%s: %v %v %s", path, err, res.StatusCode, res.Header.Get("Content-Type"))
		}
		res.Body.Close()
	}
	if res, _ := http.Get(ts.URL + "/v1/docs/../openapi.json"); res.StatusCode == 200 && strings.Contains(res.Header.Get("Content-Type"), "javascript") {
		t.Error("path escape")
	}
	if res, _ := http.Get(ts.URL + "/v1/docs/other.js"); res.StatusCode != 404 {
		t.Errorf("unknown file: %d", res.StatusCode)
	}
}

// Malformed or unknown keys from one address are cut off after a few tries;
// a key never learns whether another venue's booking exists.
func TestAPIKeyGuessing(t *testing.T) {
	ts, svc := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	other := fixture.Schwarzlicht()
	other.ID = "other"
	if err := svc.SetVenue(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	var created struct{ Secret string }
	call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Kasse", "scope": "write"}, &created)
	key := created.Secret
	// someone else's booking id: same answer as an unknown id
	var b struct{ ID string }
	body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "A", "email": "a@example.com"}
	if code := call(t, "POST", adm+"/bookings", key, body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	var ob struct{ ID string }
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/other/bookings", "secret", body, &ob); code != 201 {
		t.Fatalf("book other: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+b.ID+"/attachments", key, nil, nil); code != 200 {
		t.Fatalf("own booking: %d", code)
	}
	for _, id := range []string{"doesnotexist", ob.ID} {
		if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+id+"/attachments", key, nil, nil); code != 404 {
			t.Fatalf("booking %s: %d", id, code)
		}
	}
	for i := 0; i < 20; i++ {
		bad := "vk_" + strings.Repeat("a", 39) + fmt.Sprint(i%10)
		if i%2 == 1 {
			bad = "vk_short"
		}
		if code := call(t, "GET", adm+"/bookings", bad, nil, nil); code != 401 {
			t.Fatalf("bad key %d: %d", i, code)
		}
	}
	if code := call(t, "GET", adm+"/bookings", "vk_"+strings.Repeat("b", 40), nil, nil); code != 429 {
		t.Fatalf("after 20 bad keys: %d", code)
	}
}

// order=key pages through guests by key with a keyset cursor.
func TestGuestPagingByKey(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	for h := 14; h < 19; h++ {
		body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
			"start": time.Date(2026, 12, 5, h, 0, 0, 0, berlin), "name": fmt.Sprint("G", h), "email": fmt.Sprintf("g%d@example.com", h)}
		if code := call(t, "POST", adm+"/bookings", "secret", body, nil); code != 201 {
			t.Fatalf("book %d: %d", h, code)
		}
	}
	var keys []string
	cursor := ""
	for n := 0; n < 10; n++ {
		var p struct {
			Guests     []struct{ Key string }
			Total      int
			NextCursor string
		}
		if code := call(t, "GET", adm+"/guests?order=key&limit=2&cursor="+cursor, "secret", nil, &p); code != 200 || p.Total != 5 {
			t.Fatalf("page %d: %d %+v", n, code, p)
		}
		for _, g := range p.Guests {
			keys = append(keys, g.Key)
		}
		if p.NextCursor == "" {
			break
		}
		cursor = p.NextCursor
	}
	if len(keys) != 5 {
		t.Fatalf("keys: %v", keys)
	}
	for i := 1; i < len(keys); i++ {
		if keys[i-1] >= keys[i] {
			t.Fatalf("not ordered or repeated: %v", keys)
		}
	}
	if code := call(t, "GET", adm+"/guests?order=name", "secret", nil, nil); code != 400 {
		t.Fatalf("bad order: %d", code)
	}
}
