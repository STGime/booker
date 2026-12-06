package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// A guest is not a stored record: it is everyone's bookings grouped by
// email (or, without one, phone number). Only staff notes are stored. This
// keeps one source of truth and makes GDPR deletion simple.

// How far back and ahead the guest list looks.
const (
	guestHistory = 5 * 365 * 24 * time.Hour
	guestFuture  = 2 * 365 * 24 * time.Hour
	// MaxGuestNote limits staff notes.
	MaxGuestNote = 2000
)

// ErrFutureBookings: a guest's data can't be deleted while they still have
// upcoming bookings (cancel those first).
var ErrFutureBookings = errors.New("the guest has upcoming bookings")

// GuestKey identifies a guest within a venue: a hash of the normalised
// email, else of the phone digits, else of the booking (walk-ins without
// contact details stay single bookings). Hashes keep contact data out of
// URLs and ids.
func GuestKey(b store.Booking) string {
	id := ""
	if e := strings.ToLower(strings.TrimSpace(b.Email)); e != "" {
		id = "e:" + e
	} else if p := digits(b.Phone); len(p) >= 5 {
		id = "p:" + p
	} else {
		id = "b:" + b.ID
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:12])
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	// +49 30 … and 030 … are the same number: compare without the
	// country code / leading zero
	out := strings.TrimPrefix(b.String(), "49")
	return strings.TrimLeft(out, "0")
}

// Guest is a summary of one guest's bookings at a venue.
type Guest struct {
	Key       string     `json:"key"`
	Name      string     `json:"name"`
	Email     string     `json:"email,omitempty"`
	Phone     string     `json:"phone,omitempty"`
	Visits    int        `json:"visits"`    // past bookings that took place
	Upcoming  int        `json:"upcoming"`  // future active bookings
	Cancelled int        `json:"cancelled"` // cancelled bookings
	Spent     int64      `json:"spent"`     // price of past visits (cents)
	LastVisit *time.Time `json:"lastVisit,omitempty"`
	NextVisit *time.Time `json:"nextVisit,omitempty"`
	Note      string     `json:"note,omitempty"`
}

func (s *Service) venueBookings(ctx context.Context, venueID string) ([]store.Booking, error) {
	now := s.Now()
	return s.Store.Bookings(ctx, venueID, now.Add(-guestHistory), now.Add(guestFuture))
}

// active: confirmed, requested, or pending payment with a live hold.
func active(b store.Booking, now time.Time) bool {
	switch b.Status {
	case store.Cancelled:
		return false
	case store.PendingPayment:
		return b.HoldExpires == nil || b.HoldExpires.After(now)
	}
	return true
}

func summarize(key string, bs []store.Booking, now time.Time) Guest {
	g := Guest{Key: key}
	sort.Slice(bs, func(i, j int) bool { return bs[i].Start.Before(bs[j].Start) })
	for _, b := range bs {
		// the latest contact details win
		if b.Name != "" {
			g.Name = b.Name
		}
		if b.Email != "" {
			g.Email = b.Email
		}
		if b.Phone != "" {
			g.Phone = b.Phone
		}
		switch {
		case b.Status == store.Cancelled:
			g.Cancelled++
		case !active(b, now):
		case b.Start.Before(now):
			g.Visits++
			g.Spent += b.Price
			t := b.Start
			g.LastVisit = &t
		default:
			g.Upcoming++
			if g.NextVisit == nil {
				t := b.Start
				g.NextVisit = &t
			}
		}
	}
	return g
}

func groupByGuest(bs []store.Booking) map[string][]store.Booking {
	out := map[string][]store.Booking{}
	for _, b := range bs {
		k := GuestKey(b)
		out[k] = append(out[k], b)
	}
	return out
}

