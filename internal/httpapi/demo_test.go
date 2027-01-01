package httpapi_test

import (
	"context"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
)

// demoSetup: the demo venue, a waiting list that gives demo access, and a
// confirmed address with its password.
func demoSetup(t *testing.T) (*httptest.Server, *booking.Service, string) {
	t.Helper()
	mem := store.NewMemory()
	svc := booking.New(mem)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := httpapi.SeedDemo(ctx, svc, "demo", "Demo Bowling"); err != nil {
		t.Fatal(err)
	}
	box := &mailbox{}
	wl := &waitlist.Service{Store: mem, Sender: box, From: "x@site.test", SiteURL: "https://site.test", AppURL: "https://site.test/app/",
		Demo: true, Now: svc.Now}
	_ = wl.Join(ctx, waitlist.Join{Email: "anna@example.com"})
	tok := regexp.MustCompile(`\?t=(\S+)`).FindStringSubmatch(box.msgs[0].Text)[1]
	if _, err := wl.Confirm(ctx, tok); err != nil {
		t.Fatal(err)
	}
	pw := regexp.MustCompile(`(?m)^Password: (\S+)$`).FindStringSubmatch(box.msgs[1].Text)[1]
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{DemoVenue: "demo", Waitlist: wl, AllowedOrigins: []string{"*"}}))
	t.Cleanup(ts.Close)
	return ts, svc, pw
}

