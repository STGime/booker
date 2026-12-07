package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
)

// MaxText: characters of a guest's question.
const MaxText = 500

// Intent is what the model read from the text. Every field is checked
// against the venue before it is used; unknown or impossible values are
// dropped, never trusted.
type Intent struct {
	Offer  string `json:"offer"`  // an offer id of the venue, or ""
	Guests int    `json:"guests"` // 0 = not said
	Date   string `json:"date"`   // YYYY-MM-DD, "" = not said
	// After: the start of a vaguer period ("in January", "next week"):
	// the search looks from that day on
	After string `json:"after,omitempty"`
	// Weekday ("monday"…) or Day ("today", "tomorrow", "day_after_tomorrow"):
	// relative dates the server resolves (models are bad at date maths)
	Weekday  string `json:"weekday,omitempty"`
	Day      string `json:"day,omitempty"`
	From     string `json:"from"`     // earliest start HH:MM, "" = any
	To       string `json:"to"`       // latest start HH:MM, "" = any
	Duration int    `json:"duration"` // minutes, 0 = not said
}

// Proposal is a bookable option the engine found.
type Proposal struct {
	Offer    string         `json:"offer"`
	Guests   int            `json:"guests"`
	Date     string         `json:"date"`
	Duration engine.Minutes `json:"duration"`
	Start    time.Time      `json:"start"`
	End      time.Time      `json:"end"`
	Price    int64          `json:"price"`
	Deposit  int64          `json:"deposit"`
}

// Answer: what was understood and up to MaxProposals options.
type Answer struct {
	Understood Intent     `json:"understood"`
	Proposals  []Proposal `json:"proposals"`
}

// MaxProposals per answer.
const MaxProposals = 3

// Assistant answers free-text questions for one venue at a time.
type Assistant struct {
	Svc *booking.Service
	LLM LLM
	Now func() time.Time
}

func (a *Assistant) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

const system = `You turn a guest's booking question for a leisure venue into JSON.
Answer with one JSON object only, no text around it:
{"offer": "<offer id from the list, or empty>", "guests": <number of people or 0>,
 "weekday": "<monday..sunday if the guest names a weekday, else empty>",
 "day": "<today, tomorrow or day_after_tomorrow if the guest says so, else empty>",
 "date": "<YYYY-MM-DD only for a calendar date like 'on the 5th' or '24.12.', else empty>",
 "after": "<YYYY-MM-DD: first day of a period like 'in January' (2027-01-01) or 'next week' (its Monday), else empty>",
 "from": "<earliest start HH:MM or empty>", "to": "<latest start HH:MM or empty>",
 "duration": <minutes or 0>}
Rules: pick the offer whose description fits best (a birthday or party with kids
fits a party offer); leave fields empty when the guest didn't say them; for a
weekday, today or tomorrow fill "weekday" or "day" and leave "date" empty; for
a calendar date use the calendar below (the next such date); "Saturday in January"
is weekday "saturday" with after = the 1st of the next January; "afternoon" means
from 14:00 to 17:00, "evening" from 17:00 to 21:00, "morning" from 09:00 to
12:00; "2 hours" means duration 120. The guest may write German or English.
Never invent offers that are not in the list.`

// prompt describes the venue's offers and today, then the question.
func prompt(v engine.Venue, today time.Time, lang, text string) string {
	type off struct {
		ID        string           `json:"id"`
		Name      string           `json:"name"`
		Guests    string           `json:"guests"`
		Durations []engine.Minutes `json:"durations_minutes"`
	}
	var offers []off
	for _, o := range v.Offers {
		name := o.Name.Get(lang)
		if alt := o.Name.Get("de"); alt != name {
			name += " / " + alt
		}
		offers = append(offers, off{ID: o.ID, Name: name, Guests: fmt.Sprintf("%d-%d", o.MinGuests, o.MaxGuests), Durations: o.Durations})
	}
	raw, _ := json.Marshal(offers)
	// a calendar of the next weeks: models are bad at date arithmetic
	var cal []string
	for i := 0; i < 21; i++ {
		d := today.AddDate(0, 0, i)
		cal = append(cal, d.Format("2006-01-02 Monday"))
	}
	return fmt.Sprintf("Venue: %s\nOffers: %s\nToday: %s (%s)\nCalendar (date weekday):\n%s\nGuest question:\n%s",
		v.Name, raw, today.Format("2006-01-02"), today.Weekday(), strings.Join(cal, "\n"), text)
}