// Guests lists a venue's guests, most recently seen first, optionally
// filtered by a search over name, email and phone.
func (s *Service) Guests(ctx context.Context, venueID, q string, limit int) ([]Guest, error) {
	bs, err := s.venueBookings(ctx, venueID)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	q = strings.ToLower(strings.TrimSpace(q))
	qd := digits(q)
	var out []Guest
	for k, list := range groupByGuest(bs) {
		g := summarize(k, list, now)
		if q != "" && !strings.Contains(strings.ToLower(g.Name), q) && !strings.Contains(strings.ToLower(g.Email), q) &&
			!(len(qd) >= 3 && strings.Contains(digits(g.Phone), qd)) {
			continue
		}
		out = append(out, g)
	}
	seen := func(g Guest) time.Time {
		if g.NextVisit != nil {
			return *g.NextVisit
		}
		if g.LastVisit != nil {
			return *g.LastVisit
		}
		return time.Time{}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := seen(out[i]), seen(out[j])
		if !a.Equal(b) {
			return a.After(b)
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// GuestDetail returns a guest's summary, note and all their bookings
// (newest first).
func (s *Service) GuestDetail(ctx context.Context, venueID, key string) (Guest, []store.Booking, error) {
	bs, err := s.venueBookings(ctx, venueID)
	if err != nil {
		return Guest{}, nil, err
	}
	list := groupByGuest(bs)[key]
	if len(list) == 0 {
		return Guest{}, nil, store.ErrNotFound
	}
	g := summarize(key, list, s.Now())
	if n, err := s.Store.GetGuestNote(ctx, venueID, key); err == nil {
		g.Note = n.Note
	} else if !errors.Is(err, store.ErrNotFound) {
		return g, nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Start.After(list[j].Start) })
	return g, list, nil
}

// SetGuestNote stores (or with an empty note removes) the staff note.
func (s *Service) SetGuestNote(ctx context.Context, venueID, key, note string) error {
	if _, _, err := s.GuestDetail(ctx, venueID, key); err != nil {
		return err
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > MaxGuestNote {
		return fmt.Errorf("%w: note longer than %d characters", ErrInvalid, MaxGuestNote)
	}
	if note == "" {
		return s.Store.DeleteGuestNote(ctx, venueID, key)
	}
	return s.Store.PutGuestNote(ctx, store.GuestNote{VenueID: venueID, Key: key, Note: note, UpdatedAt: s.Now()})
}

// GuestExport is everything stored about a guest (GDPR art. 15/20).
type GuestExport struct {
	Venue    string          `json:"venue"`
	Exported time.Time       `json:"exported"`
	Guest    Guest           `json:"guest"`
	Bookings []store.Booking `json:"bookings"`
}

func (s *Service) ExportGuest(ctx context.Context, venueID, key string) (GuestExport, error) {
	g, bs, err := s.GuestDetail(ctx, venueID, key)
	if err != nil {
		return GuestExport{}, err
	}
	for i := range bs {
		bs[i].ManageToken = "" // a secret, not personal data
	}
	return GuestExport{Venue: venueID, Exported: s.Now(), Guest: g, Bookings: bs}, nil
}

// ForgetGuest erases a guest's personal data (GDPR art. 17): name, email,
// phone and notes are removed from all their bookings, and the staff note
// is deleted. The bookings themselves stay (anonymous) for the venue's
// numbers. Refused while the guest has upcoming bookings.
func (s *Service) ForgetGuest(ctx context.Context, venueID, key string) (int, error) {
	_, bs, err := s.GuestDetail(ctx, venueID, key)
	if err != nil {
		return 0, err
	}
	now := s.Now()
	for _, b := range bs {
		if active(b, now) && b.End.After(now) {
			return 0, ErrFutureBookings
		}
	}
	for _, b := range bs {
		b.Name, b.Email, b.Phone, b.Notes = "", "", "", ""
		if err := s.Store.UpdateBooking(ctx, b, "name", "email", "phone", "notes"); err != nil {
			return 0, err
		}
	}
	if err := s.Store.DeleteGuestNote(ctx, venueID, key); err != nil {
		return 0, err
	}
	return len(bs), nil
}

// Restore brings a cancelled booking back if its time is still free and in
// the future (staff undo). It is confirmed again; a refund that was due is
// cleared.
func (s *Service) Restore(ctx context.Context, bookingID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	from, to, err := dayRange(e, b.Date)
	if err != nil {
		return b, err
	}
	unlock := s.lock(b.VenueID)
	defer unlock()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	now := s.Now()
	if b.Status != store.Cancelled || !b.Start.After(now) {
		return b, ErrWrongState
	}
	q := engine.Query{OfferID: b.OfferID, Guests: b.Guests, Date: b.Date, Duration: b.Duration, Channel: engine.Staff, Now: now}
	occ, err := s.occupancy(ctx, b.VenueID, from, to, "")
	if err != nil {
		return b, err
	}
	opt, err := e.Check(q, b.Start, occ)
	if err != nil {
		return b, err
	}
	if err := s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, nil, from, to); err != nil {
		return b, err
	}
	b.Status, b.HoldExpires, b.RefundDue = store.Confirmed, nil, 0
	if err := s.Store.UpdateBooking(context.WithoutCancel(ctx), b, store.StatusFields...); err != nil {
		_ = s.Store.DeleteBookingAllocations(context.WithoutCancel(ctx), b.ID)
		return b, err
	}
	return b, nil
}
