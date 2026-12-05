package store_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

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
	if err := eb.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = eb.DropAll(context.Background()) })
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
				Lang: "de", Price: 22500, Deposit: 5000, HoldExpires: &exp, ManageToken: "tok", CreatedAt: at(10)}
			if err := s.InsertBooking(ctx, b); err != nil {
				t.Fatal(err)
			}
			gb, err := s.GetBooking(ctx, "b1")
			if err != nil || gb.Guests != 9 || !gb.Start.Equal(at(16)) || gb.HoldExpires == nil || !gb.HoldExpires.Equal(exp) {
				t.Fatalf("booking round trip: %v %+v", err, gb)
			}
			gb.Status, gb.HoldExpires, gb.PaymentID = store.Confirmed, nil, "tr_1"
			if err := s.UpdateBooking(ctx, gb); err != nil {
				t.Fatal(err)
			}
			gb, _ = s.GetBooking(ctx, "b1")
			if gb.Status != store.Confirmed || gb.HoldExpires != nil || gb.PaymentID != "tr_1" {
				t.Fatalf("update: %+v", gb)
			}
			if _, err := s.GetBooking(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("missing booking: %v", err)
			}
			bs, err := s.Bookings(ctx, v.ID, at(0), at(23))
			if err != nil || len(bs) != 1 {
				t.Fatalf("bookings range: %v %d", err, len(bs))
			}
			if bs, _ := s.Bookings(ctx, v.ID, at(17), at(23)); len(bs) != 0 {
				t.Fatal("range filters by start")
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
			if err := s.ClearExpiry(ctx, "b1"); err != nil {
				t.Fatal(err)
			}
			got3, _ = s.Allocations(ctx, v.ID, at(0), at(23))
			for _, a := range got3 {
				if a.BookingID == "b1" && a.ExpiresAt != nil {
					t.Fatal("expiry not cleared")
				}
			}
			if err := s.DeleteAllocations(ctx, "b1"); err != nil {
				t.Fatal(err)
			}
			got3, _ = s.Allocations(ctx, v.ID, at(0), at(23))
			if len(got3) != 1 || got3[0].ID != "a3" {
				t.Fatalf("delete by booking: %+v", got3)
			}
			if err := s.DeleteAllocations(ctx, "bl1"); err != nil {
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
			if err := s.DeleteBlock(ctx, "bl1"); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteBlock(ctx, "bl1"); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("second delete: %v", err)
			}
		})
	}
}
