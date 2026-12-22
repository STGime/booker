package engine_test

import (
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
)

// Prices by time: an offer's price changes by the booking's start (its
// business day and start time), e.g. "Mon–Thu 14:00–17:00 −20 %" or
// "Fri/Sat from 18:00 +€5 per person". One rule per booking: the first
// that matches. Add-ons keep their price.

func lanesOffer(tps ...engine.TimePrice) engine.Offer {
	return engine.Offer{
		ID:         "bowling",
		Price:      engine.Price{PerBooking: 3000, PerPerson: 500},
		AddOns:     []engine.AddOn{{ID: "shoes", Name: engine.I18n{"en": "Shoes"}, Price: 200, PerPerson: true}},
		TimePrices: tps,
	}
}

var (
	afternoon = engine.TimePrice{ID: "afternoon", Name: engine.I18n{"en": "Afternoon price", "de": "Nachmittagspreis"},
		Days: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday}, From: 14 * 60, To: 17 * 60, Percent: -20}
	weekendEvening = engine.TimePrice{ID: "weekend", Name: engine.I18n{"en": "Weekend evening"},
		Days: []time.Weekday{time.Friday, time.Saturday}, From: 18 * 60, PerPerson: 500}
	holidays = engine.TimePrice{ID: "holidays", Name: engine.I18n{"en": "Holiday price"}, DateFrom: "2027-02-01", DateTo: "2027-02-07", Percent: -10}
)

