package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// TransferInfo: what a guest needs to pay a deposit by bank transfer.
type TransferInfo struct {
	Holder string    `json:"holder"`
	IBAN   string    `json:"iban"`
	BIC    string    `json:"bic,omitempty"`
	Bank   string    `json:"bank,omitempty"`
	Amount int64     `json:"amount"`
	Due    time.Time `json:"due"`
	// Reference: what the guest writes on the transfer.
	Reference string `json:"reference"`
	// Chosen: the guest chose the transfer (the booking stays reserved).
	Chosen bool `json:"chosen"`
}

// Transfer is the bank transfer a guest can choose (or chose) for b, or nil
// when it isn't offered: only online bookings awaiting their deposit, for
// offers that allow it, starting a day after the transfer is due.
func (s *Service) Transfer(ctx context.Context, b store.Booking) *TransferInfo {
	if b.Status != store.PendingPayment || b.Channel != engine.Online {
		return nil
	}
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return nil
	}
	v := e.Venue()
	o, ok := e.Offer(b.OfferID)
	chosen := b.PayMethod == store.PayTransfer
	if !v.Transfer.HasAccount() || !ok || (!chosen && !v.TransferOffered(o, b.CreatedAt, b.Start)) {
		return nil
	}
	if !chosen && (b.HoldExpires == nil || !b.HoldExpires.After(s.Now())) {
		return nil // the hold ran out: nothing left to choose
	}
	due := v.TransferDue(b.CreatedAt)
	if b.TransferDue != nil {
		due = *b.TransferDue
	}
	t := v.Transfer
	return &TransferInfo{Holder: t.Holder, IBAN: t.IBANGroups(), BIC: t.BIC, Bank: t.Bank, Amount: b.Deposit, Due: due,
		Reference: Reference(b.ID), Chosen: chosen}
}

// Reference: a booking's short reference for guests (emails, transfers).
func Reference(id string) string {
	if len(id) > 8 {
		id = id[:8]
	}
	return strings.ToUpper(id)
}

// ChooseTransfer: the guest pays the deposit by bank transfer. The hold
// becomes a reservation until the transfer is due (its resources stay
// taken); staff confirm it when the money arrives (TransferReceived).
func (s *Service) ChooseTransfer(ctx context.Context, bookingID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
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
	if b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer {
		return b, nil // chosen before
	}
	if b.Status != store.PendingPayment {
		return b, ErrWrongState
	}
	// a margin: once the hold runs out, its lanes may be sold; turning it
	// into a reservation must finish well before that
	if b.HoldExpires == nil || b.HoldExpires.Sub(s.Now()) < TransferMargin {
		return b, ErrTooLate
	}
	info := s.Transfer(ctx, b)
	if info == nil {
		return b, fmt.Errorf("%w: bank transfer is not available for this booking", ErrInvalid)
	}
	if err := s.transferRoom(ctx, b.VenueID, b.Email, b.GuestKey); err != nil {
		return b, err
	}
	if err := s.Store.ClearExpiry(ctx, b.ID); err != nil {
		return b, err
	}
	due := info.Due
	b.HoldExpires, b.PayMethod, b.TransferDue = nil, store.PayTransfer, &due
	if err := s.Store.UpdateBooking(ctx, b, append([]string{"hold_expires_at"}, store.TransferFields...)...); err != nil {
		return b, err
	}
	s.guestsChanged(b.VenueID)
	return b, nil
}

// TransferMargin: the hold time that must be left to choose a transfer.
const TransferMargin = 2 * time.Minute

// MaxOpenTransfers: bookings one guest may have awaiting a transfer.
const MaxOpenTransfers = 2

// transferWindow: the bookings that can await a transfer start between
// two days ago and MaxTransferAheadDays plus the longest payment time
// from now.
func (s *Service) transferWindow() (time.Time, time.Time) {
	now := s.Now()
	return now.Add(-48 * time.Hour), now.AddDate(0, 0, engine.MaxTransferAheadDays+engine.MaxPayWithinDays+1)
}

// openTransfers: the venue's bookings awaiting a transfer.
func (s *Service) openTransfers(ctx context.Context, venueID string) ([]store.Booking, error) {
	from, to := s.transferWindow()
	bs, err := s.Store.Bookings(ctx, venueID, from, to)
	if err != nil {
		return nil, err
	}
	var out []store.Booking
	for _, b := range bs {
		if b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer {
			out = append(out, b)
		}
	}
	return out, nil
}

