package store_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

// stores returns every Store implementation to run the contract tests on.
// The Eurobase store runs only when EUROBASE_TEST_PROJECT and
// EUROBASE_API_KEY are set; it uses throwaway tables that are dropped after.
func stores(t *testing.T) map[string]store.Store {
	t.Helper()
	out := map[string]store.Store{"memory": store.NewMemory()}
	project, key := os.Getenv("EUROBASE_TEST_PROJECT"), os.Getenv("EUROBASE_API_KEY")
	if project == "" || key == "" {
		return out
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	eb := store.NewEurobase(project, key, "zt"+hex.EncodeToString(b[:])+"_")
	ctx := context.Background()
	// set up before the tables exist, so a migration that fails half-way
	// drops what it made too; a failed drop is reported, not ignored
	t.Cleanup(func() {
		if err := eb.DropAll(context.Background()); err != nil {
			t.Errorf("drop the test tables %s*: %v", eb.Prefix, err)
		}
	})
	if err := eb.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	out["eurobase"] = eb
	return out
}

var berlin, _ = time.LoadLocation("Europe/Berlin")

func at(hh int) time.Time { return time.Date(2026, 12, 5, hh, 0, 0, 0, berlin) }

func TestStoreContract(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()

			// Venue round trip, and update.
			v := fixture.Schwarzlicht()
			if _, err := s.GetVenue(ctx, v.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing venue: %v", err)
			}
			if err := s.PutVenue(ctx, v); err != nil {
				t.Fatal(err)
			}
			v.Name = "Renamed"
			if err := s.PutVenue(ctx, v); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetVenue(ctx, v.ID)
			if err != nil || got.Name != "Renamed" || len(got.Offers) != len(v.Offers) || len(got.Hours) != 7 {
				t.Fatalf("venue round trip: %v %+v", err, got.Name)
			}

			// Booking round trip.
			exp := at(15)
			b := store.Booking{ID: "b1", VenueID: v.ID, OfferID: "kids-party", Status: store.PendingPayment, Guests: 9,
				Date: "2026-12-05", Duration: 120, Start: at(16), End: at(18), Name: "Stefan", Email: "s@example.com",
				Lang: "de", Price: 22500, Deposit: 5000, HoldExpires: &exp, ManageToken: "tok", CreatedAt: at(10),
				Lines:     []engine.Line{{Kind: "category", ID: "kids", Name: engine.I18n{"en": "Kids"}, Quantity: 9, Unit: 2500, Amount: 22500}},
				Selection: engine.Selection{Categories: map[string]int{"kids": 9}}}
			if err := s.InsertBooking(ctx, b); err != nil {
				t.Fatal(err)
			}
			gb, err := s.GetBooking(ctx, "b1")
			if err != nil || gb.Guests != 9 || !gb.Start.Equal(at(16)) || gb.HoldExpires == nil || !gb.HoldExpires.Equal(exp) ||
				len(gb.Lines) != 1 || gb.Lines[0].Name["en"] != "Kids" || gb.Selection.Categories["kids"] != 9 {
				t.Fatalf("booking round trip: %v %+v", err, gb)
			}
			gb.Status, gb.HoldExpires, gb.PaymentID = store.Confirmed, nil, "tr_1"
			gb.Start, gb.End, gb.Guests, gb.Price, gb.RefundDue = at(17), at(19), 10, 25000, 5000
			gb.Lines = []engine.Line{{Kind: "person", Quantity: 10, Unit: 2500, Amount: 25000}}
			if err := s.UpdateBooking(ctx, gb); err != nil {
				t.Fatal(err)
			}
			gb, _ = s.GetBooking(ctx, "b1")
			if gb.Status != store.Confirmed || gb.HoldExpires != nil || gb.PaymentID != "tr_1" || !gb.Start.Equal(at(17)) ||
				gb.Guests != 10 || gb.Price != 25000 || gb.RefundDue != 5000 || len(gb.Lines) != 1 || gb.Lines[0].Quantity != 10 {
				t.Fatalf("update: %+v", gb)
			}
			if _, err := s.GetBooking(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing booking: %v", err)
			}
			bs, err := s.Bookings(ctx, v.ID, at(0), at(23))
			if err != nil || len(bs) != 1 {
				t.Fatalf("bookings range: %v %d", err, len(bs))
			}
			if bs, _ := s.Bookings(ctx, v.ID, at(18), at(23)); len(bs) != 0 {
				t.Fatal("range filters by start (lower bound)")
			}
			if bs, _ := s.Bookings(ctx, v.ID, at(0), at(16)); len(bs) != 0 {
				t.Fatal("range filters by start (upper bound, exclusive)")
			}

			// Allocations: overlap query, expiry clearing, delete by owner.
			as := []store.Allocation{
				{ID: "a1", VenueID: v.ID, BookingID: "b1", ResourceID: "lane-1", Start: at(16), End: at(18), Units: 1, ExpiresAt: &exp, CreatedAt: at(10)},
				{ID: "a2", VenueID: v.ID, BookingID: "b1", ResourceID: "table-1", Start: at(16), End: at(18), Units: 1, ExpiresAt: &exp, CreatedAt: at(10)},
				{ID: "a3", VenueID: v.ID, BlockID: "bl1", ResourceID: "lane-2", Start: at(19), End: at(20), Units: 1, CreatedAt: at(10)},
			}
			if err := s.InsertAllocations(ctx, as); err != nil {
				t.Fatal(err)
			}
			got3, err := s.Allocations(ctx, v.ID, at(17), at(19))
			if err != nil || len(got3) != 2 {
				t.Fatalf("overlap [17,19) must return the 16–18 pair only (19–20 touches): %v %d", err, len(got3))
			}
			// Reassign moves allocations from a temporary owner to the booking.
			tmpExp := at(12)
			if err := s.InsertAllocations(ctx, []store.Allocation{{ID: "a9", VenueID: v.ID, BookingID: "tmp", ResourceID: "lane-4",
				Start: at(16), End: at(17), Units: 1, ExpiresAt: &tmpExp, CreatedAt: at(10)}}); err != nil {
				t.Fatal(err)
			}
			if err := s.ReassignAllocations(ctx, "tmp", "b2", nil); err != nil {
				t.Fatal(err)
			}
			for _, a := range func() []store.Allocation { x, _ := s.Allocations(ctx, v.ID, at(0), at(23)); return x }() {
				if a.ID == "a9" && (a.BookingID != "b2" || a.ExpiresAt != nil) {
					t.Fatalf("reassign: %+v", a)
				}
			}
			if err := s.DeleteBookingAllocations(ctx, "b2"); err != nil {
				t.Fatal(err)
			}
			if err := s.ClearExpiry(ctx, "b1"); err != nil {
				t.Fatal(err)
			}
			got3, _ = s.Allocations(ctx, v.ID, at(0), at(23))
			for _, a := range got3 {
				if a.BookingID == "b1" && a.ExpiresAt != nil {
					t.Fatal("expiry not cleared")
				}
			}
			// Deleting by a booking id must never touch block allocations and vice versa.
			if err := s.DeleteBlockAllocations(ctx, "b1"); err != nil {
				t.Fatal(err)
			}
			if got3, _ = s.Allocations(ctx, v.ID, at(0), at(23)); len(got3) != 3 {
				t.Fatalf("block delete by booking id removed rows: %d", len(got3))
			}
			if err := s.DeleteBookingAllocations(ctx, "b1"); err != nil {
				t.Fatal(err)
			}
			got3, _ = s.Allocations(ctx, v.ID, at(0), at(23))
			if len(got3) != 1 || got3[0].ID != "a3" {
				t.Fatalf("delete by booking: %+v", got3)
			}
			if err := s.DeleteBlockAllocations(ctx, "bl1"); err != nil {
				t.Fatal(err)
			}
			if got3, _ = s.Allocations(ctx, v.ID, at(0), at(23)); len(got3) != 0 {
				t.Fatal("delete by block")
			}

			// Blocks.
			bl := store.Block{ID: "bl1", VenueID: v.ID, ResourceIDs: []string{"lane-2", "lane-3"}, Start: at(17), End: at(18), Reason: "Christmas party", CreatedAt: at(10)}
			if err := s.InsertBlock(ctx, bl); err != nil {
				t.Fatal(err)
			}
			bls, err := s.Blocks(ctx, v.ID, at(0), at(23))
			if err != nil || len(bls) != 1 || len(bls[0].ResourceIDs) != 2 || bls[0].Reason != "Christmas party" {
				t.Fatalf("blocks: %v %+v", err, bls)
			}
			if gb, err := s.GetBlock(ctx, "bl1"); err != nil || gb.VenueID != v.ID {
				t.Fatalf("get block: %v", err)
			}
			if _, err := s.GetBlock(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
				t.Fatal("missing block")
			}
			if err := s.DeleteBlock(ctx, "bl1"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteBlock(ctx, "bl1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("second delete: %v", err)
			}
		})
	}
}

