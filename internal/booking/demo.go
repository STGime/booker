package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// DemoKeep: how long a booking made on the demo venue stays before
// ResetDemo cancels it again (visitors of the marketing site try the
// widget there).
const DemoKeep = time.Hour

// ErrNotDemo: the venue has a team or a paid plan, so it is a real venue
// and must never be used (or reset) as the demo.
var ErrNotDemo = errors.New("this venue has a team or a paid plan: not usable as the demo")

// DemoSafe checks that a venue can serve as the demo: no members, not paid.
func (s *Service) DemoSafe(ctx context.Context, venueID string) error {
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return err
	}
	paid, err := s.Paid(ctx, venueID)
	if err != nil {
		return err
	}
	if len(ms) > 0 || paid {
		return fmt.Errorf("%w (%s)", ErrNotDemo, venueID)
	}
	return nil
}

// ResetDemo cancels the demo venue's bookings that were made more than
// DemoKeep ago, so the demo always has free times, and blanks what
// visitors typed in (name, email, phone, notes). It returns how many
// bookings it cancelled.
func (s *Service) ResetDemo(ctx context.Context, venueID string) (int, error) {
	if err := s.DemoSafe(ctx, venueID); err != nil {
		return 0, err
	}
	now := s.Now()
	bs, err := s.Store.Bookings(ctx, venueID, now.AddDate(0, 0, -2), store.AllTo)
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, b := range bs {
		if now.Sub(b.CreatedAt) < DemoKeep {
			continue
		}
		if b.Status != store.Cancelled {
			if b, err = s.CancelAs(ctx, b.ID, engine.Staff); err != nil {
				errs = append(errs, err)
				continue
			}
			n++
		}
		if b.Name != "" || b.Email != "" || b.Phone != "" || b.Notes != "" || b.GuestKey != "" || b.Fields != nil {
			b.Name, b.Email, b.Phone, b.Notes, b.GuestKey, b.Fields = "", "", "", "", "", nil
			if err := s.Store.UpdateBooking(ctx, b, "name", "email", "phone", "notes", "guest_key", "fields"); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return n, errors.Join(errs...)
}
