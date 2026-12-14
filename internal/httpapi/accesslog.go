package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/store"
)

// Use case #56: a superuser who opens a venue they don't belong to says
// why first; the access is logged (who, venue, when, why) for AccessGrant
// and the venue's admins see the log (Settings → Data protection). The
// demo venue, demo sessions and the admin token (development) need no
// reason.

// AccessGrant: how long a logged access lasts.
const AccessGrant = 2 * time.Hour

// grantCache: active grants by venue and user (this instance), so a grant
// is read from the store once; expired ones are dropped as new ones come.
type grantCache struct {
	mu sync.Mutex
	m  map[string]time.Time
}

func (c *grantCache) get(key string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	until, ok := c.m[key]
	return ok && now.Before(until)
}

func (c *grantCache) put(key string, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]time.Time{}
	}
	if len(c.m) > 100 {
		for k, u := range c.m {
			if time.Since(u) > 0 {
				delete(c.m, k)
			}
		}
	}
	c.m[key] = until
}

// superMayOpen: whether a superuser may use a venue's routes now; else
// 403 access_reason_required.
func (a *API) superMayOpen(w http.ResponseWriter, r *http.Request, p principal, venueID string) bool {
	if p.Dev || venueID == "" || venueID == a.cfg.DemoVenue || store.IsSandbox(venueID) {
		return true
	}
	ctx := r.Context()
	now := a.svc.Now()
	key := venueID + "|" + p.UserID
	if a.grants.get(key, now) {
		return true
	}
	es, err := a.svc.Store.VenueAccessLog(ctx, venueID)
	if err != nil {
		fail(w, err)
		return false
	}
	for _, e := range es {
		if e.UserID == p.UserID && now.Before(e.Until) {
			a.grants.put(key, e.Until)
			return true
		}
	}
	writeJSON(w, 403, apiError{Code: "access_reason_required", Message: "say why you open this venue's data (POST /v1/platform/venues/{venue}/access); it is logged for the venue"})
	return false
}

// grantAccess: a superuser opens a venue with a reason ({"reason": …}).
func (a *API) grantAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(in.Reason); n < 5 || n > 300 || strings.ContainsAny(in.Reason, "\r\n") {
		bad(w, "a reason of 5 to 300 characters, one line")
		return
	}
	venueID := r.PathValue("venue")
	if _, err := a.svc.Store.GetVenue(r.Context(), venueID); err != nil {
		fail(w, err)
		return
	}
	p := who(r)
	now := a.svc.Now().UTC()
	var b [8]byte
	_, _ = rand.Read(b[:])
	e := store.AccessLogEntry{ID: hex.EncodeToString(b[:]), VenueID: venueID, UserID: p.UserID, Email: p.Email, Reason: in.Reason, At: now, Until: now.Add(AccessGrant)}
	if err := a.svc.Store.InsertAccessLog(r.Context(), e); err != nil {
		fail(w, err)
		return
	}
	a.grants.put(venueID+"|"+p.UserID, e.Until)
	writeJSON(w, 201, e)
}

// AccessLogView: the venue's access log as its admins see it.
type AccessLogView struct {
	Entries []store.AccessLogEntry `json:"entries"`
}

func (a *API) accessLog(w http.ResponseWriter, r *http.Request) {
	es, err := a.svc.Store.VenueAccessLog(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	for i := range es {
		es[i].UserID = "" // the address says who
	}
	if len(es) > 200 {
		es = es[:200]
	}
	if es == nil {
		es = []store.AccessLogEntry{} // "entries": [] (null read as still loading)
	}
	writeJSON(w, 200, AccessLogView{Entries: es})
}
