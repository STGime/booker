package engine

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

// Channel is who is booking. Staff bookings ignore online-only rules
// (lead time, online blackouts).
type Channel string

const (
	Online Channel = "online"
	Staff  Channel = "staff"
)

// Errors returned for invalid queries. Callers map them to user messages.
var (
	ErrUnknownOffer = errors.New("unknown offer")
	ErrGuests       = errors.New("party size outside the offer's range")
	ErrDuration     = errors.New("duration not offered")
	ErrDate         = errors.New("invalid date")
	// ErrSeating: the chosen seating is not one the offer can use.
	ErrSeating     = errors.New("seating not offered")
	ErrUnavailable = errors.New("not available")
	// ErrPast: the start has passed (for staff: before the running slot).
	// It is also ErrUnavailable.
	ErrPast = fmt.Errorf("%w: the start is in the past", ErrUnavailable)
)

// Query asks for availability of an offer on a date.
type Query struct {
	OfferID  string
	Guests   int
	Date     string // YYYY-MM-DD in the venue's time zone
	Duration Minutes
	Channel  Channel
	Now      time.Time
	// Prefer lists resources to try first, in order (e.g. keep the same lanes
	// when a booking moves, or staff moving a booking to lane 4).
	Prefer []string
	// Exact (staff): these resources must be part of the booking, even if
	// the party would need fewer (a club booking two lanes for four people).
	Exact []string
	// Seating: the guest's choice among a part's resource types (terrace
	// rather than inside); empty = no preference.
	Seating string
}

// Option is one bookable start time with the exact resources it would take.
type Option struct {
	Start       time.Time    `json:"start"`
	End         time.Time    `json:"end"`
	Allocations []Allocation `json:"allocations"`
	Price       int64        `json:"price"`
	Deposit     int64        `json:"deposit"`
}

// Engine answers availability questions for one venue.
type Engine struct {
	v       Venue
	loc     *time.Location
	types   map[string]ResourceType
	byType  map[string][]Resource
	offers  map[string]Offer
	resByID map[string]Resource
}

// New validates the venue and builds an engine.
func New(v Venue) (*Engine, error) {
	if err := v.Validate(); err != nil {
		return nil, err
	}
	loc, _ := time.LoadLocation(v.TimeZone)
	e := &Engine{
		v: v, loc: loc,
		types:   map[string]ResourceType{},
		byType:  map[string][]Resource{},
		offers:  map[string]Offer{},
		resByID: map[string]Resource{},
	}
	for _, t := range v.ResourceTypes {
		e.types[t.ID] = t
	}
	for _, r := range v.Resources {
		e.byType[r.TypeID] = append(e.byType[r.TypeID], r)
		e.resByID[r.ID] = r
	}
	for id := range e.byType {
		rs := e.byType[id]
		sort.SliceStable(rs, func(i, j int) bool {
			if rs[i].Sort != rs[j].Sort {
				return rs[i].Sort < rs[j].Sort
			}
			return rs[i].ID < rs[j].ID
		})
	}
	for _, o := range v.Offers {
		e.offers[o.ID] = o
	}
	return e, nil
}

// Venue returns the venue configuration.
func (e *Engine) Venue() Venue { return e.v }

// Location returns the venue time zone.
func (e *Engine) Location() *time.Location { return e.loc }

// Offer returns an offer by id.
func (e *Engine) Offer(id string) (Offer, bool) {
	o, ok := e.offers[id]
	return o, ok
}

// Resource returns a resource by id.
func (e *Engine) Resource(id string) (Resource, bool) {
	r, ok := e.resByID[id]
	return r, ok
}

