// Package engine is the pure, deterministic availability engine. It has no I/O:
// callers pass the venue configuration and the current occupancy, and get back
// bookable options with concrete resource allocations.
package engine

import (
	"fmt"
	"time"
)

// Minutes is a duration or a time of day in whole minutes.
type Minutes int

// Window is a time-of-day range in minutes since midnight. End may exceed
// 24*60 for venues that are open past midnight.
type Window struct {
	From Minutes `json:"from"`
	To   Minutes `json:"to"`
}

// SlotRule says when a resource type may start and in which units it is sold.
type SlotRule struct {
	// StartEvery: allowed start times are multiples of this many minutes after
	// midnight (60 = full hours only, 15 = quarter hours).
	StartEvery Minutes `json:"startEvery"`
	// Unit: durations must be multiples of this.
	Unit Minutes `json:"unit"`
}

// ResourceType is a kind of bookable thing, e.g. bowling lane, party table,
// minigolf course.
type ResourceType struct {
	ID   string   `json:"id"`
	Name I18n     `json:"name"`
	Rule SlotRule `json:"rule"`
	// Pool types (minigolf, laser) are shared by several groups at once and
	// sold per person up to a resource's capacity. Non-pool resources are
	// exclusive: one booking at a time.
	Pool bool `json:"pool"`
}

// Resource is a concrete unit (Lane 3) or a capacity pool (Minigolf course).
type Resource struct {
	ID     string `json:"id"`
	TypeID string `json:"typeId"`
	Name   string `json:"name"`
	// Capacity in persons for pool resources; ignored (1) for exclusive ones.
	Capacity int `json:"capacity"`
	// Sort decides allocation preference (lower first).
	Sort int `json:"sort"`
}

// Quantity says how many resources a requirement needs.
type Quantity struct {
	// Fixed number of resources (used when PerGuests is 0).
	Fixed int `json:"fixed,omitempty"`
	// PerGuests: one resource per this many guests, rounded up (6 = one lane
	// per 6 guests).
	PerGuests int `json:"perGuests,omitempty"`
	// Max caps the derived number (0 = no cap).
	Max int `json:"max,omitempty"`
}

// Resolve returns the number of resources needed for a party size.
func (q Quantity) Resolve(guests int) int {
	n := q.Fixed
	if q.PerGuests > 0 {
		n = (guests + q.PerGuests - 1) / q.PerGuests
	}
	if n < 1 {
		n = 1
	}
	if q.Max > 0 && n > q.Max {
		n = q.Max
	}
	return n
}

// Requirement is one resource need of an offer.
type Requirement struct {
	TypeID string `json:"typeId"`
	// Count applies to exclusive types. Pool types always take one resource
	// and consume `guests` of its capacity.
	Count Quantity `json:"count"`
	// Offset from the booking start (e.g. minigolf one hour after bowling).
	Offset Minutes `json:"offset,omitempty"`
	// Duration of this requirement; 0 means the booking's duration.
	Duration Minutes `json:"duration,omitempty"`
}

// Offer is what a guest books: a package of resource requirements.
type Offer struct {
	ID           string        `json:"id"`
	Name         I18n          `json:"name"`
	Description  I18n          `json:"description,omitempty"`
	Requirements []Requirement `json:"requirements"`
	// Durations the guest may choose, in minutes (e.g. 60, 120).
	Durations []Minutes `json:"durations"`
	MinGuests int       `json:"minGuests"`
	MaxGuests int       `json:"maxGuests"`
	// LeadTime: earliest online start relative to now.
	LeadTime Minutes `json:"leadTime,omitempty"`
	Price    Price   `json:"price"`
	// RequestOnly: online bookings need staff confirmation.
	RequestOnly bool `json:"requestOnly,omitempty"`
}

// Price of an offer. Amounts in euro cents.
type Price struct {
	PerPerson  int64 `json:"perPerson"`
	PerBooking int64 `json:"perBooking"`
	// PerHour multiplies PerPerson and PerBooking by the booked hours.
	PerHour bool `json:"perHour,omitempty"`
	// Deposit charged online at booking (goes to the venue's Mollie account).
	Deposit int64 `json:"deposit,omitempty"`
}

// Total returns the price for a party size and duration.
func (p Price) Total(guests int, d Minutes) int64 {
	t := p.PerPerson*int64(guests) + p.PerBooking
	if p.PerHour {
		t = t * int64(d) / 60
	}
	return t
}

