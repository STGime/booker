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
	s.FullFeatures = func(string) bool { return true } // team size: plan_limits_test
	const venue = "schwarzlicht-insel"
	invite := func(email, role string) (bool, error) {
		_, send, err := s.Invite(ctx, venue, email, role, "o@x.test")
		return send, err
	}
	if _, err := invite("not an email", "book"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad email: %v", err)
	}
	if _, err := invite("a@x.test", "root"); !errors.Is(err, booking.ErrBadRole) {
		t.Fatalf("bad role: %v", err)
	}
	if _, err := invite("Kim@x.test", "admin"); !errors.Is(err, booking.ErrInvalid) { // Kelvin sign
		t.Fatalf("look-alike address: %v", err)
	}
	if send, err := invite("A@X.test", "book"); err != nil || !send {
		t.Fatalf("invite: %v %v", send, err)
	}
	// the same address again the same day: renewed, no second email
	if send, err := invite("a@x.test", "view"); err != nil || send {
		t.Fatalf("again: %v %v", send, err)
	}
	// a look-alike account can't take it
	_, _ = invite("kim@x.test", "admin")
	if joined, _ := s.AcceptInvites(ctx, "u-evil", "Kim@x.test"); len(joined) != 0 {
		t.Fatalf("look-alike joined: %v", joined)
	}
	// an existing member keeps their role; the invite is used up
	if _, err := s.SetMember(ctx, venue, "u-b", "b@x.test", "admin"); err != nil {
		t.Fatal(err)
	}
	_, _ = invite("b@x.test", "view")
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
	// renewed: accepted (ASCII case doesn't matter)
	_, _ = invite("a@x.test", "book")
	if joined, err := s.AcceptInvites(ctx, "u-a", "A@x.TEST"); err != nil || len(joined) != 1 {
		t.Fatalf("accept: %v %v", joined, err)
	}
	// at most InviteEmailsPerDay a day
	clock.add(25 * time.Hour)
	for i := 0; i < booking.InviteEmailsPerDay; i++ {
		if _, err := invite("p"+strconv.Itoa(i)+"@x.test", "view"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := invite("one-more@x.test", "view"); !errors.Is(err, booking.ErrInviteLimit) || booking.ErrorCode(err) != "rate_limited" {
		t.Fatalf("daily limit: %v", err)
	}
	if send, err := invite("p1@x.test", "admin"); err != nil || send { // changing one sent today is fine
		t.Fatalf("change: %v %v", send, err)
	}
}

func TestInvitesOfRemovedAdminsGo(t *testing.T) {
	s, _, _ := setup(t)
	s.FullFeatures = func(string) bool { return true }
	const venue = "schwarzlicht-insel"
	_, _ = s.SetMember(ctx, venue, "u-owner", "owner@x.test", "admin")
	_, _ = s.SetMember(ctx, venue, "u-adm", "adm@x.test", "admin")
	_, _, _ = s.Invite(ctx, venue, "second@x.test", "admin", "adm@x.test")
	_, _, _ = s.Invite(ctx, venue, "keep@x.test", "book", "owner@x.test")
	if err := s.RemoveMember(ctx, venue, "u-adm"); err != nil {
		t.Fatal(err)
	}
	is, _ := s.Invites(ctx, venue)
	if len(is) != 1 || is[0].Email != "keep@x.test" {
		t.Fatalf("after removing the inviter: %+v", is)
	}
	// demoted below admin: theirs go too
	_, _ = s.SetMember(ctx, venue, "u-adm2", "adm2@x.test", "admin")
	_, _, _ = s.Invite(ctx, venue, "x@x.test", "admin", "adm2@x.test")
	_, _ = s.SetMember(ctx, venue, "u-adm2", "adm2@x.test", "book")
	if is, _ := s.Invites(ctx, venue); len(is) != 1 {
		t.Fatalf("after demotion: %+v", is)
	}
}

func TestWithdrawDoesNotResetLimits(t *testing.T) {
	s, _, _ := setup(t)
	const venue = "schwarzlicht-insel"
	sent := 0
	for i := 0; i < 15; i++ {
		inv, send, err := s.Invite(ctx, venue, "v"+strconv.Itoa(i%3)+"@x.test", "view", "o@x.test")
		if err != nil && !errors.Is(err, booking.ErrInviteLimit) {
			t.Fatal(err)
		}
		if send {
			sent++
		}
		if err == nil {
			if err := s.WithdrawInvite(ctx, venue, inv.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if sent != 3 {
		t.Fatalf("emails after withdraw and re-invite: %d (want one per address)", sent)
	}
	if is, _ := s.Invites(ctx, venue); len(is) != 0 {
		t.Fatalf("withdrawn listed: %+v", is)
	}
}
