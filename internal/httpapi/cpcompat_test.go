package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// cp calls the CentralPlanner-shaped API with a key in x-api-key.
func cp(t *testing.T, method, url, key string, body any, out any) int {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rd)
	if key != "" {
		req.Header.Set("x-api-key", key)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: %d %s", method, url, res.StatusCode, raw)
		}
	}
	return res.StatusCode
}

func TestCentralPlannerAPI(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	key := func(scope string) string {
		var k struct{ Secret string }
		call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": scope, "scope": scope}, &k)
		return k.Secret
	}
	view, book := key("view"), key("book")
	api := ts.URL + "/api"

	var e map[string]string
	if code := cp(t, "GET", api+"/me", "", nil, &e); code != 401 || e["error"] != "not-authorized" {
		t.Fatalf("no key: %d %v", code, e)
	}
	if code := cp(t, "GET", api+"/me", "vk_"+strings.Repeat("x", 40), nil, nil); code != 401 {
		t.Fatalf("bad key: %d", code)
	}
	var me struct {
		Accounts []map[string]any
	}
	if code := cp(t, "GET", api+"/me", view, nil, &me); code != 200 || me.Accounts[0]["id"] != "schwarzlicht-insel" || me.Accounts[0]["timezone"] != "Europe/Berlin" {
		t.Fatalf("me: %d %+v", code, me)
	}
	// the query parameter works too (as in CentralPlanner)
	if code := cp(t, "GET", api+"/check_connection?apikey="+view, "", nil, nil); code != 200 {
		t.Fatalf("apikey param: %d", code)
	}

	var areas []map[string]any
	cp(t, "GET", api+"/areas?includes=tables", view, nil, &areas)
	if len(areas) == 0 || areas[0]["default_duration"] == nil || areas[0]["tables"] == nil {
		t.Fatalf("areas: %+v", areas)
	}
	var tables []map[string]any
	if cp(t, "GET", api+"/tables?perpage=2", view, nil, &tables); len(tables) != 2 {
		t.Fatalf("tables paging: %d", len(tables))
	}

	var av struct {
		Days []struct {
			Date  string
			Slots []struct {
				Start    string
				AreaID   string `json:"area_id"`
				Duration int
			}
		}
	}
	if code := cp(t, "GET", api+"/availabilities?people_count=4&date=2026-12-05&area_id=bowling", view, nil, &av); code != 200 || len(av.Days) != 1 || len(av.Days[0].Slots) == 0 {
		t.Fatalf("availability: %d %+v", code, av)
	}
	slot := av.Days[0].Slots[0]
	if code := cp(t, "GET", api+"/availabilities?date=2026-12-05", view, nil, &e); code != 422 {
		t.Fatalf("no people_count: %d", code)
	}
	if code := cp(t, "GET", api+"/availabilities?people_count=4&date_from=2026-12-05&date_to=2026-12-31", view, nil, &e); code != 422 {
		t.Fatalf("range too long: %d", code)
	}

	res := map[string]any{"reservation": map[string]any{"start": slot.Start, "area_id": slot.AreaID, "people_count": 4, "note": "Birthday",
		"contact": map[string]any{"first": "Ada", "last": "Lovelace", "mail": "ada@example.com", "phone": "+49 30 1234"}}}
	// a view key can't book
	if code := cp(t, "POST", api+"/reservations", view, res, &e); code != 403 {
		t.Fatalf("view books: %d", code)
	}
	var b map[string]any
	if code := cp(t, "POST", api+"/reservations", book, res, &b); code != 201 || b["status"] != "auto_accepted" || b["number_guests"] != 4.0 || b["webform"] != true {
		t.Fatalf("reserve: %d %+v", code, b)
	}
	if c := b["contact"].(map[string]any); c["last"] != "Lovelace" || c["first"] != "Ada" {
		t.Fatalf("contact: %+v", c)
	}
	if ts := b["tables"].([]any); len(ts) == 0 {
		t.Fatal("no tables")
	}
	// the same slot again: gone (422), as CentralPlanner answers
	for i := 0; i < 20; i++ {
		var x any
		if code := cp(t, "POST", api+"/reservations", book, res, &x); code == 422 {
			break
		} else if code != 201 {
			t.Fatalf("again: %d %v", code, x)
		}
		if i == 19 {
			t.Fatal("never full")
		}
	}

	// an offer with a deposit needs the widget's payment: refused, nothing held
	dep := map[string]any{"reservation": map[string]any{"start": "2026-12-05T16:00:00+01:00", "area_id": "kids-party", "people_count": 9,
		"contact": map[string]any{"last": "Hopper", "mail": "grace@example.com"}}}
	if code := cp(t, "POST", api+"/reservations", book, dep, &e); code != 422 || !strings.Contains(e["description"], "deposit") {
		t.Fatalf("deposit offer: %d %v", code, e)
	}
	var avk struct {
		Days []struct {
			Slots []struct {
				AreaID string `json:"area_id"`
			}
		}
	}
	cp(t, "GET", api+"/availabilities?people_count=9&date=2026-12-05", view, nil, &avk)
	for _, d := range avk.Days {
		for _, sl := range d.Slots {
			if sl.AreaID == "kids-party" {
				t.Fatal("deposit offer offered")
			}
		}
	}

	var bs []map[string]any
	if code := cp(t, "GET", api+"/bookings?date=2026-12-05&includes=contact", view, nil, &bs); code != 200 || len(bs) == 0 || bs[0]["contact"] == nil {
		t.Fatalf("bookings: %d %+v", code, bs)
	}
	var count map[string]int
	if cp(t, "GET", api+"/bookings/count?date=2026-12-05", view, nil, &count); count["total_entries"] != len(bs) {
		t.Fatalf("count: %v vs %d", count, len(bs))
	}
	id := b["id"].(string)
	var one map[string]any
	if code := cp(t, "GET", api+"/bookings/"+id, view, nil, &one); code != 200 || one["id"] != id {
		t.Fatalf("booking: %d", code)
	}
	if code := cp(t, "DELETE", api+"/bookings/"+id, view, nil, &e); code != 403 {
		t.Fatalf("view cancels: %d", code)
	}
	if code := cp(t, "DELETE", api+"/bookings/"+id, book, nil, &one); code != 200 || one["status"] != "declined" {
		t.Fatalf("cancel: %d %+v", code, one)
	}

	// contacts need book access
	if code := cp(t, "GET", api+"/contacts", view, nil, &e); code != 403 {
		t.Fatalf("view contacts: %d", code)
	}
	var cs []map[string]map[string]any
	if code := cp(t, "GET", api+"/contacts/search?first=Ada&last=Lovelace&mail=ada@example.com", book, nil, &cs); code != 200 || len(cs) != 1 || cs[0]["contact"]["mail"] != "ada@example.com" || cs[0]["contact"]["newsletter"] != "not_subscribed" {
		t.Fatalf("search: %d %+v", code, cs)
	}
	if cp(t, "GET", api+"/contacts/search?phone=030%201234&last=lovelace", book, nil, &cs); len(cs) != 1 {
		t.Fatalf("national phone: %+v", cs)
	}
	if cp(t, "GET", api+"/contacts/search?first=Grace&last=Lovelace", book, nil, &cs); len(cs) != 0 {
		t.Fatalf("all terms must match: %+v", cs)
	}
	// tags with spaces get ids that work in paths
	call(t, "PUT", adm+"/guests/"+cs0(t, api, book)+"/tags", "secret", map[string]any{"tags": []string{"Stamm Gast"}}, nil)
	var tags []map[string]map[string]any
	cp(t, "GET", api+"/tags", book, nil, &tags)
	if len(tags) != 1 || tags[0]["tag"]["name"] != "Stamm Gast" {
		t.Fatalf("tags: %+v", tags)
	}
	var tg map[string]map[string]any
	if code := cp(t, "GET", api+"/tags/"+tags[0]["tag"]["id"].(string), book, nil, &tg); code != 200 || tg["tag"]["name"] != "Stamm Gast" {
		t.Fatalf("tag: %d %+v", code, tg)
	}
	var c1 map[string]map[string]any
	if code := cp(t, "GET", api+"/contacts/"+cs0(t, api, book), book, nil, &c1); code != 200 || c1["contact"]["last"] != "Lovelace" {
		t.Fatalf("contact: %d", code)
	}
	var ft []map[string]any
	if code := cp(t, "GET", api+"/custom_field_types", view, nil, &ft); code != 200 {
		t.Fatalf("field types: %d", code)
	}
	// configuration is read-only here
	if code := cp(t, "POST", api+"/areas", book, map[string]any{}, &e); code != 405 || e["error"] != "not-supported" {
		t.Fatalf("write: %d %v", code, e)
	}
	// another venue's booking is not found
	if code := cp(t, "GET", api+"/bookings/doesnotexist0000000000", view, nil, &e); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
}

func cs0(t *testing.T, api, key string) string {
	var cs []map[string]map[string]any
	cp(t, "GET", api+"/contacts/search?mail=ada@example.com", key, nil, &cs)
	if len(cs) != 1 {
		t.Fatalf("contact: %+v", cs)
	}
	return cs[0]["contact"]["id"].(string)
}
