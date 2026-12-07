package booking

import (
	"sort"
	"time"

	"github.com/STGime/booker/internal/store"
)

// Crowd is a stretch of time in which more guests are booked at once than
// the venue's MaxGuestsAtOnce. Guests is the peak inside the stretch.
type Crowd struct {
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
	Guests int       `json:"guests"`
}

// Crowded returns the stretches in which the bookings' guests add up to more
// than limit. A limit of 0 or less means no limit. It only warns: the limit
// is never enforced, since not every booked guest turns up.
func Crowded(bs []store.Booking, limit int) []Crowd {
	if limit <= 0 {
		return nil
	}
	type ev struct {
		at time.Time
		d  int
	}
	var evs []ev
	for _, b := range bs {
		if b.Guests <= 0 || !b.End.After(b.Start) {
			continue
		}
		evs = append(evs, ev{b.Start, b.Guests}, ev{b.End, -b.Guests})
	}
	// Ends before starts at the same instant: back-to-back bookings don't overlap.
	sort.Slice(evs, func(i, j int) bool {
		if !evs[i].at.Equal(evs[j].at) {
			return evs[i].at.Before(evs[j].at)
		}
		return evs[i].d < evs[j].d
	})
	var out []Crowd
	n := 0
	for i := 0; i < len(evs); {
		at := evs[i].at
		for ; i < len(evs) && evs[i].at.Equal(at); i++ {
			n += evs[i].d
		}
		over := n > limit
		last := len(out) - 1
		open := last >= 0 && out[last].End.IsZero()
		switch {
		case over && open:
			out[last].Guests = max(out[last].Guests, n)
		case over:
			out = append(out, Crowd{Start: at, Guests: n})
		case open:
			out[last].End = at
		}
	}
	return out
}
