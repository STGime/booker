package booking

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// For integrators: availability over several days at once, and bookings
// as a list to page through.

// MaxRangeDays: days one availability request may cover.
const MaxRangeDays = 14

// DayOptions: one date's bookable starts.
type DayOptions struct {
	Date    string          `json:"date"`
	Options []engine.Option `json:"-"`
}

// AvailabilityRange answers the bookable starts for every date from
// fromDate to toDate (YYYY-MM-DD, at most MaxRangeDays).
func (s *Service) AvailabilityRange(ctx context.Context, venueID string, q engine.Query, fromDate, toDate string) ([]DayOptions, error) {
	out, err := s.AvailabilityRanges(ctx, venueID, []engine.Query{q}, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// AvailabilityRanges answers AvailabilityRange for several queries (e.g.
// every offer) with one read of the venue's bookings.
func (s *Service) AvailabilityRanges(ctx context.Context, venueID string, qs []engine.Query, fromDate, toDate string) ([][]DayOptions, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, err
	}
	first, err1 := time.ParseInLocation("2006-01-02", fromDate, e.Location())
	last, err2 := time.ParseInLocation("2006-01-02", toDate, e.Location())
	if err1 != nil || err2 != nil || last.Before(first) {
		return nil, fmt.Errorf("%w: from and to are dates (YYYY-MM-DD), to not before from", ErrInvalid)
	}
	n := int(last.Sub(first).Hours()/24+0.5) + 1
	if n > MaxRangeDays {
		return nil, fmt.Errorf("%w: at most %d days at once", ErrInvalid, MaxRangeDays)
	}
	from, _, _ := dayRange(e, fromDate)
	_, to, _ := dayRange(e, toDate)
	occ, err := s.occupancy(ctx, venueID, from, to, "")
	if err != nil {
		return nil, err
	}
	out := make([][]DayOptions, len(qs))
	for k, q := range qs {
		q.Now = s.Now()
		for i := 0; i < n; i++ {
			d := time.Date(first.Year(), first.Month(), first.Day()+i, 0, 0, 0, 0, e.Location()).Format("2006-01-02")
			q.Date = d
			opts, err := e.Options(q, occ)
			if err != nil && err != engine.ErrDate {
				return nil, err
			}
			out[k] = append(out[k], DayOptions{Date: d, Options: opts})
		}
	}
	return out, nil
}

// BookingPage: one page of a booking list.
type BookingPage struct {
	Bookings []store.Booking `json:"bookings"`
	Total    *int            `json:"total,omitempty"`      // all bookings that match; first page only
	Next     string          `json:"nextCursor,omitempty"` // for the next page; empty at the end
}

// MaxListDays: the widest booking list (a year and a day).
const MaxListDays = 367

// ListBookings: the venue's bookings starting from `from` until before
// `to`, by start then id, optionally of one status, `limit` (1-500) per
// page after `cursor`.
func (s *Service) ListBookings(ctx context.Context, venueID string, from, to time.Time, status string, limit int, cursor string) (BookingPage, error) {
	if !to.After(from) || to.Sub(from) > MaxListDays*24*time.Hour {
		return BookingPage{}, fmt.Errorf("%w: to after from, at most %d days apart", ErrInvalid, MaxListDays)
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		return BookingPage{}, fmt.Errorf("%w: limit is 1 to 500", ErrInvalid)
	}
	if status != "" && !map[string]bool{string(store.Confirmed): true, string(store.Requested): true, string(store.Cancelled): true, string(store.PendingPayment): true}[status] {
		return BookingPage{}, fmt.Errorf("%w: unknown status", ErrInvalid)
	}
	var after time.Time
	afterID := ""
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		at, id, ok := strings.Cut(string(raw), "|")
		t, perr := time.Parse(time.RFC3339Nano, at)
		if err != nil || !ok || perr != nil {
			return BookingPage{}, fmt.Errorf("%w: bad cursor", ErrInvalid)
		}
		after, afterID = t, id
	}
	if _, err := s.Engine(ctx, venueID); err != nil {
		return BookingPage{}, err
	}
	keep := func(b store.Booking) bool {
		if b.Start.Before(from) || !b.Start.Before(to) || status != "" && string(b.Status) != status {
			return false
		}
		return cursor == "" || b.Start.After(after) || b.Start.Equal(after) && b.ID > afterID
	}
	byStart := func(list []store.Booking) {
		sort.Slice(list, func(i, j int) bool {
			if !list[i].Start.Equal(list[j].Start) {
				return list[i].Start.Before(list[j].Start)
			}
			return list[i].ID < list[j].ID
		})
	}
	var list []store.Booking
	page := BookingPage{Bookings: []store.Booking{}}
	if cursor == "" { // first page: the whole range once, for the total
		bs, err := s.Store.Bookings(ctx, venueID, from, to)
		if err != nil {
			return BookingPage{}, err
		}
		for _, b := range bs {
			if keep(b) {
				list = append(list, b)
			}
		}
		n := len(list)
		page.Total = &n
	} else { // later pages: read on from the cursor in growing windows
		lo, span := after, 7*24*time.Hour
		if lo.Before(from) {
			lo = from
		}
		for lo.Before(to) && len(list) <= limit {
			hi := lo.Add(span)
			if hi.After(to) {
				hi = to
			}
			bs, err := s.Store.Bookings(ctx, venueID, lo, hi)
			if err != nil {
				return BookingPage{}, err
			}
			for _, b := range bs {
				if keep(b) && b.Start.Before(hi) && !b.Start.Before(lo) {
					list = append(list, b)
				}
			}
			lo, span = hi, span*2
		}
	}
	byStart(list)
	for _, b := range list {
		if len(page.Bookings) == limit {
			last := page.Bookings[len(page.Bookings)-1]
			page.Next = base64.RawURLEncoding.EncodeToString([]byte(last.Start.UTC().Format(time.RFC3339Nano) + "|" + last.ID))
			break
		}
		page.Bookings = append(page.Bookings, b)
	}
	return page, nil
}