// Paging must return every row even when there are more than one page and
// many rows share the same start time.
func TestStorePagingStable(t *testing.T) {
	for name, s := range stores(t) {
		if name == "memory" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			var as []store.Allocation
			for i := 0; i < 520; i++ {
				as = append(as, store.Allocation{ID: fmt.Sprintf("p%04d", i), VenueID: "page", ResourceID: "lane-1", Start: at(16), End: at(17), Units: 1, CreatedAt: at(10)})
			}
			if err := s.InsertAllocations(ctx, as); err != nil {
				t.Fatal(err)
			}
			got, err := s.Allocations(ctx, "page", at(0), at(23))
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, a := range got {
				seen[a.ID] = true
			}
			if len(seen) != 520 {
				t.Fatalf("paging returned %d distinct rows, want 520", len(seen))
			}
		})
	}
}

// Inserting an existing id must fail with ErrConflict and leave one row
// (Eurobase enforces primary keys since Dec 2026).
func TestStoreRejectsDuplicateIDs(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			b := store.Booking{ID: "dup1", VenueID: "dupv", Status: store.Confirmed, Guests: 2, Date: "2026-12-05",
				Start: at(16), End: at(17), CreatedAt: at(10)}
			if err := s.InsertBooking(ctx, b); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertBooking(ctx, b); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate booking: want ErrConflict, got %v", err)
			}
			a := store.Allocation{ID: "dupa", VenueID: "dupv", BookingID: "dup1", ResourceID: "lane-1", Start: at(16), End: at(17), Units: 1, CreatedAt: at(10)}
			if err := s.InsertAllocations(ctx, []store.Allocation{a}); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertAllocations(ctx, []store.Allocation{a}); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate allocation: want ErrConflict, got %v", err)
			}
			as, _ := s.Allocations(ctx, "dupv", at(0), at(23))
			if len(as) != 1 {
				t.Fatalf("want 1 allocation row, got %d", len(as))
			}
			bl := store.Block{ID: "dupb", VenueID: "dupv", ResourceIDs: []string{"lane-2"}, Start: at(16), End: at(17), CreatedAt: at(10)}
			if err := s.InsertBlock(ctx, bl); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertBlock(ctx, bl); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate block: want ErrConflict, got %v", err)
			}
		})
	}
}

// Partial updates must leave other fields alone (writers on other instances
// own them); DeleteAllocations removes exactly the given rows; Lock is
// exclusive until unlocked or expired.
func TestStorePartialUpdateDeleteByIDAndLock(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			b := store.Booking{ID: "pu1", VenueID: "puv", Status: store.Confirmed, Guests: 2, Date: "2026-12-05",
				Start: at(16), End: at(17), Duration: 60, Price: 1500, Name: "A", CreatedAt: at(10)}
			if err := s.InsertBooking(ctx, b); err != nil {
				t.Fatal(err)
			}
			// another instance cancels
			c := b
			c.Status, c.RefundDue = store.Cancelled, 700
			if err := s.UpdateBooking(ctx, c, store.StatusFields...); err != nil {
				t.Fatal(err)
			}
			// a stale writer changes the schedule only
			st := b
			st.Start, st.End, st.Guests, st.Name = at(18), at(19), 4, "stale"
			if err := s.UpdateBooking(ctx, st, store.ScheduleFields...); err != nil {
				t.Fatal(err)
			}
			got, _ := s.GetBooking(ctx, b.ID)
			if got.Status != store.Cancelled || got.RefundDue != 700 || !got.Start.Equal(at(18)) || got.Guests != 4 || got.Name != "A" {
				t.Fatalf("partial updates mixed up: %+v", got)
			}
			if err := s.UpdateBooking(ctx, st, "nope"); err == nil {
				t.Fatal("unknown field must fail")
			}

			as := []store.Allocation{
				{ID: "pa1", VenueID: "puv", BookingID: "pu1", ResourceID: "lane-1", Start: at(16), End: at(17), Units: 1, CreatedAt: at(10)},
				{ID: "pa2", VenueID: "puv", BookingID: "pu1", ResourceID: "lane-2", Start: at(16), End: at(17), Units: 1, CreatedAt: at(10)},
			}
			if err := s.InsertAllocations(ctx, as); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteAllocations(ctx, []string{"pa1"}); err != nil {
				t.Fatal(err)
			}
			left, _ := s.Allocations(ctx, "puv", at(0), at(23))
			if len(left) != 1 || left[0].ID != "pa2" {
				t.Fatalf("delete by id: %+v", left)
			}

			if held, err := s.Locked(ctx, "booking-pu1"); err != nil || held {
				t.Fatalf("locked before lock: %v %v", held, err)
			}
			if err := s.Lock(ctx, "booking-pu1", "t1", time.Minute); err != nil {
				t.Fatal(err)
			}
			if held, err := s.Locked(ctx, "booking-pu1"); err != nil || !held {
				t.Fatalf("locked after lock: %v %v", held, err)
			}
			if err := s.Lock(ctx, "booking-pu1", "t2", time.Minute); !errors.Is(err, store.ErrLocked) {
				t.Fatalf("second lock: want ErrLocked, got %v", err)
			}
			_ = s.Unlock(ctx, "booking-pu1", "t2") // not the holder: no effect
			if err := s.Lock(ctx, "booking-pu1", "t2", time.Minute); !errors.Is(err, store.ErrLocked) {
				t.Fatalf("unlock by non-holder released the lock: %v", err)
			}
			if err := s.Unlock(ctx, "booking-pu1", "t1"); err != nil {
				t.Fatal(err)
			}
			if held, _ := s.Locked(ctx, "booking-pu1"); held {
				t.Fatal("locked after unlock")
			}
			if err := s.PutLease(ctx, "w-puv", "l1", time.Minute); err != nil {
				t.Fatal(err)
			}
			_ = s.PutLease(ctx, "w-puv", "l2", time.Minute)
			_ = s.PutLease(ctx, "w-puv", "l3", -time.Second) // expired
			_ = s.PutLease(ctx, "w-other", "l4", time.Minute)
			if n, err := s.Leases(ctx, "w-puv"); err != nil || n != 2 {
				t.Fatalf("leases: %d %v", n, err)
			}
			_ = s.DeleteLease(ctx, "l1")
			_ = s.DeleteLease(ctx, "l2")
			_ = s.DeleteLease(ctx, "l3")
			_ = s.DeleteLease(ctx, "l4")
			if err := s.DeleteLease(ctx, "l1"); err != nil {
				t.Fatalf("deleting a gone lease: %v", err)
			}
			if n, _ := s.Leases(ctx, "w-puv"); n != 0 {
				t.Fatalf("leases after delete: %d", n)
			}
			if err := s.Lock(ctx, "booking-pu1", "t2", -time.Second); err != nil {
				t.Fatalf("lock after unlock: %v", err)
			}
			// t2's lock is already expired: of several racing takers exactly one wins
			errs := make(chan error, 4)
			for i := 0; i < 4; i++ {
				go func(i int) { errs <- s.Lock(ctx, "booking-pu1", fmt.Sprintf("r%d", i), time.Minute) }(i)
			}
			won := 0
			for i := 0; i < 4; i++ {
				err := <-errs
				switch {
				case err == nil:
					won++
				case !errors.Is(err, store.ErrLocked):
					t.Fatalf("racing lock: %v", err)
				}
			}
			if won != 1 {
				t.Fatalf("%d holders of one lock", won)
			}
		})
	}
}

