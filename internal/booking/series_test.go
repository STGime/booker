package booking_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Tuesday 2026-12-08, 19:00 local.
func tue(week int, hh int) time.Time {
	return time.Date(2026, 12, 8+7*week, hh, 0, 0, 0, berlin)
}

func clubSeries(count, every int) booking.SeriesRequest {
	return booking.SeriesRequest{
		Request: booking.Request{OfferID: "bowling", Guests: 8, Date: "2026-12-08", Duration: 120, Start: tue(0, 19),
			Name: "Kegelclub", Resources: []string{"lane-1", "lane-2"}},
		EveryWeeks: every, Count: count,
	}
}

func lanesOf(t *testing.T, mem *store.Memory, id string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, a := range held(t, mem, id) {
		out[a.ResourceID] = true
	}
	return out
}

// UC: bowling club every Tuesday 19–21 on lanes 1–2, with a conflict report.
func TestSeriesBooksFreeDatesAndReportsConflicts(t *testing.T) {
	s, mem, _ := setup(t)
	// lane 1 is blocked on the third Tuesday
	if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{"lane-1"}, Start: tue(2, 18), End: tue(2, 22)}); err != nil {
		t.Fatal(err)
	}
	// a dry run reports it and books nothing
	dry := clubSeries(4, 1)
	dry.DryRun = true
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", dry)
	if err != nil || res.OK != 3 || res.Failed != 1 || res.Occurrences[2].Error != "unavailable" || res.SeriesID != "" {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	if bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", tue(0, 0), tue(4, 0)); len(bs) != 0 {
		t.Fatalf("dry run booked %d", len(bs))
	}

	res, err = s.BookSeries(ctx, "schwarzlicht-insel", clubSeries(4, 1))
	if err != nil || res.OK != 3 || res.Failed != 1 || res.SeriesID == "" {
		t.Fatalf("series: %+v %v", res, err)
	}
	for i, o := range res.Occurrences {
		if !o.Start.Equal(tue(i, 19)) {
			t.Fatalf("date %d starts %v", i, o.Start)
		}
		if i == 2 {
			if o.Error != "unavailable" || o.BookingID != "" {
				t.Fatalf("conflict date: %+v", o)
			}
			continue
		}
		b, _ := mem.GetBooking(ctx, o.BookingID)
		if b.SeriesID != res.SeriesID || b.Channel != engine.Staff || b.Status != store.Confirmed {
			t.Fatalf("occurrence %d: %+v", i, b)
		}
		if l := lanesOf(t, mem, o.BookingID); !l["lane-1"] || !l["lane-2"] || len(l) != 2 {
			t.Fatalf("occurrence %d lanes %v", i, l)
		}
	}
	bs, _ := mem.SeriesBookings(ctx, "schwarzlicht-insel", res.SeriesID)
	if len(bs) != 3 {
		t.Fatalf("series has %d bookings", len(bs))
	}
}

func TestSeriesWithoutChosenLanesKeepsTheFirstDatesLanes(t *testing.T) {
	s, mem, _ := setup(t)
	// lanes 1 and 2 are taken on the first Tuesday only
	if _, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 12, Date: "2026-12-08", Duration: 120,
		Start: tue(0, 19), Name: "Other", Channel: engine.Staff}); err != nil {
		t.Fatal(err)
	}
	r := clubSeries(3, 2)
	r.Resources = nil
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || res.OK != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	first := lanesOf(t, mem, res.Occurrences[0].BookingID)
	if first["lane-1"] || first["lane-2"] {
		t.Fatalf("first date can't have lanes 1/2: %v", first)
	}
	for i, o := range res.Occurrences {
		if !o.Start.Equal(tue(2*i, 19)) {
			t.Fatalf("every 2 weeks: date %d is %v", i, o.Start)
		}
		l := lanesOf(t, mem, o.BookingID)
		for id := range first {
			if !l[id] {
				t.Fatalf("date %d lanes %v, want %v", i, l, first)
			}
		}
	}
}

