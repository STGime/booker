package engine_test

import (
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// A kind of table with no tables yet (an area just made through the
// CentralPlanner-compatible API) is valid and simply never free; a pool
// still needs its resource.
func TestTypeWithoutResources(t *testing.T) {
	v := engine.Venue{ID: "v", Name: "V", TimeZone: "Europe/Berlin", DefaultLang: "de",
		ResourceTypes: []engine.ResourceType{{ID: "garden", Name: engine.I18n{"de": "Garten"}, Rule: engine.SlotRule{StartEvery: 15, Unit: 15}}},
		Hours:         map[time.Weekday][]engine.Window{time.Saturday: {{From: 600, To: 1320}}},
		Offers: []engine.Offer{{ID: "garden", Name: engine.I18n{"de": "Garten"}, Durations: []engine.Minutes{90}, MinGuests: 1, MaxGuests: 30,
			Requirements: []engine.Requirement{{TypeID: "garden", Count: engine.Quantity{BySeats: true}}}}}}
	e, err := engine.New(v)
	if err != nil {
		t.Fatalf("no tables yet: %v", err)
	}
	loc, _ := time.LoadLocation("Europe/Berlin")
	opts, err := e.Options(engine.Query{OfferID: "garden", Guests: 2, Duration: 90, Date: "2026-12-05", Now: time.Date(2026, 12, 1, 0, 0, 0, 0, loc)}, nil)
	if err != nil || len(opts) != 0 {
		t.Fatalf("free without tables: %v %v", opts, err)
	}
	v.ResourceTypes[0].Pool = true
	if _, err := engine.New(v); err == nil {
		t.Fatal("pool without its resource")
	}
}
