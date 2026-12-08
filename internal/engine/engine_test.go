package engine_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

// Saturday 2026-12-05, the day of the real birthday booking.
const sat = "2026-12-05"

func at(date string, hh, mm int) time.Time {
	d, _ := time.ParseInLocation("2006-01-02", date, berlin)
	return time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, berlin)
}

func newEngine(t *testing.T, mut ...func(*engine.Venue)) *engine.Engine {
	t.Helper()
	v := fixture.Schwarzlicht()
	for _, m := range mut {
		m(&v)
	}
	e, err := engine.New(v)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// morning of the day before, so lead times never interfere unless intended.
var now = at("2026-12-04", 9, 0)

func q(offer string, guests int, dur engine.Minutes) engine.Query {
	return engine.Query{OfferID: offer, Guests: guests, Date: sat, Duration: dur, Channel: engine.Online, Now: now}
}

func starts(opts []engine.Option) []string {
	var s []string
	for _, o := range opts {
		s = append(s, o.Start.Format("15:04"))
	}
	return s
}

func block(res string, from, to time.Time) engine.Allocation {
	return engine.Allocation{ResourceID: res, Start: from, End: to, Units: 1}
}

// keepLanes leaves only the given lanes and lowers guest limits to match.
func keepLanes(ids ...string) func(*engine.Venue) {
	return func(v *engine.Venue) {
		keep := map[string]bool{}
		for _, id := range ids {
			keep[id] = true
		}
		var rs []engine.Resource
		for _, r := range v.Resources {
			if r.TypeID != "lane" || keep[r.ID] {
				rs = append(rs, r)
			}
		}
		v.Resources = rs
		for i := range v.Offers {
			if v.Offers[i].MaxGuests > 6*len(ids) {
				v.Offers[i].MaxGuests = 6 * len(ids)
			}
		}
	}
}

func TestFixtureIsValid(t *testing.T) {
	newEngine(t)
}

// UC: only show start times that are actually bookable — lanes on full hours.
func TestLanesOnlyOnFullHours(t *testing.T) {
	e := newEngine(t)
	opts, err := e.Options(q("bowling", 4, 60), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) == 0 {
		t.Fatal("expected options")
	}
	for _, o := range opts {
		if o.Start.Minute() != 0 {
			t.Fatalf("lane offered at %s, lanes start on full hours only", o.Start.Format("15:04"))
		}
	}
	// Saturday 11–24, 60 min: 11:00 … 23:00 = 13 starts.
	if len(opts) != 13 {
		t.Fatalf("want 13 starts, got %v", starts(opts))
	}
}

// UC: minigolf by group size in 15-minute slots.
func TestMinigolfQuarterHours(t *testing.T) {
	e := newEngine(t)
	opts, _ := e.Options(q("minigolf", 4, 45), nil)
	got := starts(opts)
	if got[0] != "11:00" || got[1] != "11:15" || got[2] != "11:30" {
		t.Fatalf("want quarter-hour starts, got %v", got[:3])
	}
	// last start so that 45 min ends by 24:00
	if last := got[len(got)-1]; last != "23:15" {
		t.Fatalf("last start %s, want 23:15", last)
	}
}

// UC: book a party package (table + several lanes, several hours) in one booking.
// The real case: 9 kids, 16–18, needs 1 table and 2 lanes for 2 hours each.
func TestKidsPartyOneBookingTableAndTwoLanes(t *testing.T) {
	e := newEngine(t)
	opt, err := e.Check(q("kids-party", 9, 120), at(sat, 16, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tables, lanes int
	for _, a := range opt.Allocations {
		if !a.Start.Equal(at(sat, 16, 0)) || !a.End.Equal(at(sat, 18, 0)) {
			t.Errorf("allocation %s %s–%s, want 16–18 on the same resource", a.ResourceID, a.Start.Format("15:04"), a.End.Format("15:04"))
		}
		r, _ := e.Resource(a.ResourceID)
		switch r.TypeID {
		case "table":
			tables++
		case "lane":
			lanes++
		}
	}
	if tables != 1 || lanes != 2 {
		t.Fatalf("want 1 table + 2 lanes, got %d tables, %d lanes", tables, lanes)
	}
	if opt.Price != 9*1250*2 || opt.Deposit != 5000 {
		t.Fatalf("price %d deposit %d", opt.Price, opt.Deposit)
	}
}

// UC: availability includes staff bookings and blocks. With only two lanes,
// the Christmas party on lane 2 17–18 makes "2 lanes 16–18" impossible.
func TestBlockRemovesSlot(t *testing.T) {
	e := newEngine(t, keepLanes("lane-1", "lane-2"))
	occ := []engine.Allocation{block("lane-2", at(sat, 17, 0), at(sat, 18, 0))}
	if _, err := e.Check(q("kids-party", 9, 120), at(sat, 16, 0), occ); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	opts, _ := e.Options(q("kids-party", 9, 120), occ)
	for _, o := range opts {
		if s := o.Start.Format("15:04"); s == "16:00" || s == "17:00" {
			t.Fatalf("%s must not be offered", s)
		}
	}
	// One hour 16–17 still works.
	if _, err := e.Check(q("kids-party", 9, 60), at(sat, 16, 0), occ); err != nil {
		t.Fatalf("16–17 should be bookable: %v", err)
	}
}

// UC: suggest alternatives when the wish is not available.
func TestSuggestNearestAlternatives(t *testing.T) {
	e := newEngine(t, keepLanes("lane-1", "lane-2"))
	occ := []engine.Allocation{block("lane-2", at(sat, 17, 0), at(sat, 18, 0))}
	alts, err := e.Suggest(q("kids-party", 9, 120), at(sat, 16, 0), occ, 3)
	if err != nil {
		t.Fatal(err)
	}
	got := starts(alts)
	// 16:00 and 17:00 are blocked; nearest are 15:00, then 18:00 and 14:00 (equal distance, later first by grid order is not required).
	if len(got) != 3 || got[0] != "15:00" {
		t.Fatalf("got %v", got)
	}
	for _, s := range got[1:] {
		if s != "18:00" && s != "14:00" {
			t.Fatalf("unexpected alternative %s in %v", s, got)
		}
	}
}

func TestSuggestOtherDaysWhenDayFull(t *testing.T) {
	e := newEngine(t)
	var occ []engine.Allocation
	for _, r := range e.Venue().Resources {
		if r.TypeID == "table" {
			occ = append(occ, block(r.ID, at(sat, 0, 0), at(sat, 23, 59).Add(2*time.Hour)))
		}
	}
	alts, _ := e.Suggest(q("kids-party", 9, 120), at(sat, 16, 0), occ, 2)
	if len(alts) != 2 {
		t.Fatalf("want 2 alternatives, got %v", alts)
	}
	for _, a := range alts {
		d := a.Start.Format("2006-01-02")
		if d == sat {
			t.Fatalf("day is full, got same-day alternative")
		}
		if a.Start.Format("15:04") != "16:00" {
			t.Fatalf("same time on another day expected first, got %s", a.Start)
		}
	}
}

// Pool capacity: minigolf course holds 40 persons at once.
func TestPoolCapacity(t *testing.T) {
	e := newEngine(t)
	occ := []engine.Allocation{{ResourceID: "minigolf", Start: at(sat, 16, 0), End: at(sat, 16, 45), Units: 30}}
	if _, err := e.Check(q("minigolf", 12, 45), at(sat, 16, 30), occ); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatal("30 + 12 > 40 must be rejected")
	}
	if _, err := e.Check(q("minigolf", 10, 45), at(sat, 16, 30), occ); err != nil {
		t.Fatalf("30 + 10 = 40 should fit: %v", err)
	}
	if _, err := e.Check(q("minigolf", 12, 45), at(sat, 16, 45), occ); err != nil {
		t.Fatalf("after the group leaves there is room: %v", err)
	}
}

// Pool peak is the concurrent maximum, not the sum of everyone overlapping.
func TestPoolPeakIsConcurrent(t *testing.T) {
	e := newEngine(t)
	occ := []engine.Allocation{
		{ResourceID: "minigolf", Start: at(sat, 16, 0), End: at(sat, 16, 30), Units: 30},
		{ResourceID: "minigolf", Start: at(sat, 16, 30), End: at(sat, 17, 15), Units: 30},
	}
	// 16:00–16:45 overlaps both, but never more than 30 at once → 10 fit.
	if _, err := e.Check(q("minigolf", 10, 45), at(sat, 16, 0), occ); err != nil {
		t.Fatalf("peak is 30, 10 should fit: %v", err)
	}
	if _, err := e.Check(q("minigolf", 11, 45), at(sat, 16, 0), occ); err == nil {
		t.Fatal("peak 30 + 11 > 40")
	}
}

// Partial overlap on a lane blocks every hour it touches.
func TestPartialOverlapBlocksLane(t *testing.T) {
	e := newEngine(t, keepLanes("lane-1"))
	occ := []engine.Allocation{block("lane-1", at(sat, 16, 30), at(sat, 17, 30))}
	for _, hh := range []int{16, 17} {
		if _, err := e.Check(q("bowling", 4, 60), at(sat, hh, 0), occ); err == nil {
			t.Errorf("%d:00 overlaps 16:30–17:30", hh)
		}
	}
	if _, err := e.Check(q("bowling", 4, 60), at(sat, 18, 0), occ); err != nil {
		t.Errorf("18:00 is free: %v", err)
	}
}

// Multi-part package: lanes first hour, minigolf after, laser at the end.
func TestPackageSequencing(t *testing.T) {
	e := newEngine(t)
	opt, err := e.Check(q("olympic-party", 8, 180), at(sat, 15, 0), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"table":    {"15:00", "18:00"},
		"lane":     {"15:00", "16:00"},
		"minigolf": {"16:00", "16:45"},
		"laser":    {"16:45", "17:00"},
	}
	for _, a := range opt.Allocations {
		r, _ := e.Resource(a.ResourceID)
		w := want[r.TypeID]
		if a.Start.Format("15:04") != w[0] || a.End.Format("15:04") != w[1] {
			t.Errorf("%s: %s–%s, want %s–%s", a.ResourceID, a.Start.Format("15:04"), a.End.Format("15:04"), w[0], w[1])
		}
	}
	if !opt.End.Equal(at(sat, 18, 0)) {
		t.Errorf("booking end %s", opt.End)
	}
	if opt.Price != 8*3190 {
		t.Errorf("price %d", opt.Price)
	}
}

// Package start must also satisfy the grids of later parts (lane at full hour).
func TestPackageOnlyOnFullHours(t *testing.T) {
	e := newEngine(t)
	opts, _ := e.Options(q("olympic-trio", 4, 120), nil)
	for _, o := range opts {
		if o.Start.Minute() != 0 {
			t.Fatalf("olympic-trio offered at %s", o.Start.Format("15:04"))
		}
	}
}

func TestClosingTimeRespected(t *testing.T) {
	e := newEngine(t)
	opts, _ := e.Options(q("bowling", 4, 120), nil)
	if last := starts(opts)[len(opts)-1]; last != "22:00" {
		t.Fatalf("2h on Saturday (closes 24:00): last start %s, want 22:00", last)
	}
	// Sunday closes at 22.
	qq := q("bowling", 4, 120)
	qq.Date = "2026-12-06"
	opts, _ = e.Options(qq, nil)
	if last := starts(opts)[len(opts)-1]; last != "20:00" {
		t.Fatalf("Sunday last start %s, want 20:00", last)
	}
}

func TestExceptionClosedDay(t *testing.T) {
	e := newEngine(t)
	qq := q("bowling", 4, 60)
	qq.Date = "2026-12-24"
	qq.Now = at("2026-12-20", 9, 0)
	opts, err := e.Options(qq, nil)
	if err != nil || len(opts) != 0 {
		t.Fatalf("closed on 24 Dec, got %v %v", starts(opts), err)
	}
}

func TestLeadTimeAndPastOnlineOnly(t *testing.T) {
	e := newEngine(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].LeadTime = 120
		}
	})
	qq := q("bowling", 4, 60)
	qq.Now = at(sat, 14, 30)
	opts, _ := e.Options(qq, nil)
	if first := starts(opts)[0]; first != "17:00" {
		t.Fatalf("lead 2h from 14:30 → first 17:00, got %s", first)
	}
	qq.Channel = engine.Staff
	opts, _ = e.Options(qq, nil)
	if first := starts(opts)[0]; first != "14:00" {
		t.Fatalf("staff ignores lead time but not the past: the running 14:00 slot first, got %s", first)
	}
}