func TestStoreSeriesBookings(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			for i, h := range []int{19, 17, 18} { // inserted out of order
				b := store.Booking{ID: fmt.Sprintf("sr%d", i), VenueID: "srv", Status: store.Confirmed, Guests: 2, Date: "2026-12-05",
					Start: at(h), End: at(h + 1), CreatedAt: at(10), SeriesID: "s1", SeriesNo: 2 - i}
				if err := s.InsertBooking(ctx, b); err != nil {
					t.Fatal(err)
				}
			}
			other := store.Booking{ID: "sr-x", VenueID: "srv", Status: store.Confirmed, Guests: 2, Date: "2026-12-05", Start: at(12), End: at(13), CreatedAt: at(10)}
			if err := s.InsertBooking(ctx, other); err != nil {
				t.Fatal(err)
			}
			bs, err := s.SeriesBookings(ctx, "srv", "s1")
			if err != nil || len(bs) != 3 {
				t.Fatalf("%d %v", len(bs), err)
			}
			for i, b := range bs {
				if b.SeriesNo != i || b.SeriesID != "s1" {
					t.Fatalf("order by series_no: %d → %+v", i, b)
				}
			}
			if bs, _ := s.SeriesBookings(ctx, "srv", ""); len(bs) != 0 {
				t.Fatal("empty series id must match nothing")
			}
			// guest keys: any date (also far ahead), only this venue
			far := store.Booking{ID: "sr-far", VenueID: "srv", Status: store.Confirmed, Guests: 2, Date: "2031-01-01",
				Start: at(12).AddDate(5, 0, 0), End: at(13).AddDate(5, 0, 0), CreatedAt: at(10), GuestKey: "g1"}
			near := far
			near.ID, near.Start, near.End, near.Date = "sr-near", at(14), at(15), "2026-12-05"
			for _, b := range []store.Booking{far, near} {
				if err := s.InsertBooking(ctx, b); err != nil {
					t.Fatal(err)
				}
			}
			gb, err := s.GuestBookings(ctx, "srv", "g1")
			if err != nil || len(gb) != 2 || gb[0].ID != "sr-far" {
				t.Fatalf("guest bookings: %+v %v", gb, err)
			}
			if gb, _ := s.GuestBookings(ctx, "other", "g1"); len(gb) != 0 {
				t.Fatal("per venue")
			}
			// made in a time range, all venues (by created_at, not start)
			late := store.Booking{ID: "sr-late", VenueID: "srv2", Status: store.Confirmed, Guests: 2, Date: "2026-12-04",
				Start: at(9).AddDate(0, 0, -1), End: at(10).AddDate(0, 0, -1), CreatedAt: at(11)}
			if err := s.InsertBooking(ctx, late); err != nil {
				t.Fatal(err)
			}
			cb, err := s.BookingsCreated(ctx, at(10).Add(30*time.Minute), at(12))
			if err != nil || len(cb) != 1 || cb[0].ID != "sr-late" {
				t.Fatalf("created: %+v %v", cb, err)
			}
			if cb, _ := s.BookingsCreated(ctx, at(10), at(12)); len(cb) != 7 || cb[6].ID != "sr-late" {
				t.Fatalf("created, all: %d", len(cb))
			}
		})
	}
}

func TestStoreGuestNotes(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if _, err := s.GetGuestNote(ctx, "gv", "k1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing note: %v", err)
			}
			if err := s.PutGuestNote(ctx, store.GuestNote{VenueID: "gv", Key: "k1", Note: "VIP, allergic to nuts", UpdatedAt: at(10)}); err != nil {
				t.Fatal(err)
			}
			if err := s.PutGuestNote(ctx, store.GuestNote{VenueID: "gv", Key: "k1", Note: "VIP", UpdatedAt: at(11)}); err != nil {
				t.Fatal(err) // second put updates
			}
			n, err := s.GetGuestNote(ctx, "gv", "k1")
			if err != nil || n.Note != "VIP" || n.Key != "k1" {
				t.Fatalf("%+v %v", n, err)
			}
			if _, err := s.GetGuestNote(ctx, "other", "k1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatal("notes are per venue")
			}
			// the guest record and a merge pointer round-trip, also on update
			p := &store.GuestProfile{Salutation: "ms", Company: "ACME", City: "Berlin", Phone2: "0171", Tags: []string{"VIP", "Firma"}}
			if err := s.PutGuestNote(ctx, store.GuestNote{VenueID: "gv", Key: "k1", Note: "VIP", Profile: p, UpdatedAt: at(12)}); err != nil {
				t.Fatal(err)
			}
			if n, err := s.GetGuestNote(ctx, "gv", "k1"); err != nil || n.Profile == nil || !reflect.DeepEqual(*n.Profile, *p) {
				t.Fatalf("profile: %+v %v", n, err)
			}
			if err := s.PutGuestNote(ctx, store.GuestNote{VenueID: "gv", Key: "k2", MergedInto: "k1", UpdatedAt: at(12)}); err != nil {
				t.Fatal(err)
			}
			if ns, err := s.GuestNotes(ctx, "gv"); err != nil || len(ns) != 2 || ns[1].MergedInto != "k1" || ns[1].Profile != nil {
				t.Fatalf("list: %+v %v", ns, err)
			}
			_ = s.DeleteGuestNote(ctx, "gv", "k2")
			if err := s.DeleteGuestNote(ctx, "gv", "k1"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteGuestNote(ctx, "gv", "k1"); err != nil {
				t.Fatalf("deleting twice: %v", err)
			}
			if _, err := s.GetGuestNote(ctx, "gv", "k1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatal("note still there")
			}
		})
	}
}

func TestStoreFilesAndAttachments(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			data := []byte("%PDF-1.4 hello")
			if err := s.PutFile(ctx, "attachments/v1/b1/a1", "application/pdf", data); err != nil {
				t.Fatal(err)
			}
			got, ct, err := s.GetFile(ctx, "attachments/v1/b1/a1")
			if err != nil || string(got) != string(data) || ct != "application/pdf" {
				t.Fatalf("get: %q %q %v", got, ct, err)
			}
			if _, _, err := s.GetFile(ctx, "attachments/v1/b1/missing"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			_ = s.PutFile(ctx, "backups/v1/2026-12-06.json.gz", "application/gzip", []byte("x"))
			fs, err := s.ListFiles(ctx, "attachments/")
			if err != nil || len(fs) != 1 || fs[0].Key != "attachments/v1/b1/a1" || fs[0].Size != int64(len(data)) {
				t.Fatalf("list: %+v %v", fs, err)
			}
			if err := s.DeleteFile(ctx, "attachments/v1/b1/a1"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteFile(ctx, "attachments/v1/b1/a1"); err != nil {
				t.Fatalf("delete twice: %v", err)
			}
			_ = s.DeleteFile(ctx, "backups/v1/2026-12-06.json.gz")

			a := store.Attachment{ID: "att1", VenueID: "v1", BookingID: "b1", Name: "Vertrag.pdf", ContentType: "application/pdf", Size: 14, FileKey: "attachments/v1/b1/att1", CreatedAt: at(10)}
			if err := s.InsertAttachment(ctx, a); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertAttachment(ctx, a); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate: %v", err)
			}
			as, err := s.Attachments(ctx, "v1", "b1")
			if err != nil || len(as) != 1 || as[0].Name != "Vertrag.pdf" {
				t.Fatalf("%+v %v", as, err)
			}
			if g, err := s.GetAttachment(ctx, "att1"); err != nil || g.FileKey != a.FileKey {
				t.Fatalf("%+v %v", g, err)
			}
			_ = s.DeleteAttachment(ctx, "att1")
			if _, err := s.GetAttachment(ctx, "att1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatal("still there")
			}
		})
	}
}

func TestStoreVenueExportAndWipe(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			for _, v := range []string{"wa", "wb"} {
				vv := fixture.Schwarzlicht()
				vv.ID = v
				if err := s.PutVenue(ctx, vv); err != nil {
					t.Fatal(err)
				}
				_ = s.InsertBooking(ctx, store.Booking{ID: v + "-b", VenueID: v, Status: store.Confirmed, Guests: 2, Date: "2026-12-05", Start: at(16), End: at(17), CreatedAt: at(10)})
				_ = s.InsertAllocations(ctx, []store.Allocation{{ID: v + "-a", VenueID: v, BookingID: v + "-b", ResourceID: "lane-1", Start: at(16), End: at(17), Units: 1, CreatedAt: at(10)}})
				_ = s.InsertBlock(ctx, store.Block{ID: v + "-k", VenueID: v, ResourceIDs: []string{"lane-2"}, Start: at(18), End: at(19), CreatedAt: at(10)})
				_ = s.PutGuestNote(ctx, store.GuestNote{VenueID: v, Key: "k", Note: "n", UpdatedAt: at(10)})
				_ = s.InsertAttachment(ctx, store.Attachment{ID: v + "-f", VenueID: v, BookingID: v + "-b", Name: "x.pdf", CreatedAt: at(10)})
			}
			ids, err := s.VenueIDs(ctx)
			if err != nil || !slices.Contains(ids, "wa") || !slices.Contains(ids, "wb") {
				t.Fatalf("venues: %v %v", ids, err)
			}
			if ns, _ := s.GuestNotes(ctx, "wa"); len(ns) != 1 {
				t.Fatalf("notes %d", len(ns))
			}
			if as, _ := s.VenueAttachments(ctx, "wa"); len(as) != 1 {
				t.Fatalf("attachments %d", len(as))
			}
			if err := s.DeleteVenueData(ctx, "wa"); err != nil {
				t.Fatal(err)
			}
			bs, _ := s.Bookings(ctx, "wa", store.AllFrom, store.AllTo)
			as, _ := s.Allocations(ctx, "wa", store.AllFrom, store.AllTo)
			bl, _ := s.Blocks(ctx, "wa", store.AllFrom, store.AllTo)
			ns, _ := s.GuestNotes(ctx, "wa")
			at2, _ := s.VenueAttachments(ctx, "wa")
			if len(bs)+len(as)+len(bl)+len(ns)+len(at2) != 0 {
				t.Fatalf("left: %d %d %d %d %d", len(bs), len(as), len(bl), len(ns), len(at2))
			}
			if _, err := s.GetVenue(ctx, "wa"); err != nil {
				t.Fatal("the config stays")
			}
			// the other venue is untouched
			if bs, _ := s.Bookings(ctx, "wb", store.AllFrom, store.AllTo); len(bs) != 1 {
				t.Fatal("other venue wiped")
			}
			if as, _ := s.Allocations(ctx, "wb", store.AllFrom, store.AllTo); len(as) != 1 {
				t.Fatal("other venue's allocations wiped")
			}
		})
	}
}

