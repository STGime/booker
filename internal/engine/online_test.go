package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
)

// UC (areas): a resource type or a single unit can be taken out of online
// booking, open-ended or until a date; staff can still book it.
func TestOnlineOff(t *testing.T) {
	off := func(until string) *engine.OnlineOff { return &engine.OnlineOff{Until: until} }

	// the whole type, open-ended: no bowling online, staff still can
	e := newEngine(t, func(v *engine.Venue) { v.ResourceTypes[0].OnlineOff = off("") })
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) != 0 {
		t.Fatalf("lanes are off online, got %v", starts(opts))
	}
	staff := q("bowling", 4, 60)
	staff.Channel = engine.Staff
	if opts, _ := e.Options(staff, nil); len(opts) == 0 {
		t.Fatal("staff can still book lanes")
	}
	// a package needing lanes is gone too; minigolf alone stays
	if opts, _ := e.Options(q("olympic-trio", 4, 120), nil); len(opts) != 0 {
		t.Fatal("package with lanes offered")
	}

	// until the day before: back online on the day
	e = newEngine(t, func(v *engine.Venue) { v.ResourceTypes[0].OnlineOff = off("2026-12-04") })
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) == 0 {
		t.Fatal("off until the 4th, online again on the 5th")
	}
	// until the day itself: still off
	e = newEngine(t, func(v *engine.Venue) { v.ResourceTypes[0].OnlineOff = off(sat) })
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) != 0 {
		t.Fatal("off until and including the day")
	}

	// single units: lanes 1–5 off, so online bookings get lane 6 only
	e = newEngine(t, func(v *engine.Venue) {
		for i := range v.Resources {
			if v.Resources[i].TypeID == "lane" && v.Resources[i].ID != "lane-6" {
				v.Resources[i].OnlineOff = off("")
			}
		}
	})
	opts, _ := e.Options(q("bowling", 4, 60), nil)
	if len(opts) == 0 {
		t.Fatal("lane 6 is still online")
	}
	for _, o := range opts {
		if len(o.Allocations) != 1 || o.Allocations[0].ResourceID != "lane-6" {
			t.Fatalf("online got %v", o.Allocations)
		}
	}
	// two lanes needed (12 guests), only one online
	if opts, _ := e.Options(q("bowling", 12, 60), nil); len(opts) != 0 {
		t.Fatal("two lanes needed, one online")
	}
	// the exact check at booking time agrees
	if _, err := e.Check(q("bowling", 12, 60), at(sat, 16, 0), nil); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatalf("check: %v", err)
	}

	// a pool (minigolf) off online
	e = newEngine(t, func(v *engine.Venue) { v.ResourceTypes[2].OnlineOff = off("") })
	if opts, _ := e.Options(q("olympic-trio", 4, 120), nil); len(opts) != 0 {
		t.Fatal("package with minigolf offered")
	}
}

func TestOnlineOffValidation(t *testing.T) {
	v := newEngine(t).Venue()
	v.ResourceTypes[0].OnlineOff = &engine.OnlineOff{Until: "5.12.2026"}
	if err := v.Validate(); err == nil {
		t.Fatal("bad date accepted")
	}
	v.ResourceTypes[0].OnlineOff = nil
	v.Resources[0].OnlineOff = &engine.OnlineOff{Until: "2026-13-01"}
	if err := v.Validate(); err == nil {
		t.Fatal("bad unit date accepted")
	}
	v.Resources[0].OnlineOff = &engine.OnlineOff{Note: string(make([]byte, 201))}
	if err := v.Validate(); err == nil {
		t.Fatal("long note accepted")
	}
}

// A whole offer (package) can be taken out of online booking too.
func TestOfferOnlineOff(t *testing.T) {
	setOff := func(id string, off *engine.OnlineOff) func(*engine.Venue) {
		return func(v *engine.Venue) {
			for i := range v.Offers {
				if v.Offers[i].ID == id {
					v.Offers[i].OnlineOff = off
				}
			}
		}
	}
	e := newEngine(t, setOff("bowling", &engine.OnlineOff{Note: "league night"}))
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) != 0 {
		t.Fatalf("offer is off online, got %v", starts(opts))
	}
	staff := q("bowling", 4, 60)
	staff.Channel = engine.Staff
	if opts, _ := e.Options(staff, nil); len(opts) == 0 {
		t.Fatal("staff can still book it")
	}
	// other offers with the same lanes stay online
	if opts, _ := e.Options(q("olympic-trio", 4, 120), nil); len(opts) == 0 {
		t.Fatal("other offers went offline too")
	}
	// until a date: off up to and including it, then back
	e = newEngine(t, setOff("bowling", &engine.OnlineOff{Until: "2026-12-04"}))
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) == 0 {
		t.Fatal("off until the 4th, online on the 5th")
	}
	e = newEngine(t, setOff("bowling", &engine.OnlineOff{Until: sat}))
	if opts, _ := e.Options(q("bowling", 4, 60), nil); len(opts) != 0 {
		t.Fatal("off until and including the day")
	}
	// a bad date or a long note is a config error
	v := fixture.Schwarzlicht()
	setOff("bowling", &engine.OnlineOff{Until: "5.12.2026"})(&v)
	var ce *engine.ConfigError
	if err := v.Validate(); !errors.As(err, &ce) || ce.Code != "online_off_date" {
		t.Fatalf("bad date: %v", err)
	}
}

func TestTypeColor(t *testing.T) {
	for _, c := range []string{"", "#3b82f6", "#ABCDEF"} {
		v := fixture.Schwarzlicht()
		v.ResourceTypes[0].Color = c
		if err := v.Validate(); err != nil {
			t.Fatalf("%q: %v", c, err)
		}
	}
	for _, c := range []string{"blue", "#12345", "#1234567", "url(x)", "#12g456"} {
		v := fixture.Schwarzlicht()
		v.ResourceTypes[0].Color = c
		if err := v.Validate(); err == nil || !strings.Contains(err.Error(), "type_color") {
			t.Fatalf("%q accepted: %v", c, err)
		}
	}
}
