package booking_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
)

// UC: a call comes in — "do you have space for 8 for bowling Saturday at
// 16:00 for an hour?" Staff get the answer in one step.
func TestCheckFitsWithLanes(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	r, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 8, Date: sat, Duration: 60}, 16*60)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Fits || r.Option == nil || !r.Option.Start.Equal(at(16, 0)) {
		t.Fatalf("8 people at 16:00 should fit: %+v", r)
	}
	if n := len(r.Option.Allocations); n != 2 {
		t.Fatalf("8 people need 2 lanes, got %d", n)
	}
	// every bookable start of the day, for the day plan to mark
	if len(r.Starts) < 2 || !r.Starts[0].Before(r.Starts[1]) {
		t.Fatalf("starts: %v", r.Starts)
	}
}

func TestCheckFullSuggestsNearestTimesAndOtherDays(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	staff := req("bowling", 8, 60, at(16, 0))
	staff.Channel = engine.Staff
	if _, err := s.Book(ctx, "schwarzlicht-insel", staff); err != nil {
		t.Fatal(err)
	}
	r, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 8, Date: sat, Duration: 60}, 16*60)
	if err != nil {
		t.Fatal(err)
	}
	if r.Fits || r.Option != nil {
		t.Fatalf("both lanes are taken at 16:00: %+v", r)
	}
	for _, st := range r.Starts {
		if st.Equal(at(16, 0)) {
			t.Fatal("16:00 among the starts that fit")
		}
	}
	if len(r.SameDay) == 0 || len(r.SameDay) > booking.CheckSameDay {
		t.Fatalf("want 1..%d other times that day, got %d", booking.CheckSameDay, len(r.SameDay))
	}
	got := map[string]bool{}
	for i, o := range r.SameDay {
		got[o.Start.In(berlin).Format("15:04")] = true
		if i > 0 && !o.Start.After(r.SameDay[i-1].Start) {
			t.Fatal("same-day times not in order")
		}
	}
	if !got["15:00"] || !got["17:00"] {
		t.Fatalf("15:00 and 17:00 are the nearest free times: %v", r.SameDay)
	}
	if len(r.OtherDays) == 0 {
		t.Fatal("the next days at 16:00 are free")
	}
	for _, o := range r.OtherDays {
		lt := o.Start.In(berlin)
		if lt.Hour() != 16 || lt.Minute() != 0 || !lt.After(at(23, 0)) {
			t.Fatalf("other days must be later dates at 16:00: %v", lt)
		}
	}
	if len(r.OtherDays) > booking.CheckOtherDays {
		t.Fatalf("at most %d other days", booking.CheckOtherDays)
	}
}

// Staff may book what guests can't online (here: inside the lead time).
func TestCheckUsesStaffRules(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2), func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "bowling" {
				v.Offers[i].LeadTime = 3 * 24 * 60
			}
		}
	})
	r, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60, Channel: engine.Online}, 16*60)
	if err != nil || !r.Fits {
		t.Fatalf("staff check: %+v %v", r, err)
	}
}

func TestCheckClosedAndBadInput(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	r, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60}, 9*60)
	if err != nil || r.Fits || !r.Open {
		t.Fatalf("9:00 is before opening on an open day: %+v %v", r, err)
	}
	if _, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 99, Date: sat, Duration: 60}, 16*60); !errors.Is(err, engine.ErrGuests) {
		t.Fatalf("too many guests: %v", err)
	}
	if _, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60}, 24*60); err == nil {
		t.Fatal("start after midnight of the day accepted")
	}
}

// The new booking form checks the lanes staff picked by hand.
func TestCheckWithChosenResources(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(2))
	staff := req("bowling", 2, 60, at(16, 0))
	staff.Channel = engine.Staff
	staff.Resources = []string{"lane-1"}
	if _, err := s.Book(ctx, "schwarzlicht-insel", staff); err != nil {
		t.Fatal(err)
	}
	q := engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60}
	if r, err := s.Check(ctx, "schwarzlicht-insel", q, 16*60); err != nil || !r.Fits || r.Option.Allocations[0].ResourceID != "lane-2" {
		t.Fatalf("lane 2 is free: %+v %v", r, err)
	}
	q.Exact = []string{"lane-1"}
	r, err := s.Check(ctx, "schwarzlicht-insel", q, 16*60)
	if err != nil || r.Fits {
		t.Fatalf("lane 1 is taken at 16:00: %+v %v", r, err)
	}
	if _, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 2, Date: sat, Duration: 60, Exact: []string{"table-1"}}, 16*60); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("a table for bowling: %v", err)
	}
	for _, o := range r.SameDay {
		if o.Allocations[0].ResourceID != "lane-1" {
			t.Fatalf("alternatives must keep the chosen lane: %+v", o)
		}
	}
}

// UC: staff check a time of today that has gone by. The answer says so
// instead of "not free", and still offers what is left today.
func TestCheckPastTimeSaysPast(t *testing.T) {
	s, _, c := setup(t, lanesOnly(2))
	c.set(at(19, 22))
	r, err := s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 6, Date: sat, Duration: 120}, 17*60)
	if err != nil {
		t.Fatal(err)
	}
	if r.Fits || !r.Past {
		t.Fatalf("17:00 at 19:22 is past: %+v", r)
	}
	if len(r.SameDay) == 0 || r.SameDay[0].Start.Before(at(19, 0)) {
		t.Fatalf("still offers the rest of the day: %+v", r.SameDay)
	}
	// the running slot is not past (walk-in), a future one neither
	for _, h := range []int{19, 20} {
		r, err = s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 6, Date: sat, Duration: 60}, engine.Minutes(h*60))
		if err != nil || r.Past || !r.Fits {
			t.Fatalf("%d:00 at 19:22: %+v %v", h, r, err)
		}
	}
	// a fully booked future time is "not free", not past
	staff := req("bowling", 8, 60, at(21, 0))
	staff.Channel = engine.Staff
	if _, err := s.Book(ctx, "schwarzlicht-insel", staff); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Check(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 8, Date: sat, Duration: 60}, 21*60); r.Fits || r.Past {
		t.Fatalf("21:00 booked: %+v", r)
	}
}