func (e *Engine) validate(q Query) (Offer, time.Time, error) {
	o, ok := e.offers[q.OfferID]
	if !ok {
		return o, time.Time{}, ErrUnknownOffer
	}
	if q.Guests < o.MinGuests || q.Guests > o.MaxGuests {
		return o, time.Time{}, fmt.Errorf("%w (%d–%d)", ErrGuests, o.MinGuests, o.MaxGuests)
	}
	if !e.DurationOK(o, q.Duration, q.Channel) {
		return o, time.Time{}, ErrDuration
	}
	day, err := time.ParseInLocation("2006-01-02", q.Date, e.loc)
	if err != nil {
		return o, time.Time{}, ErrDate
	}
	if q.Seating != "" && !slices.Contains(e.SeatingChoices(o.ID), q.Seating) {
		return o, time.Time{}, ErrSeating
	}
	return o, day, nil
}

// DurationOK: whether a booking of the offer may last d. Guests choose
// from the offer's durations; staff may also book any other length on the
// slot grid (a multiple of every part's unit, up to a day) when every part
// spans the whole booking (packages with timed parts keep their durations).
func (e *Engine) DurationOK(o Offer, d Minutes, ch Channel) bool {
	if slices.Contains(o.Durations, d) {
		return true
	}
	if ch != Staff || d <= 0 || d > 24*60 {
		return false
	}
	for _, rq := range o.Requirements {
		if rq.Offset != 0 || rq.Duration != 0 {
			return false
		}
		for _, id := range rq.typeIDs() {
			if u := e.types[id].Rule.Unit; u > 0 && d%u != 0 {
				return false
			}
		}
	}
	return len(o.Requirements) > 0
}

// SeatingChoices: the resource types a guest can choose between for the
// offer (the first part with alternatives: its own type, then the
// alternatives); nil when there is no choice.
func (e *Engine) SeatingChoices(offerID string) []string {
	for _, rq := range e.offers[offerID].Requirements {
		if len(rq.Alternatives) > 0 {
			return rq.typeIDs()
		}
	}
	return nil
}

// candidates: the resource types to try for a part, in order: the type of
// the resources staff chose, else the guest's choice, else all.
func (e *Engine) candidates(rq Requirement, q Query) []string {
	ids := rq.typeIDs()
	if len(ids) == 1 {
		return ids
	}
	for _, id := range q.Exact {
		if r, ok := e.resByID[id]; ok && slices.Contains(ids, r.TypeID) {
			return []string{r.TypeID}
		}
	}
	if q.Seating != "" && slices.Contains(ids, q.Seating) {
		return []string{q.Seating}
	}
	return ids
}

// at returns the instant `m` minutes after midnight of day, DST-safe.
func (e *Engine) at(day time.Time, m Minutes) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, int(m), 0, 0, e.loc)
}

// OpenWindows: the opening hours of a date (YYYY-MM-DD) in minutes after
// midnight, special days included; nil when closed or unknown.
func (e *Engine) OpenWindows(date string) []Window {
	d, err := time.ParseInLocation("2006-01-02", date, e.loc)
	if err != nil {
		return nil
	}
	return e.windows(d)
}

func (e *Engine) windows(day time.Time) []Window {
	if ws, ok := e.v.Exceptions[day.Format("2006-01-02")]; ok {
		return ws
	}
	return e.v.Hours[day.Weekday()]
}

// Options lists every bookable start for the query, in time order.
func (e *Engine) Options(q Query, occ []Allocation) ([]Option, error) {
	o, day, err := e.validate(q)
	if err != nil {
		return nil, err
	}
	var out []Option
	seen := map[Minutes]bool{}
	for _, w := range e.windows(day) {
		for s := w.From; s+q.Duration <= w.To; s += 5 {
			if seen[s] {
				continue
			}
			if opt, ok := e.try(o, q, day, s, occ); ok {
				seen[s] = true
				out = append(out, opt)
			}
		}
	}
	return out, nil
}

// Past: the start has gone by for the query's channel (see past); false
// for an unknown offer.
func (e *Engine) Past(q Query, start time.Time) bool {
	o, ok := e.Offer(q.OfferID)
	return ok && e.past(o, q, start)
}

