package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

type clock struct{ t atomic.Int64 }

func (c *clock) now() time.Time  { return time.Unix(0, c.t.Load()) }
func (c *clock) set(t time.Time) { c.t.Store(t.UnixNano()) }

var ctx = context.Background()

func setup(t *testing.T, mut ...func(*engine.Venue)) (*notify.Notifier, *notify.Capture, *booking.Service, *clock) {
	t.Helper()
	mem := store.NewMemory()
	s := booking.New(mem)
	c := &clock{}
	c.set(time.Date(2026, 12, 1, 10, 0, 0, 0, berlin))
	s.Now = c.now
	v := fixture.Schwarzlicht()
	v.Emails.StaffTo = []string{"team@venue.example"}
	v.Emails.ReplyTo = "info@venue.example"
	v.Emails.ManageURL = "https://venue.example/book#old"
	for _, m := range mut {
		m(&v)
	}
	if err := s.SetVenue(ctx, v); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPlan(ctx, v.ID, store.PlanPaid, nil); err != nil {
		t.Fatal(err)
	}
	capt := &notify.Capture{}
	return &notify.Notifier{Svc: s, Sender: capt, From: "reservations@mail.example", Now: c.now}, capt, s, c
}

func bowl(start time.Time, email, lang string) booking.Request {
	return booking.Request{OfferID: "bowling", Guests: 4, Date: start.In(berlin).Format("2006-01-02"), Duration: 120,
		Start: start, Name: "Anna & K <3", Email: email, Phone: "+49 30 1", Lang: lang, Channel: engine.Online}
}

func sat(hh int) time.Time { return time.Date(2026, 12, 5, hh, 0, 0, 0, berlin) }

func TestDefaultsAreComplete(t *testing.T) {
	d := notify.Defaults()
	for _, lang := range engine.EmailLangs {
		for _, k := range engine.EmailKinds {
			if x := d[lang][k]; strings.TrimSpace(x.Subject) == "" || strings.TrimSpace(x.Body) == "" {
				t.Errorf("%s/%s: missing default text", lang, k)
			}
		}
		if len(d[lang]) != len(engine.EmailKinds) {
			t.Errorf("%s: %d templates for %d kinds", lang, len(d[lang]), len(engine.EmailKinds))
		}
	}
}

func TestKinds(t *testing.T) {
	b := func(st store.Status) store.Booking { return store.Booking{Status: st} }
	cases := []struct {
		ev     notify.Event
		b      store.Booking
		by     engine.Channel
		before store.Status
		guest  bool
		want   string
	}{
		{notify.Booked, b(store.Confirmed), engine.Online, "", true, "confirmation staff_new"},
		{notify.Booked, b(store.Confirmed), engine.Staff, "", true, "confirmation"},
		{notify.Booked, b(store.Confirmed), engine.Staff, "", false, ""},
		{notify.Booked, b(store.Requested), engine.Online, "", true, "request_received staff_new"},
		{notify.Booked, b(store.PendingPayment), engine.Online, "", true, ""},
		{notify.Paid, b(store.Confirmed), engine.Online, store.PendingPayment, true, "confirmation staff_new"},
		{notify.Accepted, b(store.Confirmed), engine.Staff, store.Requested, true, "request_accepted"},
		{notify.Changed, b(store.Confirmed), engine.Online, store.Confirmed, true, "changed staff_changed"},
		{notify.Changed, b(store.Requested), engine.Online, store.Confirmed, true, "request_received staff_changed"},
		{notify.Changed, b(store.Confirmed), engine.Staff, store.Confirmed, false, ""},
		{notify.Cancelled, b(store.Cancelled), engine.Online, store.Confirmed, true, "cancelled staff_cancelled"},
		{notify.Cancelled, b(store.Cancelled), engine.Staff, store.Confirmed, true, "cancelled"},
		{notify.Cancelled, b(store.Cancelled), engine.Staff, store.Requested, true, "request_declined"},
		{notify.Cancelled, b(store.Cancelled), engine.Online, store.PendingPayment, true, ""},
	}
	for i, c := range cases {
		if got := strings.Join(notify.Kinds(c.ev, c.b, c.by, c.before, c.guest), " "); got != c.want {
			t.Errorf("%d %s: %q, want %q", i, c.ev, got, c.want)
		}
	}
}

