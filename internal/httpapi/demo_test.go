package httpapi_test

import (
	"context"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/httpapi"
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
	// signing out deletes the copy
	if code := call(t, "POST", ts.URL+"/v1/demo/logout", s2.Token, nil, nil); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	if _, err := svc.Store.GetVenue(ctx, s2.Venue); err == nil {
		t.Fatal("copy kept after sign-out")
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/"+s2.Venue+"/config", s2.Token, nil, nil); code == 200 {
		t.Fatal("signed-out session still works")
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
