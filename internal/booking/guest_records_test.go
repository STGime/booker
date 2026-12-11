package booking_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

const venue = "schwarzlicht-insel"

func TestGuestRecordAndCreate(t *testing.T) {
	s, _, _ := setup(t)
	b, _ := s.Book(ctx, venue, req("bowling", 4, 60, at(16, 0)))
	g, err := s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{Salutation: "mr", Company: " Kegelclub Nord ", Street: "Hauptstr. 1", Zip: "10115", City: "Berlin", Phone2: "0171 555"})
	if err != nil || g.Company != "Kegelclub Nord" || g.Profile == nil || g.Profile.City != "Berlin" || g.Name != "Stefan" {
		t.Fatalf("record: %+v %v", g, err)
	}
	// the note is kept separately; clearing it keeps the record
	if err := s.SetGuestNote(ctx, venue, b.GuestKey, "likes lane 3"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGuestNote(ctx, venue, b.GuestKey, ""); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := s.GuestDetail(ctx, venue, b.GuestKey); g.Profile == nil || g.Profile.Zip != "10115" || g.Note != "" {
		t.Fatalf("after clearing the note: %+v", g)
	}
	// search finds the company and the second phone
	for _, q := range []string{"kegelclub", "0171555"} {
		if gs, _ := s.Guests(ctx, venue, q, 0); len(gs) != 1 || gs[0].Key != b.GuestKey {
			t.Errorf("search %q: %+v", q, gs)
		}
	}
	for name, p := range map[string]store.GuestProfile{"salutation": {Salutation: "dr"}, "email": {Email: "nope"}, "long": {City: strings.Repeat("x", 201)}} {
		if _, err := s.SetGuestProfile(ctx, venue, b.GuestKey, p); !errors.Is(err, booking.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// line breaks and markup are cleaned away, not stored
	if p, err := s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{Street: "a\nb", City: "<b>Berlin</b>"}); err != nil || p.Profile == nil || p.Profile.Street != "a b" || p.Profile.City != "Berlin" {
		t.Errorf("cleaned: %+v %v", p, err)
	}

	// a club created by hand, before its first booking
	club, err := s.CreateGuest(ctx, venue, store.GuestProfile{Name: "Bowlingclub Süd", Email: "Club@Example.com", Phone: "030 123456"}, "Tuesdays")
	if err != nil || club.Name != "Bowlingclub Süd" || club.Note != "Tuesdays" || club.Visits != 0 {
		t.Fatalf("create: %+v %v", club, err)
	}
	if gs, _ := s.Guests(ctx, venue, "süd", 0); len(gs) != 1 {
		t.Fatalf("listed: %+v", gs)
	}
	// their first booking joins the record
	r := req("bowling", 6, 60, at(18, 0))
	r.Email = "club@example.com"
	cb, _ := s.Book(ctx, venue, r)
	if cb.GuestKey != club.Key {
		t.Fatalf("booking key %s, guest %s", cb.GuestKey, club.Key)
	}
	if _, err := s.CreateGuest(ctx, venue, store.GuestProfile{Name: "Again", Email: "club@example.com"}, ""); !errors.Is(err, booking.ErrGuestExists) {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := s.CreateGuest(ctx, venue, store.GuestProfile{City: "Berlin"}, ""); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("nameless: %v", err)
	}
}

func TestMergeGuests(t *testing.T) {
	s, _, _ := setup(t)
	byMail := req("bowling", 4, 60, at(16, 0))
	a, _ := s.Book(ctx, venue, byMail)
	byPhone := req("bowling", 4, 60, at(18, 0))
	byPhone.Email, byPhone.Phone, byPhone.Channel = "", "0170 1234567", engine.Staff
	b, _ := s.Book(ctx, venue, byPhone)
	if a.GuestKey == b.GuestKey {
		t.Fatal("expected two guests")
	}
	_, _ = s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{Company: "ACME", Phone2: "089 1"})
	_ = s.SetGuestNote(ctx, venue, b.GuestKey, "VIP")
	_ = s.SetGuestNote(ctx, venue, a.GuestKey, "regular")
	g, err := s.MergeGuests(ctx, venue, a.GuestKey, b.GuestKey)
	if err != nil || g.Upcoming != 2 || g.Company != "ACME" || g.Note != "regular\n\nVIP" || g.Phone != "0170 1234567" {
		t.Fatalf("merged: %+v %v", g, err)
	}
	if _, _, err := s.GuestDetail(ctx, venue, b.GuestKey); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old guest still there: %v", err)
	}
	if gs, _ := s.Guests(ctx, venue, "", 0); len(gs) != 1 {
		t.Fatalf("list after merge: %+v", gs)
	}
	// a later booking with the phone only lands with the merged guest
	again := req("bowling", 2, 60, at(20, 0))
	again.Email, again.Phone, again.Channel = "", "+49 170 1234567", engine.Staff
	nb, _ := s.Book(ctx, venue, again)
	if nb.GuestKey != a.GuestKey {
		t.Fatalf("new booking went to %s, want %s", nb.GuestKey, a.GuestKey)
	}
	// merging into a third guest follows the chain
	third := booking.Request{OfferID: "minigolf", Guests: 2, Date: sat, Duration: 45, Start: at(15, 0), Name: "Third", Email: "t@example.com", Channel: engine.Staff}
	c, _ := s.Book(ctx, venue, third)
	if _, err := s.MergeGuests(ctx, venue, c.GuestKey, a.GuestKey); err != nil {
		t.Fatal(err)
	}
	nb2, _ := s.Book(ctx, venue, booking.Request{OfferID: "minigolf", Guests: 2, Date: sat, Duration: 45, Start: at(17, 0), Name: "P", Phone: "0170 1234567", Channel: engine.Staff})
	if nb2.GuestKey != c.GuestKey {
		t.Fatalf("chain: %s want %s", nb2.GuestKey, c.GuestKey)
	}
	if _, err := s.MergeGuests(ctx, venue, c.GuestKey, c.GuestKey); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("self merge: %v", err)
	}
}