// parse reads the model's JSON (also inside a ```json fence).
func parse(out string) (Intent, error) {
	s := strings.TrimSpace(out)
	if i := strings.Index(s, "{"); i >= 0 {
		if j := strings.LastIndex(s, "}"); j > i {
			s = s[i : j+1]
		}
	}
	var in Intent
	if err := json.Unmarshal([]byte(s), &in); err != nil {
		return Intent{}, fmt.Errorf("%w: unreadable answer", ErrLLM)
	}
	return in, nil
}

func clock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// clean drops what the venue can't do.
func clean(in Intent, e *engine.Engine, today time.Time) Intent {
	// a period start ("in January"): from that day on, never in the past
	from := today
	if d, err := time.ParseInLocation("2006-01-02", in.After, e.Location()); err == nil && d.After(today) && d.Before(today.AddDate(1, 0, 0)) {
		from = d
	} else {
		in.After = ""
	}
	// relative dates first: they win over a date the model worked out
	if n, ok := map[string]int{"today": 0, "tomorrow": 1, "day_after_tomorrow": 2}[strings.ToLower(in.Day)]; ok {
		in.Date = today.AddDate(0, 0, n).Format("2006-01-02")
		in.After = ""
	} else if wd, ok := weekdays[strings.ToLower(in.Weekday)]; ok {
		in.Date = from.AddDate(0, 0, (int(wd)-int(from.Weekday())+7)%7).Format("2006-01-02")
		in.After = ""
	}
	in.Weekday, in.Day = "", ""
	if _, ok := e.Offer(in.Offer); !ok {
		in.Offer = ""
	}
	if in.Guests < 0 || in.Guests > engine.MaxGuests {
		in.Guests = 0
	}
	if d, err := time.ParseInLocation("2006-01-02", in.Date, e.Location()); err != nil || d.Before(today) || d.After(today.AddDate(1, 0, 0)) {
		in.Date = ""
	}
	if _, ok := clock(in.From); !ok {
		in.From = ""
	}
	if _, ok := clock(in.To); !ok {
		in.To = ""
	}
	if in.Duration < 0 || in.Duration > 24*60 {
		in.Duration = 0
	}
	return in
}

var weekdays = map[string]time.Weekday{"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday,
	"wednesday": time.Wednesday, "thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday}

// Ask answers a guest's question with bookable proposals.
func (a *Assistant) Ask(ctx context.Context, venueID, lang, text string, only []string) (Answer, error) {
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > MaxText {
		return Answer{}, fmt.Errorf("%w: ask in 1 to %d characters", booking.ErrInvalid, MaxText)
	}
	if a.LLM == nil {
		return Answer{}, ErrLLM
	}
	e, err := a.Svc.Engine(ctx, venueID)
	if err != nil {
		return Answer{}, err
	}
	v := e.Venue()
	local := a.now().In(e.Location())
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, e.Location())
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := a.LLM.Complete(ctx, system, prompt(v, today, lang, text))
	if err != nil {
		if errors.Is(err, ErrLLM) {
			return Answer{}, err
		}
		return Answer{}, fmt.Errorf("%w: %v", ErrLLM, err)
	}
	in, err := parse(out)
	if err != nil {
		return Answer{}, err
	}
	in = clean(in, e, today)
	ps, err := a.propose(ctx, e, in, today, only)
	if err != nil {
		return Answer{}, err
	}
	return Answer{Understood: in, Proposals: ps}, nil
}

