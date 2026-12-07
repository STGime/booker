package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/STGime/booker/internal/assistant"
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
	var in struct {
		Text   string   `json:"text"`
		Lang   string   `json:"lang"`
		Offers []string `json:"offers"` // only these (the widget's offers filter)
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	if t := strings.TrimSpace(in.Text); t == "" || len([]rune(t)) > assistant.MaxText || len(in.Offers) > 50 {
		bad(w, "ask in 1 to 500 characters")
		return
	}
	// cost brakes (each question is one model call): per venue and day,
	// less on a trial, and for the whole platform
	key := venueID
	if paid, _ := a.svc.Paid(r.Context(), venueID); !paid {
		key = "trial:" + venueID
	}
	lim := a.askDay
	if strings.HasPrefix(key, "trial:") {
		lim = a.askTrial
	}
	if !lim.allow(key) || !a.askAll.allow("all") {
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
	writeJSON(w, 200, ans)
}
