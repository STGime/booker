package booking_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

const sat = "2026-12-05"

func at(hh, mm int) time.Time { return time.Date(2026, 12, 5, hh, mm, 0, 0, berlin) }

type clock struct{ t atomic.Int64 }

func (c *clock) now() time.Time      { return time.Unix(0, c.t.Load()) }
func (c *clock) set(t time.Time)     { c.t.Store(t.UnixNano()) }
func (c *clock) add(d time.Duration) { c.t.Add(int64(d)) }

func setup(t *testing.T, mut ...func(*engine.Venue)) (*booking.Service, *store.Memory, *clock) {
	t.Helper()
	mem := store.NewMemory()
	s := booking.New(mem)
	c := &clock{}
	c.set(time.Date(2026, 12, 4, 10, 0, 0, 0, berlin))
	s.Now = c.now
	v := fixture.Schwarzlicht()
	for _, m := range mut {
		m(&v)
	}
	if err := s.SetVenue(context.Background(), v); err != nil {
		t.Fatal(err)
	}
	return s, mem, c
}

func lanesOnly(n int) func(*engine.Venue) {
	return func(v *engine.Venue) {
		var rs []engine.Resource
		kept := 0
		for _, r := range v.Resources {
			if r.TypeID == "lane" {
				if kept == n {
					continue
				}
				kept++
			}
			rs = append(rs, r)
		}
		v.Resources = rs
		for i := range v.Offers {
			if v.Offers[i].MaxGuests > 6*n {
				v.Offers[i].MaxGuests = 6 * n
			}
		}
	}
}

func req(offer string, guests int, dur engine.Minutes, start time.Time) booking.Request {
	r := booking.Request{OfferID: offer, Guests: guests, Date: sat, Duration: dur, Start: start,
		Name: "Stefan", Email: "stefan@example.com", Lang: "de", Channel: engine.Online}
	if offer == "kids-party" { // offer with kids/adult prices: say who is who
		r.Selection = engine.Selection{Categories: map[string]int{"kids": guests}}
	}
	return r
}

var ctx = context.Background()

// UC: book a party package in one booking — the real birthday case.
func TestBirthdayIsOneBookingWithAllResources(t *testing.T) {
	s, mem, c := setup(t)
	b, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != store.PendingPayment || b.Deposit != 5000 || b.HoldExpires == nil {
		t.Fatalf("deposit offer must be held pending payment: %+v", b)
	}
	if !b.HoldExpires.Equal(c.now().Add(15 * time.Minute)) {
		t.Fatalf("hold %v", b.HoldExpires)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 3 {
		t.Fatalf("want table + 2 lanes = 3 allocations, got %d", len(as))
	}
	for _, a := range as {
		if a.BookingID != b.ID {
			t.Fatal("allocation not linked to the single booking")
		}
	}
	if b.ManageToken == "" || len(b.ManageToken) < 32 {
		t.Fatal("manage token missing")
	}
}

func TestFullyBookedLanesAreNotOffered(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 12, 120, at(16, 0))); err != nil {
		t.Fatal(err)
	}
	opts, err := s.Availability(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 4, Date: sat, Duration: 60, Channel: engine.Online})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range opts {
		if h := o.Start.Hour(); h == 16 || h == 17 {
			t.Fatalf("%d:00 offered although both lanes are booked", h)
		}
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(17, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("want unavailable, got %v", err)
	}
}

// UC: two concurrent guests can never both get the same lane.
func TestConcurrentBookingsNeverDoubleBook(t *testing.T) {
	s, mem, _ := setup(t, lanesOnly(1))
	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0))); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Fatalf("%d bookings succeeded for one lane", ok.Load())
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 1 {
		t.Fatalf("%d allocations stored", len(as))
	}
}

