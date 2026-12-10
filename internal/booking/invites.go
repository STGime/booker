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

// Invite records (or renews) an invite for an address.
func (s *Service) Invite(ctx context.Context, venueID, email, role, by string) (store.Invite, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !engine.ValidEmail(email) {
		return store.Invite{}, fmt.Errorf("%w: invalid email", ErrInvalid)
	}
	if role = store.NormRole(role); role == "" {
		return store.Invite{}, ErrBadRole
	}
	is, err := s.Store.VenueInvites(ctx, venueID)
	if err != nil {
		return store.Invite{}, err
	}
	open := 0
	for _, i := range is {
		if i.Email != email && s.Now().Before(i.ExpiresAt) {
			open++
		}
	}
	if open >= MaxInvites {
		return store.Invite{}, ErrTooManyInvites
	}
	now := s.Now().UTC()
	i := store.Invite{ID: store.InviteID(venueID, email), VenueID: venueID, Email: email, EmailKey: store.InviteEmailKey(email),
		Role: role, InvitedBy: strings.ToLower(by), CreatedAt: now, ExpiresAt: now.Add(InviteTTL)}
	return i, s.Store.PutInvite(ctx, i)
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
			_ = s.Store.DeleteInvite(ctx, venueID, i.ID)
			continue
		}
		out = append(out, i)
	}
	return out, nil
}

// WithdrawInvite removes an invite.
func (s *Service) WithdrawInvite(ctx context.Context, venueID, id string) error {
	return s.Store.DeleteInvite(ctx, venueID, id)
}

// AcceptInvites makes the user a member of every venue that invited
// their address (confirmed by the sign-in). Returns the venues joined.
// An existing membership keeps its role.
func (s *Service) AcceptInvites(ctx context.Context, userID, email string) ([]string, error) {
	if userID == "" || email == "" {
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
		if !strings.EqualFold(i.Email, strings.TrimSpace(email)) {
			continue
		}
		member := false
		for _, m := range mine {
			member = member || m.VenueID == i.VenueID
		}
		if s.Now().Before(i.ExpiresAt) && !member {
			if _, err := s.SetMember(ctx, i.VenueID, userID, i.Email, i.Role); err != nil && !errors.Is(err, store.ErrNotFound) {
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
