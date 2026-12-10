package httpapi

import (
	"net/http"
	"time"

	"github.com/STGime/booker/internal/booking"
)

// DPAView: the data processing agreement and whether the venue accepted
// its current version.
type DPAView struct {
	Version    string     `json:"version"`            // the current one
	Accepted   string     `json:"accepted,omitempty"` // the version the venue accepted
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
	AcceptedBy string     `json:"acceptedBy,omitempty"`
	Current    bool       `json:"current"` // the current version is accepted
}

func (a *API) dpaView(w http.ResponseWriter, r *http.Request) {
	p, err := a.svc.Plan(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, DPAView{Version: booking.DPAVersion, Accepted: p.DPAVersion, AcceptedAt: p.DPAAcceptedAt, AcceptedBy: p.DPAAcceptedBy,
		Current: p.DPAVersion == booking.DPAVersion})
}

// dpaAccept: an admin accepts the current version ({"version": …}: the one
// they were shown).
func (a *API) dpaAccept(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version string `json:"version"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	// the venue's own admins accept it: not the demo, not the admin token,
	// not a superuser who isn't one of them
	p := who(r)
	if p.DemoVenue != "" {
		writeJSON(w, 403, apiError{Code: "demo", Message: "not in the demo"})
		return
	}
	if p.Email == "" {
		writeJSON(w, 403, apiError{Code: "forbidden", Message: "only a person who is an admin of the venue can accept it"})
		return
	}
	if p.Super {
		if m, err := a.svc.Member(r.Context(), r.PathValue("venue"), p.UserID); err != nil || m.Role != booking.RoleAdmin {
			writeJSON(w, 403, apiError{Code: "forbidden", Message: "only an admin of the venue can accept it"})
			return
		}
	}
	if _, err := a.svc.AcceptDPA(r.Context(), r.PathValue("venue"), in.Version, p.Email); err != nil {
		fail(w, err)
		return
	}
	a.dpaView(w, r)
}
