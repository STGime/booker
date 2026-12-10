package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webhook"
)

// chooseTransfer: the guest pays the deposit by bank transfer (manage
// token); the booking is reserved and the bank details go out by email.
func (a *API) chooseTransfer(w http.ResponseWriter, r *http.Request) {
	b, err := a.guestBooking(r)
	if errors.Is(err, store.ErrNotFound) {
		err = booking.ErrForbidden
	}
	if err != nil {
		fail(w, err)
		return
	}
	already := b.PayMethod == store.PayTransfer
	if b, err = a.svc.ChooseTransfer(r.Context(), b.ID); err != nil {
		fail(w, err)
		return
	}
	if !already {
		a.notify(r.Context(), notify.TransferChosen, b, engine.Online, store.PendingPayment, true)
	}
	writeJSON(w, 200, a.guestView(r.Context(), b, false))
}

// transferReceived: staff saw the guest's transfer arrive.
func (a *API) transferReceived(w http.ResponseWriter, r *http.Request) {
	before, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	b, err := a.svc.TransferReceived(r.Context(), before.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if before.Status == store.PendingPayment {
		a.notify(r.Context(), notify.Paid, b, engine.Staff, before.Status, emailGuest(r))
	}
	writeJSON(w, 200, staffView(b))
}

// transfers: reminders for outstanding bank transfers and, where the venue
// wants it, cancelling those past their due date. Each venue is looked at
// once an hour at most (it reads a year of bookings).
func (a *API) transfers(ctx context.Context) (errs []error) {
	ids, err := a.svc.Store.VenueIDs(ctx)
	if err != nil {
		return []error{err}
	}
	now := a.svc.Now()
	hour := now.UTC().Truncate(time.Hour)
	for _, vid := range ids {
		e, err := a.svc.Engine(ctx, vid)
		if err != nil || !e.Venue().Transfer.HasAccount() {
			continue
		}
		if ok, err := a.svc.Store.ClaimOnce(ctx, fmt.Sprintf("transfers-%s-%d", vid, hour.Unix()), hour.Add(2*time.Hour)); err != nil {
			errs = append(errs, fmt.Errorf("%s: transfers: %w", vid, err))
			continue
		} else if !ok {
			continue // looked at this hour already
		}
		remind, missed, err := a.svc.DueTransfers(ctx, vid)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: transfers: %w", vid, err))
			continue
		}
		n := a.cfg.Notifier
		for _, b := range remind {
			if n != nil && engine.ValidEmail(b.Email) {
				if _, err := n.Send(ctx, b, "transfer_reminder", "trem-"+b.ID); err != nil &&
					!errors.Is(err, store.ErrConflict) && !errors.Is(err, notify.ErrSkipped) && !errors.Is(err, notify.ErrNotPaid) {
					slog.Warn("transfer reminder", "booking", b.ID, "err", err)
					continue // try again next hour
				}
			}
			if err := a.svc.TransferReminded(ctx, b); err != nil {
				errs = append(errs, fmt.Errorf("%s: transfer reminded: %w", b.ID, err))
			}
		}
		for _, b := range missed {
			got, before, err := a.svc.CancelMissedTransfer(ctx, b.ID)
			if errors.Is(err, booking.ErrWrongState) {
				continue // paid or changed meanwhile
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: cancel missed transfer: %w", b.ID, err))
				continue
			}
			if before == store.Cancelled {
				continue
			}
			a.fireHooks(ctx, vid, webhook.Cancelled, got.ID)
			a.audit(ctx, AuditTransferMissed, "system", got)
			if n != nil && engine.ValidEmail(got.Email) {
				if _, err := n.Send(ctx, got, "transfer_cancelled", "tcan-"+got.ID); err != nil &&
					!errors.Is(err, store.ErrConflict) && !errors.Is(err, notify.ErrSkipped) && !errors.Is(err, notify.ErrNotPaid) {
					slog.Warn("transfer cancelled email", "booking", got.ID, "err", err)
				}
			}
		}
	}
	return errs
}
