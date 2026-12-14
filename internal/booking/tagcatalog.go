package booking

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// The venue's guest tags as a list of their own (CentralPlanner's API
// creates, renames and deletes tags): tags in use come from the guests,
// and the venue keeps tags nobody has yet (engine.Venue.GuestTags).

// cleanTag: one tag, trimmed and checked.
func cleanTag(name string) (string, error) {
	ts, err := cleanTags([]string{name})
	if err != nil {
		return "", err
	}
	if len(ts) == 0 {
		return "", fmt.Errorf("%w: a tag needs a name", ErrInvalid)
	}
	return ts[0], nil
}

// AddVenueTag keeps a tag for the venue's guests; a tag that exists already
// (ignoring case) is returned in its spelling.
func (s *Service) AddVenueTag(ctx context.Context, venueID, name string) (string, error) {
	name, err := cleanTag(name)
	if err != nil {
		return "", err
	}
	ts, err := s.GuestTags(ctx, venueID)
	if err != nil {
		return "", err
	}
	for _, t := range ts {
		if strings.EqualFold(t.Tag, name) {
			return t.Tag, nil
		}
	}
	err = s.changeVenueTags(ctx, venueID, func(tags []string) ([]string, error) {
		if len(tags) >= engine.MaxVenueTags {
			return nil, fmt.Errorf("%w: at most %d tags", ErrInvalid, engine.MaxVenueTags)
		}
		return append(tags, name), nil
	})
	return name, err
}

// RenameTag renames a tag on every guest who has it (a guest who has both
// keeps one) and in the venue's list.
func (s *Service) RenameTag(ctx context.Context, venueID, from, to string) (string, error) {
	to, err := cleanTag(to)
	if err != nil {
		return "", err
	}
	found, err := s.retag(ctx, venueID, from, to)
	if err != nil {
		return "", err
	}
	err = s.changeVenueTags(ctx, venueID, func(tags []string) ([]string, error) {
		i := slices.IndexFunc(tags, func(t string) bool { return strings.EqualFold(t, from) })
		if i >= 0 {
			found = true
			tags = slices.Delete(tags, i, i+1)
			if !slices.ContainsFunc(tags, func(t string) bool { return strings.EqualFold(t, to) }) {
				tags = slices.Insert(tags, i, to)
			}
		}
		return tags, nil
	})
	if err == nil && !found {
		err = store.ErrNotFound
	}
	return to, err
}

// DeleteTag takes a tag off every guest and out of the venue's list.
func (s *Service) DeleteTag(ctx context.Context, venueID, name string) error {
	found, err := s.retag(ctx, venueID, name, "")
	if err != nil {
		return err
	}
	err = s.changeVenueTags(ctx, venueID, func(tags []string) ([]string, error) {
		n := len(tags)
		tags = slices.DeleteFunc(tags, func(t string) bool { return strings.EqualFold(t, name) })
		found = found || len(tags) != n
		return tags, nil
	})
	if err == nil && !found {
		err = store.ErrNotFound
	}
	return err
}

// retag replaces (to == "": removes) a tag on every guest who has it.
func (s *Service) retag(ctx context.Context, venueID, from, to string) (bool, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return false, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	s.guestsChanged(venueID) // read the notes as they are now
	notes, _, err := s.listNotes(ctx, venueID)
	if err != nil {
		return false, err
	}
	found := false
	defer s.guestsChanged(venueID)
	for _, n := range notes {
		if n.Profile == nil || !slices.ContainsFunc(n.Profile.Tags, func(t string) bool { return strings.EqualFold(t, from) }) {
			continue
		}
		found = true
		p := n.Profile.Clone()
		var tags []string
		for _, t := range p.Tags {
			if strings.EqualFold(t, from) {
				t = to
			}
			if t != "" && !slices.ContainsFunc(tags, func(x string) bool { return strings.EqualFold(x, t) }) {
				tags = append(tags, t)
			}
		}
		p.Tags = tags
		n.Profile, n.UpdatedAt = &p, s.Now()
		if n.Profile.Empty() {
			n.Profile = nil
		}
		if n.Profile == nil && n.Note == "" {
			err = s.Store.DeleteGuestNote(ctx, venueID, n.Key)
		} else {
			err = s.Store.PutGuestNote(ctx, n)
		}
		if err != nil {
			return found, err
		}
	}
	return found, nil
}

// changeVenueTags changes the venue's own tag list (nothing stored when it
// stays the same).
func (s *Service) changeVenueTags(ctx context.Context, venueID string, change func([]string) ([]string, error)) error {
	v, err := s.Store.GetVenue(ctx, venueID)
	if err != nil {
		return err
	}
	before := slices.Clone(v.GuestTags)
	tags, err := change(slices.Clone(v.GuestTags))
	if err != nil {
		return err
	}
	if slices.Equal(tags, before) {
		return nil
	}
	v.GuestTags = tags
	if len(tags) == 0 {
		v.GuestTags = nil
	}
	_, err = s.UpdateVenue(ctx, v, false)
	return err
}
