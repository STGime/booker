package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/engine"
)

func withFields(v *engine.Venue) {
	v.Fields = []engine.Field{
		{ID: "occasion", For: engine.ForBooking, Type: engine.FieldChoice, Name: engine.I18n{"en": "Occasion", "de": "Anlass"}, Online: true, Required: true,
			Options: []engine.FieldOption{{ID: "birthday", Name: engine.I18n{"en": "Birthday"}}, {ID: "company", Name: engine.I18n{"en": "Company"}}}},
		{ID: "kids_age", For: engine.ForBooking, Type: engine.FieldNumber, Name: engine.I18n{"en": "Age of the birthday child"}, Online: true},
		{ID: "invoice", For: engine.ForBooking, Type: engine.FieldText, Name: engine.I18n{"en": "Invoice number"}},
		{ID: "member_until", For: engine.ForGuest, Type: engine.FieldDate, Name: engine.I18n{"en": "Member until"}},
		{ID: "newsletter_ok", For: engine.ForGuest, Type: engine.FieldCheck, Name: engine.I18n{"en": "Wants the club letter"}},
	}
}

// UC: custom fields on bookings and guests (text, number, date, choice,
// yes/no), some asked online.
func TestFields(t *testing.T) {
	v := newEngine(t, withFields).Venue()
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	// online: only online fields, required ones needed, values checked
	got, err := v.CheckFields(engine.ForBooking, map[string]string{"occasion": "birthday", "kids_age": " 8 ", "invoice": "X1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got["kids_age"] != "8" || got["invoice"] != "" {
		t.Fatalf("online: %v (staff-only fields are dropped)", got)
	}
	if _, err := v.CheckFields(engine.ForBooking, map[string]string{"kids_age": "8"}, true); !errors.Is(err, engine.ErrFields) {
		t.Fatalf("required missing: %v", err)
	}
	for name, vals := range map[string]map[string]string{
		"bad choice": {"occasion": "wedding"},
		"bad number": {"occasion": "birthday", "kids_age": "eight"},
		"too long":   {"occasion": "birthday", "kids_age": strings.Repeat("9", 40)},
	} {
		if _, err := v.CheckFields(engine.ForBooking, vals, true); !errors.Is(err, engine.ErrFields) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// staff: every field, required not enforced, unknown dropped, empty removed
	got, err = v.CheckFields(engine.ForBooking, map[string]string{"invoice": "X1", "nope": "y", "kids_age": ""}, false)
	if err != nil || got["invoice"] != "X1" || len(got) != 1 {
		t.Fatalf("staff: %v %v", got, err)
	}
	// guest fields
	if _, err := v.CheckFields(engine.ForGuest, map[string]string{"member_until": "31.12.2026"}, false); !errors.Is(err, engine.ErrFields) {
		t.Fatal("bad date")
	}
	got, err = v.CheckFields(engine.ForGuest, map[string]string{"member_until": "2026-12-31", "newsletter_ok": "yes"}, false)
	if err != nil || got["member_until"] != "2026-12-31" || got["newsletter_ok"] != "yes" {
		t.Fatalf("guest: %v %v", got, err)
	}
	if _, err := v.CheckFields(engine.ForGuest, map[string]string{"newsletter_ok": "maybe"}, false); !errors.Is(err, engine.ErrFields) {
		t.Fatal("check must be yes or empty")
	}
}

func TestFieldsValidation(t *testing.T) {
	for name, mut := range map[string]func(*engine.Field){
		"no id":          func(f *engine.Field) { f.ID = "" },
		"bad id":         func(f *engine.Field) { f.ID = "Occasion!" },
		"bad for":        func(f *engine.Field) { f.For = "venue" },
		"bad type":       func(f *engine.Field) { f.Type = "color" },
		"choice no opts": func(f *engine.Field) { f.Options = nil },
		"no name":        func(f *engine.Field) { f.Name = nil },
		"online guest":   func(f *engine.Field) { f.For = engine.ForGuest },
	} {
		v := newEngine(t, withFields).Venue()
		mut(&v.Fields[0])
		if err := v.Validate(); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	v := newEngine(t, withFields).Venue()
	v.Fields = append(v.Fields, v.Fields[0])
	if err := v.Validate(); err == nil {
		t.Fatal("duplicate id accepted")
	}
}
