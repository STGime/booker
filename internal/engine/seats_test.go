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

func TestSeatsKeepAndExact(t *testing.T) {
	start := time.Date(2026, 12, 12, 14, 0, 0, 0, time.FixedZone("CET", 3600))
	v := seatsVenue(20, 20, 20, 20, 20)
	v.Offers[0].MaxGuests = 100
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, q engine.Query, want string) {
		t.Helper()
		q.OfferID, q.Date, q.Duration, q.Channel = "party", "2026-12-12", 120, engine.Staff
		o, err := e.Check(q, start, nil)
		got := ""
		if err == nil {
			got = fmt.Sprint(tablesOf(o))
		}
		if got != want {
			t.Errorf("%s: got %q (%v), want %q", name, got, err, want)
		}
	}
	// a changed booking keeps its table, and grows next to it
	check("keep old table", engine.Query{Guests: 10, Prefer: []string{"t4"}}, "[t4]")
	check("keep old tables", engine.Query{Guests: 30, Prefer: []string{"t4", "t5"}}, "[t4 t5]")
	check("grow from old table", engine.Query{Guests: 30, Prefer: []string{"t4"}}, "[t3 t4]")
	check("duplicate exact ids", engine.Query{Guests: 30, Exact: []string{"t4", "t4"}, Prefer: []string{"t4", "t4"}}, "[t3 t4]")
}

func TestSeatsPricePerTable(t *testing.T) {
	start := time.Date(2026, 12, 12, 14, 0, 0, 0, time.FixedZone("CET", 3600))
	v := seatsVenue(20, 8, 12)
	v.Offers[0].Price = engine.Price{PerUnit: 1000, UnitType: "table"}
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	taken := []engine.Allocation{{ResourceID: "t1", Start: start, End: start.Add(2 * time.Hour), Units: 1}}
	o, err := e.Check(engine.Query{OfferID: "party", Guests: 18, Date: "2026-12-12", Duration: 120, Channel: engine.Online}, start, taken)
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(tablesOf(o)); got != "[t2 t3]" || o.Price != 2000 {
		t.Fatalf("got %s for %d, want two tables for 2000", got, o.Price)
	}
	q, err := e.QuoteBooked(v.Offers[0], 18, 120, engine.Selection{}, nil, o.Allocations)
	if err != nil || q.Total != 2000 {
		t.Fatalf("quote for booked tables: %d %v", q.Total, err)
	}
	if q, _ := e.Quote(v.Offers[0], 18, 120, engine.Selection{}, nil); q.Total != 1000 {
		t.Fatalf("quote before booking: %d, want 1000 (one table seats 18)", q.Total)
	}
}

func TestSeatsConfigCodes(t *testing.T) {
	var ce *engine.ConfigError
	code := func(v engine.Venue) string {
		if err := v.Validate(); errors.As(err, &ce) {
			return ce.Code
		}
		return ""
	}
	v := seatsVenue(20)
	v.Resources[0].Seats = engine.MaxGuests + 1
	if c := code(v); c != "seats_range" {
		t.Errorf("too many seats: %q", c)
	}
	v = seatsVenue(20)
	v.Offers[0].Requirements[0].Count.Fixed = 1
	if c := code(v); c != "count_mixed" {
		t.Errorf("mixed count: %q", c)
	}
	v = seatsVenue(20)
	v.ResourceTypes[0].Pool = true
	v.Resources[0].Capacity = 100
	if c := code(v); c != "seats_pool" {
		t.Errorf("by seats on a pool: %q", c)
	}
}

// Many small tables and a big party: the search must stay quick.
func TestSeatsManyTables(t *testing.T) {
	seats := make([]int, 100)
	for i := range seats {
		seats[i] = 4
	}
	v := seatsVenue(seats...)
	v.Offers[0].MaxGuests = 40
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	opts, err := e.Options(engine.Query{OfferID: "party", Guests: 20, Date: "2026-12-12", Duration: 120, Channel: engine.Online}, nil)
	if err != nil || len(opts) == 0 {
		t.Fatalf("%v %d", err, len(opts))
	}
	if d := time.Since(t0); d > 400*time.Millisecond {
		t.Errorf("one day took %v", d)
	}
	if got := len(opts[0].Allocations); got != 5 {
		t.Errorf("%d tables for 20 guests at tables of 4", got)
	}
}

func combosVenue(seats []int, combos ...[]string) engine.Venue {
	v := seatsVenue(seats...)
	v.ResourceTypes[0].Combos = combos
	return v
}

