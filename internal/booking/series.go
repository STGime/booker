package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Limits for recurring bookings (Serientermine).
const (
	MaxSeriesCount = 52 // a year of weekly dates
	MaxEveryWeeks  = 4
)

// SeriesRequest books the same thing every N weeks (staff only), e.g. a
// bowling club every Tuesday 19:00–21:00 on lanes 1–2. Request describes the
// first date.
type SeriesRequest struct {
	Request
	EveryWeeks int `json:"everyWeeks"`
	Count      int `json:"count"`
	// DryRun only reports which dates are free; nothing is booked.
	DryRun bool `json:"dryRun"`
}

// Occurrence is one date of a series and how it went.
type Occurrence struct {
	Date      string    `json:"date"`
	Start     time.Time `json:"start"`
	BookingID string    `json:"bookingId,omitempty"`
	// Error is the code of why this date could not be booked or changed
	// (unavailable, closed, wrong_state, …); empty when it worked.
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// SeriesResult reports every date of a series. A series is not
// all-or-nothing: free dates are booked and conflicts reported, so staff can
// solve them one by one.
type SeriesResult struct {
	SeriesID    string       `json:"seriesId,omitempty"`
	Occurrences []Occurrence `json:"occurrences"`
	Booked      int          `json:"booked"`
	Failed      int          `json:"failed"`
}

func (r *SeriesResult) add(o Occurrence) {
	r.Occurrences = append(r.Occurrences, o)
	if o.Error != "" {
		r.Failed++
	} else if o.BookingID != "" {
		r.Booked++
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
	case errors.Is(err, engine.ErrUnknownOffer):
		return "unknown_offer"
	case errors.Is(err, engine.ErrUnavailable):
		return "unavailable"
	case errors.Is(err, engine.ErrGuests):
		return "invalid_guests"
	case errors.Is(err, engine.ErrDuration):
		return "invalid_duration"
	case errors.Is(err, engine.ErrDate):
		return "invalid_date"
	case errors.Is(err, engine.ErrSelection):
		return "invalid_selection"
	case errors.Is(err, ErrInvalid):
		return "invalid_request"
	case errors.Is(err, ErrWrongState):
		return "wrong_state"
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, ErrTooLate):
		return "too_late"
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
// reports the others. Later dates prefer the lanes/tables the first booked
// date got (or the ones staff chose).
func (s *Service) BookSeries(ctx context.Context, venueID string, r SeriesRequest) (SeriesResult, error) {
	r.Channel = engine.Staff
	if r.EveryWeeks < 1 || r.EveryWeeks > MaxEveryWeeks {
		return SeriesResult{}, fmt.Errorf("%w: repeat every 1 to %d weeks", ErrInvalid, MaxEveryWeeks)
	}
	if r.Count < 2 || r.Count > MaxSeriesCount {
		return SeriesResult{}, fmt.Errorf("%w: a series has 2 to %d dates", ErrInvalid, MaxSeriesCount)
	}
	if err := r.validate(); err != nil {
		return SeriesResult{}, err
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return SeriesResult{}, err
	}
	first, err := time.ParseInLocation("2006-01-02", r.Date, e.Location())
	if err != nil {
		return SeriesResult{}, engine.ErrDate
	}
	local := r.Start.In(e.Location())

	res := SeriesResult{}
	if !r.DryRun {
		res.SeriesID = newID()
	}
	prefer := r.Resources
	for i := 0; i < r.Count; i++ {
		weeks := i * 7 * r.EveryWeeks
		one := r.Request
		one.Date = first.AddDate(0, 0, weeks).Format("2006-01-02")
		// same wall-clock time, also across DST changes
		one.Start = local.AddDate(0, 0, weeks)
		occ := Occurrence{Date: one.Date, Start: one.Start}
		if r.DryRun {
			if err := s.checkFree(ctx, e, venueID, one); err != nil {
				occ = failed(occ, err)
			}
			res.add(occ)
			continue
		}
		one.prefer, one.seriesID = prefer, res.SeriesID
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
	q := engine.Query{OfferID: r.OfferID, Guests: r.Guests, Date: r.Date, Duration: r.Duration, Channel: engine.Staff, Now: s.Now(), Prefer: r.Resources}
	opt, err := e.Check(q, r.Start, occ)
	if err != nil {
		return err
	}
	return hasResources(opt, r.Resources)
}

// following returns the active occurrences of b's series from b on.
func (s *Service) following(ctx context.Context, b store.Booking) ([]store.Booking, error) {
	if b.SeriesID == "" {
		return []store.Booking{b}, nil
	}
	all, err := s.Store.SeriesBookings(ctx, b.VenueID, b.SeriesID)
	if err != nil {
		return nil, err
	}
	var out []store.Booking
	for _, x := range all {
		if x.Status != store.Cancelled && !x.Start.Before(b.Start) {
			out = append(out, x)
		}
	}
	return out, nil
}

// ChangeSeries applies a change to a booking and every later date of its
// series ("this and following"): the same new time of day and day shift,
// duration, guests and resources. Each date is changed on its own; dates that
// don't fit are reported and keep their old time.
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
	res := SeriesResult{SeriesID: b.SeriesID}
	loc := e.Location()
	base, err := time.ParseInLocation("2006-01-02", b.Date, loc)
	if err != nil {
		return res, engine.ErrDate
	}
	for _, x := range list {
		one := r
		xd, err := time.ParseInLocation("2006-01-02", x.Date, loc)
		if err != nil {
			res.add(failed(Occurrence{Date: x.Date, Start: x.Start, BookingID: x.ID}, engine.ErrDate))
			continue
		}
		days := int(xd.Sub(base).Hours()/24 + 0.5)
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
			res.add(failed(Occurrence{Date: x.Date, Start: x.Start, BookingID: x.ID}, err))
			continue
		}
		res.add(Occurrence{Date: nb.Date, Start: nb.Start, BookingID: nb.ID})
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
		if _, err := s.CancelAs(ctx, x.ID, engine.Staff); err != nil {
			res.add(failed(occ, err))
			continue
		}
		res.add(occ)
	}
	return res, nil
}