// Another process (other API instance) writes a conflicting allocation between
// our check and our write. Verify-after-write must detect it and roll back.
func TestVerifyAfterWriteRollsBackOnCrossProcessRace(t *testing.T) {
	s, mem, c := setup(t, lanesOnly(1))
	mem.BeforeInsertAllocations = func() {
		mem.BeforeInsertAllocations = nil
		_ = mem.InsertAllocations(ctx, []store.Allocation{{
			ID: "other", VenueID: "schwarzlicht-insel", BookingID: "other-booking", ResourceID: "lane-1",
			Start: at(16, 0), End: at(17, 0), Units: 1, CreatedAt: c.now().Add(-time.Second),
		}})
	}
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 1 || as[0].ID != "other" {
		t.Fatalf("our allocations must be rolled back, got %+v", as)
	}
	_ = b
}

// If two writers in different processes see each other, the one verifying
// backs off regardless of timestamps (the other one does the same in its own
// verify). Safety over availability: never two winners.
func TestVerifyBacksOffOnAnyConflict(t *testing.T) {
	s, mem, c := setup(t, lanesOnly(1))
	mem.BeforeInsertAllocations = func() {
		mem.BeforeInsertAllocations = nil
		_ = mem.InsertAllocations(ctx, []store.Allocation{{
			ID: "later", VenueID: "schwarzlicht-insel", BookingID: "later-booking", ResourceID: "lane-1",
			Start: at(16, 0), End: at(17, 0), Units: 1, CreatedAt: c.now().Add(time.Second),
		}})
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("must back off when a conflicting row is visible: %v", err)
	}
}

// UC: hold slots during checkout; expired holds are released.
func TestExpiredHoldFreesSlot(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("held lanes must block: %v", err)
	}
	c.add(16 * time.Minute)
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0))); err != nil {
		t.Fatalf("hold expired, slot must be free: %v", err)
	}
}

// UC: deposit paid → booking confirmed only on paid webhook, allocations permanent.
func TestPaymentConfirmsAndMakesPermanent(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	c.add(5 * time.Minute)
	b, err := s.ConfirmPayment(ctx, b.ID, "tr_123")
	if err != nil || b.Status != store.Confirmed || b.HoldExpires != nil || b.PaymentID != "tr_123" {
		t.Fatalf("confirm: %+v %v", b, err)
	}
	c.add(time.Hour)
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatal("paid booking must keep its lanes after the hold time")
	}
	// idempotent webhook
	if _, err := s.ConfirmPayment(ctx, b.ID, "tr_123"); err != nil {
		t.Fatal(err)
	}
}

func TestLatePaymentAfterSlotTakenFails(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	c.add(20 * time.Minute)
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 12, 120, at(16, 0))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPayment(ctx, b.ID, "tr_late"); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("late payment for a taken slot must fail (refund), got %v", err)
	}
}

func TestLatePaymentWhenStillFreeSucceeds(t *testing.T) {
	s, _, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	c.add(20 * time.Minute)
	if b, err := s.ConfirmPayment(ctx, b.ID, "tr_late"); err != nil || b.Status != store.Confirmed {
		t.Fatalf("%+v %v", b, err)
	}
}

// UC: quick staff entry — same engine, no email needed, no online deposit.
func TestStaffBooking(t *testing.T) {
	s, _, _ := setup(t)
	r := req("kids-party", 9, 120, at(16, 0))
	r.Channel, r.Email = engine.Staff, ""
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if b.Status != store.Confirmed || b.Deposit != 0 {
		t.Fatalf("%+v", b)
	}
}

func TestOnlineBookingNeedsValidEmail(t *testing.T) {
	s, _, _ := setup(t)
	r := req("bowling", 2, 60, at(16, 0))
	r.Email = "not-an-email"
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	r = req("bowling", 2, 60, at(16, 0))
	r.Name = " "
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestRequestOnlyOffer(t *testing.T) {
	s, _, _ := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "bowling" {
				v.Offers[i].RequestOnly = true
			}
		}
	})
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if err != nil || b.Status != store.Requested {
		t.Fatalf("%+v %v", b, err)
	}
	if b, err = s.ConfirmRequest(ctx, b.ID); err != nil || b.Status != store.Confirmed {
		t.Fatalf("%+v %v", b, err)
	}
}

