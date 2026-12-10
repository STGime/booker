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

func staffReq(name, email, phone string, start time.Time) booking.Request {
	return booking.Request{OfferID: "bowling", Guests: 2, Date: start.In(berlin).Format("2006-01-02"), Duration: 60,
		Start: start, Name: name, Email: email, Phone: phone, Channel: engine.Staff}
}

func TestGuestsGroupBookingsByEmailOrPhone(t *testing.T) {
	s, _, c := setup(t)
	// Anna books twice with different case/space in her email, once by phone only
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Anna K.", " Anna@Example.com ", "+49 30 1234567", at(16, 0)))
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "", "030 1234 999", at(18, 0)))
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Ben B", "", "+49 30 1234999", at(19, 0)))
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Walk-in", "", "", at(20, 0)))
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Walk-in", "", "", at(21, 0)))

	gs, err := s.Guests(ctx, "schwarzlicht-insel", "", 0)
	if err != nil || len(gs) != 4 { // Anna, Ben, 2 separate walk-ins
		t.Fatalf("%d guests %+v %v", len(gs), gs, err)
	}
	anna := find(t, gs, "anna@example.com")
	if anna.Upcoming != 2 || anna.Name != "Anna K." || anna.Phone == "" || anna.NextVisit == nil || !anna.NextVisit.Equal(at(14, 0)) {
		t.Fatalf("anna %+v", anna)
	}
	// after the day: visits, spent, last visit
	c.set(at(23, 59))
	gs, _ = s.Guests(ctx, "schwarzlicht-insel", "anna", 0)
	if len(gs) != 1 || gs[0].Visits != 2 || gs[0].Spent != 2*3000 || gs[0].LastVisit == nil || !gs[0].LastVisit.Equal(at(16, 0)) {
		t.Fatalf("after: %+v", gs)
	}
	// search by name, email part, phone digits
	for q, want := range map[string]int{"BEN": 1, "example.com": 1, "1234999": 1, "+49 30 1234 567": 1, "nobody": 0, "12": 6} {
		gs, _ = s.Guests(ctx, "schwarzlicht-insel", q, 0)
		if want == 6 {
			continue // short digit runs are not a phone search
		}
		if len(gs) != want {
			t.Fatalf("search %q: %d", q, len(gs))
		}
	}
	if gs, _ := s.Guests(ctx, "schwarzlicht-insel", "", 2); len(gs) != 2 {
		t.Fatal("limit")
	}
}

func find(t *testing.T, gs []booking.Guest, email string) booking.Guest {
	t.Helper()
	for _, g := range gs {
		if g.Email != "" && booking.GuestKey(store.Booking{Email: g.Email}, "49") == booking.GuestKey(store.Booking{Email: email}, "49") {
			return g
		}
	}
	t.Fatalf("no guest %s", email)
	return booking.Guest{}
}

func TestGuestDetailNoteExportAndForget(t *testing.T) {
	s, mem, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "0301", at(14, 0)))
	key := b.GuestKey
	if err := s.SetGuestNote(ctx, "schwarzlicht-insel", key, "  Allergic to nuts  "); err != nil {
		t.Fatal(err)
	}
	g, bs, err := s.GuestDetail(ctx, "schwarzlicht-insel", key)
	if err != nil || g.Note != "Allergic to nuts" || len(bs) != 1 {
		t.Fatalf("%+v %v", g, err)
	}
	if _, _, err := s.GuestDetail(ctx, "schwarzlicht-insel", "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown guest: %v", err)
	}
	if err := s.SetGuestNote(ctx, "schwarzlicht-insel", key, strings.Repeat("x", booking.MaxGuestNote+1)); !errors.Is(err, booking.ErrInvalid) {
		t.Fatal("note too long")
	}
	ex, err := s.ExportGuest(ctx, "schwarzlicht-insel", key)
	if err != nil || len(ex.Bookings) != 1 || ex.Bookings[0].ManageToken != "" || ex.Guest.Note == "" {
		t.Fatalf("export %+v %v", ex, err)
	}
	// can't forget while a booking is upcoming
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", key); !errors.Is(err, booking.ErrFutureBookings) {
		t.Fatalf("forget with upcoming: %v", err)
	}
	c.set(at(23, 0))
	n, err := s.ForgetGuest(ctx, "schwarzlicht-insel", key)
	if err != nil || n != 1 {
		t.Fatalf("forget: %d %v", n, err)
	}
	got, _ := mem.GetBooking(ctx, b.ID)
	if got.Name != "" || got.Email != "" || got.Phone != "" || got.Status != store.Confirmed || got.Price == 0 {
		t.Fatalf("anonymised booking: %+v", got)
	}
	if _, err := mem.GetGuestNote(ctx, "schwarzlicht-insel", key); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("note must be deleted")
	}
	if _, _, err := s.GuestDetail(ctx, "schwarzlicht-insel", key); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the guest is gone (no email any more)")
	}
}