// Forgetting a guest also erases everyone merged into them, also after a
// backup from before the merge is restored, and leaves no pointer behind.
func TestForgetMergedGuest(t *testing.T) {
	s, mem, c := setup(t)
	a, _ := s.Book(ctx, venue, staffReq("Anna", "anna@example.com", "", at(14, 0)))
	b, _ := s.Book(ctx, venue, staffReq("Anna W.", "", "0170 1234567", at(16, 0)))
	_, _ = s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{Street: "Secret 1"})
	info, _ := s.CreateBackup(ctx, venue, "manual")
	data, _ := s.BackupFile(ctx, venue, info.Name)
	if _, err := s.MergeGuests(ctx, venue, a.GuestKey, b.GuestKey); err != nil {
		t.Fatal(err)
	}
	// a booking that still carries the old key (another instance, before it saw the merge)
	late, _ := s.Book(ctx, venue, staffReq("Anna W.", "", "0170 1234567", at(18, 0)))
	late.GuestKey = b.GuestKey
	_ = mem.UpdateBooking(ctx, late, "guest_key")

	c.set(at(23, 0)) // all visits are over
	if n, err := s.ForgetGuest(ctx, venue, a.GuestKey); err != nil || n != 3 {
		t.Fatalf("forget: %d %v", n, err)
	}
	if _, err := s.Store.GetGuestNote(ctx, venue, b.GuestKey); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pointer left: %v", err)
	}
	check := func(when string) {
		bs, _ := mem.Bookings(ctx, venue, store.AllFrom, store.AllTo)
		for _, x := range bs {
			if x.Phone != "" || x.Email != "" || x.Name != "" {
				t.Fatalf("%s: personal data left: %+v", when, x)
			}
		}
		ns, _ := mem.GuestNotes(ctx, venue)
		if len(ns) != 0 {
			t.Fatalf("%s: notes left: %+v", when, ns)
		}
	}
	check("after forget")
	if _, err := s.RestoreBackup(ctx, venue, data); err != nil {
		t.Fatal(err)
	}
	check("after restoring the backup from before the merge")
}

