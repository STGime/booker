package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/STGime/booker/internal/waitlist"
)

// The marketing site's waiting list (public, no account). Guarded by a
// honeypot field, per-address limits and a cap on confirmation emails per
// hour for everyone together.

func (a *API) joinWaitlist(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Waitlist == nil {
		writeJSON(w, 503, apiError{Code: "unavailable", Message: "the waiting list is closed"})
		return
	}
	var in struct {
		waitlist.Join
		Website string `json:"website"` // honeypot: empty for people
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	ok := map[string]string{"status": "check_inbox"}
	if in.Website != "" { // a bot filled in the hidden field: answer as usual, do nothing
		slog.Info("waitlist: honeypot", "ip", a.clientIP(r))
		writeJSON(w, 202, ok)
		return
	}
	if waitlist.CleanEmail(in.Email) == "" {
		writeJSON(w, 400, apiError{Code: "invalid_email", Message: waitlist.ErrEmail.Error()})
		return
	}
	if !a.wlMails.allow("all") {
		slog.Warn("waitlist: hourly email cap reached")
		writeJSON(w, 503, apiError{Code: "unavailable", Message: "lots of sign-ups right now, try again in a bit"})
		return
	}
	if err := a.cfg.Waitlist.Join(r.Context(), in.Join); err != nil {
		slog.Error("waitlist: join", "err", err)
		writeJSON(w, 503, apiError{Code: "unavailable", Message: "that didn't work, try again in a minute"})
		return
	}
	writeJSON(w, 202, ok)
}

func (a *API) confirmWaitlist(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if a.cfg.Waitlist == nil {
		writeJSON(w, 400, apiError{Code: "invalid_token", Message: waitlist.ErrToken.Error()})
		return
	}
	lang, err := a.cfg.Waitlist.Confirm(r.Context(), in.Token)
	if errors.Is(err, waitlist.ErrToken) {
		writeJSON(w, 400, apiError{Code: "invalid_token", Message: err.Error()})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "confirmed", "lang": lang})
}

// platformWaitlist lists the confirmed sign-ups (superusers).
func (a *API) platformWaitlist(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Waitlist == nil {
		writeJSON(w, 200, map[string]any{"entries": []any{}})
		return
	}
	es, err := a.cfg.Waitlist.Entries(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entries": es})
}
