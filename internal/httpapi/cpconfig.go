package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Areas and tables in the CentralPlanner-shaped API (admin keys). An area
// is an offer; a new area also gets its own kind of resource (its tables,
// booked by seats), so tables can be added to it. A table is a resource of
// the kind its area books. Changes go through the venue's configuration
// like the admin's settings, so the same checks apply (a table with future
// bookings can't be deleted, durations must fit the slot grid …).

// cpColors: CentralPlanner's area colours.
var cpColors = map[string]string{"purple": "#7c3aed", "yellow": "#eab308", "red": "#dc2626", "blue": "#2563eb", "lightgreen": "#4ade80",
	"brown": "#92400e", "green": "#16a34a", "lightblue": "#38bdf8", "silver": "#9ca3af", "orange": "#ea580c"}

// cpConfigMu: one configuration change at a time through this API, so two
// calls don't overwrite each other's change.
var cpConfigMu sync.Mutex

// cpChangeVenue reads the venue, lets change edit a copy and stores it.
func (a *API) cpChangeVenue(w http.ResponseWriter, r *http.Request, change func(v *engine.Venue) bool) (engine.Venue, bool) {
	cpConfigMu.Lock()
	defer cpConfigMu.Unlock()
	cur, err := a.svc.Store.GetVenue(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return cur, false
	}
	var v engine.Venue // a deep copy: the stored venue may be shared
	raw, _ := json.Marshal(cur)
	if err := json.Unmarshal(raw, &v); err != nil {
		cpFail(w, err)
		return v, false
	}
	if !change(&v) {
		return v, false
	}
	cpFitSeats(cur, &v)
	if _, err := a.svc.UpdateVenue(r.Context(), v, false); errors.Is(err, booking.ErrConfigConflict) {
		cpErr(w, 422, "unprocessable-entity", "this would remove tables that still have future bookings: cancel or move them first")
		return v, false
	} else if err != nil {
		cpFail(w, err)
		return v, false
	}
	return v, true
}

type cpAreaIn struct {
	Name            *string `json:"name"`
	Position        *int    `json:"position"`
	DefaultDuration *int    `json:"default_duration"`
	MaxSlots        *int    `json:"max_slots"`
	Color           *string `json:"color"`
	OnlineStatus    *bool   `json:"online_status"`
}

// check: CentralPlanner's validation, as field errors.
func (in cpAreaIn) check(create bool) map[string]string {
	bad := map[string]string{}
	if create && (in.Name == nil || strings.TrimSpace(*in.Name) == "") || in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		bad["name"] = "has to be filled"
	} else if in.Name != nil && len([]rune(strings.TrimSpace(*in.Name))) > 60 {
		bad["name"] = "size cannot be greater than 60"
	}
	if d := in.DefaultDuration; d != nil && (*d < 15 || *d%15 != 0 || *d > 24*60) {
		bad["default_duration"] = "must be a multiple of 15 minutes"
	}
	if m := in.MaxSlots; m != nil && *m < 1 {
		bad["max_slots"] = "must be greater than 0"
	}
	if c := in.Color; c != nil && *c != "" && cpColors[*c] == "" {
		bad["color"] = "is not included in the list"
	}
	return bad
}

// cpMove puts element i at the 1-based position.
func cpMove[T any](s []T, i, pos int) []T {
	pos = min(max(pos-1, 0), len(s)-1)
	x := s[i]
	s = slices.Delete(s, i, i+1)
	return slices.Insert(s, pos, x)
}

func cpTakenID(v *engine.Venue) func(string) bool {
	return func(id string) bool {
		for _, o := range v.Offers {
			if o.ID == id {
				return true
			}
		}
		for _, t := range v.ResourceTypes {
			if t.ID == id {
				return true
			}
		}
		for _, res := range v.Resources {
			if res.ID == id {
				return true
			}
		}
		return false
	}
}

// cpName sets an offer's or type's name in the venue's language, and in
// the others where they said the same.
func cpName(n engine.I18n, lang, name string) engine.I18n {
	old := n.Get(lang)
	out := engine.I18n{}
	for k, x := range n {
		out[k] = x
	}
	for _, l := range engine.AllLangs {
		if out[l] == "" || out[l] == old {
			out[l] = name
		}
	}
	return out
}

