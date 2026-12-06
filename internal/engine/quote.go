package engine

import (
	"errors"
	"fmt"
)

// ErrSelection: the guest's choice of categories or add-ons doesn't fit the offer.
var ErrSelection = errors.New("invalid selection")

// Selection is what the guest picked besides time and party size.
type Selection struct {
	// Categories: guests per price category; must add up to the party size.
	Categories map[string]int `json:"categories,omitempty"`
	// AddOns: quantity per add-on. For per-person add-ons any quantity > 0
	// means "for everyone".
	AddOns map[string]int `json:"addOns,omitempty"`
}

// Line is one priced item of a quote, stored on the booking as a snapshot.
type Line struct {
	Kind     string `json:"kind"` // person | category | booking | addon
	ID       string `json:"id,omitempty"`
	Name     I18n   `json:"name,omitempty"`
	Quantity int    `json:"quantity"`
	Unit     int64  `json:"unit"`
	Amount   int64  `json:"amount"`
}

// Quote is the price of a booking with its line items.
type Quote struct {
	Lines   []Line `json:"lines"`
	Total   int64  `json:"total"`
	Deposit int64  `json:"deposit"`
}

func selErr(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrSelection}, args...)...)
}

// Quote prices a booking. Per-person and per-booking prices are multiplied
// by the booked hours when PerHour is set; add-ons never are.
func (o Offer) Quote(guests int, d Minutes, sel Selection) (Quote, error) {
	p := o.Price
	hours := func(x int64) int64 {
		if p.PerHour {
			return (x*int64(d) + 30) / 60 // rounded to the cent
		}
		return x
	}
	var q Quote
	add := func(l Line) {
		q.Lines = append(q.Lines, l)
		q.Total += l.Amount
	}
	if len(p.Categories) == 0 {
		if len(sel.Categories) > 0 {
			return q, selErr("offer %s has no guest categories", o.ID)
		}
		if p.PerPerson > 0 {
			add(Line{Kind: "person", Quantity: guests, Unit: hours(p.PerPerson), Amount: hours(p.PerPerson) * int64(guests)})
		}
	} else {
		counts := sel.Categories
		if len(counts) == 0 {
			counts = map[string]int{p.Categories[0].ID: guests}
		}
		known := map[string]bool{}
		sum := 0
		for _, c := range p.Categories {
			known[c.ID] = true
		}
		for id, n := range counts {
			if !known[id] {
				return q, selErr("unknown guest category %q", id)
			}
			if n < 0 {
				return q, selErr("negative count for %q", id)
			}
			sum += n
		}
		if sum != guests {
			return q, selErr("guest categories add up to %d, party size is %d", sum, guests)
		}
		for _, c := range p.Categories {
			if n := counts[c.ID]; n > 0 {
				add(Line{Kind: "category", ID: c.ID, Name: c.Name, Quantity: n, Unit: hours(c.PerPerson), Amount: hours(c.PerPerson) * int64(n)})
			}
		}
	}
	if p.PerBooking > 0 {
		add(Line{Kind: "booking", Quantity: 1, Unit: hours(p.PerBooking), Amount: hours(p.PerBooking)})
	}
	byID := map[string]AddOn{}
	for _, a := range o.AddOns {
		byID[a.ID] = a
	}
	for id, n := range sel.AddOns {
		a, ok := byID[id]
		if !ok {
			return q, selErr("unknown add-on %q", id)
		}
		if n < 0 || (!a.PerPerson && a.Max > 0 && n > a.Max) {
			return q, selErr("quantity %d not allowed for %q", n, id)
		}
	}
	for _, a := range o.AddOns { // offer order, deterministic
		n := sel.AddOns[a.ID]
		if n <= 0 {
			continue
		}
		if a.PerPerson {
			n = guests
		}
		add(Line{Kind: "addon", ID: a.ID, Name: a.Name, Quantity: n, Unit: a.Price, Amount: a.Price * int64(n)})
	}
	q.Deposit = p.Deposit
	return q, nil
}

func validatePrices(o Offer) error {
	p := o.Price
	if p.PerPerson < 0 || p.PerBooking < 0 || p.Deposit < 0 {
		return cfgErr("negative_price", A{"offer": o.ID})
	}
	seen := map[string]bool{}
	for _, c := range p.Categories {
		if !idOK(c.ID) {
			return cfgErr("category_id", A{"offer": o.ID})
		}
		if seen[c.ID] {
			return cfgErr("duplicate_category", A{"offer": o.ID, "category": c.ID})
		}
		if c.PerPerson < 0 {
			return cfgErr("negative_price", A{"offer": o.ID})
		}
		seen[c.ID] = true
	}
	seen = map[string]bool{}
	for _, a := range o.AddOns {
		if !idOK(a.ID) {
			return cfgErr("addon_id", A{"offer": o.ID})
		}
		if seen[a.ID] {
			return cfgErr("duplicate_addon", A{"offer": o.ID, "addon": a.ID})
		}
		if a.Price < 0 || a.Max < 0 {
			return cfgErr("negative_price", A{"offer": o.ID})
		}
		seen[a.ID] = true
	}
	return nil
}

func idOK(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
