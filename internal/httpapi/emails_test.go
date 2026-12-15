package httpapi_test

import (
	"context"
	"net/http/httptest"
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

func mailServer(t *testing.T) (*httptest.Server, *httpapi.API, *notify.Capture, *booking.Service) {
	t.Helper()
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, berlin) }
	ven := fixture.Schwarzlicht()
	ven.Emails.StaffTo = []string{"team@venue.example"}
	if err := httpapi.Seed(context.Background(), svc, ven); err != nil {
		t.Fatal(err)
	}
	capt := &notify.Capture{}
	api := httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, SimulatePayments: true, CronSecret: "cs",
		Notifier: &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", Now: svc.Now}})
	ts := httptest.NewServer(api)
	t.Cleanup(ts.Close)
	return ts, api, capt, svc
}

func subjects(ms []notify.Message) string {
	var s []string
	for _, m := range ms {
		s = append(s, m.Subject)
	}
	return strings.Join(s, " | ")
}

func TestBookingEmailsThroughTheAPI(t *testing.T) {
	ts, api, capt, _ := mailServer(t)
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": start,
		"name": "Anna", "email": "anna@example.com", "lang": "en"}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	api.WaitEmails()
	if g, s := capt.To("anna@example.com"), capt.To("team@venue.example"); len(g) != 1 || len(s) != 1 ||
		!strings.HasPrefix(g[0].Subject, "Your booking at Schwarzlicht-Insel") || !strings.HasPrefix(s[0].Subject, "Neue Buchung: Anna") {
		t.Fatalf("after booking: %s", subjects(capt.Sent()))
	}

	// staff move without emailing the guest
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/change?notify=0", "secret",
		map[string]any{"start": start.Add(time.Hour), "duration": 60, "guests": 4}, nil); code != 200 {
		t.Fatalf("move: %d", code)
	}
	api.WaitEmails()
	if n := len(capt.To("anna@example.com")); n != 1 {
		t.Fatalf("notify=0 still emailed: %s", subjects(capt.Sent()))
	}

	// the log and sending again
	var log httpapi.BookingEmails
	if code := call(t, "GET", ts.URL+"/v1/admin/bookings/"+b.ID+"/emails", "secret", nil, &log); code != 200 ||
		len(log.Emails) != 2 || log.Emails[0].Status != store.EmailSent || !strings.Contains(strings.Join(log.Resendable, ","), "confirmation") {
		t.Fatalf("log: %d %+v", code, log)
	}
	var rec store.Email
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/emails", "secret", map[string]string{"kind": "changed"}, &rec); code != 200 || rec.Status != store.EmailSent {
		t.Fatalf("resend: %d %+v", code, rec)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/emails", "secret", map[string]string{"kind": "cancelled"}, nil); code != 409 {
		t.Fatalf("cancelled email for a live booking: %d", code)
	}

	// guest cancels: guest and staff hear about it
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/cancel?token="+b.ManageToken, "", nil, nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	api.WaitEmails()
	if !strings.Contains(subjects(capt.To("anna@example.com")), "has been cancelled") || !strings.Contains(subjects(capt.To("team@venue.example")), "Buchung storniert: Anna") {
		t.Fatalf("after cancel: %s", subjects(capt.Sent()))
	}
}

func TestDeclinedRequestAndUnpaidHolds(t *testing.T) {
	ts, api, capt, svc := mailServer(t)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	ven := e.Venue()
	for i := range ven.Offers {
		if ven.Offers[i].ID == "bowling" {
			ven.Offers[i].RequestOnly = true
		}
	}
	if err := svc.SetVenue(ctx, ven); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 5, 16, 0, 0, 0, berlin)
	var b httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60,
		"start": start, "name": "Ben", "email": "ben@example.com", "lang": "de"}, &b)
	api.WaitEmails()
	if s := subjects(capt.To("ben@example.com")); !strings.HasPrefix(s, "Deine Anfrage ist eingegangen") {
		t.Fatalf("request: %s", s)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel", "secret", nil, nil); code != 200 {
		t.Fatalf("decline: %d", code)
	}
	api.WaitEmails()
	if s := subjects(capt.To("ben@example.com")); !strings.Contains(s, "Deine Anfrage für den") {
		t.Fatalf("declined: %s", s)
	}
	// a deposit booking sends nothing until it is paid
	var k httpapi.GuestBooking
	call(t, "POST", ts.URL+v+"/bookings", "", map[string]any{"offer": "kids-party", "guests": 9, "date": "2026-12-05", "duration": 120,
		"start": start.Add(2 * time.Hour), "name": "Kim", "email": "kim@example.com", "lang": "en",
		"selection": map[string]any{"categories": map[string]int{"kids": 9}}}, &k)
	api.WaitEmails()
	if n := len(capt.To("kim@example.com")); n != 0 {
		t.Fatalf("unpaid hold emailed: %s", subjects(capt.Sent()))
	}
	call(t, "POST", ts.URL+"/v1/bookings/"+k.ID+"/pay?token="+k.ManageToken, "", nil, nil)
	api.WaitEmails()
	if s := subjects(capt.To("kim@example.com")); !strings.HasPrefix(s, "Your booking at") {
		t.Fatalf("after paying: %s", s)
	}
	if m := capt.To("kim@example.com")[0]; !strings.Contains(m.Text, "Deposit paid: €50.00") {
		t.Fatalf("deposit line:\n%s", m.Text)
	}
}