// UC: block resources; conflicts shown before saving; block affects availability.
func TestBlockConflictsAndAvailability(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	bk, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(17, 0)))
	_, conflicts, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{
		ResourceIDs: []string{"lane-1", "lane-2"}, Start: at(17, 0), End: at(18, 0), Reason: "Christmas party"})
	if !errors.Is(err, booking.ErrBlockOverlap) || len(conflicts) != 1 || conflicts[0].BookingID != bk.ID {
		t.Fatalf("want overlap with %s, got %v %+v", bk.ID, err, conflicts)
	}
	bl, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{
		ResourceIDs: []string{"lane-2"}, Start: at(18, 0), End: at(19, 0), Reason: "Christmas party"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 12, 60, at(18, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatal("2 lanes at 18:00 must fail while lane 2 is blocked")
	}
	if err := s.RemoveBlock(ctx, "schwarzlicht-insel", bl.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 12, 60, at(18, 0))); err != nil {
		t.Fatalf("block removed: %v", err)
	}
}

func TestBlockOnPoolTakesFullCapacity(t *testing.T) {
	s, _, _ := setup(t)
	if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{
		ResourceIDs: []string{"minigolf"}, Start: at(16, 0), End: at(17, 0)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("minigolf", 1, 45, at(16, 15))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatal("blocked course must not take bookings")
	}
}

func TestCancelFreesResources(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(1))
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if _, err := s.Cancel(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0))); err != nil {
		t.Fatalf("cancelled slot must be free: %v", err)
	}
}

func TestManageTokenRequired(t *testing.T) {
	s, _, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if _, err := s.GetByToken(ctx, b.ID, "wrong"); !errors.Is(err, booking.ErrForbidden) {
		t.Fatal("wrong token accepted")
	}
	if _, err := s.GetByToken(ctx, b.ID, ""); !errors.Is(err, booking.ErrForbidden) {
		t.Fatal("empty token accepted")
	}
	if got, err := s.GetByToken(ctx, b.ID, b.ManageToken); err != nil || got.ID != b.ID {
		t.Fatal(err)
	}
}

func TestDayViewHidesExpiredHoldsAndTokens(t *testing.T) {
	s, _, c := setup(t)
	held, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	r := req("bowling", 2, 60, at(12, 0))
	confirmed, _ := s.Book(ctx, "schwarzlicht-insel", r)
	c.add(30 * time.Minute)
	d, err := s.DayView(ctx, "schwarzlicht-insel", sat)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Bookings) != 1 || d.Bookings[0].ID != confirmed.ID {
		t.Fatalf("want only the confirmed booking, got %+v", d.Bookings)
	}
	if d.Bookings[0].ManageToken != "" {
		t.Fatal("manage token leaked to admin view")
	}
	for _, a := range d.Allocations {
		if a.BookingID == held.ID {
			t.Fatal("expired hold allocation in day view")
		}
	}
}

func TestSuggestAcrossService(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	_, _, _ = s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-2"}, Start: at(17, 0), End: at(18, 0)})
	alts, err := s.Suggest(ctx, "schwarzlicht-insel", engine.Query{OfferID: "kids-party", Guests: 9, Date: sat, Duration: 120, Channel: engine.Online}, at(16, 0), 3)
	if err != nil || len(alts) != 3 {
		t.Fatalf("%v %v", alts, err)
	}
	if alts[0].Start.Hour() != 15 {
		t.Fatalf("nearest alternative should be 15:00, got %s", alts[0].Start)
	}
}

// Regression: blocks must remove slots from availability, not only make the
// booking fail at write time.
func TestBlockRemovesSlotFromAvailability(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(1))
	if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-1"}, Start: at(16, 0), End: at(17, 0)}); err != nil {
		t.Fatal(err)
	}
	opts, err := s.Availability(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60, Channel: engine.Online})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range opts {
		if o.Start.Equal(at(16, 0)) {
			t.Fatal("blocked 16:00 offered")
		}
	}
}

