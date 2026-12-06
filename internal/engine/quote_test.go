package engine_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/engine"
)

func partyOffer() engine.Offer {
	return engine.Offer{
		ID: "kids-party",
		Price: engine.Price{
			PerBooking: 1000, Deposit: 5000,
			Categories: []engine.PriceCategory{
				{ID: "kids", Name: engine.I18n{"en": "Kids", "de": "Kinder"}, PerPerson: 1250},
				{ID: "adults", Name: engine.I18n{"en": "Adults", "de": "Erwachsene"}, PerPerson: 1590},
			},
		},
		AddOns: []engine.AddOn{
			{ID: "snacks", Name: engine.I18n{"en": "Snack platter", "de": "Snackteller"}, Price: 1490, Max: 3},
			{ID: "drink", Name: engine.I18n{"en": "Soft drink per person", "de": "Softdrink pro Person"}, Price: 290, PerPerson: true},
		},
	}
}

// UC: kids/adult price variants + add-ons summed upfront, with line items.
func TestQuoteKidsAdultsAndAddOns(t *testing.T) {
	q, err := partyOffer().Quote(9, 120, engine.Selection{
		Categories: map[string]int{"kids": 7, "adults": 2},
		AddOns:     map[string]int{"snacks": 2, "drink": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := int64(7*1250 + 2*1590 + 1000 + 2*1490 + 9*290)
	if q.Total != want {
		t.Fatalf("total %d, want %d (lines %+v)", q.Total, want, q.Lines)
	}
	if q.Deposit != 5000 {
		t.Fatalf("deposit %d", q.Deposit)
	}
	got := map[string]engine.Line{}
	for _, l := range q.Lines {
		got[l.ID] = l
	}
	if got["kids"].Quantity != 7 || got["kids"].Amount != 8750 || got["drink"].Quantity != 9 || got["snacks"].Amount != 2980 {
		t.Fatalf("lines %+v", q.Lines)
	}
	var sum int64
	for _, l := range q.Lines {
		sum += l.Amount
	}
	if sum != q.Total {
		t.Fatal("lines must add up to the total")
	}
}

func TestQuoteWithoutSelectionUsesFirstCategory(t *testing.T) {
	q, err := partyOffer().Quote(4, 60, engine.Selection{})
	if err != nil || q.Total != 4*1250+1000 {
		t.Fatalf("%d %v", q.Total, err)
	}
}

func TestQuoteSimpleOfferPerHour(t *testing.T) {
	o := engine.Offer{ID: "bowling", Price: engine.Price{PerPerson: 750, PerBooking: 500, PerHour: true}}
	q, err := o.Quote(4, 120, engine.Selection{})
	if err != nil || q.Total != (4*750+500)*2 {
		t.Fatalf("%d %v", q.Total, err)
	}
	// add-ons are never multiplied by hours
	o.AddOns = []engine.AddOn{{ID: "shoes", Price: 300, PerPerson: true}}
	q, _ = o.Quote(4, 120, engine.Selection{AddOns: map[string]int{"shoes": 1}})
	if q.Total != (4*750+500)*2+4*300 {
		t.Fatalf("%d", q.Total)
	}
}

func TestQuoteRejectsBadSelections(t *testing.T) {
	o := partyOffer()
	bad := map[string]engine.Selection{
		"categories don't add up": {Categories: map[string]int{"kids": 5, "adults": 2}},
		"unknown category":        {Categories: map[string]int{"kids": 7, "seniors": 2}},
		"negative count":          {Categories: map[string]int{"kids": 11, "adults": -2}},
		"unknown add-on":          {AddOns: map[string]int{"cake": 1}},
		"over max":                {AddOns: map[string]int{"snacks": 4}},
		"negative add-on":         {AddOns: map[string]int{"snacks": -1}},
	}
	for name, sel := range bad {
		if _, err := o.Quote(9, 120, sel); !errors.Is(err, engine.ErrSelection) {
			t.Errorf("%s: want ErrSelection, got %v", name, err)
		}
	}
	// categories given for an offer without categories
	plain := engine.Offer{ID: "x", Price: engine.Price{PerPerson: 100}}
	if _, err := plain.Quote(2, 60, engine.Selection{Categories: map[string]int{"kids": 2}}); !errors.Is(err, engine.ErrSelection) {
		t.Errorf("categories on plain offer: %v", err)
	}
	// zero quantities are ignored
	if _, err := o.Quote(9, 120, engine.Selection{AddOns: map[string]int{"snacks": 0}}); err != nil {
		t.Errorf("zero add-on: %v", err)
	}
}

func TestValidateCategoriesAndAddOns(t *testing.T) {
	bad := map[string]func(*engine.Offer){
		"duplicate category": func(o *engine.Offer) {
			o.Price.Categories = append(o.Price.Categories, engine.PriceCategory{ID: "kids", PerPerson: 1})
		},
		"empty category id":   func(o *engine.Offer) { o.Price.Categories = append(o.Price.Categories, engine.PriceCategory{ID: ""}) },
		"duplicate add-on":    func(o *engine.Offer) { o.AddOns = append(o.AddOns, engine.AddOn{ID: "snacks"}) },
		"negative price":      func(o *engine.Offer) { o.AddOns[0].Price = -1 },
		"negative max":        func(o *engine.Offer) { o.AddOns[0].Max = -1 },
		"negative per person": func(o *engine.Offer) { o.Price.PerPerson = -100 },
	}
	for name, m := range bad {
		v := newVenueWithPartyOffer()
		m(&v.Offers[len(v.Offers)-1])
		var ce *engine.ConfigError
		if _, err := engine.New(v); !errors.As(err, &ce) {
			t.Errorf("%s: expected config error, got %v", name, err)
		}
	}
	if _, err := engine.New(newVenueWithPartyOffer()); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestQuotePerHourRoundsToCent(t *testing.T) {
	o := engine.Offer{ID: "x", Price: engine.Price{PerPerson: 1250, PerHour: true}}
	q, _ := o.Quote(1, 45, engine.Selection{})
	if q.Total != 938 { // 12.50 × 0.75 = 9.375 → 9.38
		t.Fatalf("got %d", q.Total)
	}
}