// A merge that stopped after writing the pointer completes when repeated.
func TestMergeResumes(t *testing.T) {
	s, mem, _ := setup(t)
	a, _ := s.Book(ctx, venue, staffReq("Anna", "anna@example.com", "", at(14, 0)))
	b, _ := s.Book(ctx, venue, staffReq("Anna W.", "", "0170 1234567", at(16, 0)))
	// the pointer was written, the bookings not yet moved
	_ = mem.PutGuestNote(ctx, store.GuestNote{VenueID: venue, Key: b.GuestKey, MergedInto: a.GuestKey})
	g, err := s.MergeGuests(ctx, venue, a.GuestKey, b.GuestKey)
	if err != nil || g.Upcoming != 2 {
		t.Fatalf("resume: %+v %v", g, err)
	}
	if got, _ := mem.GetBooking(ctx, b.ID); got.GuestKey != a.GuestKey {
		t.Fatalf("booking not moved: %s", got.GuestKey)
	}
	// an update never un-merges a row
	_ = mem.PutGuestNote(ctx, store.GuestNote{VenueID: venue, Key: b.GuestKey, Note: "stale write"})
	if n, _ := mem.GetGuestNote(ctx, venue, b.GuestKey); n.MergedInto != a.GuestKey {
		t.Fatal("stale write cleared the pointer")
	}
}

// A guest created by hand gets a new email: their key follows, so the
// bookings with the new email join them.
func TestManualGuestNewEmail(t *testing.T) {
	s, _, _ := setup(t)
	g, err := s.CreateGuest(ctx, venue, store.GuestProfile{Name: "Kegelclub", Email: "old@example.com"}, "")
	if err != nil {
		t.Fatal(err)
	}
	ng, err := s.SetGuestProfile(ctx, venue, g.Key, store.GuestProfile{Name: "Kegelclub", Email: "new@example.com"})
	if err != nil || ng.Key == g.Key || ng.Email != "new@example.com" {
		t.Fatalf("moved: %+v %v", ng, err)
	}
	b, _ := s.Book(ctx, venue, staffReq("KC", "new@example.com", "", at(14, 0)))
	if b.GuestKey != ng.Key {
		t.Fatalf("booking key %s, want %s", b.GuestKey, ng.Key)
	}
	if gs, _ := s.Guests(ctx, venue, "kegelclub", 0); len(gs) != 1 {
		t.Fatalf("list: %+v", gs)
	}
	// the email of another guest is refused
	other, _ := s.Book(ctx, venue, staffReq("Other", "other@example.com", "", at(16, 0)))
	if _, err := s.SetGuestProfile(ctx, venue, ng.Key, store.GuestProfile{Name: "Kegelclub", Email: "other@example.com"}); !errors.Is(err, booking.ErrGuestExists) {
		t.Fatalf("taken email: %v (other %s)", err, other.GuestKey)
	}
}

// UC: staff correct a guest's phone number; it is corrected on the
// guest's bookings (day plan, exports) and the guest stays one guest.
func TestCorrectGuestPhone(t *testing.T) {
	s, mem, c := setup(t)
	venue := "schwarzlicht-insel"
	b1, _ := s.Book(ctx, venue, staffReq("Lena", "lena@example.com", "0170 111", at(14, 0)))
	b2, _ := s.Book(ctx, venue, staffReq("Lena", "lena@example.com", "0170 111", at(16, 0)))
	c.add(time.Minute)
	g, err := s.SetGuestProfile(ctx, venue, b1.GuestKey, store.GuestProfile{Phone: "+49 176 000000"})
	if err != nil {
		t.Fatal(err)
	}
	if g.Phone != "+49 176 000000" || g.Key != b1.GuestKey {
		t.Fatalf("guest: %+v", g)
	}
	for _, id := range []string{b1.ID, b2.ID} {
		if b, _ := mem.GetBooking(ctx, id); b.Phone != "+49 176 000000" || b.GuestKey != b1.GuestKey {
			t.Fatalf("booking %s: %q %q", id, b.Phone, b.GuestKey)
		}
	}
	if _, err := s.SetGuestProfile(ctx, venue, b1.GuestKey, store.GuestProfile{Phone: "2234e5r65643"}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad phone: %v", err)
	}
	// new bookings check the phone too
	if _, err := s.Book(ctx, venue, staffReq("Max", "max@example.com", "call me", at(18, 0))); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("booking with a bad phone: %v", err)
	}
}

