package booking_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

func TestGuestTags(t *testing.T) {
	s, _, _ := setup(t)
	a, _ := s.Book(ctx, venue, staffReq("Anna", "anna@example.com", "", at(14, 0)))
	b, _ := s.Book(ctx, venue, staffReq("Ben", "ben@example.com", "", at(16, 0)))
	g, err := s.SetGuestTags(ctx, venue, a.GuestKey, []string{" VIP ", "Stammgast", "vip", ""})
	if err != nil || fmt.Sprint(g.Tags) != "[VIP Stammgast]" {
		t.Fatalf("tags: %v %v", g.Tags, err)
	}
	_, _ = s.SetGuestTags(ctx, venue, b.GuestKey, []string{"Firma", "Vip"})
	// filter by tag (any case), and a search word that is a tag
	if gs, _ := s.Guests(ctx, venue, "", 0, "vip"); len(gs) != 2 {
		t.Fatalf("filter vip: %d", len(gs))
	}
	if gs, _ := s.Guests(ctx, venue, "", 0, "firma"); len(gs) != 1 || gs[0].Key != b.GuestKey {
		t.Fatalf("filter firma: %+v", gs)
	}
	if gs, _ := s.Guests(ctx, venue, "stammgast", 0); len(gs) != 1 {
		t.Fatalf("search tag: %d", len(gs))
	}
	// the venue's tags, most used first, first spelling wins
	if ts, _ := s.GuestTags(ctx, venue); fmt.Sprint(ts) != "[{VIP 2} {Firma 1} {Stammgast 1}]" {
		t.Fatalf("tag list: %v", ts)
	}
	// editing the record keeps the tags; clearing the tags keeps the record
	_, _ = s.SetGuestProfile(ctx, venue, a.GuestKey, store.GuestProfile{City: "Berlin"})
	if g, _, _ := s.GuestDetail(ctx, venue, a.GuestKey); len(g.Tags) != 2 || g.Profile.City != "Berlin" {
		t.Fatalf("after record edit: %+v", g)
	}
	if g, err := s.SetGuestTags(ctx, venue, a.GuestKey, nil); err != nil || len(g.Tags) != 0 || g.Profile == nil || g.Profile.City != "Berlin" {
		t.Fatalf("cleared: %+v %v", g, err)
	}
	// limits
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprint("t", i)
	}
	for name, tags := range map[string][]string{"too many": many, "too long": {"abcdefghijabcdefghijabcdefghijX"}, "comma": {"a,b"}} {
		if _, err := s.SetGuestTags(ctx, venue, a.GuestKey, tags); !errors.Is(err, booking.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// merging joins the tags
	_, _ = s.SetGuestTags(ctx, venue, a.GuestKey, []string{"VIP"})
	m, err := s.MergeGuests(ctx, venue, a.GuestKey, b.GuestKey)
	if err != nil || fmt.Sprint(m.Tags) != "[VIP Firma]" {
		t.Fatalf("merged tags: %v %v", m.Tags, err)
	}
}

// A merge keeps at most 10 tags (the kept guest's first), never none.
func TestMergeManyTags(t *testing.T) {
	s, _, _ := setup(t)
	a, _ := s.Book(ctx, venue, staffReq("A", "a@example.com", "", at(14, 0)))
	b, _ := s.Book(ctx, venue, staffReq("B", "b@example.com", "", at(16, 0)))
	_, _ = s.SetGuestTags(ctx, venue, a.GuestKey, []string{"a0", "a1", "a2", "a3", "a4", "a5"})
	_, _ = s.SetGuestTags(ctx, venue, b.GuestKey, []string{"b0", "b1", "b2", "b3", "b4", "b5"})
	g, err := s.MergeGuests(ctx, venue, a.GuestKey, b.GuestKey)
	if err != nil || fmt.Sprint(g.Tags) != "[a0 a1 a2 a3 a4 a5 b0 b1 b2 b3]" {
		t.Fatalf("%v %v", g.Tags, err)
	}
}
