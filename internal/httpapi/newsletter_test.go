package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

func page(t *testing.T, method, u string, form url.Values) (int, string, http.Header) {
	t.Helper()
	var res *http.Response
	var err error
	if method == "POST" {
		res, err = http.PostForm(u, form)
	} else {
		res, err = http.Get(u)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

func TestNewsletterPage(t *testing.T) {
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", Now: svc.Now}
	api := httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, Notifier: n})
	ts := httptest.NewServer(api)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	vv := e.Venue()
	vv.Newsletter = &engine.Newsletter{On: true, Text: engine.I18n{"de": "Ja, schickt mir eure News."}}
	if err := svc.SetVenue(ctx, vv); err != nil {
		t.Fatal(err)
	}
	// no public address for links: the widget doesn't offer it
	var pv httpapi.PublicVenue
	call(t, "GET", ts.URL+v, "", nil, &pv)
	if pv.Newsletter != nil {
		t.Fatalf("offered without links: %v", pv.Newsletter)
	}
	n.PublicURL = ts.URL
	call(t, "GET", ts.URL+v, "", nil, &pv)
	if pv.Newsletter["de"] != "Ja, schickt mir eure News." || !strings.Contains(pv.Newsletter["en"], vv.Name) {
		t.Fatalf("public text: %v", pv.Newsletter)
	}

	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": "2026-12-05T16:00:00+01:00",
		"name": "Anna", "email": "anna@example.com", "lang": "de", "newsletter": true}
	var b struct {
		ID          string `json:"id"`
		ManageToken string `json:"manageToken"`
	}
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	api.WaitEmails()
	var link string
	for _, m := range capt.To("anna@example.com") {
		if l := regexp.MustCompile(`https?://\S+/v1/newsletter/\S+`).FindString(m.Text); l != "" {
			link = l
		}
	}
	if link == "" {
		t.Fatalf("no newsletter link: %s", subjects(capt.Sent()))
	}

	// opening the link changes nothing (mail scanners open links)
	code, html, h := page(t, "GET", link, nil)
	if code != 200 || !strings.Contains(html, "Anmeldung bestätigen") || !strings.Contains(html, "anna@example.com") {
		t.Fatalf("page %d:\n%s", code, html)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" || !strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", h)
	}
	bk, _ := svc.Store.GetBooking(ctx, b.ID)
	g, _, _ := svc.GuestDetail(ctx, "schwarzlicht-insel", bk.GuestKey)
	if g.Profile.Newsletter.Status != store.ConsentPending {
		t.Fatalf("GET changed it: %+v", g.Profile.Newsletter)
	}
	// staff can send the confirmation again (not twice in a row)
	resend := ts.URL + "/v1/admin/venues/schwarzlicht-insel/guests/" + bk.GuestKey + "/newsletter/resend"
	if code := call(t, "POST", resend, "secret", nil, nil); code != 204 {
		t.Fatalf("resend: %d", code)
	}
	if code := call(t, "POST", resend, "secret", nil, nil); code != 429 {
		t.Fatalf("resend again: %d", code)
	}
	if code := call(t, "POST", resend, "", nil, nil); code != 401 {
		t.Fatalf("resend no auth: %d", code)
	}
	u, _ := url.Parse(link)
	tok := u.Query().Get("t")

	// whoever books (with someone else's address) can't confirm: nothing
	// in the booking's answer gives the link
	sum := sha256.Sum256([]byte("newsletter\x00" + b.ID + "\x00" + b.ManageToken))
	for _, forged := range []string{hex.EncodeToString(sum[:16]), b.ManageToken} {
		if code, _, _ := page(t, "POST", ts.URL+"/v1/newsletter/"+b.ID, url.Values{"t": {forged}, "a": {"confirm"}}); code != 404 {
			t.Fatalf("forged confirm: %d", code)
		}
	}
	if strings.Contains(link, b.ManageToken) {
		t.Fatal("manage token in the link")
	}

	// wrong token, unknown action
	if code, html, _ := page(t, "POST", ts.URL+"/v1/newsletter/"+b.ID, url.Values{"t": {strings.Repeat("0", 32)}, "a": {"confirm"}}); code != 404 || !strings.Contains(html, "no longer valid") {
		t.Fatalf("bad token: %d %s", code, html)
	}
	if code, _, _ := page(t, "POST", ts.URL+"/v1/newsletter/"+b.ID, url.Values{"t": {tok}, "a": {"subscribe-all"}}); code != 404 {
		t.Fatalf("bad action: %d", code)
	}
	// the button confirms
	if code, html, _ := page(t, "POST", ts.URL+"/v1/newsletter/"+b.ID, url.Values{"t": {tok}, "a": {"confirm"}, "lang": {"de"}}); code != 200 || !strings.Contains(html, "angemeldet") || !strings.Contains(html, "Abmelden") {
		t.Fatalf("confirm: %d %s", code, html)
	}
	g, _, _ = svc.GuestDetail(ctx, "schwarzlicht-insel", bk.GuestKey)
	if g.Profile.Newsletter.Status != store.ConsentConfirmed || g.Profile.Newsletter.Text != "Ja, schickt mir eure News." {
		t.Fatalf("confirmed: %+v", g.Profile.Newsletter)
	}
	// html is escaped: the venue name can't inject markup
	if strings.Contains(html, "<script") {
		t.Fatal("script in page")
	}

	// a confirmed guest gets no reminder
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/guests/"+bk.GuestKey+"/newsletter/resend", "secret", nil, nil); code != 409 {
		t.Fatalf("resend after confirm: %d", code)
	}

	// the subscriber list for the venue's newsletter tool
	var subs struct{ Subscribers []booking.Subscriber }
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/newsletter/subscribers", "secret", nil, &subs); code != 200 ||
		len(subs.Subscribers) != 1 || subs.Subscribers[0].Email != "anna@example.com" || subs.Subscribers[0].Name != "Anna" {
		t.Fatalf("subscribers: %d %+v", code, subs)
	}
	req, _ := http.NewRequest("GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/newsletter/subscribers?format=csv", nil)
	req.Header.Set("Authorization", "Bearer secret")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	csvBody, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.HasPrefix(string(csvBody), "email,name,language,confirmed_at,source\nanna@example.com,Anna,de,2026-12-01T09:00:00Z,double_opt_in") {
		t.Fatalf("csv: %q", csvBody)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/newsletter/subscribers", "", nil, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}

	// staff can withdraw, not subscribe
	var gg struct{ Profile *store.GuestProfile }
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/guests/"+bk.GuestKey+"/newsletter/withdraw", "secret", nil, &gg); code != 200 || gg.Profile.Newsletter.Status != store.ConsentUnsubscribed {
		t.Fatalf("withdraw: %d %+v", code, gg.Profile)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/guests/"+bk.GuestKey+"/newsletter/withdraw", "", nil, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}
	if code, html, _ := page(t, "GET", link, nil); code != 200 || !strings.Contains(html, "abgemeldet") {
		t.Fatalf("after withdraw: %d %s", code, html)
	}
}