// Staff can't book in the past either, except the slot that is running now
// (a walk-in): lanes start on the hour, minigolf every 15 minutes.
func TestStaffNotInThePast(t *testing.T) {
	e := newEngine(t)
	for _, c := range []struct {
		offer    string
		dur      int
		nowH     int
		nowM     int
		startH   int
		startM   int
		bookable bool
	}{
		{"bowling", 60, 14, 30, 14, 0, true},   // running slot
		{"bowling", 60, 14, 30, 13, 0, false},  // an hour ago
		{"bowling", 60, 14, 59, 14, 0, true},   // still running
		{"bowling", 60, 15, 0, 14, 0, false},   // over
		{"bowling", 60, 15, 0, 15, 0, true},    // now
		{"bowling", 60, 15, 0, 16, 0, true},    // ahead
		{"minigolf", 45, 14, 20, 14, 15, true}, // running 15-min slot
		{"minigolf", 45, 14, 20, 14, 0, false},
	} {
		qq := q(c.offer, 2, engine.Minutes(c.dur))
		qq.Channel = engine.Staff
		qq.Now = at(sat, c.nowH, c.nowM)
		_, err := e.Check(qq, at(sat, c.startH, c.startM), nil)
		if (err == nil) != c.bookable {
			t.Errorf("%s at %02d:%02d, start %02d:%02d: bookable %v, got %v", c.offer, c.nowH, c.nowM, c.startH, c.startM, c.bookable, err)
		}
	}
	// without a clock (re-checking a stored booking) nothing is in the past
	qq := q("bowling", 2, 60)
	qq.Channel = engine.Staff
	if _, err := e.Check(qq, at(sat, 11, 0), nil); err != nil {
		t.Errorf("no clock: %v", err)
	}
}

