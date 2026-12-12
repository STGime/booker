package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
)

// Venue owner A must never read or change venue B's data. The test fills
// venue B (the pilot fixture) with a booking, guest note, block, API key,
// invite, backup, attachment, message thread and picture, then calls EVERY
// route of the API (read from the route table, so new routes are covered
// automatically) as the owner of another venue A:
//
//  1. with B's venue id and B's ids in the path: never 2xx, never 5xx;
//  2. with A's own venue id but B's ids (IDOR): whatever the status, no
//     answer ever contains B's data;
//  3. CentralPlanner-shaped /api routes with A's API key: B's booking id is
//     not found, lists don't contain B's data;
//  4. guest routes with B's booking id but no or a wrong manage token: never
//     2xx.
//
// Afterwards B's data must be exactly as before (nothing changed, deleted
// or restored into A).
func TestTenantIsolationEveryRoute(t *testing.T) {
	base, _, svc := accountsServer(t)
	ctx := context.Background()
	const victim = "schwarzlicht-insel"
	markers := []string{"Zora Victimova", "zora@victim.test", "5550199", "VictimBlock", "victim-note-secret", "victim-contract", "victim-thread", "Victim-Kasse"}

	// ---- venue B: the victim's data
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	b, err := svc.Book(ctx, victim, booking.Request{OfferID: "bowling", Guests: 2, Date: "2026-12-05", Duration: 60, Start: start,
		Name: "Zora Victimova", Email: "zora@victim.test", Phone: "+49 30 5550199", Lang: "de", Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SetGuestNote(ctx, victim, b.GuestKey, "victim-note-secret"); err != nil {
		t.Fatal(err)
	}
	cfg, _ := svc.Engine(ctx, victim)
	blk, _, err := svc.AddBlock(ctx, victim, booking.BlockRequest{ResourceIDs: []string{cfg.Venue().Resources[0].ID},
		Start: start.Add(4 * time.Hour), End: start.Add(5 * time.Hour), Reason: "VictimBlock"})
	if err != nil {
		t.Fatal(err)
	}
	_, key, err := svc.CreateAPIKey(ctx, victim, "Victim-Kasse", "admin", "owner")
	if err != nil {
		t.Fatal(err)
	}
	inv, _, err := svc.Invite(ctx, victim, "friend@victim.test", "book", "owner")
	if err != nil {
		t.Fatal(err)
	}
	att, err := svc.AddAttachment(ctx, b.ID, "victim-contract.pdf", []byte("%PDF-1.4 victim"))
	if err != nil {
		t.Fatal(err)
	}
	th, err := svc.StartThread(ctx, victim, booking.FromVenue, "owner", "victim-thread", "victim-thread body")
	if err != nil {
		t.Fatal(err)
	}
	bk, err := svc.CreateBackup(ctx, victim, "manual")
	if err != nil {
		t.Fatal(err)
	}
	pic, err := svc.AddPicture(ctx, victim, pngBytes())
	if err != nil {
		t.Fatal(err)
	}
	before := victimState(t, svc, victim, b.GuestKey)

	// ---- venue A: the attacker's own venue and API key
	var mine booking.MyVenue
	if code := call(t, "POST", base+"/v1/me/venues", "tok-evil", map[string]any{"name": "Kugel", "timeZone": "Europe/Berlin"}, &mine); code != 201 {
		t.Fatalf("attacker venue: %d", code)
	}
	var created struct{ Secret string }
	call(t, "POST", base+"/v1/admin/venues/"+mine.ID+"/api-keys", "tok-evil", map[string]any{"name": "mine", "scope": "admin"}, &created)

	ids := map[string]string{
		"id": b.ID, "att": att.ID, "key": b.GuestKey, "name": bk.Name, "thread": th.ID, "user": "owner",
		"number": "TB-2026-0001", "pic": pic,
	}
	// sub-resource ids by the collection they follow
	byColl := map[string]string{"blocks": blk.ID, "api-keys": key.ID, "invites": inv.ID, "webhooks": "wh_victim"}

	routes := routeTable(t)
	if len(routes) < 150 {
		t.Fatalf("route table too small (%d): parsing broke?", len(routes))
	}
	hit := 0
	for _, rt := range routes {
		method, path := rt[0], rt[1]
		switch {
		case strings.HasPrefix(path, "/v1/admin/"), strings.HasPrefix(path, "/v1/platform/"):
			// 1. B's venue and ids, as A's owner (session) and with A's API key
			u := fill(path, victim, ids, byColl)
			for _, as := range []string{"tok-evil", created.Secret} {
				if as == "" {
					continue
				}
				code, body := raw(t, method, base+u, as, "")
				hit++
				if code >= 200 && code < 300 || code >= 500 {
					t.Errorf("%s %s as other venue: %d %s", method, u, code, cut(body))
				}
				leaks(t, method+" "+u, body, markers)
			}
			// 2. A's own venue with B's ids
			if strings.Contains(path, "{venue}") {
				u := fill(path, mine.ID, ids, byColl)
				code, body := raw(t, method, base+u, "tok-evil", "")
				hit++
				// 503 "not set up" (payments, email in tests) is A's own venue
				if code >= 500 && !(code == 503 && (strings.Contains(body, "billing_offline") || strings.Contains(body, "email_disabled"))) {
					t.Errorf("%s %s: %d %s", method, u, code, cut(body))
				}
				leaks(t, method+" "+u, body, markers)
			}
		case strings.HasPrefix(path, "/api/"):
			// 3. CentralPlanner-shaped API with A's key
			if created.Secret == "" {
				t.Fatal("attacker has no API key")
			}
			u := fill(path, mine.ID, ids, byColl)
			code, body := raw(t, method, base+u, "", created.Secret)
			hit++
			if strings.Contains(path, "{id}") && code >= 200 && code < 300 || code >= 500 {
				t.Errorf("%s %s with another venue's key: %d %s", method, u, code, cut(body))
			}
			leaks(t, method+" "+u, body, markers)
		case strings.HasPrefix(path, "/v1/bookings/{id}"):
			// 4. a guest's booking without its manage token
			u := fill(path, victim, ids, byColl)
			for _, tok := range []string{"", "wrong-token-0123456789"} {
				code, body := rawGuest(t, method, base+u, tok)
				hit++
				if code >= 200 && code < 300 || code >= 500 {
					t.Errorf("%s %s without the guest's token: %d %s", method, u, code, cut(body))
				}
				leaks(t, method+" "+u, body, markers)
			}
		}
	}
	t.Logf("%d calls over %d routes", hit, len(routes))

	// B is untouched, and nothing of B ended up in A
	if after := victimState(t, svc, victim, b.GuestKey); after != before {
		t.Errorf("venue B changed by venue A's calls:\nbefore %s\nafter  %s", before, after)
	}
	if a := victimState(t, svc, mine.ID, b.GuestKey); func() bool {
		for _, m := range markers {
			if strings.Contains(a, m) {
				return true
			}
		}
		return false
	}() {
		t.Errorf("venue B's data copied into venue A: %s", a)
	}
}

// routeTable: every registered route as [method, path].
func routeTable(t *testing.T) [][2]string {
	t.Helper()
	var out [][2]string
	for _, f := range []string{"api.go", "cpcompat.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?m)^\s*m\.HandleFunc\("([A-Z]+) ([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
			out = append(out, [2]string{m[1], m[2]})
		}
	}
	return out
}

// fill puts the venue and the victim's ids into a route pattern.
func fill(path, venue string, ids, byColl map[string]string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if !strings.HasPrefix(p, "{") {
			continue
		}
		name := strings.Trim(p, "{}.")
		v := ids[name]
		if name == "venue" {
			v = venue
		}
		if name == "id" && i > 0 {
			if c, ok := byColl[parts[i-1]]; ok {
				v = c
			}
		}
		if v == "" {
			v = "x"
		}
		parts[i] = v
	}
	return strings.Join(parts, "/")
}

// raw calls with a bearer token (session or API key) or a CentralPlanner
// x-api-key; the body is "{}" for writes.
func raw(t *testing.T, method, url, bearer, cpKey string) (int, string) {
	t.Helper()
	var body io.Reader
	if method != "GET" && method != "DELETE" {
		body = strings.NewReader("{}")
	}
	req, _ := http.NewRequest(method, url, body)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cpKey != "" {
		req.Header.Set("x-api-key", cpKey)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func rawGuest(t *testing.T, method, url, token string) (int, string) {
	t.Helper()
	var body io.Reader
	if method != "GET" {
		body = strings.NewReader("{}")
	}
	req, _ := http.NewRequest(method, url, body)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("X-Manage-Token", token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func leaks(t *testing.T, what, body string, markers []string) {
	t.Helper()
	for _, m := range markers {
		if strings.Contains(body, m) {
			t.Errorf("%s answered venue B's data (%q): %s", what, m, cut(body))
		}
	}
}

func pngBytes() []byte {
	var buf bytes.Buffer
	_ = png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	return buf.Bytes()
}

func cut(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// victimState: everything of a venue the attacker could touch, as one
// comparable string.
func victimState(t *testing.T, svc *booking.Service, venue, guestKey string) string {
	t.Helper()
	ctx := context.Background()
	var parts []any
	from, to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	bs, _ := svc.Store.Bookings(ctx, venue, from, to)
	blocks, _ := svc.Store.Blocks(ctx, venue, from, to)
	atts := map[string]any{}
	for _, b := range bs {
		as, _ := svc.Store.Attachments(ctx, venue, b.ID)
		atts[b.ID] = as
	}
	parts = append(parts, bs, blocks, atts)
	note, _ := svc.Store.GetGuestNote(ctx, venue, guestKey)
	keys, _ := svc.APIKeys(ctx, venue)
	invs, _ := svc.Invites(ctx, venue)
	bks, _ := svc.Backups(ctx, venue)
	ms, _ := svc.Members(ctx, venue)
	th, _ := svc.Store.Threads(ctx, venue)
	files, _ := svc.Store.ListFiles(ctx, "")
	var mine []string
	for _, f := range files {
		if strings.Contains(f.Key, venue) {
			mine = append(mine, f.Key)
		}
	}
	e, _ := svc.Engine(ctx, venue)
	var cfg engine.Venue
	if e != nil {
		cfg = e.Venue()
	}
	parts = append(parts, note, keys, invs, bks, ms, th, mine, cfg)
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(parts)
	return buf.String()
}