func (a *API) cpCreateArea(w http.ResponseWriter, r *http.Request) {
	var in cpAreaIn
	if !cpBody(w, r, "area", &in) {
		return
	}
	if bad := in.check(true); len(bad) > 0 {
		cpFields(w, bad)
		return
	}
	name := strings.TrimSpace(*in.Name)
	var id string
	v, ok := a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		id = booking.Slug(name, "area", cpTakenID(v))
		typ := engine.ResourceType{ID: id, Name: cpName(nil, v.DefaultLang, name), Rule: engine.SlotRule{StartEvery: 15, Unit: 15}}
		if in.Color != nil {
			typ.Color = cpColors[*in.Color]
		}
		dur := 120
		if in.DefaultDuration != nil {
			dur = *in.DefaultDuration
		}
		maxG := 50
		if in.MaxSlots != nil {
			maxG = *in.MaxSlots
		}
		o := engine.Offer{ID: id, Name: cpName(nil, v.DefaultLang, name), Durations: []engine.Minutes{engine.Minutes(dur)},
			Requirements: []engine.Requirement{{TypeID: id, Count: engine.Quantity{BySeats: true}}}, MinGuests: 1, MaxGuests: maxG}
		if in.OnlineStatus != nil && !*in.OnlineStatus {
			o.OnlineOff = &engine.OnlineOff{}
		}
		v.ResourceTypes = append(v.ResourceTypes, typ)
		v.Offers = append(v.Offers, o)
		if in.Position != nil {
			v.Offers = cpMove(v.Offers, len(v.Offers)-1, *in.Position)
		}
		return true
	})
	if ok {
		a.cpAreaOut(w, v, id, 201)
	}
}

func (a *API) cpAreaOut(w http.ResponseWriter, v engine.Venue, id string, status int) {
	for i, o := range v.Offers {
		if o.ID == id {
			writeJSON(w, status, a.cpAreaJSON(v, o, i, true))
			return
		}
	}
	cpFail(w, store.ErrNotFound)
}

func (a *API) cpUpdateArea(w http.ResponseWriter, r *http.Request) {
	var in cpAreaIn
	if !cpBody(w, r, "area", &in) {
		return
	}
	if bad := in.check(false); len(bad) > 0 {
		cpFields(w, bad)
		return
	}
	id := r.PathValue("id")
	found := false
	v, ok := a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		i := slices.IndexFunc(v.Offers, func(o engine.Offer) bool { return o.ID == id })
		if i < 0 {
			return false
		}
		found = true
		o := &v.Offers[i]
		if in.Name != nil {
			before := o.Name.Get(v.DefaultLang)
			o.Name = cpName(o.Name, v.DefaultLang, strings.TrimSpace(*in.Name))
			// its own kind of table (named like the area) is renamed with it
			for t := range v.ResourceTypes {
				if len(o.Requirements) > 0 && v.ResourceTypes[t].ID == o.Requirements[0].TypeID && v.ResourceTypes[t].Name.Get(v.DefaultLang) == before {
					v.ResourceTypes[t].Name = cpName(v.ResourceTypes[t].Name, v.DefaultLang, strings.TrimSpace(*in.Name))
				}
			}
		}
		if d := in.DefaultDuration; d != nil {
			ds := []engine.Minutes{engine.Minutes(*d)}
			for _, x := range o.Durations {
				if x != engine.Minutes(*d) {
					ds = append(ds, x)
				}
			}
			o.Durations = ds
		}
		if in.MaxSlots != nil {
			o.MaxGuests = *in.MaxSlots
			o.MinGuests = min(o.MinGuests, o.MaxGuests)
		}
		if in.OnlineStatus != nil {
			if *in.OnlineStatus {
				o.OnlineOff = nil
			} else if o.OnlineOff == nil {
				o.OnlineOff = &engine.OnlineOff{}
			}
		}
		if in.Color != nil && len(o.Requirements) > 0 {
			for t := range v.ResourceTypes {
				if v.ResourceTypes[t].ID == o.Requirements[0].TypeID {
					v.ResourceTypes[t].Color = cpColors[*in.Color]
				}
			}
		}
		if in.Position != nil {
			v.Offers = cpMove(v.Offers, i, *in.Position)
		}
		return true
	})
	if !found {
		cpFail(w, store.ErrNotFound)
		return
	}
	if ok {
		a.cpAreaOut(w, v, id, 200)
	}
}

// cpFutureBookings: whether active bookings of the offer haven't ended.
func (a *API) cpFutureBookings(r *http.Request, offerID string) (bool, error) {
	now := a.svc.Now()
	bs, err := a.svc.Store.Bookings(r.Context(), cpVenue(r), now.Add(-24*time.Hour), now.AddDate(2, 0, 0))
	if err != nil {
		return false, err
	}
	for _, b := range bs {
		if b.OfferID == offerID && b.End.After(now) && booking.Active(b, now) {
			return true, nil
		}
	}
	return false, nil
}