func TestStoreErasures(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			for _, e := range []store.Erasure{{VenueID: "ea", Key: "k1", CreatedAt: now}, {VenueID: "ea", Key: "k1", CreatedAt: now}, {VenueID: "ea", Key: "k2", CreatedAt: now}, {VenueID: "eb", Key: "k1", CreatedAt: now}} {
				if err := s.PutErasure(ctx, e); err != nil {
					t.Fatalf("put %+v: %v", e, err)
				}
			}
			es, err := s.Erasures(ctx, "ea")
			if err != nil || len(es) != 2 || es[0].Key != "k1" || es[1].Key != "k2" {
				t.Fatalf("erasures: %+v %v", es, err)
			}
			// recorded again later: the time moves forward, never back
			_ = s.PutErasure(ctx, store.Erasure{VenueID: "ea", Key: "k1", CreatedAt: now.Add(time.Hour)})
			_ = s.PutErasure(ctx, store.Erasure{VenueID: "ea", Key: "k1", CreatedAt: now.Add(-time.Hour)})
			if es, _ := s.Erasures(ctx, "ea"); len(es) != 2 || !es[0].CreatedAt.Equal(now.Add(time.Hour)) {
				t.Fatalf("upsert: %+v", es)
			}
			// wiping the venue's data keeps the log
			if err := s.DeleteVenueData(ctx, "ea"); err != nil {
				t.Fatal(err)
			}
			if es, _ := s.Erasures(ctx, "ea"); len(es) != 2 {
				t.Fatalf("after wipe: %+v", es)
			}
		})
	}
}

func TestStoreMemberships(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			for _, m := range []store.Membership{
				{VenueID: "ma", UserID: "u1", Email: "a@x.test", Role: "owner", CreatedAt: now},
				{VenueID: "ma", UserID: "u2", Email: "b@x.test", Role: "staff", CreatedAt: now},
				{VenueID: "mb", UserID: "u1", Email: "a@x.test", Role: "staff", CreatedAt: now},
			} {
				if err := s.PutMembership(ctx, m); err != nil {
					t.Fatal(err)
				}
			}
			// replacing changes the role
			_ = s.PutMembership(ctx, store.Membership{VenueID: "ma", UserID: "u2", Email: "b@x.test", Role: "owner", CreatedAt: now})
			ms, err := s.VenueMembers(ctx, "ma")
			if err != nil || len(ms) != 2 || ms[1].UserID != "u2" || ms[1].Role != "admin" {
				t.Fatalf("venue members: %+v %v", ms, err)
			}
			us, _ := s.UserMemberships(ctx, "u1")
			if len(us) != 2 || us[0].VenueID != "ma" || us[1].VenueID != "mb" {
				t.Fatalf("user memberships: %+v", us)
			}
			if err := s.DeleteMembership(ctx, "ma", "u2"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteMembership(ctx, "ma", "u2"); err != nil {
				t.Fatalf("deleting twice: %v", err)
			}
			if ms, _ := s.VenueMembers(ctx, "ma"); len(ms) != 1 {
				t.Fatalf("after delete: %+v", ms)
			}
		})
	}
}

func TestStoreEmails(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			mk := func(id, booking, status string, age time.Duration) store.Email {
				return store.Email{ID: id, VenueID: "ma", BookingID: booking, Kind: "confirmation", Status: status, CreatedAt: now.Add(-age)}
			}
			for _, e := range []store.Email{mk("m1", "b1", store.EmailSent, 2*time.Hour), mk("m2", "b1", store.EmailPending, time.Hour),
				mk("m3", "b2", store.EmailFailed, 0), {ID: "m4", VenueID: "mb", BookingID: "b9", Kind: "reminder", Status: store.EmailFailed, CreatedAt: now}} {
				if err := s.InsertEmail(ctx, e); err != nil {
					t.Fatalf("insert %s: %v", e.ID, err)
				}
			}
			if n, err := s.CountEmails(ctx, "ma", now.Add(-90*time.Minute)); err != nil || n != 2 {
				t.Fatalf("count: %d %v", n, err)
			}
			if err := s.InsertEmail(ctx, mk("m1", "b1", store.EmailPending, 0)); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate id: %v", err)
			}
			es, err := s.BookingEmails(ctx, "ma", "b1")
			if err != nil || len(es) != 2 || es[0].ID != "m1" || es[1].ID != "m2" {
				t.Fatalf("booking emails: %+v %v", es, err)
			}
			open, err := s.OpenEmails(ctx, "ma")
			if err != nil || len(open) != 2 {
				t.Fatalf("open: %+v %v", open, err)
			}
			sent := now.Add(time.Minute)
			e := es[1]
			e.Status, e.Attempts, e.ProviderID, e.SentAt, e.Error = store.EmailSent, 2, "re_123", &sent, ""
			if err := s.UpdateEmail(ctx, e); err != nil {
				t.Fatal(err)
			}
			es, _ = s.BookingEmails(ctx, "ma", "b1")
			if es[1].Status != store.EmailSent || es[1].Attempts != 2 || es[1].ProviderID != "re_123" || es[1].SentAt == nil || !es[1].SentAt.Equal(sent) {
				t.Fatalf("updated: %+v", es[1])
			}
			if open, _ := s.OpenEmails(ctx, "ma"); len(open) != 1 || open[0].ID != "m3" {
				t.Fatalf("open after send: %+v", open)
			}
			// the log survives wiping the venue's data (restores)
			_ = s.DeleteVenueData(ctx, "ma")
			if es, _ := s.BookingEmails(ctx, "ma", "b1"); len(es) != 2 {
				t.Fatalf("after wipe: %+v", es)
			}
		})
	}
}

func TestStorePlansAndSettings(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if _, err := s.GetPlan(ctx, "pa"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing plan: %v", err)
			}
			now := time.Now().UTC().Truncate(time.Second)
			end := now.Add(7 * 24 * time.Hour)
			if err := s.PutPlan(ctx, store.Plan{ID: "pa", Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := s.PutPlan(ctx, store.Plan{ID: "pa", Plan: store.PlanPaid, UpdatedAt: now.Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			p, err := s.GetPlan(ctx, "pa")
			if err != nil || p.Plan != store.PlanPaid || p.TrialEnds != nil {
				t.Fatalf("plan: %+v %v", p, err)
			}
			// the billing fields, set and cleared again
			until := now.Add(30 * 24 * time.Hour)
			billed := store.Plan{ID: "pa", Plan: store.PlanPaid, Tier: "pro", PaidUntil: &until, PastDueSince: &now, CanceledAt: &now,
				MollieCustomer: "cst_1", MollieSubscription: "sub_1", MollieMandate: "mdt_1", VATID: "DE123456789", Country: "DE", DPAVersion: "2026-12-10", DPAAcceptedAt: &now, DPAAcceptedBy: "o@x.test", UpdatedAt: now}
			if err := s.PutPlan(ctx, billed); err != nil {
				t.Fatal(err)
			}
			if p, _ := s.GetPlan(ctx, "pa"); p.Tier != "pro" || !p.PaidUntil.Equal(until) || !p.PastDueSince.Equal(now) || !p.CanceledAt.Equal(now) ||
				p.MollieCustomer != "cst_1" || p.MollieSubscription != "sub_1" || p.MollieMandate != "mdt_1" || p.VATID != "DE123456789" || p.Country != "DE" ||
				p.DPAVersion != "2026-12-10" || p.DPAAcceptedAt == nil || !p.DPAAcceptedAt.Equal(now) || p.DPAAcceptedBy != "o@x.test" {
				t.Fatalf("billing fields: %+v", p)
			}
			billed.PastDueSince, billed.CanceledAt = nil, nil
			if err := s.PutPlan(ctx, billed); err != nil {
				t.Fatal(err)
			}
			if p, _ := s.GetPlan(ctx, "pa"); p.PastDueSince != nil || p.CanceledAt != nil || p.Tier != "pro" {
				t.Fatalf("cleared: %+v", p)
			}
			ps, _ := s.Plans(ctx)
			if len(ps) != 1 {
				t.Fatalf("plans %+v", ps)
			}
			if _, err := s.GetSetting(ctx, "platform-emails"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing setting: %v", err)
			}
			for _, v := range []string{`{"a":1}`, `{"a":2,"b":"x"}`} {
				if err := s.PutSetting(ctx, "platform-emails", []byte(v)); err != nil {
					t.Fatal(err)
				}
			}
			var got map[string]any
			raw, err := s.GetSetting(ctx, "platform-emails")
			if err != nil || json.Unmarshal(raw, &got) != nil || got["a"] != float64(2) || got["b"] != "x" {
				t.Fatalf("setting %s %v", raw, err)
			}
		})
	}
}

func TestStoreAPIKeys(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			k := store.APIKey{ID: "aa11", VenueID: "kv", Name: "POS", Prefix: "vk_abc", Scope: "read", CreatedBy: "o@example.com", CreatedAt: now}
			if err := s.InsertAPIKey(ctx, k); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertAPIKey(ctx, k); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate: %v", err)
			}
			_ = s.InsertAPIKey(ctx, store.APIKey{ID: "bb22", VenueID: "kv", Name: "Web", Prefix: "vk_def", Scope: "write", CreatedAt: now.Add(time.Second)})
			_ = s.InsertAPIKey(ctx, store.APIKey{ID: "cc33", VenueID: "other", Name: "X", Prefix: "vk_x", Scope: "read", CreatedAt: now})
			got, err := s.GetAPIKey(ctx, "aa11")
			if err != nil || got.Name != "POS" || got.Scope != "view" || got.RevokedAt != nil || !got.CreatedAt.Equal(now) {
				t.Fatalf("get: %+v %v", got, err)
			}
			if _, err := s.GetAPIKey(ctx, "zz"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			used, revoked := now.Add(time.Minute), now.Add(2*time.Minute)
			k.LastUsedAt, k.RevokedAt = &used, &revoked
			if err := s.UpdateAPIKey(ctx, k, "last_used_at"); err != nil {
				t.Fatal(err)
			}
			if got, _ := s.GetAPIKey(ctx, "aa11"); got.LastUsedAt == nil || !got.LastUsedAt.Equal(used) || got.RevokedAt != nil {
				t.Fatalf("only last_used_at: %+v", got)
			}
			_ = s.UpdateAPIKey(ctx, k, "revoked_at")
			ks, err := s.APIKeys(ctx, "kv")
			if err != nil || len(ks) != 2 || ks[0].ID != "aa11" || ks[0].RevokedAt == nil || ks[1].ID != "bb22" {
				t.Fatalf("list: %+v %v", ks, err)
			}
		})
	}
}