// past: the start has gone by. Staff can still enter the slot that is
// running now (a walk-in at 12:05 on a lane that starts on the hour);
// guests only starts from now on. Without a clock nothing is past.
func (e *Engine) past(o Offer, q Query, start time.Time) bool {
	if q.Now.IsZero() {
		return false
	}
	if q.Channel == Staff {
		return !start.After(q.Now.Add(-e.slotStep(o)))
	}
	return start.Before(q.Now)
}

// slotStep: the shortest start grid among the offer's parts; a staff
// booking may start at most this long ago.
func (e *Engine) slotStep(o Offer) time.Duration {
	step := Minutes(0)
	for _, rq := range o.Requirements {
		if t, ok := e.types[rq.TypeID]; ok && t.Rule.StartEvery > 0 && (step == 0 || t.Rule.StartEvery < step) {
			step = t.Rule.StartEvery
		}
	}
	if step == 0 {
		step = 15
	}
	return time.Duration(step) * time.Minute
}

// Check returns the option for one exact start time, or ErrUnavailable.
// The booking service calls this inside its write lock.
func (e *Engine) Check(q Query, start time.Time, occ []Allocation) (Option, error) {
	o, day, err := e.validate(q)
	if err != nil {
		return Option{}, err
	}
	start = start.In(e.loc)
	if start.Second() != 0 || start.Nanosecond() != 0 {
		return Option{}, ErrUnavailable
	}
	// Wall-clock minute of the start relative to the booking date. Starts in
	// the early hours of the next day belong to windows open past midnight.
	m := Minutes(start.Hour()*60 + start.Minute())
	switch start.Format("2006-01-02") {
	case q.Date:
	case day.AddDate(0, 0, 1).Format("2006-01-02"):
		m += 24 * 60
	default:
		return Option{}, ErrUnavailable
	}
	if opt, ok := e.try(o, q, day, m, occ); ok && opt.Start.Equal(start) {
		return opt, nil
	}
	if e.past(o, q, start) {
		return Option{}, ErrPast
	}
	return Option{}, ErrUnavailable
}

// Opens reports whether t falls within an opening window of the business
// date (YYYY-MM-DD); windows may run past midnight.
func (e *Engine) Opens(date string, t time.Time) bool {
	day, err := time.ParseInLocation("2006-01-02", date, e.loc)
	if err != nil {
		return false
	}
	for _, w := range e.windows(day) {
		if !t.Before(e.at(day, w.From)) && t.Before(e.at(day, w.To)) {
			return true
		}
	}
	return false
}

func (e *Engine) inOpening(day time.Time, from, to Minutes) bool {
	for _, w := range e.windows(day) {
		if from >= w.From && to <= w.To {
			return true
		}
	}
	return false
}

