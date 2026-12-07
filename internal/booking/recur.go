package booking

import (
	"fmt"
	"time"
)

// How a series repeats. Monthly patterns take the day from the first date:
// "monthly" the same day of the month (the 15th), "monthly_nth" the same
// weekday by its number in the month (the 2nd Tuesday), "monthly_last" the
// last such weekday (the last Friday). Months without that day (a 31st, a
// 5th Tuesday) are skipped, as calendars do.
const (
	RepeatDaily       = "daily"
	RepeatWeekly      = "weekly"
	RepeatMonthly     = "monthly"
	RepeatMonthlyNth  = "monthly_nth"
	RepeatMonthlyLast = "monthly_last"
)

// largest interval per pattern: every 30 days, 8 weeks, 12 months
var maxEvery = map[string]int{RepeatDaily: 30, RepeatWeekly: 8, RepeatMonthly: 12, RepeatMonthlyNth: 12, RepeatMonthlyLast: 12}

// MaxSeriesDays: a series ends within two years of its first date.
const MaxSeriesDays = 731

// seriesDates lists a series' dates from its first one. Exactly one of count
// (2…MaxSeriesCount) and until (a date on or after first) ends the series.
func seriesDates(first time.Time, repeat string, every, count int, until string) ([]time.Time, error) {
	if repeat == "" {
		repeat = RepeatWeekly
	}
	limit, ok := maxEvery[repeat]
	if !ok {
		return nil, fmt.Errorf("%w: unknown repeat %q", ErrInvalid, repeat)
	}
	if every < 1 || every > limit {
		return nil, fmt.Errorf("%w: repeat every 1 to %d", ErrInvalid, limit)
	}
	y, m, d := first.Date()
	first = time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	var end time.Time
	switch {
	case (count == 0) == (until == ""):
		return nil, fmt.Errorf("%w: give either a number of dates or an end date", ErrInvalid)
	case until != "":
		u, err := time.Parse("2006-01-02", until)
		if err != nil || u.Before(first) {
			return nil, fmt.Errorf("%w: the end date must be on or after the first date", ErrInvalid)
		}
		end = u
	case count < 2 || count > MaxSeriesCount:
		return nil, fmt.Errorf("%w: a series has 2 to %d dates", ErrInvalid, MaxSeriesCount)
	}
	horizon := first.AddDate(0, 0, MaxSeriesDays)
	if end.IsZero() || end.After(horizon) {
		if until != "" && end.After(horizon) {
			return nil, fmt.Errorf("%w: a series ends within two years", ErrInvalid)
		}
		end = horizon
	}
	nth := (d-1)/7 + 1 // 2nd Tuesday: nth = 2
	wd := first.Weekday()
	var out []time.Time
	for i := 0; ; i++ {
		var next time.Time
		ok := true
		switch repeat {
		case RepeatDaily:
			next = first.AddDate(0, 0, i*every)
		case RepeatWeekly:
			next = first.AddDate(0, 0, i*7*every)
		default:
			ym := time.Date(y, m+time.Month(i*every), 1, 0, 0, 0, 0, time.UTC)
			switch repeat {
			case RepeatMonthly:
				next = ym.AddDate(0, 0, d-1)
				ok = next.Month() == ym.Month() // no 31st in this month
			case RepeatMonthlyNth:
				next = nthWeekday(ym, wd, nth)
				ok = next.Month() == ym.Month() // no 5th Tuesday
			case RepeatMonthlyLast:
				next = lastWeekday(ym, wd)
			}
		}
		if next.After(end) {
			break
		}
		if ok {
			out = append(out, next)
			if count > 0 && len(out) == count {
				break
			}
			if len(out) > MaxSeriesCount {
				return nil, fmt.Errorf("%w: a series has at most %d dates; choose an earlier end date", ErrInvalid, MaxSeriesCount)
			}
		}
	}
	if len(out) == 0 || !out[0].Equal(first) {
		// e.g. "last Friday" from a date that isn't one
		return nil, fmt.Errorf("%w: the first date doesn't fit the pattern", ErrInvalid)
	}
	if count > 0 && len(out) < count {
		return nil, fmt.Errorf("%w: only %d of %d dates fit within two years; choose fewer dates", ErrInvalid, len(out), count)
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("%w: a series needs at least 2 dates; choose a later end date", ErrInvalid)
	}
	return out, nil
}

// nthWeekday: the nth wd of the month starting at som (may spill into the
// next month when there is no such day).
func nthWeekday(som time.Time, wd time.Weekday, n int) time.Time {
	off := (int(wd) - int(som.Weekday()) + 7) % 7
	return som.AddDate(0, 0, off+7*(n-1))
}

// lastWeekday: the last wd of the month starting at som.
func lastWeekday(som time.Time, wd time.Weekday) time.Time {
	last := som.AddDate(0, 1, -1)
	back := (int(last.Weekday()) - int(wd) + 7) % 7
	return last.AddDate(0, 0, -back)
}