func TestOnlineBlackout(t *testing.T) {
	e := newEngine(t, func(v *engine.Venue) {
		v.OnlineBlackouts = map[time.Weekday][]engine.Window{time.Saturday: {{From: 18 * 60, To: 20 * 60}}}
	})
	if _, err := e.Check(q("bowling", 4, 60), at(sat, 18, 0), nil); err == nil {
		t.Fatal("18:00 is blacked out online")
	}
	qq := q("bowling", 4, 60)
	qq.Channel = engine.Staff
	if _, err := e.Check(qq, at(sat, 18, 0), nil); err != nil {
		t.Fatalf("staff may book in blackout: %v", err)
	}
}

func TestLaneCountScalesWithGuests(t *testing.T) {
	e := newEngine(t)
	for guests, want := range map[int]int{1: 1, 6: 1, 7: 2, 12: 2, 13: 3, 36: 6} {
		opt, err := e.Check(q("bowling", guests, 60), at(sat, 12, 0), nil)
		if err != nil {
			t.Fatalf("%d guests: %v", guests, err)
		}
		if len(opt.Allocations) != want {
			t.Errorf("%d guests: %d lanes, want %d", guests, len(opt.Allocations), want)
		}
	}
}

func TestPrefersLowestLanesAndNoDoubleUse(t *testing.T) {
	e := newEngine(t)
	occ := []engine.Allocation{block("lane-1", at(sat, 12, 0), at(sat, 13, 0))}
	opt, err := e.Check(q("bowling", 12, 60), at(sat, 12, 0), occ)
	if err != nil {
		t.Fatal(err)
	}
	if opt.Allocations[0].ResourceID != "lane-2" || opt.Allocations[1].ResourceID != "lane-3" {
		t.Fatalf("got %+v", opt.Allocations)
	}
}

