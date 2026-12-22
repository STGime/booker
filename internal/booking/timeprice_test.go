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

// Discounts on open slots, from the day plan: added and removed on their
// own (a config saved from the settings doesn't drop them), priced into
// bookings in that window, gone a week after their day.
func TestSlotDiscountsFromTheDayPlan(t *testing.T) {
	s, _, c := setup(t)
	ctx := context.Background()
	mon := func(h int) time.Time { return time.Date(2026, 12, 7, h, 0, 0, 0, berlin) }
	sd, err := s.AddSlotDiscount(ctx, "schwarzlicht-insel", engine.SlotDiscount{Name: engine.I18n{"de": "Lückenrabatt"}, Date: "2026-12-07", From: 15 * 60, To: 16 * 60, Offers: []string{"bowling"}, Percent: -50})
	if err != nil || sd.ID == "" {
		t.Fatalf("%+v %v", sd, err)
	}
	if _, err := s.AddSlotDiscount(ctx, "schwarzlicht-insel", engine.SlotDiscount{Date: "2026-12-07", From: 16 * 60, To: 15 * 60, Percent: -10}); err == nil {
		t.Fatal("a backwards window was accepted")
	}
	full, _ := s.Quote(ctx, "schwarzlicht-insel", "bowling", 4, 60, engine.Selection{})
	b, err := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "bowling", Guests: 4, Date: "2026-12-07", Duration: 60, Start: mon(15), Name: "Lena", Email: "lena@example.com", Channel: engine.Staff})
	if err != nil {
		t.Fatal(err)
	}
	if b.Price != full.Total-(full.Total*50+50)/100 || timeLine(b.Lines) == 0 {
		t.Fatalf("booked in the gap: %d %+v", b.Price, b.Lines)
	}
	// a config saved from the settings (loaded before) keeps the discount
	v, _ := s.Store.GetVenue(ctx, "schwarzlicht-insel")
	v.SlotDiscounts = nil
	if _, err := s.UpdateVenue(ctx, v, false); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Store.GetVenue(ctx, "schwarzlicht-insel"); len(v.SlotDiscounts) != 1 {
		t.Fatalf("the settings dropped the discount: %+v", v.SlotDiscounts)
	}
	// a week after its day it is cleaned up when the next one is added
	c.set(time.Date(2026, 12, 15, 10, 0, 0, 0, berlin))
	if _, err := s.AddSlotDiscount(ctx, "schwarzlicht-insel", engine.SlotDiscount{Date: "2026-12-16", From: 14 * 60, To: 15 * 60, Percent: -20}); err != nil {
		t.Fatal(err)
	}
	v, _ = s.Store.GetVenue(ctx, "schwarzlicht-insel")
	if len(v.SlotDiscounts) != 1 || v.SlotDiscounts[0].Date != "2026-12-16" {
		t.Fatalf("old discount not cleaned up: %+v", v.SlotDiscounts)
	}
	if err := s.RemoveSlotDiscount(ctx, "schwarzlicht-insel", v.SlotDiscounts[0].ID); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Store.GetVenue(ctx, "schwarzlicht-insel"); len(v.SlotDiscounts) != 0 {
		t.Fatal("not removed")
	}
	// nor does a stale config bring a removed one back
	stale := v
	if _, err := s.UpdateVenue(ctx, stale, false); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Store.GetVenue(ctx, "schwarzlicht-insel"); len(v.SlotDiscounts) != 0 {
		t.Fatal("a stale config brought the discount back")
	}
	if err := s.RemoveSlotDiscount(ctx, "schwarzlicht-insel", "nope"); err == nil {
		t.Fatal("removing an unknown discount succeeded")
	}
}
