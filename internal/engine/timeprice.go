package engine

import "time"

// TimePrice changes an offer's price by when the booking starts: on some
// weekdays (of the business day), in a window of start times, between two
// dates. "Mon–Thu 14:00–17:00 −20 %", "Fri/Sat from 18:00 +€5 per person".
// It changes the offer's own price (per person, per booking, per unit),
// never the add-ons, and never below zero. The deposit stays.
type TimePrice struct {
	ID   string `json:"id"`
	Name I18n   `json:"name,omitempty"`
	// Days: the business day's weekdays; empty = every day.
	Days []time.Weekday `json:"days,omitempty"`
	// From, To: start times in [From, To), minutes after the business
	// day's midnight (past 24:00 for after midnight). To 0 = until the
	// end of the day.
	From Minutes `json:"from,omitempty"`
	To   Minutes `json:"to,omitempty"`
	// DateFrom, DateTo: YYYY-MM-DD, both included; empty = open.
	DateFrom string `json:"dateFrom,omitempty"`
	DateTo   string `json:"dateTo,omitempty"`
	// Percent of the offer's price, −100 to +200 (−20 = 20 % off).
	Percent int `json:"percent,omitempty"`
	// PerPerson: cents added per guest (negative = off).
	PerPerson int64 `json:"perPerson,omitempty"`
	// Off: switched off by staff (kept, never applies).
	Off bool `json:"off,omitempty"`
}

func (tp TimePrice) matches(date string, day time.Weekday, m Minutes) bool {
	if tp.Off {
		return false
	}
	if len(tp.Days) > 0 {
		ok := false
		for _, d := range tp.Days {
			ok = ok || d == day
		}
		if !ok {
			return false
		}
	}
	if m < tp.From || tp.To > 0 && m >= tp.To {
		return false
	}
	return (tp.DateFrom == "" || date >= tp.DateFrom) && (tp.DateTo == "" || date <= tp.DateTo)
}

// TimePriceAt: the offer's first time price for a start m minutes after the
// midnight of the business day date (YYYY-MM-DD).
func (o Offer) TimePriceAt(date string, m Minutes) (TimePrice, bool) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return TimePrice{}, false
	}
	for _, tp := range o.TimePrices {
		if tp.matches(date, d.Weekday(), m) {
			return tp, true
		}
	}
	return TimePrice{}, false
}

// QuoteAt prices a booking like Quote, with the time price of its start.
func (o Offer) QuoteAt(date string, m Minutes, guests int, d Minutes, sel Selection) (Quote, error) {
	q, err := o.Quote(guests, d, sel)
	if err != nil {
		return q, err
	}
	if tp, ok := o.TimePriceAt(date, m); ok {
		return withRule(q, tp, guests), nil
	}
	return q, nil
}

// SlotDiscount: a price change for one date's window of start times, for
// some offers (none named: all), e.g. 50 % off a gap at 15:00 on Monday.
type SlotDiscount struct {
	ID        string   `json:"id"`
	Name      I18n     `json:"name,omitempty"`
	Date      string   `json:"date"` // the business day, YYYY-MM-DD
	From      Minutes  `json:"from"`
	To        Minutes  `json:"to"`
	Offers    []string `json:"offers,omitempty"`
	Percent   int      `json:"percent,omitempty"`
	PerPerson int64    `json:"perPerson,omitempty"`
}

func (sd SlotDiscount) rule() TimePrice {
	return TimePrice{ID: sd.ID, Name: sd.Name, From: sd.From, To: sd.To, DateFrom: sd.Date, DateTo: sd.Date, Percent: sd.Percent, PerPerson: sd.PerPerson}
}

func (sd SlotDiscount) covers(offer string) bool {
	if len(sd.Offers) == 0 {
		return true
	}
	for _, id := range sd.Offers {
		if id == offer {
			return true
		}
	}
	return false
}

// PriceRuleAt: the rule that prices offer o for a start m minutes after
// the business day date's midnight: a slot discount, else the offer's
// first matching time price.
func (e *Engine) PriceRuleAt(o Offer, date string, m Minutes) (TimePrice, bool) {
	d, err := time.Parse("2006-01-02", date)
	if err != nil {
		return TimePrice{}, false
	}
	for _, sd := range e.v.SlotDiscounts {
		if r := sd.rule(); sd.covers(o.ID) && r.matches(date, d.Weekday(), m) {
			return r, true
		}
	}
	return o.TimePriceAt(date, m)
}

