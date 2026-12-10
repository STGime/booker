package engine_test

import (
	"math"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
)

func TestDayLoad(t *testing.T) {
	e := newEngine(t)
	v := e.Venue()
	open := func(date string) (time.Time, time.Time) {
		ws := e.OpenWindows(date)
		d, _ := time.ParseInLocation("2006-01-02", date, berlin)
		return d.Add(time.Duration(ws[0].From) * time.Minute), d.Add(time.Duration(ws[0].To) * time.Minute)
	}
	if n := len(e.OpenWindows(sat)); n != 1 {
		t.Fatalf("fixture saturday has %d windows, want 1", n)
	}
	rate := func(occ []engine.Allocation) (float64, map[string]float64) {
		r, types, ok := e.DayLoad(sat, occ)
		if !ok {
			t.Fatal("saturday closed")
		}
		m := map[string]float64{}
		for _, tl := range types {
			m[tl.TypeID] = tl.Rate
		}
		return r, m
	}
	// nothing booked: free, every type listed
	if r, m := rate(nil); r != 0 || len(m) == 0 {
		t.Fatalf("empty: %v %v", r, m)
	}
	// every unit taken all day (pools to capacity): full
	from, to := open(sat)
	var all []engine.Allocation
	for _, r := range v.Resources {
		all = append(all, engine.Allocation{ResourceID: r.ID, Start: from.Add(-time.Hour), End: to.Add(time.Hour), Units: max(r.Capacity, 1)})
	}
	if r, _ := rate(all); math.Abs(r-1) > 1e-9 && len(e.OpenWindows(sat)) == 1 {
		t.Fatalf("full: %v", r)
	}
	// group the resources by type
	byType := map[string][]engine.Resource{}
	for _, r := range v.Resources {
		byType[r.TypeID] = append(byType[r.TypeID], r)
	}
	var lanes []engine.Resource // an exclusive type with several units
	var pool engine.Resource    // a pool resource
	for _, ty := range v.ResourceTypes {
		if ty.Pool && len(byType[ty.ID]) > 0 && pool.ID == "" {
			pool = byType[ty.ID][0]
		}
		if !ty.Pool && len(byType[ty.ID]) > len(lanes) {
			lanes = byType[ty.ID]
		}
	}
	if len(lanes) < 2 || pool.ID == "" || pool.Capacity < 2 {
		t.Fatal("fixture needs a type with several lanes and a pool")
	}
	laneType := lanes[0].TypeID
	// one lane, half its open time, booked twice over the same hours
	// (double counts nothing)
	mid := from.Add(to.Sub(from) / 2)
	one := []engine.Allocation{{ResourceID: lanes[0].ID, Start: from, End: mid, Units: 1}, {ResourceID: lanes[0].ID, Start: from, End: mid, Units: 1}}
	r1, _ := rate(one)
	r2, m2 := rate(one[:1])
	if r1 <= 0 || r1 != r2 {
		t.Fatalf("overlaps counted twice: %v vs %v", r1, r2)
	}
	if want := 0.5 / float64(len(lanes)); len(e.OpenWindows(sat)) == 1 && math.Abs(m2[laneType]-want) > 1e-9 {
		t.Fatalf("one lane half the day: %v, want %v", m2[laneType], want)
	}
	// more booked means fuller
	two := append(one[:1:1], engine.Allocation{ResourceID: lanes[1].ID, Start: from, End: mid, Units: 1})
	if r3, _ := rate(two); r3 <= r2 {
		t.Fatalf("not monotonic: %v <= %v", r3, r2)
	}
	// every lane sold out and nothing else booked: the day is full, the
	// other types free
	var sold []engine.Allocation
	for _, l := range lanes {
		sold = append(sold, engine.Allocation{ResourceID: l.ID, Start: from, End: to, Units: 1})
	}
	if r, m := rate(sold); len(e.OpenWindows(sat)) == 1 && (math.Abs(r-1) > 1e-9 || m[laneType] != r || m[pool.TypeID] != 0) {
		t.Fatalf("lanes sold out: %v %v", r, m)
	}
	// a pool counts by the share of its persons: half the persons all
	// day is half full, however many it holds
	half := []engine.Allocation{{ResourceID: pool.ID, Start: from, End: to, Units: pool.Capacity / 2}}
	want := float64(pool.Capacity/2) / float64(pool.Capacity) / float64(len(byType[pool.TypeID]))
	if _, m := rate(half); len(e.OpenWindows(sat)) == 1 && math.Abs(m[pool.TypeID]-want) > 1e-9 {
		t.Fatalf("pool: %v, want %v", m[pool.TypeID], want)
	}
	// a closed day
	closed := newEngine(t, func(v *engine.Venue) { v.Exceptions = map[string][]engine.Window{sat: nil} })
	if _, _, ok := closed.DayLoad(sat, nil); ok {
		t.Fatal("closed day open")
	}
	if _, _, ok := e.DayLoad("12/05/2026", nil); ok {
		t.Fatal("bad date")
	}
}
