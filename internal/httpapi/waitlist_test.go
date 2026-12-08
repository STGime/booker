package httpapi_test

import (
	"context"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
)

type mailbox struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (m *mailbox) Send(_ context.Context, msg notify.Message) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.msgs = append(m.msgs, msg)
	return "x", nil
}

func TestWaitlistEndpoints(t *testing.T) {
	mem := store.NewMemory()
	svc := booking.New(mem)
	box := &mailbox{}
	wl := &waitlist.Service{Store: mem, Sender: box, From: "f@x.test", SiteURL: "https://site.test"}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", Waitlist: wl}))
	t.Cleanup(ts.Close)
	u := ts.URL + "/v1/waitlist"

	var res struct{ Status, Lang string }
	if code := call(t, "POST", u, "", map[string]any{"email": "a@example.com", "lang": "de", "kind": "bowling", "source": "/de"}, &res); code != 202 || res.Status != "check_inbox" {
		t.Fatalf("join: %d %+v", code, res)
	}
	if len(box.msgs) != 1 {
		t.Fatalf("emails: %d", len(box.msgs))
	}
	// honeypot: same answer, nothing stored or sent
	if code := call(t, "POST", u, "", map[string]any{"email": "bot@example.com", "website": "http://spam"}, nil); code != 202 || len(box.msgs) != 1 {
		t.Fatalf("honeypot: %d %d", code, len(box.msgs))
	}
	if code := call(t, "POST", u, "", map[string]any{"email": "nope"}, nil); code != 400 {
		t.Fatalf("bad email: %d", code)
	}
	link := regexp.MustCompile(`https://site\.test/\S+`).FindString(box.msgs[0].Text)
	lu, _ := url.Parse(link)
	if code := call(t, "POST", u+"/confirm", "", map[string]any{"token": "x" + lu.Query().Get("t")}, nil); code != 400 {
		t.Fatalf("wrong token: %d", code)
	}
	if code := call(t, "POST", u+"/confirm", "", map[string]any{"token": lu.Query().Get("t")}, &res); code != 200 || res.Lang != "de" {
		t.Fatalf("confirm: %d %+v", code, res)
	}
	var list struct{ Entries []store.WaitlistEntry }
	if code := call(t, "GET", ts.URL+"/v1/platform/waitlist", "secret", nil, &list); code != 200 || len(list.Entries) != 1 || list.Entries[0].Kind != "bowling" {
		t.Fatalf("platform list: %d %+v", code, list)
	}
	if code := call(t, "GET", ts.URL+"/v1/platform/waitlist", "", nil, nil); code != 401 {
		t.Fatalf("list without sign-in: %d", code)
	}
	// 5 sign-ups per address and 10 minutes (one already used above, the
	// honeypot and the bad email count too)
	for i := 0; i < 2; i++ {
		call(t, "POST", u, "", map[string]any{"email": "b@example.com"}, nil)
	}
	if code := call(t, "POST", u, "", map[string]any{"email": "c@example.com"}, nil); code != 429 {
		t.Fatalf("limit: %d", code)
	}
}

func TestDemoVenueSeedAndReset(t *testing.T) {
	mem := store.NewMemory()
	svc := booking.New(mem)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := httpapi.SeedDemo(ctx, svc, "demo", "Demo"); err != nil {
		t.Fatal(err)
	}
	if paid, _ := svc.Paid(ctx, "demo"); paid {
		t.Fatal("the demo sends no emails: trial")
	}
	a := httpapi.New(svc, httpapi.Config{DemoVenue: "demo"})
	ts := httptest.NewServer(a)
	t.Cleanup(ts.Close)
	var b struct{ ID string }
	body := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 16, 0, 0, 0, berlin), "name": "A", "email": "a@example.com"}
	if code := call(t, "POST", ts.URL+"/v1/venues/demo/bookings", "", body, &b); code != 201 {
		t.Fatalf("book on the demo: %d", code)
	}
	now = now.Add(2 * time.Hour)
	if errs := a.Housekeeping(ctx); len(errs) != 0 {
		t.Fatal(errs)
	}
	if got, _ := mem.GetBooking(ctx, b.ID); got.Status != store.Cancelled {
		t.Fatalf("demo booking after 2h: %s", got.Status)
	}
	// a second seed leaves the venue as it is
	if err := httpapi.SeedDemo(ctx, svc, "demo", "Other"); err != nil {
		t.Fatal(err)
	}
	if v, _ := mem.GetVenue(ctx, "demo"); v.Name != "Demo" {
		t.Fatalf("name: %s", v.Name)
	}
}
