package notify_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

func TestNewsletterConfirmationEmail(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = nil
		v.Newsletter = &engine.Newsletter{On: true}
	})
	n.PublicURL = "https://book.example/"
	r := bowl(sat(16), "anna@example.com", "de")
	r.Newsletter = true
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	ms := capt.To("anna@example.com")
	if len(ms) != 2 || !strings.Contains(ms[1].Subject, "Newsletter") {
		t.Fatalf("sent: %s", subjectsOf(ms))
	}
	tok, _ := s.NewsletterToken(ctx, b)
	link := "https://book.example/v1/newsletter/" + b.ID + "?" + url.Values{"lang": {"de"}, "t": {tok}}.Encode()
	if !strings.Contains(ms[1].Text, link) || !strings.Contains(ms[1].HTML, strings.ReplaceAll(link, "&", "&amp;")) || !strings.Contains(ms[1].HTML, "Anmeldung bestätigen") {
		t.Fatalf("link %s missing:\n%s", link, ms[1].Text)
	}
	if strings.Contains(ms[1].Text, b.ManageToken) {
		t.Fatal("manage token in the newsletter email")
	}
	// once only
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	if got := capt.To("anna@example.com"); len(got) != 3 || strings.Contains(got[2].Subject, "Newsletter") {
		t.Fatalf("sent twice: %s", subjectsOf(got))
	}

	// a failed send is retried while the consent waits; not after it was confirmed
	r2 := bowl(sat(19), "ben@example.com", "en")
	r2.Newsletter = true
	b2, _ := s.Book(ctx, "schwarzlicht-insel", r2)
	capt.Fail = errors.New("resend: HTTP 500")
	n.Notify(ctx, notify.Booked, b2, engine.Online, "", true)
	capt.Fail = nil
	c.set(c.now().Add(15 * time.Minute))
	n.Retry(ctx)
	if got := capt.To("ben@example.com"); len(got) != 2 {
		t.Fatalf("retried: %s", subjectsOf(got))
	}

	r3 := bowl(sat(21), "cleo@example.com", "en")
	r3.Newsletter = true
	b3, _ := s.Book(ctx, "schwarzlicht-insel", r3)
	capt.Fail = errors.New("resend: HTTP 500")
	n.Notify(ctx, notify.Booked, b3, engine.Online, "", true)
	capt.Fail = nil
	tok3, _ := s.NewsletterToken(ctx, b3)
	if _, _, err := s.NewsletterAction(ctx, b3.ID, tok3, booking.NewsletterConfirm); err != nil {
		t.Fatal(err)
	}
	c.set(c.now().Add(15 * time.Minute))
	n.Retry(ctx)
	for _, m := range capt.To("cleo@example.com") {
		if strings.Contains(m.Subject, "newsletter") {
			t.Fatalf("outdated newsletter email sent: %s", m.Subject)
		}
	}
	log, _ := s.Store.BookingEmails(ctx, "schwarzlicht-insel", b3.ID)
	for _, e := range log {
		if e.Kind == "newsletter_confirm" && e.Status != store.EmailGaveUp {
			t.Fatalf("log: %+v", e)
		}
	}
}

func TestNoNewsletterEmailWithoutPublicURL(t *testing.T) {
	n, capt, s, _ := setup(t, func(v *engine.Venue) { v.Newsletter = &engine.Newsletter{On: true} })
	r := bowl(sat(16), "anna@example.com", "en")
	r.Newsletter = true
	b, _ := s.Book(ctx, "schwarzlicht-insel", r)
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	if got := capt.To("anna@example.com"); len(got) != 1 {
		t.Fatalf("sent: %s", subjectsOf(got))
	}
}

func TestResendNewsletter(t *testing.T) {
	n, capt, s, c := setup(t, func(v *engine.Venue) {
		v.Emails.StaffTo = nil
		v.Newsletter = &engine.Newsletter{On: true}
	})
	n.PublicURL = "https://book.example"
	r := bowl(sat(16), "anna@example.com", "en")
	r.Newsletter = true
	b, _ := s.Book(ctx, "schwarzlicht-insel", r)
	n.Notify(ctx, notify.Booked, b, engine.Online, "", true)
	if _, err := n.ResendNewsletter(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err := n.ResendNewsletter(ctx, b); !errors.Is(err, notify.ErrTooSoon) {
		t.Fatalf("again at once: %v", err)
	}
	c.set(c.now().Add(notify.ResendEvery))
	if _, err := n.ResendNewsletter(ctx, b); err != nil {
		t.Fatal(err)
	}
	ms := capt.To("anna@example.com")
	nl := 0
	for _, m := range ms {
		if strings.Contains(m.Subject, "newsletter") {
			nl++
		}
	}
	if nl != 3 {
		t.Fatalf("newsletter emails: %d (%s)", nl, subjectsOf(ms))
	}
	c.set(c.now().Add(notify.ResendEvery))
	if _, err := n.ResendNewsletter(ctx, b); err != nil { // the third
		t.Fatal(err)
	}
	c.set(c.now().Add(notify.ResendEvery))
	if _, err := n.ResendNewsletter(ctx, b); !errors.Is(err, notify.ErrResendLimit) {
		t.Fatalf("fourth: %v", err)
	}
	tok, _ := s.NewsletterToken(ctx, b)
	_, _, _ = s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm)
	c.set(c.now().Add(notify.ResendEvery))
	if _, err := n.ResendNewsletter(ctx, b); !errors.Is(err, booking.ErrNotPending) {
		t.Fatalf("after confirming: %v", err)
	}
}