func TestBookingSendsConfirmationAndStaffNotice(t *testing.T) {
	n, capt, s, _ := setup(t)
	b, err := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "anna@example.com", "de"))
	if err != nil {
		t.Fatal(err)
	}
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)

	guest := capt.To("anna@example.com")
	if len(guest) != 1 {
		t.Fatalf("guest mails: %+v", capt.Sent())
	}
	m := guest[0]
	if m.Subject != "Deine Buchung bei Schwarzlicht-Insel: Sa., 05.12.2026, 16:00" {
		t.Errorf("subject %q", m.Subject)
	}
	if m.From != "Schwarzlicht-Insel <reservations@mail.example>" || m.ReplyTo != "info@venue.example" {
		t.Errorf("from %q reply %q", m.From, m.ReplyTo)
	}
	for _, want := range []string{"Hallo Anna &amp; K &lt;3", "Dark Olympic Bowling", "16:00–18:00", "60,00 €",
		"https://venue.example/book#booking=" + b.ID, "token=" + b.ManageToken, "Buchung ändern oder stornieren", strings.ToUpper(b.ID[:8])} {
		if !strings.Contains(m.HTML, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(m.HTML, "K <3") || strings.Contains(m.HTML, "#old") {
		t.Error("guest name not escaped or old fragment kept")
	}
	if !strings.Contains(m.Text, "Hallo Anna & K <3,") || !strings.Contains(m.Text, "Gesamt: 60,00 €") {
		t.Errorf("text:\n%s", m.Text)
	}
	if len(m.Attachments) != 1 || !strings.Contains(string(m.Attachments[0].Content), "DTSTART:20261205T150000Z") {
		t.Errorf("calendar: %+v", m.Attachments)
	}
	if m.IdempotencyKey == "" {
		t.Error("no idempotency key")
	}
	staff := capt.To("team@venue.example")
	if len(staff) != 1 || staff[0].ReplyTo != "anna@example.com" || !strings.HasPrefix(staff[0].Subject, "Neue Buchung: Anna & K <3, Sa., 05.12.2026 16:00, 4 Personen") {
		t.Fatalf("staff: %+v", staff)
	}
	if strings.Contains(staff[0].HTML, "token=") {
		t.Error("staff email carries the guest's manage link")
	}
	log, _ := s.Store.BookingEmails(ctx, "schwarzlicht-insel", b.ID)
	if len(log) != 2 || log[0].Status != store.EmailSent || log[1].Status != store.EmailSent || log[0].ProviderID == "" {
		t.Fatalf("log %+v", log)
	}
}

func TestVenueTemplatesOverrideDefaultsPerLanguage(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) {
		v.Emails.ManageURL = ""
		v.Emails.Templates = map[string]engine.EmailTemplate{
			"confirmation": {Subject: engine.I18n{"en": "See you, {name}! {unknown}"}, Body: engine.I18n{"en": "Bring socks.\n\n{details}\n\n{manage}\n\n{refund}"}},
			"staff_new":    {Off: true},
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "en@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	b2, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(19), "de@example.com", "de"))
	n.Notify(ctx, notify.Booked, b2, engine.Online, "", true)

	en := capt.To("en@example.com")[0]
	if en.Subject != "See you, Anna & K <3! {unknown}" || !strings.HasPrefix(en.Text, "Bring socks.\n\nWhat: Dark Olympic Bowling") {
		t.Errorf("custom en: %q\n%s", en.Subject, en.Text)
	}
	if strings.Contains(en.Text, "Change or cancel") || strings.Contains(en.HTML, "{manage}") || strings.Contains(en.HTML, "{refund}") {
		t.Error("empty manage/refund blocks should disappear")
	}
	if !strings.Contains(en.Text, "Total: €60.00") || !strings.Contains(en.Text, "Sat 05/12/2026, 16:00–18:00") {
		t.Errorf("en formats:\n%s", en.Text)
	}
	if de := capt.To("de@example.com")[0]; !strings.HasPrefix(de.Subject, "Deine Buchung") {
		t.Errorf("de falls back to the default: %q", de.Subject)
	}
	if len(capt.To("team@venue.example")) != 0 {
		t.Error("staff_new is switched off")
	}
}

func TestTwelveHourVenue(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) { v.TimeFormat = "12h" })
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Staff, "", true)
	if m := capt.To("a@example.com")[0]; !strings.Contains(m.Subject, "4:00 PM") {
		t.Errorf("subject %q", m.Subject)
	}
}

func TestFailedSendsAreRetriedUnlessOutdated(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	capt.Fail = errors.New("resend: HTTP 500 for x@y.de")
	b1, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "one@example.com", "en"))
	n.Notify(ctx, notify.Booked, b1, engine.Online, "", true)
	b2, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(19), "two@example.com", "en"))
	n.Notify(ctx, notify.Booked, b2, engine.Online, "", true)
	log, _ := s.Store.BookingEmails(ctx, "schwarzlicht-insel", b1.ID)
	if len(log) != 1 || log[0].Status != store.EmailFailed || log[0].Attempts != 1 || strings.Contains(log[0].Error, "x@y.de") {
		t.Fatalf("failed log: %+v", log)
	}
	// b2 is cancelled before the retry: its confirmation must not go out
	if _, err := s.CancelAs(ctx, b2.ID, engine.Staff); err != nil {
		t.Fatal(err)
	}
	capt.Fail = nil
	c.set(c.now().Add(15 * time.Minute))
	if errs := n.Retry(ctx); len(errs) > 0 {
		t.Fatal(errs)
	}
	if len(capt.To("one@example.com")) != 1 || len(capt.To("two@example.com")) != 0 {
		t.Fatalf("after retry: %+v", capt.Sent())
	}
	log, _ = s.Store.BookingEmails(ctx, "schwarzlicht-insel", b1.ID)
	if log[0].Status != store.EmailSent || log[0].Attempts != 2 {
		t.Fatalf("retried log: %+v", log)
	}
	log, _ = s.Store.BookingEmails(ctx, "schwarzlicht-insel", b2.ID)
	if log[0].Status != store.EmailGaveUp {
		t.Fatalf("outdated log: %+v", log)
	}
	n.Retry(ctx)
	if len(capt.Sent()) != 1 {
		t.Fatalf("sent again: %+v", capt.Sent())
	}
}