// Review finding: a late payment must not resurrect a lane that was sold
// after the hold expired, even if other lanes are free.
func TestLatePaymentReallocatesInsteadOfResurrecting(t *testing.T) {
	s, mem, c := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0))) // table-1, lane-1, lane-2
	c.add(20 * time.Minute)
	other, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 120, at(16, 0))) // takes lane-1
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPayment(ctx, b.ID, "tr_late"); err != nil {
		t.Fatalf("lanes 2+3 are free, late payment should succeed: %v", err)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	perLane := map[string]int{}
	for _, a := range as {
		if a.Active(c.now()) {
			perLane[a.ResourceID]++
		}
		if a.BookingID == b.ID && a.ExpiresAt != nil {
			t.Fatal("paid booking still has expiring allocations")
		}
	}
	for r, n := range perLane {
		if n > 1 {
			t.Fatalf("%s double-booked (%d) — other booking %s", r, n, other.ID)
		}
	}
}

// Review finding: cancel then a (late) payment webhook must not confirm a
// booking without resources.
func TestPaymentAfterCancelIsRejected(t *testing.T) {
	s, _, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	if _, err := s.Cancel(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmPayment(ctx, b.ID, "tr_1"); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("got %v", err)
	}
}

// Review finding: deleting a "block" by a booking id must not free the booking.
func TestRemoveBlockOnlyDeletesBlocks(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if err := s.RemoveBlock(ctx, "schwarzlicht-insel", b.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 1 {
		t.Fatal("booking allocations deleted through the block endpoint")
	}
	bl, _, _ := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-5"}, Start: at(12, 0), End: at(13, 0)})
	if err := s.RemoveBlock(ctx, "other-venue", bl.ID); err == nil {
		t.Fatal("block removed through another venue")
	}
}

// Review finding: a cancelled request context must not leave rows behind.
func TestRollbackSurvivesCancelledContext(t *testing.T) {
	s, mem, c := setup(t, lanesOnly(1))
	cctx, cancel := context.WithCancel(ctx)
	mem.BeforeInsertAllocations = func() {
		mem.BeforeInsertAllocations = nil
		_ = mem.InsertAllocations(ctx, []store.Allocation{{ID: "x", VenueID: "schwarzlicht-insel", BookingID: "other", ResourceID: "lane-1",
			Start: at(16, 0), End: at(17, 0), Units: 1, CreatedAt: c.now()}})
		cancel()
	}
	if _, err := s.Book(cctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0))); err == nil {
		t.Fatal("expected failure")
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 1 {
		t.Fatalf("rollback incomplete: %d allocations", len(as))
	}
}

// UC: configure resources — removing a lane with future bookings needs
// confirmation; past bookings don't matter.
func TestUpdateVenueGuardsRemovedResources(t *testing.T) {
	s, _, _ := setup(t)
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0))); err != nil { // lane-1
		t.Fatal(err)
	}
	v := fixture.Schwarzlicht()
	var rs []engine.Resource
	for _, r := range v.Resources {
		if r.ID != "lane-1" {
			rs = append(rs, r)
		}
	}
	v.Resources = rs
	for i := range v.Offers {
		if v.Offers[i].MaxGuests > 24 {
			v.Offers[i].MaxGuests = 24
		}
	}
	orphans, err := s.UpdateVenue(ctx, v, false)
	if !errors.Is(err, booking.ErrConfigConflict) || len(orphans) != 1 || orphans[0].ResourceID != "lane-1" {
		t.Fatalf("want conflict on lane-1, got %v %+v", err, orphans)
	}
	if _, err := s.UpdateVenue(ctx, v, true); err != nil {
		t.Fatalf("force: %v", err)
	}
	e, _ := s.Engine(ctx, "schwarzlicht-insel")
	if _, ok := e.Resource("lane-1"); ok {
		t.Fatal("lane-1 still configured")
	}
	// Removing a lane without future bookings needs no confirmation.
	v2 := v
	v2.Resources = v.Resources[1:]
	if _, err := s.UpdateVenue(ctx, v2, false); err != nil {
		t.Fatalf("lane-2 has no bookings: %v", err)
	}
	// Invalid configs are rejected with a coded error.
	v3 := v2
	v3.Offers = append([]engine.Offer(nil), v2.Offers...)
	v3.Offers[0].MinGuests = 0
	_, err = s.UpdateVenue(ctx, v3, false)
	var ce *engine.ConfigError
	if !errors.Is(err, booking.ErrInvalid) || !errors.As(err, &ce) || ce.Code != "guest_range" {
		t.Fatalf("got %v", err)
	}
}

