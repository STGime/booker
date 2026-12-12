package booking_test

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// No overbooking, whatever happens at once. Two API instances (two
// services, one store, each with its own in-process locks) take a random
// mix of guest and staff bookings, changes, cancellations and blocks from
// many goroutines (also restores of cancelled bookings), on every resource type of the pilot venue (lanes,
// tables, minigolf and laser pools). Afterwards, at every moment:
//   - a lane or table holds at most one booking or block,
//   - a pool never holds more guests than its capacity,
//   - every confirmed booking still has all its allocations.
//
// The random seed is logged, so a failure can be replayed.
func TestNoOverbookingUnderMixedLoad(t *testing.T) {
	s1, mem, c := setup(t)
	s2 := booking.New(mem) // a second API instance on the same data
	s2.Now = c.now
	e, err := s1.Engine(ctx, "schwarzlicht-insel")
	if err != nil {
		t.Fatal(err)
	}
	v := e.Venue()
	seed := time.Now().UnixNano()
	if x := os.Getenv("SEED"); x != "" {
		seed, _ = strconv.ParseInt(x, 10, 64)
	}
	workers, iters := 12, 40
	if x := os.Getenv("WORKERS"); x != "" {
		workers, _ = strconv.Atoi(x)
	}
	if x := os.Getenv("ITERS"); x != "" {
		iters, _ = strconv.Atoi(x)
	}
	t.Logf("seed %d", seed)

	dates := []string{"2026-12-05", "2026-12-06"}
	var ok, failed atomic.Int32
	var mu sync.Mutex
	var booked []string
	pickBooked := func(r *rand.Rand) string {
		mu.Lock()
		defer mu.Unlock()
		if len(booked) == 0 {
			return ""
		}
		return booked[r.Intn(len(booked))]
	}
	var wg sync.WaitGroup
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			r := rand.New(rand.NewSource(seed + int64(g)))
			s := s1
			if g%2 == 1 {
				s = s2
			}
			for i := 0; i < iters; i++ {
				date := dates[r.Intn(len(dates))]
				day, _ := time.ParseInLocation("2006-01-02", date, berlin)
				start := day.Add(time.Duration(12+r.Intn(11))*time.Hour + time.Duration(15*r.Intn(4))*time.Minute)
				switch op := r.Intn(11); {
				case op < 6: // a booking: guest (online) or staff
					o := v.Offers[r.Intn(len(v.Offers))]
					guests := o.MinGuests + r.Intn(min(o.MaxGuests-o.MinGuests+1, 12))
					rq := booking.Request{OfferID: o.ID, Guests: guests, Date: date, Duration: o.Durations[r.Intn(len(o.Durations))],
						Start: start, Name: fmt.Sprintf("G%d-%d", g, i), Email: fmt.Sprintf("g%d-%d@x.test", g, i), Lang: "de", Channel: engine.Online}
					if o.Price.Categories != nil {
						rq.Selection = engine.Selection{Categories: map[string]int{o.Price.Categories[0].ID: guests}}
					}
					if r.Intn(2) == 0 {
						rq.Channel = engine.Staff
					}
					if b, err := s.Book(ctx, "schwarzlicht-insel", rq); err == nil {
						ok.Add(1)
						mu.Lock()
						booked = append(booked, b.ID)
						mu.Unlock()
					} else {
						failed.Add(1)
					}
				case op < 8: // staff move an existing booking
					if id := pickBooked(r); id != "" {
						if _, err := s.Change(ctx, id, booking.ChangeRequest{Start: start, Date: date, Channel: engine.Staff}); err == nil {
							ok.Add(1)
						}
					}
				case op < 9: // a cancellation
					if id := pickBooked(r); id != "" {
						_, _ = s.Cancel(ctx, id)
					}
				case op < 10: // staff restore a cancelled booking
					if id := pickBooked(r); id != "" {
						if _, err := s.Restore(ctx, id); err == nil {
							ok.Add(1)
						}
					}
				default: // a block (never forced)
					res := v.Resources[r.Intn(len(v.Resources))]
					if _, _, err := s.AddBlock(ctx, "schwarzlicht-insel", booking.BlockRequest{ResourceIDs: []string{res.ID},
						Start: start, End: start.Add(time.Hour), Reason: "test"}); err == nil {
						ok.Add(1)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	t.Logf("%d writes succeeded, %d bookings refused", ok.Load(), failed.Load())
	if int(ok.Load()) < workers*iters/10 {
		t.Errorf("too few successful writes (%d): the test proves nothing", ok.Load())
	}

	// the invariants
	from := time.Date(2026, 12, 4, 0, 0, 0, 0, berlin)
	to := time.Date(2026, 12, 9, 0, 0, 0, 0, berlin)
	all, err := mem.Allocations(ctx, "schwarzlicht-insel", from, to)
	if err != nil {
		t.Fatal(err)
	}
	now := c.now()
	byRes := map[string][]store.Allocation{}
	for _, a := range all {
		if a.Active(now) {
			byRes[a.ResourceID] = append(byRes[a.ResourceID], a)
		}
	}
	for _, res := range v.Resources {
		pool := false
		for _, ty := range v.ResourceTypes {
			pool = pool || ty.ID == res.TypeID && ty.Pool
		}
		as := byRes[res.ID]
		if pool {
			// pool: guests at every change point
			var points []time.Time
			for _, a := range as {
				points = append(points, a.Start)
			}
			for _, p := range points {
				n, blocked := 0, false
				for _, a := range as {
					if !a.Start.After(p) && a.End.After(p) {
						if a.BlockID != "" {
							blocked = true
						} else {
							n += a.Units
						}
					}
				}
				if n > res.Capacity || blocked && n > 0 {
					t.Errorf("%s holds %d guests at %s (capacity %d, blocked %v)", res.ID, n, p.In(berlin).Format("Mon 15:04"), res.Capacity, blocked)
				}
			}
			continue
		}
		// a lane or table: no two allocations at once where one is a booking
		// (two blocks may overlap: both just say "not bookable")
		for i := range as {
			for j := i + 1; j < len(as); j++ {
				x, y := as[i], as[j]
				if x.BlockID != "" && y.BlockID != "" || !x.Start.Before(y.End) || !y.Start.Before(x.End) {
					continue
				}
				t.Errorf("%s double-booked: %s–%s (booking %q block %q) and %s–%s (booking %q block %q)", res.ID,
					x.Start.In(berlin).Format("Mon 15:04"), x.End.In(berlin).Format("15:04"), x.BookingID, x.BlockID,
					y.Start.In(berlin).Format("Mon 15:04"), y.End.In(berlin).Format("15:04"), y.BookingID, y.BlockID)
			}
		}
	}
	// every live booking kept all its allocations, cancelled ones hold nothing
	bs, _ := mem.Bookings(ctx, "schwarzlicht-insel", from, to)
	held := map[string]int{}
	for _, a := range all {
		if a.Active(now) && a.BookingID != "" {
			held[a.BookingID]++
		}
	}
	for _, b := range bs {
		switch b.Status {
		case store.Cancelled:
			if held[b.ID] != 0 {
				t.Errorf("cancelled booking %s still holds %d allocations", b.ID, held[b.ID])
			}
		case store.Confirmed:
			if held[b.ID] == 0 {
				t.Errorf("confirmed booking %s holds nothing", b.ID)
			}
		}
	}
}