// UC: staff correct a guest's name and email address (the form shows the
// current ones); the bookings carry them, a new address moves the guest to
// its key, an address another guest has is refused (merge instead).
func TestCorrectGuestNameEmail(t *testing.T) {
	s, mem, c := setup(t)
	venue := "schwarzlicht-insel"
	b1, _ := s.Book(ctx, venue, staffReq("Paul Richter", "paul@example.com", "0170 111", at(14, 0)))
	b2, _ := s.Book(ctx, venue, staffReq("Paul Richter", "paul@example.com", "0170 111", at(16, 0)))
	c.add(time.Minute)
	// unchanged name and address sent back with an address: nothing moves
	g, err := s.SetGuestProfile(ctx, venue, b1.GuestKey, store.GuestProfile{Name: "Paul Richter", Email: "paul@example.com", City: "Berlin"})
	if err != nil || g.Key != b1.GuestKey || g.Profile == nil || g.Profile.Name != "" || g.Profile.Email != "" || g.Profile.City != "Berlin" {
		t.Fatalf("unchanged: %+v %v", g, err)
	}
	// a corrected name: on the bookings, not as an override
	g, err = s.SetGuestProfile(ctx, venue, b1.GuestKey, store.GuestProfile{Name: "Paul Richter-Lang", Email: "paul@example.com", City: "Berlin"})
	if err != nil || g.Name != "Paul Richter-Lang" || g.Key != b1.GuestKey || g.Profile.Name != "" {
		t.Fatalf("name: %+v %v", g, err)
	}
	// a new address: bookings and record move to its key
	g, err = s.SetGuestProfile(ctx, venue, b1.GuestKey, store.GuestProfile{Name: "Paul Richter-Lang", Email: "p.richter@example.com", City: "Berlin"})
	if err != nil || g.Email != "p.richter@example.com" || g.Key == b1.GuestKey || g.Profile == nil || g.Profile.City != "Berlin" || g.Upcoming != 2 {
		t.Fatalf("email: %+v %v", g, err)
	}
	for _, id := range []string{b1.ID, b2.ID} {
		if b, _ := mem.GetBooking(ctx, id); b.Email != "p.richter@example.com" || b.Name != "Paul Richter-Lang" || b.GuestKey != g.Key {
			t.Fatalf("booking %s: %+v", id, b)
		}
	}
	// one guest, under the new key
	if gs, _ := s.Guests(ctx, venue, "richter", 0); len(gs) != 1 || gs[0].Key != g.Key {
		t.Fatalf("listed once: %+v", gs)
	}
	// another guest's address: refused, nothing changed
	o, _ := s.Book(ctx, venue, staffReq("Ola", "ola@example.com", "0170 222", at(18, 0)))
	var ex booking.GuestExistsError
	if _, err := s.SetGuestProfile(ctx, venue, g.Key, store.GuestProfile{Email: "OLA@example.com"}); !errors.As(err, &ex) || ex.Key != o.GuestKey {
		t.Fatalf("taken address: %v", err)
	}
	if b, _ := mem.GetBooking(ctx, b1.ID); b.Email != "p.richter@example.com" {
		t.Fatalf("changed anyway: %+v", b)
	}
	if _, err := s.SetGuestProfile(ctx, venue, g.Key, store.GuestProfile{Email: "nope"}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad address: %v", err)
	}
}