// UC: add-ons and kids/adult prices are priced upfront and stored as a snapshot.
func TestBookingStoresQuoteLines(t *testing.T) {
	s, _, _ := setup(t)
	r := req("kids-party", 9, 120, at(16, 0))
	r.Selection = engine.Selection{Categories: map[string]int{"kids": 7, "adults": 2}, AddOns: map[string]int{"snacks": 2, "drinks": 1}}
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	want := int64((7*1250+2*1590)*2 + 2*1490 + 9*290)
	if b.Price != want || len(b.Lines) != 4 || b.Selection.Categories["adults"] != 2 {
		t.Fatalf("price %d want %d, lines %+v", b.Price, want, b.Lines)
	}
	got, _ := s.Store.GetBooking(ctx, b.ID)
	if got.Price != want || len(got.Lines) != 4 {
		t.Fatalf("stored %+v", got)
	}
	bad := req("kids-party", 9, 120, at(18, 0))
	bad.Selection = engine.Selection{Categories: map[string]int{"kids": 5}}
	if _, err := s.Book(ctx, "schwarzlicht-insel", bad); !errors.Is(err, booking.ErrInvalid) || !errors.Is(err, engine.ErrSelection) {
		t.Fatalf("got %v", err)
	}
}

// Review finding: an online booking for an offer with categories must say
// which guests are in which category (no silent "all kids" default).
func TestOnlineBookingRequiresCategories(t *testing.T) {
	s, _, _ := setup(t)
	noCats := req("kids-party", 9, 120, at(16, 0))
	noCats.Selection = engine.Selection{}
	if _, err := s.Book(ctx, "schwarzlicht-insel", noCats); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("got %v", err)
	}
	staff := noCats
	staff.Channel = engine.Staff
	if b, err := s.Book(ctx, "schwarzlicht-insel", staff); err != nil || b.Selection.Categories["kids"] != 9 {
		t.Fatalf("staff may use the default category: %+v %v", b.Selection, err)
	}
}

func TestQuoteChecksOfferLimits(t *testing.T) {
	s, _, _ := setup(t)
	if _, err := s.Quote(ctx, "schwarzlicht-insel", "kids-party", 2, 120, engine.Selection{}); !errors.Is(err, engine.ErrGuests) {
		t.Fatalf("below min guests: %v", err)
	}
	if _, err := s.Quote(ctx, "schwarzlicht-insel", "kids-party", 9, 90, engine.Selection{}); !errors.Is(err, engine.ErrDuration) {
		t.Fatalf("duration not offered: %v", err)
	}
}

func allocsOf(t *testing.T, mem *store.Memory, bookingID string) []store.Allocation {
	t.Helper()
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 59).Add(4*time.Hour))
	var out []store.Allocation
	for _, a := range as {
		if a.BookingID == bookingID {
			out = append(out, a)
		}
	}
	return out
}

