package assistant_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

// TestEval runs testdata/eval.json against the real model (fal.ai with
// fixture data only, see CLAUDE.md). It needs FAL_AI_KEY and is skipped
// without it; run it from Actions → assistant-eval. It writes a report to
// EVAL_REPORT (default eval-report.md) and fails below EVAL_MIN (default
// 0.9) of the cases passing.
func TestEval(t *testing.T) {
	key := os.Getenv("FAL_AI_KEY")
	if key == "" {
		t.Skip("FAL_AI_KEY not set")
	}
	raw, err := os.ReadFile("testdata/eval.json")
	if err != nil {
		t.Fatal(err)
	}
	var set struct {
		Now   time.Time `json:"now"`
		Cases []struct {
			Lang     string                     `json:"lang"`
			Text     string                     `json:"text"`
			Expect   map[string]json.RawMessage `json:"expect"`
			Bookable *bool                      `json:"bookable"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return set.Now }
	if err := svc.SetVenue(ctx, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	model := os.Getenv("LLM_MODEL")
	if model == "" {
		model = "mistralai/mistral-small-3.2-24b-instruct"
	}
	a := &assistant.Assistant{Svc: svc, LLM: &assistant.Fal{Key: key, Model: model}, Now: func() time.Time { return set.Now }}

	var rep strings.Builder
	fmt.Fprintf(&rep, "# Free-text search eval\n\nModel `%s`, today %s. ✓ passed, ✗ failed (what differed).\n\n| # | Request | Understood | Result |\n|---|---|---|---|\n", model, set.Now.Format("Mon 2006-01-02 15:04"))
	passed := 0
	var took []time.Duration
	for i, c := range set.Cases {
		t0 := time.Now()
		ans, err := a.Ask(ctx, "schwarzlicht-insel", c.Lang, c.Text, nil)
		took = append(took, time.Since(t0))
		var misses []string
		if err != nil {
			misses = append(misses, "error: "+err.Error())
		} else {
			got := map[string]any{"offer": ans.Understood.Offer, "guests": ans.Understood.Guests, "date": ans.Understood.Date,
				"after": ans.Understood.After, "from": ans.Understood.From, "to": ans.Understood.To, "duration": ans.Understood.Duration}
			for field, want := range c.Expect {
				if !matches(got[field], want) {
					misses = append(misses, fmt.Sprintf("%s=%v (want %s)", field, got[field], want))
				}
			}
			if c.Bookable != nil && *c.Bookable != (len(ans.Options) > 0) {
				misses = append(misses, fmt.Sprintf("options=%d", len(ans.Options)))
			}
		}
		u := ans.Understood
		understood := fmt.Sprintf("%s · %d · %s%s · %s–%s · %d min", u.Offer, u.Guests, u.Date, u.After, u.From, u.To, u.Duration)
		result := "✓"
		if len(misses) == 0 {
			passed++
		} else {
			result = "✗ " + strings.Join(misses, "; ")
		}
		fmt.Fprintf(&rep, "| %d | %s | %s | %s |\n", i+1, strings.ReplaceAll(c.Text, "|", "/"), understood, result)
		t.Logf("%2d %s  %s  →  %s", i+1, result, c.Text, understood)
	}
	var total time.Duration
	for _, d := range took {
		total += d
	}
	score := float64(passed) / float64(len(set.Cases))
	fmt.Fprintf(&rep, "\n**%d of %d passed (%.0f %%)**, average answer time %v.\n", passed, len(set.Cases), score*100, (total / time.Duration(len(took))).Round(10*time.Millisecond))
	out := os.Getenv("EVAL_REPORT")
	if out == "" {
		out = "eval-report.md"
	}
	_ = os.WriteFile(out, []byte(rep.String()), 0o644)
	t.Logf("%d/%d passed", passed, len(set.Cases))
	need := 0.9
	if v := os.Getenv("EVAL_MIN"); v != "" {
		fmt.Sscanf(v, "%g", &need)
	}
	if score < need {
		t.Errorf("%.0f %% passed, need %.0f %%", score*100, need*100)
	}
}

// matches: the value equals want, or one of want's values when it is a list.
func matches(got any, want json.RawMessage) bool {
	var list []json.RawMessage
	if json.Unmarshal(want, &list) != nil {
		list = []json.RawMessage{want}
	}
	g, _ := json.Marshal(got)
	for _, w := range list {
		var a, b any
		_ = json.Unmarshal(w, &a)
		_ = json.Unmarshal(g, &b)
		if fmt.Sprint(a) == fmt.Sprint(b) {
			return true
		}
	}
	return false
}
