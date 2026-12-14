package httpapi_test

import (
	"testing"
)

func TestCentralPlannerContactWrites(t *testing.T) {
	ts, _ := server(t)
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	key := func(scope string) string {
		var k struct{ Secret string }
		call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": scope, "scope": scope}, &k)
		return k.Secret
	}
	view, book, admin := key("view"), key("book"), key("admin")
	api := ts.URL + "/api"
	var e map[string]any

	// create, wrapped as CentralPlanner sends it
	in := map[string]any{"contact": map[string]any{"title": "Frau", "first": "Grace", "last": "Hopper", "mail": "grace@example.com",
		"phone": "+49 30 5555", "company": "Navy", "street": "Hauptstr. 1", "zip": "10115", "city": "Berlin", "note": "Kommt oft",
		"newsletter": "subscribed"}}
	if code := cp(t, "POST", api+"/contacts", view, in, &e); code != 403 {
		t.Fatalf("view creates: %d", code)
	}
	var c map[string]map[string]any
	if code := cp(t, "POST", api+"/contacts", book, in, &c); code != 201 {
		t.Fatalf("create: %d %v", code, c)
	}
	got := c["contact"]
	if got["first"] != "Grace" || got["last"] != "Hopper" || got["title"] != "Ms" || got["city"] != "Berlin" || got["company"] != "Navy" ||
		got["note"] != "Kommt oft" || got["newsletter"] != "subscribed" {
		t.Fatalf("created: %+v", got)
	}
	id := got["id"].(string)
	// the same address again: 422 naming the contact
	if code := cp(t, "POST", api+"/contacts", book, in, &e); code != 422 || e["contact_id"] != id {
		t.Fatalf("twice: %d %v", code, e)
	}
	// missing name: a field error as in CentralPlanner
	var fe map[string][]string
	if code := cp(t, "POST", api+"/contacts", book, map[string]any{"contact": map[string]any{"mail": "x@example.com"}}, &fe); code != 422 || fe["last"] == nil {
		t.Fatalf("no name: %d %v", code, fe)
	}

	// update changes only what is given; tags by name (our addition)
	up := map[string]any{"contact": map[string]any{"city": "Hamburg", "last": "Hopper-Smith", "tags": []string{"VIP"}, "newsletter": "unsubscribed"}}
	if code := cp(t, "PUT", api+"/contacts/"+id, book, up, &c); code != 200 {
		t.Fatalf("update: %d %v", code, c)
	}
	got = c["contact"]
	if got["city"] != "Hamburg" || got["street"] != "Hauptstr. 1" || got["first"] != "Grace" || got["last"] != "Hopper-Smith" ||
		got["note"] != "Kommt oft" || got["newsletter"] != "unsubscribed" {
		t.Fatalf("updated: %+v", got)
	}
	if tags := got["tags"].([]any); len(tags) != 1 || tags[0] != "VIP" {
		t.Fatalf("tags: %v", got["tags"])
	}
	// unsubscribed here: an integration can't subscribe the address again
	if code := cp(t, "PUT", api+"/contacts/"+id, book, map[string]any{"contact": map[string]any{"newsletter": "subscribed"}}, &e); code != 422 {
		t.Fatalf("resubscribe: %d %v", code, e)
	}
	if code := cp(t, "PUT", api+"/contacts/nope0000000000000000", book, up, &e); code != 404 {
		t.Fatalf("unknown: %d", code)
	}

	// tags: create (kept with no guest), rename everywhere, delete
	var tg map[string]map[string]any
	if code := cp(t, "POST", api+"/tags", book, map[string]any{"tag": map[string]any{"name": "Geburtstag"}}, &tg); code != 201 || tg["tag"]["name"] != "Geburtstag" {
		t.Fatalf("create tag: %d %v", code, tg)
	}
	var list []map[string]map[string]any
	if cp(t, "GET", api+"/tags", book, nil, &list); len(list) != 2 {
		t.Fatalf("tags: %+v", list)
	}
	var vip string
	for _, x := range list {
		if x["tag"]["name"] == "VIP" {
			vip = x["tag"]["id"].(string)
		}
	}
	if code := cp(t, "PUT", api+"/tags/"+vip, book, map[string]any{"tag": map[string]any{"name": "Stammgast"}}, &tg); code != 200 || tg["tag"]["name"] != "Stammgast" {
		t.Fatalf("rename: %d %v", code, tg)
	}
	cp(t, "GET", api+"/contacts/"+id, book, nil, &c)
	if tags := c["contact"]["tags"].([]any); len(tags) != 1 || tags[0] != "Stammgast" {
		t.Fatalf("renamed on the contact: %v", c["contact"]["tags"])
	}
	// tag ids on a contact
	if code := cp(t, "PUT", api+"/contacts/"+id, book, map[string]any{"contact": map[string]any{"tag_ids": []string{tg["tag"]["id"].(string)}}}, &c); code != 200 {
		t.Fatalf("tag ids: %d %v", code, c)
	}
	if code := cp(t, "DELETE", api+"/tags/"+tg["tag"]["id"].(string), book, nil, &tg); code != 200 {
		t.Fatalf("delete tag: %d", code)
	}
	cp(t, "GET", api+"/contacts/"+id, book, nil, &c)
	if c["contact"]["tags"] != nil && len(c["contact"]["tags"].([]any)) != 0 {
		t.Fatalf("deleted tag stays: %v", c["contact"]["tags"])
	}
	if code := cp(t, "POST", api+"/tags", book, map[string]any{"tag": map[string]any{"name": ""}}, &fe); code != 422 || fe["name"] == nil {
		t.Fatalf("empty tag: %d %v", code, fe)
	}

	// delete erases the contact; needs admin access
	if code := cp(t, "DELETE", api+"/contacts/"+id, book, nil, &e); code != 403 {
		t.Fatalf("book deletes: %d", code)
	}
	if code := cp(t, "DELETE", api+"/contacts/"+id, admin, nil, &c); code != 200 {
		t.Fatalf("delete: %d %v", code, c)
	}
	if code := cp(t, "GET", api+"/contacts/"+id, book, nil, &e); code != 404 {
		t.Fatalf("after delete: %d", code)
	}
}
