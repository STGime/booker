package engine_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// a venue with tables of different sizes and a table-by-seats offer
func seatsVenue(seats ...int) engine.Venue {
	v := engine.Venue{ID: "v", Name: "V", TimeZone: "Europe/Berlin", DefaultLang: "de",
		ResourceTypes: []engine.ResourceType{{ID: "table", Name: engine.I18n{"en": "Table"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}}},
		Offers: []engine.Offer{{ID: "party", Name: engine.I18n{"en": "Party"}, Durations: []engine.Minutes{120}, MinGuests: 1, MaxGuests: 20,
			Requirements: []engine.Requirement{{TypeID: "table", Count: engine.Quantity{BySeats: true}}}}},
	}
	for i, s := range seats {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("t%d", i+1), TypeID: "table", Name: fmt.Sprintf("T%d", i+1), Capacity: 1, Seats: s, Sort: i + 1})
	}
	v.Hours = map[time.Weekday][]engine.Window{}
	for d := 0; d < 7; d++ {
		v.Hours[time.Weekday(d)] = []engine.Window{{From: 10 * 60, To: 22 * 60}}
	}
	return v
}

func tablesOf(o engine.Option) []string {
	var ids []string
	for _, a := range o.Allocations {
		ids = append(ids, a.ResourceID)
	}
	return ids
}

func TestTablesBySeats(t *testing.T) {
	cases := []struct {
		name   string
		seats  []int
		guests int
		taken  []string // tables already booked at that time
		want   string   // chosen tables, "" = not bookable
	}{
		{"smallest table that fits", []int{20, 8, 12}, 7, nil, "[t2]"},
		{"exact fit", []int{20, 8, 12}, 12, nil, "[t3]"},
		{"big table", []int{20, 8, 12}, 18, nil, "[t1]"},
		{"combine neighbours", []int{20, 8, 12}, 25, nil, "[t1 t2]"},
		{"three tables", []int{20, 8, 12}, 38, nil, "[t1 t2 t3]"},
		{"combine when the big one is taken", []int{20, 8, 12}, 18, []string{"t1"}, "[t2 t3]"},
		{"side by side beats less waste", []int{10, 10, 4, 30}, 34, nil, "[t3 t4]"},
		{"fewest tables first", []int{10, 10, 10, 30}, 25, nil, "[t4]"},
		{"too many", []int{20, 8, 12}, 41, nil, ""},
		{"all taken", []int{20}, 5, []string{"t1"}, ""},
	}
	for _, c := range cases {
		v := seatsVenue(c.seats...)
		total := 0
		for _, x := range c.seats {
			total += x
		}
		v.Offers[0].MaxGuests = max(total, 1)
		e, err := engine.New(v)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		start := time.Date(2026, 12, 12, 14, 0, 0, 0, time.FixedZone("CET", 3600))
		var occ []engine.Allocation
		for _, id := range c.taken {
			occ = append(occ, engine.Allocation{ResourceID: id, Start: start, End: start.Add(2 * time.Hour), Units: 1})
		}
		o, err := e.Check(engine.Query{OfferID: "party", Guests: c.guests, Date: "2026-12-12", Duration: 120, Channel: engine.Online}, start, occ)
		got := ""
		if err == nil {
			got = fmt.Sprint(tablesOf(o))
		}
		if got != c.want {
			t.Errorf("%s: got %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

func TestSeatsConfig(t *testing.T) {
	v := seatsVenue(20, 0)
	var ce *engine.ConfigError
	if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "seats_missing" {
		t.Fatalf("table without seats: %v", err)
	}
	v = seatsVenue(20, 8)
	v.Offers[0].MaxGuests = 40
	if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "seats_too_few" {
		t.Fatalf("more guests than seats: %v", err)
	}
	v.Offers[0].MaxGuests = 28
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestVenueLimit(t *testing.T) {
	v := seatsVenue(20)
	v.MaxGuestsAtOnce = -1
	var ce *engine.ConfigError
	if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "max_guests_at_once" {
		t.Fatalf("negative limit: %v", err)
	}
}