// cpDeleteArea removes the offer, and the kind of resource it brought along
// (with its tables) when no other offer books it.
func (a *API) cpDeleteArea(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	gone, ok := e.Offer(id)
	if !ok {
		cpFail(w, store.ErrNotFound)
		return
	}
	if busy, err := a.cpFutureBookings(r, id); err != nil {
		cpFail(w, err)
		return
	} else if busy {
		cpErr(w, 422, "unprocessable-entity", "this area has bookings that haven't ended yet: cancel them first")
		return
	}
	_, ok = a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		v.Offers = slices.DeleteFunc(v.Offers, func(o engine.Offer) bool { return o.ID == id })
		for _, rq := range gone.Requirements {
			used := slices.ContainsFunc(v.Offers, func(o engine.Offer) bool { return o.Needs(rq.TypeID) })
			if !used {
				v.ResourceTypes = slices.DeleteFunc(v.ResourceTypes, func(t engine.ResourceType) bool { return t.ID == rq.TypeID })
				v.Resources = slices.DeleteFunc(v.Resources, func(res engine.Resource) bool { return res.TypeID == rq.TypeID })
			}
		}
		return true
	})
	if ok {
		writeJSON(w, 200, a.cpAreaJSON(e.Venue(), gone, 0, false))
	}
}

// ---- tables ----

type cpTableIn struct {
	AreaID       json.RawMessage `json:"area_id"`
	Name         *string         `json:"name"`
	PeopleCount  *int            `json:"people_count"`
	Position     *int            `json:"position"`
	OnlineStatus *bool           `json:"online_status"`
}

func (in cpTableIn) area() string { return strings.Trim(string(in.AreaID), `"`) }

// cpTableType: the kind of resource an area's tables are (the first one it
// books that isn't a shared pool).
func cpTableType(v *engine.Venue, areaID string) (string, bool) {
	for _, o := range v.Offers {
		if o.ID != areaID {
			continue
		}
		for _, rq := range o.Requirements {
			for _, t := range v.ResourceTypes {
				if t.ID == rq.TypeID && !t.Pool {
					return t.ID, true
				}
			}
		}
	}
	return "", false
}

func (in cpTableIn) check(create bool) map[string]string {
	bad := map[string]string{}
	if create && in.area() == "" {
		bad["area_id"] = "has to be filled"
	}
	if create && in.Name == nil || in.Name != nil && strings.TrimSpace(*in.Name) == "" {
		bad["name"] = "has to be filled"
	} else if in.Name != nil && len([]rune(*in.Name)) > 60 {
		bad["name"] = "size cannot be greater than 60"
	}
	if create && in.PeopleCount == nil {
		bad["people_count"] = "has to be filled"
	} else if in.PeopleCount != nil && (*in.PeopleCount < 1 || *in.PeopleCount > 500) {
		bad["people_count"] = "must be between 1 and 500"
	}
	return bad
}

func (in cpTableIn) apply(res *engine.Resource) {
	if in.Name != nil {
		res.Name = strings.TrimSpace(*in.Name)
	}
	if in.PeopleCount != nil {
		res.Seats, res.Capacity = *in.PeopleCount, 1
	}
	if in.OnlineStatus != nil {
		if *in.OnlineStatus {
			res.OnlineOff = nil
		} else if res.OnlineOff == nil {
			res.OnlineOff = &engine.OnlineOff{}
		}
	}
}

func (a *API) cpTableOut(w http.ResponseWriter, v engine.Venue, id string, status int) {
	for i, res := range v.Resources {
		if res.ID == id {
			writeJSON(w, status, cpTableJSON(v, res, i, a.cpToday(v)))
			return
		}
	}
	cpFail(w, store.ErrNotFound)
}

func (a *API) cpCreateTable(w http.ResponseWriter, r *http.Request) {
	var in cpTableIn
	if !cpBody(w, r, "table", &in) {
		return
	}
	if bad := in.check(true); len(bad) > 0 {
		cpFields(w, bad)
		return
	}
	var id string
	noArea := false
	v, ok := a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		typ, ok := cpTableType(v, in.area())
		if !ok {
			noArea = true
			return false
		}
		id = booking.Slug(typ+"-"+*in.Name, "table", cpTakenID(v))
		sort := 0
		for _, res := range v.Resources {
			if res.TypeID == typ {
				sort = max(sort, res.Sort)
			}
		}
		res := engine.Resource{ID: id, TypeID: typ, Sort: sort + 1}
		in.apply(&res)
		v.Resources = append(v.Resources, res)
		if in.Position != nil {
			v.Resources = cpMove(v.Resources, len(v.Resources)-1, *in.Position)
		}
		return true
	})
	if noArea {
		cpFields(w, map[string]string{"area_id": "is not an area with tables"})
		return
	}
	if ok {
		a.cpTableOut(w, v, id, 201)
	}
}