func TestEmailEditorEndpoints(t *testing.T) {
	ts, _, capt, _ := mailServer(t)
	var d httpapi.EmailDefaults
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/emails/defaults", "secret", nil, &d); code != 200 ||
		len(d.Kinds) != len(engine.EmailKinds) || d.Defaults["de"]["reminder"].Subject == "" || len(d.Placeholders) == 0 {
		t.Fatalf("defaults: %d %+v", code, d)
	}
	var r notify.Rendered
	draft := map[string]any{"kind": "confirmation", "lang": "en", "template": map[string]any{"subject": map[string]string{"en": "Yo {name}"}}}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/emails/preview", "secret", draft, &r); code != 200 || r.Subject != "Yo Alex Example" {
		t.Fatalf("preview: %d %+v", code, r.Subject)
	}
	bad := map[string]any{"kind": "confirmation", "lang": "en", "template": map[string]any{"subject": map[string]string{"en": "a\nb"}}}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/emails/preview", "secret", bad, nil); code != 400 {
		t.Fatalf("invalid draft: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/emails/test", "secret", map[string]any{"kind": "reminder", "lang": "de", "to": "me@example.com"}, nil); code != 200 {
		t.Fatalf("test: %d", code)
	}
	if m := capt.To("me@example.com"); len(m) != 1 || !strings.HasPrefix(m[0].Subject, "Erinnerung") {
		t.Fatalf("test mail: %s", subjects(capt.Sent()))
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/emails/test", "secret", map[string]any{"kind": "reminder"}, nil); code != 400 {
		t.Fatalf("test without address: %d", code)
	}
	// the emails cron job
	var out map[string]any
	if code := call(t, "POST", ts.URL+"/", "", map[string]string{"job": "emails", "secret": "cs"}, &out); code != 200 {
		t.Fatalf("cron: %d %v", code, out)
	}
}

func TestSeriesEmailsThroughTheAPI(t *testing.T) {
	ts, api, capt, _ := mailServer(t)
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-08", "duration": 60,
		"start": time.Date(2026, 12, 8, 19, 0, 0, 0, berlin), "name": "Club", "email": "club@example.com", "lang": "en",
		"everyWeeks": 1, "count": 3, "seriesId": "club-tue"}
	for i := 0; i < 2; i++ { // the second is a retry
		if code := call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/series", "secret", body, nil); code != 201 {
			t.Fatalf("series: %d", code)
		}
		api.WaitEmails()
	}
	if s := subjects(capt.To("club@example.com")); s != "Your recurring booking at Schwarzlicht-Insel: 3 dates" {
		t.Fatalf("series emails: %s", s)
	}
}

// UC: no online payment: a party with a deposit is reserved for a bank
// transfer at once; the guest gets the bank details, the team the booking.
func TestBookedOntoTransferWithoutOnlinePayment(t *testing.T) {
	ts, api, capt, svc := mailServer(t)
	svc.OnlinePayments = func(string) bool { return false }
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	ven := e.Venue()
	ven.Transfer = &engine.BankTransfer{Holder: "Schwarzlicht-Insel GmbH", IBAN: "DE89370400440532013000", PayWithinDays: 7, RemindAfterDays: 4, OnMissed: engine.MissedCancel}
	for i := range ven.Offers {
		if ven.Offers[i].ID == "kids-party" {
			ven.Offers[i].Price.Transfer = true
		}
	}
	if err := svc.SetVenue(ctx, ven); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"offer": "kids-party", "guests": 9, "date": "2026-12-19", "duration": 120,
		"start": time.Date(2026, 12, 19, 16, 0, 0, 0, berlin), "name": "Anna", "email": "anna@example.com", "lang": "de",
		"selection": map[string]any{"categories": map[string]int{"kids": 9}}}
	var b httpapi.GuestBooking
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	if b.Status != "pending_payment" || b.Transfer == nil || !b.Transfer.Chosen || b.Transfer.IBAN != "DE89 3704 0044 0532 0130 00" {
		t.Fatalf("booking: %+v", b)
	}
	api.WaitEmails()
	g, s := capt.To("anna@example.com"), capt.To("team@venue.example")
	if len(g) != 1 || !strings.Contains(g[0].Text, "DE89 3704 0044 0532 0130 00") || len(s) != 1 {
		t.Fatalf("emails: %s", subjects(capt.Sent()))
	}
}
