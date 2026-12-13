package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Invitations: adding someone to the team who has no account yet records
// an invite for their address. When they sign in for the first time with
// that (confirmed) address, they join with the invited role.

// InviteTTL: how long an invite waits for its account.
const InviteTTL = 30 * 24 * time.Hour

// MaxInvites: open invites per venue.
const MaxInvites = 50

// ErrTooManyInvites: the venue has many open invites already.
var ErrTooManyInvites = fmt.Errorf("%w: at most %d open invites; withdraw some first", ErrInvalid, MaxInvites)

// InviteEmailsPerDay: invitation emails a venue sends in 24 hours (each
// address gets at most one a day).
const InviteEmailsPerDay = 10

// ErrRateLimited: try again later (429 rate_limited).
var ErrRateLimited = errors.New("too many requests")

// ErrInviteLimit: the venue sent many invitations today.
var ErrInviteLimit = fmt.Errorf("%w: at most %d invitations a day", ErrRateLimited, InviteEmailsPerDay)

// IsASCII: no letters outside ASCII (look-alike Unicode addresses are
// refused for team access).
func IsASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// ASCIILower lowers ASCII letters only (Unicode folding would make the
// Kelvin sign K match k).
func ASCIILower(s string) string {
	b := []byte(strings.TrimSpace(s))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// Invite records (or renews) an invite for an address. send says whether
// to email it: at most once a day per address.
func (s *Service) Invite(ctx context.Context, venueID, email, role, by string) (store.Invite, bool, error) {
	email = ASCIILower(email)
	if !IsASCII(email) || !engine.ValidEmail(email) {
		return store.Invite{}, false, fmt.Errorf("%w: invalid email", ErrInvalid)
	}
	if role = store.NormRole(role); role == "" {
		return store.Invite{}, false, ErrBadRole
	}
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		return store.Invite{}, false, err
	}
	now := s.Now().UTC()
	open, today := 0, 0
	send := true
	for _, i := range is {
		if i.Email == email {
			send = now.Sub(i.CreatedAt) >= 24*time.Hour
			continue
		}
		if now.Before(i.ExpiresAt) {
			open++
		}
		if now.Sub(i.CreatedAt) < 24*time.Hour {
			today++
		}
	}
	if open >= MaxInvites {
		return store.Invite{}, false, ErrTooManyInvites
	}
	// the plan's team size: members, other open invites and this one (a
	// renewed invite to the same address counts once)
	f, err := s.Features(ctx, venueID)
	if err != nil {
		return store.Invite{}, false, err
	}
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return store.Invite{}, false, err
	}
	if team := len(ms) + open + 1; !f.MembersFit(team) {
		return store.Invite{}, false, &PlanError{Feature: FeatureMembers, Tier: f.Tier, Limit: f.Members}
	}
	if send && today >= InviteEmailsPerDay {
		return store.Invite{}, false, ErrInviteLimit
	}
	i := store.Invite{ID: store.InviteID(venueID, email), VenueID: venueID, Email: email, EmailKey: store.InviteEmailKey(email),
		Role: role, InvitedBy: ASCIILower(by), CreatedAt: now, ExpiresAt: now.Add(InviteTTL)}
	if !send { // renewed role, same day: keep the time the email went
		for _, old := range is {
			if old.Email == email {
				i.CreatedAt = old.CreatedAt
			}
		}
	}
	return i, send, s.Store.PutInvite(ctx, i)
}

// dropInvitesBy withdraws the open invites someone made (they left the
// team or are no longer an admin).
func (s *Service) dropInvitesBy(ctx context.Context, venueID, email string) {
	email = ASCIILower(email)
	if email == "" {
		return
	}
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		slog.Warn("invites", "venue", venueID, "err", err)
		return
	}
	for _, i := range is {
		if i.InvitedBy == email {
			_ = s.Store.DeleteInvite(context.WithoutCancel(ctx), venueID, i.ID)
		}
	}
}

// Invites lists a venue's invites, expired ones left out (and removed).
func (s *Service) Invites(ctx context.Context, venueID string) ([]store.Invite, error) {
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := []store.Invite{}
	for _, i := range is {
		if !s.Now().Before(i.ExpiresAt) {
			// kept a while after: their emails still count against the limits
			if s.Now().Sub(i.CreatedAt) > 48*time.Hour {
				_ = s.Store.DeleteInvite(ctx, venueID, i.ID)
			}
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

// WithdrawInvite ends an invite. The row stays (expired) for a while, so
// withdrawing and inviting again can't get around the email limits.
func (s *Service) WithdrawInvite(ctx context.Context, venueID, id string) error {
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		return err
	}
	for _, i := range is {
		if i.ID == id && s.Now().Before(i.ExpiresAt) {
			i.ExpiresAt = s.Now().UTC()
			return s.Store.PutInvite(ctx, i)
		}
	}
	return store.ErrNotFound
}

// AcceptInvites makes the user a member of every venue that invited
// their address (confirmed by the sign-in). Returns the venues joined.
// An existing membership keeps its role.
func (s *Service) AcceptInvites(ctx context.Context, userID, email string) ([]string, error) {
	email = ASCIILower(email)
	if userID == "" || email == "" || !IsASCII(email) {
		return nil, nil
	}
	is, err := s.Store.EmailInvites(ctx, email)
	if err != nil || len(is) == 0 {
		return nil, err
	}
	mine, err := s.Store.UserMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	var joined []string
	for _, i := range is {
		if i.Email != email { // exact, ASCII only
			continue
		}
		member := false
		for _, m := range mine {
			member = member || m.VenueID == i.VenueID
		}
		if s.Now().Before(i.ExpiresAt) && !member {
			if _, err := s.joinIfNew(ctx, i, userID); err != nil {
				return joined, err
			}
			joined = append(joined, i.VenueID)
			slog.Info("invite accepted", "venue", i.VenueID)
		}
		if err := s.Store.DeleteInvite(ctx, i.VenueID, i.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return joined, err
		}
	}
	return joined, nil
}

// joinIfNew adds the invited user unless they became a member meanwhile
// (an admin's direct add wins over the invite's role).
func (s *Service) joinIfNew(ctx context.Context, i store.Invite, userID string) (bool, error) {
	ms, err := s.Store.VenueMembers(ctx, i.VenueID)
	if err != nil {
		return false, err
	}
	for _, m := range ms {
		if m.UserID == userID {
			return false, nil
		}
	}
	if _, err := s.SetMember(ctx, i.VenueID, userID, i.Email, i.Role); err != nil {
		return false, err
	}
	return true, nil
}
