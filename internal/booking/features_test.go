package booking_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

// UC: what each plan includes (the website's plan table).
func TestFeaturesOfPlan(t *testing.T) {
	cases := []struct {
		name           string
		p              store.Plan
		ai, api, hooks bool
		members        int
	}{
		{"trial", store.Plan{Plan: store.PlanTrial}, false, false, false, 1},
		{"no plan yet", store.Plan{}, false, false, false, 1},
		{"basic", store.Plan{Plan: store.PlanPaid, Tier: "basic"}, false, false, false, 5},
		{"pro", store.Plan{Plan: store.PlanPaid, Tier: "pro"}, true, true, true, 0},
		{"paid by hand, no tier", store.Plan{Plan: store.PlanPaid}, true, true, true, 0},
	}
	for _, c := range cases {
		f := booking.FeaturesOf(c.p)
		if f.AI != c.ai || f.API != c.api || f.Webhooks != c.hooks || f.Members != c.members {
			t.Errorf("%s: %+v", c.name, f)
		}
	}
}

func TestFeaturesMembersFit(t *testing.T) {
	if !(booking.Features{Members: 0}).MembersFit(1000) || !(booking.Features{Members: 5}).MembersFit(5) || (booking.Features{Members: 5}).MembersFit(6) {
		t.Fatal("MembersFit")
	}
}

// The service reads the venue's plan; venues marked full (the website's
// demo, the testing phase) get everything.
func TestServiceFeatures(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(1))
	f, err := s.Features(ctx, "schwarzlicht-insel")
	if err != nil || f.API || f.Tier != "trial" {
		t.Fatalf("trial: %+v %v", f, err)
	}
	if err := s.Store.PutPlan(ctx, store.Plan{ID: "schwarzlicht-insel", Plan: store.PlanPaid, Tier: "basic"}); err != nil {
		t.Fatal(err)
	}
	if f, _ = s.Features(ctx, "schwarzlicht-insel"); f.Tier != "basic" || f.API || f.Members != 5 {
		t.Fatalf("basic: %+v", f)
	}
	err = s.NeedFeature(ctx, "schwarzlicht-insel", booking.FeatureAPI)
	var pe *booking.PlanError
	if !errors.As(err, &pe) || !errors.Is(err, booking.ErrPlan) || pe.Feature != booking.FeatureAPI || pe.Tier != "basic" {
		t.Fatalf("API on basic: %v", err)
	}
	s.FullFeatures = func(id string) bool { return id == "schwarzlicht-insel" }
	if f, _ = s.Features(ctx, "schwarzlicht-insel"); !f.API || !f.AI || !f.Webhooks || f.Members != 0 {
		t.Fatalf("full: %+v", f)
	}
	if err := s.NeedFeature(ctx, "schwarzlicht-insel", booking.FeatureAI); err != nil {
		t.Fatal(err)
	}
}

// UC: Basic allows a team of 5 (people and open invites), the trial only
// the owner; people already on the team stay after a downgrade.
func TestInviteTeamSizeByPlan(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(1))
	const venue = "schwarzlicht-insel"
	if _, err := s.SetMember(ctx, venue, "u-owner", "owner@x.test", "admin"); err != nil {
		t.Fatal(err)
	}
	var pe *booking.PlanError
	if _, _, err := s.Invite(ctx, venue, "a@x.test", "book", "owner@x.test"); !errors.As(err, &pe) || pe.Feature != booking.FeatureMembers || pe.Limit != 1 {
		t.Fatalf("trial: %v", err)
	}
	if err := s.Store.PutPlan(ctx, store.Plan{ID: venue, Plan: store.PlanPaid, Tier: "basic"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"a@x.test", "b@x.test", "c@x.test", "d@x.test"} {
		if _, _, err := s.Invite(ctx, venue, e, "book", "owner@x.test"); err != nil {
			t.Fatalf("basic, %s: %v", e, err)
		}
	}
	if _, _, err := s.Invite(ctx, venue, "e@x.test", "book", "owner@x.test"); !errors.As(err, &pe) || pe.Limit != 5 || pe.Tier != "basic" {
		t.Fatalf("sixth person: %v", err)
	}
	// renewing an open invite is not a new person
	if _, _, err := s.Invite(ctx, venue, "d@x.test", "view", "owner@x.test"); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if err := s.Store.PutPlan(ctx, store.Plan{ID: venue, Plan: store.PlanPaid, Tier: "pro"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Invite(ctx, venue, "e@x.test", "book", "owner@x.test"); err != nil {
		t.Fatalf("pro: %v", err)
	}
}

// Adding someone with an account directly counts like an invite.
func TestRoomOnTeam(t *testing.T) {
	s, _, _ := setup(t, lanesOnly(1))
	const venue = "schwarzlicht-insel"
	if _, err := s.SetMember(ctx, venue, "u-owner", "owner@x.test", "admin"); err != nil {
		t.Fatal(err)
	}
	if err := s.RoomOnTeam(ctx, venue, "u-owner", "owner@x.test"); err != nil {
		t.Fatalf("already on the team: %v", err)
	}
	if err := s.RoomOnTeam(ctx, venue, "u-2", "two@x.test"); !errors.Is(err, booking.ErrPlan) {
		t.Fatalf("trial, second person: %v", err)
	}
	if err := s.Store.PutPlan(ctx, store.Plan{ID: venue, Plan: store.PlanPaid, Tier: "basic"}); err != nil {
		t.Fatal(err)
	}
	if err := s.RoomOnTeam(ctx, venue, "u-2", "two@x.test"); err != nil {
		t.Fatalf("basic: %v", err)
	}
}
