package httpapi_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/pow"
	"github.com/STGime/booker/internal/store"
)

func findProof(t *testing.T, base string) altcha.Payload {
	t.Helper()
	var ch altcha.Challenge
	if code := call(t, "GET", base+"/challenge?for=find", "", nil, &ch); code != 200 {
		t.Fatalf("challenge: %d", code)
	}
	s, err := altcha.SolveChallenge(altcha.SolveChallengeOptions{Challenge: ch, DeriveKey: altcha.DeriveKeyPBKDF2()})
	if err != nil || s == nil {
		t.Fatalf("solve: %v", err)
	}
	return altcha.Payload{Challenge: ch, Solution: *s}
}

// Use case #64: Find my booking.
func TestFindBooking(t *testing.T) {
	ctx := context.Background()
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	v := fixture.Schwarzlicht()
	v.Emails.ManageURL = "https://schwarzlicht.example/buchung"
	if err := httpapi.Seed(ctx, svc, v); err != nil { // paid: emails go out
		t.Fatal(err)
	}
	mk := func(id, email string, start time.Time, st store.Status) {
		b := store.Booking{ID: id, VenueID: "schwarzlicht-insel", OfferID: "bowling", Status: st, Channel: "online", Guests: 2, Date: start.In(berlin).Format("2006-01-02"),
			Start: start, End: start.Add(time.Hour), Name: "Ada", Email: email, Lang: "de", ManageToken: "tok-" + id, CreatedAt: now.Add(-time.Hour)}
		b.GuestKey = booking.GuestKey(b, "DE")
		if err := svc.Store.InsertBooking(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	mk("f1", "Ada@X.test", now.Add(48*time.Hour), store.Confirmed)
	mk("f2", "ada@x.test", now.Add(96*time.Hour), store.Requested)
	mk("f3", "ada@x.test", now.Add(-48*time.Hour), store.Confirmed) // past
	mk("f4", "ada@x.test", now.Add(72*time.Hour), store.Cancelled)
	mk("f5", "bob@x.test", now.Add(48*time.Hour), store.Confirmed)
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", Now: svc.Now}
	api := httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Notifier: n, Robot: &pow.Issuer{Secret: "0123456789abcdef0123456789abcdef", Max: 20}})
	ts := httptest.NewServer(api)
	defer ts.Close()
	base := ts.URL + "/v1/venues/schwarzlicht-insel"
	var pv httpapi.PublicVenue
	if call(t, "GET", base, "", nil, &pv); !pv.FindBooking {
		t.Fatal("find booking not offered")
	}

	if code := call(t, "POST", base+"/find-booking", "", map[string]any{"email": "ada@x.test"}, nil); code != 403 {
		t.Fatalf("no robot check: %d", code)
	}
	if code := call(t, "POST", base+"/find-booking", "", map[string]any{"email": "nope", "proof": findProof(t, base)}, nil); code != 400 {
		t.Fatalf("bad address: %d", code)
	}
	var out map[string]string
	if code := call(t, "POST", base+"/find-booking", "", map[string]any{"email": " ADA@x.test ", "proof": findProof(t, base)}, &out); code != 202 || out["status"] != "sent_if_found" {
		t.Fatalf("find: %d %v", code, out)
	}
	api.WaitEmails()
	ms := capt.To("ada@x.test")
	if len(capt.Sent()) != 2 || len(ms) != 2 {
		t.Fatalf("emails: %v", subjects(capt.Sent()))
	}
	for _, m := range ms {
		if !strings.Contains(m.Text, "tok-f1") && !strings.Contains(m.Text, "tok-f2") {
			t.Fatalf("manage link missing: %s", m.Text)
		}
	}
	// nobody: the same answer, no email
	if code := call(t, "POST", base+"/find-booking", "", map[string]any{"email": "carl@x.test", "proof": findProof(t, base)}, &out); code != 202 {
		t.Fatalf("nobody: %d", code)
	}
	// again the same day: not sent twice; a proof from /ask's challenge doesn't do
	call(t, "POST", base+"/find-booking", "", map[string]any{"email": "ada@x.test", "proof": findProof(t, base)}, nil)
	api.WaitEmails()
	if len(capt.Sent()) != 2 {
		t.Fatalf("twice: %v", subjects(capt.Sent()))
	}
	// three a day per address
	call(t, "POST", base+"/find-booking", "", map[string]any{"email": "ada@x.test", "proof": findProof(t, base)}, nil)
	if code := call(t, "POST", base+"/find-booking", "", map[string]any{"email": "ada@x.test", "proof": findProof(t, base)}, nil); code != 429 {
		t.Fatalf("limit: %d", code)
	}
}
