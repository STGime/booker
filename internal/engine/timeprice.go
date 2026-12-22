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
}

func (tp TimePrice) matches(date string, day time.Weekday, m Minutes) bool {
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
	return o.withTimePrice(q, date, m, guests), nil
}

// QuoteAt prices a booking like QuoteBooked, with the time price of its
// start on the business day date. A zero start means no time price.
func (e *Engine) QuoteAt(o Offer, date string, start time.Time, guests int, d Minutes, sel Selection, exact []string, booked []Allocation) (Quote, error) {
	q, err := e.QuoteBooked(o, guests, d, sel, exact, booked)
	if err != nil || start.IsZero() || len(o.TimePrices) == 0 {
		return q, err
	}
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		return q, nil
	}
	return o.withTimePrice(q, date, clockAfter(day, start.In(e.loc)), guests), nil
}

// clockAfter: the wall-clock minutes of t after the midnight of day (past
// 24:00 on the next day), so 15:00 stays 15:00 on a daylight-saving day.
func clockAfter(day, t time.Time) Minutes {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	days := int(d.Sub(time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
	return Minutes(days*24*60 + t.Hour()*60 + t.Minute())
}

// withTimePrice adds the line of the time price that applies, if any.
func (o Offer) withTimePrice(q Quote, date string, m Minutes, guests int) Quote {
	tp, ok := o.TimePriceAt(date, m)
	if !ok {
		return q
	}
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
