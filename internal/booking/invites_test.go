package booking_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
)

func TestInvites(t *testing.T) {
	s, _, clock := setup(t)
	const venue = "schwarzlicht-insel"
	if _, err := s.Invite(ctx, venue, "not an email", "book", "o@x.test"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad email: %v", err)
	}
	if _, err := s.Invite(ctx, venue, "a@x.test", "root", "o@x.test"); !errors.Is(err, booking.ErrBadRole) {
		t.Fatalf("bad role: %v", err)
	}
	if _, err := s.Invite(ctx, venue, "A@X.test", "book", "o@x.test"); err != nil {
		t.Fatal(err)
	}
	// an existing member keeps their role; the invite is used up
	if _, err := s.SetMember(ctx, venue, "u-b", "b@x.test", "admin"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Invite(ctx, venue, "b@x.test", "view", "o@x.test")
	if joined, err := s.AcceptInvites(ctx, "u-b", "b@x.test"); err != nil || len(joined) != 0 {
		t.Fatalf("member: %v %v", joined, err)
	}
	ms, _ := s.Members(ctx, venue)
	for _, m := range ms {
		if m.UserID == "u-b" && m.Role != "admin" {
			t.Fatalf("role changed: %+v", m)
		}
	}
	// expired invites are neither listed nor accepted
	clock.add(booking.InviteTTL + time.Hour)
	if is, _ := s.Invites(ctx, venue); len(is) != 0 {
		t.Fatalf("expired listed: %+v", is)
	}
	if joined, _ := s.AcceptInvites(ctx, "u-a", "a@x.test"); len(joined) != 0 {
		t.Fatalf("expired accepted: %v", joined)
	}
	// renewed: accepted (case doesn't matter)
	_, _ = s.Invite(ctx, venue, "a@x.test", "book", "o@x.test")
	if joined, err := s.AcceptInvites(ctx, "u-a", "A@x.TEST"); err != nil || len(joined) != 1 {
		t.Fatalf("accept: %v %v", joined, err)
	}
	// at most MaxInvites open
	for i := 0; i < booking.MaxInvites; i++ {
		if _, err := s.Invite(ctx, venue, "p"+strconv.Itoa(i)+"@x.test", "view", "o@x.test"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Invite(ctx, venue, "one-more@x.test", "view", "o@x.test"); !errors.Is(err, booking.ErrTooManyInvites) {
		t.Fatalf("limit: %v", err)
	}
	if _, err := s.Invite(ctx, venue, "p1@x.test", "admin", "o@x.test"); err != nil { // renewing one is fine
		t.Fatal(err)
	}
}
