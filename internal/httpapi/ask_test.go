package httpapi_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http/httptest"
	"strconv"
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
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as, Robot: &pow.Issuer{Key: []byte("k"), Max: 300}}))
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
	robot := &pow.Issuer{Key: []byte("test"), Max: 300}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as, Robot: robot}))
	defer ts.Close()

	text := "Bowling Samstag 16-18 Uhr, 4 Leute"
	var e struct {
		Code string `json:"error"`
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text}, &e); code != 403 || e.Code != "robot_check" {
		t.Fatalf("without proof: %d %q", code, e.Code)
	}
	var ch pow.Challenge
	if code := call(t, "GET", ts.URL+v+"/challenge", "", nil, &ch); code != 200 || ch.MaxNumber != 300 {
		t.Fatalf("challenge: %d %+v", code, ch)
	}
	proof := solve(ch)
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text, "proof": proof}, nil); code != 200 {
		t.Fatalf("with proof: %d", code)
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]any{"text": text, "proof": proof}, &e); code != 403 || e.Code != "robot_check" {
		t.Fatalf("same proof again: %d %q", code, e.Code)
	}
	if calls != 1 {
		t.Fatalf("model called %d times, want 1", calls)
	}
}

// solve answers a robot check the way the widget does.
func solve(ch pow.Challenge) pow.Solution {
	for n := 0; n <= ch.MaxNumber; n++ {
		h := sha256.Sum256([]byte(ch.Salt + strconv.Itoa(n)))
		if hex.EncodeToString(h[:]) == ch.Challenge {
			return pow.Solution{Algorithm: ch.Algorithm, Challenge: ch.Challenge, Number: n, Salt: ch.Salt, Signature: ch.Signature}
		}
	}
	return pow.Solution{}
}

// proof fetches and answers a robot check for the venue at base.
func proof(t *testing.T, base string) pow.Solution {
	t.Helper()
	var ch pow.Challenge
	if code := call(t, "GET", base+"/challenge", "", nil, &ch); code != 200 {
		t.Fatalf("challenge: %d", code)
	}
	return solve(ch)
}