func TestStoreWaitlist(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			hash := "ab12cd"
			e := store.WaitlistEntry{ID: "w1", Email: "a@example.com", Lang: "de", Kind: "bowling", Source: "/de",
				Consent: "waitlist-v1", TokenHash: &hash, TokenSentAt: &now, CreatedAt: now}
			if err := s.InsertWaitlist(ctx, e); err != nil {
				t.Fatal(err)
			}
			if err := s.InsertWaitlist(ctx, e); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate: %v", err)
			}
			_ = s.InsertWaitlist(ctx, store.WaitlistEntry{ID: "w2", Email: "b@example.com", Lang: "en", CreatedAt: now.Add(time.Second)})
			got, err := s.GetWaitlist(ctx, "w1")
			if err != nil || got.Email != "a@example.com" || got.Kind != "bowling" || got.TokenHash == nil || *got.TokenHash != hash || got.ConfirmedAt != nil {
				t.Fatalf("get: %+v %v", got, err)
			}
			if got, err := s.WaitlistByToken(ctx, hash); err != nil || got.ID != "w1" {
				t.Fatalf("by token: %+v %v", got, err)
			}
			if _, err := s.WaitlistByToken(ctx, "ffff"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("unknown token: %v", err)
			}
			confirmed := now.Add(time.Minute)
			e.ConfirmedAt, e.TokenHash, e.Lang = &confirmed, nil, "en"
			if err := s.UpdateWaitlist(ctx, e, "confirmed_at", "token_hash"); err != nil {
				t.Fatal(err)
			}
			got, _ = s.GetWaitlist(ctx, "w1")
			if got.ConfirmedAt == nil || !got.ConfirmedAt.Equal(confirmed) || got.TokenHash != nil || got.Lang != "de" {
				t.Fatalf("update only the named fields: %+v", got)
			}
			if _, err := s.WaitlistByToken(ctx, hash); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("cleared token: %v", err)
			}
			prev, sent := "ee77", now.Add(time.Hour)
			e.PrevTokenHash, e.Sends, e.SendsSince = &prev, 2, &sent
			if err := s.UpdateWaitlist(ctx, e, "prev_token_hash", "sends", "sends_since"); err != nil {
				t.Fatal(err)
			}
			if got, err := s.WaitlistByToken(ctx, prev); err != nil || got.ID != "w1" || got.Sends != 2 || got.SendsSince == nil || !got.SendsSince.Equal(sent) {
				t.Fatalf("by the previous token: %+v %v", got, err)
			}
			if err := s.UpdateWaitlist(ctx, store.WaitlistEntry{ID: "nope", Lang: "de"}, "lang"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("update a missing entry: %v", err)
			}
			all, err := s.WaitlistEntries(ctx)
			if err != nil || len(all) != 2 || all[0].ID != "w1" || all[1].ID != "w2" {
				t.Fatalf("all: %+v %v", all, err)
			}
			if err := s.DeleteWaitlist(ctx, "w2"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteWaitlist(ctx, "w2"); err != nil {
				t.Fatalf("delete twice: %v", err)
			}
			if _, err := s.GetWaitlist(ctx, "w2"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("deleted: %v", err)
			}
		})
	}
}

func TestStoreClaims(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			if ok, err := s.ClaimOnce(ctx, "robot:a1", now.Add(time.Minute)); err != nil || !ok {
				t.Fatalf("first claim: %v %v", ok, err)
			}
			if ok, err := s.ClaimOnce(ctx, "robot:a1", now.Add(time.Minute)); err != nil || ok {
				t.Fatalf("second claim: %v %v", ok, err)
			}
			_, _ = s.ClaimOnce(ctx, "robot:old", now.Add(-time.Minute))
			n, err := s.PurgeClaims(ctx, now)
			if err != nil || n != 1 {
				t.Fatalf("purge: %d %v", n, err)
			}
			if ok, _ := s.ClaimOnce(ctx, "robot:old", now.Add(time.Minute)); !ok {
				t.Fatal("purged key can be claimed again")
			}
			if ok, _ := s.ClaimOnce(ctx, "robot:a1", now.Add(time.Minute)); ok {
				t.Fatal("unexpired claim purged")
			}
		})
	}
}

func TestStoreDemoFieldsAndDeleteVenue(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			// the waiting list keeps the demo password's hash and the session's venue
			e := store.WaitlistEntry{ID: "demo-" + name, Email: "d@example.com", Lang: "en", Consent: "c", CreatedAt: now, ConfirmedAt: &now}
			if err := s.InsertWaitlist(ctx, e); err != nil {
				t.Fatal(err)
			}
			h, ph, v := "argon2id$x", "argon2id$p", "sbx-0123456789ab"
			e.DemoHash, e.DemoPrevHash, e.DemoVenue = &h, &ph, &v
			if err := s.UpdateWaitlist(ctx, e, "demo_hash", "demo_prev_hash", "demo_venue"); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetWaitlist(ctx, e.ID)
			if err != nil || got.DemoHash == nil || *got.DemoHash != h || got.DemoPrevHash == nil || *got.DemoPrevHash != ph || got.DemoVenue == nil || *got.DemoVenue != v {
				t.Fatalf("demo fields: %+v %v", got, err)
			}

			// a whole venue goes: config, plan, team, bookings
			venue := fixture.Schwarzlicht()
			venue.ID = "sbx-test" + strings.ToLower(name)
			if err := s.PutVenue(ctx, venue); err != nil {
				t.Fatal(err)
			}
			end := now.Add(time.Hour)
			_ = s.PutPlan(ctx, store.Plan{ID: venue.ID, Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: now})
			_ = s.PutMembership(ctx, store.Membership{VenueID: venue.ID, UserID: "u1", Email: "x@example.com", Role: "admin", CreatedAt: now})
			// and its emails, API keys and erasure records
			_ = s.InsertEmail(ctx, store.Email{ID: "em-" + venue.ID, VenueID: venue.ID, BookingID: "b1", Kind: "confirmation", Status: store.EmailSent, CreatedAt: now})
			_ = s.InsertAPIKey(ctx, store.APIKey{ID: "k-" + venue.ID, VenueID: venue.ID, Name: "k", Prefix: "p", Scope: "view", CreatedBy: "u1", CreatedAt: now})
			_ = s.PutErasure(ctx, store.Erasure{ID: venue.ID + "-g", VenueID: venue.ID, Key: "g", CreatedAt: now})
			if err := s.DeleteVenue(ctx, venue.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.GetVenue(ctx, venue.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("venue still there: %v", err)
			}
			if ms, _ := s.VenueMembers(ctx, venue.ID); len(ms) != 0 {
				t.Fatalf("members left: %v", ms)
			}
			if es, _ := s.BookingEmails(ctx, venue.ID, "b1"); len(es) != 0 {
				t.Fatalf("emails left: %v", es)
			}
			if ks, _ := s.APIKeys(ctx, venue.ID); len(ks) != 0 {
				t.Fatalf("keys left: %v", ks)
			}
			if es, _ := s.Erasures(ctx, venue.ID); len(es) != 0 {
				t.Fatalf("erasures left: %v", es)
			}
			if p, err := s.GetPlan(ctx, venue.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("plan left: %+v %v", p, err)
			}
			if !store.IsSandbox(venue.ID) || store.IsSandbox("schwarzlicht-insel") {
				t.Fatal("IsSandbox")
			}
		})
	}
}

