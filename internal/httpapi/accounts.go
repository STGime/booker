package httpapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
)

// Authenticator checks sign-ins (auth.Eurobase in production).
type Authenticator interface {
	Verify(ctx context.Context, token string) (auth.Claims, error)
	User(ctx context.Context, id string) (auth.User, error)
	UserByEmail(ctx context.Context, email string) (auth.User, error)
}

// principal is who calls: a signed-in user, or the developer admin token.
type principal struct {
	UserID, Email string
	Super         bool
	// TokenIssued, EmailConfirmed: when the sign-in token was made and the
	// address confirmed (invites are only taken with a token from after).
	TokenIssued, EmailConfirmed time.Time
	Dev                         bool // ADMIN_TOKEN: everything, no user
	// Key: an integrator's API key (one venue, read or write); never a
	// person, so it only reaches the venue's staff routes.
	Key *store.APIKey
	// DemoVenue: someone trying the app (demo.go); only this copy of the
	// demo venue, as its admin, and none of the person routes.
	DemoVenue string
}

type ctxKey struct{}

func who(r *http.Request) principal {
	p, _ := r.Context().Value(ctxKey{}).(principal)
	return p
}

func unauthorized(w http.ResponseWriter) {
	writeJSON(w, 401, apiError{Code: "unauthorized", Message: "please sign in"})
}

// authenticate reads the bearer token: the admin token, or a Eurobase
// access token of an account that exists and is not suspended.
func (a *API) authenticate(w http.ResponseWriter, r *http.Request) (principal, bool) {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || tok == "" {
		unauthorized(w)
		return principal{}, false
	}
	if a.cfg.AdminToken != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(a.cfg.AdminToken)) == 1 {
		return principal{Super: true, Dev: true}, true
	}
	if strings.HasPrefix(tok, demoPrefix) {
		c, ok := a.demoClaims(tok)
		if !ok {
			unauthorized(w)
			return principal{}, false
		}
		return principal{UserID: "demo:" + waitlist.ID(c.Email)[:16], Email: c.Email, DemoVenue: c.Venue}, true
	}
	if booking.LooksLikeAPIKey(tok) {
		ip := a.clientIP(r)
		if a.badKey.full(ip) { // guessing keys: no more lookups for a while
			writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many invalid API keys from this address"})
			return principal{}, false
		}
		k, err := a.svc.AuthAPIKey(r.Context(), tok)
		if errors.Is(err, booking.ErrAPIKey) {
			a.badKey.allow(ip)
			writeJSON(w, 401, apiError{Code: "unauthorized", Message: "invalid or revoked API key"})
			return principal{}, false
		}
		if err != nil {
			fail(w, err)
			return principal{}, false
		}
		if !a.keyLim.allow(k.ID) {
			writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many requests for this API key"})
			return principal{}, false
		}
		return principal{UserID: "key:" + k.ID[:12], Email: "API key " + k.Name, Key: &k}, true
	}
	if a.cfg.Auth == nil {
		unauthorized(w)
		return principal{}, false
	}
	c, err := a.cfg.Auth.Verify(r.Context(), tok)
	if errors.Is(err, auth.ErrToken) {
		unauthorized(w)
		return principal{}, false
	}
	if err != nil {
		fail(w, err)
		return principal{}, false
	}
	// access tokens live long: suspension and deletion are checked here
	u, err := a.cfg.Auth.User(r.Context(), c.UserID)
	if errors.Is(err, auth.ErrNoUser) {
		unauthorized(w)
		return principal{}, false
	}
	if err != nil {
		fail(w, err)
		return principal{}, false
	}
	if u.BannedAt != nil {
		writeJSON(w, 403, apiError{Code: "account_suspended", Message: "this account is suspended"})
		return principal{}, false
	}
	// an unconfirmed address may belong to someone else: no access at all
	if u.EmailConfirmedAt == nil {
		writeJSON(w, 403, apiError{Code: "email_not_confirmed", Message: "please confirm your email first"})
		return principal{}, false
	}
	// ASCII case only: a look-alike Unicode address (Kelvin sign for k)
	// must never match someone else's
	email := booking.ASCIILower(u.Email)
	super := booking.IsASCII(email) && slices.ContainsFunc(a.cfg.Superusers, func(s string) bool {
		return booking.ASCIILower(strings.TrimSpace(s)) == email
	})
	return principal{UserID: u.ID, Email: email, Super: super, TokenIssued: c.IssuedAt, EmailConfirmed: *u.EmailConfirmedAt}, true
}

