package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// Audit actions (the admin translates them).
const (
	AuditCreated          = "created"
	AuditBookedOnline     = "booked_online"
	AuditChanged          = "changed"
	AuditCancelled        = "cancelled"
	AuditDeclined         = "declined"
	AuditConfirmed        = "confirmed"
	AuditPaid             = "paid"
	AuditTransferChosen   = "transfer_chosen"
	AuditTransferReceived = "transfer_received"
	AuditTransferMissed   = "transfer_missed"
	AuditFields           = "fields"
	AuditNoShow           = "no_show"
	AuditNoShowUndone     = "no_show_undone"
)

// actor: who is acting in this request — the signed-in person's email, an
// API key, the demo, or (no one signed in) the guest or the system.
func actor(ctx context.Context, by engine.Channel) string {
	p, ok := ctx.Value(ctxKey{}).(principal)
	switch {
	case ok && p.Key != nil:
		return "API key " + p.Key.Name
	case ok && p.Email != "":
		return p.Email
	case ok && p.DemoVenue != "":
		return "demo"
	case ok && p.Dev:
		return "admin token"
	case by == engine.Online:
		return "guest"
	}
	return "system"
}

// auditAction: the audit action for a booking event.
func auditAction(ev notify.Event, b store.Booking, by engine.Channel, before store.Status) string {
	switch ev {
	case notify.Booked, notify.SeriesBooked:
		if by == engine.Online {
			return AuditBookedOnline
		}
		return AuditCreated
	case notify.Paid:
		if b.PaymentID == "transfer" {
			return AuditTransferReceived
		}
		return AuditPaid
	case notify.Accepted:
		return AuditConfirmed
	case notify.Changed, notify.SeriesChanged:
		return AuditChanged
	case notify.Cancelled, notify.SeriesCancelled:
		if before == store.Cancelled {
			return ""
		}
		if b.Stage == store.StageDeclined {
			return AuditDeclined
		}
		return AuditCancelled
	case notify.TransferChosen:
		return AuditTransferChosen
	}
	return ""
}

// auditDetail: the booking after the change, without guest data.
func auditDetail(b store.Booking) string {
	d, _ := json.Marshal(map[string]any{"date": b.Date, "start": b.Start, "end": b.End, "guests": b.Guests, "status": b.Status})
	return string(d)
}

// audit records what someone did to a booking (in the background, like
// emails; a failure is logged, never the caller's problem).
func (a *API) audit(ctx context.Context, action, who string, b store.Booking) {
	if action == "" || b.ID == "" {
		return
	}
	// ids start with the wall clock, so entries of the same moment keep
	// their order
	var id [6]byte
	_, _ = rand.Read(id[:])
	e := store.AuditEntry{ID: fmt.Sprintf("%016x", time.Now().UnixNano()) + hex.EncodeToString(id[:]), VenueID: b.VenueID, BookingID: b.ID, At: a.svc.Now().UTC(),
		Actor: who, Action: action, Detail: auditDetail(b)}
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if err := a.svc.Store.InsertAudit(c, e); err != nil {
			slog.Warn("audit", "booking", b.ID, "action", action, "err", err)
		}
	}()
}

// auditIDs records an action on several bookings by id (series).
func (a *API) auditIDs(ctx context.Context, action, who string, ids ...string) {
	for _, id := range ids {
		b, err := a.svc.Store.GetBooking(ctx, id)
		if err == nil {
			a.audit(ctx, action, who, b)
		}
	}
}

// bookingHistory: who did what on a booking, oldest first.
func (a *API) bookingHistory(w http.ResponseWriter, r *http.Request) {
	b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	es, err := a.svc.Store.BookingAudit(r.Context(), b.VenueID, b.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"history": es})
}
