package engine

import (
	"errors"
	"fmt"
)

// ErrSelection: the guest's choice of categories or add-ons doesn't fit the offer.
var ErrSelection = errors.New("invalid selection")

// Hard limits that keep every total far away from integer overflow:
// MaxGuests × MaxPrice and MaxAddOnQuantity × MaxPrice are far below 2^63.
const (
	MaxGuests        = 10000
	MaxAddOnQuantity = 99
	MaxPrice         = 100_000_00 // €100,000 in cents, per unit
	maxDuration      = 2 * 24 * 60
)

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
	Kind     string `json:"kind"` // person | category | unit | booking | addon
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
	// Selection is the normalised selection the quote was made for (zero
	// entries dropped, default category explicit, per-person add-ons with
	// the guest count). Store this, not the raw request.
	Selection Selection `json:"selection"`
}

func selErr(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrSelection}, args...)...)
}

// Quote prices a booking. Per-person, per-unit and per-booking prices are
// multiplied by the booked hours when PerHour is set; add-ons never are.
// Per-unit prices count the resources the offer needs for the party size.
func (o Offer) Quote(guests int, d Minutes, sel Selection) (Quote, error) {
	return o.quote(guests, d, sel, o.units(guests), nil)
}

// Quote prices a booking like Offer.Quote, but counts units the way the
// allocator books them: staff-chosen (exact) resources raise each
// requirement's count to at least their number. It also names the unit line.
func (e *Engine) Quote(o Offer, guests int, d Minutes, sel Selection, exact []string) (Quote, error) {
	return e.QuoteBooked(o, guests, d, sel, exact, nil)
}

// QuoteBooked is Quote once the resources are allocated: tables taken by
// seats are charged as many as were really booked (which tables are free
// decides how many it takes), not the fewest that could seat the party.
func (e *Engine) QuoteBooked(o Offer, guests int, d Minutes, sel Selection, exact []string, booked []Allocation) (Quote, error) {
	// the unit type, and the types that may stand in for it
	unitTypes := map[string]bool{o.Price.UnitType: true}
	for _, rq := range o.Requirements {
		if rq.TypeID == o.Price.UnitType {
			for _, id := range rq.Alternatives {
				unitTypes[id] = true
			}
		}
	}
	n := 0
	seen := map[string]bool{}
	for _, id := range exact {
		if r, ok := e.resByID[id]; ok && unitTypes[r.TypeID] && !seen[id] {
			seen[id] = true
			n++
		}
	}
	got := map[string]bool{}
	for _, a := range booked {
		if r, ok := e.resByID[a.ResourceID]; ok && unitTypes[r.TypeID] {
			got[a.ResourceID] = true
		}
	}
	units, bySeats := 0, false
	for _, rq := range o.Requirements {
		if rq.TypeID != o.Price.UnitType {
			continue
		}
		if rq.Count.BySeats {
			bySeats = true
			continue
		}
		units += max(rq.Count.Resolve(guests), n)
	}
	if bySeats {
		switch {
		case booked != nil:
			units = max(units, len(got)) // the booked tables include the other requirements' units
		case n > 0: // the tables staff chose, else the fewest that seat the party
			units += n
		default:
			units += e.SeatTables(o.Price.UnitType, guests)
		}
	}
	return o.quote(guests, d, sel, units, e.types[o.Price.UnitType].Name)
}

// units: how many resources of the price's unit type the offer books for
// this party size.
func (o Offer) units(guests int) int {
	n := 0
	for _, rq := range o.Requirements {
		if rq.TypeID == o.Price.UnitType {
			n += rq.Count.Resolve(guests)
		}
	}
	return n
}

func (o Offer) quote(guests int, d Minutes, sel Selection, units int, unitName I18n) (Quote, error) {
	p := o.Price
	if guests < 1 || guests > MaxGuests {
		return Quote{}, selErr("party size %d out of range", guests)
	}
	if d <= 0 || d > maxDuration {
		return Quote{}, selErr("duration %d out of range", d)
	}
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
			if n < 0 || n > guests { // also keeps the sum from wrapping
				return q, selErr("count %d for %q out of range", n, id)
			}
			sum += n
		}
		if sum != guests {
			return q, selErr("guest categories add up to %d, party size is %d", sum, guests)
		}
		q.Selection.Categories = map[string]int{}
		for _, c := range p.Categories {
			if n := counts[c.ID]; n > 0 {
				q.Selection.Categories[c.ID] = n
				add(Line{Kind: "category", ID: c.ID, Name: c.Name, Quantity: n, Unit: hours(c.PerPerson), Amount: hours(c.PerPerson) * int64(n)})
			}
		}
	}
	if p.PerUnit > 0 && units > 0 {
		add(Line{Kind: "unit", ID: p.UnitType, Name: unitName, Quantity: units, Unit: hours(p.PerUnit), Amount: hours(p.PerUnit) * int64(units)})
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
		limit := MaxAddOnQuantity
		if !a.PerPerson && a.Max > 0 && a.Max < limit {
			limit = a.Max
		}
		if n < 0 || n > limit {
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
		if q.Selection.AddOns == nil {
			q.Selection.AddOns = map[string]int{}
		}
		q.Selection.AddOns[a.ID] = n
		add(Line{Kind: "addon", ID: a.ID, Name: a.Name, Quantity: n, Unit: a.Price, Amount: a.Price * int64(n)})
	}
	q.Deposit = p.Deposit
	return q, nil
}

func validatePrices(o Offer) error {
	if err := ValidateTimePrices(o.ID, o.TimePrices); err != nil {
		return err
	}
	p := o.Price
	if p.PerPerson < 0 || p.PerBooking < 0 || p.PerUnit < 0 || p.Deposit < 0 {
		return cfgErr("negative_price", A{"offer": o.ID})
	}
	tooHigh := func(x int64) bool { return x > MaxPrice }
	if tooHigh(p.PerPerson) || tooHigh(p.PerBooking) || tooHigh(p.PerUnit) || tooHigh(p.Deposit) {
		return cfgErr("price_too_high", A{"offer": o.ID})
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
		if tooHigh(c.PerPerson) {
			return cfgErr("price_too_high", A{"offer": o.ID})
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
		if tooHigh(a.Price) {
			return cfgErr("price_too_high", A{"offer": o.ID})
		}
		seen[a.ID] = true
	}
	return nil
}

// IDOK reports whether id is a safe identifier (letters, digits, - and _).
func IDOK(id string) bool { return idOK(id) }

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