// signedIn: a person (or the admin token). API keys only reach the venue
// routes (venueAccess).
func (a *API) signedIn(h http.HandlerFunc) http.HandlerFunc { return a.auth(false, h) }

func (a *API) auth(keys bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.authenticate(w, r)
		if !ok {
			return
		}
		if p.Key != nil && !keys {
			writeJSON(w, 403, apiError{Code: "forbidden", Message: "API keys can't use this"})
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	}
}

// Venue routes by the access level they need (see store.RoleView). API keys
// work like a member with the key's level, except on person routes.
func (a *API) view(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleView, true, h)
}
func (a *API) book(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleBook, true, h)
}
func (a *API) admin(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleAdmin, true, h)
}

// person: admin routes a key may not use: team and API keys (a leaked key
// could make new keys), backups (they hold guests' manage tokens), GDPR
// export and erasure, and the email test (it mails the signed-in person).
// bookPerson: book access for signed-in people only (not API keys): for
// actions that email guests on staff's behalf.
func (a *API) bookPerson(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleBook, false, h)
}

// viewPerson: view access for signed-in people only (their own devices'
// notifications).
func (a *API) viewPerson(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleView, false, h)
}

func (a *API) person(h http.HandlerFunc) http.HandlerFunc {
	return a.venueAccess(booking.RoleAdmin, false, h)
}

func (a *API) venueAccess(need string, keys bool, h http.HandlerFunc) http.HandlerFunc {
	return a.auth(keys, func(w http.ResponseWriter, r *http.Request) {
		p := who(r)
		if p.DemoVenue != "" && !p.Super {
			a.demoAccess(w, r, keys, h)
			return
		}
		venueID := r.PathValue("venue")
		if venueID == "" { // /v1/admin/bookings/{id}/…: the booking's venue
			b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
			if err != nil {
				fail(w, err)
				return
			}
			venueID = b.VenueID
		}
		if p.Super {
			// on the venue's team: as that member (the role and the
			// paywall apply); else only with a logged reason
			member := false
			if !p.Dev && venueID != "" {
				role, err := a.roles.role(r.Context(), a.svc, p.UserID, venueID)
				if err != nil {
					fail(w, err)
					return
				}
				member = role != ""
			}
			if !member {
				if !a.superMayOpen(w, r, p, venueID) {
					return
				}
				h(w, r)
				return
			}
		}
		role := ""
		if p.Key != nil {
			if p.Key.VenueID != venueID {
				if r.PathValue("venue") == "" { // someone else's booking: as if it did not exist
					fail(w, store.ErrNotFound)
					return
				}
				writeJSON(w, 403, apiError{Code: "forbidden", Message: "this API key is for another venue"})
				return
			}
			role = p.Key.Scope
		} else {
			var err error
			if role, err = a.roles.role(r.Context(), a.svc, p.UserID, venueID); err != nil {
				fail(w, err)
				return
			}
			if role == "" {
				writeJSON(w, 403, apiError{Code: "forbidden", Message: "no access to this venue"})
				return
			}
		}
		if store.RoleLevel(role) < store.RoleLevel(need) {
			writeJSON(w, 403, apiError{Code: "forbidden", Message: "this needs " + need + " access; you have " + role})
			return
		}
		if a.paywalled(w, r, venueID) {
			return
		}
		// API keys only work on a plan with the API (Pro)
		if p.Key != nil {
			if err := a.svc.NeedFeature(r.Context(), venueID, booking.FeatureAPI); err != nil {
				fail(w, err)
				return
			}
		}
		h(w, r)
	})
}

// roleCache keeps a user's venue roles for a short time (one store read
// per user and half minute instead of one per request).
type roleCache struct {
	mu sync.Mutex
	m  map[string]cachedRoles
}

type cachedRoles struct {
	roles map[string]string
	at    time.Time
}

const roleTTL = 30 * time.Second