func TestStoreQuestions(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			q1 := store.Question{ID: "q1-" + name, Email: "anna@example.com", Message: "Can I import from CentralPlanner?", Page: "settings", CreatedAt: now.Add(-time.Minute)}
			q2 := store.Question{ID: "q2-" + name, Email: "ben@example.com", Message: "Price for two venues?", CreatedAt: now}
			for _, q := range []store.Question{q1, q2} {
				if err := s.InsertQuestion(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			qs, err := s.Questions(ctx)
			if err != nil || len(qs) < 2 || qs[0].ID != q2.ID {
				t.Fatalf("newest first: %+v %v", qs, err)
			}
			q1.AnsweredAt = &now
			if err := s.UpdateQuestion(ctx, q1, "answered_at"); err != nil {
				t.Fatal(err)
			}
			qs, _ = s.Questions(ctx)
			for _, q := range qs {
				if q.ID == q1.ID && (q.AnsweredAt == nil || q.Message != q1.Message || q.Page != "settings") {
					t.Fatalf("answered: %+v", q)
				}
			}
			for _, q := range []store.Question{q1, q2} {
				if err := s.DeleteQuestion(ctx, q.ID); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestStoreWebhooks(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			w1 := store.Webhook{ID: "wh1", VenueID: "wa", URL: "https://a.example/hook", Events: []string{"booking.created"}, Secret: "whsec_x", CreatedAt: now.Add(-time.Hour)}
			w2 := store.Webhook{ID: "wh2", VenueID: "wa", URL: "https://b.example/hook", Events: []string{"booking.created", "booking.cancelled"}, CreatedAt: now}
			w3 := store.Webhook{ID: "wh3", VenueID: "wb", URL: "https://c.example/hook", CreatedAt: now}
			for _, w := range []store.Webhook{w1, w2, w3} {
				if err := s.PutWebhook(ctx, w); err != nil {
					t.Fatal(err)
				}
			}
			ws, err := s.Webhooks(ctx, "wa")
			if err != nil || len(ws) != 2 || ws[0].ID != "wh1" || ws[1].Events[1] != "booking.cancelled" || ws[0].Secret != "whsec_x" {
				t.Fatalf("list: %+v %v", ws, err)
			}
			// replace by id, keeping its venue
			w1.Disabled, w1.Events, w1.URL = true, []string{"booking.paid"}, "https://a.example/new"
			if err := s.PutWebhook(ctx, w1); err != nil {
				t.Fatal(err)
			}
			ws, _ = s.Webhooks(ctx, "wa")
			if !ws[0].Disabled || ws[0].Events[0] != "booking.paid" || ws[0].URL != "https://a.example/new" {
				t.Fatalf("updated: %+v", ws[0])
			}
			// another venue can't take or delete it
			if err := s.PutWebhook(ctx, store.Webhook{ID: "wh1", VenueID: "wb", URL: "https://evil.example"}); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("taken over: %v", err)
			}
			if err := s.DeleteWebhook(ctx, "wb", "wh1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("deleted by another venue: %v", err)
			}

			mk := func(id, hook, status string, age time.Duration) store.Delivery {
				return store.Delivery{ID: id, VenueID: "wa", WebhookID: hook, Event: "booking.created", BookingID: "b1", Status: status, CreatedAt: now.Add(-age)}
			}
			for _, d := range []store.Delivery{mk("ev1", "wh1", store.EmailSent, 48*time.Hour), mk("ev2", "wh1", store.EmailFailed, time.Hour),
				mk("ev3", "wh2", store.EmailPending, 0)} {
				if err := s.InsertDelivery(ctx, d); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.InsertDelivery(ctx, mk("ev1", "wh1", store.EmailPending, 0)); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("duplicate: %v", err)
			}
			open, err := s.OpenDeliveries(ctx, "wa")
			if err != nil || len(open) != 2 || open[0].ID != "ev2" || open[1].ID != "ev3" {
				t.Fatalf("open: %+v %v", open, err)
			}
			tried := now.Add(time.Minute)
			d := open[0]
			d.Status, d.Attempts, d.Code, d.Error, d.TriedAt, d.SentAt = store.EmailSent, 3, 204, "", &tried, &tried
			if err := s.UpdateDelivery(ctx, d); err != nil {
				t.Fatal(err)
			}
			ds, err := s.WebhookDeliveries(ctx, "wa", "wh1")
			if err != nil || len(ds) != 2 || ds[0].ID != "ev2" || ds[0].Code != 204 || ds[0].Attempts != 3 || ds[0].SentAt == nil {
				t.Fatalf("log: %+v %v", ds, err)
			}
			if err := s.DeleteDeliveries(ctx, "wa", now.Add(-24*time.Hour)); err != nil {
				t.Fatal(err)
			}
			if ds, _ := s.WebhookDeliveries(ctx, "wa", "wh1"); len(ds) != 1 {
				t.Fatalf("pruned: %+v", ds)
			}
			// kept when the venue's data is wiped (restores), gone with the venue
			_ = s.DeleteVenueData(ctx, "wa")
			if ws, _ := s.Webhooks(ctx, "wa"); len(ws) != 2 {
				t.Fatalf("after wipe: %+v", ws)
			}
			if err := s.DeleteWebhook(ctx, "wa", "wh2"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteVenue(ctx, "wa"); err != nil {
				t.Fatal(err)
			}
			if ws, _ := s.Webhooks(ctx, "wa"); len(ws) != 0 {
				t.Fatalf("after delete: %+v", ws)
			}
			if ds, _ := s.WebhookDeliveries(ctx, "wa", "wh1"); len(ds) != 0 {
				t.Fatalf("log after delete: %+v", ds)
			}
			if ws, _ := s.Webhooks(ctx, "wb"); len(ws) != 1 {
				t.Fatalf("other venue: %+v", ws)
			}
		})
	}
}

func TestStoreOptOuts(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			h := "a1b2c3d4e5f60718293a4b5c6d7e8f90"
			if err := s.PutOptOut(ctx, store.OptOut{VenueID: "oa", EmailHash: h, CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			// an earlier time never moves it back; a later one moves it on
			_ = s.PutOptOut(ctx, store.OptOut{VenueID: "oa", EmailHash: h, CreatedAt: now.Add(-time.Hour)})
			os, err := s.OptOuts(ctx, "oa")
			if err != nil || len(os) != 1 || !os[0].CreatedAt.Equal(now) {
				t.Fatalf("back: %+v %v", os, err)
			}
			_ = s.PutOptOut(ctx, store.OptOut{VenueID: "oa", EmailHash: h, CreatedAt: now.Add(time.Hour)})
			if os, _ := s.OptOuts(ctx, "oa"); len(os) != 1 || !os[0].CreatedAt.Equal(now.Add(time.Hour)) {
				t.Fatalf("forward: %+v", os)
			}
			if os, _ := s.OptOuts(ctx, "ob"); len(os) != 0 {
				t.Fatalf("other venue: %+v", os)
			}
			_ = s.DeleteVenueData(ctx, "oa") // kept when the data is wiped (restores)
			if os, _ := s.OptOuts(ctx, "oa"); len(os) != 1 {
				t.Fatalf("after wipe: %+v", os)
			}
			if err := s.DeleteVenue(ctx, "oa"); err != nil {
				t.Fatal(err)
			}
			if os, _ := s.OptOuts(ctx, "oa"); len(os) != 0 {
				t.Fatalf("after delete: %+v", os)
			}
		})
	}
}

