package httpapi

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"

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
	// a wider net than the per-address limit: one IPv6 /48 (or IPv4 /24)
	if !a.wlWide.allow(widePrefix(a.clientIP(r))) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many requests"})
		return
	}
	err := a.cfg.Waitlist.Join(r.Context(), in.Join)
	if errors.Is(err, waitlist.ErrBusy) {
		slog.Warn("waitlist: hourly email cap reached")
		writeJSON(w, 503, apiError{Code: "unavailable", Message: err.Error()})
		return
	}
	if err != nil {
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

// widePrefix: the network around a client key: /48 for IPv6 (keys are
// "<addr>/64"), /24 for IPv4.
func widePrefix(key string) string {
	if ip := net.ParseIP(strings.TrimSuffix(key, "/64")); ip != nil {
		if ip.To4() != nil {
			return ip.Mask(net.CIDRMask(24, 32)).String() + "/24"
		}
		return ip.Mask(net.CIDRMask(48, 128)).String() + "/48"
	}
	return key
}

// deleteWaitlist takes an address off the list (superusers; erasure
// requests).
func (a *API) deleteWaitlist(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Waitlist == nil {
		writeJSON(w, 204, nil)
		return
	}
	if err := a.cfg.Waitlist.Store.DeleteWaitlist(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(204)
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
