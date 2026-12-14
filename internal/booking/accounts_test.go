package booking_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

func TestCreateVenueAndTeam(t *testing.T) {
	s, mem, _ := setup(t)
	v, err := s.CreateVenue(ctx, "u1", "Owner@Example.com", "  Café Kugel & Co  ", "Europe/Berlin", "de")
	if err != nil || v.ID != "cafe-kugel-co" || v.Name != "Café Kugel & Co" || v.DefaultLang != "de" {
		t.Fatalf("%+v %v", v, err)
	}
	// it is bookable right away
	if _, err := s.Engine(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	// the owner hears about new bookings from the start
	if got := v.Emails.StaffTo; len(got) != 1 || got[0] != "owner@example.com" {
		t.Fatalf("staff emails go to the owner: %v", got)
	}
	// same name again: a free id
	v2, err := s.CreateVenue(ctx, "u1", "owner@example.com", "Café Kugel & Co", "Europe/Berlin", "en")
	if err != nil || v2.ID != "cafe-kugel-co-2" {
		t.Fatalf("second: %+v %v", v2, err)
	}
	for _, bad := range [][3]string{{"", "Europe/Berlin", "de"}, {"X", "Mars/Base", "de"}} {
		if _, err := s.CreateVenue(ctx, "u1", "o@x.test", bad[0], bad[1], bad[2]); !errors.Is(err, booking.ErrInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	m, err := s.Member(ctx, v.ID, "u1")
	if err != nil || m.Role != booking.RoleAdmin || m.Email != "owner@example.com" {
		t.Fatalf("owner: %+v %v", m, err)
	}
	if _, err := s.Member(ctx, v.ID, "u2"); !errors.Is(err, booking.ErrNotAMember) {
		t.Fatalf("stranger: %v", err)
	}
	mine, _ := s.MyVenues(ctx, "u1", false)
	if len(mine) != 2 {
		t.Fatalf("my venues: %+v", mine)
	}
	all, _ := s.MyVenues(ctx, "nobody", true)
	if len(all) < 3 { // incl. the fixture venue
		t.Fatalf("superuser sees all: %+v", all)
	}

	// team
	if _, err := s.SetMember(ctx, v.ID, "u2", "Staff@Example.com", booking.RoleBook); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetMember(ctx, v.ID, "u2", "staff@example.com", "manager"); !errors.Is(err, booking.ErrBadRole) {
		t.Fatalf("bad role: %v", err)
	}
	if _, err := s.SetMember(ctx, v.ID, "u1", "owner@example.com", booking.RoleBook); !errors.Is(err, booking.ErrLastOwner) {
		t.Fatalf("demote last owner: %v", err)
	}
	if err := s.RemoveMember(ctx, v.ID, "u1"); !errors.Is(err, booking.ErrLastOwner) {
		t.Fatalf("remove last owner: %v", err)
	}
	if _, err := s.SetMember(ctx, v.ID, "u2", "staff@example.com", booking.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveMember(ctx, v.ID, "u1"); err != nil {
		t.Fatalf("remove one of two owners: %v", err)
	}
	ms, _ := mem.VenueMembers(ctx, v.ID)
	if len(ms) != 1 || ms[0].UserID != "u2" {
		t.Fatalf("team: %+v", ms)
	}
	if err := s.RemoveMember(ctx, v.ID, "u1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removing a non-member: %v", err)
	}
	// reserved ids are never handed out
	if r, err := s.CreateVenue(ctx, "u3", "x@x.test", "Schwarzlicht-Insel", "Europe/Berlin", "de"); err != nil || r.ID != "schwarzlicht-insel-2" {
		t.Fatalf("reserved: %+v %v", r, err)
	}
	// a limit on self-made venues
	for i := 0; i < booking.MaxOwnVenues; i++ {
		_, err = s.CreateVenue(ctx, "u9", "x@x.test", "Venue", "Europe/Berlin", "en")
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateVenue(ctx, "u9", "x@x.test", "Venue", "Europe/Berlin", "en"); !errors.Is(err, booking.ErrTooMany) {
		t.Fatalf("limit: %v", err)
	}
}

func TestTeamOnVenuesWithoutOwnerAndLeftovers(t *testing.T) {
	s, mem, _ := setup(t)
	// the seeded pilot venue has no owner yet: adding staff works
	if _, err := s.SetMember(ctx, "schwarzlicht-insel", "u5", "s@x.test", booking.RoleBook); err != nil {
		t.Fatalf("add staff to an owner-less venue: %v", err)
	}
	if err := s.RemoveMember(ctx, "schwarzlicht-insel", "u5"); err != nil {
		t.Fatalf("remove from an owner-less venue: %v", err)
	}
	// a membership left over for an id without a venue: the id isn't reused
	_ = mem.PutMembership(ctx, store.Membership{VenueID: "kugel", UserID: "attacker", Role: booking.RoleAdmin})
	v, err := s.CreateVenue(ctx, "victim", "v@x.test", "Kugel", "Europe/Berlin", "de")
	if err != nil || v.ID != "kugel-2" {
		t.Fatalf("leftover id reused: %+v %v", v, err)
	}
	if ms, _ := mem.VenueMembers(ctx, "kugel-2"); len(ms) != 1 || ms[0].UserID != "victim" {
		t.Fatalf("team of the new venue: %+v", ms)
	}
}

// UC: a venue takes no bookings (no guest data) before an admin accepted
// the data processing agreement; exempt venues (the site's demo) do.
func TestBookingsNeedTheDPA(t *testing.T) {
	s, _, _ := setup(t)
	s.DPAExempt = func(id string) bool { return id == "demo-venue" }
	r := req("bowling", 4, 60, at(16, 0))
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrDPA) || booking.ErrorCode(err) != "dpa_required" {
		t.Fatalf("before: %v", err)
	}
	if _, err := s.BookSeries(ctx, "schwarzlicht-insel", booking.SeriesRequest{Request: r, EveryWeeks: 1, Count: 2}); !errors.Is(err, booking.ErrDPA) {
		t.Fatalf("series before: %v", err)
	}
	if _, err := s.AcceptDPA(ctx, "schwarzlicht-insel", booking.DPAVersion, "o@x.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); err != nil {
		t.Fatalf("after: %v", err)
	}
}