func TestStoreInvites(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			mk := func(venue, email string, age time.Duration) store.Invite {
				return store.Invite{VenueID: venue, Email: email, Role: "book", InvitedBy: "owner@example.com", CreatedAt: now.Add(-age), ExpiresAt: now.Add(30 * 24 * time.Hour)}
			}
			for _, i := range []store.Invite{mk("ia", "anna@example.com", time.Hour), mk("ia", "ben@example.com", 0), mk("ib", "anna@example.com", 0)} {
				if err := s.PutInvite(ctx, i); err != nil {
					t.Fatal(err)
				}
			}
			// again for the same address: replaced, not doubled
			again := mk("ia", "anna@example.com", time.Hour)
			again.Role = "admin"
			if err := s.PutInvite(ctx, again); err != nil {
				t.Fatal(err)
			}
			is, err := s.VenueInvites(ctx, "ia")
			if err != nil || len(is) != 2 || is[0].Email != "anna@example.com" || is[0].Role != "admin" || is[0].ID != store.InviteID("ia", "Anna@Example.com") {
				t.Fatalf("venue: %+v %v", is, err)
			}
			if is, _ := s.EmailInvites(ctx, " ANNA@example.com"); len(is) != 2 {
				t.Fatalf("by email: %+v", is)
			}
			if err := s.DeleteInvite(ctx, "ib", is[0].ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("other venue deleted it: %v", err)
			}
			if err := s.DeleteInvite(ctx, "ia", store.InviteID("ia", "anna@example.com")); err != nil {
				t.Fatal(err)
			}
			if is, _ := s.EmailInvites(ctx, "anna@example.com"); len(is) != 1 || is[0].VenueID != "ib" {
				t.Fatalf("after delete: %+v", is)
			}
			if err := s.DeleteVenue(ctx, "ia"); err != nil {
				t.Fatal(err)
			}
			if is, _ := s.VenueInvites(ctx, "ia"); len(is) != 0 {
				t.Fatalf("after venue delete: %+v", is)
			}
		})
	}
}

// UC #29: who did what on a booking, kept with the venue (restores keep
// it), deleted with the venue
func TestAuditLog(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			t.Cleanup(func() { _ = s.DeleteVenue(ctx, "au") })
			base := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			for i, a := range []string{"created", "changed", "cancelled"} {
				e := store.AuditEntry{ID: fmt.Sprintf("au-%d", i), VenueID: "au", BookingID: "b1", At: base.Add(time.Duration(i) * time.Minute),
					Actor: "anna@example.com", Action: a, Detail: "Sa., 12.12. 16:00–18:00"}
				if err := s.InsertAudit(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			_ = s.InsertAudit(ctx, store.AuditEntry{ID: "au-x", VenueID: "au", BookingID: "b2", At: base, Actor: "x", Action: "created"})
			_ = s.InsertAudit(ctx, store.AuditEntry{ID: "au-y", VenueID: "other", BookingID: "b1", At: base, Actor: "x", Action: "created"})
			t.Cleanup(func() { _ = s.DeleteVenue(ctx, "other") })
			es, err := s.BookingAudit(ctx, "au", "b1")
			if err != nil || len(es) != 3 || es[0].Action != "created" || es[2].Action != "cancelled" || es[1].Actor != "anna@example.com" || !es[0].At.Equal(base) {
				t.Fatalf("%v %+v", err, es)
			}
			// restoring a backup (DeleteVenueData) keeps the log
			if err := s.DeleteVenueData(ctx, "au"); err != nil {
				t.Fatal(err)
			}
			if es, _ := s.BookingAudit(ctx, "au", "b1"); len(es) != 3 {
				t.Fatalf("after restore: %d", len(es))
			}
			if err := s.DeleteVenue(ctx, "au"); err != nil {
				t.Fatal(err)
			}
			if es, _ := s.BookingAudit(ctx, "au", "b1"); len(es) != 0 {
				t.Fatalf("after deleting the venue: %d", len(es))
			}
		})
	}
}

// UC #29: a team member's devices get push notifications
func TestPushSubs(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			t.Cleanup(func() { _ = s.DeleteVenue(ctx, "pu") })
			now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			p := store.PushSub{ID: store.PushSubID("pu", "https://fcm.googleapis.com/x"), VenueID: "pu", UserID: "u1",
				Endpoint: "https://fcm.googleapis.com/x", P256dh: "k1", Auth: "a1", Lang: "de", CreatedAt: now}
			if err := s.PutPushSub(ctx, p); err != nil {
				t.Fatal(err)
			}
			// the same device again (new keys): replaced, not doubled
			p.P256dh, p.UserID = "k2", "u2"
			if err := s.PutPushSub(ctx, p); err != nil {
				t.Fatal(err)
			}
			ps, err := s.PushSubs(ctx, "pu")
			if err != nil || len(ps) != 1 || ps[0].P256dh != "k2" || ps[0].UserID != "u2" || ps[0].Endpoint != p.Endpoint {
				t.Fatalf("%v %+v", err, ps)
			}
			if store.PushSubID("other", p.Endpoint) == p.ID {
				t.Fatal("id not per venue")
			}
			if err := s.DeletePushSub(ctx, p.ID); err != nil {
				t.Fatal(err)
			}
			if ps, _ := s.PushSubs(ctx, "pu"); len(ps) != 0 {
				t.Fatalf("after delete: %+v", ps)
			}
		})
	}
}

// Billing payments are kept for accounting: upserted by Mollie id, listed
// newest first, and not removed with the venue.
func TestStoreBillingPayments(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			if _, err := s.GetBillingPayment(ctx, "tr_x"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing: %v", err)
			}
			p := store.BillingPayment{ID: "tr_1", VenueID: "bv", Purpose: "checkout", Tier: "basic", Amount: 2900, Currency: "EUR", Status: "open",
				CreatedAt: now, VenueName: "Kegel & Co", PayerEmail: "o@x.test"}
			if err := s.PutBillingPayment(ctx, p); err != nil {
				t.Fatal(err)
			}
			end := now.AddDate(0, 1, 0)
			p.Status, p.PaidAt, p.PeriodStart, p.PeriodEnd = "paid", &now, &now, &end
			p.Amount, p.Net, p.VAT, p.VATRate, p.SellerVATID, p.TaxNote = 3596, 2900, 696, 2400, "EE102345678", "note"
			if err := s.PutBillingPayment(ctx, p); err != nil {
				t.Fatal(err)
			}
			later := store.BillingPayment{ID: "tr_2", VenueID: "bv", Purpose: "recurring", Tier: "basic", Amount: 2900, Currency: "EUR", Status: "failed", CreatedAt: now.Add(time.Hour)}
			if err := s.PutBillingPayment(ctx, later); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetBillingPayment(ctx, "tr_1")
			if err != nil || got.Status != "paid" || !got.PeriodEnd.Equal(end) || got.VenueName != "Kegel & Co" ||
				got.Amount != 3596 || got.Net != 2900 || got.VAT != 696 || got.VATRate != 2400 || got.ReverseCharge || got.SellerVATID != "EE102345678" || got.TaxNote != "note" {
				t.Fatalf("get: %+v %v", got, err)
			}
			ps, _ := s.VenueBillingPayments(ctx, "bv")
			if len(ps) != 2 || ps[0].ID != "tr_2" {
				t.Fatalf("list: %+v", ps)
			}
			if err := s.DeleteVenue(ctx, "bv"); err != nil {
				t.Fatal(err)
			}
			if ps, _ := s.VenueBillingPayments(ctx, "bv"); len(ps) != 2 {
				t.Fatalf("deleted with the venue: %+v", ps)
			}
		})
	}
}

// The invoice register: numbers are unique (a taken number is a
// conflict), the last number is found, invoices outlive the venue.
func TestStoreInvoices(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if n, err := s.LastInvoiceNumber(ctx); err != nil || n != 0 {
				t.Fatalf("empty: %d %v", n, err)
			}
			now := time.Now().UTC().Truncate(time.Second)
			inv := func(n int64, pay string) store.Invoice {
				return store.Invoice{ID: store.InvoiceID(n), Number: n, PaymentID: pay, VenueID: "iv", BuyerName: "Kegel & Co", BuyerEmail: "o@x.test",
					Description: "Basic", PeriodFrom: now, PeriodTo: now.AddDate(0, 1, 0), Amount: 2900, Currency: "EUR", IssuedAt: now, PaidAt: now, Status: "paid"}
			}
			rc := inv(2, "tr_b")
			rc.Net, rc.ReverseCharge, rc.BuyerVATID, rc.SellerVATID = 2900, true, "DE123456789", "EE102345678"
			for i, x := range []store.Invoice{inv(1, "tr_a"), rc, inv(10, "tr_c")} {
				if err := s.InsertInvoice(ctx, x); err != nil {
					t.Fatal(i, err)
				}
			}
			if err := s.InsertInvoice(ctx, inv(2, "tr_d")); !errors.Is(err, store.ErrConflict) {
				t.Fatalf("taken number: %v", err)
			}
			if n, _ := s.LastInvoiceNumber(ctx); n != 10 {
				t.Fatalf("last: %d", n)
			}
			got, err := s.InvoiceByPayment(ctx, "tr_b")
			if err != nil || got.Number != 2 || got.BuyerName != "Kegel & Co" || !got.PeriodTo.Equal(now.AddDate(0, 1, 0)) ||
				got.Net != 2900 || !got.ReverseCharge || got.BuyerVATID != "DE123456789" || got.SellerVATID != "EE102345678" {
				t.Fatalf("by payment: %+v %v", got, err)
			}
			if err := s.MarkInvoiceMailed(ctx, got.ID, &now, nil); err != nil {
				t.Fatal(err)
			}
			if err := s.MarkInvoiceMailed(ctx, got.ID, nil, &now); err != nil {
				t.Fatal(err)
			}
			got.Status, got.MailedAt = "charged_back", nil // the status only
			if err := s.UpdateInvoice(ctx, got); err != nil {
				t.Fatal(err)
			}
			list, _ := s.VenueInvoices(ctx, "iv")
			if len(list) != 3 || list[0].Number != 10 || list[2].Number != 1 || list[1].Status != "charged_back" || list[1].MailedAt == nil || list[1].CopiedAt == nil {
				t.Fatalf("list: %+v", list)
			}
			s.DeleteVenue(ctx, "iv")
			if list, _ := s.VenueInvoices(ctx, "iv"); len(list) != 3 {
				t.Fatal("deleted with the venue")
			}
		})
	}
}