func TestPermanentFailureIsNotRetried(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	capt.Fail = notify.PermanentError{Err: errors.New("invalid address")}
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "bad@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	capt.Fail = nil
	c.set(c.now().Add(time.Hour))
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatal("permanent failure was retried")
	}
}

func TestReminders(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	early, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "early@example.com", "en"))
	noMail, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(18), "", "en"))
	_ = noMail
	// booked 3 hours before the start: the confirmation is enough
	c.set(sat(13))
	late, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(20), "late@example.com", "en"))
	_ = late
	cancelled, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(21), "gone@example.com", "en"))
	_ = cancelled

	// 25 hours before: not due yet
	c.set(sat(16).Add(-25 * time.Hour))
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatalf("too early: %+v", capt.Sent())
	}
	c.set(sat(16).Add(-23 * time.Hour))
	n.Retry(ctx)
	n.Retry(ctx) // twice: still one reminder
	c.set(sat(13).Add(time.Minute))
	n.Retry(ctx)
	got := capt.Sent()
	if len(got) != 1 || got[0].To[0] != "early@example.com" || !strings.HasPrefix(got[0].Subject, "Reminder: Schwarzlicht-Insel on Sat 05/12/2026 at 16:00") {
		t.Fatalf("reminders: %+v", got)
	}
	// moving the booking makes a new reminder due
	c.set(sat(16).Add(-23 * time.Hour))
	moved, err := s.Change(ctx, early.ID, booking.ChangeRequest{Start: sat(17), Duration: 120, Guests: 4, Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}
	n.Retry(ctx)
	if len(capt.To("early@example.com")) != 2 || !moved.Start.Equal(sat(17)) {
		t.Fatalf("after move: %+v", capt.Sent())
	}
}

func TestRemindersSwitchedOff(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) {
		v.Emails.Templates = map[string]engine.EmailTemplate{"reminder": {Off: true}}
		v.Emails.ReminderHours = 48
	})
	_, _ = s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	c.set(sat(16).Add(-47 * time.Hour))
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatal("reminder switched off")
	}
}

func TestPreviewAndTest(t *testing.T) {
	n, capt, _, _ := setup(t)
	r, err := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "de", &engine.EmailTemplate{Subject: engine.I18n{"de": "Hallo {name}"}}, nil)
	if err != nil || r.Subject != "Hallo Alex Beispiel" || !strings.Contains(r.HTML, "Dark Olympic Bowling") {
		t.Fatalf("preview %q %v", r.Subject, err)
	}
	if _, err := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "de", &engine.EmailTemplate{Subject: engine.I18n{"de": "a\nb"}}, nil); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("invalid template: %v", err)
	}
	if _, err := n.Preview(ctx, "schwarzlicht-insel", "nope", "de", nil, nil); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("unknown kind: %v", err)
	}
	if err := n.Test(ctx, "schwarzlicht-insel", "reminder", "en", "me@example.com", nil, nil); err != nil {
		t.Fatal(err)
	}
	if m := capt.To("me@example.com"); len(m) != 1 || !strings.Contains(m[0].Text, "Test email") {
		t.Fatalf("test: %+v", m)
	}
}