func TestTimePriceMatching(t *testing.T) {
	o := lanesOffer(holidays, afternoon, weekendEvening)
	// 2027-01-11 is a Monday, 2027-01-15 a Friday, 2027-01-16 a Saturday
	for _, c := range []struct {
		name string
		date string
		at   engine.Minutes
		want string
	}{
		{"Monday 14:00, the window's start", "2027-01-11", 14 * 60, "afternoon"},
		{"Monday 16:59", "2027-01-11", 16*60 + 59, "afternoon"},
		{"Monday 17:00, the window's end is out", "2027-01-11", 17 * 60, ""},
		{"Monday 13:00", "2027-01-11", 13 * 60, ""},
		{"Friday 15:00: not an afternoon day", "2027-01-15", 15 * 60, ""},
		{"Friday 18:00", "2027-01-15", 18 * 60, "weekend"},
		{"Saturday 23:00", "2027-01-16", 23 * 60, "weekend"},
		{"Saturday 00:30 after midnight: Friday's business day", "2027-01-15", 24*60 + 30, "weekend"},
		{"Sunday 18:00", "2027-01-17", 18 * 60, ""},
		{"holidays, Monday afternoon: the first rule wins", "2027-02-01", 15 * 60, "holidays"},
		{"holidays' last day", "2027-02-07", 10 * 60, "holidays"},
		{"after the holidays", "2027-02-08", 10 * 60, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			tp, ok := o.TimePriceAt(c.date, c.at)
			if got := map[bool]string{true: tp.ID}[ok]; got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestQuoteAtTime(t *testing.T) {
	sel := engine.Selection{AddOns: map[string]int{"shoes": 1}}
	for _, c := range []struct {
		name  string
		tp    engine.TimePrice
		date  string
		at    engine.Minutes
		line  int64 // the time line's amount, 0 = none
		total int64
	}{
		// 4 people: 3000 + 4×500 = 5000, shoes 4×200 = 800
		{"no rule at that time", afternoon, "2027-01-11", 10 * 60, 0, 5800},
		{"−20 % on the offer's price, not the shoes", afternoon, "2027-01-11", 15 * 60, -1000, 4800},
		{"+€5 per person", weekendEvening, "2027-01-15", 19 * 60, 2000, 7800},
		{"−100 %: the offer free, the shoes not", engine.TimePrice{ID: "free", Percent: -100}, "2027-01-11", 15 * 60, -5000, 800},
		{"a discount never goes below zero", engine.TimePrice{ID: "big", PerPerson: -5000}, "2027-01-11", 15 * 60, -5000, 800},
		{"rounded to the cent", engine.TimePrice{ID: "third", Percent: -33}, "2027-01-11", 15 * 60, -1650, 4150},
	} {
		t.Run(c.name, func(t *testing.T) {
			q, err := lanesOffer(c.tp).QuoteAt(c.date, c.at, 4, 60, sel)
			if err != nil {
				t.Fatal(err)
			}
			var got int64
			for _, l := range q.Lines {
				if l.Kind == "time" {
					got = l.Amount
					if l.ID != c.tp.ID {
						t.Fatalf("line names rule %q, want %q", l.ID, c.tp.ID)
					}
				}
			}
			if got != c.line || q.Total != c.total {
				t.Fatalf("time line %d total %d, want %d and %d (lines %+v)", got, q.Total, c.line, c.total, q.Lines)
			}
		})
	}
}

func TestTimePriceDepositUnchanged(t *testing.T) {
	o := lanesOffer(afternoon)
	o.Price.Deposit = 2000
	q, err := o.QuoteAt("2027-01-11", 15*60, 4, 60, engine.Selection{})
	if err != nil || q.Deposit != 2000 {
		t.Fatalf("deposit %d (%v)", q.Deposit, err)
	}
}

func TestValidateTimePrices(t *testing.T) {
	for _, c := range []struct {
		name string
		tp   engine.TimePrice
	}{
		{"no id", engine.TimePrice{Percent: -10}},
		{"no change", engine.TimePrice{ID: "x"}},
		{"percent below −100", engine.TimePrice{ID: "x", Percent: -101}},
		{"percent above +200", engine.TimePrice{ID: "x", Percent: 201}},
		{"absurd amount", engine.TimePrice{ID: "x", PerPerson: engine.MaxPrice + 1}},
		{"window backwards", engine.TimePrice{ID: "x", Percent: -10, From: 17 * 60, To: 14 * 60}},
		{"bad date", engine.TimePrice{ID: "x", Percent: -10, DateFrom: "1.2.2027"}},
		{"dates backwards", engine.TimePrice{ID: "x", Percent: -10, DateFrom: "2027-02-07", DateTo: "2027-02-01"}},
		{"bad weekday", engine.TimePrice{ID: "x", Percent: -10, Days: []time.Weekday{7}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if err := engine.ValidateTimePrices("bowling", []engine.TimePrice{c.tp}); !cfgCode(err, "time_price") {
				t.Fatalf("got %v, want time_price", err)
			}
		})
	}
	if err := engine.ValidateTimePrices("bowling", []engine.TimePrice{afternoon, afternoon}); !cfgCode(err, "duplicate_time_price") {
		t.Fatalf("duplicate ids: %v", err)
	}
	if err := engine.ValidateTimePrices("bowling", []engine.TimePrice{afternoon, weekendEvening, holidays}); err != nil {
		t.Fatal(err)
	}
}

func cfgCode(err error, code string) bool {
	var ce *engine.ConfigError
	return errors.As(err, &ce) && ce.Code == code
}

// The engine prices every start time it offers by its own time price,
// by the wall clock, also on the day the clocks change.
func TestEngineQuoteAtWallClock(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Berlin")
	v := fixture.Schwarzlicht()
	for i := range v.Offers {
		if v.Offers[i].ID == "bowling" {
			v.Offers[i].TimePrices = []engine.TimePrice{afternoon}
		}
	}
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	o, _ := e.Offer("bowling")
	plain, _ := e.Quote(o, 4, 60, engine.Selection{}, nil)
	full, cheap := plain.Total, plain.Total-(plain.Total*20+50)/100
	for _, c := range []struct {
		date  string
		start time.Time
		want  int64
	}{
		{"2027-03-29", time.Date(2027, 3, 29, 15, 0, 0, 0, loc), cheap}, // Monday afternoon: −20 %
		{"2027-03-29", time.Date(2027, 3, 29, 12, 0, 0, 0, loc), full},  // Monday noon
		{"2027-03-28", time.Date(2027, 3, 28, 15, 0, 0, 0, loc), full},  // Sunday, the day the clocks change
		{"2027-03-29", time.Time{}, full},                               // no start: no time price
	} {
		q, err := e.QuoteAt(o, c.date, c.start, 4, 60, engine.Selection{}, nil, nil)
		if err != nil || q.Total != c.want {
			t.Fatalf("%s %v: %d (%v), want %d", c.date, c.start, q.Total, err, c.want)
		}
	}
	// Options carry the price of each start
	opts, err := e.Options(engine.Query{OfferID: "bowling", Date: "2027-03-29", Guests: 4, Duration: 60}, nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, op := range opts {
		h := op.Start.In(loc).Hour()
		want := full
		if h >= 14 && h < 17 {
			want = cheap
		}
		if op.Price != want {
			t.Fatalf("%v: price %d, want %d", op.Start, op.Price, want)
		}
		seen[op.Price] = true
	}
	if !seen[cheap] || !seen[full] {
		t.Fatalf("expected both prices among the options: %v", seen)
	}
}