// UC: guest changes time/party size; re-runs availability atomically.
func TestChangeTimeKeepsSameLanes(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	// one hour later overlaps the old slot on the same lanes — must still work
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(17, 0), Channel: engine.Online})
	if err != nil {
		t.Fatal(err)
	}
	if !nb.Start.Equal(at(17, 0)) || !nb.End.Equal(at(19, 0)) || nb.ID != b.ID || nb.ManageToken != b.ManageToken {
		t.Fatalf("%+v", nb)
	}
	as := allocsOf(t, mem, b.ID)
	if len(as) != 3 {
		t.Fatalf("want 3 allocations, got %d", len(as))
	}
	ids := map[string]bool{}
	for _, a := range as {
		ids[a.ResourceID] = true
		if !a.Start.Equal(at(17, 0)) {
			t.Fatalf("old allocation left: %+v", a)
		}
	}
	if !ids["lane-1"] || !ids["lane-2"] || !ids["table-1"] {
		t.Fatalf("should keep the same resources: %v", ids)
	}
}

func TestChangeFailureKeepsOldBooking(t *testing.T) {
	s, mem, _ := setup(t, lanesOnly(2))
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 12, 60, at(18, 0))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Online}); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("want unavailable, got %v", err)
	}
	got, _ := s.Store.GetBooking(ctx, b.ID)
	as := allocsOf(t, mem, b.ID)
	if !got.Start.Equal(at(16, 0)) || len(as) != 1 || !as[0].Start.Equal(at(16, 0)) {
		t.Fatalf("old booking must stay: %+v %+v", got, as)
	}
	all, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(all) != 3 {
		t.Fatalf("temporary allocations left behind: %d", len(all))
	}
}

func TestChangePartySizeAndSelection(t *testing.T) {
	s, mem, _ := setup(t)
	r := req("kids-party", 9, 120, at(16, 0))
	r.Selection = engine.Selection{Categories: map[string]int{"kids": 9}}
	b, _ := s.Book(ctx, "schwarzlicht-insel", r)
	// 14 guests need 3 lanes; with categories the new split is required
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Guests: 14, Channel: engine.Online}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("categories must be given when the party size changes: %v", err)
	}
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Guests: 14, Channel: engine.Online,
		Selection: &engine.Selection{Categories: map[string]int{"kids": 12, "adults": 2}, AddOns: map[string]int{"drinks": 1}}})
	if err != nil {
		t.Fatal(err)
	}
	want := int64((12*1250+2*1590)*2 + 14*290)
	if nb.Guests != 14 || nb.Price != want || len(allocsOf(t, mem, b.ID)) != 4 {
		t.Fatalf("guests %d price %d (want %d) allocations %d", nb.Guests, nb.Price, want, len(allocsOf(t, mem, b.ID)))
	}
}

// UC: staff move booking to another lane.
func TestStaffMoveToSpecificLane(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Resources: []string{"lane-4"}, Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}
	as := allocsOf(t, mem, nb.ID)
	if len(as) != 1 || as[0].ResourceID != "lane-4" {
		t.Fatalf("%+v", as)
	}
	// moving onto a lane that is taken fails instead of silently picking another
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0))); err != nil { // takes lane-1
		t.Fatal(err)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Resources: []string{"lane-1"}, Channel: engine.Staff}); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

// UC: within policy for guests; staff can always change.
func TestChangePolicy(t *testing.T) {
	s, _, c := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].Policy = engine.Policy{ChangeUntil: 24 * 60, CancelUntil: 24 * 60, RefundUntil: 48 * 60}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	c.set(at(16, 0).Add(-20 * time.Hour)) // 20 h before
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(17, 0), Channel: engine.Online}); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("guest change after deadline: %v", err)
	}
	if _, err := s.CancelAs(ctx, b.ID, engine.Online); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("guest cancel after deadline: %v", err)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(17, 0), Channel: engine.Staff}); err != nil {
		t.Fatalf("staff may change: %v", err)
	}
}

