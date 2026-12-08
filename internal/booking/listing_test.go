package booking_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/STGime/booker/internal/store"
)

// countingStore counts booking range reads and the days they span.
type countingStore struct {
	*store.Memory
	reads int
	days  float64
}

func (c *countingStore) Bookings(ctx context.Context, venueID string, from, to time.Time) ([]store.Booking, error) {
	c.reads++
	c.days += to.Sub(from).Hours() / 24
	return c.Memory.Bookings(ctx, venueID, from, to)
}

func TestListBookingsPagesFarApart(t *testing.T) {
	s, mem, _ := setup(t)
	ctx := context.Background()
	day := func(d, h int) time.Time { return time.Date(2027, 1, 1, h, 0, 0, 0, berlin).AddDate(0, 0, d) }
	var want []string
	for i, d := range []int{0, 0, 1, 20, 21, 100, 299, 300, 300} {
		id := fmt.Sprintf("b%02d", i)
		h := 14 // equal starts (b00/b01, b07/b08) are ordered by id
		if err := mem.InsertBooking(ctx, store.Booking{ID: id, VenueID: "schwarzlicht-insel", Status: store.Confirmed,
			Start: day(d, h), End: day(d, h+1), Guests: 2}); err != nil {
			t.Fatal(err)
		}
		want = append(want, id)
	}
	cs := &countingStore{Memory: mem}
	s.Store = cs
	from, to := day(0, 0), day(366, 0)
	for _, limit := range []int{1, 2, 4, 500} {
		var got []string
		cursor := ""
		cs.reads, cs.days = 0, 0
		for n := 0; n < 20; n++ {
			p, err := s.ListBookings(ctx, "schwarzlicht-insel", from, to, "", limit, cursor)
			if err != nil {
				t.Fatal(err)
			}
			if (cursor == "") != (p.Total != nil) || p.Total != nil && *p.Total != len(want) {
				t.Fatalf("limit %d: total %v on page %d", limit, p.Total, n)
			}
			if len(p.Bookings) > limit {
				t.Fatalf("limit %d: page of %d", limit, len(p.Bookings))
			}
			for _, b := range p.Bookings {
				got = append(got, b.ID)
			}
			if p.Next == "" {
				break
			}
			cursor = p.Next
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("limit %d: %v, want %v", limit, got, want)
		}
	}
	// a later page near the end reads only from its cursor on
	p, _ := s.ListBookings(ctx, "schwarzlicht-insel", from, to, "", 7, "")
	cs.reads, cs.days = 0, 0
	if _, err := s.ListBookings(ctx, "schwarzlicht-insel", from, to, "", 7, p.Next); err != nil {
		t.Fatal(err)
	}
	if cs.days > 70 {
		t.Errorf("last page read %.0f days", cs.days)
	}
}
