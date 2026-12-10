package booking_test

import (
	"testing"

	"github.com/STGime/booker/internal/engine"
)

// UC (landing page): a package uses several kinds of resources for
// different times — a party table for three hours and two bowling lanes
// for two of them — booked at once with one confirmation.
func TestPackageWithPartsOfDifferentLength(t *testing.T) {
	s, mem, _ := setup(t, func(v *engine.Venue) {
		v.Offers = append(v.Offers, engine.Offer{
			ID: "table-and-lanes", Name: engine.I18n{"en": "Table 3 h + 2 lanes 2 h"},
			Requirements: []engine.Requirement{
				{TypeID: "table", Count: engine.Quantity{Fixed: 1}},
				{TypeID: "lane", Count: engine.Quantity{Fixed: 2}, Offset: 60, Duration: 120},
			},
			Durations: []engine.Minutes{180}, MinGuests: 2, MaxGuests: 12,
		})
	})
	r := req("table-and-lanes", 10, 180, at(15, 0))
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 59))
	var tables, lanes int
	for _, a := range as {
		if a.BookingID != b.ID {
			continue
		}
		switch a.ResourceID[:4] {
		case "tabl":
			tables++
			if !a.Start.Equal(at(15, 0)) || !a.End.Equal(at(18, 0)) {
				t.Fatalf("table %v–%v, want 15:00–18:00", a.Start, a.End)
			}
		case "lane":
			lanes++
			if !a.Start.Equal(at(16, 0)) || !a.End.Equal(at(18, 0)) {
				t.Fatalf("lane %v–%v, want 16:00–18:00", a.Start, a.End)
			}
		}
	}
	if tables != 1 || lanes != 2 {
		t.Fatalf("one booking should hold 1 table and 2 lanes: %d tables, %d lanes", tables, lanes)
	}
	// all or nothing: with only one lane free in the second hour, the
	// package isn't offered at that start and booking it fails whole
	s2, mem2, _ := setup(t, lanesOnly(2), func(v *engine.Venue) {
		v.Offers = append(v.Offers, engine.Offer{
			ID: "table-and-lanes", Name: engine.I18n{"en": "x"},
			Requirements: []engine.Requirement{{TypeID: "table", Count: engine.Quantity{Fixed: 1}},
				{TypeID: "lane", Count: engine.Quantity{Fixed: 2}, Offset: 60, Duration: 120}},
			Durations: []engine.Minutes{180}, MinGuests: 2, MaxGuests: 12,
		})
	})
	taken, err := s2.Book(ctx, "schwarzlicht-insel", staffReq("Bert", "bert@example.com", "0301", at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s2.Book(ctx, "schwarzlicht-insel", r); err == nil {
		t.Fatal("booked with too few lanes")
	}
	as2, _ := mem2.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 59))
	for _, a := range as2 {
		if a.BookingID != taken.ID {
			t.Fatalf("partial allocation left: %+v", a)
		}
	}
}