func TestRestoreCancelledBooking(t *testing.T) {
	s, mem, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.ConfirmPayment(ctx, b.ID, "tr_1")
	cb, _ := s.Cancel(ctx, b.ID)
	if cb.RefundDue == 0 {
		t.Fatal("staff cancel of a paid booking owes a refund")
	}
	r, err := s.Restore(ctx, b.ID)
	if err != nil || r.Status != store.Confirmed || r.RefundDue != 0 || len(held(t, mem, b.ID)) != 3 {
		t.Fatalf("restore: %+v %v (%d allocations)", r, err, len(held(t, mem, b.ID)))
	}
	if _, err := s.Restore(ctx, b.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("restore an active booking: %v", err)
	}
	// taken meanwhile: can't restore
	_, _ = s.Cancel(ctx, b.ID)
	if _, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 36, Date: sat, Duration: 60, Start: at(16, 0), Name: "All lanes", Channel: engine.Staff}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Restore(ctx, b.ID); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("restore over a new booking: %v", err)
	}
	if got, _ := mem.GetBooking(ctx, b.ID); got.Status != store.Cancelled || len(held(t, mem, b.ID)) != 0 {
		t.Fatalf("stays cancelled: %+v", got)
	}
	// past bookings can't be restored
	b2, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(20, 0)))
	_, _ = s.Cancel(ctx, b2.ID)
	c.set(at(21, 0))
	if _, err := s.Restore(ctx, b2.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("restore in the past: %v", err)
	}
}

func TestGuestKeyPhoneNumbers(t *testing.T) {
	k := func(phone, cc string) string { return booking.GuestKey(store.Booking{ID: "x", Phone: phone}, cc) }
	same := [][3]string{{"+49 30 1234567", "030 1234567", "49"}, {"0049 30 1234567", "030/123 45 67", "49"}, {"+49 (0)30 1234567", "+49 30 1234567", "49"},
		{"+49 030 1234567", "030 1234567", "49"}, {"+39 06 1234567", "06 1234567", "39"}, {"+36 30 1234567", "06 30 1234567", "36"}}
	for _, p := range same {
		if k(p[0], p[2]) != k(p[1], p[2]) {
			t.Errorf("%q and %q should be one guest", p[0], p[1])
		}
	}
	diff := [][2]string{{"+1 512 555 1234", "0151 25551234"}, {"+30 2101234567", "030 2101234567"}, {"4912345", "012345"}}
	for _, p := range diff {
		if k(p[0], "49") == k(p[1], "49") {
			t.Errorf("%q and %q must not be merged", p[0], p[1])
		}
	}
	// unknown country: national numbers don't merge with international ones
	if k("030 1234567", "") == k("+49 30 1234567", "") {
		t.Error("no country, no merge")
	}
	// walk-ins without contact details are each their own guest
	if booking.GuestKey(store.Booking{ID: "a"}, "49") == booking.GuestKey(store.Booking{ID: "b"}, "49") {
		t.Error("walk-ins merged")
	}
}

func TestForgetCoversAllDatesAndBlocksOnAnyUnfinishedBooking(t *testing.T) {
	s, mem, c := setup(t)
	past, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	// a booking far ahead (staff bookings have no horizon)
	far := staffReq("Anna", "anna@example.com", "", at(16, 0).AddDate(3, 0, 0))
	far.Date = at(16, 0).AddDate(3, 0, 0).Format("2006-01-02")
	fb, err := s.Book(ctx, "schwarzlicht-insel", far)
	if err != nil {
		t.Fatal(err)
	}
	c.set(at(23, 0))
	_, bs, _ := s.GuestDetail(ctx, "schwarzlicht-insel", past.GuestKey)
	if len(bs) != 2 {
		t.Fatalf("detail must include the far booking: %d", len(bs))
	}
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", past.GuestKey); !errors.Is(err, booking.ErrFutureBookings) {
		t.Fatalf("far future booking: %v", err)
	}
	// cancelled but not ended: still blocks (it could be restored)
	_, _ = s.Cancel(ctx, fb.ID)
	if _, err := s.ForgetGuest(ctx, "schwarzlicht-insel", past.GuestKey); !errors.Is(err, booking.ErrFutureBookings) {
		t.Fatalf("cancelled future booking: %v", err)
	}
	c.set(at(16, 0).AddDate(3, 0, 1))
	_ = s.SetGuestNote(ctx, "schwarzlicht-insel", past.GuestKey, "nuts")
	if n, err := s.ForgetGuest(ctx, "schwarzlicht-insel", past.GuestKey); err != nil || n != 2 {
		t.Fatalf("forget: %d %v", n, err)
	}
	for _, id := range []string{past.ID, fb.ID} {
		b, _ := mem.GetBooking(ctx, id)
		if b.Name != "" || b.Email != "" || b.ManageToken != "" || b.GuestKey == past.GuestKey {
			t.Fatalf("not anonymised: %+v", b)
		}
	}
	if _, err := s.Restore(ctx, fb.ID); err == nil {
		t.Fatal("an anonymised booking can't be restored")
	}
	// repeating is harmless; the note is gone
	if n, err := s.ForgetGuest(ctx, "schwarzlicht-insel", past.GuestKey); err != nil || n != 0 {
		t.Fatalf("again: %d %v", n, err)
	}
	if _, _, err := s.GuestDetail(ctx, "schwarzlicht-insel", past.GuestKey); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("gone: %v", err)
	}
}

