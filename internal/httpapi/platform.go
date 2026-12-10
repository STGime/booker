package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// The platform area: superusers only.

// UserAdmin lists and suspends accounts (auth.Eurobase).
type UserAdmin interface {
	Users(ctx context.Context, page, perPage int, search string) ([]auth.User, int, error)
	Suspend(ctx context.Context, id string, on bool) error
}

func (a *API) super(h http.HandlerFunc) http.HandlerFunc {
	return a.signedIn(func(w http.ResponseWriter, r *http.Request) {
		if !who(r).Super {
			writeJSON(w, 403, apiError{Code: "forbidden", Message: "superusers only"})
			return
		}
		h(w, r)
	})
}

func (a *API) isSuperEmail(email string) bool {
	return slices.ContainsFunc(a.cfg.Superusers, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), email) })
}

// sendPlatform sends a platform email in the background.
func (a *API) sendPlatform(ctx context.Context, kind, lang, to, logVenue string, d notify.PlatformData) {
	n := a.cfg.Notifier
	if n == nil {
		return
	}
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		n.Platform(context.WithoutCancel(ctx), kind, lang, to, logVenue, d)
	}()
}

// PlatformVenue: a venue as the platform area lists it.
type PlatformVenue struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Plan      string     `json:"plan"`
	TrialEnds *time.Time `json:"trialEnds,omitempty"`
	Owners    []string   `json:"owners"`
	Members   int        `json:"members"`
	TimeZone  string     `json:"timeZone"`
	Demo      bool       `json:"demo,omitempty"` // the website's demo venue: not a customer
	Tier      string     `json:"tier,omitempty"`
	// Access: open, in grace (a charge failed), frozen or locked.
	Access booking.Access `json:"access"`
}

