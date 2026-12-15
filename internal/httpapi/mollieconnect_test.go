package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/connect/connecttest"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

// UC: the venue connects its own Mollie account; a guest pays the party's
// deposit into it; staff cancel and the deposit goes back.
func TestMollieConnectDeposits(t *testing.T) {
	fake := connecttest.New()
	defer fake.Close()
	mem := store.NewMemory()
	svc := booking.New(mem)
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	svc.FullFeatures = func(string) bool { return true }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	conn := fake.Service(mem, true)
	conn.Now = func() time.Time { return time.Now() }
	api := httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, Connect: conn,
		AppURL: "https://app.test/app", PublicURL: "https://api.test"})
	ts := httptest.NewServer(api)
	defer ts.Close()
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"
	party := map[string]any{"offer": "kids-party", "guests": 9, "date": "2026-12-19", "duration": 120,
		"start": time.Date(2026, 12, 19, 16, 0, 0, 0, berlin), "name": "Anna", "email": "anna@example.com",
		"selection": map[string]any{"categories": map[string]int{"kids": 9}}}

	// not connected: the deposit is paid on site (no transfer account here)
	var st struct{ Available, Connected bool }
	if call(t, "GET", adm+"/mollie", "secret", nil, &st); !st.Available || st.Connected {
		t.Fatalf("status: %+v", st)
	}
	// connect
	var start struct{ URL string }
	if code := call(t, "POST", adm+"/mollie/connect", "secret", map[string]string{"lang": "de"}, &start); code != 200 || start.URL == "" {
		t.Fatalf("connect: %d %+v", code, start)
	}
	u, _ := url.Parse(start.URL)
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noRedirect.Get(ts.URL + "/v1/mollie/connect/callback?code=good-code&state=" + url.QueryEscape(u.Query().Get("state")))
	if err != nil || resp.StatusCode != 303 || resp.Header.Get("Location") != "https://app.test/app/?mollie=connected#settings/general" {
		t.Fatalf("callback: %v %d %s", err, resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = noRedirect.Get(ts.URL + "/v1/mollie/connect/callback?error=access_denied&state=x")
	if !strings.Contains(resp.Header.Get("Location"), "mollie=declined") {
		t.Fatalf("declined: %s", resp.Header.Get("Location"))
	}
	var full struct {
		Connected bool
		OrgName   string
		Testmode  bool
	}
	if call(t, "GET", adm+"/mollie", "secret", nil, &full); !full.Connected || full.OrgName != "Kegelwelt GmbH" || !full.Testmode {
		t.Fatalf("connected: %+v", full)
	}

	// a guest books the party and pays the deposit online
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+"/v1/venues/schwarzlicht-insel/bookings", "", party, &b); code != 201 || b.Status != "pending_payment" || b.Deposit == 0 {
		t.Fatalf("book: %d %+v", code, b)
	}
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/pay?token="+b.ManageToken, "", map[string]string{"returnUrl": "ftp://x"}, nil); code != 400 {
		t.Fatalf("bad return url: %d", code)
	}
	var pay struct{ CheckoutURL string }
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/pay?token="+b.ManageToken, "", map[string]string{"returnUrl": "https://venue.test/buchen?x=1"}, &pay); code != 200 ||
		pay.CheckoutURL != "https://mollie.test/checkout/tr_1" {
		t.Fatalf("pay: %d %+v", code, pay)
	}
	p := fake.Payments["tr_1"]
	if p["redirectUrl"] != "https://venue.test/buchen?paid_booking="+b.ID+"&x=1" || p["webhookUrl"] != "https://api.test/v1/mollie/deposits?venue=schwarzlicht-insel" {
		t.Fatalf("payment urls: %v %v", p["redirectUrl"], p["webhookUrl"])
	}
	hook := func(id string) int {
		r, _ := http.PostForm(ts.URL+"/v1/mollie/deposits?venue=schwarzlicht-insel", url.Values{"id": {id}})
		return r.StatusCode
	}
	if code := hook("tr_1"); code != 200 { // still open
		t.Fatalf("open: %d", code)
	}
	var got struct{ Status string }
	if call(t, "GET", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", nil, &got); got.Status != "pending_payment" {
		t.Fatalf("before paid: %+v", got)
	}
	fake.SetStatus("tr_1", "paid")
	if code := hook("tr_1"); code != 200 {
		t.Fatalf("paid: %d", code)
	}
	if call(t, "GET", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", nil, &got); got.Status != "confirmed" {
		t.Fatalf("after paid: %+v", got)
	}
	if bk, _ := mem.GetBooking(context.Background(), b.ID); bk.PaymentID != "tr_1" {
		t.Fatalf("payment id: %+v", bk.PaymentID)
	}
	// staff cancel: the deposit goes back through Mollie
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel", "secret", nil, nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	api.WaitEmails()
	if len(fake.Refunds) != 1 || fake.Refunds[0]["payment"] != "tr_1" {
		t.Fatalf("refunds: %+v", fake.Refunds)
	}
	if bk, _ := mem.GetBooking(context.Background(), b.ID); bk.RefundDue != 0 {
		t.Fatalf("refund still due: %d", bk.RefundDue)
	}

	// disconnected: online payment ends
	if code := call(t, "DELETE", adm+"/mollie", "secret", nil, &st); code != 200 || st.Connected {
		t.Fatalf("disconnect: %d %+v", code, st)
	}
	var b2 httpapi.GuestBooking
	party["start"] = time.Date(2026, 12, 19, 13, 0, 0, 0, berlin)
	call(t, "POST", ts.URL+"/v1/venues/schwarzlicht-insel/bookings", "", party, &b2)
	if b2.Status != "confirmed" || b2.Deposit != 0 {
		t.Fatalf("after disconnect (deposit on site): %+v", b2)
	}
}