func (e *Engine) try(o Offer, q Query, day time.Time, s Minutes, occ []Allocation) (Option, bool) {
	start := e.at(day, s)
	if !e.inOpening(day, s, s+q.Duration) {
		return Option{}, false
	}
	if e.past(o, q, start) {
		return Option{}, false
	}
	if q.Channel != Staff {
		if o.OnlineOff.On(day.Format("2006-01-02")) { // the offer is off online
			return Option{}, false
		}
		if o.LeadTime > 0 && start.Before(q.Now.Add(time.Duration(o.LeadTime)*time.Minute)) {
			return Option{}, false
		}
		for _, b := range e.v.OnlineBlackouts[day.Weekday()] {
			if s >= b.From && s < b.To {
				return Option{}, false
			}
		}
	}
	local := append([]Allocation(nil), occ...)
	if q.Channel != Staff {
		local = append(local, e.offline(day)...)
	}
	var allocs []Allocation
	end := start
	for _, rq := range o.Requirements {
		dur := rq.Duration
		if dur == 0 {
			dur = q.Duration
		}
		from := s + rq.Offset
		if !e.inOpening(day, from, from+dur) {
			return Option{}, false
		}
		rs, re := e.at(day, from), e.at(day, from+dur)
		if re.After(end) {
			end = re
		}
		// the part's type, or (no preference) its alternatives in order;
		// alternatives share the type's start grid and unit
		var got []Allocation
		ok := false
		for _, id := range e.candidates(rq, q) {
			t := e.types[id]
			if from%t.Rule.StartEvery != 0 || dur%t.Rule.Unit != 0 {
				continue
			}
			if got, ok = e.allocate(t, rq, q.Guests, rs, re, local, q.Prefer, q.Exact); ok {
				break
			}
		}
		if !ok {
			return Option{}, false
		}
		allocs = append(allocs, got...)
		local = append(local, got...)
	}
	bookingEnd := e.at(day, s+q.Duration)
	if bookingEnd.After(end) {
		end = bookingEnd
	}
	// base price: no add-ons, all guests in the first category
	base, _ := e.QuoteAt(o, day.Format("2006-01-02"), start, q.Guests, q.Duration, Selection{}, q.Exact, allocs)
	return Option{
		Start: start, End: end, Allocations: allocs,
		Price: base.Total, Deposit: o.Price.Deposit,
	}, true
}