func (a *API) platformVenues(w http.ResponseWriter, r *http.Request) {
	ids, err := a.svc.Store.VenueIDs(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := []PlatformVenue{}
	for _, id := range ids {
		if store.IsSandbox(id) { // demo sessions are not customers
			continue
		}
		v, err := a.svc.Store.GetVenue(r.Context(), id)
		if err != nil {
			continue
		}
		p, err := a.svc.Plan(r.Context(), id)
		if err != nil {
			fail(w, err)
			return
		}
		ms, err := a.svc.Members(r.Context(), id)
		if err != nil {
			fail(w, err)
			return
		}
		pv := PlatformVenue{ID: id, Name: v.Name, Plan: p.Plan, TrialEnds: p.TrialEnds, Owners: []string{}, Members: len(ms), TimeZone: v.TimeZone, Demo: id == a.cfg.DemoVenue && id != "",
			Tier: p.Tier, Access: booking.AccessOf(p, a.svc.Now())}
		for _, m := range ms {
			if m.Role == booking.RoleAdmin {
				pv.Owners = append(pv.Owners, m.Email)
			}
		}
		out = append(out, pv)
	}
	writeJSON(w, 200, map[string]any{"venues": out})
}

func (a *API) setPlan(w http.ResponseWriter, r *http.Request) {
	if v := r.PathValue("venue"); v != "" && v == a.cfg.DemoVenue {
		// a paid demo would email whatever address a visitor types in
		writeJSON(w, 409, apiError{Code: "demo_venue", Message: "the website's demo venue stays on trial"})
		return
	}
	var in struct {
		Plan      string     `json:"plan"`
		TrialEnds *time.Time `json:"trialEnds"`
		// TrialEndDate: the last day of the trial (YYYY-MM-DD, venue time);
		// the trial runs to the end of that day.
		TrialEndDate string `json:"trialEndDate"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if in.TrialEndDate != "" {
		e, err := a.svc.Engine(r.Context(), r.PathValue("venue"))
		if err != nil {
			fail(w, err)
			return
		}
		d, err := time.ParseInLocation("2006-01-02", in.TrialEndDate, e.Location())
		if err != nil {
			bad(w, "trialEndDate must be YYYY-MM-DD")
			return
		}
		end := d.AddDate(0, 0, 1).Add(-time.Minute)
		in.TrialEnds = &end
	}
	p, err := a.svc.SetPlan(r.Context(), r.PathValue("venue"), in.Plan, in.TrialEnds)
	a.access.forget(r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, p)
}

// PlatformUser: an account with its venues.
type PlatformUser struct {
	ID          string            `json:"id"`
	Email       string            `json:"email"`
	CreatedAt   time.Time         `json:"createdAt"`
	ConfirmedAt *time.Time        `json:"confirmedAt,omitempty"`
	LastSignIn  *time.Time        `json:"lastSignIn,omitempty"`
	Suspended   bool              `json:"suspended"`
	Super       bool              `json:"super"`
	Venues      []booking.MyVenue `json:"venues"`
}

func (a *API) userAdmin(w http.ResponseWriter) (UserAdmin, bool) {
	ua, ok := a.cfg.Auth.(UserAdmin)
	if !ok || a.cfg.Auth == nil {
		writeJSON(w, 404, apiError{Code: "no_account", Message: "accounts are not set up on this server"})
		return nil, false
	}
	return ua, true
}

func (a *API) platformUsers(w http.ResponseWriter, r *http.Request) {
	ua, ok := a.userAdmin(w)
	if !ok {
		return
	}
	q := r.URL.Query()
	page := max(1, atoiOr(q.Get("page"), 1))
	us, total, err := ua.Users(r.Context(), page, 50, strings.TrimSpace(q.Get("q")))
	if err != nil {
		fail(w, err)
		return
	}
	// who is in which venue
	byUser := map[string][]booking.MyVenue{}
	ids, err := a.svc.Store.VenueIDs(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	for _, id := range ids {
		v, err := a.svc.Store.GetVenue(r.Context(), id)
		if err != nil {
			continue
		}
		ms, err := a.svc.Members(r.Context(), id)
		if err != nil {
			fail(w, err)
			return
		}
		for _, m := range ms {
			byUser[m.UserID] = append(byUser[m.UserID], booking.MyVenue{ID: id, Name: v.Name, Role: m.Role})
		}
	}
	out := []PlatformUser{}
	for _, u := range us {
		vs := byUser[u.ID]
		if vs == nil {
			vs = []booking.MyVenue{}
		}
		out = append(out, PlatformUser{ID: u.ID, Email: u.Email, CreatedAt: u.CreatedAt, ConfirmedAt: u.EmailConfirmedAt,
			LastSignIn: u.LastSignInAt, Suspended: u.BannedAt != nil, Super: a.isSuperEmail(u.Email), Venues: vs})
	}
	writeJSON(w, 200, map[string]any{"users": out, "total": total, "page": page})
}

func (a *API) suspendUser(w http.ResponseWriter, r *http.Request) {
	ua, ok := a.userAdmin(w)
	if !ok {
		return
	}
	var in struct {
		Suspended bool `json:"suspended"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	id := r.PathValue("user")
	u, err := a.cfg.Auth.User(r.Context(), id)
	if errors.Is(err, auth.ErrNoUser) {
		fail(w, store.ErrNotFound)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	if in.Suspended && (a.isSuperEmail(u.Email) || u.ID == who(r).UserID) {
		writeJSON(w, 409, apiError{Code: "wrong_state", Message: "superusers can't be suspended here"})
		return
	}
	if err := ua.Suspend(r.Context(), id, in.Suspended); err != nil {
		fail(w, err)
		return
	}
	a.roles.forget(id)
	writeJSON(w, 200, map[string]any{"id": id, "suspended": in.Suspended})
}

// platformMessage emails a message to accounts (by id) or to a venue's team.
func (a *API) platformMessage(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var in struct {
		UserIDs []string `json:"userIds"`
		VenueID string   `json:"venueId"`
		Subject string   `json:"subject"`
		Message string   `json:"message"`
		Lang    string   `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	in.Subject, in.Message = strings.TrimSpace(in.Subject), strings.TrimSpace(in.Message)
	if in.Subject == "" || len([]rune(in.Subject)) > engine.MaxEmailSubject || strings.ContainsAny(in.Subject, "\r\n") ||
		in.Message == "" || len([]rune(in.Message)) > notify.MaxMessage {
		bad(w, "a subject (one line) and a message are needed")
		return
	}
	if (len(in.UserIDs) == 0) == (in.VenueID == "") || len(in.UserIDs) > 100 {
		bad(w, "send to accounts (userIds, at most 100) or to one venue's team (venueId)")
		return
	}
	var to []string
	logVenue := "platform"
	if in.VenueID != "" {
		ms, err := a.svc.Members(r.Context(), in.VenueID)
		if err != nil {
			fail(w, err)
			return
		}
		for _, m := range ms {
			to = append(to, m.Email)
		}
		logVenue = in.VenueID
	} else {
		if a.cfg.Auth == nil {
			writeJSON(w, 404, apiError{Code: "no_account", Message: "accounts are not set up on this server"})
			return
		}
		seen := map[string]bool{}
		for _, id := range in.UserIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			u, err := a.cfg.Auth.User(r.Context(), id)
			if err != nil {
				continue
			}
			to = append(to, u.Email)
		}
	}
	sent, failed := 0, 0
	d := notify.PlatformData{Subject: in.Subject, Message: in.Message}
	for _, addr := range to {
		if err := n.SendPlatform(r.Context(), "platform_message", notify.Lang(in.Lang, "en"), addr, logVenue, "", d); err != nil {
			failed++
			continue
		}
		sent++
	}
	writeJSON(w, 200, map[string]int{"sent": sent, "failed": failed})
}

// PlatformEmails: the platform's email texts and what the editor needs.
type PlatformEmails struct {
	Templates    map[string]engine.EmailTemplate   `json:"templates"`
	Kinds        []string                          `json:"kinds"`
	Langs        []string                          `json:"langs"`
	Placeholders []string                          `json:"placeholders"`
	Defaults     map[string]map[string]notify.Text `json:"defaults"`
}

func (a *API) platformEmails(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	ts, err := n.PlatformTemplates(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, PlatformEmails{Templates: ts, Kinds: notify.PlatformKinds, Langs: engine.EmailLangs,
		Placeholders: notify.PlatformPlaceholders, Defaults: notify.PlatformDefaults()})
}

func (a *API) putPlatformEmails(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var in struct {
		Templates map[string]engine.EmailTemplate `json:"templates"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if in.Templates == nil {
		in.Templates = map[string]engine.EmailTemplate{}
	}
	if err := n.SetPlatformTemplates(r.Context(), in.Templates); err != nil {
		fail(w, err)
		return
	}
	a.platformEmails(w, r)
}

func (a *API) platformPreview(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var d emailDraft
	if err := decode(r, &d); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	out, err := n.PreviewPlatform(r.Context(), d.Kind, notify.Lang(d.Lang, "en"), d.Template, false)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) platformTest(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	var d emailDraft
	if err := decode(r, &d); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	p := who(r)
	to := p.Email
	if p.Dev {
		to = d.To
	}
	err := n.TestPlatform(r.Context(), d.Kind, notify.Lang(d.Lang, "en"), to, d.Template)
	var se notify.SendError
	if errors.As(err, &se) {
		writeJSON(w, 502, apiError{Code: "email_failed", Message: notify.Redact(err.Error())})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"to": to})
}

func atoiOr(s string, d int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return d
	}
	return n
}