// DayLoad is how full one date is (for the admin's week strip).
type DayLoad struct {
	Date     string            `json:"date"`
	Open     bool              `json:"open"`
	Rate     float64           `json:"rate"` // 0 free … 1 full: its fullest resource type
	Types    []engine.TypeLoad `json:"types,omitempty"`
	Bookings int               `json:"bookings"`
	Guests   int               `json:"guests"`
}

// MaxLoadDays: dates one load request may cover.
const MaxLoadDays = 42

// DayLoads answers how full each date from fromDate to toDate is.
func (s *Service) DayLoads(ctx context.Context, venueID, fromDate, toDate string) ([]DayLoad, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, err
	}
	first, err1 := time.ParseInLocation("2006-01-02", fromDate, e.Location())
	last, err2 := time.ParseInLocation("2006-01-02", toDate, e.Location())
	if err1 != nil || err2 != nil || last.Before(first) {
		return nil, fmt.Errorf("%w: from and to are dates (YYYY-MM-DD), to not before from", ErrInvalid)
	}
	n := int(last.Sub(first).Hours()/24+0.5) + 1
	if n > MaxLoadDays {
		return nil, fmt.Errorf("%w: at most %d days at once", ErrInvalid, MaxLoadDays)
	}
	from, _, _ := dayRange(e, fromDate)
	_, to, _ := dayRange(e, toDate)
	occ, err := s.occupancy(ctx, venueID, from, to, "")
	if err != nil {
		return nil, err
	}
	bs, err := s.Store.Bookings(ctx, venueID, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]DayLoad, 0, n)
	for i := 0; i < n; i++ {
		d := time.Date(first.Year(), first.Month(), first.Day()+i, 0, 0, 0, 0, e.Location()).Format("2006-01-02")
		rate, types, open := e.DayLoad(d, occ)
		for i := range types {
			types[i].Rate = math.Round(types[i].Rate*1000) / 1000
		}
		dl := DayLoad{Date: d, Open: open, Rate: math.Round(rate*1000) / 1000, Types: types}
		for _, b := range bs {
			if b.Date == d && b.Status != store.Cancelled {
				dl.Bookings++
				dl.Guests += b.Guests
			}
		}
		out = append(out, dl)
	}
	return out, nil
}
