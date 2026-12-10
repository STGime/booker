package booking_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func newsletterOn(v *engine.Venue) { v.Newsletter = &engine.Newsletter{On: true} }

func nlToken(t *testing.T, s *booking.Service, b store.Booking) string {
	t.Helper()
	tok, err := s.NewsletterToken(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// what the guest who books can compute from the booking API's answer
func bookerToken(b store.Booking) string {
	h := sha256.Sum256([]byte("newsletter\x00" + b.ID + "\x00" + b.ManageToken))
	return hex.EncodeToString(h[:16])
}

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
	tok := nlToken(t, s, b)
	if tok == "" || nlToken(t, s, b0) != "" {
		t.Fatalf("tokens: %q %q", tok, nlToken(t, s, b0))
	}
	wrong := "0" + tok[1:]
	if wrong == tok {
		wrong = "1" + tok[1:]
	}
	for _, bad := range []struct{ id, tok string }{
		{b.ID, wrong},            // wrong token
		{b.ID, bookerToken(b)},   // built from what the booker knows
		{b.ID, ""},               // none
		{b0.ID, tok},             // another booking
		{b0.ID, bookerToken(b0)}, // another booking's own data
	} {
		for _, a := range []string{booking.NewsletterConfirm, booking.NewsletterUnsubscribe} {
			if _, _, err := s.NewsletterAction(ctx, bad.id, bad.tok, a); !errors.Is(err, booking.ErrNewsletterLink) {
				t.Fatalf("%s %+v: %v", a, bad, err)
			}
		}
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

	// the link unsubscribes too
	if _, st, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterUnsubscribe); err != nil || st != store.ConsentUnsubscribed {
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
	tok := nlToken(t, s, b)
	clock.add(48 * time.Hour)
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", b.GuestKey); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); !errors.Is(err, booking.ErrNewsletterLink) {
		t.Fatalf("link after deletion: %v", err)
	}
}

func TestNewsletterSurvivesRestoreAndMerge(t *testing.T) {
	s, mem, _ := setup(t, newsletterOn)
	const venue = "schwarzlicht-insel"
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, err := s.Book(ctx, venue, r)
	if err != nil {
		t.Fatal(err)
	}
	tok := nlToken(t, s, b)
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); err != nil {
		t.Fatal(err)
	}
	// the memory store hands out copies
	g, _, _ := s.GuestDetail(ctx, venue, b.GuestKey)
	g.Profile.Newsletter.Status = store.ConsentPending
	if c := consentOf(t, s, b); c.Status != store.ConsentConfirmed {
		t.Fatalf("store changed through a copy: %+v", c)
	}

	// a backup with the subscription; the guest unsubscribes later
	info, err := s.CreateBackup(ctx, venue, "manual")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := s.BackupFile(ctx, venue, info.Name)
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterUnsubscribe); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RestoreBackup(ctx, venue, data); err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b); c.Status != store.ConsentUnsubscribed {
		t.Fatalf("restore brought the subscription back: %+v", c)
	}

	// merging: a decision beats a request
	r2 := req("bowling", 4, 60, at(18, 0))
	r2.Email, r2.Newsletter = "other@example.com", true
	b2, err := s.Book(ctx, venue, r2)
	if err != nil {
		t.Fatal(err)
	}
	r3 := req("bowling", 4, 60, at(20, 0))
	r3.Email, r3.Newsletter = "third@example.com", true
	b3, _ := s.Book(ctx, venue, r3)
	if _, _, err := s.NewsletterAction(ctx, b3.ID, nlToken(t, s, b3), booking.NewsletterConfirm); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MergeGuests(ctx, venue, b3.GuestKey, b2.GuestKey); err != nil { // keep the confirmed one, drop the newer pending one
		t.Fatal(err)
	}
	g, _, _ = s.GuestDetail(ctx, venue, b3.GuestKey)
	if c := g.Profile.Newsletter; c.Status != store.ConsentConfirmed || c.Email != "third@example.com" {
		t.Fatalf("merge lost the confirmation: %+v", c)
	}
	_ = mem
}

