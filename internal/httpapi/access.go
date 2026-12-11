package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

// accessCache keeps venues' access (open, frozen, locked) for a short
// time: one plan read per venue and accessTTL instead of one per request.
type accessCache struct {
	mu sync.Mutex
	m  map[string]cachedAccess
}

type cachedAccess struct {
	a  booking.Access
	at time.Time
}

const accessTTL = 15 * time.Second

func (c *accessCache) get(ctx context.Context, svc *booking.Service, venueID string) (booking.Access, error) {
	c.mu.Lock()
	x, ok := c.m[venueID]
	c.mu.Unlock()
	now := svc.Now()
	if ok && now.Sub(x.at) < accessTTL && !now.Before(x.at) {
		return x.a, nil
	}
	a, err := svc.VenueAccess(ctx, venueID)
	if err != nil {
		return a, err
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) > 10000 {
		c.m = map[string]cachedAccess{}
	}
	c.m[venueID] = cachedAccess{a, now}
	c.mu.Unlock()
	return a, nil
}

// forget drops a venue's cached access (after its plan changed here).
func (c *accessCache) forget(venueID string) {
	c.mu.Lock()
	delete(c.m, venueID)
	c.mu.Unlock()
}

// closedOK: what a closed venue's admins can still do: pay, and meet
// their duties to guests and to themselves (a guest's GDPR export and
// erasure, getting their bookings and backups out, their team).
var closedOK = map[string]bool{
	"GET /v1/admin/venues/{venue}/guests":              true,
	"GET /v1/admin/venues/{venue}/guests/{key}":        true,
	"GET /v1/admin/venues/{venue}/guests/{key}/export": true,
	"DELETE /v1/admin/venues/{venue}/guests/{key}":     true,
	"GET /v1/admin/venues/{venue}/bookings/export":     true,
	"GET /v1/admin/venues/{venue}/backups":             true,
	"POST /v1/admin/venues/{venue}/backups":            true,
	"GET /v1/admin/venues/{venue}/backups/{name}":      true,
	"GET /v1/admin/venues/{venue}/members":             true,
	"DELETE /v1/admin/venues/{venue}/members/{user}":   true,
	// who of the platform opened their data
	"GET /v1/admin/venues/{venue}/access-log": true,
	// talking to us (support) while closed
	"GET /v1/admin/venues/{venue}/messages":           true,
	"POST /v1/admin/venues/{venue}/messages":          true,
	"GET /v1/admin/venues/{venue}/messages/{thread}":  true,
	"POST /v1/admin/venues/{venue}/messages/{thread}": true,
}

// paywalled: whether an admin request to a frozen or locked venue is
// refused (402 payment_required). Billing and the routes in closedOK stay
// reachable.
func (a *API) paywalled(w http.ResponseWriter, r *http.Request, venueID string) bool {
	billing := "/v1/admin/venues/" + venueID + "/billing"
	if r.URL.Path == billing || strings.HasPrefix(r.URL.Path, billing+"/") || closedOK[r.Pattern] {
		return false
	}
	acc, err := a.accessOf(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return true
	}
	if acc.Open() {
		return false
	}
	writeJSON(w, 402, map[string]any{"error": "payment_required", "message": "this venue is " + acc.State + " (" + acc.Reason + "): its admins can pay under billing",
		"access": acc})
	return true
}

// open: public routes of a venue (the booking widget, the CentralPlanner
// API) answer 403 venue_paused while the venue is frozen or locked.
func (a *API) open(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		venueID := r.PathValue("venue")
		if venueID == "" { // /v1/bookings/{id}: the booking's venue
			b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
			if err != nil {
				fail(w, err)
				return
			}
			venueID = b.VenueID
		}
		if a.paused(w, r, venueID) {
			return
		}
		h(w, r)
	}
}

// paused answers venue_paused when the venue is closed.
func (a *API) paused(w http.ResponseWriter, r *http.Request, venueID string) bool {
	acc, err := a.accessOf(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return true
	}
	if acc.Open() {
		return false
	}
	writeJSON(w, 403, apiError{Code: "venue_paused", Message: "online booking is not available at this venue right now"})
	return true
}

// accessOf: a venue's access; the website's demo venue and the demo
// sessions' copies are never closed (their trial dates mean something else).
func (a *API) accessOf(ctx context.Context, venueID string) (booking.Access, error) {
	if a.cfg.TestingOnly || venueID == a.cfg.DemoVenue && venueID != "" || store.IsSandbox(venueID) {
		return booking.Access{State: booking.AccessOK}, nil
	}
	if _, err := a.svc.Engine(ctx, venueID); err != nil {
		// no such venue: the route answers that (and made-up ids don't
		// fill the cache)
		return booking.Access{State: booking.AccessOK}, nil
	}
	return a.access.get(ctx, a.svc, venueID)
}
