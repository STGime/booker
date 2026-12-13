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
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// adminAuth adds listing and suspending to fakeAuth.
type adminAuth struct {
	fakeAuth
	mu *sync.Mutex
}

func (f adminAuth) Users(_ context.Context, page, perPage int, search string) ([]auth.User, int, error) {
	var out []auth.User
	for _, u := range f.users {
		if search == "" || strings.Contains(u.Email, search) {
			out = append(out, *u)
		}
	}
	return out, len(out), nil
}

func (f adminAuth) Suspend(_ context.Context, id string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	if on {
		now := time.Now()
		u.BannedAt = &now
	} else {
		u.BannedAt = nil
	}
	return nil
}

func TestPlatformArea(t *testing.T) {
	now := time.Now()
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return now }
	svc.FullFeatures = func(string) bool { return true } // plan limits: plan_test.go
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", AppURL: "https://app.example", Now: svc.Now}
	api := httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}, Notifier: n})
	ts := httptest.NewServer(api)
	defer ts.Close()
	base := ts.URL

	// self-service signup sends the welcome email (a platform email: sent on trial)
	var v booking.MyVenue
	if code := call(t, "POST", base+"/v1/me/venues", "tok-owner", map[string]any{"name": "Kugelbahn Nord", "timeZone": "Europe/Berlin", "lang": "de"}, &v); code != 201 {
		t.Fatalf("create: %d", code)
	}
	api.WaitEmails()
	if m := capt.To("owner@x.test"); len(m) != 1 || !strings.Contains(m[0].Subject, "Kugelbahn Nord ist bereit") ||
		!strings.Contains(m[0].HTML, `href="https://app.example"`) || !strings.Contains(m[0].Text, "7-tägigen") {
		t.Fatalf("welcome: %s", subjects(capt.Sent()))
	}
	// adding a member tells them
	if code := call(t, "POST", base+"/v1/admin/venues/kugelbahn-nord/members", "tok-owner", map[string]string{"email": "staff@x.test", "role": "staff"}, nil); code != 201 {
		t.Fatalf("add member: %d", code)
	}
	api.WaitEmails()
	if m := capt.To("staff@x.test"); len(m) != 1 || !strings.Contains(m[0].Text, "als Mitarbeiter*in") {
		t.Fatalf("member added: %s", subjects(capt.Sent()))
	}
	// adding them again (or changing the role) sends nothing more
	call(t, "POST", base+"/v1/admin/venues/kugelbahn-nord/members", "tok-owner", map[string]string{"email": "staff@x.test", "role": "staff"}, nil)
	api.WaitEmails()
	if m := capt.To("staff@x.test"); len(m) != 1 {
		t.Fatalf("re-added: %d emails", len(m))
	}
	// platform emails are not booking emails of the venue
	if n, _ := svc.Store.CountEmails(context.Background(), "kugelbahn-nord", now.Add(-time.Hour)); n != 0 {
		t.Fatalf("platform emails counted for the venue: %d", n)
	}

	// only superusers
	if code := call(t, "GET", base+"/v1/platform/venues", "tok-owner", nil, nil); code != 403 {
		t.Fatalf("owner in platform: %d", code)
	}
	var vs struct{ Venues []httpapi.PlatformVenue }
	if code := call(t, "GET", base+"/v1/platform/venues", "tok-boss", nil, &vs); code != 200 || len(vs.Venues) != 2 {
		t.Fatalf("venues: %d %+v", code, vs)
	}
	for _, pv := range vs.Venues {
		if pv.ID == "kugelbahn-nord" && (pv.Plan != store.PlanTrial || pv.TrialEnds == nil || pv.Owners[0] != "owner@x.test" || pv.Members != 2) {
			t.Fatalf("venue row %+v", pv)
		}
	}
	// owners can't make themselves paid through their config
	var p store.Plan
	if code := call(t, "PUT", base+"/v1/platform/venues/kugelbahn-nord/plan", "tok-boss", map[string]string{"plan": "trial", "trialEndDate": "2026-12-31"}, &p); code != 200 || p.TrialEnds == nil ||
		p.TrialEnds.In(berlin).Format("2006-01-02 15:04") != "2026-12-31 23:59" {
		t.Fatalf("trial end: %d %+v", code, p)
	}
	if code := call(t, "PUT", base+"/v1/platform/venues/kugelbahn-nord/plan", "tok-boss", map[string]string{"plan": "paid"}, &p); code != 200 || p.Plan != store.PlanPaid {
		t.Fatalf("set plan: %d %+v", code, p)
	}
	if code := call(t, "PUT", base+"/v1/platform/venues/kugelbahn-nord/plan", "tok-boss", map[string]string{"plan": "gold"}, nil); code != 400 {
		t.Fatalf("bad plan: %d", code)
	}

	var us struct{ Users []httpapi.PlatformUser }
	if code := call(t, "GET", base+"/v1/platform/users", "tok-boss", nil, &us); code != 200 || len(us.Users) != 3 {
		t.Fatalf("users: %d %+v", code, us)
	}
	for _, u := range us.Users {
		if u.ID == "staff" && (len(u.Venues) != 1 || u.Venues[0].Role != "book") {
			t.Fatalf("user venues %+v", u)
		}
	}
	if code := call(t, "POST", base+"/v1/platform/users/boss/suspend", "tok-boss", map[string]bool{"suspended": true}, nil); code != 409 {
		t.Fatalf("suspend a superuser: %d", code)
	}
	if code := call(t, "POST", base+"/v1/platform/users/staff/suspend", "tok-boss", map[string]bool{"suspended": true}, nil); code != 200 {
		t.Fatalf("suspend: %d", code)
	}
	if code := call(t, "GET", base+"/v1/me", "tok-staff", nil, nil); code != 403 {
		t.Fatalf("suspended account still works: %d", code)
	}
	call(t, "POST", base+"/v1/platform/users/staff/suspend", "tok-boss", map[string]bool{"suspended": false}, nil)

	// a message to a venue's team
	var res map[string]int
	if code := call(t, "POST", base+"/v1/platform/messages", "tok-boss", map[string]string{"venueId": "kugelbahn-nord", "subject": "Wartung", "message": "Heute Nacht\n\nkurze Pause.", "lang": "de"}, &res); code != 200 || res["sent"] != 2 {
		t.Fatalf("message: %d %v", code, res)
	}
	if m := capt.To("staff@x.test"); len(m) != 2 || m[1].Subject != "Wartung" || !strings.Contains(m[1].HTML, "kurze Pause.") || m[1].ReplyTo == "" {
		t.Fatalf("message mail: %+v", m)
	}
	if code := call(t, "POST", base+"/v1/platform/messages", "tok-boss", map[string]string{"subject": "x", "message": "y"}, nil); code != 400 {
		t.Fatalf("message without recipients: %d", code)
	}

	// platform email texts
	upd := map[string]any{"templates": map[string]any{"platform_welcome": map[string]any{"subject": map[string]string{"en": "Hi from {brand}"}}}}
	var pe httpapi.PlatformEmails
	if code := call(t, "PUT", base+"/v1/platform/emails", "tok-boss", upd, &pe); code != 200 || pe.Templates["platform_welcome"].Subject["en"] != "Hi from {brand}" || len(pe.Kinds) != 13 {
		t.Fatalf("put emails: %d %+v", code, pe)
	}
	if code := call(t, "PUT", base+"/v1/platform/emails", "tok-boss", map[string]any{"templates": map[string]any{"confirmation": map[string]any{}}}, nil); code != 400 {
		t.Fatalf("venue kind in platform emails: %d", code)
	}
	var r notify.Rendered
	if code := call(t, "POST", base+"/v1/platform/emails/preview", "tok-boss", map[string]string{"kind": "platform_welcome", "lang": "en"}, &r); code != 200 || !strings.HasPrefix(r.Subject, "Hi from ") {
		t.Fatalf("preview: %d %q", code, r.Subject)
	}
	if code := call(t, "PUT", base+"/v1/platform/emails", "tok-owner", upd, nil); code != 403 {
		t.Fatalf("owner edits platform emails: %d", code)
	}
}

func TestTrialEndingReminder(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, berlin)
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	v, err := svc.CreateVenue(ctx, "owner", "owner@x.test", "Kugelbahn Nord", "Europe/Berlin", "en")
	if err != nil {
		t.Fatal(err)
	}
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", Now: func() time.Time { return now }}
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatal("too early")
	}
	now = now.AddDate(0, 0, 6) // one day left
	n.Retry(ctx)
	n.Retry(ctx)
	if m := capt.To("owner@x.test"); len(m) != 1 || !strings.Contains(m[0].Subject, "ends on Mon 14/12/2026") {
		t.Fatalf("trial reminder: %s", subjects(capt.Sent()))
	}
	_ = v
}
