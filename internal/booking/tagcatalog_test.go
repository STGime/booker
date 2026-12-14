package booking_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

func TestTagCatalog(t *testing.T) {
	s, _, _ := setup(t)
	a, _ := s.Book(ctx, venue, staffReq("Anna", "anna@example.com", "", at(14, 0)))
	b, _ := s.Book(ctx, venue, staffReq("Ben", "ben@example.com", "", at(16, 0)))
	_, _ = s.SetGuestTags(ctx, venue, a.GuestKey, []string{"VIP", "Firma"})
	_, _ = s.SetGuestTags(ctx, venue, b.GuestKey, []string{"Stammgast", "VIP"})

	// a tag nobody has yet is kept and listed (with 0 guests)
	if n, err := s.AddVenueTag(ctx, venue, " Geburtstag "); err != nil || n != "Geburtstag" {
		t.Fatalf("add: %q %v", n, err)
	}
	if n, err := s.AddVenueTag(ctx, venue, "vip"); err != nil || n != "VIP" {
		t.Fatalf("add existing: %q %v", n, err)
	}
	if _, err := s.AddVenueTag(ctx, venue, "a,b"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad name: %v", err)
	}
	if ts, _ := s.GuestTags(ctx, venue); fmt.Sprint(ts) != "[{VIP 2} {Firma 1} {Stammgast 1} {Geburtstag 0}]" {
		t.Fatalf("list: %v", ts)
	}

	// rename on every guest; a guest with both keeps one
	if n, err := s.RenameTag(ctx, venue, "firma", "Stammgast"); err != nil || n != "Stammgast" {
		t.Fatalf("rename: %q %v", n, err)
	}
	if g, _, _ := s.GuestDetail(ctx, venue, a.GuestKey); fmt.Sprint(g.Tags) != "[VIP Stammgast]" {
		t.Fatalf("a after rename: %v", g.Tags)
	}
	if _, err := s.RenameTag(ctx, venue, "Geburtstag", "Feier"); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.GuestTags(ctx, venue); fmt.Sprint(ts) != "[{Stammgast 2} {VIP 2} {Feier 0}]" {
		t.Fatalf("after rename: %v", ts)
	}

	// delete from every guest and the list
	if err := s.DeleteTag(ctx, venue, "vip"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTag(ctx, venue, "Feier"); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.GuestTags(ctx, venue); fmt.Sprint(ts) != "[{Stammgast 2}]" {
		t.Fatalf("after delete: %v", ts)
	}
	if err := s.DeleteTag(ctx, venue, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if _, err := s.RenameTag(ctx, venue, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rename unknown: %v", err)
	}
}
