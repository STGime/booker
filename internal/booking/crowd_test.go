package booking

import (
	"reflect"
	"testing"
	"time"

	"github.com/STGime/booker/internal/store"
)

func TestCrowded(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, time.UTC) }
	b := func(g, h1, h2 int) store.Booking { return store.Booking{Guests: g, Start: at(h1, 0), End: at(h2, 0)} }
	cases := []struct {
		name  string
		bs    []store.Booking
		limit int
		want  []Crowd
	}{
		{"no limit", []store.Booking{b(100, 14, 16)}, 0, nil},
		{"under", []store.Booking{b(20, 14, 16), b(20, 15, 17)}, 40, nil},
		{"overlap over", []store.Booking{b(20, 14, 16), b(25, 15, 17)}, 40, []Crowd{{at(15, 0), at(16, 0), 45}}},
		{"back to back is fine", []store.Booking{b(30, 14, 16), b(30, 16, 18)}, 40, nil},
		{"one booking over", []store.Booking{b(50, 14, 16)}, 40, []Crowd{{at(14, 0), at(16, 0), 50}}},
		{"peak inside stretch", []store.Booking{b(30, 14, 18), b(15, 15, 17), b(10, 16, 17)}, 40, []Crowd{{at(15, 0), at(17, 0), 55}}},
		{"two stretches", []store.Booking{b(30, 14, 20), b(20, 15, 16), b(20, 18, 19)}, 40, []Crowd{{at(15, 0), at(16, 0), 50}, {at(18, 0), at(19, 0), 50}}},
		{"handover at same instant", []store.Booking{b(30, 14, 16), b(20, 15, 16), b(20, 16, 17)}, 40, []Crowd{{at(15, 0), at(16, 0), 50}}},
	}
	for _, c := range cases {
		if got := Crowded(c.bs, c.limit); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}