// cpTableBusy: whether the table has allocations that haven't ended.
func (a *API) cpTableBusy(r *http.Request, id string) (bool, error) {
	now := a.svc.Now()
	as, err := a.svc.Store.Allocations(r.Context(), cpVenue(r), now, now.AddDate(2, 0, 0))
	if err != nil {
		return false, err
	}
	for _, al := range as {
		if al.ResourceID == id {
			return true, nil
		}
	}
	return false, nil
}

func (a *API) cpUpdateTable(w http.ResponseWriter, r *http.Request) {
	var in cpTableIn
	if !cpBody(w, r, "table", &in) {
		return
	}
	if bad := in.check(false); len(bad) > 0 {
		cpFields(w, bad)
		return
	}
	id := r.PathValue("id")
	busy := false
	if in.area() != "" {
		var err error
		if busy, err = a.cpTableBusy(r, id); err != nil {
			cpFail(w, err)
			return
		}
	}
	found, noArea, moving := false, false, false
	v, ok := a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		i := slices.IndexFunc(v.Resources, func(res engine.Resource) bool { return res.ID == id })
		if i < 0 {
			return false
		}
		found = true
		res := &v.Resources[i]
		if in.area() != "" {
			typ, ok := cpTableType(v, in.area())
			if !ok {
				noArea = true
				return false
			}
			if typ != res.TypeID {
				if busy {
					moving = true
					return false
				}
				res.TypeID = typ
			}
		}
		in.apply(res)
		if in.Position != nil {
			v.Resources = cpMove(v.Resources, i, *in.Position)
		}
		return true
	})
	switch {
	case !found:
		cpFail(w, store.ErrNotFound)
	case noArea:
		cpFields(w, map[string]string{"area_id": "is not an area with tables"})
	case moving:
		cpErr(w, 422, "unprocessable-entity", "this table has future bookings: it can't move to an area with another kind of table until they are over or moved")
	case ok:
		a.cpTableOut(w, v, id, 200)
	}
}

func (a *API) cpDeleteTable(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var gone map[string]any
	found := false
	_, ok := a.cpChangeVenue(w, r, func(v *engine.Venue) bool {
		i := slices.IndexFunc(v.Resources, func(res engine.Resource) bool { return res.ID == id })
		if i < 0 {
			return false
		}
		found = true
		gone = cpTableJSON(*v, v.Resources[i], i, a.cpToday(*v))
		v.Resources = slices.Delete(v.Resources, i, i+1)
		return true
	})
	if !found {
		cpFail(w, store.ErrNotFound)
		return
	}
	if ok {
		writeJSON(w, 200, gone)
	}
}

// cpFitSeats keeps offers booked by seats in step with their tables
// (kinds of table with combinations are left alone): an offer takes at most
// as many guests as its tables seat together, and one that took as many as
// they seated before grows with them (an area made here starts with its
// first table and grows as tables are added).
func cpFitSeats(old engine.Venue, v *engine.Venue) {
	total := func(v engine.Venue, typ string) int {
		n := 0
		for _, res := range v.Resources {
			if res.TypeID == typ {
				n += res.Seats
			}
		}
		return n
	}
	for i := range v.Offers {
		o := &v.Offers[i]
		var was *engine.Offer
		for j := range old.Offers {
			if old.Offers[j].ID == o.ID {
				was = &old.Offers[j]
			}
		}
		for _, rq := range o.Requirements {
			if !rq.Count.BySeats || len(rq.Alternatives) > 0 || slices.ContainsFunc(v.ResourceTypes, func(t engine.ResourceType) bool { return t.ID == rq.TypeID && len(t.Combos) > 0 }) {
				continue
			}
			before, after := total(old, rq.TypeID), total(*v, rq.TypeID)
			if after == 0 {
				continue
			}
			if was != nil && before > 0 && was.MaxGuests == before && o.MaxGuests == was.MaxGuests {
				o.MaxGuests = after // it followed the tables
			}
			if o.MaxGuests > after {
				o.MaxGuests = after
			}
			o.MinGuests = min(o.MinGuests, o.MaxGuests)
		}
	}
}