// I18n maps a language code ("en", "de") to text.
type I18n map[string]string

// Get returns the text in lang, falling back to English, then any.
func (t I18n) Get(lang string) string {
	if s, ok := t[lang]; ok && s != "" {
		return s
	}
	if s, ok := t["en"]; ok {
		return s
	}
	for _, s := range t {
		return s
	}
	return ""
}

// Venue is a tenant's full configuration.
type Venue struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	TimeZone      string         `json:"timeZone"`
	DefaultLang   string         `json:"defaultLang"`
	ResourceTypes []ResourceType `json:"resourceTypes"`
	Resources     []Resource     `json:"resources"`
	Offers        []Offer        `json:"offers"`
	// Hours per weekday (time.Sunday = 0).
	Hours map[time.Weekday][]Window `json:"hours"`
	// Exceptions override Hours for a date ("2026-12-24"); empty = closed.
	Exceptions map[string][]Window `json:"exceptions,omitempty"`
	// OnlineBlackouts: windows per weekday in which online bookings may not
	// start (staff can still book).
	OnlineBlackouts map[time.Weekday][]Window `json:"onlineBlackouts,omitempty"`
}

// Allocation is a booking's (or block's) claim on a resource.
type Allocation struct {
	ResourceID string    `json:"resourceId"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	// Units: persons for pool resources; for exclusive resources any value
	// > 0 occupies the whole resource.
	Units int `json:"units"`
}

// Overlaps reports whether a and the range [s, e) intersect.
func (a Allocation) Overlaps(s, e time.Time) bool {
	return a.Start.Before(e) && s.Before(a.End)
}

// Validate checks a venue configuration for mistakes an admin can make.
func (v *Venue) Validate() error {
	if _, err := time.LoadLocation(v.TimeZone); err != nil {
		return fmt.Errorf("venue %s: time zone: %w", v.ID, err)
	}
	types := map[string]ResourceType{}
	for _, t := range v.ResourceTypes {
		if t.Rule.StartEvery <= 0 || t.Rule.Unit <= 0 {
			return fmt.Errorf("resource type %s: startEvery and unit must be > 0", t.ID)
		}
		types[t.ID] = t
	}
	counts := map[string]int{}
	for _, r := range v.Resources {
		t, ok := types[r.TypeID]
		if !ok {
			return fmt.Errorf("resource %s: unknown type %s", r.ID, r.TypeID)
		}
		if t.Pool && r.Capacity <= 0 {
			return fmt.Errorf("resource %s: pool capacity must be > 0", r.ID)
		}
		counts[r.TypeID]++
	}
	for _, o := range v.Offers {
		if len(o.Durations) == 0 {
			return fmt.Errorf("offer %s: no durations", o.ID)
		}
		if o.MinGuests < 1 || o.MaxGuests < o.MinGuests {
			return fmt.Errorf("offer %s: invalid guest range %d–%d", o.ID, o.MinGuests, o.MaxGuests)
		}
		if len(o.Requirements) == 0 {
			return fmt.Errorf("offer %s: no requirements", o.ID)
		}
		for _, rq := range o.Requirements {
			t, ok := types[rq.TypeID]
			if !ok {
				return fmt.Errorf("offer %s: unknown resource type %s", o.ID, rq.TypeID)
			}
			if counts[rq.TypeID] == 0 {
				return fmt.Errorf("offer %s: no resources of type %s", o.ID, rq.TypeID)
			}
			if rq.Offset%t.Rule.StartEvery != 0 && rq.Offset != 0 {
				// An offset that breaks the type's start grid would make the
				// offer unbookable at every start time.
				if !anyAlignedStart(rq.Offset, t.Rule.StartEvery) {
					return fmt.Errorf("offer %s: offset %d never aligns with %s start grid", o.ID, rq.Offset, t.ID)
				}
			}
			for _, d := range o.Durations {
				rd := rq.Duration
				if rd == 0 {
					rd = d
				}
				if rd%t.Rule.Unit != 0 {
					return fmt.Errorf("offer %s: duration %d is not a multiple of %s unit %d", o.ID, rd, t.ID, t.Rule.Unit)
				}
			}
		}
	}
	return nil
}

// anyAlignedStart: some booking start s with s%5==0 satisfies (s+off)%every==0.
func anyAlignedStart(off, every Minutes) bool {
	for s := Minutes(0); s < every*12; s += 5 {
		if (s+off)%every == 0 {
			return true
		}
	}
	return false
}