func TestSeriesKeepsWallClockAcrossDST(t *testing.T) {
	s, _, c := setup(t)
	c.set(time.Date(2027, 3, 1, 10, 0, 0, 0, berlin))
	// Tuesdays 23 and 30 March 2027: summer time starts on 28 March
	r := clubSeries(2, 1)
	r.Date, r.Start = "2027-03-23", time.Date(2027, 3, 23, 19, 0, 0, 0, berlin)
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || res.OK != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if got := res.Occurrences[1].Start.In(berlin); got.Hour() != 19 || got.Day() != 30 {
		t.Fatalf("second date %v", got)
	}
}

func TestSeriesLimits(t *testing.T) {
	s, _, _ := setup(t)
	for _, r := range []booking.SeriesRequest{clubSeries(1, 1), clubSeries(53, 1), clubSeries(4, 0), clubSeries(4, 9)} {
		if _, err := s.BookSeries(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) {
			t.Fatalf("count %d every %d: %v", r.Count, r.EveryWeeks, err)
		}
	}
	// problems that don't depend on the date fail the whole request
	r := clubSeries(2, 1)
	r.Resources = []string{"table-1"}
	if _, err := s.BookSeries(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("wrong lane type: %v", err)
	}
	r = clubSeries(2, 1)
	r.OfferID, r.Resources = "kids-party", nil
	r.Selection = engine.Selection{Categories: map[string]int{"kids": 3, "adults": 1}} // 4, not 8
	for _, dry := range []bool{true, false} {
		r.DryRun = dry
		if _, err := s.BookSeries(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) || !errors.Is(err, engine.ErrSelection) {
			t.Fatalf("selection (dry %v): %v", dry, err)
		}
	}
	r = clubSeries(2, 1)
	r.SeriesID = "bad id!"
	if _, err := s.BookSeries(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("series id: %v", err)
	}
}

// Staff may book more lanes than the party needs (the club wants 2 lanes).
func TestSeriesWithMoreLanesThanNeeded(t *testing.T) {
	s, mem, _ := setup(t)
	r := clubSeries(2, 1)
	r.Guests = 2
	dry := r
	dry.DryRun = true
	if res, err := s.BookSeries(ctx, "schwarzlicht-insel", dry); err != nil || res.Failed != 0 {
		t.Fatalf("dry: %+v %v", res, err)
	}
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || res.OK != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if l := lanesOf(t, mem, res.Occurrences[1].BookingID); len(l) != 2 || !l["lane-1"] || !l["lane-2"] {
		t.Fatalf("lanes %v", l)
	}
}

func TestSeriesRetryWithSameIDDoesNotBookTwice(t *testing.T) {
	s, mem, _ := setup(t)
	r := clubSeries(3, 1)
	r.Resources, r.SeriesID = nil, "client-chosen-1"
	a, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || a.OK != 3 || a.SeriesID != "client-chosen-1" {
		t.Fatalf("%+v %v", a, err)
	}
	b, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || b.OK != 3 || b.Occurrences[0].BookingID != a.Occurrences[0].BookingID {
		t.Fatalf("retry: %+v %v", b, err)
	}
	if bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", tue(0, 0), tue(4, 0)); len(bs) != 3 {
		t.Fatalf("%d bookings after retry", len(bs))
	}
}

