package httpapi_test

import (
	"testing"
)

func TestCentralPlannerBookingWrites(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	key := func(scope string) string {
		var k struct{ Secret string }
		call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": scope, "scope": scope}, &k)
		return k.Secret
	}
	view, book := key("view"), key("book")
	api := ts.URL + "/api"
	var e map[string]any
	var fe map[string][]string

	var c map[string]map[string]any
	cp(t, "POST", api+"/contacts", book, map[string]any{"contact": map[string]any{"first": "Ada", "last": "Lovelace", "mail": "ada@example.com"}}, &c)
	ada := c["contact"]["id"].(string)
	cp(t, "POST", api+"/contacts", book, map[string]any{"contact": map[string]any{"first": "Grace", "last": "Hopper", "phone": "+49 30 5555"}}, &c)
	grace := c["contact"]["id"].(string)

	// a booking as CentralPlanner's API sends it (top-level fields)
	in := map[string]any{"type": "SingleBooking", "contact_id": ada, "area_id": "bowling", "date": "2026-12-05", "hour": 16, "minute": 0,
		"number_guests": 4, "note": "Geburtstag", "duration": 120, "table_ids": []string{"lane-3"}, "send_confirmation": false}
	if code := cp(t, "POST", api+"/bookings", view, in, &e); code != 403 {
		t.Fatalf("view books: %d", code)
	}
	var b map[string]any
	if code := cp(t, "POST", api+"/bookings?includes=tables+contact", book, in, &b); code != 201 {
		t.Fatalf("book: %d %v", code, b)
	}
	if b["contact_id"] != ada || b["hour"] != 16.0 || b["duration"] != 120.0 || b["number_guests"] != 4.0 || b["note"] != "Geburtstag" ||
		b["status"] != "accepted" || b["webform"] != false || b["type"] != "SingleBooking" {
		t.Fatalf("booking: %+v", b)
	}
	if tb := b["tables"].([]any); len(tb) != 1 || tb[0].(map[string]any)["id"] != "lane-3" {
		t.Fatalf("tables: %v", b["tables"])
	}
	id := b["id"].(string)
	// the contact's bookings count it
	cp(t, "GET", api+"/contacts/"+ada, book, nil, &c)

	// missing fields: field errors
	if code := cp(t, "POST", api+"/bookings", book, map[string]any{"area_id": "bowling"}, &fe); code != 422 || fe["contact_id"] == nil || fe["date"] == nil || fe["number_guests"] == nil {
		t.Fatalf("missing: %d %v", code, fe)
	}
	if code := cp(t, "POST", api+"/bookings", book, map[string]any{"contact_id": ada, "area_id": "nope", "date": "2026-12-05", "hour": 16, "minute": 0, "number_guests": 2}, &fe); code != 422 || fe["area_id"] == nil {
		t.Fatalf("unknown area: %d %v", code, fe)
	}
	// the same lane again: taken
	if code := cp(t, "POST", api+"/bookings", book, in, &e); code != 422 {
		t.Fatalf("lane twice: %d %v", code, e)
	}

	// change: time, guests, note, contact
	up := map[string]any{"hour": 18, "number_guests": 8, "note": "Doch später", "contact_id": grace}
	if code := cp(t, "PUT", api+"/bookings/"+id+"?includes=contact", book, up, &b); code != 200 {
		t.Fatalf("update: %d %v", code, b)
	}
	if b["hour"] != 18.0 || b["number_guests"] != 8.0 || b["note"] != "Doch später" || b["contact_id"] != grace || b["date"] != "2026-12-05" || b["duration"] != 120.0 {
		t.Fatalf("updated: %+v", b)
	}
	if b["contact"].(map[string]any)["last"] != "Hopper" {
		t.Fatalf("contact: %v", b["contact"])
	}
	if code := cp(t, "PUT", api+"/bookings/"+id, book, map[string]any{"area_id": "minigolf"}, &fe); code != 422 || fe["area_id"] == nil {
		t.Fatalf("area change: %d %v", code, fe)
	}
	if code := cp(t, "PUT", api+"/bookings/nope000000000000", book, up, &e); code != 404 {
		t.Fatalf("unknown: %d", code)
	}

	// recurring: weekly until a date, one group
	rec := map[string]any{"type": "RecurringBooking", "contact_id": grace, "area_id": "bowling", "date": "2027-01-05", "hour": 18, "minute": 0,
		"number_guests": 4, "recurring_spacing": "w-1", "recurring_last_date": "2027-01-26"}
	if code := cp(t, "POST", api+"/bookings", book, rec, &b); code != 201 || b["type"] != "RecurringBooking" || b["group_id"] == nil || b["date"] != "2027-01-05" {
		t.Fatalf("recurring: %d %v", code, b)
	}
	var bs []map[string]any
	cp(t, "GET", api+"/bookings?date=2027-01-19", view, nil, &bs)
	if len(bs) != 1 || bs[0]["group_id"] != b["group_id"] {
		t.Fatalf("third week: %+v", bs)
	}
	rec["recurring_spacing"] = "x-1"
	if code := cp(t, "POST", api+"/bookings", book, rec, &fe); code != 422 || fe["recurring_spacing"] == nil {
		t.Fatalf("bad spacing: %d %v", code, fe)
	}
}