func TestTableCombos(t *testing.T) {
	start := time.Date(2026, 12, 12, 14, 0, 0, 0, time.FixedZone("CET", 3600))
	cases := []struct {
		name   string
		combos [][]string
		guests int
		taken  []string
		exact  []string
		want   string
	}{
		{"one table is enough", [][]string{{"t1", "t2"}}, 8, nil, nil, "[t1]"},
		{"only within a group", [][]string{{"t1", "t4"}}, 15, nil, nil, "[t1 t4]"},
		{"group not list order", [][]string{{"t2", "t5"}, {"t1", "t3"}}, 18, nil, nil, "[t1 t3]"},
		{"no group fits", [][]string{{"t1", "t2"}}, 25, nil, nil, ""},
		{"group member taken", [][]string{{"t1", "t2"}, {"t3", "t4", "t5"}}, 15, []string{"t1"}, nil, "[t3 t4]"},
		{"part of a big group", [][]string{{"t1", "t2", "t3", "t4", "t5"}}, 15, nil, nil, "[t1 t2]"},
		{"staff table grows within its group", [][]string{{"t1", "t2"}, {"t4", "t5"}}, 15, nil, []string{"t4"}, "[t4 t5]"},
		{"staff tables outside groups", [][]string{{"t1", "t2"}}, 15, nil, []string{"t3", "t5"}, "[t3 t5]"},
		{"staff tables across groups", [][]string{{"t1", "t2"}, {"t3", "t4"}}, 15, nil, []string{"t1", "t3"}, "[t1 t3]"},
		{"staff table stays in its full group", [][]string{{"t1", "t2"}, {"t3", "t4"}}, 15, []string{"t2"}, []string{"t1"}, ""},
		{"staff table outside groups grows freely", [][]string{{"t1", "t2"}}, 15, nil, []string{"t5"}, "[t4 t5]"},
	}
	for _, c := range cases {
		v := combosVenue([]int{10, 10, 10, 10, 10}, c.combos...)
		v.Offers[0].MaxGuests = 20
		e, err := engine.New(v)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var occ []engine.Allocation
		for _, id := range c.taken {
			occ = append(occ, engine.Allocation{ResourceID: id, Start: start, End: start.Add(2 * time.Hour), Units: 1})
		}
		ch := engine.Online
		if c.exact != nil {
			ch = engine.Staff
		}
		o, err := e.Check(engine.Query{OfferID: "party", Guests: c.guests, Date: "2026-12-12", Duration: 120, Channel: ch, Exact: c.exact}, start, occ)
		got := ""
		if err == nil {
			got = fmt.Sprint(tablesOf(o))
		}
		if got != c.want {
			t.Errorf("%s: got %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

func TestTableCombosConfig(t *testing.T) {
	var ce *engine.ConfigError
	code := func(v engine.Venue) string {
		if err := v.Validate(); errors.As(err, &ce) {
			return ce.Code
		}
		return ""
	}
	bad := map[string]struct {
		combos [][]string
		code   string
	}{
		"one table":      {[][]string{{"t1"}}, "combo_invalid"},
		"unknown table":  {[][]string{{"t1", "t9"}}, "combo_table"},
		"twice the same": {[][]string{{"t1", "t1"}}, "combo_table"},
	}
	for name, c := range bad {
		if got := code(combosVenue([]int{10, 10, 10}, c.combos...)); got != c.code {
			t.Errorf("%s: %q, want %q", name, got, c.code)
		}
	}
	// seats count only within a group: 3×10 seats, but groups of 2 seat 20
	v := combosVenue([]int{10, 10, 10}, []string{"t1", "t2"}, []string{"t2", "t3"})
	v.Offers[0].MaxGuests = 25
	if c := code(v); c != "seats_too_few_combo" {
		t.Errorf("group too small for the offer: %q", c)
	}
	v.Offers[0].MaxGuests = 20
	if c := code(v); c != "" {
		t.Errorf("valid combos: %q", c)
	}
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.SeatTables("table", 15); n != 2 {
		t.Errorf("tables for 15: %d", n)
	}
}

// Big groups must not make the search slow: 72 tables of 4 in 6 groups of 12.
// About 15 ms here; the bound is loose for slow CI runners with -race (the
// unpruned search took over 600 ms without -race).
func TestTableCombosFast(t *testing.T) {
	seats := make([]int, 72)
	for i := range seats {
		seats[i] = 4
	}
	var combos [][]string
	for g := 0; g < 6; g++ {
		var ids []string
		for i := 0; i < 12; i++ {
			ids = append(ids, fmt.Sprintf("t%d", g*12+i+1))
		}
		combos = append(combos, ids)
	}
	v := combosVenue(seats, combos...)
	v.ResourceTypes[0].Rule = engine.SlotRule{StartEvery: 15, Unit: 15}
	v.Offers[0].MaxGuests = 48
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range []int{3, 8, 40} {
		t0 := time.Now()
		opts, err := e.Options(engine.Query{OfferID: "party", Guests: g, Date: "2026-12-12", Duration: 120, Channel: engine.Online}, nil)
		if err != nil || len(opts) == 0 {
			t.Fatalf("%d guests: %v %d", g, err, len(opts))
		}
		if d := time.Since(t0); d > 400*time.Millisecond {
			t.Errorf("%d guests: one day took %v", g, d)
		}
		if n := len(opts[0].Allocations); n != (g+3)/4 {
			t.Errorf("%d guests: %d tables", g, n)
		}
	}
}

func BenchmarkTableCombos(b *testing.B) {
	seats := make([]int, 72)
	for i := range seats {
		seats[i] = 4
	}
	var combos [][]string
	for g := 0; g < 6; g++ {
		var ids []string
		for i := 0; i < 12; i++ {
			ids = append(ids, fmt.Sprintf("t%d", g*12+i+1))
		}
		combos = append(combos, ids)
	}
	v := combosVenue(seats, combos...)
	v.ResourceTypes[0].Rule = engine.SlotRule{StartEvery: 15, Unit: 15}
	v.Offers[0].MaxGuests = 48
	e, _ := engine.New(v)
	q := engine.Query{OfferID: "party", Guests: 40, Date: "2026-12-12", Duration: 120, Channel: engine.Online}
	for i := 0; i < b.N; i++ {
		_, _ = e.Options(q, nil)
	}
}
