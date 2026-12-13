package booking

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// How many alternatives a check proposes.
const (
	CheckSameDay   = 4 // other times on the asked day, nearest first
	CheckOtherDays = 7 // the same time on the following days
)

// CheckResult answers a caller's question "do you have space for 8 for
// bowling on Wednesday at 16:00 for an hour?" by the staff's rules.
type CheckResult struct {
	Fits      bool            `json:"fits"`
	Open      bool            `json:"open"`             // the venue opens that day
	Past      bool            `json:"past"`             // the asked time has gone by (today, earlier)
	Option    *engine.Option  `json:"option,omitempty"` // the booking it would be (lanes chosen)
	SameDay   []engine.Option `json:"sameDay"`          // other free times that day, by time
	OtherDays []engine.Option `json:"otherDays"`        // the same time on later days
	Starts    []time.Time     `json:"starts"`           // every start that fits that day (day plan marks)
}

// Check answers whether the query fits at minute `start` of its date (staff
// channel: online-only rules don't apply; q.Exact: resources staff chose)
// and, either way, the nearest
// other times that day and the same time on the next days.
func (s *Service) Check(ctx context.Context, venueID string, q engine.Query, start engine.Minutes) (CheckResult, error) {
	if start < 0 || start >= 24*60 {
		return CheckResult{}, fmt.Errorf("%w: start is a time of day", ErrInvalid)
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return CheckResult{}, err
	}
	first, err := time.ParseInLocation("2006-01-02", q.Date, e.Location())
	if err != nil {
		return CheckResult{}, engine.ErrDate
	}
	if o, ok := e.Offer(q.OfferID); ok && len(q.Exact) > 0 {
		if err := checkResources(e, o, q.Exact); err != nil {
			return CheckResult{}, err
		}
	}
	q.Channel, q.Now = engine.Staff, s.Now()
	from, _, err := dayRange(e, q.Date)
	if err != nil {
		return CheckResult{}, err
	}
	lastDate := first.AddDate(0, 0, CheckOtherDays).Format("2006-01-02")
	_, to, err := dayRange(e, lastDate)
	if err != nil {
		return CheckResult{}, err
	}
	occ, err := s.occupancy(ctx, venueID, from, to, "")
	if err != nil {
		return CheckResult{}, err
	}
	opts, err := e.Options(q, occ)
	if err != nil {
		return CheckResult{}, err
	}
	_, _, open := e.DayLoad(q.Date, occ)
	res := CheckResult{Open: open, SameDay: []engine.Option{}, OtherDays: []engine.Option{}, Starts: []time.Time{}}
	at := func(day time.Time) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), int(start)/60, int(start)%60, 0, 0, e.Location())
	}
	want := at(first)
	var others []engine.Option
	for i := range opts {
		res.Starts = append(res.Starts, opts[i].Start)
		if opts[i].Start.Equal(want) {
			res.Fits, res.Option = true, &opts[i]
		} else {
			others = append(others, opts[i])
		}
	}
	res.Past = !res.Fits && e.Past(q, want)
	dist := func(o engine.Option) time.Duration { return max(o.Start.Sub(want), want.Sub(o.Start)) }
	slices.SortStableFunc(others, func(a, b engine.Option) int { return int(dist(a) - dist(b)) })
	res.SameDay = append(res.SameDay, others[:min(len(others), CheckSameDay)]...)
	slices.SortFunc(res.SameDay, func(a, b engine.Option) int { return a.Start.Compare(b.Start) })
	for i := 1; i <= CheckOtherDays; i++ {
		d := first.AddDate(0, 0, i)
		dq := q
		dq.Date = d.Format("2006-01-02")
		dopts, err := e.Options(dq, occ)
		if err != nil {
			return CheckResult{}, err
		}
		for _, o := range dopts {
			if o.Start.Equal(at(d)) {
				res.OtherDays = append(res.OtherDays, o)
				break
			}
		}
	}
	return res, nil
}
