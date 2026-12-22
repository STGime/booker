package booking

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Limits for recurring bookings (Serientermine).
const (
	MaxSeriesCount = 52 // a year of weekly dates
)

// SeriesRequest books the same thing again and again (staff only), e.g. a
// bowling club every Tuesday 19:00–21:00 on lanes 1–2, or on the 2nd Tuesday
// of each month. Request describes the first date; Repeat (see recur.go) and
// Every say how it repeats, Count or Until when it ends.
type SeriesRequest struct {
	Request
	Repeat string `json:"repeat"` // daily, weekly (default), monthly, monthly_nth, monthly_last
	Every  int    `json:"every"`  // every N days/weeks/months
	// EveryWeeks: Every for weekly series (older clients).
	EveryWeeks int    `json:"everyWeeks"`
	Count      int    `json:"count"`
	Until      string `json:"until"` // last possible date, instead of Count
	// DryRun only reports which dates are free; nothing is booked.
	DryRun bool `json:"dryRun"`
	// SeriesID (optional, chosen by the client) makes the request safe to
	// retry: if a series with this id exists, it is returned unchanged.
	SeriesID string `json:"seriesId"`
}

// Occurrence is one date of a series and how it went.
type Occurrence struct {
	Date      string    `json:"date"`
	Start     time.Time `json:"start"`
	BookingID string    `json:"bookingId,omitempty"`
	// Error is the API error code of why this date could not be booked,
	// changed or cancelled (unavailable, wrong_state, …); empty when it worked.
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// SeriesResult reports every date of a series. A series is not
// all-or-nothing: free dates are booked and conflicts reported, so staff can
// solve them one by one.
type SeriesResult struct {
	SeriesID    string       `json:"seriesId,omitempty"`
	Occurrences []Occurrence `json:"occurrences"`
	// OK counts the dates that were booked, changed or cancelled (in a dry
	// run: that are free); Failed those that weren't.
	OK     int `json:"ok"`
	Failed int `json:"failed"`
	// cancelled: dates this call actually cancelled (not already cancelled)
	cancelled []string
}

// Changed: how many dates this call actually cancelled (CancelSeries).
func (r SeriesResult) Changed() int { return len(r.cancelled) }

// CancelledIDs: the bookings this call actually cancelled (CancelSeries).
func (r SeriesResult) CancelledIDs() []string { return r.cancelled }

func (r *SeriesResult) add(o Occurrence) {
	r.Occurrences = append(r.Occurrences, o)
	if o.Error != "" {
		r.Failed++
	} else {
		r.OK++
	}
}

// ErrorCode turns a service error into the API's error code. The HTTP layer
// uses the same codes, so the admin translates both the same way.
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, store.ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrPlan):
		return "plan_required"
	case errors.Is(err, ErrDPA):
		return "dpa_required"
	case errors.Is(err, ErrBlockOverlap):
		return "block_overlap"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	case errors.Is(err, engine.ErrUnknownOffer):
		return "unknown_offer"
	case errors.Is(err, engine.ErrPast):
		return "in_past"
	case errors.Is(err, engine.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, engine.ErrGuests):
		return "invalid_guests"
	case errors.Is(err, engine.ErrDuration):
		return "invalid_duration"
	case errors.Is(err, engine.ErrFields):
		return "invalid_fields"
	case errors.Is(err, engine.ErrSeating):
		return "invalid_seating"
	case errors.Is(err, engine.ErrDate):
		return "invalid_date"
	case errors.Is(err, engine.ErrSelection):
		return "invalid_selection"
	case errors.Is(err, ErrInvalid):
		return "invalid_request"
	case errors.Is(err, ErrWrongState):
		return "wrong_state"
	case errors.Is(err, ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, ErrTooLate):
		return "too_late"
	case errors.Is(err, ErrNotOnline):
		return "not_online"
	case errors.Is(err, ErrBackup):
		return "invalid_backup"
	case errors.Is(err, ErrFileType):
		return "file_type"
	case errors.Is(err, ErrFutureBookings):
		return "future_bookings"
	case errors.Is(err, ErrTransfersOutstanding):
		return "transfers_outstanding"
	case errors.Is(err, ErrNotAMember):
		return "forbidden"
	case errors.Is(err, ErrLastOwner):
		return "last_owner"
	case errors.Is(err, ErrTooMany):
		return "too_many_venues"
	case errors.Is(err, ErrGuestExists):
		return "guest_exists"
	case errors.Is(err, ErrBadRole):
		return "invalid_request"
	}
	return "internal"
}

