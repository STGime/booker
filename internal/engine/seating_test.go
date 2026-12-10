package engine_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/engine"
)

// terrace: the fixture plus 3 terrace tables; the bowling-table offer may
// use a party table or a terrace table.
func terrace(v *engine.Venue) {
	v.ResourceTypes = append(v.ResourceTypes, engine.ResourceType{ID: "terrace", Name: engine.I18n{"en": "Terrace", "de": "Terrasse"}, Rule: engine.SlotRule{StartEvery: 60, Unit: 60}})
	for i, id := range []string{"ter-1", "ter-2", "ter-3"} {
		v.Resources = append(v.Resources, engine.Resource{ID: id, TypeID: "terrace", Name: id, Capacity: 1, Seats: 20, Sort: i})
	}
	for i := range v.Offers {
		if v.Offers[i].ID == "bowling-table" {
			v.Offers[i].Requirements[0].Alternatives = []string{"terrace"}
		}
	}
}

func typeOf(e *engine.Engine, a engine.Allocation) string {
	for _, r := range e.Venue().Resources {
		if r.ID == a.ResourceID {
			return r.TypeID
		}
	}
	return ""
}

// UC (seating): one offer, inside or terrace; the guest picks one or has no
// preference, and only times that work for the choice are shown.
func TestSeatingChoice(t *testing.T) {
	e := newEngine(t, terrace)
	qq := q("bowling-table", 6, 60)

	// no preference: the first type that is free (inside first)
	opts, err := e.Options(qq, nil)
	if err != nil || len(opts) == 0 {
		t.Fatal(err)
	}
	if typeOf(e, opts[0].Allocations[0]) != "table" {
		t.Fatalf("no preference: %v", opts[0].Allocations)
	}
	// terrace chosen: only terrace tables
	qq.Seating = "terrace"
	opts, _ = e.Options(qq, nil)
	for _, o := range opts {
		if typeOf(e, o.Allocations[0]) != "terrace" {
			t.Fatalf("terrace chosen, got %v", o.Allocations)
		}
	}
	if len(opts) == 0 {
		t.Fatal("terrace free")
	}
	// all terrace tables taken at 16:00: terrace has no 16:00, no preference still does
	var occ []engine.Allocation
	for _, id := range []string{"ter-1", "ter-2", "ter-3"} {
		occ = append(occ, block(id, at(sat, 16, 0), at(sat, 17, 0)))
	}
	if _, err := e.Check(qq, at(sat, 16, 0), occ); !errors.Is(err, engine.ErrUnavailable) {
		t.Fatalf("terrace full at 16:00: %v", err)
	}
	qq.Seating = ""
	if o, err := e.Check(qq, at(sat, 16, 0), occ); err != nil || typeOf(e, o.Allocations[0]) != "table" {
		t.Fatalf("no preference at 16:00: %v %v", o.Allocations, err)
	}
	// inside all taken: no preference falls back to the terrace
	occ = nil
	for i := 1; i <= 8; i++ {
		occ = append(occ, block("table-"+string(rune('0'+i)), at(sat, 16, 0), at(sat, 17, 0)))
	}
	if o, err := e.Check(qq, at(sat, 16, 0), occ); err != nil || typeOf(e, o.Allocations[0]) != "terrace" {
		t.Fatalf("inside full: %v %v", o.Allocations, err)
	}
	// staff choosing a terrace table get that one, without a seating choice
	st := q("bowling-table", 6, 60)
	st.Channel, st.Exact = engine.Staff, []string{"ter-2"}
	if o, err := e.Check(st, at(sat, 18, 0), nil); err != nil || o.Allocations[0].ResourceID != "ter-2" {
		t.Fatalf("staff exact: %v %v", o.Allocations, err)
	}
	// a choice the offer doesn't have
	qq.Seating = "lane"
	if _, err := e.Options(qq, nil); !errors.Is(err, engine.ErrSeating) {
		t.Fatalf("bad seating: %v", err)
	}
	// SeatingChoices lists them in order
	if got := e.SeatingChoices("bowling-table"); len(got) != 2 || got[0] != "table" || got[1] != "terrace" {
		t.Fatalf("choices %v", got)
	}
	if got := e.SeatingChoices("bowling"); got != nil {
		t.Fatalf("no choice for bowling: %v", got)
	}
}

func TestSeatingValidation(t *testing.T) {
	base := func() engine.Venue { return newEngine(t, terrace).Venue() }
	for name, mut := range map[string]func(*engine.Venue){
		"unknown type": func(v *engine.Venue) { v.Offers[4].Requirements[0].Alternatives = []string{"nope"} },
		"same type":    func(v *engine.Venue) { v.Offers[4].Requirements[0].Alternatives = []string{"table"} },
		"pool vs not":  func(v *engine.Venue) { v.Offers[4].Requirements[0].Alternatives = []string{"minigolf"} },
		"other grid": func(v *engine.Venue) {
			v.ResourceTypes[len(v.ResourceTypes)-1].Rule.StartEvery = 30
		},
		"too few seats": func(v *engine.Venue) {
			for i := range v.Resources {
				if v.Resources[i].TypeID == "terrace" {
					v.Resources[i].Seats = 2
				}
			}
		},
	} {
		v := base()
		if v.Offers[4].ID != "bowling-table" {
			t.Fatal("fixture order changed")
		}
		mut(&v)
		if err := v.Validate(); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	v := base()
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
}