// UC: deposit refund rules applied on cancellation.
func TestCancelRefundDue(t *testing.T) {
	s, _, c := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].Policy = engine.Policy{RefundUntil: 48 * 60}
		}
	})
	early, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(12, 0)))
	late, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.ConfirmPayment(ctx, early.ID, "tr_1")
	_, _ = s.ConfirmPayment(ctx, late.ID, "tr_2")
	unpaid, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(19, 0)))

	c.set(at(12, 0).Add(-72 * time.Hour))
	b, err := s.CancelAs(ctx, early.ID, engine.Online)
	if err != nil || b.RefundDue != 5000 {
		t.Fatalf("cancel 72 h before: refund %d, %v", b.RefundDue, err)
	}
	c.set(at(16, 0).Add(-24 * time.Hour))
	b, _ = s.CancelAs(ctx, late.ID, engine.Online)
	if b.RefundDue != 0 || b.Status != store.Cancelled {
		t.Fatalf("cancel 24 h before (refund until 48 h): %+v", b)
	}
	b, _ = s.CancelAs(ctx, unpaid.ID, engine.Online)
	if b.RefundDue != 0 {
		t.Fatal("nothing paid, nothing to refund")
	}
}

func TestStaffCancelRefundsPaidDeposit(t *testing.T) {
	s, _, c := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].Policy = engine.Policy{NoRefund: true}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.ConfirmPayment(ctx, b.ID, "tr_1")
	c.set(at(15, 0))
	b, err := s.CancelAs(ctx, b.ID, engine.Staff)
	if err != nil || b.RefundDue != 5000 {
		t.Fatalf("venue cancels → refund deposit: %+v %v", b, err)
	}
}

func TestChangeCancelledBookingFails(t *testing.T) {
	s, _, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	_, _ = s.Cancel(ctx, b.ID)
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(17, 0), Channel: engine.Staff}); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("got %v", err)
	}
}

// A held (unpaid) booking keeps its hold expiry after a change.
func TestChangeKeepsHold(t *testing.T) {
	s, mem, _ := setup(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Online})
	if err != nil || nb.Status != store.PendingPayment || nb.HoldExpires == nil || !nb.HoldExpires.Equal(*b.HoldExpires) {
		t.Fatalf("%+v %v", nb, err)
	}
	for _, a := range allocsOf(t, mem, b.ID) {
		if a.ExpiresAt == nil || !a.ExpiresAt.Equal(*b.HoldExpires) {
			t.Fatalf("allocation lost the hold: %+v", a)
		}
	}
}

// Staff can't book or move into the past, except into the slot that is
// running (a walk-in); a booking that already started can still be extended.
func TestStaffNoPastBookings(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	ctx := context.Background()
	c.set(at(14, 30)) // Saturday 14:30
	staff := func(h int) booking.Request {
		r := req("bowling", 4, 60, at(h, 0))
		r.Channel = engine.Staff
		return r
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staff(13)); !errors.Is(err, engine.ErrPast) || booking.ErrorCode(err) != "in_past" {
		t.Fatalf("13:00 at 14:30: %v", err)
	}
	walkIn, err := s.Book(ctx, "schwarzlicht-insel", staff(14))
	if err != nil {
		t.Fatalf("walk-in in the running 14:00 slot: %v", err)
	}
	// later the same day: extend the running booking, but not move it back
	c.set(at(15, 30))
	if _, err := s.Change(ctx, walkIn.ID, booking.ChangeRequest{Start: walkIn.Start, Duration: 120, Guests: 4, Channel: engine.Staff}); err != nil {
		t.Fatalf("extend a started booking: %v", err)
	}
	if _, err := s.Change(ctx, walkIn.ID, booking.ChangeRequest{Start: at(13, 0), Duration: 60, Guests: 4, Channel: engine.Staff}); !errors.Is(err, engine.ErrPast) {
		t.Fatalf("move into the past: %v", err)
	}
	// guests: never before now
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(15, 0))); !errors.Is(err, engine.ErrPast) {
		t.Fatalf("online 15:00 at 15:30: %v", err)
	}
}