func failed(o Occurrence, err error) Occurrence {
	o.Error, o.Message = ErrorCode(err), err.Error()
	if o.Error == "internal" {
		o.Message = "internal error"
	}
	return o
}

// BookSeries books every date of a recurring booking that is free and
// reports the others. Everything that doesn't depend on the date (offer,
// party size, duration, price selection, chosen lanes) is checked first and
// fails the whole request. Later dates prefer the lanes/tables the first
// booked date got (or the ones staff chose). Once started, the series is
// completed even if the client goes away; retrying with the same SeriesID
// returns the existing series instead of booking it twice.
func (s *Service) BookSeries(ctx context.Context, venueID string, r SeriesRequest) (SeriesResult, error) {
	r.Channel = engine.Staff
	if err := s.needDPA(ctx, venueID); err != nil {
		return SeriesResult{}, err
	}
	if r.Every == 0 && (r.Repeat == "" || r.Repeat == RepeatWeekly) {
		r.Every = r.EveryWeeks
	}
	if r.Start.IsZero() {
		return SeriesResult{}, fmt.Errorf("%w: start required", ErrInvalid)
	}
	if r.SeriesID != "" && !engine.IDOK(r.SeriesID) {
		return SeriesResult{}, fmt.Errorf("%w: bad series id", ErrInvalid)
	}
	if err := r.validate(); err != nil {
		return SeriesResult{}, err
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return SeriesResult{}, err
	}
	offer, ok := e.Offer(r.OfferID)
	if !ok {
		return SeriesResult{}, engine.ErrUnknownOffer
	}
	if err := checkResources(e, offer, r.Resources); err != nil {
		return SeriesResult{}, err
	}
	if _, err := s.quoteFor(ctx, venueID, r.OfferID, r.Guests, r.Duration, r.Selection, engine.Staff, "", time.Time{}); err != nil {
		if errors.Is(err, engine.ErrSelection) {
			return SeriesResult{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		return SeriesResult{}, err
	}
	first, err := time.ParseInLocation("2006-01-02", r.Date, e.Location())
	if err != nil {
		return SeriesResult{}, engine.ErrDate
	}
	dates, err := seriesDates(first, r.Repeat, r.Every, r.Count, r.Until)
	if err != nil {
		return SeriesResult{}, err
	}
	local := r.Start.In(e.Location())
	// the start's day relative to the first date (a booking after midnight
	// starts on the next calendar day)
	ly, lm, ld := local.Date()
	shift := int(time.Date(ly, lm, ld, 0, 0, 0, 0, time.UTC).Sub(time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)

	res := SeriesResult{}
	if !r.DryRun {
		res.SeriesID = r.SeriesID
		if res.SeriesID == "" {
			res.SeriesID = newID()
		} else if existing, err := s.Store.SeriesBookings(ctx, venueID, res.SeriesID); err != nil {
			return SeriesResult{}, err
		} else if len(existing) > 0 { // a retry: report what is there
			for _, b := range existing {
				res.add(Occurrence{Date: b.Date, Start: b.Start, BookingID: b.ID})
			}
			return res, nil
		}
		ctx = context.WithoutCancel(ctx)
	}
	prefer := r.Resources
	for i, d := range dates {
		one := r.Request
		one.Date = d.Format("2006-01-02")
		// same wall-clock time, also across DST changes
		one.Start = time.Date(d.Year(), d.Month(), d.Day()+shift, local.Hour(), local.Minute(), local.Second(), 0, e.Location())
		occ := Occurrence{Date: one.Date, Start: one.Start}
		if r.DryRun {
			if err := s.checkFree(ctx, e, venueID, one); err != nil {
				occ = failed(occ, err)
			}
			res.add(occ)
			continue
		}
		one.prefer, one.seriesID, one.seriesNo = prefer, res.SeriesID, i
		b, err := s.Book(ctx, venueID, one)
		if err != nil {
			res.add(failed(occ, err))
			continue
		}
		occ.BookingID, occ.Start = b.ID, b.Start
		res.add(occ)
		if len(prefer) == 0 { // keep this date's lanes for the next ones
			as, _ := s.bookingAllocations(ctx, b)
			for _, a := range as {
				prefer = append(prefer, a.ResourceID)
			}
		}
	}
	return res, nil
}

// checkFree reports whether one booking would succeed, without booking.
func (s *Service) checkFree(ctx context.Context, e *engine.Engine, venueID string, r Request) error {
	offer, ok := e.Offer(r.OfferID)
	if !ok {
		return engine.ErrUnknownOffer
	}
	if err := checkResources(e, offer, r.Resources); err != nil {
		return err
	}
	from, to, err := dayRange(e, r.Date)
	if err != nil {
		return err
	}
	occ, err := s.occupancy(ctx, venueID, from, to, "")
	if err != nil {
		return err
	}
	q := engine.Query{OfferID: r.OfferID, Guests: r.Guests, Date: r.Date, Duration: r.Duration, Channel: engine.Staff, Now: s.Now(), Exact: r.Resources}
	opt, err := e.Check(q, r.Start, occ)
	if err != nil {
		return err
	}
	return hasResources(opt, r.Resources)
}

// following returns the active dates of b's series from b on, by their
// position in the series (a date moved on its own keeps its place).
func (s *Service) following(ctx context.Context, b store.Booking) ([]store.Booking, error) {
	if b.Status == store.Cancelled {
		return nil, ErrWrongState
	}
	if b.SeriesID == "" {
		return []store.Booking{b}, nil
	}
	all, err := s.Store.SeriesBookings(ctx, b.VenueID, b.SeriesID)
	if err != nil {
		return nil, err
	}
	var out []store.Booking
	for _, x := range all {
		if x.Status != store.Cancelled && x.SeriesNo >= b.SeriesNo {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SeriesNo < out[j].SeriesNo })
	return out, nil
}

// ChangeSeries applies a change to a booking and every later date of its
// series ("this and following"): the same new time of day and day shift,
// duration, guests and resources. Each date is changed on its own; dates that
// don't fit are reported and keep their old time. Moving later starts with
// the last date, so no date runs into the slot its successor still holds.
func (s *Service) ChangeSeries(ctx context.Context, bookingID string, r ChangeRequest) (SeriesResult, error) {
	r.Channel = engine.Staff
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return SeriesResult{}, err
	}
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return SeriesResult{}, err
	}
	list, err := s.following(ctx, b)
	if err != nil {
		return SeriesResult{}, err
	}
	loc := e.Location()
	base, err := time.ParseInLocation("2006-01-02", b.Date, loc)
	if err != nil {
		return SeriesResult{}, engine.ErrDate
	}
	later := !r.Start.IsZero() && r.Start.After(b.Start)
	order := make([]int, len(list))
	for i := range order {
		order[i] = i
		if later {
			order[i] = len(list) - 1 - i
		}
	}
	occs := make([]Occurrence, len(list))
	for _, i := range order {
		x := list[i]
		one := r
		xd, err := time.ParseInLocation("2006-01-02", x.Date, loc)
		if err != nil {
			occs[i] = failed(Occurrence{Date: x.Date, Start: x.Start, BookingID: x.ID}, engine.ErrDate)
			continue
		}
		days := int(math.Round(xd.Sub(base).Hours() / 24))
		if !r.Start.IsZero() {
			one.Start = r.Start.In(loc).AddDate(0, 0, days)
		}
		if r.Date != "" {
			if d, err := time.ParseInLocation("2006-01-02", r.Date, loc); err == nil {
				one.Date = d.AddDate(0, 0, days).Format("2006-01-02")
			}
		}
		nb, err := s.Change(ctx, x.ID, one)
		if err != nil {
			occs[i] = failed(Occurrence{Date: x.Date, Start: x.Start, BookingID: x.ID}, err)
			continue
		}
		occs[i] = Occurrence{Date: nb.Date, Start: nb.Start, BookingID: nb.ID}
	}
	res := SeriesResult{SeriesID: b.SeriesID}
	for _, o := range occs {
		res.add(o)
	}
	return res, nil
}

// CancelSeries cancels a booking and every later date of its series.
func (s *Service) CancelSeries(ctx context.Context, bookingID string) (SeriesResult, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return SeriesResult{}, err
	}
	list, err := s.following(ctx, b)
	if err != nil {
		return SeriesResult{}, err
	}
	res := SeriesResult{SeriesID: b.SeriesID}
	for _, x := range list {
		occ := Occurrence{Date: x.Date, Start: x.Start, BookingID: x.ID}
		_, before, err := s.CancelReport(ctx, x.ID, engine.Staff)
		if err != nil {
			res.add(failed(occ, err))
			continue
		}
		if before != store.Cancelled {
			res.cancelled = append(res.cancelled, x.ID)
		}
		res.add(occ)
	}
	return res, nil
}
