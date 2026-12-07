package booking_test

import (
	"errors"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Staff record what happened: seated, no-show, completed; and decline
// requests instead of cancelling them.
func TestBookingStages(t *testing.T) {
	s, _, c := setup(t)
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if err != nil {
		t.Fatal(err)
	}
	// the day before: too early for anything
	if _, err := s.SetStage(ctx, b.ID, store.StageSeated); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("seated a day early: %v", err)
	}
	c.set(at(15, 10)) // guests arrive early
	if _, err := s.SetStage(ctx, b.ID, store.StageNoShow); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("no-show before the start: %v", err)
	}
	got, err := s.SetStage(ctx, b.ID, store.StageSeated)
	if err != nil || got.Stage != store.StageSeated {
		t.Fatalf("seated: %+v %v", got, err)
	}
	if got, _ := s.Store.GetBooking(ctx, b.ID); got.Stage != store.StageSeated || got.Status != store.Confirmed {
		t.Fatalf("stored: %+v", got)
	}
	c.set(at(17, 5))
	if got, err := s.SetStage(ctx, b.ID, store.StageCompleted); err != nil || got.Stage != store.StageCompleted {
		t.Fatalf("completed: %+v %v", got, err)
	}
	if got, err := s.SetStage(ctx, b.ID, ""); err != nil || got.Stage != "" {
		t.Fatalf("undo: %+v %v", got, err)
	}
	if _, err := s.SetStage(ctx, b.ID, "eaten"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("unknown stage: %v", err)
	}
	// cancelling clears the stage; a cancelled booking can't be marked
	_, _ = s.SetStage(ctx, b.ID, store.StageNoShow)
	cb, _ := s.Cancel(ctx, b.ID)
	if cb.Stage != "" {
		t.Fatalf("cancelled keeps stage %q", cb.Stage)
	}
	if _, err := s.SetStage(ctx, b.ID, store.StageSeated); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("stage on a cancelled booking: %v", err)
	}
}

func TestDeclineRequest(t *testing.T) {
	s, _, _ := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "bowling" {
				v.Offers[i].RequestOnly = true
			}
		}
	})
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	if err != nil || b.Status != store.Requested {
		t.Fatalf("%+v %v", b, err)
	}
	d, err := s.Decline(ctx, b.ID)
	if err != nil || d.Status != store.Cancelled || d.Stage != store.StageDeclined {
		t.Fatalf("declined: %+v %v", d, err)
	}
	// the lanes are free again
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 36, 60, at(16, 0))); err != nil {
		t.Fatalf("lanes still held: %v", err)
	}
	// only requests can be declined
	ok, _ := s.Book(ctx, "schwarzlicht-insel", booking.Request{OfferID: "minigolf", Guests: 2, Date: "2026-12-05", Duration: 45, Start: at(15, 0), Name: "A", Phone: "1", Channel: engine.Staff})
	if _, err := s.Decline(ctx, ok.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("declined a confirmed booking: %v", err)
	}
	// restoring a declined request clears the stage
	r, err := s.Restore(ctx, b.ID)
	if err == nil && r.Stage != "" {
		t.Fatalf("restored keeps stage %q", r.Stage)
	}
}

func TestStageClearedWhenMovedAndDeclineRetry(t *testing.T) {
	s, _, c := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "minigolf" {
				v.Offers[i].RequestOnly = true
			}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	c.set(at(16, 30))
	if _, err := s.SetStage(ctx, b.ID, store.StageNoShow); err != nil {
		t.Fatal(err)
	}
	// rebooked for later: no longer a no-show
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(20, 0), Channel: engine.Staff})
	if err != nil || nb.Stage != "" {
		t.Fatalf("moved: %+v %v", nb, err)
	}
	if got, _ := s.Store.GetBooking(ctx, b.ID); got.Stage != "" {
		t.Fatalf("stored stage %q", got.Stage)
	}
	// a request cancelled by staff counts as declined; a retried decline is fine
	r, err := s.Book(ctx, "schwarzlicht-insel", req("minigolf", 2, 45, at(18, 0)))
	if err != nil || r.Status != store.Requested {
		t.Fatalf("%+v %v", r, err)
	}
	cr, _ := s.Cancel(ctx, r.ID)
	if cr.Stage != store.StageDeclined {
		t.Fatalf("staff cancel of a request: %q", cr.Stage)
	}
	if again, err := s.Decline(ctx, r.ID); err != nil || again.Stage != store.StageDeclined {
		t.Fatalf("retried decline: %+v %v", again, err)
	}
}
