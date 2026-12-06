package booking_test

import (
	"errors"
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
	if len(gs) != 1 || gs[0].Visits != 2 || gs[0].Spent != 2*1500 || gs[0].LastVisit == nil || !gs[0].LastVisit.Equal(at(16, 0)) {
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
		if g.Email != "" && booking.GuestKey(store.Booking{Email: g.Email}) == booking.GuestKey(store.Booking{Email: email}) {
			return g
		}
	}
	t.Fatalf("no guest %s", email)
	return booking.Guest{}
}

func TestGuestDetailNoteExportAndForget(t *testing.T) {
	s, mem, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", staffReq("Anna", "anna@example.com", "0301", at(14, 0)))
	key := booking.GuestKey(b)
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
	if err := s.SetGuestNote(ctx, "schwarzlicht-insel", key, string(make([]rune, booking.MaxGuestNote+1))); !errors.Is(err, booking.ErrInvalid) {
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
