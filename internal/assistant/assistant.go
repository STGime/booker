package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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

// Option: one offer for the party on one day, with its bookable times
// (the best first).
type Option struct {
	Offer    string         `json:"offer"`
	Guests   int            `json:"guests"`
	Date     string         `json:"date"` // the business date of the times
	Duration engine.Minutes `json:"duration"`
	Times    []Time         `json:"times"`
	// Uses: what the booking takes, e.g. 1 party table + 2 lanes for 9
	// people (count 0 for shared areas such as the minigolf course).
	Uses []Use `json:"uses"`
}

// Use: a kind of resource a booking takes and how many.
type Use struct {
	Type  string      `json:"type"`
	Name  engine.I18n `json:"name"`
	Count int         `json:"count"`
}

// uses counts the resources of a booking option by type (in the venue's
// order of types).
func uses(e *engine.Engine, allocs []engine.Allocation) []Use {
	byType := map[string]map[string]bool{}
	for _, a := range allocs {
		r, ok := e.Resource(a.ResourceID)
		if !ok {
			continue
		}
		if byType[r.TypeID] == nil {
			byType[r.TypeID] = map[string]bool{}
		}
		byType[r.TypeID][r.ID] = true
	}
	out := []Use{}
	for _, ty := range e.Venue().ResourceTypes {
		ids, ok := byType[ty.ID]
		if !ok {
			continue
		}
		n := len(ids)
		if ty.Pool {
			n = 0
		}
		out = append(out, Use{Type: ty.ID, Name: ty.Name, Count: n})
	}
	return out
}

// Time: one bookable start of an option.
type Time struct {
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	Price   int64     `json:"price"`
	Deposit int64     `json:"deposit"`
}

// Answer: what was understood, the options per offer, and the best time
// of each option as a flat list (proposals).
type Answer struct {
	Understood Intent     `json:"understood"`
	Options    []Option   `json:"options"`
	Proposals  []Proposal `json:"proposals"`
}

