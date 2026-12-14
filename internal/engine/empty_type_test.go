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

func TestStaffDurations(t *testing.T) {
	v := engine.Venue{ID: "v", Name: "V", TimeZone: "Europe/Berlin", DefaultLang: "de",
		ResourceTypes: []engine.ResourceType{{ID: "lane", Name: engine.I18n{"de": "Bahn"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}},
			{ID: "golf", Name: engine.I18n{"de": "Golf"}, Rule: engine.SlotRule{StartEvery: 15, Unit: 15}, Pool: true}},
		Resources: []engine.Resource{{ID: "l1", TypeID: "lane", Name: "1", Capacity: 1}, {ID: "g", TypeID: "golf", Name: "G", Capacity: 20}},
		Hours:     map[time.Weekday][]engine.Window{time.Saturday: {{From: 600, To: 1320}}},
		Offers: []engine.Offer{
			{ID: "bowl", Name: engine.I18n{"de": "B"}, Durations: []engine.Minutes{60}, MinGuests: 1, MaxGuests: 6, Requirements: []engine.Requirement{{TypeID: "lane"}}},
			{ID: "pack", Name: engine.I18n{"de": "P"}, Durations: []engine.Minutes{120}, MinGuests: 1, MaxGuests: 6,
				Requirements: []engine.Requirement{{TypeID: "lane", Duration: 60}, {TypeID: "golf", Offset: 60, Duration: 60}}}}}
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	bowl, _ := e.Offer("bowl")
	pack, _ := e.Offer("pack")
	for _, c := range []struct {
		o    engine.Offer
		d    engine.Minutes
		ch   engine.Channel
		want bool
	}{
		{bowl, 60, engine.Online, true}, {bowl, 120, engine.Online, false}, {bowl, 120, engine.Staff, true},
		{bowl, 90, engine.Staff, false}, {bowl, 25 * 60, engine.Staff, false}, {bowl, 0, engine.Staff, false},
		{pack, 120, engine.Staff, true}, {pack, 180, engine.Staff, false},
	} {
		if got := e.DurationOK(c.o, c.d, c.ch); got != c.want {
			t.Errorf("%s %d %s: %v", c.o.ID, c.d, c.ch, got)
		}
	}
}
