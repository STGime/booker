package booking_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// flakyStore lets a test fail or interleave the hand-over step of a change.
type flakyStore struct {
	*store.Memory
	beforeReassign func() error
}

func (f *flakyStore) ReassignAllocations(ctx context.Context, from, to string, exp *time.Time) error {
	if f.beforeReassign != nil {
		hook := f.beforeReassign
		f.beforeReassign = nil
		if err := hook(); err != nil {
			return err
		}
	}
	return f.Memory.ReassignAllocations(ctx, from, to, exp)
}

// two services on one store: like two API instances (separate locks).
func twoInstances(t *testing.T, mut ...func(*engine.Venue)) (*booking.Service, *booking.Service, *flakyStore, *clock) {
	t.Helper()
	a, mem, c := setup(t, mut...)
	fs := &flakyStore{Memory: mem}
	a.Store = fs
	b := booking.New(fs)
	b.Now = c.now
	return a, b, fs, c
}

func held(t *testing.T, mem *store.Memory, id string) []store.Allocation {
	t.Helper()
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", at(0, 0).AddDate(0, 0, -7), at(0, 0).AddDate(1, 0, 0))
	var out []store.Allocation
	for _, a := range as {
		if a.BookingID == id {
			out = append(out, a)
		}
	}
	return out
}

func TestChangeHandOverFailureKeepsOldAllocations(t *testing.T) {
	s, _, fs, _ := twoInstances(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	fs.beforeReassign = func() error { return errors.New("network down") }
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Staff}); err == nil {
		t.Fatal("want error")
	}
	got, _ := fs.GetBooking(ctx, b.ID)
	as := held(t, fs.Memory, b.ID)
	if !got.Start.Equal(at(16, 0)) || len(as) != 1 || !as[0].Start.Equal(at(16, 0)) {
		t.Fatalf("old booking must be intact: %+v %+v", got, as)
	}
	all, _ := fs.Allocations(ctx, "schwarzlicht-insel", at(0, 0), at(23, 0))
	if len(all) != 1 {
		t.Fatalf("temporary rows must be removed: %+v", all)
	}
}

func TestChangeAbortsWhenCancelledOnOtherInstance(t *testing.T) {
	s, other, fs, _ := twoInstances(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].Policy = engine.Policy{}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.ConfirmPayment(ctx, b.ID, "tr_1")
	fs.Memory.BeforeInsertAllocations = func() {
		fs.Memory.BeforeInsertAllocations = nil
		// the other instance must wait for the change...
		if _, err := other.Cancel(ctx, b.ID); !errors.Is(err, booking.ErrBusy) {
			t.Errorf("cancel during change: want ErrBusy, got %v", err)
		}
		// ...and a writer that ignores the lock is still noticed
		cur, _ := fs.GetBooking(ctx, b.ID)
		cur.Status, cur.RefundDue = store.Cancelled, 5000
		_ = fs.DeleteBookingAllocations(ctx, b.ID)
		_ = fs.UpdateBooking(ctx, cur, store.StatusFields...)
	}
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(19, 0), Channel: engine.Staff}); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("want ErrWrongState, got %v", err)
	}
	got, _ := fs.GetBooking(ctx, b.ID)
	if got.Status != store.Cancelled || got.RefundDue != 5000 || len(held(t, fs.Memory, b.ID)) != 0 {
		t.Fatalf("cancellation must stand: %+v %+v", got, held(t, fs.Memory, b.ID))
	}
}

func TestConcurrentChangesOnTwoInstances(t *testing.T) {
	s, other, fs, _ := twoInstances(t)
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	// A has written and verified its rows for 20:00; before it hands them
	// over, B completes a change to 18:00.
	fs.beforeReassign = func() error {
		if _, err := other.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Staff}); !errors.Is(err, booking.ErrBusy) {
			t.Errorf("B: want ErrBusy, got %v", err)
		}
		return nil
	}
	_, errA := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(20, 0), Channel: engine.Staff})
	got, _ := fs.GetBooking(ctx, b.ID)
	as := held(t, fs.Memory, b.ID)
	if errA != nil || len(as) != 1 || !as[0].Start.Equal(got.Start) || !got.Start.Equal(at(20, 0)) {
		t.Fatalf("booking row and allocations must agree (A err %v): %+v %+v", errA, got, as)
	}
}