func TestInvalidQueries(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name string
		q    engine.Query
		want error
	}{
		{"unknown offer", q("nope", 4, 60), engine.ErrUnknownOffer},
		{"too many guests", q("kids-party", 25, 60), engine.ErrGuests},
		{"too few guests", q("kids-party", 2, 60), engine.ErrGuests},
		{"duration not offered", q("bowling", 4, 90), engine.ErrDuration},
		{"bad date", func() engine.Query { x := q("bowling", 4, 60); x.Date = "05.12.2026"; return x }(), engine.ErrDate},
	}
	for _, c := range cases {
		if _, err := e.Options(c.q, nil); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestCheckRejectsOffGridStart(t *testing.T) {
	e := newEngine(t)
	if _, err := e.Check(q("bowling", 4, 60), at(sat, 16, 15), nil); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatalf("16:15 is not a lane start, got %v", err)
	}
}

func TestValidateConfig(t *testing.T) {
	bad := []func(*engine.Venue){
		func(v *engine.Venue) { v.TimeZone = "Mars/Base" },
		func(v *engine.Venue) { v.Resources = append(v.Resources, engine.Resource{ID: "x", TypeID: "nope"}) },
		func(v *engine.Venue) { v.Offers[0].Durations = []engine.Minutes{90} }, // lanes sold per hour
		func(v *engine.Venue) { v.Offers[0].MinGuests = 0 },
		func(v *engine.Venue) { v.Offers[0].Requirements[0].TypeID = "nope" },
		func(v *engine.Venue) { v.ResourceTypes[0].Rule.StartEvery = 0 },
	}
	for i, m := range bad {
		v := fixture.Schwarzlicht()
		m(&v)
		if _, err := engine.New(v); err == nil {
			t.Errorf("case %d: expected validation error", i)
		}
	}
}

