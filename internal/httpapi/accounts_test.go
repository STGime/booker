package httpapi_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

// fakeAuth: the token is "tok-<user id>".
type fakeAuth struct {
	users map[string]*auth.User
	iat   map[string]time.Time // when each user's token was made (default: unknown)
}

func (f fakeAuth) Verify(_ context.Context, tok string) (auth.Claims, error) {
	id, ok := strings.CutPrefix(tok, "tok-")
	if !ok {
		return auth.Claims{}, auth.ErrToken
	}
	return auth.Claims{UserID: id, IssuedAt: f.iat[id]}, nil
}

func (f fakeAuth) User(_ context.Context, id string) (auth.User, error) {
	u, ok := f.users[id]
	if !ok {
		return auth.User{}, auth.ErrNoUser
	}
	return *u, nil
}

func (f fakeAuth) UserByEmail(_ context.Context, email string) (auth.User, error) {
	for _, u := range f.users {
		if strings.EqualFold(u.Email, email) {
			return *u, nil
		}
	}
	return auth.User{}, auth.ErrNoUser
}

func accountsServer(t *testing.T) (string, fakeAuth, *booking.Service) {
	t.Helper()
	now := time.Now()
	fa := fakeAuth{iat: map[string]time.Time{}, users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
		"other": {ID: "other", Email: "other@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "Boss@x.test", EmailConfirmedAt: &now},
		"fake":  {ID: "fake", Email: "boss2@x.test"}, // superuser email, not confirmed
		"evil":  {ID: "evil", Email: "evil@x.test", EmailConfirmedAt: &now},
	}}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	svc.FullFeatures = func(string) bool { return true } // plan limits: plan_test.go
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"},
		Auth: fa, Superusers: []string{"boss@x.test", " boss2@x.test"}, AuthURL: "https://p.eurobase.app", AuthPublicKey: "eb_pk_x"}))
	t.Cleanup(ts.Close)
	return ts.URL, fa, svc
}