// The demo venue's bookings go away again after DemoKeep.
func TestResetDemo(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	ctx := context.Background()
	c.set(at(12, 0))
	old, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	c.set(at(12, 50))
	fresh, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(17, 0)))
	if err != nil {
		t.Fatal(err)
	}
	c.set(at(13, 30))
	n, err := s.ResetDemo(ctx, "schwarzlicht-insel")
	if err != nil || n != 1 {
		t.Fatalf("reset: %d %v", n, err)
	}
	if b, _ := s.Store.GetBooking(ctx, old.ID); b.Status != store.Cancelled {
		t.Fatalf("old booking: %s", b.Status)
	}
	if b, _ := s.Store.GetBooking(ctx, fresh.ID); b.Status == store.Cancelled {
		t.Fatal("fresh booking stays")
	}
	if n, _ := s.ResetDemo(ctx, "schwarzlicht-insel"); n != 0 {
		t.Fatalf("again: %d", n)
	}
}

// UC: no online changes/cancellations, or only some parts changeable.
func TestChangePolicyFixed(t *testing.T) {
	s, _, _ := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			switch v.Offers[i].ID {
			case "bowling":
				v.Offers[i].Policy = engine.Policy{Fixed: []string{"guests", "duration"}}
			default:
				v.Offers[i].Policy = engine.Policy{NoChange: true, NoCancel: true}
			}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Guests: 6, Channel: engine.Online}); !errors.Is(err, booking.ErrNotOnline) {
		t.Fatalf("guests fixed: %v", err)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Duration: 120, Channel: engine.Online}); !errors.Is(err, booking.ErrNotOnline) {
		t.Fatalf("duration fixed: %v", err)
	}
	// sending the current values is fine; the time may move
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(17, 0), Guests: 4, Duration: 60, Channel: engine.Online})
	if err != nil || !nb.Start.Equal(at(17, 0)) {
		t.Fatalf("time may change: %+v %v", nb, err)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Guests: 6, Channel: engine.Staff}); err != nil {
		t.Fatalf("staff may change anything: %v", err)
	}

	p, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(12, 0)))
	if _, err := s.Change(ctx, p.ID, booking.ChangeRequest{Start: at(13, 0), Channel: engine.Online}); !errors.Is(err, booking.ErrNotOnline) {
		t.Fatalf("no online change: %v", err)
	}
	if _, err := s.CancelAs(ctx, p.ID, engine.Online); !errors.Is(err, booking.ErrNotOnline) {
		t.Fatalf("no online cancel: %v", err)
	}
	if _, err := s.CancelAs(ctx, p.ID, engine.Staff); err != nil {
		t.Fatalf("staff may cancel: %v", err)
	}
}

// Another instance books a lane between the block's check and its write.
// The block must see the booking after writing and roll back (staff get the
// usual "bookings in the way" answer), so a lane never holds both. Found by
// TestNoOverbookingUnderMixedLoad.
func TestBlockVerifiesAfterWrite(t *testing.T) {
	s, mem, c := setup(t, lanesOnly(1))
	mem.BeforeInsertAllocations = func() {
		mem.BeforeInsertAllocations = nil
		_ = mem.InsertAllocations(ctx, []store.Allocation{{
			ID: "other", VenueID: "schwarzlicht-insel", BookingID: "other-booking", ResourceID: "lane-1",
			Start: at(16, 0), End: at(17, 0), Units: 1, CreatedAt: c.now(),
		}})
	}
	_, conflicts, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-1"}, Start: at(15, 0), End: at(18, 0), Reason: "Christmas party"})
	if !errors.Is(err, booking.ErrBlockOverlap) || len(conflicts) != 1 || conflicts[0].BookingID != "other-booking" {
		t.Fatalf("want ErrBlockOverlap with the new booking, got %v %+v", err, conflicts)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(as) != 1 || as[0].ID != "other" {
		t.Fatalf("the block must be rolled back, got %+v", as)
	}
	bs, _ := mem.Blocks(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(bs) != 0 {
		t.Fatalf("block row left: %+v", bs)
	}
	// forced blocks keep overlapping bookings on purpose (staff resolve them)
	if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-1"}, Start: at(15, 0), End: at(18, 0), Force: true}); err != nil {
		t.Fatalf("forced block: %v", err)
	}
}
