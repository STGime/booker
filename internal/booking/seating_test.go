package booking_test

import (
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func withTerrace(v *engine.Venue) {
	v.ResourceTypes = append(v.ResourceTypes, engine.ResourceType{ID: "terrace", Name: engine.I18n{"en": "Terrace", "de": "Terrasse"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}})
	for i, id := range []string{"ter-1", "ter-2"} {
		v.Resources = append(v.Resources, engine.Resource{ID: id, TypeID: "terrace", Name: id, Capacity: 1, Seats: 20, Sort: i})
	}
	for i := range v.Offers {
		if v.Offers[i].ID == "bowling-table" {
			v.Offers[i].Requirements[0].Alternatives = []string{"terrace"}
		}
	}
}

// A guest who chose the terrace gets a terrace table, and keeps the
// terrace when moving the booking.
func TestBookingKeepsSeating(t *testing.T) {
	s, mem, _ := setup(t, withTerrace)
	allocsOf := func(id string) []store.Allocation {
		as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(0, 0).AddDate(0, 0, 2))
		var out []store.Allocation
		for _, a := range as {
			if a.BookingID == id {
				out = append(out, a)
			}
		}
		return out
	}
	r := req("bowling-table", 6, 60, at(16, 0))
	r.Seating = "terrace"
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if b.Seating != "terrace" {
		t.Fatalf("seating %q", b.Seating)
	}
	as := allocsOf(b.ID)
	if len(as) != 1 || as[0].ResourceID[:4] != "ter-" {
		t.Fatalf("allocations %v", as)
	}
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Online})
	if err != nil {
		t.Fatal(err)
	}
	if as := allocsOf(nb.ID); len(as) != 1 || as[0].ResourceID[:4] != "ter-" {
		t.Fatalf("moved off the terrace: %v", as)
	}
	// a choice the offer doesn't have is refused
	r.Seating = "lane"
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); err == nil {
		t.Fatal("bad seating booked")
	}
}
