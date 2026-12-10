package engine

import "time"

// TypeLoad: how full one resource type is on a date, 0 (free) … 1.
type TypeLoad struct {
	TypeID string  `json:"type"`
	Name   I18n    `json:"name"`
	Rate   float64 `json:"rate"`
}

// DayLoad: how full a business date (YYYY-MM-DD) is, from 0 (free) to 1.
// Each resource type is measured on its own — the share of its opening
// time the allocations take, every resource of the type weighted the same
// (a pool resource counts as taken by the share of its persons in use) —
// and the day is as full as its fullest type: a day with every lane sold
// out is busy even when the minigolf is free. types follow the venue's
// order of resource types. open is false on closed days (rate 0 then).
func (e *Engine) DayLoad(date string, occ []Allocation) (rate float64, types []TypeLoad, open bool) {
	d, err := time.ParseInLocation("2006-01-02", date, e.loc)
	if err != nil {
		return 0, nil, false
	}
	ws := e.windows(d)
	if len(ws) == 0 {
		return 0, nil, false
	}
	byRes := map[string][]Allocation{}
	for _, a := range occ {
		byRes[a.ResourceID] = append(byRes[a.ResourceID], a)
	}
	capMin, usedMin := map[string]float64{}, map[string]float64{}
	for _, r := range e.v.Resources {
		size := 1.0
		pool := e.types[r.TypeID].Pool
		if pool {
			if r.Capacity <= 0 {
				continue
			}
			size = float64(r.Capacity)
		}
		for _, w := range ws {
			from, to := e.at(d, w.From), e.at(d, w.To)
			length := to.Sub(from).Minutes()
			if length <= 0 {
				continue
			}
			capMin[r.TypeID] += length
			if pool {
				var used float64
				for _, a := range byRes[r.ID] {
					used += float64(a.Units) * overlap(a, from, to)
				}
				usedMin[r.TypeID] += min(used/size, length)
				continue
			}
			// exclusive: the time covered by any allocation (overlaps once)
			usedMin[r.TypeID] += covered(byRes[r.ID], from, to)
		}
	}
	for _, t := range e.v.ResourceTypes {
		if capMin[t.ID] == 0 {
			continue
		}
		tl := TypeLoad{TypeID: t.ID, Name: t.Name, Rate: min(usedMin[t.ID]/capMin[t.ID], 1)}
		rate = max(rate, tl.Rate)
		types = append(types, tl)
	}
	return rate, types, true
}

func overlap(a Allocation, from, to time.Time) float64 {
	s, e := a.Start, a.End
	if s.Before(from) {
		s = from
	}
	if e.After(to) {
		e = to
	}
	if !e.After(s) {
		return 0
	}
	return e.Sub(s).Minutes()
}

// covered: minutes of [from, to) inside at least one allocation.
func covered(as []Allocation, from, to time.Time) float64 {
	var total float64
	// minutes are few: walk the window in 5-minute steps (the slot grid)
	for t := from; t.Before(to); t = t.Add(5 * time.Minute) {
		next := t.Add(5 * time.Minute)
		if next.After(to) {
			next = to
		}
		for _, a := range as {
			if a.Start.Before(next) && a.End.After(t) {
				total += next.Sub(t).Minutes()
				break
			}
		}
	}
	return total
}