// DST: last Sunday of March in Berlin skips 02:00–03:00; engine must not panic
// and starts stay on local full hours.
func TestDaylightSavingDay(t *testing.T) {
	e := newEngine(t)
	qq := q("bowling", 4, 60)
	qq.Date = "2027-03-28"
	opts, err := e.Options(qq, nil)
	if err != nil || len(opts) == 0 {
		t.Fatal(err)
	}
	for _, o := range opts {
		if o.Start.Minute() != 0 {
			t.Fatalf("off-grid start on DST day: %s", o.Start)
		}
	}
}

// Every option Options returns must be bookable through Check — including
// both DST change days and starts after midnight in late-night windows.
func TestOptionsRoundTripThroughCheck(t *testing.T) {
	lateNight := func(v *engine.Venue) {
		v.Hours[time.Saturday] = []engine.Window{{From: 11 * 60, To: 26 * 60}}
	}
	e := newEngine(t, lateNight)
	for _, date := range []string{"2026-03-28", "2026-03-29", "2026-10-24", "2026-10-25", sat} {
		for _, offer := range []string{"bowling", "kids-party", "minigolf", "olympic-party"} {
			o, _ := e.Offer(offer)
			qq := engine.Query{OfferID: offer, Guests: o.MinGuests, Date: date, Duration: o.Durations[0], Channel: engine.Online, Now: at("2026-01-01", 0, 0)}
			opts, err := e.Options(qq, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(opts) == 0 {
				t.Fatalf("%s %s: no options", date, offer)
			}
			for _, op := range opts {
				if _, err := e.Check(qq, op.Start, nil); err != nil {
					t.Fatalf("%s %s: Options offered %s but Check says %v", date, offer, op.Start, err)
				}
			}
		}
	}
	// Saturday open until 02:00: 01:00 Sunday is a valid start for Saturday's date.
	if _, err := e.Check(q("bowling", 4, 60), at("2026-12-06", 1, 0), nil); err != nil {
		t.Fatalf("01:00 after a late Saturday: %v", err)
	}
}

// A package whose last part ends early must still fit the whole booking
// duration into opening hours.
func TestCheckRespectsWholeBookingDuration(t *testing.T) {
	e := newEngine(t)
	// olympic-trio lasts 120 min, Saturday closes 24:00 → 22:00 is the last start.
	if _, err := e.Check(q("olympic-trio", 4, 120), at(sat, 23, 0), nil); err == nil {
		t.Fatal("23:00 + 2h runs past closing")
	}
	if _, err := e.Check(q("olympic-trio", 4, 120), at(sat, 22, 0), nil); err != nil {
		t.Fatalf("22:00 fits: %v", err)
	}
}

func TestCheckRejectsSecondsAndOtherDays(t *testing.T) {
	e := newEngine(t)
	if _, err := e.Check(q("bowling", 4, 60), at(sat, 16, 0).Add(time.Second), nil); err == nil {
		t.Fatal("start with seconds accepted")
	}
	if _, err := e.Check(q("bowling", 4, 60), at("2026-12-07", 16, 0), nil); err == nil {
		t.Fatal("start two days later accepted")
	}
	// UTC input for a valid local start works.
	if _, err := e.Check(q("bowling", 4, 60), at(sat, 16, 0).UTC(), nil); err != nil {
		t.Fatalf("UTC start: %v", err)
	}
}

func TestValidateCatchesUnbookableConfigs(t *testing.T) {
	bad := map[string]func(*engine.Venue){
		"duplicate resource":  func(v *engine.Venue) { v.Resources = append(v.Resources, v.Resources[0]) },
		"window off grid":     func(v *engine.Venue) { v.Hours[time.Monday] = []engine.Window{{From: 11*60 + 2, To: 20 * 60}} },
		"inverted window":     func(v *engine.Venue) { v.Hours[time.Monday] = []engine.Window{{From: 20 * 60, To: 11 * 60}} },
		"zero duration":       func(v *engine.Venue) { v.Offers[0].Durations = []engine.Minutes{0} },
		"negative offset":     func(v *engine.Venue) { v.Offers[2].Requirements[1].Offset = -15 },
		"offsets never align": func(v *engine.Venue) { v.Offers[1].Requirements[1].Offset = 30 },
		"pool too small":      func(v *engine.Venue) { v.Offers[5].MaxGuests = 50 },
		"too few lanes":       func(v *engine.Venue) { v.Offers[0].MaxGuests = 40 },
		"duplicate offer":     func(v *engine.Venue) { v.Offers = append(v.Offers, v.Offers[0]) },
		"bad exception date":  func(v *engine.Venue) { v.Exceptions["24.12."] = nil },
	}
	for name, m := range bad {
		v := fixture.Schwarzlicht()
		m(&v)
		if _, err := engine.New(v); err == nil {
			t.Errorf("%s: expected validation error", name)
		}
	}
}

// Validation errors carry a stable code (translated in the admin UI) and
// every code has an English and German text.
func TestConfigErrorsAreCodedAndTranslated(t *testing.T) {
	v := fixture.Schwarzlicht()
	keepLanes("lane-1", "lane-2", "lane-3", "lane-4", "lane-5", "lane-6")(&v)
	v.Resources = v.Resources[1:] // drop lane-1: bowling allows 36 guests = 6 lanes
	_, err := engine.New(v)
	var ce *engine.ConfigError
	if !errors.As(err, &ce) || ce.Code != "too_few_resources" || ce.Args["needed"] != 6 || ce.Args["have"] != 5 {
		t.Fatalf("got %#v", err)
	}
	for _, lang := range []string{"en", "de"} {
		b, err := os.ReadFile("../../apps/admin/src/i18n/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var msgs map[string]string
		if err := json.Unmarshal(b, &msgs); err != nil {
			t.Fatal(err)
		}
		for _, c := range engine.ConfigErrorCodes {
			if msgs["cfg_"+c] == "" {
				t.Errorf("%s.json: missing cfg_%s", lang, c)
			}
		}
	}
}

func TestTimeFormatOptions(t *testing.T) {
	for _, f := range []string{"", "24h", "12h"} {
		v := fixture.Schwarzlicht()
		v.TimeFormat = f
		if _, err := engine.New(v); err != nil {
			t.Errorf("%q: %v", f, err)
		}
	}
}

func newVenueWithPartyOffer() engine.Venue {
	v := fixture.Schwarzlicht()
	o := partyOffer()
	o.ID = "kids-party-2"
	o.Requirements = []engine.Requirement{{TypeID: "table", Count: engine.Quantity{Fixed: 1}}}
	o.Durations = []engine.Minutes{60, 120}
	o.MinGuests, o.MaxGuests = 4, 12
	v.Offers = append(v.Offers, o)
	return v
}