// Limits of an answer.
const (
	MaxOffers = 6
	MaxTimes  = 12
	// MaxProposals: kept for clients of the flat list
	MaxProposals = MaxOffers
)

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
weekday alone, today or tomorrow fill "weekday" or "day" and leave "date" empty; for
a calendar date use the calendar below (the next such date); "Saturday in January"
is weekday "saturday" with after = the 1st of the next January; "afternoon" means
from 14:00 to 17:00, "evening" from 17:00 to 21:00, "morning" from 09:00 to
12:00, "noon"/"Mittag" from 12:00 to 14:00; "2 hours" means duration 120.
A weekday with a calendar date ("Saturday 19.12.", "Thursday 17 December"):
fill both "weekday" and "date"; a weekday alone ("kommenden Samstag", "next
Friday") gets only "weekday", never a "date". "Tonight", "this evening", "heute Abend" mean day "today" with the evening.
Holidays: Heiligabend/Christmas Eve is 12-24, Silvester/New Year's Eve 12-31,
Neujahr/New Year's Day 01-01 (the next one in the calendar).
In German "morgen"/"morgn" means tomorrow
(day "tomorrow"); only "morgens", "am Morgen" or "früh" mean the morning.
In French "demain" means tomorrow, "ce soir" tonight (today, evening),
"après-midi" afternoon, "matin" morning, "midi" noon, "samedi prochain"
next Saturday (weekday only), "anniversaire" birthday, "enfants" children;
"Noël" is 12-25, "veille de Noël" 12-24, "Saint-Sylvestre" 12-31.
When the guest names a plain activity (bowling, minigolf) without a party,
birthday or package, pick that activity's own offer, not a package.
The guest may write German, English or French. Never invent offers that are not in
the list.`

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
		for _, l := range engine.AllLangs { // guests may use any language's name
			if alt := o.Name.Get(l); alt != "" && !strings.Contains(" / "+name+" / ", " / "+alt+" / ") {
				name += " / " + alt
			}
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
		// "Saturday 19.12.": a calendar date on that weekday wins
		if d, err := time.ParseInLocation("2006-01-02", in.Date, e.Location()); err != nil || d.Weekday() != wd || d.Before(from) {
			in.Date = from.AddDate(0, 0, (int(wd)-int(from.Weekday())+7)%7).Format("2006-01-02")
		}
		in.After = ""
	}
	in.Weekday, in.Day = "", ""
	if in.Guests < 0 || in.Guests > engine.MaxGuests {
		in.Guests = 0
	}
	// an offer that can't take the party: let the others fit instead
	if o, ok := e.Offer(in.Offer); !ok || in.Guests > 0 && (in.Guests > o.MaxGuests || in.Guests < o.MinGuests) {
		in.Offer = ""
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
	in.From, in.To = afternoon(e, in, today)
	if in.Duration < 0 || in.Duration > 24*60 {
		in.Duration = 0
	}
	return in
}

var weekdays = map[string]time.Weekday{"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday,
	"wednesday": time.Wednesday, "thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday}

// Ask answers a guest's question with bookable proposals.
func (a *Assistant) Ask(ctx context.Context, venueID, lang, text string, only []string) (Answer, error) {
	text = Redact(strings.TrimSpace(text))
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
	opts, err := a.propose(ctx, e, in, today, only)
	if err != nil {
		return Answer{}, err
	}
	ps := []Proposal{}
	for _, o := range opts {
		t := o.Times[0]
		ps = append(ps, Proposal{Offer: o.Offer, Guests: o.Guests, Date: o.Date, Duration: o.Duration, Start: t.Start, End: t.End, Price: t.Price, Deposit: t.Deposit})
	}
	return Answer{Understood: in, Options: opts, Proposals: ps}, nil
}

// propose asks the engine for options: the understood offer first, then
// the other offers that fit the party (at most MaxOffers), each with its
// bookable times (at most MaxTimes) on the first day that has any — the
// understood date, else from today (or the period's start) for 7 days.
// Times in the time window come first; without any in it, the nearest.
func (a *Assistant) propose(ctx context.Context, e *engine.Engine, in Intent, today time.Time, only []string) ([]Option, error) {
	v := e.Venue()
	var offers []engine.Offer
	for _, o := range v.Offers {
		if len(only) > 0 && !slices.Contains(only, o.ID) {
			continue // the widget shows only these
		}
		if in.Guests > 0 && (in.Guests < o.MinGuests || in.Guests > o.MaxGuests) {
			continue
		}
		offers = append(offers, o)
	}
	// the understood offer first
	sort.SliceStable(offers, func(i, j int) bool { return offers[i].ID == in.Offer && offers[j].ID != in.Offer })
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
	minute := func(t time.Time) int {
		l := t.In(e.Location())
		return l.Hour()*60 + l.Minute()
	}
	inWindow := func(t time.Time) bool {
		if !hasFrom {
			return true
		}
		m := minute(t)
		return m >= from && m <= to || m+24*60 >= from && m+24*60 <= to
	}
	// distance from the window, for "nearest" ordering
	dist := func(t time.Time) int {
		if inWindow(t) {
			return 0
		}
		m := minute(t)
		return min(abs(m-from), abs(m-to), abs(m+24*60-from))
	}
	out := []Option{}
	for _, o := range offers {
		if len(out) >= MaxOffers {
			break
		}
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
		for _, day := range days {
			q := engine.Query{OfferID: o.ID, Guests: guests, Date: day.Format("2006-01-02"), Duration: d, Channel: engine.Online}
			opts, err := a.Svc.Availability(ctx, v.ID, q)
			if err != nil || len(opts) == 0 {
				continue
			}
			// in the window first, then the nearest; each group by time
			sort.SliceStable(opts, func(i, j int) bool {
				di, dj := dist(opts[i].Start), dist(opts[j].Start)
				if (di == 0) != (dj == 0) {
					return di == 0
				}
				if di != dj && di != 0 {
					return di < dj
				}
				return opts[i].Start.Before(opts[j].Start)
			})
			op := Option{Offer: o.ID, Guests: guests, Date: q.Date, Duration: d, Uses: uses(e, opts[0].Allocations)}
			for _, x := range opts {
				if len(op.Times) == MaxTimes {
					break
				}
				op.Times = append(op.Times, Time{Start: x.Start, End: x.End, Price: x.Price, Deposit: x.Deposit})
			}
			out = append(out, op)
			break
		}
	}
	return out, nil
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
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

// afternoon reads "at 6" as 18:00 when the venue is closed at 06:00 that
// day but open at 18:00 (guests rarely say pm). Times the venue is open at,
// that don't fit 12 hours later either, and ranges stay as they are.
func afternoon(e *engine.Engine, in Intent, today time.Time) (string, string) {
	// the days the search looks at: the date, else 7 days from today or
	// from the period's start (as propose does)
	var days [][]engine.Window
	if in.Date != "" {
		days = append(days, e.OpenWindows(in.Date))
	} else {
		start := today
		if d, err := time.ParseInLocation("2006-01-02", in.After, e.Location()); err == nil {
			start = d
		}
		for i := 0; i < 7; i++ {
			days = append(days, e.OpenWindows(start.AddDate(0, 0, i).Format("2006-01-02")))
		}
	}
	// open: on any of those days
	open := func(m int) bool {
		for _, ws := range days {
			for _, w := range ws {
				if engine.Minutes(m) >= w.From && engine.Minutes(m) < w.To {
					return true
				}
			}
		}
		return false
	}
	shift := func(s string) string {
		m, ok := clock(s)
		if !ok || m >= 12*60 || open(m) || !open(m+12*60) {
			return s
		}
		return fmt.Sprintf("%02d:%02d", (m+12*60)/60, m%60)
	}
	// only a single time ("at 6"), not a range like "morning" (09-12)
	if in.To != "" && in.To != in.From {
		return in.From, in.To
	}
	from := shift(in.From)
	if in.To == in.From {
		return from, from
	}
	return from, in.To
}

var (
	emailRe = regexp.MustCompile(`[^\s@<>()"',;]+@[^\s@<>()"',;]+\.[A-Za-z]{2,}`)
	// a phone number: starts with +, 00 or 0, then 7+ digits in all, with
	// spaces, slashes, dashes or brackets between (not times or dates)
	phoneRe = regexp.MustCompile(`(?:\+|\b0)[\d\s/()\-]{6,}\d`)
)

// Redact replaces email addresses and phone numbers in a guest's text:
// the model needs the wish, not how to reach the guest.
func Redact(text string) string {
	text = emailRe.ReplaceAllString(text, "[email]")
	return phoneRe.ReplaceAllStringFunc(text, func(m string) string {
		n := 0
		for _, r := range m {
			if r >= '0' && r <= '9' {
				n++
			}
		}
		if n < 7 {
			return m
		}
		return "[phone]"
	})
}