func TestAccountsAndRoles(t *testing.T) {
	base, fa, _ := accountsServer(t)
	var cfg map[string]any
	if code := call(t, "GET", base+"/v1/auth/config", "", nil, &cfg); code != 200 || cfg["publicKey"] != "eb_pk_x" || cfg["enabled"] != true {
		t.Fatalf("auth config: %d %v", code, cfg)
	}
	if code := call(t, "GET", base+"/v1/me", "", nil, nil); code != 401 {
		t.Fatalf("me without sign-in: %d", code)
	}
	if code := call(t, "GET", base+"/v1/me", "tok-nobody", nil, nil); code != 401 {
		t.Fatalf("deleted account: %d", code)
	}

	// self-service signup
	var v booking.MyVenue
	if code := call(t, "POST", base+"/v1/me/venues", "tok-owner", map[string]any{"name": "Kugelbahn Nord", "timeZone": "Europe/Berlin", "lang": "de"}, &v); code != 201 || v.ID != "kugelbahn-nord" || v.Plan != store.PlanTrial || v.TrialEnds == nil {
		t.Fatalf("create venue: %d %+v", code, v)
	}
	if code := call(t, "POST", base+"/v1/me/venues", "secret", map[string]any{"name": "X", "timeZone": "Europe/Berlin"}, nil); code != 403 {
		t.Fatalf("dev token can't own venues: %d", code)
	}
	var me struct {
		Super  bool              `json:"super"`
		Venues []booking.MyVenue `json:"venues"`
	}
	call(t, "GET", base+"/v1/me", "tok-owner", nil, &me)
	if me.Super || len(me.Venues) != 1 || me.Venues[0].Role != "admin" {
		t.Fatalf("me: %+v", me)
	}
	vb := base + "/v1/admin/venues/kugelbahn-nord"

	// strangers get nothing; owners everything
	for _, p := range []string{"/day?date=2026-12-05", "/config", "/guests", "/members"} {
		if code := call(t, "GET", vb+p, "tok-other", nil, nil); code != 403 {
			t.Errorf("stranger %s: %d", p, code)
		}
		if code := call(t, "GET", vb+p, "tok-owner", nil, nil); code != 200 {
			t.Errorf("owner %s: %d", p, code)
		}
	}
	// team
	// no account yet: an invite (accepted when they first sign in)
	var inv struct{ Invite store.Invite }
	if code := call(t, "POST", vb+"/members", "tok-owner", map[string]any{"email": "Newbie@x.test", "role": "view"}, &inv); code != 202 || inv.Invite.Email != "newbie@x.test" || inv.Invite.Role != "view" || inv.Invite.InvitedBy != "owner@x.test" {
		t.Fatalf("invite: %d %+v", code, inv)
	}
	var team struct {
		Members []store.Membership
		Invites []store.Invite
	}
	if call(t, "GET", vb+"/members", "tok-owner", nil, &team); len(team.Invites) != 1 {
		t.Fatalf("invites: %+v", team)
	}
	// someone else signing in with another address gets nothing
	call(t, "GET", base+"/v1/me", "tok-other", nil, nil)
	if call(t, "GET", vb+"/members", "tok-owner", nil, &team); len(team.Invites) != 1 {
		t.Fatalf("taken by another: %+v", team)
	}
	// an unconfirmed account with the address can't take it either
	fa.users["newbie"] = &auth.User{ID: "newbie", Email: "newbie@x.test"}
	if code := call(t, "GET", base+"/v1/me", "tok-newbie", nil, nil); code != 403 {
		t.Fatalf("unconfirmed: %d", code)
	}
	// confirmed, but with a token made before: not taken (someone may have
	// kept a token from before the real owner confirmed the address)
	confirmed := time.Now()
	fa.users["newbie"].EmailConfirmedAt = &confirmed
	fa.iat["newbie"] = confirmed.Add(-time.Hour)
	call(t, "GET", base+"/v1/me", "tok-newbie", nil, nil)
	if call(t, "GET", vb+"/members", "tok-owner", nil, &team); len(team.Invites) != 1 {
		t.Fatalf("stale token took the invite: %+v", team)
	}
	// a sign-in after the confirmation: they join with the invited role
	fa.iat["newbie"] = confirmed.Add(time.Minute)
	var me2 struct{ Venues []map[string]any }
	call(t, "GET", base+"/v1/me", "tok-newbie", nil, &me2)
	if len(me2.Venues) != 1 || me2.Venues[0]["id"] != "kugelbahn-nord" {
		t.Fatalf("joined: %+v", me2)
	}
	call(t, "GET", vb+"/members", "tok-owner", nil, &team)
	joined := false
	for _, m := range team.Members {
		joined = joined || m.UserID == "newbie" && m.Role == "view"
	}
	if !joined || len(team.Invites) != 0 {
		t.Fatalf("after joining: %+v", team)
	}
	// withdrawing an invite
	call(t, "POST", vb+"/members", "tok-owner", map[string]any{"email": "later@x.test", "role": "book"}, &inv)
	if code := call(t, "DELETE", vb+"/invites/"+inv.Invite.ID, "tok-staff", nil, nil); code != 403 {
		t.Fatalf("staff withdraws: %d", code)
	}
	if code := call(t, "DELETE", vb+"/invites/"+inv.Invite.ID, "tok-owner", nil, nil); code != 204 {
		t.Fatalf("withdraw: %d", code)
	}
	if call(t, "GET", vb+"/members", "tok-owner", nil, &team); len(team.Invites) != 0 {
		t.Fatalf("withdrawn: %+v", team)
	}
	if code := call(t, "POST", vb+"/members", "tok-owner", map[string]any{"email": "STAFF@x.test", "role": "staff"}, nil); code != 201 {
		t.Fatalf("add staff: %d", code)
	}
	// staff: day plan and bookings yes; settings, backups, team, GDPR no
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b store.Booking
	if code := call(t, "POST", vb+"/bookings", "tok-staff", map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60, "start": start, "name": "Anna", "email": "anna@x.test"}, &b); code != 201 {
		t.Fatalf("staff books: %d", code)
	}
	if code := call(t, "POST", base+"/v1/admin/bookings/"+b.ID+"/cancel", "tok-staff", nil, nil); code != 200 {
		t.Fatalf("staff cancels: %d", code)
	}
	// the booking's history says who did it (#29); a stranger can't read it
	var hist struct {
		History []struct{ Actor, Action, Detail string }
	}
	for i := 0; i < 50; i++ { // written in the background
		call(t, "GET", base+"/v1/admin/bookings/"+b.ID+"/history", "tok-staff", nil, &hist)
		if len(hist.History) >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(hist.History) != 2 || hist.History[0].Action != "created" || hist.History[1].Action != "cancelled" ||
		hist.History[0].Actor != "staff@x.test" || hist.History[1].Actor != "staff@x.test" || !strings.Contains(hist.History[0].Detail, "2026-12-05") {
		t.Fatalf("history: %+v", hist)
	}
	if strings.Contains(hist.History[0].Detail, "Anna") || strings.Contains(hist.History[0].Detail, "anna@") {
		t.Fatal("guest data in the history")
	}
	if code := call(t, "GET", base+"/v1/admin/bookings/"+b.ID+"/history", "tok-other", nil, nil); code != 403 {
		t.Fatalf("stranger reads history: %d", code)
	}
	if code := call(t, "POST", base+"/v1/admin/bookings/"+b.ID+"/cancel", "tok-other", nil, nil); code != 403 {
		t.Fatalf("stranger cancels via booking route: %d", code)
	}
	for _, x := range [][2]string{{"PUT", "/config"}, {"GET", "/backups"}, {"POST", "/backups"}, {"GET", "/members"}, {"DELETE", "/guests/" + b.GuestKey}, {"GET", "/guests/" + b.GuestKey + "/export"}, {"GET", "/bookings/export"}} {
		if code := call(t, x[0], vb+x[1], "tok-staff", map[string]any{}, nil); code != 403 {
			t.Errorf("staff %s %s: %d", x[0], x[1], code)
		}
	}
	if code := call(t, "GET", vb+"/guests/"+b.GuestKey, "tok-staff", nil, nil); code != 200 {
		t.Errorf("staff sees a guest: %d", code)
	}
	// view: sees the day plan and bookings, changes nothing
	if code := call(t, "PATCH", vb+"/members/staff", "tok-owner", map[string]any{"role": "view"}, nil); code != 200 {
		t.Fatalf("to view: %d", code)
	}
	for _, p := range []string{"/day?date=2026-12-05", "/bookings?from=2026-12-05&to=2026-12-05", "/config"} {
		if code := call(t, "GET", vb+p, "tok-staff", nil, nil); code != 200 {
			t.Errorf("view %s: %d", p, code)
		}
	}
	if code := call(t, "POST", vb+"/bookings", "tok-staff", map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60, "start": start, "name": "Bea", "email": "bea@x.test"}, nil); code != 403 {
		t.Errorf("view books: %d", code)
	}
	if code := call(t, "POST", base+"/v1/admin/bookings/"+b.ID+"/restore", "tok-staff", nil, nil); code != 403 {
		t.Errorf("view restores: %d", code)
	}
	if code := call(t, "GET", vb+"/guests", "tok-staff", nil, nil); code != 403 {
		t.Errorf("view lists guests: %d", code)
	}
	var vme struct{ Venues []booking.MyVenue }
	if call(t, "GET", base+"/v1/me", "tok-staff", nil, &vme); len(vme.Venues) != 1 || vme.Venues[0].Role != "view" {
		t.Errorf("view me: %+v", vme)
	}
	if code := call(t, "PATCH", vb+"/members/staff", "tok-owner", map[string]any{"role": "viewer"}, nil); code != 400 {
		t.Errorf("unknown role: %d", code)
	}
	if code := call(t, "PATCH", vb+"/members/owner", "tok-owner", map[string]any{"role": "view"}, nil); code != 409 {
		t.Errorf("last admin to view: %d", code)
	}
	// last owner stays
	if code := call(t, "DELETE", vb+"/members/owner", "tok-owner", nil, nil); code != 409 {
		t.Fatalf("remove last owner: %d", code)
	}
	if code := call(t, "PATCH", vb+"/members/staff", "tok-owner", map[string]any{"role": "owner"}, nil); code != 200 {
		t.Fatalf("promote: %d", code)
	}
	if code := call(t, "GET", vb+"/backups", "tok-staff", nil, nil); code != 200 {
		t.Fatalf("promoted takes effect at once: %d", code)
	}
	if code := call(t, "DELETE", vb+"/members/staff", "tok-owner", nil, nil); code != 204 {
		t.Fatalf("remove: %d", code)
	}
	if code := call(t, "GET", vb+"/day?date=2026-12-05", "tok-staff", nil, nil); code != 403 {
		t.Fatalf("removed member keeps access: %d", code)
	}

	// superuser: every venue; an unconfirmed account with that email: no
	call(t, "GET", base+"/v1/me", "tok-boss", nil, &me)
	if !me.Super || len(me.Venues) < 2 {
		t.Fatalf("superuser: %+v", me)
	}
	// a venue they don't belong to: first say why (logged for the venue)
	var e struct {
		Code string `json:"error"`
	}
	if code := call(t, "GET", base+"/v1/admin/venues/schwarzlicht-insel/backups", "tok-boss", nil, &e); code != 403 || e.Code != "access_reason_required" {
		t.Fatalf("superuser without a reason: %d %+v", code, e)
	}
	if code := call(t, "POST", base+"/v1/platform/venues/schwarzlicht-insel/access", "tok-boss", map[string]string{"reason": "ok"}, nil); code != 400 {
		t.Fatalf("too short: %d", code)
	}
	if code := call(t, "POST", base+"/v1/platform/venues/schwarzlicht-insel/access", "tok-boss", map[string]string{"reason": "Support-Anfrage #12"}, nil); code != 201 {
		t.Fatalf("grant: %d", code)
	}
	if code := call(t, "GET", base+"/v1/admin/venues/schwarzlicht-insel/backups", "tok-boss", nil, nil); code != 200 {
		t.Fatalf("superuser access: %d", code)
	}
	if code := call(t, "GET", base+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-05", "tok-fake", nil, nil); code != 403 {
		t.Fatalf("unconfirmed superuser email: %d", code)
	}
	if code := call(t, "GET", base+"/v1/me", "tok-fake", nil, nil); code != 403 {
		t.Fatalf("unconfirmed accounts get nothing: %d", code)
	}
	// an unconfirmed account is neither added nor invited (it may not be the address's owner's)
	if code := call(t, "POST", vb+"/members", "tok-owner", map[string]any{"email": "boss2@x.test", "role": "owner"}, nil); code != 409 {
		t.Fatalf("adding an unconfirmed account: %d", code)
	}
	var tm struct{ Members []store.Membership }
	call(t, "GET", vb+"/members", "tok-owner", nil, &tm)
	for _, m := range tm.Members {
		if m.UserID == "fake" {
			t.Fatal("unconfirmed account added")
		}
	}

	// suspended accounts are refused at once, even with a valid token
	now := time.Now()
	fa.users["owner"].BannedAt = &now
	if code := call(t, "GET", vb+"/day?date=2026-12-05", "tok-owner", nil, nil); code != 403 {
		t.Fatalf("suspended: %d", code)
	}
}

