package httpapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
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
	if code := call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Kasse", "scope": "read"}, &created); code != 201 || len(created.Secret) < 40 || created.Key["scope"] != "read" {
		t.Fatalf("create: %d %+v", code, created)
	}
	read := created.Secret
	call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Website", "scope": "write"}, &created)
	write := created.Secret
	var list struct{ Keys []map[string]any }
	call(t, "GET", adm+"/api-keys", "secret", nil, &list)
	if len(list.Keys) != 2 || list.Keys[0]["prefix"] == "" {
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
		{"GET", adm + "/bookings?from=2026-12-05&to=2026-12-05", read, nil, 200},
		{"GET", adm + "/guests", read, nil, 200},
		{"POST", adm + "/bookings", read, body, 403},  // read only
		{"POST", adm + "/bookings", write, body, 201}, // write books
		{"GET", adm + "/members", write, nil, 403},    // owner route
		{"GET", adm + "/api-keys", write, nil, 403},   // keys don't manage keys
		{"PUT", adm + "/config", write, map[string]any{}, 403},
		{"GET", ts.URL + "/v1/me", write, nil, 403},
		{"GET", ts.URL + "/v1/platform/venues", write, nil, 403},
		{"GET", ts.URL + "/v1/admin/venues/other/bookings", read, nil, 403},
		{"GET", adm + "/bookings", "vk_unknown", nil, 401},
	}
	for _, c := range cases {
		if code := call(t, c.method, c.url, c.key, c.body, nil); code != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.url, code, c.want)
		}
	}
	// revoke the read key (its id from the list)
	id := list.Keys[0]["id"].(string)
	if code := call(t, "DELETE", adm+"/api-keys/"+id, "secret", nil, nil); code != 200 {
		t.Fatalf("revoke: %d", code)
	}
	if code := call(t, "GET", adm+"/guests", read, nil, nil); code != 401 {
		t.Fatalf("revoked key: %d", code)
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
			Total      int
			NextCursor string
		}
		if code := call(t, "GET", adm+"/bookings?from=2026-12-05&to=2026-12-05&limit=4&cursor="+cursor, "secret", nil, &p); code != 200 || p.Total != 6 {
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
