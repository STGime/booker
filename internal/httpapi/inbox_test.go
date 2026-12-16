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

// Use case #55: the inbox between the platform and venue admins.
func TestInboxAPI(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
		"boss":  {ID: "boss", Email: "boss@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	clock := now
	svc.Now = func() time.Time { return clock }
	ctx := context.Background()
	if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	const v = "schwarzlicht-insel"
	svc.Store.PutMembership(ctx, store.Membership{VenueID: v, UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now})
	svc.Store.PutMembership(ctx, store.Membership{VenueID: v, UserID: "staff", Email: "staff@x.test", Role: booking.RoleBook, CreatedAt: now})
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", AppURL: "https://app.example/app/", Now: svc.Now}
	api := httpapi.New(svc, httpapi.Config{Auth: fa, Superusers: []string{"boss@x.test"}, Notifier: n})
	ts := httptest.NewServer(api)
	defer ts.Close()
	vb, pb := ts.URL+"/v1/admin/venues/"+v+"/messages", ts.URL+"/v1/platform/inbox"
	tick := func() { clock = clock.Add(time.Minute) }

	if code := call(t, "POST", vb, "tok-staff", map[string]string{"subject": "s", "body": "b"}, nil); code != 403 {
		t.Fatalf("staff: %d", code)
	}
	if code := call(t, "GET", pb, "tok-owner", nil, nil); code != 403 {
		t.Fatalf("owner in the platform inbox: %d", code)
	}
	if code := call(t, "POST", vb, "tok-owner", map[string]string{"subject": "", "body": "b"}, nil); code != 400 {
		t.Fatalf("no subject: %d", code)
	}

	// contact support: the superusers get an email
	var d booking.ThreadDetail
	if code := call(t, "POST", vb, "tok-owner", map[string]string{"subject": "Widget", "body": "Wie binde ich es ein?"}, &d); code != 200 || d.Thread.Status != "open" || len(d.Messages) != 1 {
		t.Fatalf("start: %d %+v", code, d)
	}
	th := d.Thread.ID
	api.WaitEmails()
	if m := capt.To("boss@x.test"); len(m) != 1 || !strings.Contains(m[0].Subject, "Schwarzlicht-Insel: Widget") || !strings.Contains(m[0].Text, "Wie binde ich es ein?") ||
		!strings.Contains(m[0].Text, "#platform/inbox") {
		t.Fatalf("to the platform: %v", subjects(capt.Sent()))
	}
	// the platform's list: unread, counted as open
	var l httpapi.InboxList
	if code := call(t, "GET", pb+"?status=open", "tok-boss", nil, &l); code != 200 || l.Unread != 1 || len(l.Threads) != 1 || l.Counts["open"] != 1 || l.Threads[0].VenueName != "Schwarzlicht-Insel" {
		t.Fatalf("platform list: %d %+v", code, l)
	}
	// it needs attention on the overview
	var o httpapi.Overview
	call(t, "GET", ts.URL+"/v1/platform/overview", "tok-boss", nil, &o)
	found := false
	for _, x := range o.Attention {
		found = found || x.Kind == "message" && x.ID == th
	}
	if !found {
		t.Fatalf("overview: %+v", o.Attention)
	}

	// a note (no email), then an answer (email to the admins only)
	tick()
	if code := call(t, "POST", pb+"/"+th, "tok-boss", map[string]any{"body": "intern", "internal": true}, &d); code != 200 || len(d.Messages) != 2 {
		t.Fatalf("note: %d %+v", code, d)
	}
	tick()
	if code := call(t, "POST", pb+"/"+th, "tok-boss", map[string]any{"body": "Einstellungen → Widget"}, &d); code != 200 || d.Thread.Status != "waiting" {
		t.Fatalf("answer: %d %+v", code, d)
	}
	api.WaitEmails()
	if m := capt.To("owner@x.test"); len(m) != 1 || m[0].Subject != "Re: Widget" || !strings.Contains(m[0].Text, "Einstellungen → Widget") ||
		!strings.Contains(m[0].Text, "?venue="+v+"#messages") || strings.Contains(m[0].Text, "intern") {
		t.Fatalf("to the venue: %v", subjects(capt.Sent()))
	}
	if len(capt.To("staff@x.test")) != 0 {
		t.Fatal("staff emailed")
	}
	// the venue: unread; reading shows no note
	l = httpapi.InboxList{}
	if code := call(t, "GET", vb, "tok-owner", nil, &l); code != 200 || l.Unread != 1 {
		t.Fatalf("venue list: %d %+v", code, l)
	}
	tick()
	d = booking.ThreadDetail{}
	if code := call(t, "GET", vb+"/"+th, "tok-owner", nil, &d); code != 200 || len(d.Messages) != 2 {
		t.Fatalf("venue read: %d %+v", code, d)
	}
	l = httpapi.InboxList{}
	if call(t, "GET", vb, "tok-owner", nil, &l); l.Unread != 0 {
		t.Fatalf("read: %+v", l)
	}
	// close; an unknown status is refused
	if code := call(t, "PUT", pb+"/"+th, "tok-boss", map[string]string{"status": "closed"}, &d); code != 200 || d.Thread.Status != "closed" {
		t.Fatalf("close: %d %+v", code, d)
	}
	if code := call(t, "PUT", pb+"/"+th, "tok-boss", map[string]string{"status": "x"}, nil); code != 400 {
		t.Fatalf("bad status: %d", code)
	}

	// an announcement with email: every venue's admins; no replies
	tick()
	if code := call(t, "POST", pb, "tok-boss", map[string]any{"subject": "Neu", "body": "Rechnungen", "email": true}, &d); code != 200 || !d.Thread.Announcement {
		t.Fatalf("announce: %d %+v", code, d)
	}
	api.WaitEmails()
	if len(capt.To("owner@x.test")) != 2 {
		t.Fatalf("announcement email: %v", subjects(capt.Sent()))
	}
	if code := call(t, "POST", vb+"/"+d.Thread.ID, "tok-owner", map[string]string{"body": "?"}, nil); code != 409 {
		t.Fatalf("reply to announcement: %d", code)
	}

	// closed venue: messages still work, other admin routes don't
	ended := clock.Add(-time.Hour)
	svc.Store.PutPlan(ctx, store.Plan{ID: v, Plan: store.PlanTrial, TrialEnds: &ended})
	clock = clock.Add(time.Minute) // past the access cache
	if code := call(t, "GET", vb, "tok-owner", nil, nil); code != 200 {
		t.Fatalf("messages while closed: %d", code)
	}
	if code := call(t, "POST", vb, "tok-owner", map[string]string{"subject": "Zahlung", "body": "Hilfe"}, nil); code != 200 {
		t.Fatalf("contact support while closed: %d", code)
	}

	// saved replies
	var sr struct{ Replies []httpapi.SavedReply }
	if code := call(t, "PUT", ts.URL+"/v1/platform/saved-replies", "tok-boss", map[string]any{"replies": []map[string]string{{"id": "w", "title": "Widget", "body": "So geht's"}}}, &sr); code != 200 || len(sr.Replies) != 1 {
		t.Fatalf("saved replies: %d %+v", code, sr)
	}
	if code := call(t, "PUT", ts.URL+"/v1/platform/saved-replies", "tok-boss", map[string]any{"replies": []map[string]string{{"id": "w", "title": "a", "body": "b"}, {"id": "w", "title": "c", "body": "d"}}}, nil); code != 400 {
		t.Fatalf("duplicate ids: %d", code)
	}
	if code := call(t, "GET", ts.URL+"/v1/platform/saved-replies", "tok-owner", nil, nil); code != 403 {
		t.Fatalf("not a superuser: %d", code)
	}
}