func TestSeriesCompletesWhenClientGoesAway(t *testing.T) {
	s, mem, _ := setup(t)
	cctx, cancel := context.WithCancel(ctx)
	n := 0
	mem.BeforeInsertAllocations = func() {
		if n++; n == 2 {
			cancel() // the admin closed the tab after the first date
		}
	}
	res, err := s.BookSeries(cctx, "schwarzlicht-insel", clubSeries(4, 1))
	if err != nil || res.OK != 4 {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSeriesFollowingUsesSeriesOrder(t *testing.T) {
	s, mem, _ := setup(t)
	res, _ := s.BookSeries(ctx, "schwarzlicht-insel", clubSeries(3, 1))
	ids := []string{res.Occurrences[0].BookingID, res.Occurrences[1].BookingID, res.Occurrences[2].BookingID}
	// date 0 alone is moved to the Wednesday after date 1
	if _, err := s.Change(ctx, ids[0], booking.ChangeRequest{Start: tue(1, 19).AddDate(0, 0, 1), Channel: engine.Staff}); err != nil {
		t.Fatal(err)
	}
	cs, err := s.CancelSeries(ctx, ids[1])
	if err != nil || cs.OK != 2 {
		t.Fatalf("%+v %v", cs, err)
	}
	if b, _ := mem.GetBooking(ctx, ids[0]); b.Status == store.Cancelled {
		t.Fatal("an earlier date of the series was cancelled")
	}
	// from a cancelled date there is nothing to follow
	if _, err := s.CancelSeries(ctx, ids[1]); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("from cancelled: %v", err)
	}
	if _, err := s.ChangeSeries(ctx, ids[1], booking.ChangeRequest{Start: tue(1, 18)}); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("change from cancelled: %v", err)
	}
}

func TestSeriesMoveOneWeekLaterKeepsLanes(t *testing.T) {
	s, mem, _ := setup(t)
	res, _ := s.BookSeries(ctx, "schwarzlicht-insel", clubSeries(3, 1))
	cr, err := s.ChangeSeries(ctx, res.Occurrences[0].BookingID, booking.ChangeRequest{Start: tue(1, 19), Resources: []string{"lane-1", "lane-2"}})
	if err != nil || cr.OK != 3 || cr.Failed != 0 {
		t.Fatalf("%+v %v", cr, err)
	}
	for i, o := range cr.Occurrences {
		if !o.Start.Equal(tue(i+1, 19)) {
			t.Fatalf("date %d at %v", i, o.Start)
		}
		if l := lanesOf(t, mem, o.BookingID); !l["lane-1"] || !l["lane-2"] {
			t.Fatalf("date %d lanes %v", i, l)
		}
	}
	// without chosen lanes the dates keep theirs too
	res2, _ := s.BookSeries(ctx, "schwarzlicht-insel", booking.SeriesRequest{Request: booking.Request{OfferID: "bowling", Guests: 8,
		Date: "2026-12-09", Duration: 120, Start: tue(0, 19).AddDate(0, 0, 1), Name: "Wed club"}, EveryWeeks: 1, Count: 2}) // 24 Dec is closed
	first := lanesOf(t, mem, res2.Occurrences[0].BookingID)
	cr, _ = s.ChangeSeries(ctx, res2.Occurrences[0].BookingID, booking.ChangeRequest{Start: tue(1, 19).AddDate(0, 0, 1)})
	if cr.OK != 2 {
		t.Fatalf("%+v", cr)
	}
	for i, o := range cr.Occurrences {
		l := lanesOf(t, mem, o.BookingID)
		for id := range first {
			if !l[id] {
				t.Fatalf("date %d lanes %v, want %v", i, l, first)
			}
		}
	}
}

// UC: edit one or all (this and following) occurrences.
func TestSeriesChangeAndCancelFollowing(t *testing.T) {
	s, mem, _ := setup(t)
	res, _ := s.BookSeries(ctx, "schwarzlicht-insel", clubSeries(4, 1))
	ids := []string{}
	for _, o := range res.Occurrences {
		ids = append(ids, o.BookingID)
	}
	// one date only: the normal change
	if _, err := s.Change(ctx, ids[0], booking.ChangeRequest{Start: tue(0, 17), Channel: engine.Staff}); err != nil {
		t.Fatal(err)
	}
	// from the second date on: 18:00 on lanes 3+4
	cr, err := s.ChangeSeries(ctx, ids[1], booking.ChangeRequest{Start: tue(1, 18), Resources: []string{"lane-3", "lane-4"}})
	if err != nil || cr.OK != 3 || cr.Failed != 0 {
		t.Fatalf("change following: %+v %v", cr, err)
	}
	want := []int{17, 18, 18, 18}
	for i, id := range ids {
		b, _ := mem.GetBooking(ctx, id)
		if !b.Start.Equal(tue(i, want[i])) {
			t.Fatalf("date %d at %v, want %d:00", i, b.Start.In(berlin), want[i])
		}
		if i > 0 {
			if l := lanesOf(t, mem, id); !l["lane-3"] || !l["lane-4"] {
				t.Fatalf("date %d lanes %v", i, l)
			}
		}
	}
	// cancel from the third date on
	cs, err := s.CancelSeries(ctx, ids[2])
	if err != nil || cs.OK != 2 {
		t.Fatalf("cancel following: %+v %v", cs, err)
	}
	for i, id := range ids {
		b, _ := mem.GetBooking(ctx, id)
		if (i >= 2) != (b.Status == store.Cancelled) {
			t.Fatalf("date %d status %s", i, b.Status)
		}
	}
	// a single booking (no series): "following" is just itself
	one, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	if cs, err := s.CancelSeries(ctx, one.ID); err != nil || cs.OK != 1 {
		t.Fatalf("single: %+v %v", cs, err)
	}
}