func TestStoreInbox(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			th := store.Thread{ID: "th1", VenueID: "iv", Subject: "Hilfe", Status: store.ThreadOpen, CreatedAt: at(9), CreatedBy: "o@x.test", UpdatedAt: at(9), LastFrom: "venue"}
			ann := store.Thread{ID: "th2", Subject: "Neu", Announcement: true, Status: store.ThreadClosed, CreatedAt: at(10), UpdatedAt: at(10), LastFrom: "platform"}
			other := store.Thread{ID: "th3", VenueID: "ov", Subject: "x", Status: store.ThreadOpen, CreatedAt: at(8), UpdatedAt: at(8), LastFrom: "venue"}
			for _, x := range []store.Thread{th, ann, other} {
				if err := s.PutThread(ctx, x); err != nil {
					t.Fatal(err)
				}
			}
			th.Status, th.UpdatedAt, th.LastFrom = store.ThreadWaiting, at(11), "platform"
			if err := s.PutThread(ctx, th); err != nil { // replace
				t.Fatal(err)
			}
			if got, err := s.GetThread(ctx, "th1"); err != nil || got.Status != store.ThreadWaiting || !got.UpdatedAt.Equal(at(11)) || got.Subject != "Hilfe" {
				t.Fatalf("get: %+v %v", got, err)
			}
			if _, err := s.GetThread(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
				t.Fatal(err)
			}
			if ts, _ := s.Threads(ctx, "iv"); len(ts) != 1 || ts[0].ID != "th1" {
				t.Fatalf("venue: %+v", ts)
			}
			if ts, _ := s.Threads(ctx, ""); len(ts) != 1 || ts[0].ID != "th2" || !ts[0].Announcement {
				t.Fatalf("announcements: %+v", ts)
			}
			if ts, _ := s.AllThreads(ctx); len(ts) != 3 || ts[0].ID != "th1" || ts[2].ID != "th3" {
				t.Fatalf("all, newest first: %+v", ts)
			}
			for i, m := range []store.ThreadMessage{
				{ID: "m2", ThreadID: "th1", VenueID: "iv", From: "platform", Author: "b@x.test", Body: "Antwort", CreatedAt: at(11)},
				{ID: "m1", ThreadID: "th1", VenueID: "iv", From: "venue", Author: "o@x.test", Body: "Frage", CreatedAt: at(9)},
				{ID: "m3", ThreadID: "th1", VenueID: "iv", From: "platform", Author: "b@x.test", Body: "Notiz", Internal: true, CreatedAt: at(11)},
				{ID: "m4", ThreadID: "th3", VenueID: "ov", From: "venue", Body: "x", CreatedAt: at(8)},
			} {
				if err := s.InsertThreadMessage(ctx, m); err != nil {
					t.Fatal(i, err)
				}
			}
			ms, err := s.ThreadMessages(ctx, "th1")
			if err != nil || len(ms) != 3 || ms[0].ID != "m1" || ms[1].ID != "m2" || !ms[2].Internal || ms[0].From != "venue" {
				t.Fatalf("messages: %+v %v", ms, err)
			}
			for _, r := range []store.ThreadRead{
				{ID: store.ThreadReadID("th1", "iv"), ThreadID: "th1", Party: "iv", ReadAt: at(9)},
				{ID: store.ThreadReadID("th2", "iv"), ThreadID: "th2", Party: "iv", ReadAt: at(10)},
				{ID: store.ThreadReadID("th1", store.PlatformParty), ThreadID: "th1", Party: store.PlatformParty, ReadAt: at(11)},
				{ID: store.ThreadReadID("th1", "iv"), ThreadID: "th1", Party: "iv", ReadAt: at(12)}, // again: later
			} {
				if err := s.PutThreadRead(ctx, r); err != nil {
					t.Fatal(err)
				}
			}
			rs, err := s.ThreadReads(ctx, "iv")
			if err != nil || len(rs) != 2 || !rs["th1"].Equal(at(12)) || !rs["th2"].Equal(at(10)) {
				t.Fatalf("reads: %+v %v", rs, err)
			}
			if rs, _ := s.ThreadReads(ctx, store.PlatformParty); len(rs) != 1 {
				t.Fatalf("platform reads: %+v", rs)
			}
		})
	}
}

func TestStoreAccessLog(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			for _, e := range []store.AccessLogEntry{
				{ID: "a1", VenueID: "av", UserID: "u1", Email: "b@x.test", Reason: "Support-Anfrage", At: at(9), Until: at(11)},
				{ID: "a2", VenueID: "av", UserID: "u1", Email: "b@x.test", Reason: "Fehler prüfen", At: at(14), Until: at(16)},
				{ID: "a3", VenueID: "other", UserID: "u1", Email: "b@x.test", Reason: "x", At: at(10), Until: at(12)},
			} {
				if err := s.InsertAccessLog(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			es, err := s.VenueAccessLog(ctx, "av")
			if err != nil || len(es) != 2 || es[0].ID != "a2" || es[1].Reason != "Support-Anfrage" || !es[1].Until.Equal(at(11)) {
				t.Fatalf("log: %+v %v", es, err)
			}
		})
	}
}

func TestStoreMollieLinks(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Second)
			if _, err := s.GetMollieLink(ctx, "mv"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("none: %v", err)
			}
			l := store.MollieLink{ID: "mv", AccessToken: "enc-a", RefreshToken: "enc-r", ExpiresAt: now.Add(time.Hour), ProfileID: "pfl_1",
				OrgName: "Kegelwelt GmbH", Testmode: true, ConnectedAt: now, ConnectedBy: "o@example.com"}
			if err := s.PutMollieLink(ctx, l); err != nil {
				t.Fatal(err)
			}
			l.AccessToken, l.ExpiresAt = "enc-b", now.Add(2*time.Hour)
			if err := s.PutMollieLink(ctx, l); err != nil {
				t.Fatal(err)
			}
			got, err := s.GetMollieLink(ctx, "mv")
			if err != nil || got.AccessToken != "enc-b" || got.ProfileID != "pfl_1" || !got.Testmode || !got.ExpiresAt.Equal(now.Add(2*time.Hour)) || got.FailedAt != nil {
				t.Fatalf("get: %+v %v", got, err)
			}
			if err := s.DeleteMollieLink(ctx, "mv"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.GetMollieLink(ctx, "mv"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("after delete: %v", err)
			}
			if err := s.DeleteMollieLink(ctx, "mv"); err != nil {
				t.Fatalf("again: %v", err)
			}
		})
	}
}

// Booking references are the start of the booking id: found by prefix,
// per venue, whatever the status.
func TestStoreBookingsByIDPrefix(t *testing.T) {
	for name, s := range stores(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			ids := map[string]string{"e6eae1e4aa01": "rv", "e6eae1e4bb02": "rv", "e6eae1e5cc03": "rv", "e6eae1e4dd04": "rv-other", "cp0011aabb": "rv"}
			for id, venue := range ids {
				b := store.Booking{ID: id, VenueID: venue, Status: store.Cancelled, Guests: 2, Date: "2026-12-05", Start: at(12), End: at(13), CreatedAt: at(10)}
				if err := s.InsertBooking(ctx, b); err != nil {
					t.Fatal(err)
				}
			}
			bs, err := s.BookingsByIDPrefix(ctx, "rv", "e6eae1e4")
			if err != nil || len(bs) != 2 || bs[0].ID != "e6eae1e4aa01" || bs[1].ID != "e6eae1e4bb02" {
				t.Fatalf("%+v %v", bs, err)
			}
			if bs, _ := s.BookingsByIDPrefix(ctx, "rv", "cp0011aa"); len(bs) != 1 {
				t.Fatalf("imported ids: %d", len(bs))
			}
			for _, bad := range []string{"", "e6", "e6eae1e4*", "e6eae1e4,id"} {
				if bs, err := s.BookingsByIDPrefix(ctx, "rv", bad); err != nil || len(bs) != 0 {
					t.Errorf("%q: %d %v", bad, len(bs), err)
				}
			}
		})
	}
}