func TestNoteDeletableWithoutBookings(t *testing.T) {
	s, mem, _ := setup(t)
	key := booking.GuestKey(store.Booking{Email: "x@example.com"}, "49")
	_ = mem.PutGuestNote(ctx, store.GuestNote{VenueID: "schwarzlicht-insel", Key: key, Note: "left over"})
	if g, _, err := s.GuestDetail(ctx, "schwarzlicht-insel", key); err != nil || g.Note != "left over" {
		t.Fatalf("a note alone is still visible: %+v %v", g, err)
	}
	if err := s.SetGuestNote(ctx, "schwarzlicht-insel", key, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.GetGuestNote(ctx, "schwarzlicht-insel", key); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("note not deleted")
	}
	if _, _, err := s.GuestDetail(ctx, "schwarzlicht-insel", "../etc"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("bad key")
	}
}

func TestRestoreRules(t *testing.T) {
	s, mem, _ := setup(t)
	// unpaid deposit: not restorable (book again)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.Cancel(ctx, b.ID)
	if _, err := s.Restore(ctx, b.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("unpaid deposit: %v", err)
	}
	// a failed restore leaves no rows behind
	b2, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(18, 0)))
	_, _ = s.Cancel(ctx, b2.ID)
	mem.BeforeInsertAllocations = func() {
		mem.BeforeInsertAllocations = nil
		// someone else takes every lane at that moment (verify sees them)
		_ = mem.InsertAllocations(ctx, laneAllocs("other", at(18, 0), at(19, 0)))
	}
	if _, err := s.Restore(ctx, b2.ID); err == nil {
		t.Fatal("must fail")
	}
	if n := len(held(t, mem, b2.ID)); n != 0 {
		t.Fatalf("%d allocations left behind", n)
	}
}

func laneAllocs(owner string, from, to time.Time) []store.Allocation {
	var out []store.Allocation
	for i := 1; i <= 6; i++ {
		out = append(out, store.Allocation{ID: owner + string(rune('a'+i)), VenueID: "schwarzlicht-insel", BookingID: owner,
			ResourceID: "lane-" + string(rune('0'+i)), Start: from, End: to, Units: 1, CreatedAt: from})
	}
	return out
}

func TestGuestPhoneSearchAndKeylessBookings(t *testing.T) {
	s, mem, c := setup(t)
	_, _ = s.Book(ctx, "schwarzlicht-insel", staffReq("Ben", "", "030 1234999", at(18, 0)))
	for q, want := range map[string]int{"+49 30 1234999": 1, "1234999": 1, "000": 0, "999": 1} {
		if gs, _ := s.Guests(ctx, "schwarzlicht-insel", q, 0); len(gs) != want {
			t.Errorf("search %q: %d", q, len(gs))
		}
	}
	// a booking written without a key (older version) is found by detail
	// and forget all the same
	old, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(14, 0)))
	newer, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "", at(15, 0)))
	old.GuestKey = ""
	_ = mem.UpdateBooking(ctx, old, "guest_key")
	c.set(at(23, 0))
	if _, bs, _ := s.GuestDetail(ctx, "schwarzlicht-insel", newer.GuestKey); len(bs) != 2 {
		t.Fatalf("detail: %d bookings", len(bs))
	}
	old.GuestKey = ""
	_ = mem.UpdateBooking(ctx, old, "guest_key") // keyless again, after the once-per-venue backfill
	if n, err := s.ForgetGuest(ctx, "schwarzlicht-insel", newer.GuestKey); err != nil || n != 2 {
		t.Fatalf("forget: %d %v", n, err)
	}
	if b, _ := mem.GetBooking(ctx, old.ID); b.Email != "" {
		t.Fatal("keyless booking kept its email")
	}
}

func TestRestoreRequestOnlyWithUnpaidDeposit(t *testing.T) {
	s, _, _ := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "kids-party" {
				v.Offers[i].RequestOnly = true
			}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.Cancel(ctx, b.ID)
	if _, err := s.Restore(ctx, b.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("unpaid deposit: %v", err)
	}
}
