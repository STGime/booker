package fixture

import (
	"fmt"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Setup is what a new venue says about itself in the signup wizard. The
// template turns it into a working configuration to adapt in Settings.
type Setup struct {
	Kind   string         // bowling, party, restaurant (anything else: bowling)
	Units  int            // lanes, party rooms or tables; 0: the template's default
	Opens  engine.Minutes // daily opening hours; Closes <= Opens: past midnight
	Closes engine.Minutes
	Closed []time.Weekday // days the venue is closed
	// DefaultHours: use the template's opening hours instead of Opens/Closes.
	DefaultHours bool
	Description  string // one line for guests, in the venue's language
}

// Template limits, so a wizard typo can't create 10,000 lanes.
const (
	MinUnits = 1
	MaxUnits = 60
)

// MinOpen: how long a template's venue must be open a day so that every
// offer can be booked at least once (its longest shortest duration).
var MinOpen = map[string]engine.Minutes{"bowling": 120, "party": 180, "restaurant": 90}

// Kinds lists the templates with their default number of units.
var Kinds = map[string]int{"bowling": 6, "party": 3, "restaurant": 12}

// Template builds a venue from the signup wizard's answers.
func Template(id, name, timeZone, lang string, s Setup) engine.Venue {
	if _, ok := Kinds[s.Kind]; !ok {
		s.Kind = "bowling"
	}
	n := s.Units
	if n == 0 {
		n = Kinds[s.Kind]
	}
	n = max(MinUnits, min(MaxUnits, n))
	v := engine.Venue{ID: id, Name: name, TimeZone: timeZone, DefaultLang: lang, Industry: s.Kind, Hours: map[time.Weekday][]engine.Window{}}
	if s.Description != "" {
		v.Description = engine.I18n{lang: s.Description}
	}
	opens, closes := s.Opens, s.Closes
	if s.DefaultHours {
		opens, closes = defaultHours(s.Kind)
	}
	if closes <= opens {
		closes += 24 * 60 // e.g. 18:00–02:00
	}
	shut := map[time.Weekday]bool{}
	for _, d := range s.Closed {
		shut[d] = true
	}
	for d := time.Sunday; d <= time.Saturday; d++ {
		if shut[d] {
			v.Hours[d] = []engine.Window{}
			continue
		}
		v.Hours[d] = []engine.Window{{From: opens, To: closes}}
	}
	switch s.Kind {
	case "party":
		partyVenue(&v, n)
	case "restaurant":
		restaurant(&v, n)
	default:
		bowlingCenter(&v, n)
	}
	return v
}

func defaultHours(kind string) (engine.Minutes, engine.Minutes) {
	switch kind {
	case "restaurant":
		return h(12), h(23)
	case "party":
		return h(10), h(22)
	}
	return h(14), h(23)
}

func name(en, de, fr string) engine.I18n { return engine.I18n{"en": en, "de": de, "fr": fr} }

// bowlingCenter: lanes on the full hour, a minigolf course shared per person
// in 15-minute slots, party tables, and a kids' party package.
func bowlingCenter(v *engine.Venue, lanes int) {
	v.ResourceTypes = []engine.ResourceType{
		{ID: "lane", Name: name("Bowling lane", "Bowlingbahn", "Piste de bowling"), Rule: engine.SlotRule{StartEvery: 60, Unit: 60}},
		{ID: "table", Name: name("Party table", "Partytisch", "Table de fête"), Rule: engine.SlotRule{StartEvery: 60, Unit: 60}},
		{ID: "minigolf", Name: name("Minigolf", "Minigolf", "Minigolf"), Rule: engine.SlotRule{StartEvery: 15, Unit: 15}, Pool: true},
	}
	for i := 1; i <= lanes; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("lane-%d", i), TypeID: "lane", Name: fmt.Sprintf("%d", i), Capacity: 1, Sort: i})
	}
	tables := max(1, (lanes+1)/2)
	for i := 1; i <= tables; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("table-%d", i), TypeID: "table", Name: fmt.Sprintf("T%d", i), Capacity: 1, Seats: 12, Sort: i})
	}
	v.Resources = append(v.Resources, engine.Resource{ID: "minigolf", TypeID: "minigolf", Name: "Minigolf", Capacity: 30, Sort: 1})
	most := min(4, lanes) // lanes one group gets at most
	perLane := engine.Quantity{PerGuests: 6, Max: most}
	party := min(24, 6*most, 12*tables)
	v.Offers = []engine.Offer{
		{
			ID: "bowling", Name: name("Bowling", "Bowling", "Bowling"),
			Requirements: []engine.Requirement{{TypeID: "lane", Count: perLane}},
			Durations:    []engine.Minutes{60, 120}, MinGuests: 1, MaxGuests: 6 * most,
			Price: engine.Price{PerUnit: 3000, UnitType: "lane", PerHour: true},
		},
		{
			ID: "minigolf", Name: name("Minigolf", "Minigolf", "Minigolf"),
			Requirements: []engine.Requirement{{TypeID: "minigolf"}},
			Durations:    []engine.Minutes{45}, MinGuests: 1, MaxGuests: 20,
			Price: engine.Price{PerPerson: 900},
		},
		{
			ID: "kids-party", Name: name("Kids' party: table + bowling", "Kindergeburtstag: Tisch + Bowling", "Anniversaire enfant : table + bowling"),
			Requirements: []engine.Requirement{
				{TypeID: "table", Count: engine.Quantity{BySeats: true}},
				{TypeID: "lane", Count: perLane},
			},
			Durations: []engine.Minutes{120, 180}, MinGuests: 4, MaxGuests: party,
			Price: engine.Price{PerPerson: 1250, PerHour: true},
		},
	}
}