func (v *Venue) validateSlotDiscounts() error {
	offers := map[string]bool{}
	for _, o := range v.Offers {
		offers[o.ID] = true
	}
	seen := map[string]bool{}
	for _, sd := range v.SlotDiscounts {
		bad := cfgErr("slot_discount", A{"discount": sd.ID, "date": sd.Date})
		if seen[sd.ID] || sd.To <= sd.From {
			return bad
		}
		seen[sd.ID] = true
		if _, err := time.Parse("2006-01-02", sd.Date); err != nil {
			return bad
		}
		for _, id := range sd.Offers {
			if !offers[id] {
				return bad
			}
		}
		if ValidateTimePrices("", []TimePrice{sd.rule()}) != nil {
			return bad
		}
	}
	return nil
}

// QuoteAt prices a booking like QuoteBooked, with the price rule of its
// start on the business day date (PriceRuleAt). A zero start means none.
func (e *Engine) QuoteAt(o Offer, date string, start time.Time, guests int, d Minutes, sel Selection, exact []string, booked []Allocation) (Quote, error) {
	q, err := e.QuoteBooked(o, guests, d, sel, exact, booked)
	if err != nil || start.IsZero() || len(o.TimePrices) == 0 && len(e.v.SlotDiscounts) == 0 {
		return q, err
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return q, nil
	}
	if tp, ok := e.PriceRuleAt(o, date, clockAfter(day, start.In(e.loc))); ok {
		return withRule(q, tp, guests), nil
	}
	return q, nil
}

// clockAfter: the wall-clock minutes of t after the midnight of day (past
// 24:00 on the next day), so 15:00 stays 15:00 on a daylight-saving day.
func clockAfter(day, t time.Time) Minutes {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	days := int(d.Sub(time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
	return Minutes(days*24*60 + t.Hour()*60 + t.Minute())
}

// withRule adds the line of a price rule.
func withRule(q Quote, tp TimePrice, guests int) Quote {
	var base int64 // the offer's own price, without add-ons
	for _, l := range q.Lines {
		if l.Kind != "addon" {
			base += l.Amount
		}
	}
	change := percentOf(base, tp.Percent) + tp.PerPerson*int64(guests)
	if base+change < 0 {
		change = -base
	}
	if change == 0 {
		return q
	}
	q.Lines = append(q.Lines, Line{Kind: "time", ID: tp.ID, Name: tp.Name, Quantity: 1, Unit: change, Amount: change})
	q.Total += change
	return q
}

// percentOf: p % of x, rounded half away from zero to the cent.
func percentOf(x int64, p int) int64 {
	v := x * int64(p)
	if v < 0 {
		return -((-v + 50) / 100)
	}
	return (v + 50) / 100
}

// ValidateTimePrices checks an offer's time prices.
func ValidateTimePrices(offer string, tps []TimePrice) error {
	bad := func(id string) error { return cfgErr("time_price", A{"offer": offer, "price": id}) }
	seen := map[string]bool{}
	for _, tp := range tps {
		if !idOK(tp.ID) {
			return bad(tp.ID)
		}
		if seen[tp.ID] {
			return cfgErr("duplicate_time_price", A{"offer": offer, "price": tp.ID})
		}
		seen[tp.ID] = true
		if tp.Percent == 0 && tp.PerPerson == 0 || tp.Percent < -100 || tp.Percent > 200 ||
			tp.PerPerson > MaxPrice || tp.PerPerson < -MaxPrice {
			return bad(tp.ID)
		}
		if tp.From < 0 || tp.To < 0 || tp.From > 48*60 || tp.To > 48*60 || tp.To > 0 && tp.To <= tp.From {
			return bad(tp.ID)
		}
		for _, d := range tp.Days {
			if d < time.Sunday || d > time.Saturday {
				return bad(tp.ID)
			}
		}
		for _, s := range []string{tp.DateFrom, tp.DateTo} {
			if _, err := time.Parse("2006-01-02", s); s != "" && err != nil {
				return bad(tp.ID)
			}
		}
		if tp.DateFrom != "" && tp.DateTo != "" && tp.DateTo < tp.DateFrom {
			return bad(tp.ID)
		}
	}
	return nil
}