func (c *roleCache) role(ctx context.Context, svc *booking.Service, userID, venueID string) (string, error) {
	c.mu.Lock()
	x, ok := c.m[userID]
	c.mu.Unlock()
	if !ok || time.Since(x.at) > roleTTL {
		ms, err := svc.Store.UserMemberships(ctx, userID)
		if err != nil {
			return "", err
		}
		x = cachedRoles{roles: map[string]string{}, at: time.Now()}
		for _, m := range ms {
			x.roles[m.VenueID] = m.Role
		}
		c.mu.Lock()
		if c.m == nil {
			c.m = map[string]cachedRoles{}
		}
		c.m[userID] = x
		c.mu.Unlock()
	}
	return x.roles[venueID], nil
}

func (c *roleCache) forget(userID string) {
	c.mu.Lock()
	delete(c.m, userID)
	c.mu.Unlock()
}

// ---- handlers ----

func (a *API) authConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"url": a.cfg.AuthURL, "publicKey": a.cfg.AuthPublicKey, "enabled": a.cfg.Auth != nil && a.cfg.AuthPublicKey != ""})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	p := who(r)
	if p.DemoVenue != "" {
		v, err := a.svc.VenueAs(r.Context(), p.DemoVenue, booking.RoleAdmin)
		if errors.Is(err, store.ErrNotFound) {
			unauthorized(w) // the copy is gone: the session is over
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"user": map[string]string{"id": p.UserID, "email": p.Email}, "demo": true, "venues": []booking.MyVenue{v}})
		return
	}
	// invites to this (confirmed) address become memberships now, with a
	// sign-in made after the confirmation (not a token someone kept from
	// before it)
	fresh := p.TokenIssued.IsZero() || !p.TokenIssued.Before(p.EmailConfirmed.Truncate(time.Second))
	if !fresh {
		// nothing: the next sign-in takes them
	} else if joined, err := a.svc.AcceptInvites(r.Context(), p.UserID, p.Email); err != nil {
		slog.Warn("invites", "err", err)
	} else if len(joined) > 0 {
		a.roles.forget(p.UserID)
	}
	vs, err := a.svc.MyVenues(r.Context(), p.UserID, p.Super)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"user": map[string]string{"id": p.UserID, "email": p.Email}, "super": p.Super, "dev": p.Dev, "venues": vs,
		"signupsClosed": a.cfg.TestingOnly && !p.Super, "testing": a.cfg.TestingOnly})
}

