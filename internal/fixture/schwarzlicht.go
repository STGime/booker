// Package fixture holds venue configurations used in tests, demos and seeding.
package fixture

import (
	"fmt"
	"time"

	"github.com/STGime/booker/internal/engine"
)

func h(hh int) engine.Minutes { return engine.Minutes(hh * 60) }

// Schwarzlicht returns a configuration modelled on Schwarzlicht-Insel's public
// offers (Berlin): bowling lanes on full hours, minigolf and laser per person
// in 15-minute slots, party tables, and their packages. Counts, opening hours
// and some prices are assumptions for the pilot demo.
func Schwarzlicht() engine.Venue {
	v := engine.Venue{
		ID:          "schwarzlicht-insel",
		Name:        "Schwarzlicht-Insel",
		TimeZone:    "Europe/Berlin",
		DefaultLang: "de",
		ResourceTypes: []engine.ResourceType{
			{ID: "lane", Name: engine.I18n{"en": "Bowling lane", "de": "Bowlingbahn", "fr": "Piste de bowling"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}, Color: "#3b82f6"},
			{ID: "table", Name: engine.I18n{"en": "Party table", "de": "Partytisch", "fr": "Table de fête"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}, Color: "#2e9e5b"},
			{ID: "minigolf", Name: engine.I18n{"en": "Blacklight minigolf", "de": "Schwarzlicht-Minigolf", "fr": "Minigolf fluo"}, Rule: engine.SlotRule{StartEvery: 15, Unit: 15}, Pool: true, Color: "#f0a33a"},
			{ID: "laser", Name: engine.I18n{"en": "Laser mission", "de": "Laser-Mission", "fr": "Mission laser"}, Rule: engine.SlotRule{StartEvery: 15, Unit: 15}, Pool: true, Color: "#6d4bb8"},
		},
		Hours: map[time.Weekday][]engine.Window{
			time.Monday:    {{From: h(14), To: h(22)}},
			time.Tuesday:   {{From: h(14), To: h(22)}},
			time.Wednesday: {{From: h(14), To: h(22)}},
			time.Thursday:  {{From: h(14), To: h(22)}},
			time.Friday:    {{From: h(14), To: h(24)}},
			time.Saturday:  {{From: h(11), To: h(24)}},
			time.Sunday:    {{From: h(11), To: h(22)}},
		},
		Exceptions: map[string][]engine.Window{
			"2026-12-24": {},
			"2026-12-31": {{From: h(11), To: h(18)}},
		},
	}
	for i := 1; i <= 6; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("lane-%d", i), TypeID: "lane", Name: fmt.Sprintf("%d", i), Capacity: 1, Sort: i})
	}
	for i := 1; i <= 8; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("table-%d", i), TypeID: "table", Name: fmt.Sprintf("T%d", i), Capacity: 1, Seats: 20, Sort: i})
	}
	v.Resources = append(v.Resources,
		engine.Resource{ID: "minigolf", TypeID: "minigolf", Name: "Minigolf", Capacity: 40},
		engine.Resource{ID: "laser", TypeID: "laser", Name: "Laser", Capacity: 12},
	)
	lanes := engine.Quantity{PerGuests: 6, Max: 6}
	v.Offers = []engine.Offer{
		{
			ID:           "bowling",
			Name:         engine.I18n{"en": "Dark Olympic Bowling", "de": "Dark Olympic Bowling", "fr": "Dark Olympic Bowling"},
			Requirements: []engine.Requirement{{TypeID: "lane", Count: lanes}},
			Durations:    []engine.Minutes{60, 120, 180}, MinGuests: 1, MaxGuests: 36,
			Price: engine.Price{PerUnit: 3000, UnitType: "lane", PerHour: true},
		},
		{
			ID:   "kids-party",
			Name: engine.I18n{"en": "Kids' party: table + bowling", "de": "Kindergeburtstag: Tisch + Bowling", "fr": "Anniversaire enfant : table + bowling"},
			Requirements: []engine.Requirement{
				{TypeID: "table", Count: engine.Quantity{BySeats: true}},
				{TypeID: "lane", Count: lanes},
			},
			Durations: []engine.Minutes{60, 120, 180}, MinGuests: 4, MaxGuests: 24,
			Price: engine.Price{PerPerson: 1250, PerHour: true, Deposit: 5000, Categories: []engine.PriceCategory{
				{ID: "kids", Name: engine.I18n{"en": "Kids", "de": "Kinder", "fr": "Enfants"}, PerPerson: 1250},
				{ID: "adults", Name: engine.I18n{"en": "Adults", "de": "Erwachsene", "fr": "Adultes"}, PerPerson: 1590},
			}},
			AddOns: []engine.AddOn{
				{ID: "snacks", Name: engine.I18n{"en": "Snack platter", "de": "Snackteller", "fr": "Assiette de snacks"}, Price: 1490, Max: 3},
				{ID: "drinks", Name: engine.I18n{"en": "Soft drink for everyone", "de": "Softdrink für alle", "fr": "Soft pour tout le monde"}, Price: 290, PerPerson: true},
			},
		},
		{
			ID:   "olympic-trio",
			Name: engine.I18n{"en": "Dark Olympic: bowling, minigolf, laser, drink", "de": "Dark Olympic: Bowling, Minigolf, Laser, Getränk", "fr": "Dark Olympic : bowling, minigolf, laser, boisson"},
			Requirements: []engine.Requirement{
				{TypeID: "lane", Count: lanes, Duration: 60},
				{TypeID: "minigolf", Offset: 60, Duration: 45},
				{TypeID: "laser", Offset: 105, Duration: 15},
			},
			Durations: []engine.Minutes{120}, MinGuests: 2, MaxGuests: 12,
			Price: engine.Price{PerPerson: 2690},
		},
		{
			ID:   "olympic-party",
			Name: engine.I18n{"en": "OlympicParty: table, bowling, minigolf, laser, drink", "de": "OlympicParty: Tisch, Bowling, Minigolf, Laser, Getränk", "fr": "OlympicParty : table, bowling, minigolf, laser, boisson"},
			Requirements: []engine.Requirement{
				{TypeID: "table", Count: engine.Quantity{BySeats: true}, Duration: 180},
				{TypeID: "lane", Count: lanes, Duration: 60},
				{TypeID: "minigolf", Offset: 60, Duration: 45},
				{TypeID: "laser", Offset: 105, Duration: 15},
			},
			Durations: []engine.Minutes{180}, MinGuests: 6, MaxGuests: 12,
			Price: engine.Price{PerPerson: 3190, Deposit: 5000},
		},
		{
			ID:           "bowling-table",
			Name:         engine.I18n{"en": "Table at the lanes (no lane)", "de": "Tischreservierung für Bowling (ohne Bahn)", "fr": "Table près des pistes (sans piste)"},
			Requirements: []engine.Requirement{{TypeID: "table", Count: engine.Quantity{BySeats: true}}},
			Durations:    []engine.Minutes{60, 120, 180}, MinGuests: 2, MaxGuests: 10,
			Price: engine.Price{PerPerson: 1250},
		},
		{
			ID:           "minigolf",
			Name:         engine.I18n{"en": "Blacklight minigolf", "de": "Schwarzlicht-Minigolf", "fr": "Minigolf fluo"},
			Requirements: []engine.Requirement{{TypeID: "minigolf"}},
			Durations:    []engine.Minutes{45}, MinGuests: 1, MaxGuests: 20,
			Price: engine.Price{PerPerson: 900},
		},
	}
	return v
}