// An owner of venue "kugel" must not reach the team of venue "kugel-bahn"
// by choosing a user id that makes the two ids look alike.
func TestNoCrossVenueTeamChanges(t *testing.T) {
	base, _, svc := accountsServer(t)
	var victim, mine booking.MyVenue
	call(t, "POST", base+"/v1/me/venues", "tok-owner", map[string]any{"name": "Kugel Bahn", "timeZone": "Europe/Berlin"}, &victim)
	call(t, "POST", base+"/v1/me/venues", "tok-evil", map[string]any{"name": "Kugel", "timeZone": "Europe/Berlin"}, &mine)
	if victim.ID != "kugel-bahn" || mine.ID != "kugel" {
		t.Fatalf("%+v %+v", victim, mine)
	}
	vb := base + "/v1/admin/venues/kugel"
	for _, u := range []string{"bahn-owner", "owner"} {
		if code := call(t, "DELETE", vb+"/members/"+u, "tok-evil", nil, nil); code != 404 {
			t.Errorf("delete %s: %d", u, code)
		}
		if code := call(t, "PATCH", vb+"/members/"+u, "tok-evil", map[string]any{"role": "staff"}, nil); code != 404 {
			t.Errorf("patch %s: %d", u, code)
		}
	}
	ms, _ := svc.Members(context.Background(), "kugel-bahn")
	if len(ms) != 1 || ms[0].UserID != "owner" || ms[0].Role != "admin" {
		t.Fatalf("victim team changed: %+v", ms)
	}
}

