package booking

import (
	"context"
	"errors"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// DemoKeep: how long a booking made on the demo venue stays before
// ResetDemo cancels it again (visitors of the marketing site try the
// widget there).
const DemoKeep = time.Hour

// ResetDemo cancels the demo venue's bookings that were made more than
// DemoKeep ago, so the demo always has free times. It returns how many.
func (s *Service) ResetDemo(ctx context.Context, venueID string) (int, error) {
	now := s.Now()
	bs, err := s.Store.Bookings(ctx, venueID, now.AddDate(0, 0, -2), now.AddDate(1, 1, 0))
	if err != nil {
		return 0, err
	}
	n := 0
	var errs []error
	for _, b := range bs {
		if b.Status == store.Cancelled || now.Sub(b.CreatedAt) < DemoKeep {
			continue
		}
		if _, err := s.CancelAs(ctx, b.ID, engine.Staff); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}
