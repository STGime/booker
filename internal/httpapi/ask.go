package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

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
		Text string `json:"text"`
		Lang string `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON: "+err.Error())
		return
	}
	// a cost brake per venue and day (each question is one model call)
	if !a.askDay.allow(venueID) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "the assistant has answered enough questions today"})
		return
	}
	ans, err := as.Ask(r.Context(), venueID, in.Lang, in.Text)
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