// Starter is the configuration a venue starts with when it signs up by
// itself: a few bowling lanes and one offer, to be changed in Settings.
func Starter(id, name, timeZone, lang string) engine.Venue {
	v := engine.Venue{
		ID: id, Name: name, TimeZone: timeZone, DefaultLang: lang,
		ResourceTypes: []engine.ResourceType{
			{ID: "lane", Name: engine.I18n{"en": "Bowling lane", "de": "Bowlingbahn", "fr": "Piste de bowling"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}},
		},
		Hours: map[time.Weekday][]engine.Window{},
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		v.Hours[d] = []engine.Window{{From: h(14), To: h(22)}}
	}
	for i := 1; i <= 4; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("lane-%d", i), TypeID: "lane", Name: fmt.Sprintf("%d", i), Capacity: 1, Sort: i})
	}
	v.Offers = []engine.Offer{{
		ID:           "bowling",
		Name:         engine.I18n{"en": "Bowling", "de": "Bowling", "fr": "Bowling"},
		Requirements: []engine.Requirement{{TypeID: "lane", Count: engine.Quantity{PerGuests: 6, Max: 4}}},
		Durations:    []engine.Minutes{60, 120}, MinGuests: 1, MaxGuests: 24,
		Price: engine.Price{PerUnit: 3000, UnitType: "lane", PerHour: true},
	}}
	return v
}
