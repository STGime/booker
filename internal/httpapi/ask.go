package httpapi

import (
	altcha "github.com/altcha-org/altcha-lib-go/v2"

	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/booking"
)

// ask answers a guest's free-text question with bookable proposals.
func (a *API) ask(w http.ResponseWriter, r *http.Request) {
	as := a.cfg.Assistant
	venueID := r.PathValue("venue")
	e, err := a.svc.Engine(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	if as == nil || e.Venue().AssistantOff {
		writeJSON(w, 404, apiError{Code: "assistant_off", Message: "the assistant is not available here"})
		return
	}
	if err := a.svc.NeedFeature(r.Context(), venueID, booking.FeatureAI); err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Text   string         `json:"text"`
		Lang   string         `json:"lang"`
		Offers []string       `json:"offers"` // only these (the widget's offers filter)
		Proof  altcha.Payload `json:"proof"`  // the answer to GET …/challenge
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if t := strings.TrimSpace(in.Text); t == "" || len([]rune(t)) > assistant.MaxText || len(in.Offers) > 50 {
		bad(w, "ask in 1 to 500 characters")
		return
	}
	// a robot check (one fresh challenge per question), then the cost
	// brakes, as each question is one model call: per client address and
	// day, per venue and day (less on a trial), and for the whole platform
	if why := a.cfg.Robot.Verify(r.Context(), in.Proof, venueID); why != "" {
		writeJSON(w, 403, apiError{Code: "robot_check", Message: "the robot check failed (" + why + "); fetch a new challenge"})
		return
	}
	key := venueID
	if paid, _ := a.svc.Paid(r.Context(), venueID); !paid {
		key = "trial:" + venueID
	}
	lim := a.askDay
	if strings.HasPrefix(key, "trial:") {
		lim = a.askTrial
	}
	if !a.askIP.allow(a.clientIP(r)) || !lim.allow(key) || !a.askAll.allow("all") {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "the assistant has answered enough questions today"})
		return
	}
	ans, err := as.Ask(r.Context(), venueID, in.Lang, in.Text, in.Offers)
	if errors.Is(err, assistant.ErrLLM) {
		slog.Warn("assistant", "venue", venueID, "err", err)
		writeJSON(w, 503, apiError{Code: "assistant_unavailable", Message: "the assistant is not available right now"})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.cfg.Robot.Record()
	// the venue's limit on how many offers are shown
	if n := e.Venue().AssistantMax; n > 0 {
		if len(ans.Options) > n {
			ans.Options = ans.Options[:n]
		}
		if len(ans.Proposals) > n {
			ans.Proposals = ans.Proposals[:n]
		}
	}
	writeJSON(w, 200, ans)
}

// challenge hands out a robot check for one question to the assistant.
func (a *API) challenge(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	e, err := a.svc.Engine(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	scope := venueID
	if r.URL.Query().Get("for") == "find" { // Find my booking (findBooking)
		scope = venueID + "/find"
	} else if a.cfg.Assistant == nil || e.Venue().AssistantOff {
		writeJSON(w, 404, apiError{Code: "assistant_off", Message: "the assistant is not available here"})
		return
	}
	ch, err := a.cfg.Robot.New(scope)
	if err != nil {
		slog.Error("robot check: challenge", "err", err)
		writeJSON(w, 500, apiError{Code: "internal", Message: "could not create a challenge"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, ch)
}