func TestGuestCannotMoveToWinBackRefund(t *testing.T) {
	s, _, c := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			v.Offers[i].Policy = engine.Policy{RefundUntil: 48 * 60}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	_, _ = s.ConfirmPayment(ctx, b.ID, "tr_1")
	c.set(at(16, 0).Add(-24 * time.Hour))
	if _, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(16, 0).AddDate(0, 0, 7), Channel: engine.Online}); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("want ErrTooLate, got %v", err)
	}
	// unpaid bookings can still be moved
	u, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(19, 0)))
	if _, err := s.Change(ctx, u.ID, booking.ChangeRequest{Start: at(20, 0), Channel: engine.Online}); err != nil {
		t.Fatal(err)
	}
}

func TestChangeToAfterMidnight(t *testing.T) {
	s, mem, _ := setup(t, func(v *engine.Venue) {
		v.Hours[time.Saturday] = []engine.Window{{From: 11 * 60, To: 26 * 60}}
	})
	b, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(22, 0)))
	if err != nil {
		t.Fatal(err)
	}
	midnight := at(0, 0).AddDate(0, 0, 1)
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: midnight, Channel: engine.Staff})
	if err != nil || nb.Date != sat || !nb.Start.Equal(midnight) {
		t.Fatalf("22:00 → 00:00: %+v %v", nb, err)
	}
	nb, err = s.Change(ctx, b.ID, booking.ChangeRequest{Start: midnight.Add(time.Hour), Channel: engine.Staff})
	if err != nil || nb.Date != sat {
		t.Fatalf("00:00 → 01:00: %+v %v", nb, err)
	}
	if as := held(t, mem, b.ID); len(as) != 1 || !as[0].Start.Equal(midnight.Add(time.Hour)) {
		t.Fatalf("allocations: %+v", as)
	}
}

func TestGuestChangeOfRequestOnlyNeedsApprovalAgain(t *testing.T) {
	s, _, _ := setup(t, func(v *engine.Venue) {
		for i := range v.Offers {
			if v.Offers[i].ID == "bowling" {
				v.Offers[i].RequestOnly = true
			}
		}
	})
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 4, 60, at(16, 0)))
	_, _ = s.ConfirmRequest(ctx, b.ID)
	nb, err := s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(20, 0), Guests: 8, Channel: engine.Online})
	if err != nil || nb.Status != store.Requested {
		t.Fatalf("%+v %v", nb, err)
	}
	// staff changes keep it confirmed
	_, _ = s.ConfirmRequest(ctx, b.ID)
	nb, _ = s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(19, 0), Channel: engine.Staff})
	if nb.Status != store.Confirmed {
		t.Fatalf("%+v", nb)
	}
}

// lostResponseStore applies a booking update but reports an error.
type lostResponseStore struct {
	*flakyStore
	fail bool
}

func (l *lostResponseStore) UpdateBooking(ctx context.Context, b store.Booking, fields ...string) error {
	err := l.flakyStore.UpdateBooking(ctx, b, fields...)
	if l.fail {
		l.fail = false
		return errors.New("timeout after write")
	}
	return err
}

func TestChangeWithLostUpdateResponseNeverDoubleBooks(t *testing.T) {
	s, _, fs, _ := twoInstances(t, lanesOnly(1))
	ls := &lostResponseStore{flakyStore: fs}
	s.Store = ls
	b, _ := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(16, 0)))
	ls.fail = true
	_, _ = s.Change(ctx, b.ID, booking.ChangeRequest{Start: at(18, 0), Channel: engine.Staff})
	got, _ := fs.GetBooking(ctx, b.ID)
	if !got.Start.Equal(at(18, 0)) {
		t.Fatalf("update was written: %+v", got)
	}
	// lane 1 at 18:00 must not be sellable
	if _, err := s.Book(ctx, "schwarzlicht-insel", req("bowling", 2, 60, at(18, 0))); !errors.Is(err, booking.ErrUnavailable) {
		t.Fatalf("lane at the new time was sold again: %v", err)
	}
}
