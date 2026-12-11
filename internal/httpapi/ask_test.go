package httpapi_test

import (
	altcha "github.com/altcha-org/altcha-lib-go/v2"

	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/pow"
	"github.com/STGime/booker/internal/store"
)

func TestAskEndpoint(t *testing.T) {
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	llm := assistant.Func(func(context.Context, string, string) (string, error) {
		return `{"offer":"bowling","guests":4,"date":"2026-12-05","from":"16:00","to":"18:00","duration":60}`, nil
	})
	as := &assistant.Assistant{Svc: svc, LLM: llm, Now: svc.Now}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as, Robot: &pow.Issuer{Secret: "0123456789abcdef0123456789abcdef", Max: 20}}))
	defer ts.Close()

	var pv httpapi.PublicVenue
	if call(t, "GET", ts.URL+v, "", nil, &pv); !pv.Assistant {
		t.Fatal("assistant should be announced")
	}
	var ans assistant.Answer
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": "Bowling Samstag 16-18 Uhr, 4 Leute", "lang": "de", "proof": proof(t, ts.URL+v)}, &ans); code != 200 ||
		len(ans.Proposals) == 0 || ans.Proposals[0].Offer != "bowling" {
		t.Fatalf("ask: %d %+v", code, ans)
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]string{"text": ""}, nil); code != 400 {
		t.Fatalf("empty: %d", code)
	}
	// without a model: off
	off := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}}))
	defer off.Close()
	if code := call(t, "POST", off.URL+v+"/ask", "", map[string]string{"text": "hi"}, nil); code != 404 {
		t.Fatalf("no model: %d", code)
	}
	if call(t, "GET", off.URL+v, "", nil, &pv); pv.Assistant {
		t.Fatal("no model: not announced")
	}
}

func TestAskNeedsRobotCheck(t *testing.T) {
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	calls := 0
	llm := assistant.Func(func(context.Context, string, string) (string, error) {
		calls++
		return `{"offer":"bowling","guests":4,"date":"2026-12-05","from":"16:00","to":"18:00","duration":60}`, nil
	})
	as := &assistant.Assistant{Svc: svc, LLM: llm, Now: svc.Now}
	robot := &pow.Issuer{Secret: "0123456789abcdef0123456789abcdef", Max: 20}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as, Robot: robot}))
	defer ts.Close()

	text := "Bowling Samstag 16-18 Uhr, 4 Leute"
	var e struct {
		Code string `json:"error"`
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text}, &e); code != 403 || e.Code != "robot_check" {
		t.Fatalf("without proof: %d %q", code, e.Code)
	}
	p := proof(t, ts.URL+v)
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text, "proof": p}, nil); code != 200 {
		t.Fatalf("with proof: %d", code)
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text, "proof": p}, &e); code != 403 || e.Code != "robot_check" {
		t.Fatalf("same proof again: %d %q", code, e.Code)
	}
	if calls != 1 {
		t.Fatalf("model called %d times, want 1", calls)
	}
}

// proof fetches and answers a robot check for the venue at base, the way
// the widget does (altcha-lib there, altcha-lib-go here).
func proof(t *testing.T, base string) altcha.Payload {
	t.Helper()
	var ch altcha.Challenge
	if code := call(t, "GET", base+"/challenge", "", nil, &ch); code != 200 {
		t.Fatalf("challenge: %d", code)
	}
	s, err := altcha.SolveChallenge(altcha.SolveChallengeOptions{Challenge: ch, DeriveKey: altcha.DeriveKeyPBKDF2()})
	if err != nil || s == nil {
		t.Fatalf("solve: %v", err)
	}
	return altcha.Payload{Challenge: ch, Solution: *s}
}

// The venue's limit on how many offers the free-text search shows.
func TestAskMax(t *testing.T) {
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	llm := assistant.Func(func(context.Context, string, string) (string, error) {
		return `{"guests":8,"date":"2026-12-05","from":"14:00","to":"18:00"}`, nil
	})
	as := &assistant.Assistant{Svc: svc, LLM: llm, Now: svc.Now}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as, Robot: &pow.Issuer{Secret: "0123456789abcdef0123456789abcdef", Max: 20}}))
	defer ts.Close()
	ask := func() assistant.Answer {
		var ans assistant.Answer
		if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": "Samstag Nachmittag, 8 Leute", "lang": "de", "proof": proof(t, ts.URL+v)}, &ans); code != 200 {
			t.Fatalf("ask: %d", code)
		}
		return ans
	}
	all := ask()
	if len(all.Options) < 3 {
		t.Fatalf("expected several offers: %d", len(all.Options))
	}
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	cfg := e.Venue()
	cfg.AssistantMax = 2
	if err := svc.SetVenue(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	two := ask()
	if len(two.Options) != 2 || two.Options[0].Offer != all.Options[0].Offer || len(two.Proposals) > 2 {
		t.Fatalf("at most 2, best first: %+v", two.Options)
	}
	cfg.AssistantMax = 7
	if err := svc.SetVenue(ctx, cfg); err == nil {
		t.Fatal("more than 6 accepted")
	}
}
