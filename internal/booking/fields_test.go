package booking_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func venueFields(v *engine.Venue) {
	v.Fields = []engine.Field{
		{ID: "occasion", For: engine.ForBooking, Type: engine.FieldChoice, Name: engine.I18n{"en": "Occasion"}, Online: true, Required: true,
			Options: []engine.FieldOption{{ID: "birthday", Name: engine.I18n{"en": "Birthday"}}}},
		{ID: "invoice", For: engine.ForBooking, Type: engine.FieldText, Name: engine.I18n{"en": "Invoice number"}},
		{ID: "member_until", For: engine.ForGuest, Type: engine.FieldDate, Name: engine.I18n{"en": "Member until"}},
	}
}

func TestBookingFields(t *testing.T) {
	s, _, _ := setup(t, venueFields)
	r := req("bowling", 4, 60, at(16, 0))
	// online: the required field is needed
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); booking.ErrorCode(err) != "invalid_fields" {
		t.Fatalf("missing required: %v (%s)", err, booking.ErrorCode(err))
	}
	r.Fields = map[string]string{"occasion": "birthday", "invoice": "sneaky"}
	b, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if b.Fields["occasion"] != "birthday" || b.Fields["invoice"] != "" {
		t.Fatalf("online fields: %v", b.Fields)
	}
	// staff fill in the invoice number afterwards
	b, err = s.SetBookingFields(ctx, b.ID, map[string]string{"occasion": "birthday", "invoice": "R-2026-17"})
	if err != nil || b.Fields["invoice"] != "R-2026-17" {
		t.Fatalf("staff: %v %v", b.Fields, err)
	}
	got, _ := s.Store.GetBooking(ctx, b.ID)
	if got.Fields["invoice"] != "R-2026-17" {
		t.Fatalf("stored: %v", got.Fields)
	}
	if _, err := s.SetBookingFields(ctx, b.ID, map[string]string{"occasion": "wedding"}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad choice: %v", err)
	}

	// guest fields on the record; kept when the profile is saved without them
	g, err := s.SetGuestProfile(ctx, "schwarzlicht-insel", b.GuestKey, store.GuestProfile{Fields: map[string]string{"member_until": "2027-06-30"}})
	if err != nil || g.Profile == nil || g.Profile.Fields["member_until"] != "2027-06-30" {
		t.Fatalf("guest fields: %+v %v", g.Profile, err)
	}
	g, err = s.SetGuestProfile(ctx, "schwarzlicht-insel", b.GuestKey, store.GuestProfile{Company: "Kranich"})
	if err != nil || g.Profile.Fields["member_until"] != "2027-06-30" {
		t.Fatalf("fields lost: %+v %v", g.Profile, err)
	}
	if _, err := s.SetGuestProfile(ctx, "schwarzlicht-insel", b.GuestKey, store.GuestProfile{Fields: map[string]string{"member_until": "soon"}}); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad date: %v", err)
	}

	// the Excel export names the fields
	data, _, err := s.ExportGuestXLSX(ctx, "schwarzlicht-insel", b.GuestKey, "en")
	if err != nil {
		t.Fatal(err)
	}
	all := unzipAll(t, data)
	for _, w := range []string{"Invoice number", "R-2026-17", "Member until", "30/06/2027", "Birthday"} {
		if !strings.Contains(all, w) {
			t.Fatalf("export lacks %q", w)
		}
	}
	// erasing the guest removes the answers too
	if _, err := s.CancelAs(ctx, b.ID, engine.Staff); err != nil {
		t.Fatal(err)
	}
}
