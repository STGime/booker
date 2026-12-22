package booking_test

import (
	"context"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
)

// Prices by time on bookings: the booking keeps the price of its start
// time with the rule as a line; a change to another time is priced anew;
// the quote for a time shows it before booking.
func afternoonBowling(v *engine.Venue) {
	for i := range v.Offers {
		if v.Offers[i].ID == "bowling" {
			v.Offers[i].TimePrices = []engine.TimePrice{{ID: "afternoon", Name: engine.I18n{"en": "Afternoon price"},
				Days: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday}, From: 14 * 60, To: 17 * 60, Percent: -20}}
		}
	}
}

func timeLine(lines []engine.Line) int64 {
	for _, l := range lines {
		if l.Kind == "time" {
			return l.Amount
		}
	}
	return 0
}

func TestBookingsArePricedByTheirStartTime(t *testing.T) {
	s, _, _ := setup(t, afternoonBowling)
	ctx := context.Background()
	mon := func(h int) time.Time { return time.Date(2026, 12, 7, h, 0, 0, 0, berlin) } // a Monday
	req := func(h int) booking.Request {
		return booking.Request{OfferID: "bowling", Guests: 4, Date: "2026-12-07", Duration: 60, Start: mon(h), Name: "Lena", Email: "lena@example.com", Channel: engine.Staff}
	}
	full, err := s.Quote(ctx, "schwarzlicht-insel", "bowling", 4, 60, engine.Selection{})
	if err != nil {
		t.Fatal(err)
	}
	cheap := full.Total - (full.Total*20+50)/100

	b, err := s.Book(ctx, "schwarzlicht-insel", req(15))
	if err != nil {
		t.Fatal(err)
	}
	if b.Price != cheap || timeLine(b.Lines) != cheap-full.Total {
		t.Fatalf("15:00: price %d lines %+v, want %d", b.Price, b.Lines, cheap)
	}
	late, err := s.Book(ctx, "schwarzlicht-insel", req(18))
	if err != nil {
		t.Fatal(err)
	}
	if late.Price != full.Total || timeLine(late.Lines) != 0 {
		t.Fatalf("18:00: price %d, want %d", late.Price, full.Total)
	}
	// moved to the evening: the full price
	moved, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: mon(19), Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Price != full.Total || timeLine(moved.Lines) != 0 {
		t.Fatalf("moved to 19:00: price %d lines %+v", moved.Price, moved.Lines)
	}
	// the quote for a time, as the widget asks before booking
	q, err := s.QuoteAt(ctx, "schwarzlicht-insel", "bowling", 4, 60, engine.Selection{}, "2026-12-07", mon(16))
	if err != nil || q.Total != cheap {
		t.Fatalf("quote at 16:00: %d (%v), want %d", q.Total, err, cheap)
	}
	// the free times carry their own price
	opts, err := s.Availability(ctx, "schwarzlicht-insel", engine.Query{OfferID: "bowling", Guests: 4, Date: "2026-12-08", Duration: 60})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range opts {
		h := o.Start.In(berlin).Hour()
		if want := map[bool]int64{true: cheap, false: full.Total}[h >= 14 && h < 17]; o.Price != want {
			t.Fatalf("%02d:00 offered at %d, want %d", h, o.Price, want)
		}
	}
}
