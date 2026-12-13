package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webhook"
)

// Webhook management (admin people only, like API keys: a key that could
// add an endpoint would get a lasting copy of every future booking).

// WebhookView is a webhook without its secret.
type WebhookView struct {
	ID          string    `json:"id"`
	URL         string    `json:"url"`
	Events      []string  `json:"events"`
	Description string    `json:"description,omitempty"`
	Disabled    bool      `json:"disabled"`
	CreatedBy   string    `json:"createdBy,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	// Secret: only when created or rotated.
	Secret string `json:"secret,omitempty"`
}

func viewHook(w store.Webhook, withSecret bool) WebhookView {
	v := WebhookView{ID: w.ID, URL: w.URL, Events: w.Events, Description: w.Description, Disabled: w.Disabled, CreatedBy: w.CreatedBy, CreatedAt: w.CreatedAt}
	if withSecret {
		v.Secret = w.Secret
	}
	return v
}

func (a *API) hooks(w http.ResponseWriter) (*webhook.Service, bool) {
	if a.cfg.Webhooks == nil {
		writeJSON(w, 404, apiError{Code: "not_found", Message: "webhooks are off on this server"})
		return nil, false
	}
	return a.cfg.Webhooks, true
}

func (a *API) listWebhooks(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	ws, err := h.Store.Webhooks(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]WebhookView, len(ws))
	for i, x := range ws {
		out[i] = viewHook(x, false)
	}
	writeJSON(w, 200, map[string]any{"webhooks": out, "events": webhook.Events})
}

func (a *API) createWebhook(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	if err := a.svc.NeedFeature(r.Context(), r.PathValue("venue"), booking.FeatureWebhooks); err != nil {
		fail(w, err)
		return
	}
	var in webhook.Input
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	x, err := h.Create(r.Context(), r.PathValue("venue"), who(r).Email, in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, viewHook(x, true))
}

func (a *API) updateWebhook(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	if err := a.svc.NeedFeature(r.Context(), r.PathValue("venue"), booking.FeatureWebhooks); err != nil {
		fail(w, err)
		return
	}
	var in webhook.Input
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	x, err := h.Update(r.Context(), r.PathValue("venue"), r.PathValue("id"), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, viewHook(x, false))
}

func (a *API) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	if err := h.Delete(r.Context(), r.PathValue("venue"), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) rotateWebhook(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	if err := a.svc.NeedFeature(r.Context(), r.PathValue("venue"), booking.FeatureWebhooks); err != nil {
		fail(w, err)
		return
	}
	x, err := h.RotateSecret(r.Context(), r.PathValue("venue"), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, viewHook(x, true))
}

func (a *API) testWebhook(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	if err := a.svc.NeedFeature(r.Context(), r.PathValue("venue"), booking.FeatureWebhooks); err != nil {
		fail(w, err)
		return
	}
	d, err := h.Test(r.Context(), r.PathValue("venue"), r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (a *API) webhookDeliveries(w http.ResponseWriter, r *http.Request) {
	h, ok := a.hooks(w)
	if !ok {
		return
	}
	ds, err := h.Deliveries(r.Context(), r.PathValue("venue"), r.PathValue("id"), 50)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"deliveries": ds})
}

// hookEvent: the webhook event for a booking event ("" = none).
func hookEvent(ev notify.Event, before store.Status) string {
	switch ev {
	case notify.Booked, notify.SeriesBooked:
		return webhook.Created
	case notify.Paid:
		return webhook.Paid
	case notify.Accepted:
		return webhook.Confirmed
	case notify.Changed, notify.SeriesChanged:
		return webhook.Changed
	case notify.Cancelled, notify.SeriesCancelled:
		if before == store.Cancelled {
			return ""
		}
		return webhook.Cancelled
	}
	return ""
}

// fireHooks reports booking events to the venue's webhooks (in the
// background, like emails).
func (a *API) fireHooks(ctx context.Context, venueID, event string, ids ...string) {
	h := a.cfg.Webhooks
	if h == nil || event == "" || len(ids) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		if venueID == "" { // the venue of the bookings
			b, err := a.svc.Store.GetBooking(ctx, ids[0])
			if err != nil {
				return
			}
			venueID = b.VenueID
		}
		h.Fire(ctx, venueID, event, ids...)
	}()
}

// seriesHooks: one event per date a series call booked, changed or
// cancelled.
func (a *API) seriesHooks(ctx context.Context, ev notify.Event, res booking.SeriesResult) {
	var ids []string
	if ev == notify.SeriesCancelled {
		ids = res.CancelledIDs()
	} else {
		for _, o := range res.Occurrences {
			if o.Error == "" && o.BookingID != "" {
				ids = append(ids, o.BookingID)
			}
		}
	}
	a.fireHooks(ctx, "", hookEvent(ev, ""), ids...)
	a.auditIDs(ctx, auditAction(ev, store.Booking{}, engine.Staff, ""), actor(ctx, engine.Staff), ids...)
}
