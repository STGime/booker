package booking

import (
	"context"
	"errors"
	"fmt"

	"github.com/STGime/booker/internal/store"
)

// Features: what a venue's plan includes (the website's plan table). The
// trial is a demo: no AI search, API or webhooks, one person. Basic adds
// a team of up to 5; Pro adds the AI free-text search, the API and
// webhooks, deposits paid online (Mollie Connect) and an unlimited team. A venue set to paid by hand without a
// tier gets Pro.
type Features struct {
	Tier     string `json:"tier"` // trial | basic | pro
	AI       bool   `json:"ai"`
	API      bool   `json:"api"`
	Webhooks bool   `json:"webhooks"`
	// Payments: guests pay deposits online into the venue's Mollie
	// account (without: by bank transfer or on site).
	Payments bool `json:"payments"`
	// Members: people on the team at most, invites counted (0: no limit).
	Members int `json:"members"`
}

// The features a plan error can name.
const (
	FeatureAI       = "ai"
	FeatureAPI      = "api"
	FeatureWebhooks = "webhooks"
	FeatureMembers  = "members"
	FeaturePayments = "payments"
)

// TierBasic, TierPro: the paid tiers (billing.Tiers).
const (
	TierBasic = "basic"
	TierPro   = "pro"
)

var (
	trialFeatures = Features{Tier: "trial", Members: 1}
	basicFeatures = Features{Tier: TierBasic, Members: 5}
	proFeatures   = Features{Tier: TierPro, AI: true, API: true, Webhooks: true, Payments: true}
)

// FeaturesOf: what a plan includes. Whether the venue is open at all
// (trial ended, unpaid) is AccessOf's business.
func FeaturesOf(p store.Plan) Features {
	switch {
	case p.Plan != store.PlanPaid:
		return trialFeatures
	case p.Tier == TierBasic:
		return basicFeatures
	default:
		return proFeatures
	}
}

// MembersFit: whether a team of n people is within the plan.
func (f Features) MembersFit(n int) bool { return f.Members == 0 || n <= f.Members }

// Has reports a yes/no feature.
func (f Features) Has(feature string) bool {
	switch feature {
	case FeatureAI:
		return f.AI
	case FeatureAPI:
		return f.API
	case FeatureWebhooks:
		return f.Webhooks
	case FeaturePayments:
		return f.Payments
	}
	return false
}

// ErrPlan: the venue's plan doesn't include this (403 plan_required).
var ErrPlan = errors.New("not included in this venue's plan")

// PlanError names what is missing and the plan the venue is on.
type PlanError struct {
	Feature string // FeatureAI, FeatureAPI, …
	Tier    string // the venue's tier now
	Limit   int    // for FeatureMembers: the team size allowed
}

func (e *PlanError) Error() string {
	if e.Feature == FeatureMembers {
		return fmt.Sprintf("%v: the %s plan allows %d people on the team", ErrPlan, e.Tier, e.Limit)
	}
	return fmt.Sprintf("%v: %s needs the Pro plan (this venue is on %s)", ErrPlan, e.Feature, e.Tier)
}

func (e *PlanError) Unwrap() error { return ErrPlan }

// Features: what the venue's plan includes now. FullFeatures venues (the
// website's demo, demo sessions, the testing phase) get everything.
func (s *Service) Features(ctx context.Context, venueID string) (Features, error) {
	if s.FullFeatures != nil && s.FullFeatures(venueID) {
		return proFeatures, nil
	}
	p, err := s.Plan(ctx, venueID)
	if err != nil {
		return Features{}, err
	}
	return FeaturesOf(p), nil
}

// NeedFeature: nil if the venue's plan includes feature, else a *PlanError.
func (s *Service) NeedFeature(ctx context.Context, venueID, feature string) error {
	f, err := s.Features(ctx, venueID)
	if err != nil {
		return err
	}
	if !f.Has(feature) {
		return &PlanError{Feature: feature, Tier: f.Tier}
	}
	return nil
}

// RoomOnTeam: nil if someone (userID, email) can join the team directly
// within the plan's team size; someone already on it always can. Open
// invites to others count as people.
func (s *Service) RoomOnTeam(ctx context.Context, venueID, userID, email string) error {
	f, err := s.Features(ctx, venueID)
	if err != nil || f.Members == 0 {
		return err
	}
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.UserID == userID {
			return nil
		}
	}
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		return err
	}
	open, now := 0, s.Now()
	for _, i := range is {
		if i.Email != ASCIILower(email) && now.Before(i.ExpiresAt) {
			open++
		}
	}
	if !f.MembersFit(len(ms) + open + 1) {
		return &PlanError{Feature: FeatureMembers, Tier: f.Tier, Limit: f.Members}
	}
	return nil
}
