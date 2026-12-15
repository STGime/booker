package connect_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/connect"
	"github.com/STGime/booker/internal/connect/connecttest"
	"github.com/STGime/booker/internal/store"
)

var ctx = context.Background()

func TestConnectPayRefund(t *testing.T) {
	f := connecttest.New()
	defer f.Close()
	st := store.NewMemory()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	s := f.Service(st, true)
	s.Now = func() time.Time { return now }

	if s.Connected(ctx, "v1") {
		t.Fatal("connected before connecting")
	}
	u, err := s.AuthURL("v1", "owner@x.test", "de")
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(u)
	if q.Query().Get("client_id") != "app_test" || !strings.Contains(q.Query().Get("scope"), "payments.write") || q.Query().Get("locale") != "de_DE" ||
		q.Query().Get("redirect_uri") != "https://api.test/v1/mollie/connect/callback" {
		t.Fatalf("auth url: %s", u)
	}
	state := q.Query().Get("state")
	// a tampered or old state is refused
	if _, err := s.Finish(ctx, "good-code", state+"x"); !errors.Is(err, connect.ErrBadState) {
		t.Fatalf("tampered: %v", err)
	}
	if v, err := s.Finish(ctx, "good-code", state); err != nil || v != "v1" {
		t.Fatalf("finish: %v %v", v, err)
	}
	l, _ := st.GetMollieLink(ctx, "v1")
	if l.ProfileID != "pfl_1" || l.OrgName != "Kegelwelt GmbH" || !l.Testmode || l.ConnectedBy != "owner@x.test" ||
		strings.Contains(l.AccessToken, "acc_1") || strings.Contains(l.RefreshToken, "ref_1") {
		t.Fatalf("link (tokens encrypted): %+v", l)
	}
	if !s.Connected(ctx, "v1") {
		t.Fatal("not connected")
	}

	b := store.Booking{ID: "bk123456789", VenueID: "v1", Deposit: 5000}
	checkout, err := s.Deposit(ctx, b, "EUR", "Kegelwelt – Party", "de_DE", "https://venue.test/book?paid_booking=bk123456789", "https://api.test/v1/mollie/deposits?venue=v1")
	if err != nil || checkout != "https://mollie.test/checkout/tr_1" {
		t.Fatalf("deposit: %q %v", checkout, err)
	}
	p := f.Payments["tr_1"]
	if p["profileId"] != "pfl_1" || p["testmode"] != true || p["amount"].(map[string]any)["value"] != "50.00" || p["metadata"].(map[string]any)["booking"] != "bk123456789" {
		t.Fatalf("payment: %+v", p)
	}
	f.SetStatus("tr_1", "paid")
	if status, bid, err := s.Payment(ctx, "v1", "tr_1"); err != nil || status != "paid" || bid != "bk123456789" {
		t.Fatalf("status: %s %s %v", status, bid, err)
	}
	if _, _, err := s.Payment(ctx, "v2", "tr_1"); err == nil {
		t.Fatal("another venue's payment")
	}

	// an hour later the access token is refreshed
	now = now.Add(time.Hour)
	b.PaymentID, b.RefundDue = "tr_1", 5000
	if err := s.Refund(ctx, b, "EUR"); err != nil || f.Refreshes != 1 || len(f.Refunds) != 1 || f.Refunds[0]["payment"] != "tr_1" || f.Refunds[0]["testmode"] != true {
		t.Fatalf("refund: %v refreshes=%d %+v", err, f.Refreshes, f.Refunds)
	}

	// the venue revoked the app: the link is marked failed, deposits stop
	now = now.Add(2 * time.Hour)
	f.RefuseRefresh = true
	if _, err := s.Deposit(ctx, b, "EUR", "x", "", "https://venue.test", "https://api.test/hook"); !errors.Is(err, connect.ErrNotConnected) {
		t.Fatalf("after revoke: %v", err)
	}
	if s.Connected(ctx, "v1") {
		t.Fatal("still connected after a refused refresh")
	}
	if err := s.Disconnect(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetMollieLink(ctx, "v1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("link left")
	}
}