// ErrTransfersOutstanding: the bank account can't be removed while
// bookings await a transfer to it.
var ErrTransfersOutstanding = errors.New("bookings are awaiting a bank transfer to this account")

// TransferReceived: staff saw the transfer arrive; the booking is confirmed.
func (s *Service) TransferReceived(ctx context.Context, bookingID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	if b.Status == store.Confirmed && b.PaymentID == "transfer" {
		return b, nil
	}
	if b.Status != store.PendingPayment || b.PayMethod != store.PayTransfer {
		return b, ErrWrongState
	}
	return s.ConfirmPayment(ctx, bookingID, "transfer")
}

// DueTransfers: a venue's outstanding transfers that need something now:
// a reminder (RemindAfterDays after booking, once, before the due date)
// or, when the venue cancels missed transfers, those past their due date.
func (s *Service) DueTransfers(ctx context.Context, venueID string) (remind, missed []store.Booking, err error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, nil, err
	}
	v := e.Venue()
	if !v.Transfer.HasAccount() {
		return nil, nil, nil
	}
	now := s.Now()
	bs, err := s.openTransfers(ctx, venueID)
	if err != nil {
		return nil, nil, err
	}
	t := v.Transfer
	for _, b := range bs {
		if b.TransferDue == nil {
			continue
		}
		switch {
		case !now.Before(*b.TransferDue):
			if t.OnMissed == engine.MissedCancel {
				missed = append(missed, b)
			}
		case t.RemindAfterDays > 0 && b.TransferReminded == nil && !now.Before(b.CreatedAt.AddDate(0, 0, t.RemindAfterDays)):
			remind = append(remind, b)
		}
	}
	return remind, missed, nil
}

// TransferReminded records that the reminder went out.
func (s *Service) TransferReminded(ctx context.Context, b store.Booking) error {
	now := s.Now()
	b.TransferReminded = &now
	return s.Store.UpdateBooking(ctx, b, "transfer_reminded_at")
}

// CancelMissedTransfer cancels a booking whose transfer didn't arrive by
// its due date (checked again under the booking's lock: staff may have
// marked it paid meanwhile). It returns the status before (Cancelled =
// nothing changed).
func (s *Service) CancelMissedTransfer(ctx context.Context, bookingID string) (store.Booking, store.Status, error) {
	var before store.Status
	b, err := s.cancel(ctx, bookingID, engine.Staff, &before, false, func(b store.Booking) error {
		if b.Status == store.Cancelled {
			return nil
		}
		if b.Status != store.PendingPayment || b.PayMethod != store.PayTransfer || b.TransferDue == nil || s.Now().Before(*b.TransferDue) {
			return ErrWrongState
		}
		return nil
	})
	return b, before, err
}

// transferRoom: unpaid reservations hold lanes for days, so a guest has
// only a few open at once.
func (s *Service) transferRoom(ctx context.Context, venueID, email, guestKey string) error {
	open, err := s.openTransfers(ctx, venueID)
	if err != nil {
		return err
	}
	n := 0
	for _, o := range open {
		if o.GuestKey == guestKey || email != "" && strings.EqualFold(o.Email, email) {
			n++
		}
	}
	if n >= MaxOpenTransfers {
		return fmt.Errorf("%w: at most %d bookings awaiting a transfer per guest", ErrRateLimited, MaxOpenTransfers)
	}
	return nil
}

// RefPrefix: the id prefix a reference a guest reads out or types stands
// for ("E6EAE1E4", "#e6ea e1e4", "E6EA-E1E4" → "e6eae1e4"); "" if it
// can't be one.
func RefPrefix(ref string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(ref)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '#' || r == '.':
		default:
			return ""
		}
	}
	if !store.IDPrefixOK(b.String()) {
		return ""
	}
	return b.String()
}

// FindByReference: the venue's bookings with this reference (any status,
// at most 20; usually one).
func (s *Service) FindByReference(ctx context.Context, venueID, ref string) ([]store.Booking, error) {
	p := RefPrefix(ref)
	if p == "" {
		return nil, fmt.Errorf("%w: a booking reference has 4 to 24 letters and digits", ErrInvalid)
	}
	bs, err := s.Store.BookingsByIDPrefix(ctx, venueID, p)
	if len(bs) > 20 {
		bs = bs[:20]
	}
	return bs, err
}
