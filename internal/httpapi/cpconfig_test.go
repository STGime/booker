package httpapi_test

import (
	"testing"
)

func TestCentralPlannerAreaWrites(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	key := func(scope string) string {
		var k struct{ Secret string }
		call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": scope, "scope": scope}, &k)
		return k.Secret
	}
	book, admin := key("book"), key("admin")
	api := ts.URL + "/api"
	var e map[string]any
	var fe map[string][]string

	// a new area: an offer with its own tables
	in := map[string]any{"area": map[string]any{"name": "Wintergarten", "default_duration": 90, "max_slots": 30, "color": "green", "position": 1}}
	if code := cp(t, "POST", api+"/areas", book, in, &e); code != 403 {
		t.Fatalf("book key: %d", code)
	}
	var area map[string]any
	if code := cp(t, "POST", api+"/areas", admin, in, &area); code != 201 {
		t.Fatalf("create: %d %v", code, area)
	}
	if area["name"] != "Wintergarten" || area["default_duration"] != 90.0 || area["max_slots"] != 30.0 || area["position"] != 1.0 {
		t.Fatalf("area: %+v", area)
	}
	aid := area["id"].(string)
	if code := cp(t, "POST", api+"/areas", admin, map[string]any{"area": map[string]any{"default_duration": 50, "color": "pink"}}, &fe); code != 422 ||
		fe["name"] == nil || fe["default_duration"] == nil || fe["color"] == nil {
		t.Fatalf("invalid: %d %v", code, fe)
	}

	// tables in it
	var tb map[string]any
	if code := cp(t, "POST", api+"/tables", admin, map[string]any{"table": map[string]any{"area_id": aid, "name": "W1", "people_count": 6}}, &tb); code != 201 {
		t.Fatalf("table: %d %v", code, tb)
	}
	if tb["area_id"] != aid || tb["people_count"] != 6.0 || tb["name"] != "W1" {
		t.Fatalf("table: %+v", tb)
	}
	tid := tb["id"].(string)
	// the area takes as many guests as its tables seat, and grows with them
	cp(t, "GET", api+"/areas/"+aid, admin, nil, &area)
	if area["max_slots"] != 6.0 {
		t.Fatalf("one table of 6: %v", area["max_slots"])
	}
	var tb2 map[string]any
	cp(t, "POST", api+"/tables", admin, map[string]any{"table": map[string]any{"area_id": aid, "name": "W2", "people_count": 8}}, &tb2)
	cp(t, "GET", api+"/areas/"+aid, admin, nil, &area)
	if area["max_slots"] != 14.0 {
		t.Fatalf("tables of 6 and 8: %v", area["max_slots"])
	}
	cp(t, "DELETE", api+"/tables/"+tb2["id"].(string), admin, nil, nil)
	if code := cp(t, "POST", api+"/tables", admin, map[string]any{"table": map[string]any{"area_id": "minigolf", "name": "X", "people_count": 2}}, &fe); code != 422 || fe["area_id"] == nil {
		t.Fatalf("pool area: %d %v", code, fe)
	}
	if code := cp(t, "PUT", api+"/tables/"+tid, admin, map[string]any{"table": map[string]any{"people_count": 8, "online_status": false}}, &tb); code != 200 ||
		tb["people_count"] != 8.0 || tb["online_status"] != false || tb["name"] != "W1" {
		t.Fatalf("update table: %d %v", code, tb)
	}
	cp(t, "PUT", api+"/tables/"+tid, admin, map[string]any{"table": map[string]any{"online_status": true}}, &tb)

	// the area is bookable at once
	var av struct {
		Days []struct {
			Slots []struct {
				Start    string
				AreaID   string `json:"area_id"`
				Duration int
			}
		}
	}
	cp(t, "GET", api+"/availabilities?people_count=4&date=2026-12-05&area_id="+aid, admin, nil, &av)
	if len(av.Days) != 1 || len(av.Days[0].Slots) == 0 || av.Days[0].Slots[0].Duration != 90 {
		t.Fatalf("availability: %+v", av)
	}

	// change the area
	if code := cp(t, "PUT", api+"/areas/"+aid, admin, map[string]any{"area": map[string]any{"name": "Garten", "default_duration": 60, "online_status": false}}, &area); code != 200 ||
		area["name"] != "Garten" || area["default_duration"] != 60.0 || area["online_status"] != false {
		t.Fatalf("update: %d %v", code, area)
	}
	var cfg struct {
		ResourceTypes []struct {
			ID   string
			Name map[string]string
		}
	}
	call(t, "GET", adm+"/config", "secret", nil, &cfg)
	for _, rt := range cfg.ResourceTypes {
		if rt.ID == aid && rt.Name["de"] != "Garten" {
			t.Fatalf("its kind of table keeps the old name: %v", rt.Name)
		}
	}
	if code := cp(t, "PUT", api+"/areas/nope", admin, map[string]any{"area": map[string]any{"name": "x"}}, &e); code != 404 {
		t.Fatalf("unknown: %d", code)
	}
	cp(t, "PUT", api+"/areas/"+aid, admin, map[string]any{"area": map[string]any{"online_status": true}}, &area)

	// a booking on the table: the table and the area can't go
	res := map[string]any{"reservation": map[string]any{"start": av.Days[0].Slots[0].Start, "area_id": aid, "people_count": 4,
		"contact": map[string]any{"last": "Lovelace", "mail": "ada@example.com"}}}
	if code := cp(t, "POST", api+"/reservations", book, res, &e); code != 201 {
		t.Fatalf("book: %d %v", code, e)
	}
	if code := cp(t, "DELETE", api+"/tables/"+tid, admin, nil, &e); code != 422 {
		t.Fatalf("delete busy table: %d %v", code, e)
	}
	if code := cp(t, "DELETE", api+"/areas/"+aid, admin, nil, &e); code != 422 {
		t.Fatalf("delete busy area: %d %v", code, e)
	}
	bid := e["id"]
	_ = bid
	var bs []map[string]any
	cp(t, "GET", api+"/bookings?date=2026-12-05", admin, nil, &bs)
	for _, b := range bs {
		if b["area_id"] == aid {
			cp(t, "DELETE", api+"/bookings/"+b["id"].(string), admin, nil, nil)
		}
	}
	if code := cp(t, "DELETE", api+"/tables/"+tid, admin, nil, &tb); code != 200 {
		t.Fatalf("delete table: %d %v", code, tb)
	}
	if code := cp(t, "DELETE", api+"/areas/"+aid, admin, nil, &area); code != 200 {
		t.Fatalf("delete area: %d %v", code, area)
	}
	if code := cp(t, "GET", api+"/areas/"+aid, admin, nil, &e); code != 404 {
		t.Fatalf("after delete: %d", code)
	}
}