// ordered returns the resources of a type with preferred ones first.
func (e *Engine) ordered(typeID string, prefer []string) []Resource {
	rs := e.byType[typeID]
	if len(prefer) == 0 {
		return rs
	}
	out := make([]Resource, 0, len(rs))
	used := map[string]bool{}
	for _, id := range prefer {
		if r, ok := e.resByID[id]; ok && r.TypeID == typeID && !used[id] {
			out = append(out, r)
			used[id] = true
		}
	}
	for _, r := range rs {
		if !used[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

func (e *Engine) allocate(t ResourceType, rq Requirement, guests int, rs, re time.Time, occ []Allocation, prefer, exact []string) ([]Allocation, bool) {
	var must []string // exact resources of this type
	for _, id := range exact {
		if r, ok := e.resByID[id]; ok && r.TypeID == t.ID {
			must = append(must, id)
		}
	}
	if len(must) > 0 {
		prefer = append(append([]string{}, must...), prefer...)
	}
	got, ok := e.allocateN(t, rq, guests, rs, re, occ, prefer, len(must))
	if !ok {
		return nil, false
	}
	have := map[string]bool{}
	for _, a := range got {
		have[a.ResourceID] = true
	}
	for _, id := range must {
		if !have[id] {
			return nil, false
		}
	}
	return got, true
}

func (e *Engine) allocateN(t ResourceType, rq Requirement, guests int, rs, re time.Time, occ []Allocation, prefer []string, atLeast int) ([]Allocation, bool) {
	if t.Pool {
		for _, r := range e.ordered(t.ID, prefer) {
			if r.Capacity-peak(r.ID, rs, re, occ) >= guests {
				return []Allocation{{ResourceID: r.ID, Start: rs, End: re, Units: guests}}, true
			}
		}
		return nil, false
	}
	if rq.Count.BySeats {
		return e.allocateSeats(t, guests, rs, re, occ, prefer[:atLeast], prefer[atLeast:])
	}
	need := rq.Count.Resolve(guests)
	if atLeast > need {
		need = atLeast
	}
	var got []Allocation
	for _, r := range e.ordered(t.ID, prefer) {
		if len(got) == need {
			break
		}
		if peak(r.ID, rs, re, occ) == 0 {
			got = append(got, Allocation{ResourceID: r.ID, Start: rs, End: re, Units: 1})
		}
	}
	return got, len(got) == need
}

// allocateSeats picks tables with enough seats for the party: the fewest
// tables, side by side (neighbours in the venue's order) where several are
// needed, with the fewest empty seats, earlier tables first. must: tables
// staff chose; more are added only if their seats are not enough.
// soft: tables to keep if they fit as well (a changed booking's old tables).
func (e *Engine) allocateSeats(t ResourceType, guests int, rs, re time.Time, occ []Allocation, must, soft []string) ([]Allocation, bool) {
	all := e.byType[t.ID] // in the venue's order (Sort)
	pos := map[string]int{}
	var free []Resource
	for i, r := range all {
		pos[r.ID] = i
		if peak(r.ID, rs, re, occ) == 0 {
			free = append(free, r)
		}
	}
	isFree := map[string]bool{}
	for _, r := range free {
		isFree[r.ID] = true
	}
	var base []Resource
	have := 0
	inMust := map[string]bool{}
	for _, id := range must {
		if inMust[id] {
			continue
		}
		inMust[id] = true
		r, ok := e.resByID[id]
		if !ok || r.TypeID != t.ID || !isFree[id] {
			return nil, false
		}
		base = append(base, r)
		have += r.Seats
	}
	alloc := func(rs2 []Resource) []Allocation {
		out := make([]Allocation, len(rs2))
		for i, r := range rs2 {
			out[i] = Allocation{ResourceID: r.ID, Start: rs, End: re, Units: 1}
		}
		return out
	}
	if len(base) > 0 && have >= guests {
		return alloc(base), true
	}
	inBase := map[string]bool{}
	for _, r := range base {
		inBase[r.ID] = true
	}
	var pool []Resource
	for _, r := range free {
		if !inBase[r.ID] {
			pool = append(pool, r)
		}
	}
	keep := map[string]bool{}
	for _, id := range soft {
		keep[id] = true
	}
	type pick struct {
		rs       []Resource
		kept     int
		adjacent bool
		waste    int
		first    int
	}
	better := func(a, b pick) bool {
		if len(a.rs) != len(b.rs) {
			return len(a.rs) < len(b.rs)
		}
		if a.kept != b.kept {
			return a.kept > b.kept
		}
		if a.adjacent != b.adjacent {
			return a.adjacent
		}
		if a.waste != b.waste {
			return a.waste < b.waste
		}
		return a.first < b.first
	}
	var best *pick
	combos := e.types[t.ID].Combos
	grouped := len(combos) > 0
	consider := func(add []Resource) {
		sum := have
		for _, r := range add {
			sum += r.Seats
		}
		if sum < guests {
			return
		}
		set := append(append([]Resource{}, base...), add...)
		sum, kept := 0, 0
		idx := make([]int, len(set))
		for i, r := range set {
			sum += r.Seats
			idx[i] = pos[r.ID]
			if keep[r.ID] {
				kept++
			}
		}
		if sum < guests {
			return
		}
		sort.Ints(idx)
		adjacent := true
		for i := 1; i < len(idx); i++ {
			if idx[i] != idx[i-1]+1 {
				adjacent = false
			}
		}
		if grouped { // the venue said these may stand together
			adjacent = true
		}
		p := pick{rs: set, kept: kept, adjacent: adjacent, waste: sum - guests, first: idx[0]}
		if best == nil || better(p, *best) {
			best = &p
		}
	}
	// The venue's combinations: one free table, or tables of one group, as
	// few as possible (sizes are tried from small to big; a size stops the
	// search once it has a hit). Tables staff chose across groups, or outside
	// any, may still be combined freely; staff tables of one group stay in it.
	if grouped {
		if len(base) == 0 {
			for _, r := range pool {
				if r.Seats >= guests {
					consider([]Resource{r})
				}
			}
		}
		inAny := map[string]bool{}
		type group struct{ free []Resource } // free tables beyond base, most seats first
		var groups []group
		for _, g := range combos {
			inG := map[string]bool{}
			for _, id := range g {
				inG[id] = true
				inAny[id] = true
			}
			fits := true
			for _, r := range base {
				fits = fits && inG[r.ID]
			}
			if !fits {
				continue
			}
			var fm []Resource
			for _, id := range g {
				if isFree[id] && !inBase[id] {
					fm = append(fm, e.resByID[id])
				}
			}
			sort.SliceStable(fm, func(i, j int) bool { return fm[i].Seats > fm[j].Seats })
			groups = append(groups, group{fm})
		}
		// choose k more tables from fm[i:] (most seats first), pruning sets
		// that can't seat the party even with the biggest tables left
		var chosen []Resource
		var choose func(fm []Resource, i, k, sum int)
		choose = func(fm []Resource, i, k, sum int) {
			if k == 0 {
				if sum >= guests {
					consider(append([]Resource{}, chosen...))
				}
				return
			}
			for j := i; j <= len(fm)-k; j++ {
				top := sum
				for _, r := range fm[j : j+k] {
					top += r.Seats
				}
				if top < guests {
					return // later tables have fewer seats
				}
				chosen = append(chosen, fm[j])
				choose(fm, j+1, k-1, sum+fm[j].Seats)
				chosen = chosen[:len(chosen)-1]
			}
		}
		for k := 1; best == nil && k <= MaxComboSize; k++ {
			if len(base)+k < 2 {
				continue
			}
			for _, g := range groups {
				if k <= len(g.free) {
					choose(g.free, 0, k, have)
				}
			}
		}
		if best == nil {
			oneGroup := len(groups) > 0 // some group holds all staff tables
			outside := false
			for _, r := range base {
				outside = outside || !inAny[r.ID]
			}
			if len(base) == 0 || (oneGroup && !outside) {
				return nil, false
			}
		}
		grouped = false
	}
	// every set of up to 3 more tables; beyond that, the biggest first.
	// A size is skipped when even its k biggest tables can't seat the party,
	// and threes only for a modest number of tables (the search is cubic).
	n := len(pool)
	seats := make([]int, n)
	for i, r := range pool {
		seats[i] = r.Seats
	}
	sort.Sort(sort.Reverse(sort.IntSlice(seats)))
	reach := func(k int) bool {
		if k > n {
			return false
		}
		sum := have
		for _, s := range seats[:k] {
			sum += s
		}
		return sum >= guests
	}
	if best == nil && reach(1) {
		for i := 0; i < n; i++ {
			consider([]Resource{pool[i]})
		}
	}
	if best == nil && reach(2) {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				consider([]Resource{pool[i], pool[j]})
			}
		}
	}
	if best == nil && reach(3) && n <= maxSeatSearch {
		for i := 0; i < n; i++ {
			for j := i + 1; j < n; j++ {
				for k := j + 1; k < n; k++ {
					consider([]Resource{pool[i], pool[j], pool[k]})
				}
			}
		}
	}
	if best == nil {
		big := append([]Resource{}, pool...)
		sort.SliceStable(big, func(i, j int) bool { return big[i].Seats > big[j].Seats })
		var add []Resource
		sum := have
		for _, r := range big {
			if sum >= guests {
				break
			}
			add = append(add, r)
			sum += r.Seats
		}
		consider(add)
	}
	if best == nil {
		return nil, false
	}
	// in the venue's order
	sort.SliceStable(best.rs, func(i, j int) bool { return pos[best.rs[i].ID] < pos[best.rs[j].ID] })
	return alloc(best.rs), true
}

// maxSeatSearch: up to this many free tables, every set of three is tried.
const maxSeatSearch = 40

// SeatTables: the fewest tables of a type the party needs by seats (for
// prices per table before the tables are picked).
func (e *Engine) SeatTables(typeID string, guests int) int {
	if combos := e.types[typeID].Combos; len(combos) > 0 {
		least := 0
		try := func(rs []Resource) {
			sort.SliceStable(rs, func(i, j int) bool { return rs[i].Seats > rs[j].Seats })
			n, sum := 0, 0
			for _, r := range rs {
				if sum >= guests {
					break
				}
				sum += r.Seats
				n++
			}
			if sum >= guests && (least == 0 || n < least) {
				least = n
			}
		}
		for _, r := range e.byType[typeID] {
			try([]Resource{r})
		}
		for _, g := range combos {
			var rs []Resource
			for _, id := range g {
				rs = append(rs, e.resByID[id])
			}
			try(rs)
		}
		if least > 0 {
			return least
		}
	}
	all := append([]Resource{}, e.byType[typeID]...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Seats > all[j].Seats })
	n, sum := 0, 0
	for _, r := range all {
		if sum >= guests {
			break
		}
		sum += r.Seats
		n++
	}
	return max(n, 1)
}