func TestNewsletterOptOutLogAndProof(t *testing.T) {
	s, mem, _ := setup(t, newsletterOn)
	const venue = "schwarzlicht-insel"
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, err := s.Book(ctx, venue, r)
	if err != nil {
		t.Fatal(err)
	}
	tok := nlToken(t, s, b)
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterConfirm); err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b); c.Proof == "" {
		t.Fatalf("no proof: %+v", c)
	} else if ok, err := s.ConsentValid(ctx, venue, c); !ok || err != nil {
		t.Fatalf("no proof: %+v", c)
	}
	subs, _ := s.NewsletterSubscribers(ctx, venue)
	if len(subs) != 1 {
		t.Fatalf("subscribers: %+v", subs)
	}
	info, _ := s.CreateBackup(ctx, venue, "manual")
	data, _ := s.BackupFile(ctx, venue, info.Name)

	// unsubscribed after the backup: logged outside the venue's data
	if _, _, err := s.NewsletterAction(ctx, b.ID, tok, booking.NewsletterUnsubscribe); err != nil {
		t.Fatal(err)
	}
	if os, _ := mem.OptOuts(ctx, venue); len(os) != 1 || strings.Contains(os[0].EmailHash, "example") {
		t.Fatalf("opt-out log: %+v", os)
	}
	// restored twice (as after a restore that failed halfway): still unsubscribed
	for i := 0; i < 2; i++ {
		if _, err := s.RestoreBackup(ctx, venue, data); err != nil {
			t.Fatal(err)
		}
		if c := consentOf(t, s, b); c.Status != store.ConsentUnsubscribed {
			t.Fatalf("restore %d: %+v", i, c)
		}
	}

	// a confirmed consent typed into a backup has no proof: dropped on restore
	r2 := req("bowling", 4, 60, at(18, 0))
	r2.Email, r2.Newsletter = "forged@example.com", true
	b2, _ := s.Book(ctx, venue, r2)
	n, _ := mem.GetGuestNote(ctx, venue, b2.GuestKey)
	now := s.Now().UTC()
	n.Profile.Newsletter.Status, n.Profile.Newsletter.ConfirmedAt = store.ConsentConfirmed, &now
	_ = mem.PutGuestNote(ctx, n)
	if subs, _ := s.NewsletterSubscribers(ctx, venue); len(subs) != 0 {
		t.Fatalf("forged consent exported: %+v", subs)
	}
	info2, _ := s.CreateBackup(ctx, venue, "manual")
	data2, _ := s.BackupFile(ctx, venue, info2.Name)
	if _, err := s.RestoreBackup(ctx, venue, data2); err != nil {
		t.Fatal(err)
	}
	// kept as it was (it may be evidence), but never counted as subscribed
	if ok, err := s.ConsentValid(ctx, venue, consentOf(t, s, b2)); ok || err != nil {
		t.Fatalf("forged consent valid: %v", err)
	}
	if subs, _ := s.NewsletterSubscribers(ctx, venue); len(subs) != 0 {
		t.Fatalf("forged consent exported after restore: %+v", subs)
	}

	// an unsubscribed consent edited back to confirmed in a backup (with a
	// withdrawal time far ahead) stays out
	n1, _ := mem.GetGuestNote(ctx, venue, b.GuestKey)
	far := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	n1.Profile.Newsletter.Status, n1.Profile.Newsletter.UnsubscribedAt = store.ConsentConfirmed, &far
	_ = mem.PutGuestNote(ctx, n1)
	info3, _ := s.CreateBackup(ctx, venue, "manual")
	data3, _ := s.BackupFile(ctx, venue, info3.Name)
	if _, err := s.RestoreBackup(ctx, venue, data3); err != nil {
		t.Fatal(err)
	}
	if c := consentOf(t, s, b); c.Status != store.ConsentUnsubscribed {
		t.Fatalf("edited withdrawal undone: %+v", c)
	}
	if subs, _ := s.NewsletterSubscribers(ctx, venue); len(subs) != 0 {
		t.Fatalf("edited withdrawal exported: %+v", subs)
	}

	// staff withdrawals are logged too
	r3 := req("bowling", 4, 60, at(20, 0))
	r3.Email, r3.Newsletter = "third@example.com", true
	b3, _ := s.Book(ctx, venue, r3)
	if _, err := s.WithdrawNewsletter(ctx, venue, b3.GuestKey); err != nil {
		t.Fatal(err)
	}
	if os, _ := mem.OptOuts(ctx, venue); len(os) != 2 {
		t.Fatalf("staff opt-out: %+v", os)
	}
}

func TestNewsletterResendBooking(t *testing.T) {
	s, _, _ := setup(t, newsletterOn)
	const venue = "schwarzlicht-insel"
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, _ := s.Book(ctx, venue, r)
	got, err := s.NewsletterResendBooking(ctx, venue, b.GuestKey)
	if err != nil || got.ID != b.ID {
		t.Fatalf("resend: %+v %v", got, err)
	}
	_, _, _ = s.NewsletterAction(ctx, b.ID, nlToken(t, s, b), booking.NewsletterConfirm)
	if _, err := s.NewsletterResendBooking(ctx, venue, b.GuestKey); !errors.Is(err, booking.ErrNotPending) || booking.ErrorCode(err) != "wrong_state" {
		t.Fatalf("confirmed: %v", err)
	}
	if _, err := s.NewsletterResendBooking(ctx, venue, "0000000000000000000000ff"); !errors.Is(err, booking.ErrNotPending) {
		t.Fatalf("unknown guest: %v", err)
	}
}

func TestConsentProofSurvivesRoundTrips(t *testing.T) {
	s, mem, clock := setup(t, newsletterOn)
	clock.set(time.Date(2026, 12, 4, 10, 0, 0, 123456789, berlin)) // nanoseconds
	r := req("bowling", 4, 60, at(16, 0))
	r.Newsletter = true
	b, _ := s.Book(ctx, "schwarzlicht-insel", r)
	clock.add(1234567 * time.Nanosecond)
	if _, _, err := s.NewsletterAction(ctx, b.ID, nlToken(t, s, b), booking.NewsletterConfirm); err != nil {
		t.Fatal(err)
	}
	c := consentOf(t, s, b)
	// through JSON (backups, jsonb) and cut to microseconds (timestamp columns)
	raw, _ := json.Marshal(c)
	var back store.Consent
	_ = json.Unmarshal(raw, &back)
	at, ct := back.AskedAt.Truncate(time.Microsecond), back.ConfirmedAt.Truncate(time.Microsecond)
	back.AskedAt, back.ConfirmedAt = at, &ct
	if ok, err := s.ConsentValid(ctx, "schwarzlicht-insel", &back); !ok || err != nil {
		t.Fatalf("proof lost in a round trip: %v", err)
	}
	// copying the proof to another address or venue doesn't work
	other := back
	other.Email = "someone@example.com"
	if ok, _ := s.ConsentValid(ctx, "schwarzlicht-insel", &other); ok {
		t.Fatal("proof works for another address")
	}
	if ok, _ := s.ConsentValid(ctx, "another-venue", &back); ok {
		t.Fatal("proof works at another venue")
	}
	_ = mem
}