func TestResendSender(t *testing.T) {
	var got map[string]any
	var hdr http.Header
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hdr = r.Header
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"id":"re_1"}`))
		} else {
			_, _ = w.Write([]byte(`{"name":"validation_error","message":"Invalid to: bad@x.de"}`))
		}
	}))
	defer srv.Close()
	r := &notify.Resend{APIKey: "re_key", URL: srv.URL}
	m := notify.Message{From: "V <a@b.c>", To: []string{"g@x.de"}, ReplyTo: "r@x.de", Subject: "S", HTML: "<p>h</p>", Text: "t",
		IdempotencyKey: "em-1", Attachments: []notify.Attachment{{Filename: "b.ics", ContentType: "text/calendar", Content: []byte("ICS")}}}
	id, err := r.Send(ctx, m)
	if err != nil || id != "re_1" || hdr.Get("Authorization") != "Bearer re_key" || hdr.Get("Idempotency-Key") != "em-1" ||
		got["reply_to"] != "r@x.de" || got["attachments"].([]any)[0].(map[string]any)["content"] != "SUNT" {
		t.Fatalf("send: %v %v %+v", id, err, got)
	}
	status = 422
	_, err = r.Send(ctx, m)
	var pe notify.PermanentError
	if !errors.As(err, &pe) || strings.Contains(err.Error(), "bad@x.de") {
		t.Fatalf("422: %v", err)
	}
	status = 503
	if _, err = r.Send(ctx, m); err == nil || errors.As(err, &pe) {
		t.Fatalf("503 should be retryable: %v", err)
	}
}

func TestRetriesSendTheSamePayload(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	capt.Fail = errors.New("timeout")
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Staff, "", true)
	capt.Fail = nil
	c.set(c.now().Add(time.Hour))
	n.Retry(ctx)
	first := capt.Sent()[0]
	// a staff resend is a new email (new key); the retry kept its stamp
	if !strings.Contains(string(first.Attachments[0].Content), "DTSTAMP:20261201T090000Z") {
		t.Fatalf("calendar stamp should be the record's time:\n%s", first.Attachments[0].Content)
	}
}

func TestSendLimits(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	n.DailyLimit = 3
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	for i := 0; i < 3; i++ {
		if _, err := n.Send(ctx, b, "confirmation", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := n.Send(ctx, b, "confirmation", ""); !errors.Is(err, notify.ErrLimit) {
		t.Fatalf("venue limit: %v", err)
	}
	n.DailyLimit = 100
	for i := 3; i < notify.MaxBookingEmails; i++ {
		_, _ = n.Send(ctx, b, "confirmation", "")
	}
	if _, err := n.Send(ctx, b, "confirmation", ""); !errors.Is(err, notify.ErrLimit) || len(capt.Sent()) != notify.MaxBookingEmails {
		t.Fatalf("booking limit: %v %d", err, len(capt.Sent()))
	}
}

func TestTransientStoreErrorsDontDropEmails(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	capt.Fail = errors.New("down")
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Staff, "", true)
	capt.Fail = nil
	// the booking disappears for real: given up, not retried forever
	mem := s.Store.(*store.Memory)
	_ = mem.DeleteVenueData(ctx, "schwarzlicht-insel")
	c.set(c.now().Add(time.Hour))
	n.Retry(ctx)
	log, _ := s.Store.BookingEmails(ctx, "schwarzlicht-insel", b.ID)
	if len(log) != 1 || log[0].Status != store.EmailGaveUp {
		t.Fatalf("log %+v", log)
	}
	if open, _ := s.Store.OpenEmails(ctx, "schwarzlicht-insel"); len(open) != 0 {
		t.Fatalf("open %+v", open)
	}
}

func TestTrialVenuesSendNoEmails(t *testing.T) {
	n, capt, s, c := setup(t)
	end := c.now().AddDate(0, 0, 7)
	if _, err := s.SetPlan(ctx, "schwarzlicht-insel", store.PlanTrial, &end); err != nil {
		t.Fatal(err)
	}
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	if _, err := n.Send(ctx, b, "confirmation", ""); !errors.Is(err, notify.ErrNotPaid) {
		t.Fatalf("send on trial: %v", err)
	}
	c.set(sat(16).Add(-23 * time.Hour))
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatalf("trial sent: %s", capt.Sent()[0].Subject)
	}
	// the team hears about it during the trial too, but only at the
	// addresses of people on the team (not other staff addresses)
	if _, err := s.SetMember(ctx, "schwarzlicht-insel", "u-owner", "Owner@Example.com", "admin"); err != nil {
		t.Fatal(err)
	}
	e, _ := s.Engine(ctx, "schwarzlicht-insel")
	v := e.Venue()
	v.Emails.StaffTo = []string{"owner@example.com", "stranger@example.com"}
	if err := s.SetVenue(ctx, v); err != nil {
		t.Fatal(err)
	}
	b2, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(18), "b@example.com", "en"))
	n.Notify(ctx, notify.Booked, b2, engine.Online, "", true)
	if got := capt.To("owner@example.com"); len(got) != 1 || len(capt.To("stranger@example.com")) != 0 || len(capt.To("b@example.com")) != 0 {
		t.Fatalf("trial staff email: owner %d, stranger %d, guest %d", len(got), len(capt.To("stranger@example.com")), len(capt.To("b@example.com")))
	}
	// a test to yourself still works, to see what guests will get
	if err := n.Test(ctx, "schwarzlicht-insel", "confirmation", "en", "me@example.com", nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPlan(ctx, "schwarzlicht-insel", store.PlanPaid, nil); err != nil {
		t.Fatal(err)
	}
	n.Retry(ctx)
	if len(capt.To("a@example.com")) != 1 {
		t.Fatalf("paid: reminder expected, got %d", len(capt.To("a@example.com")))
	}
}

func TestSeriesEmails(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	req := bowl(sat(16), "club@example.com", "de")
	req.Channel = engine.Staff
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", booking.SeriesRequest{Request: req, EveryWeeks: 1, Count: 3})
	if err != nil || res.OK != 3 {
		t.Fatalf("series: %+v %v", res, err)
	}
	first, _ := s.Store.GetBooking(ctx, res.Occurrences[0].BookingID)
	n.NotifySeries(ctx, notify.SeriesBooked, first, true, "ser-"+res.SeriesID, nil)
	n.NotifySeries(ctx, notify.SeriesBooked, first, true, "ser-"+res.SeriesID, nil) // a retried request
	ms := capt.To("club@example.com")
	if len(ms) != 1 || ms[0].Subject != "Deine Serienbuchung bei Schwarzlicht-Insel: 3 Termine" {
		t.Fatalf("series mail: %s", subjectsOf(ms))
	}
	for _, d := range []string{"Sa., 05.12.2026, 16:00–18:00", "Sa., 12.12.2026, 16:00–18:00", "Sa., 19.12.2026, 16:00–18:00"} {
		if !strings.Contains(ms[0].Text, d) || !strings.Contains(ms[0].HTML, d) {
			t.Errorf("missing date %s:\n%s", d, ms[0].Text)
		}
	}
	if len(ms[0].Attachments) != 3 || ms[0].Attachments[2].Filename != "invite-3.ics" || strings.Count(string(ms[0].Attachments[1].Content), "BEGIN:VEVENT") != 1 {
		t.Error("one invitation per date")
	}
	// cancel the last two dates
	second, _ := s.Store.GetBooking(ctx, res.Occurrences[1].BookingID)
	cres, _ := s.CancelSeries(ctx, second.ID)
	if cres.Changed() != 2 {
		t.Fatalf("changed %d", cres.Changed())
	}
	var only []store.Booking
	for _, id := range cres.CancelledIDs() {
		x, _ := s.Store.GetBooking(ctx, id)
		only = append(only, x)
	}
	n.NotifySeries(ctx, notify.SeriesCancelled, only[0], true, "", only)
	ms = capt.To("club@example.com")
	if len(ms) != 2 || !strings.Contains(ms[1].Text, "Sa., 12.12.2026") || strings.Contains(ms[1].Text, "Sa., 05.12.2026") {
		t.Fatalf("cancel mail:\n%s", ms[len(ms)-1].Text)
	}
	if again, _ := s.CancelSeries(ctx, second.ID); again.Changed() != 0 {
		t.Fatal("cancelling again changes nothing")
	}
}

func subjectsOf(ms []notify.Message) string {
	var s []string
	for _, m := range ms {
		s = append(s, m.Subject)
	}
	return strings.Join(s, " | ")
}

func TestThankYou(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = nil
		v.Emails.ReviewURL = "https://g.page/r/xyz/review"
		v.Emails.Templates = map[string]engine.EmailTemplate{"thank_you": {On: true}, "reminder": {Off: true}}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	_, _ = s.Book(ctx, "schwarzlicht-insel", bowl(sat(19), "", "en"))
	c.set(sat(19)) // ended 1 hour ago: not yet
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatal("too early")
	}
	c.set(sat(20).Add(time.Minute))
	n.Retry(ctx)
	n.Retry(ctx)
	ms := capt.To("a@example.com")
	if len(ms) != 1 || ms[0].Subject != "Thank you for your visit to Schwarzlicht-Insel!" ||
		!strings.Contains(ms[0].HTML, `href="https://g.page/r/xyz/review"`) || !strings.Contains(ms[0].Text, "Leave a review: https://g.page/r/xyz/review") {
		t.Fatalf("thank you: %s\n%s", subjectsOf(ms), ms[0].Text)
	}
	_ = b
	// off by default
	n2, capt2, s2, c2 := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	_, _ = s2.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	c2.set(sat(21))
	n2.Retry(ctx)
	for _, m := range capt2.Sent() {
		if strings.HasPrefix(m.Subject, "Thank you") {
			t.Fatal("thank-you is off by default")
		}
	}
}

func TestDailySummary(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = []string{"team@venue.example"}
		v.Emails.SummaryHour = 8
		v.Emails.Templates = map[string]engine.EmailTemplate{"staff_daily": {On: true}, "reminder": {Off: true}}
	})
	_, _ = s.Book(ctx, "schwarzlicht-insel", bowl(sat(18), "b@example.com", "en"))
	_, _ = s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "a@example.com", "en"))
	staffBefore := len(capt.To("team@venue.example"))
	c.set(sat(7))
	n.Retry(ctx)
	if len(capt.To("team@venue.example")) != staffBefore {
		t.Fatal("before the summary hour")
	}
	c.set(sat(8).Add(5 * time.Minute))
	n.Retry(ctx)
	c.set(sat(12))
	n.Retry(ctx)
	ms := capt.To("team@venue.example")[staffBefore:]
	if len(ms) != 1 || ms[0].Subject != "Heute bei Schwarzlicht-Insel: 2 Buchungen, 8 Personen" {
		t.Fatalf("summary: %s", subjectsOf(ms))
	}
	if i, j := strings.Index(ms[0].Text, "16:00–18:00"), strings.Index(ms[0].Text, "18:00–20:00"); i < 0 || j < i {
		t.Fatalf("order:\n%s", ms[0].Text)
	}
}

func TestSeriesCancelListsOnlyThisCall(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	req := bowl(sat(16), "club@example.com", "en")
	req.Channel = engine.Staff
	res, _ := s.BookSeries(ctx, "schwarzlicht-insel", booking.SeriesRequest{Request: req, EveryWeeks: 1, Count: 3})
	// the last date was cancelled on its own earlier
	_, _ = s.CancelAs(ctx, res.Occurrences[2].BookingID, engine.Staff)
	cres, _ := s.CancelSeries(ctx, res.Occurrences[1].BookingID)
	var only []store.Booking
	for _, id := range cres.CancelledIDs() {
		x, _ := s.Store.GetBooking(ctx, id)
		only = append(only, x)
	}
	n.NotifySeries(ctx, notify.SeriesCancelled, only[0], true, "", only)
	m := capt.To("club@example.com")
	if len(m) != 1 || !strings.Contains(m[0].Text, "12/12/2026") || strings.Contains(m[0].Text, "19/12/2026") {
		t.Fatalf("cancel mail:\n%s", m[0].Text)
	}
}

func TestInvitationsAndVenueContact(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = nil
		v.Contact = engine.Contact{Street: "Lichterfelder Ring 1", Zip: "12209", City: "Berlin", Phone: "+49 30 7654321",
			Email: "info@venue.example", Website: "https://venue.example"}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "anna@example.com", "de"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	m := capt.To("anna@example.com")[0]
	for _, want := range []string{"Lichterfelder Ring 1, 12209 Berlin", "Telefon: +49 30 7654321", "E-Mail: info@venue.example", "https://venue.example"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, strings.TrimPrefix(strings.TrimPrefix(want, "Telefon: "), "E-Mail: ")) {
			t.Errorf("contact %q missing", want)
		}
	}
	if !strings.Contains(m.Text, "Wo: Schwarzlicht-Insel, Lichterfelder Ring 1") || !strings.Contains(m.HTML, `href="tel:+49307654321"`) {
		t.Errorf("where/tel:\n%s", m.Text)
	}
	if len(m.Attachments) != 1 {
		t.Fatal("no invitation")
	}
	inv := m.Attachments[0]
	ics := string(inv.Content)
	unfolded := strings.ReplaceAll(ics, "\r\n ", "")
	for _, want := range []string{"METHOD:REQUEST", "UID:" + b.ID + "@", "LOCATION:Schwarzlicht-Insel\\, Lichterfelder Ring 1\\, 12209 Berlin",
		`ORGANIZER;CN="Schwarzlicht-Insel":mailto:info@venue.example`, "ATTENDEE;", "RSVP=FALSE:mailto:anna@example.com", "STATUS:CONFIRMED",
		"BEGIN:VALARM", "Telefon: +49 30 7654321", "token=" + b.ManageToken} {
		if !strings.Contains(unfolded, want) {
			t.Errorf("ics lacks %q:\n%s", want, ics)
		}
	}
	if inv.ContentType != "text/calendar; charset=utf-8; method=REQUEST" || inv.Filename != "invite.ics" {
		t.Errorf("attachment %+v", inv.ContentType)
	}
	for _, line := range strings.Split(ics, "\r\n") {
		if len(line) > 75 {
			t.Errorf("unfolded line of %d octets: %q", len(line), line)
		}
	}
	// the cancellation removes it from the calendar
	cb, _ := s.CancelAs(ctx, b.ID, engine.Online)
	n.Notify(ctx, notify.Cancelled, cb, engine.Online, store.Confirmed, true)
	ms := capt.To("anna@example.com")
	c := ms[len(ms)-1]
	if len(c.Attachments) != 1 || c.Attachments[0].Filename != "cancel.ics" {
		t.Fatalf("cancel invite: %+v", c.Attachments)
	}
	cics := strings.ReplaceAll(string(c.Attachments[0].Content), "\r\n ", "")
	if !strings.Contains(cics, "METHOD:CANCEL") || !strings.Contains(cics, "STATUS:CANCELLED") || !strings.Contains(cics, "UID:"+b.ID+"@") || strings.Contains(cics, "VALARM") {
		t.Fatalf("cancel ics:\n%s", cics)
	}
}

func TestNoCalendarCancelWithoutInvite(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = nil
		for i := range v.Offers {
			v.Offers[i].RequestOnly = true
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "req@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	cb, _ := s.CancelAs(ctx, b.ID, engine.Online)
	n.Notify(ctx, notify.Cancelled, cb, engine.Online, store.Requested, true)
	ms := capt.To("req@example.com")
	if len(ms) != 2 || len(ms[0].Attachments) != 0 || len(ms[1].Attachments) != 0 {
		t.Fatalf("request: no invitation, so no cancellation: %+v", ms)
	}
}

func TestEmailLook(t *testing.T) {
	img := strings.Repeat("ab", 32) + ".png"
	n, capt, s, _ := setup(t, func(v *engine.Venue) {
		v.Emails.Look = engine.EmailLook{Header: "logo", Image: img, ImageW: 400, ImageH: 200,
			HeaderBg: "#111111", Accent: "#e4002b", Background: "#fafafa"}
	})
	n.PublicURL = "https://book.example"
	src := `src="https://book.example/v1/venues/schwarzlicht-insel/email-image/` + img + `"`
	logo := []byte("\x89PNG fake logo")
	if err := s.Store.PutFile(ctx, store.EmailImageKey("schwarzlicht-insel", img), "image/png", logo); err != nil {
		t.Fatal(err)
	}

	// a real email: logo (scaled to 80 px high) above the name, the colours;
	// the image travels inside the email (clients that block images from
	// the web still show it)
	b, err := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "anna@example.com", "en"))
	if err != nil {
		t.Fatal(err)
	}
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	m := capt.To("anna@example.com")
	if len(m) == 0 {
		t.Fatal("no confirmation")
	}
	h := m[0].HTML
	var inline *notify.Attachment
	for i, at := range m[0].Attachments {
		if at.ContentID != "" {
			inline = &m[0].Attachments[i]
		}
	}
	if inline == nil || inline.ContentID != "venue-image" || string(inline.Content) != string(logo) || inline.ContentType != "image/png" {
		t.Fatalf("inline image: %+v", m[0].Attachments)
	}
	for _, want := range []string{`src="cid:venue-image"`, `width="160" height="80"`, "background:#111111", "background:#fafafa", "background:#e4002b", ">Schwarzlicht-Insel<"} {
		if !strings.Contains(h, want) {
			t.Errorf("logo email lacks %q", want)
		}
	}
	// light text on the dark header, worked out when not set
	if !strings.Contains(h, "background:#111111;color:#ffffff") {
		t.Error("header text colour not derived")
	}

	if err := n.Test(ctx, "schwarzlicht-insel", "confirmation", "en", "me@example.com", nil, nil); err != nil {
		t.Fatal(err)
	}
	if tm := capt.To("me@example.com"); len(tm) != 1 || !strings.Contains(tm[0].HTML, `src="cid:venue-image"`) {
		t.Fatal("test email without the inline image")
	}

	// a large image (uploaded before images were made smaller) is linked
	if err := s.Store.PutFile(ctx, store.EmailImageKey("schwarzlicht-insel", img), "image/png", make([]byte, notify.MaxInlineImage+1)); err != nil {
		t.Fatal(err)
	}
	if err := n.Test(ctx, "schwarzlicht-insel", "confirmation", "en", "big@example.com", nil, nil); err != nil {
		t.Fatal(err)
	}
	if tm := capt.To("big@example.com"); len(tm) != 1 || !strings.Contains(tm[0].HTML, src) || len(tm[0].Attachments) != 0 {
		t.Fatal("large image not linked")
	}

	// the preview (a web page) loads it from its address
	if r, _ := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "en", nil, nil); !strings.Contains(r.HTML, src) {
		t.Fatal("preview without the image address")
	}

	// the preview shows unsaved changes: a banner across the top, no name
	r, err := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "en", nil,
		&engine.EmailLook{Header: "banner", Image: img, ImageW: 1120, ImageH: 300})
	if err != nil || !strings.Contains(r.HTML, src) || !strings.Contains(r.HTML, `width="560" height="150"`) || strings.Contains(r.HTML, ">Schwarzlicht-Insel</td>") {
		t.Fatalf("banner preview: %v", err)
	}
	if _, err := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "en", nil, &engine.EmailLook{HeaderBg: "red"}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("invalid look: %v", err)
	}

	// without a public address for images: the name, as before
	n.PublicURL = ""
	r, _ = n.Preview(ctx, "schwarzlicht-insel", "confirmation", "en", nil, nil)
	if strings.Contains(r.HTML, "<img") || !strings.Contains(r.HTML, "Schwarzlicht-Insel</td>") {
		t.Fatal("no image without a public address")
	}
}

func TestEmailLookExtremeImages(t *testing.T) {
	img := strings.Repeat("cd", 32) + ".png"
	n, _, _, _ := setup(t)
	n.PublicURL = "https://book.example"
	for _, c := range []struct {
		look engine.EmailLook
		bad  []string
	}{
		{engine.EmailLook{Header: "banner", Image: img, ImageW: 4000, ImageH: 1}, []string{`height="0"`}},
		{engine.EmailLook{Header: "banner", Image: img, ImageW: 1, ImageH: 4000}, []string{`height="2240000"`}},
		{engine.EmailLook{Header: "logo", Image: img, ImageW: 1, ImageH: 4000}, []string{`width="0"`}},
		{engine.EmailLook{Header: "logo", Image: img, ImageW: 4000, ImageH: 1}, []string{`height="0"`}},
	} {
		r, err := n.Preview(ctx, "schwarzlicht-insel", "confirmation", "en", nil, &c.look)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range c.bad {
			if strings.Contains(r.HTML, b) {
				t.Errorf("%+v: %s", c.look, b)
			}
		}
	}
}

func TestResendInlineImage(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"id":"x"}`))
	}))
	defer srv.Close()
	rs := &notify.Resend{APIKey: "k", URL: srv.URL}
	if _, err := rs.Send(ctx, notify.Message{From: "a@b.de", To: []string{"c@d.de"}, Subject: "s", HTML: `<img src="cid:venue-image">`,
		Attachments: []notify.Attachment{{Filename: "logo.png", ContentType: "image/png", Content: []byte("png"), ContentID: "venue-image"}}}); err != nil {
		t.Fatal(err)
	}
	as, _ := got["attachments"].([]any)
	if len(as) != 1 || as[0].(map[string]any)["content_id"] != "venue-image" || as[0].(map[string]any)["content"] != "cG5n" {
		t.Fatalf("payload: %v", got["attachments"])
	}
}