// peak returns the highest number of units in use on a resource at any
// moment within [s, e).
func peak(resID string, s, e time.Time, occ []Allocation) int {
	var rel []Allocation
	for _, a := range occ {
		if a.ResourceID == resID && a.Units > 0 && a.Overlaps(s, e) {
			rel = append(rel, a)
		}
	}
	max := 0
	points := []time.Time{s}
	for _, a := range rel {
		if a.Start.After(s) {
			points = append(points, a.Start)
		}
	}
	for _, p := range points {
		sum := 0
		for _, a := range rel {
			if !a.Start.After(p) && a.End.After(p) {
				sum += a.Units
			}
		}
		if sum > max {
			max = sum
		}
	}
	return max
}

// Suggest returns up to max alternatives closest to the desired start: first
// the same day ordered by distance in time, then the days around it (±3).
func (e *Engine) Suggest(q Query, desired time.Time, occ []Allocation, max int) ([]Option, error) {
	if _, _, err := e.validate(q); err != nil {
		return nil, err
	}
	desired = desired.In(e.loc)
	day, _ := time.ParseInLocation("2006-01-02", q.Date, e.loc)
	var out []Option
	seen := map[int64]bool{}
	// perDay limits how many options one day contributes: the requested day
	// may fill the list, other days give their single closest option so the
	// guest sees the same time across nearby days.
	collect := func(d time.Time, perDay int) error {
		qq := q
		qq.Date = d.Format("2006-01-02")
		opts, err := e.Options(qq, occ)
		if err != nil {
			return err
		}
		target := time.Date(d.Year(), d.Month(), d.Day(), desired.Hour(), desired.Minute(), 0, 0, e.loc)
		sort.SliceStable(opts, func(i, j int) bool {
			return absDur(opts[i].Start.Sub(target)) < absDur(opts[j].Start.Sub(target))
		})
		taken := 0
		for _, o := range opts {
			if len(out) >= max || taken >= perDay {
				return nil
			}
			if o.Start.Equal(desired) || seen[o.Start.Unix()] {
				continue
			}
			seen[o.Start.Unix()] = true
			out = append(out, o)
			taken++
		}
		return nil
	}
	if err := collect(day, max); err != nil {
		return nil, err
	}
	for i := 1; i <= 3 && len(out) < max; i++ {
		for _, d := range []time.Time{day.AddDate(0, 0, i), day.AddDate(0, 0, -i)} {
			if len(out) >= max {
				break
			}
			if !q.Now.IsZero() && d.Format("2006-01-02") < q.Now.In(e.loc).Format("2006-01-02") {
				continue
			}
			if err := collect(d, 1); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// offline: what is switched off for online booking on the business day, as
// allocations filling each such resource for the whole day (and the night
// after, for venues open past midnight).
func (e *Engine) offline(day time.Time) []Allocation {
	date := day.Format("2006-01-02")
	var out []Allocation
	for _, r := range e.v.Resources {
		t := e.types[r.TypeID]
		if !t.OnlineOff.On(date) && !r.OnlineOff.On(date) {
			continue
		}
		units := 1
		if t.Pool {
			units = max(r.Capacity, 1)
		}
		out = append(out, Allocation{ResourceID: r.ID, Start: e.at(day, 0), End: e.at(day, 48*60), Units: units})
	}
	return out
}