func TestSignupWizard(t *testing.T) {
	base, _, _ := accountsServer(t)
	var v booking.MyVenue
	body := map[string]any{"name": "Trattoria Uno", "timeZone": "Europe/Berlin", "lang": "de", "kind": "restaurant", "units": 8,
		"opens": "17:00", "closes": "01:00", "closedDays": []int{1}, "description": "Pasta am Kanal"}
	if code := call(t, "POST", base+"/v1/me/venues", "tok-owner", body, &v); code != 201 {
		t.Fatalf("create: %d", code)
	}
	var cfg engine.Venue
	if code := call(t, "GET", base+"/v1/admin/venues/"+v.ID+"/config", "tok-owner", nil, &cfg); code != 200 {
		t.Fatalf("config: %d", code)
	}
	tables := 0
	for _, r := range cfg.Resources {
		if r.TypeID == "table" {
			tables++
		}
	}
	if cfg.Industry != "restaurant" || tables != 8 || cfg.Description["de"] != "Pasta am Kanal" ||
		len(cfg.Hours[time.Monday]) != 0 || cfg.Hours[time.Friday][0].From != 17*60 || cfg.Hours[time.Friday][0].To != 25*60 {
		t.Fatalf("venue from the wizard: %+v", cfg)
	}
	for name, bad := range map[string]map[string]any{
		"bad time":       {"opens": "5pm"},
		"bad day":        {"closedDays": []int{7}},
		"too many units": {"units": 500},
		"always closed":  {"closedDays": []int{0, 1, 2, 3, 4, 5, 6}},
		"opens 24:00":    {"opens": "24:00", "closes": "24:00"},
		"same times":     {"opens": "14:00", "closes": "14:00"},
		"too short":      {"kind": "restaurant", "opens": "22:00", "closes": "23:00"},
		"only one time":  {"closes": "02:00"},
		"space":          {"opens": " 9:00", "closes": "17:00"},
		"plus":           {"opens": "+9:30", "closes": "17:00"},
	} {
		b := map[string]any{"name": "X " + name, "timeZone": "Europe/Berlin"}
		for k, x := range bad {
			b[k] = x
		}
		if code := call(t, "POST", base+"/v1/me/venues", "tok-owner", b, nil); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
}

func TestSignupWizardHours(t *testing.T) {
	base, _, _ := accountsServer(t)
	for _, c := range []struct {
		name, opens, closes string
		closed              []int
		from, to            engine.Minutes
	}{
		{"past midnight", "18:00", "02:00", nil, 18 * 60, 26 * 60},
		{"until midnight", "16:00", "24:00", nil, 16 * 60, 24 * 60},
		{"all day", "00:00", "24:00", nil, 0, 24 * 60},
		{"same closed day twice", "10:00", "18:00", []int{1, 1, 1, 1, 1, 1, 1}, 10 * 60, 18 * 60},
	} {
		var v booking.MyVenue
		b := map[string]any{"name": "Hours " + c.name, "timeZone": "Europe/Berlin", "opens": c.opens, "closes": c.closes, "closedDays": c.closed}
		if code := call(t, "POST", base+"/v1/me/venues", "tok-owner", b, &v); code != 201 {
			t.Fatalf("%s: %d", c.name, code)
		}
		var cfg engine.Venue
		call(t, "GET", base+"/v1/admin/venues/"+v.ID+"/config", "tok-owner", nil, &cfg)
		if w := cfg.Hours[time.Friday]; len(w) != 1 || w[0].From != c.from || w[0].To != c.to {
			t.Errorf("%s: Friday %v", c.name, w)
		}
	}
}

// The venue's admins see who of the platform opened their data and why.
func TestAccessLogForVenue(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	clock := now
	svc.Now = func() time.Time { return clock }
	ctx := context.Background()
	httpapi.Seed(ctx, svc, fixture.Schwarzlicht())
	svc.Store.PutMembership(ctx, store.Membership{VenueID: "schwarzlicht-insel", UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now})
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}}))
	defer ts.Close()
	day := ts.URL + "/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-12"
	if code := call(t, "GET", day, "tok-boss", nil, nil); code != 403 {
		t.Fatalf("no reason: %d", code)
	}
	call(t, "POST", ts.URL+"/v1/platform/venues/schwarzlicht-insel/access", "tok-boss", map[string]string{"reason": "Frage zum Widget"}, nil)
	if code := call(t, "GET", day, "tok-boss", nil, nil); code != 200 {
		t.Fatalf("with reason: %d", code)
	}
	var l httpapi.AccessLogView
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/access-log", "tok-owner", nil, &l); code != 200 || len(l.Entries) != 1 ||
		l.Entries[0].Email != "boss@x.test" || l.Entries[0].Reason != "Frage zum Widget" || l.Entries[0].UserID != "" || !l.Entries[0].Until.Equal(now.Add(httpapi.AccessGrant)) {
		t.Fatalf("log: %d %+v", code, l)
	}
	// after the grant: a reason again
	clock = clock.Add(httpapi.AccessGrant + time.Minute)
	if code := call(t, "GET", day, "tok-boss", nil, nil); code != 403 {
		t.Fatalf("expired: %d", code)
	}
	// a superuser on the team as a viewer: the day plan, nothing more
	// without a logged reason
	svc.Store.PutMembership(ctx, store.Membership{VenueID: "schwarzlicht-insel", UserID: "boss", Email: "boss@x.test", Role: "view", CreatedAt: now})
	ts2 := httptest.NewServer(httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}}))
	defer ts2.Close()
	if code := call(t, "GET", ts2.URL+"/v1/admin/venues/schwarzlicht-insel/day?date=2026-12-12", "tok-boss", nil, nil); code != 200 {
		t.Fatalf("team member: %d", code)
	}
	if code := call(t, "GET", ts2.URL+"/v1/admin/venues/schwarzlicht-insel/backups", "tok-boss", nil, nil); code != 403 {
		t.Fatalf("viewer's role applies: %d", code)
	}
}