func (a *API) createVenue(w http.ResponseWriter, r *http.Request) {
	p := who(r)
	if p.DemoVenue != "" {
		writeJSON(w, 403, apiError{Code: "demo", Message: "not in the demo"})
		return
	}
	if p.UserID == "" {
		writeJSON(w, 403, apiError{Code: "forbidden", Message: "sign in with an account to create a venue"})
		return
	}
	if a.cfg.TestingOnly && !p.Super {
		writeJSON(w, 403, apiError{Code: "signups_closed", Message: "we are testing: try the demo and join the waiting list"})
		return
	}
	var in struct {
		Name        string `json:"name"`
		TimeZone    string `json:"timeZone"`
		Lang        string `json:"lang"`
		Kind        string `json:"kind"`  // bowling, party, restaurant
		Units       int    `json:"units"` // lanes, rooms or tables
		Opens       string `json:"opens"` // "14:00"
		Closes      string `json:"closes"`
		ClosedDays  []int  `json:"closedDays"` // 0 = Sunday … 6 = Saturday
		Description string `json:"description"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	su := fixture.Setup{Kind: in.Kind, Units: in.Units, Description: in.Description}
	if in.Opens == "" && in.Closes == "" {
		su.DefaultHours = true
	} else {
		var ok1, ok2 bool
		su.Opens, ok1 = clock(in.Opens)
		su.Closes, ok2 = clock(in.Closes)
		if !ok1 || !ok2 {
			bad(w, "opens and closes are both times like 14:00")
			return
		}
	}
	for _, d := range in.ClosedDays {
		if d < 0 || d > 6 {
			bad(w, "closedDays are 0 (Sunday) to 6 (Saturday)")
			return
		}
		su.Closed = append(su.Closed, time.Weekday(d))
	}
	v, err := a.svc.CreateVenue(r.Context(), p.UserID, p.Email, in.Name, in.TimeZone, in.Lang, su)
	if err != nil {
		fail(w, err)
		return
	}
	a.roles.forget(p.UserID)
	end := time.Now().AddDate(0, 0, booking.TrialDays)
	loc, _ := time.LoadLocation(v.TimeZone)
	a.sendPlatform(r.Context(), "platform_welcome", v.DefaultLang, p.Email, v.ID, notify.PlatformData{Venue: v.Name, TrialEnds: &end, Loc: loc})
	vs, _ := a.svc.MyVenues(r.Context(), p.UserID, false)
	for _, mv := range vs {
		if mv.ID == v.ID {
			writeJSON(w, 201, mv)
			return
		}
	}
	f, _ := a.svc.Features(r.Context(), v.ID)
	dpa, _ := a.svc.DPAOK(r.Context(), v.ID)
	writeJSON(w, 201, booking.MyVenue{ID: v.ID, Name: v.Name, Role: booking.RoleAdmin, Plan: store.PlanTrial, Features: f, DPA: dpa})
}

func (a *API) members(w http.ResponseWriter, r *http.Request) {
	ms, err := a.svc.Members(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	is, err := a.svc.Invites(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"members": ms, "invites": is})
}

func (a *API) addMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if a.cfg.Auth == nil {
		writeJSON(w, 404, apiError{Code: "no_account", Message: "accounts are not set up on this server"})
		return
	}
	u, err := a.cfg.Auth.UserByEmail(r.Context(), in.Email)
	if err != nil && !errors.Is(err, auth.ErrNoUser) {
		fail(w, err)
		return
	}
	if err == nil && u.BannedAt != nil {
		writeJSON(w, 404, apiError{Code: "no_account", Message: "this account can't be added"})
		return
	}
	if err == nil && u.EmailConfirmedAt == nil {
		// an account nobody confirmed may not be its address's owner's
		writeJSON(w, 409, apiError{Code: "unconfirmed_account", Message: "there is an account with this address that isn't confirmed yet: ask them to confirm it first"})
		return
	}
	if errors.Is(err, auth.ErrNoUser) {
		// no account yet: invite the address; they join when they first
		// sign in with it
		a.inviteMember(w, r, in.Email, in.Role)
		return
	}
	known := false
	if ms, err := a.svc.Members(r.Context(), r.PathValue("venue")); err == nil {
		known = slices.ContainsFunc(ms, func(x store.Membership) bool { return x.UserID == u.ID })
	}
	if err := a.svc.RoomOnTeam(r.Context(), r.PathValue("venue"), u.ID, u.Email); err != nil {
		fail(w, err)
		return
	}
	m, err := a.svc.SetMember(r.Context(), r.PathValue("venue"), u.ID, u.Email, in.Role)
	if err != nil {
		fail(w, err)
		return
	}
	a.roles.forget(u.ID)
	// only newcomers hear about it (re-adding someone sends nothing)
	if e, err := a.svc.Engine(r.Context(), r.PathValue("venue")); err == nil && !known {
		v := e.Venue()
		a.sendPlatform(r.Context(), "platform_member_added", v.DefaultLang, u.Email, v.ID, notify.PlatformData{Venue: v.Name, Role: m.Role, Loc: e.Location()})
	}
	writeJSON(w, 201, m)
}

func (a *API) changeMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role string `json:"role"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	venueID, userID := r.PathValue("venue"), r.PathValue("user")
	ms, err := a.svc.Members(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	i := slices.IndexFunc(ms, func(m store.Membership) bool { return m.UserID == userID })
	if i < 0 {
		fail(w, store.ErrNotFound)
		return
	}
	m, err := a.svc.SetMember(r.Context(), venueID, userID, ms[i].Email, in.Role)
	if err != nil {
		fail(w, err)
		return
	}
	a.roles.forget(userID)
	writeJSON(w, 200, m)
}

func (a *API) removeMember(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user")
	if err := a.svc.RemoveMember(r.Context(), r.PathValue("venue"), userID); err != nil {
		fail(w, err)
		return
	}
	a.roles.forget(userID)
	w.WriteHeader(http.StatusNoContent)
}

// clock reads "14:00" as minutes after midnight; "24:00" is the end of
// the day.
func clock(s string) (engine.Minutes, bool) {
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	d := func(c byte) int { return int(c - '0') }
	for _, i := range []int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	hh, mm := d(s[0])*10+d(s[1]), d(s[3])*10+d(s[4])
	if hh > 24 || mm > 59 || hh == 24 && mm != 0 {
		return 0, false
	}
	return engine.Minutes(hh*60 + mm), true
}

// keyView: an API key as owners see it (never the secret or its hash).
type keyView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scope      string     `json:"scope"`
	CreatedBy  string     `json:"createdBy"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
}

// keyRef: a short handle for a key in URLs (its hash's first 16 hex
// characters; the full hash is the stored id).
func keyRef(k store.APIKey) string { return k.ID[:16] }

func viewKey(k store.APIKey) keyView {
	return keyView{ID: keyRef(k), Name: k.Name, Prefix: k.Prefix, Scope: k.Scope, CreatedBy: k.CreatedBy, CreatedAt: k.CreatedAt,
		LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt}
}

func (a *API) apiKeys(w http.ResponseWriter, r *http.Request) {
	ks, err := a.svc.APIKeys(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	out := []keyView{}
	for _, k := range ks {
		out = append(out, viewKey(k))
	}
	writeJSON(w, 200, map[string]any{"keys": out})
}

// createAPIKey answers the secret once; it can't be shown again.
func (a *API) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if err := a.svc.NeedFeature(r.Context(), r.PathValue("venue"), booking.FeatureAPI); err != nil {
		fail(w, err)
		return
	}
	secret, k, err := a.svc.CreateAPIKey(r.Context(), r.PathValue("venue"), in.Name, in.Scope, who(r).Email)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"key": viewKey(k), "secret": secret})
}

func (a *API) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("id")
	ks, err := a.svc.APIKeys(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	for _, k := range ks {
		if len(ref) == 16 && keyRef(k) == ref {
			k, err := a.svc.RevokeAPIKey(r.Context(), k.VenueID, k.ID)
			if err != nil {
				fail(w, err)
				return
			}
			writeJSON(w, 200, viewKey(k))
			return
		}
	}
	fail(w, store.ErrNotFound)
}

// demoAccess: a demo session reaches its own copy only, and none of the
// person routes (team, API keys, backups, GDPR, email test).
func (a *API) demoAccess(w http.ResponseWriter, r *http.Request, keys bool, h http.HandlerFunc) {
	p := who(r)
	if !keys {
		writeJSON(w, 403, apiError{Code: "demo", Message: "not in the demo"})
		return
	}
	venueID := r.PathValue("venue")
	if venueID == "" { // /v1/admin/bookings/{id}/…
		b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, err)
			return
		}
		if b.VenueID != p.DemoVenue {
			fail(w, store.ErrNotFound)
			return
		}
		venueID = b.VenueID
	}
	if venueID != p.DemoVenue {
		writeJSON(w, 403, apiError{Code: "forbidden", Message: "no access to this venue"})
		return
	}
	// the session ends with its copy (signed out, signed in again
	// elsewhere, or cleared up): an old token must not reach or recreate it
	pl, err := a.svc.Store.GetPlan(r.Context(), venueID)
	if errors.Is(err, store.ErrNotFound) || err == nil && (pl.TrialEnds == nil || a.svc.Now().After(*pl.TrialEnds)) {
		unauthorized(w)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	h(w, r)
}

// inviteMember records an invite and emails it (at most once a day per
// address; the answer says whether an email went out).
func (a *API) inviteMember(w http.ResponseWriter, r *http.Request, email, role string) {
	venueID := r.PathValue("venue")
	by := who(r).Email
	inv, send, err := a.svc.Invite(r.Context(), venueID, email, role, by)
	if err != nil {
		fail(w, err)
		return
	}
	emailed := false
	if n := a.cfg.Notifier; n != nil && send {
		if e, err := a.svc.Engine(r.Context(), venueID); err == nil {
			v := e.Venue()
			if by == "" {
				by = v.Name // the admin token has no person
			}
			path := url.Values{"a": {"signup"}, "email": {inv.Email}}.Encode()
			sctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			err := n.SendPlatform(sctx, "platform_invite", v.DefaultLang, inv.Email, v.ID, "", notify.PlatformData{Venue: v.Name, Role: inv.Role,
				Loc: e.Location(), Email: inv.Email, By: by, Days: int(booking.InviteTTL / (24 * time.Hour)), Path: path})
			emailed = err == nil
			if err != nil && !errors.Is(err, notify.ErrSkipped) && !errors.Is(err, notify.ErrLimit) {
				slog.Warn("invite email", "venue", venueID, "err", err)
			}
		}
	}
	writeJSON(w, 202, map[string]any{"invite": inv, "emailed": emailed})
}

func (a *API) withdrawInvite(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.WithdrawInvite(r.Context(), r.PathValue("venue"), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
