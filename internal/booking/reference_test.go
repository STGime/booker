package booking_test

import (
	"context"
	"errors"
	"testing"

	"github.com/STGime/booker/internal/booking"
)

func TestRefPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"E6EAE1E4": "e6eae1e4", " #e6ea e1e4 ": "e6eae1e4", "E6EA-E1E4": "e6eae1e4", "CP12AB": "cp12ab",
		"e6e": "", "e6eae1e4*": "", "e6eae1e4%": "", "": "", "ä6eae1e4": "",
	} {
		if got := booking.RefPrefix(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestFindByReference(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.FindByReference(ctx, "schwarzlicht-insel", booking.Reference(b.ID))
	if err != nil || len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := s.FindByReference(ctx, "other-venue", booking.Reference(b.ID)); len(got) != 0 {
		t.Error("other venue")
	}
	if _, err := s.FindByReference(ctx, "schwarzlicht-insel", "x"); !errors.Is(err, booking.ErrInvalid) {
		t.Errorf("short: %v", err)
	}
}