// propose asks the engine: the understood offer (else every offer that
// fits the party), on the understood date (else the next 7 days), within
// the time window (else the nearest times), at most MaxProposals.
func (a *Assistant) propose(ctx context.Context, e *engine.Engine, in Intent, today time.Time, only []string) ([]Proposal, error) {
	v := e.Venue()
	var offers []engine.Offer
	for _, o := range v.Offers {
		if len(only) > 0 && !slices.Contains(only, o.ID) {
			continue // the widget shows only these
		}
		if in.Offer != "" && o.ID != in.Offer {
			continue
		}
		if in.Guests > 0 && (in.Guests < o.MinGuests || in.Guests > o.MaxGuests) {
			continue
		}
		offers = append(offers, o)
	}
	if len(offers) == 0 {
		return []Proposal{}, nil // e.g. a party size no offer takes
	}
	start := today
	if d, err := time.ParseInLocation("2006-01-02", in.After, e.Location()); err == nil {
		start = d
	}
	days := []time.Time{start}
	if in.Date != "" {
		d, _ := time.ParseInLocation("2006-01-02", in.Date, e.Location())
		days = []time.Time{d}
	} else {
		for i := 1; i < 7; i++ {
			days = append(days, start.AddDate(0, 0, i))
		}
	}
	from, hasFrom := clock(in.From)
	to, hasTo := clock(in.To)
	if hasFrom && !hasTo {
		to, hasTo = from+3*60, true
	}
	if hasTo && !hasFrom {
		from, hasFrom = max(0, to-3*60), true
	}
	if hasFrom && to < from {
		to += 24 * 60 // e.g. 21:00–01:00
	}
	inWindow := func(t time.Time) bool {
		if !hasFrom {
			return true
		}
		m := t.In(e.Location()).Hour()*60 + t.In(e.Location()).Minute()
		return m >= from && m <= to || m+24*60 >= from && m+24*60 <= to
	}
	var out []Proposal
	add := func(o engine.Offer, guests int, d engine.Minutes, opt engine.Option, date string) {
		for _, p := range out {
			if p.Offer == o.ID && p.Start.Equal(opt.Start) {
				return
			}
		}
		out = append(out, Proposal{Offer: o.ID, Guests: guests, Date: date,
			Duration: d, Start: opt.Start, End: opt.End, Price: opt.Price, Deposit: opt.Deposit})
	}
	for _, day := range days {
		for _, o := range offers {
			guests := in.Guests
			if guests == 0 {
				guests = max(o.MinGuests, min(2, o.MaxGuests))
			}
			d := o.Durations[0]
			for _, x := range o.Durations {
				if int(x) == in.Duration {
					d = x
				}
			}
			q := engine.Query{OfferID: o.ID, Guests: guests, Date: day.Format("2006-01-02"), Duration: d, Channel: engine.Online}
			opts, err := a.Svc.Availability(ctx, v.ID, q)
			if err != nil {
				continue
			}
			var fit []engine.Option
			for _, opt := range opts {
				if inWindow(opt.Start) {
					fit = append(fit, opt)
				}
			}
			// spread over the window: first, middle, last
			for _, i := range spread(len(fit)) {
				add(o, guests, d, fit[i], q.Date) // the business date (starts past midnight belong to it)
			}
			if len(fit) == 0 && hasFrom && in.Date != "" {
				// nothing in the window: the nearest times that day
				desired := time.Date(day.Year(), day.Month(), day.Day(), from/60, from%60, 0, 0, e.Location())
				alts, err := a.Svc.Suggest(ctx, v.ID, q, desired, MaxProposals)
				if err == nil {
					for _, opt := range alts {
						add(o, guests, d, opt, businessDate(opt.Start.In(e.Location())))
					}
				}
			}
		}
		if len(out) >= MaxProposals {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	if len(out) > MaxProposals {
		out = out[:MaxProposals]
	}
	if out == nil {
		out = []Proposal{}
	}
	return out, nil
}

// businessDate: starts in the small hours belong to the day before.
func businessDate(t time.Time) string {
	if t.Hour() < 6 {
		t = t.AddDate(0, 0, -1)
	}
	return t.Format("2006-01-02")
}

// spread picks up to MaxProposals indexes from n: first, middle, last.
func spread(n int) []int {
	switch {
	case n == 0:
		return nil
	case n <= MaxProposals:
		out := make([]int, n)
		for i := range out {
			out[i] = i
		}
		return out
	default:
		return []int{0, n / 2, n - 1}
	}
}
