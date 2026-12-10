package booking_test

import (
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func newsletterOn(v *engine.Venue) { v.Newsletter = &engine.Newsletter{On: true} }

func consentOf(t *testing.T, s *booking.Service, b store.Booking) *store.Consent {
	t.Helper()
	g, _, err := s.GuestDetail(ctx, b.VenueID, b.GuestKey)
	if err != nil {
		t.Fatal(err)
	}
	return g.Profile.NewsletterConsent()
}

func TestNewsletterDoubleOptIn(t *testing.T) {
	s, _, _ := setup(t, newsletterOn)
	const venue = "schwarzlicht-insel"

	// not ticked: nothing recorded
	b0, err := s.Book(ctx, venue, req("bowling", 4, 60, at(15, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b0); c != nil {
		t.Fatalf("unasked consent: %+v", c)
	}

	// ticked: pending, with the text the guest saw
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, err := s.Book(ctx, venue, r)
	if err != nil {
		t.Fatal(err)
	}
	c := consentOf(t, s, b)
	if c == nil || c.Status != store.ConsentPending || c.BookingID != b.ID || c.Email != b.Email || c.Text == "" {
		t.Fatalf("pending: %+v", c)
	}
	if ok, err := s.NewsletterPending(ctx, b); !ok || err != nil {
		t.Fatalf("pending email due: %v %v", ok, err)
	}

	// staff can't subscribe anyone: a saved profile keeps the consent as it is
	if g, err := s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{Company: "Kranich",
		Newsletter: &store.Consent{Status: store.ConsentConfirmed}}); err != nil || g.Profile.Newsletter.Status != store.ConsentPending {
		t.Fatalf("staff changed consent: %+v %v", g.Profile, err)
	}

	// a wrong token or another booking's token changes nothing
	tok := booking.NewsletterToken(b)
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok[:31]+"0", booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("wrong token: %v", err)
	}
	if _, _, err := s.NewsletterAction(ctx, b.ID, booking.NewsletterToken(b0), booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("other booking's token: %v", err)
	}
	// the other booking's own link can't confirm what this one asked
	if _, _, err := s.NewsletterAction(ctx, b0.ID, booking.NewsletterToken(b0), booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("confirm via another booking: %v", err)
	}
	// looking at the link changes nothing
	if _, st, err := s.NewsletterLink(ctx, b.ID, tok); err != nil || st != store.ConsentPending {
		t.Fatalf("link: %s %v", st, err)
	}

	// confirmed (twice is fine)
	for i := 0; i < 2; i++ {
		if _, st, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); err != nil || st != store.ConsentConfirmed {
			t.Fatalf("confirm: %s %v", st, err)
		}
	}
	if c := consentOf(t, s, b); c.ConfirmedAt == nil {
		t.Fatalf("no time: %+v", c)
	}
	if ok, _ := s.NewsletterPending(ctx, b); ok {
		t.Fatal("email still due after confirming")
	}

	// a later booking with the box ticked again: still subscribed
	r2 := req("bowling", 4, 60, at(18, 0))
	r2.Newsletter = true
	b2, err := s.Book(ctx, venue, r2)
	if err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b2); c.Status != store.ConsentConfirmed || c.BookingID != b.ID {
		t.Fatalf("re-asked: %+v", c)
	}

	// any of the guest's links unsubscribes
	if _, st, err := s.NewsletterAction(ctx, b0.ID, booking.NewsletterToken(b0), booking.NewsletterUnsubscribe); err != nil || st != store.ConsentUnsubscribed {
		t.Fatalf("unsubscribe: %s %v", st, err)
	}
	if c := consentOf(t, s, b); c.UnsubscribedAt == nil {
		t.Fatalf("no time: %+v", c)
	}
	// and an old confirmation link can't subscribe them again
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("old link re-subscribed: %v", err)
	}

	// asking again starts over; staff can withdraw
	r3 := req("bowling", 4, 60, at(20, 0))
	r3.Newsletter = true
	b3, err := s.Book(ctx, venue, r3)
	if err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b3); c.Status != store.ConsentPending || c.BookingID != b3.ID {
		t.Fatalf("asked again: %+v", c)
	}
	g, err := s.WithdrawNewsletter(ctx, venue, b3.GuestKey)
	if err != nil || g.Profile.Newsletter.Status != store.ConsentUnsubscribed {
		t.Fatalf("withdraw: %+v %v", g.Profile, err)
	}
}

func TestNewsletterOffOrStaff(t *testing.T) {
	s, _, _ := setup(t)
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b); c != nil {
		t.Fatalf("venue without newsletter: %+v", c)
	}

	s2, _, _ := setup(t, newsletterOn)
	r = req("bowling", 4, 60, at(16, 0))
	r.Newsletter, r.Channel = true, engine.Staff
	b, err = s2.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s2, b); c != nil {
		t.Fatalf("staff booking asked consent: %+v", c)
	}
}

func TestNewsletterForgotten(t *testing.T) {
	s, _, clock := setup(t, newsletterOn)
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	tok := booking.NewsletterToken(b)
	clock.add(48 * time.Hour)
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", b.GuestKey); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("link after deletion: %v", err)
	}
}