func TestDemoSession(t *testing.T) {
	ts, svc, pw := demoSetup(t)
	ctx := context.Background()
	login := ts.URL + "/v1/demo/login"

	if code := call(t, "POST", login, "", map[string]string{"email": "anna@example.com", "password": "wrong-0000"}, nil); code != 401 {
		t.Fatalf("wrong password: %d", code)
	}
	var s struct {
		Token, Venue string
		ExpiresAt    time.Time
	}
	if code := call(t, "POST", login, "", map[string]string{"email": "Anna@example.com", "password": pw}, &s); code != 200 || !store.IsSandbox(s.Venue) || s.Token == "" {
		t.Fatalf("login: %d %+v", code, s)
	}

	// the session sees its own copy, as its admin
	var me struct {
		Demo   bool
		Venues []booking.MyVenue
		User   struct{ Email string }
	}
	if code := call(t, "GET", ts.URL+"/v1/me", s.Token, nil, &me); code != 200 || !me.Demo || len(me.Venues) != 1 || me.Venues[0].ID != s.Venue || me.User.Email != "anna@example.com" {
		t.Fatalf("me: %+v", me)
	}
	adm := ts.URL + "/v1/admin/venues/" + s.Venue
	var cfg map[string]any
	if code := call(t, "GET", adm+"/config", s.Token, nil, &cfg); code != 200 {
		t.Fatalf("config: %d", code)
	}
	cfg["name"] = "Anna's Bowling"
	if code := call(t, "PUT", adm+"/config", s.Token, cfg, nil); code != 200 {
		t.Fatalf("change the copy: %d", code)
	}
	if v, _ := svc.Store.GetVenue(ctx, "demo"); v.Name != "Demo Bowling" {
		t.Fatal("the demo venue itself changed")
	}
	// nothing else: not the demo venue, no team, keys, backups, new venues
	for _, c := range []struct{ method, url string }{
		{"GET", ts.URL + "/v1/admin/venues/demo/config"},
		{"GET", adm + "/members"},
		{"GET", adm + "/api-keys"},
		{"GET", adm + "/backups"},
		{"POST", ts.URL + "/v1/me/venues"},
		{"GET", ts.URL + "/v1/platform/venues"},
	} {
		if code := call(t, c.method, c.url, s.Token, map[string]any{"name": "x"}, nil); code != 403 {
			t.Errorf("%s %s: %d", c.method, c.url, code)
		}
	}
	// a forged or changed token is nobody
	if code := call(t, "GET", ts.URL+"/v1/me", s.Token+"x", nil, nil); code != 401 {
		t.Fatalf("forged: %d", code)
	}

	// signing in again starts fresh: a new copy, the old one is gone
	var s2 struct{ Token, Venue string }
	call(t, "POST", login, "", map[string]string{"email": "anna@example.com", "password": pw}, &s2)
	if s2.Venue == s.Venue {
		t.Fatal("same copy again")
	}
	if _, err := svc.Store.GetVenue(ctx, s.Venue); err == nil {
		t.Fatal("old copy kept")
	}
	// the old session can't bring its copy back
	if code := call(t, "PUT", adm+"/config", s.Token, cfg, nil); code == 200 {
		t.Fatal("old session changed its deleted copy")
	}
	if _, err := svc.Store.GetVenue(ctx, s.Venue); err == nil {
		t.Fatal("old copy recreated")
	}
	// signing out deletes the copy
	if code := call(t, "POST", ts.URL+"/v1/demo/logout", s2.Token, nil, nil); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	if _, err := svc.Store.GetVenue(ctx, s2.Venue); err == nil {
		t.Fatal("copy kept after sign-out")
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/"+s2.Venue+"/config", s2.Token, nil, nil); code != 401 {
		t.Fatalf("signed-out session: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/me", s2.Token, nil, nil); code != 401 {
		t.Fatalf("signed-out me: %d", code)
	}
	cfg["id"] = s2.Venue
	if code := call(t, "PUT", ts.URL+"/v1/admin/venues/"+s2.Venue+"/config", s2.Token, cfg, nil); code == 200 {
		t.Fatal("signed-out session changed its copy")
	}
	if _, err := svc.Store.GetVenue(ctx, s2.Venue); err == nil {
		t.Fatal("copy recreated after sign-out")
	}
}

func TestDemoLoginLimits(t *testing.T) {
	ts, _, _ := demoSetup(t)
	n := 0
	for i := 0; i < 30; i++ {
		code := call(t, "POST", ts.URL+"/v1/demo/login", "", map[string]string{"email": "anna@example.com", "password": "guess-1000"}, nil)
		if code == 429 {
			break
		}
		n++
	}
	if n > 10 {
		t.Fatalf("guesses before the brake: %d", n)
	}
}

// Signing in with the right password isn't held back by sign-ins before.
func TestDemoLoginOnlyFailuresCount(t *testing.T) {
	ts, _, pw := demoSetup(t)
	for i := 0; i < 12; i++ {
		if code := call(t, "POST", ts.URL+"/v1/demo/login", "", map[string]string{"email": "anna@example.com", "password": pw}, nil); code != 200 {
			t.Fatalf("sign-in %d: %d", i+1, code)
		}
	}
}

func TestDemoQuestions(t *testing.T) {
	ts, svc, pw := demoSetup(t)
	var s struct{ Token string }
	call(t, "POST", ts.URL+"/v1/demo/login", "", map[string]string{"email": "anna@example.com", "password": pw}, &s)
	q := ts.URL + "/v1/demo/question"
	if code := call(t, "POST", q, s.Token, map[string]string{"message": "  ", "page": "day"}, nil); code != 400 {
		t.Fatalf("empty: %d", code)
	}
	if code := call(t, "POST", q, "", map[string]string{"message": "hi"}, nil); code != 401 {
		t.Fatalf("not signed in: %d", code)
	}
	if code := call(t, "POST", q, s.Token, map[string]string{"message": "Can I import from CentralPlanner?", "page": "settings/offers", "lang": "de"}, nil); code != 202 {
		t.Fatalf("ask: %d", code)
	}
	qs, _ := svc.Store.Questions(context.Background())
	if len(qs) != 1 || qs[0].Email != "anna@example.com" || qs[0].Page != "settings/offers" || qs[0].Lang != "de" {
		t.Fatalf("stored: %+v", qs)
	}
	// a handful per hour
	n := 1
	for i := 0; i < 10; i++ {
		if call(t, "POST", q, s.Token, map[string]string{"message": "again"}, nil) == 429 {
			break
		}
		n++
	}
	if n != httpapi.QuestionsPerHour {
		t.Fatalf("questions before the brake: %d", n)
	}
}

func TestPlatformQuestions(t *testing.T) {
	mem := store.NewMemory()
	svc := booking.New(mem)
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret"}))
	defer ts.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	_ = mem.InsertQuestion(ctx, store.Question{ID: "q1", Email: "a@example.com", Message: "hi", CreatedAt: now})
	var out struct{ Questions []store.Question }
	if code := call(t, "GET", ts.URL+"/v1/platform/questions", "secret", nil, &out); code != 200 || len(out.Questions) != 1 {
		t.Fatalf("list: %d %+v", code, out)
	}
	if code := call(t, "GET", ts.URL+"/v1/platform/questions", "", nil, nil); code != 401 {
		t.Fatalf("anonymous: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/platform/questions/q1/answered", "secret", nil, nil); code != 204 {
		t.Fatalf("answered: %d", code)
	}
	qs, _ := mem.Questions(ctx)
	if qs[0].AnsweredAt == nil {
		t.Fatal("not marked")
	}
	if code := call(t, "DELETE", ts.URL+"/v1/platform/questions/q1", "secret", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if qs, _ := mem.Questions(ctx); len(qs) != 0 {
		t.Fatal("not deleted")
	}
	// none: an empty list, not null (the admin shows null as still loading)
	var raw map[string]any
	if call(t, "GET", ts.URL+"/v1/platform/questions", "secret", nil, &raw); raw["questions"] == nil {
		t.Fatalf("no questions: %v, want []", raw)
	}
}

// "Ask us!" on the website: no account, an email address to answer to.
func TestSiteQuestions(t *testing.T) {
	mem := store.NewMemory()
	svc := booking.New(mem)
	capt := &notify.Capture{}
	api := httpapi.New(svc, httpapi.Config{QuestionsTo: "team@x.test", Notifier: &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example"}})
	ts := httptest.NewServer(api)
	defer ts.Close()
	q := ts.URL + "/v1/questions"
	ctx := context.Background()
	for name, in := range map[string]map[string]string{
		"no address":  {"message": "hi"},
		"bad address": {"email": "nope", "message": "hi"},
		"no message":  {"email": "a@x.test", "message": "  "},
	} {
		if code := call(t, "POST", q, "", in, nil); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	// a bot filling the hidden field: the usual answer, nothing kept
	if code := call(t, "POST", q, "", map[string]string{"email": "bot@x.test", "message": "buy", "website": "http://spam"}, nil); code != 202 {
		t.Fatalf("honeypot: %d", code)
	}
	if qs, _ := mem.Questions(ctx); len(qs) != 0 {
		t.Fatalf("honeypot kept: %+v", qs)
	}
	if code := call(t, "POST", q, "", map[string]string{"email": " Ola@X.test ", "message": "Geht das auch für Escape Rooms?", "page": "/de/preise", "lang": "de"}, nil); code != 202 {
		t.Fatalf("ask: %d", code)
	}
	qs, _ := mem.Questions(ctx)
	if len(qs) != 1 || qs[0].Email != "ola@x.test" || qs[0].Page != "site/de/preise" || qs[0].Lang != "de" {
		t.Fatalf("stored: %+v", qs)
	}
	api.WaitEmails()
	if m := capt.To("team@x.test"); len(m) != 1 || m[0].ReplyTo != "ola@x.test" || !strings.Contains(m[0].Text, "Escape Rooms") {
		t.Fatalf("email: %+v", capt.Sent())
	}
	// five a day per address
	n := 1
	for i := 0; i < 10; i++ {
		if call(t, "POST", q, "", map[string]string{"email": "ola@x.test", "message": "again"}, nil) == 429 {
			break
		}
		n++
	}
	if n != 5 {
		t.Fatalf("questions before the brake: %d", n)
	}
}

// A demo session reaches its own copy only: not a real venue, not another
// visitor's copy, and not their bookings by id.
func TestDemoSessionReachesNoOtherVenue(t *testing.T) {
	ts, svc, pw := demoSetup(t)
	ctx := context.Background()
	real, err := svc.CreateVenue(ctx, "owner-1", "owner@venue.test", "Real Bowling", "Europe/Berlin", "de")
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateSandbox(ctx, "demo", svc.Now().Add(booking.SandboxTTL))
	if err != nil {
		t.Fatal(err)
	}
	var s struct{ Token, Venue string }
	if code := call(t, "POST", ts.URL+"/v1/demo/login", "", map[string]string{"email": "anna@example.com", "password": pw}, &s); code != 200 {
		t.Fatalf("login: %d", code)
	}
	if s.Venue == other {
		t.Fatal("got the other visitor's copy")
	}
	for _, v := range []string{real.ID, other} {
		for _, path := range []string{"/config", "/bookings?from=2026-12-01&to=2026-12-31", "/guests", "/access-log"} {
			url := ts.URL + "/v1/admin/venues/" + v + path
			if code := call(t, "GET", url, s.Token, nil, nil); code != 403 {
				t.Errorf("GET %s: %d, want 403", url, code)
			}
		}
		if code := call(t, "POST", ts.URL+"/v1/platform/venues/"+v+"/access", s.Token, map[string]string{"reason": "just looking around"}, nil); code != 403 {
			t.Errorf("opening %s with a reason: %d, want 403", v, code)
		}
	}
	// another copy's bookings, by id: as if they did not exist
	bs, err := svc.Store.Bookings(ctx, other, svc.Now().AddDate(0, -1, 0), svc.Now().AddDate(0, 2, 0))
	if err != nil || len(bs) == 0 {
		t.Fatalf("the other copy has no bookings to try: %v", err)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+bs[0].ID+"/attachments", s.Token, nil, nil); code != 404 {
		t.Errorf("another copy's booking: %d, want 404", code)
	}
	// and the session's own list has its copy only
	var me struct{ Venues []booking.MyVenue }
	call(t, "GET", ts.URL+"/v1/me", s.Token, nil, &me)
	if len(me.Venues) != 1 || me.Venues[0].ID != s.Venue {
		t.Fatalf("me: %+v", me.Venues)
	}
}