// partyVenue: party rooms booked whole for a few hours.
func partyVenue(v *engine.Venue, rooms int) {
	v.ResourceTypes = []engine.ResourceType{
		{ID: "room", Name: name("Party room", "Partyraum", "Salle de fête"), Rule: engine.SlotRule{StartEvery: 60, Unit: 60}},
	}
	for i := 1; i <= rooms; i++ {
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("room-%d", i), TypeID: "room", Name: fmt.Sprintf(roomWord(v.DefaultLang)+" %d", i), Capacity: 1, Seats: 20, Sort: i})
	}
	room := []engine.Requirement{{TypeID: "room", Count: engine.Quantity{Fixed: 1}}}
	v.Offers = []engine.Offer{
		{
			ID: "kids-party", Name: name("Kids' birthday party", "Kindergeburtstag", "Anniversaire enfant"),
			Requirements: room, Durations: []engine.Minutes{120, 180}, MinGuests: 4, MaxGuests: 20,
			Price: engine.Price{PerPerson: 1500}, // deposits once payments are connected
		},
		{
			ID: "party", Name: name("Party room", "Partyraum", "Salle de fête"),
			Requirements: room, Durations: []engine.Minutes{180, 240}, MinGuests: 6, MaxGuests: 20,
			Price: engine.Price{PerUnit: 4000, UnitType: "room", PerHour: true},
		},
	}
}

// restaurant: tables of 2, 4 and 6 on a 15-minute grid, neighbours can be
// pushed together in pairs, one "table by seats" reservation.
func restaurant(v *engine.Venue, tables int) {
	v.ResourceTypes = []engine.ResourceType{
		{ID: "table", Name: name("Table", "Tisch", "Table"), Rule: engine.SlotRule{StartEvery: 15, Unit: 15}},
	}
	sizes := []int{2, 2, 4, 4, 4, 6}
	biggest := 0
	for i := 1; i <= tables; i++ {
		seats := sizes[(i-1)%len(sizes)]
		biggest = max(biggest, seats)
		v.Resources = append(v.Resources, engine.Resource{ID: fmt.Sprintf("table-%d", i), TypeID: "table", Name: fmt.Sprintf("%d", i), Capacity: 1, Seats: seats, Sort: i})
	}
	// neighbours in pairs: 1+2, 3+4, …
	for i := 1; i+1 <= tables; i += 2 {
		a, b := v.Resources[i-1], v.Resources[i]
		v.ResourceTypes[0].Combos = append(v.ResourceTypes[0].Combos, []string{a.ID, b.ID})
		biggest = max(biggest, a.Seats+b.Seats)
	}
	v.Offers = []engine.Offer{{
		ID: "table", Name: name("Table reservation", "Tischreservierung", "Réservation de table"),
		Requirements: []engine.Requirement{{TypeID: "table", Count: engine.Quantity{BySeats: true}}},
		Durations:    []engine.Minutes{90, 120}, MinGuests: 1, MaxGuests: biggest,
	}}
}

func roomWord(lang string) string {
	switch lang {
	case "de":
		return "Raum"
	case "fr":
		return "Salle"
	}
	return "Room"
}