// Bookings imported from CentralPlanner get no reminder: the guest booked
// there and heard from there.
func TestNoRemindersForImported(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) { v.Emails.StaffTo = nil })
	rows := [][]string{{"ID", "Datum", "Uhrzeit", "Anzahl Gäste", "Dauer in Minuten", "Raum", "Vorname", "E-Mail", "Status"},
		{"1", "05.12.2026", "16:00", "4", "60", "Bahnen", "Anna", "anna@example.com", "akzeptiert"}}
	bs, bad, err := booking.ParseCentralPlannerBookings(rows)
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	r, err := s.ImportBookings(ctx, "schwarzlicht-insel", bs, booking.ImportMapping{Areas: map[string]string{"Bahnen": "bowling"}}, nil, false)
	if err != nil || r.Upcoming != 1 {
		t.Fatalf("import: %+v %v", r, err)
	}
	c.set(sat(16).Add(-23 * time.Hour))
	n.Retry(ctx)
	if len(capt.Sent()) != 0 {
		t.Fatalf("reminded: %+v", capt.Sent())
	}
}

// A venue's admins hear when a charge is overdue (day 1 and day 3, with
// the lock date), when it locked, and when the trial or a cancelled plan
// ended; each once.
func TestBillingNotices(t *testing.T) {
	n, capt, s, c := setup(t)
	n.AppURL = "https://app.example"
	now := c.now()
	for _, m := range []store.Membership{
		{VenueID: "schwarzlicht-insel", UserID: "o", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now},
		{VenueID: "schwarzlicht-insel", UserID: "s", Email: "staff@x.test", Role: booking.RoleBook, CreatedAt: now},
	} {
		if err := s.Store.PutMembership(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	failed := now.Add(-2 * time.Hour)
	p, _ := s.Plan(ctx, "schwarzlicht-insel")
	p.PastDueSince = &failed
	if err := s.Store.PutPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	subjects := func() []string {
		var out []string
		for _, m := range capt.Sent() {
			out = append(out, m.Subject)
		}
		return out
	}
	n.Retry(ctx) // not a day yet
	if len(capt.To("owner@x.test")) != 0 {
		t.Fatalf("too early: %v", subjects())
	}
	for _, step := range []struct {
		at   time.Duration
		want int
	}{{25 * time.Hour, 1}, {30 * time.Hour, 1}, {3*24*time.Hour + time.Hour, 2}, {5*24*time.Hour + time.Hour, 3}, {6 * 24 * time.Hour, 3}} {
		c.set(failed.Add(step.at))
		n.Retry(ctx)
		n.Retry(ctx)
		if got := capt.To("owner@x.test"); len(got) != step.want {
			t.Fatalf("after %v: %v", step.at, subjects())
		}
	}
	got := capt.To("owner@x.test")
	if !strings.Contains(got[0].Subject, "bitte bis So., 06.12.2026 begleichen") || !strings.Contains(got[2].Subject, "gesperrt") || !strings.Contains(got[0].HTML, "https://app.example") {
		t.Fatalf("texts: %v", subjects())
	}
	if len(capt.To("staff@x.test")) != 0 {
		t.Fatal("staff got billing emails")
	}

	// a trial that ended
	end := c.now().Add(-time.Hour)
	if err := s.Store.PutPlan(ctx, store.Plan{ID: "schwarzlicht-insel", Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: c.now()}); err != nil {
		t.Fatal(err)
	}
	n.Retry(ctx)
	n.Retry(ctx)
	if got := capt.To("owner@x.test"); len(got) != 4 || !strings.Contains(got[3].Subject, "Testzeitraum ist vorbei") {
		t.Fatalf("trial ended: %v", subjects())
	}
}

// Without a page of its own, the venue's booking page on the platform is
// where guests change or cancel (emails and calendar invitations).
func TestManageLinkGoesToBookingPage(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) {
		v.Emails.ManageURL = ""
		v.BookingPage = &engine.BookingPage{On: true}
	})
	n.PublicURL = "https://platform.example"
	b, _ := s.Book(ctx, "schwarzlicht-insel", bowl(sat(16), "en@example.com", "en"))
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	m := capt.To("en@example.com")[0]
	want := "https://platform.example/book/schwarzlicht-insel#booking=" + b.ID
	if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
		t.Errorf("no link to the booking page:\n%s", m.Text)
	}
}