func TestSeriesChangeReportsDatesThatDontFit(t *testing.T) {
	s, _, _ := setup(t)
	res, _ := s.BookSeries(ctx, "schwarzlicht-insel", clubSeries(3, 1))
	// lane 3 is taken at 18:00 on the last Tuesday
	if _, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 2, Date: "2026-12-22", Duration: 60,
		Start: tue(2, 18), Name: "X", Channel: engine.Staff, Resources: []string{"lane-3"}}); err != nil {
		t.Fatal(err)
	}
	cr, _ := s.ChangeSeries(ctx, res.Occurrences[0].BookingID, booking.ChangeRequest{Start: tue(0, 18), Resources: []string{"lane-3", "lane-4"}})
	if cr.OK != 2 || cr.Failed != 1 || cr.Occurrences[2].Error != "unavailable" || !cr.Occurrences[2].Start.Equal(tue(2, 19)) {
		t.Fatalf("%+v", cr)
	}
}

func TestStaffBookingWithChosenLanes(t *testing.T) {
	s, mem, _ := setup(t)
	b, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60,
		Start: at(16, 0), Name: "X", Channel: engine.Staff, Resources: []string{"lane-5"}})
	if err != nil || !lanesOf(t, mem, b.ID)["lane-5"] {
		t.Fatalf("%v %v", err, lanesOf(t, mem, b.ID))
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60,
		Start: at(16, 0), Name: "Y", Channel: engine.Staff, Resources: []string{"lane-5"}}); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("taken lane: %v", err)
	}
	// guests can't choose: the field is ignored
	g := req("bowling", 2, 60, at(16, 0))
	g.Resources = []string{"lane-5"}
	gb, err := s.Book(ctx, "schwarzlicht-insel", g)
	if err != nil || lanesOf(t, mem, gb.ID)["lane-5"] {
		t.Fatalf("guest: %v %v", err, lanesOf(t, mem, gb.ID))
	}
}

// The club meets on the 2nd Tuesday of each month until June, 19:00 local
// time also after the clocks change in March.
func TestSeriesMonthlyNthUntil(t *testing.T) {
	s, _, _ := setup(t)
	r := clubSeries(0, 0)
	r.Repeat, r.Every, r.Until = booking.RepeatMonthlyNth, 1, "2027-06-30"
	r.Date, r.Start = "2027-01-12", time.Date(2027, 1, 12, 19, 0, 0, 0, berlin)
	res, err := s.BookSeries(ctx, "schwarzlicht-insel", r)
	if err != nil || res.Failed != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	var got []string
	for _, o := range res.Occurrences {
		st := o.Start.In(berlin)
		if st.Hour() != 19 || st.Weekday() != time.Tuesday {
			t.Errorf("%s starts %v", o.Date, st)
		}
		got = append(got, o.Date)
	}
	if want := "[2027-01-12 2027-02-09 2027-03-09 2027-04-13 2027-05-11 2027-06-08]"; fmt.Sprint(got) != want {
		t.Fatalf("dates %v, want %s", got, want)
	}
}
