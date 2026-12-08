package pow_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"

	"github.com/STGime/booker/internal/pow"
)

// solve does what the widget does (altcha-lib's solver in the browser).
func solve(t *testing.T, ch altcha.Challenge) altcha.Payload {
	t.Helper()
	// through JSON, as over the wire
	b, _ := json.Marshal(ch)
	var wire altcha.Challenge
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	s, err := altcha.SolveChallenge(altcha.SolveChallengeOptions{Challenge: wire, DeriveKey: altcha.DeriveKeyPBKDF2()})
	if err != nil || s == nil {
		t.Fatalf("solve: %v", err)
	}
	return altcha.Payload{Challenge: wire, Solution: *s}
}

func setup() (*pow.Issuer, *time.Time) {
	now := time.Now()
	return &pow.Issuer{Secret: "0123456789abcdef0123456789abcdef", Max: 20, BusyMax: 40, Now: func() time.Time { return now }}, &now
}

func TestSolveOnce(t *testing.T) {
	is, _ := setup()
	ctx := context.Background()
	ch, err := is.New("demo")
	if err != nil || ch.Parameters.Algorithm != "PBKDF2/SHA-256" || ch.Signature == "" {
		t.Fatalf("challenge: %+v %v", ch, err)
	}
	p := solve(t, ch)
	if r := is.Verify(ctx, p, "demo"); r != "" {
		t.Fatalf("valid solution refused: %s", r)
	}
	if r := is.Verify(ctx, p, "demo"); r != "replayed" {
		t.Fatalf("second use: %q", r)
	}
}

func TestRejects(t *testing.T) {
	ctx := context.Background()
	cases := map[string]func(*pow.Issuer, *time.Time) (altcha.Payload, string){
		"other venue": func(is *pow.Issuer, _ *time.Time) (altcha.Payload, string) {
			ch, _ := is.New("demo")
			return solve(t, ch), "elsewhere"
		},
		"wrong key": func(is *pow.Issuer, _ *time.Time) (altcha.Payload, string) {
			// (the counter itself is informational: the derived key is the proof)
			ch, _ := is.New("demo")
			p := solve(t, ch)
			p.Solution.DerivedKey = strings.Repeat("0", 64)
			return p, "demo"
		},
		"forged signature": func(is *pow.Issuer, _ *time.Time) (altcha.Payload, string) {
			other := &pow.Issuer{Secret: "another-secret-another-secret-12345", Max: 20}
			ch, _ := other.New("demo")
			return solve(t, ch), "demo"
		},
		"venue changed after signing": func(is *pow.Issuer, _ *time.Time) (altcha.Payload, string) {
			ch, _ := is.New("demo")
			p := solve(t, ch)
			p.Challenge.Parameters.Data = map[string]any{"venue": "elsewhere"}
			return p, "elsewhere"
		},
		"cheaper cost": func(is *pow.Issuer, _ *time.Time) (altcha.Payload, string) {
			ch, _ := is.New("demo")
			p := solve(t, ch)
			p.Challenge.Parameters.Cost = 1
			return p, "demo"
		},
		"empty": func(*pow.Issuer, *time.Time) (altcha.Payload, string) { return altcha.Payload{}, "demo" },
		"expired": func(is *pow.Issuer, now *time.Time) (altcha.Payload, string) {
			ch, _ := is.New("demo")
			p := solve(t, ch)
			*now = now.Add(pow.TTL + time.Minute)
			return p, "demo"
		},
	}
	for name, f := range cases {
		is, now := setup()
		p, scope := f(is, now)
		if r := is.Verify(ctx, p, scope); r == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSharedReplayCheck(t *testing.T) {
	ctx := context.Background()
	claimed := map[string]bool{}
	claim := func(_ context.Context, key string, _ time.Time) (bool, error) {
		if claimed[key] {
			return false, nil
		}
		claimed[key] = true
		return true, nil
	}
	a, _ := setup()
	b, _ := setup()
	a.Claim, b.Claim = claim, claim
	ch, _ := a.New("demo")
	p := solve(t, ch)
	if r := a.Verify(ctx, p, "demo"); r != "" {
		t.Fatal(r)
	}
	if r := b.Verify(ctx, p, "demo"); r != "replayed" {
		t.Fatalf("second instance accepted a used answer: %q", r)
	}
}

func TestHarderWhenBusy(t *testing.T) {
	is, _ := setup()
	if is.Busy() {
		t.Fatal("busy from the start")
	}
	for i := 0; i < pow.BusyThreshold; i++ {
		is.Record()
	}
	if !is.Busy() {
		t.Fatal("not busy after many questions")
	}
}

func TestStoreTroubleFallsBackToMemory(t *testing.T) {
	ctx := context.Background()
	is, _ := setup()
	is.Claim = func(context.Context, string, time.Time) (bool, error) { return false, errors.New("429") }
	ch, _ := is.New("demo")
	p := solve(t, ch)
	if r := is.Verify(ctx, p, "demo"); r != "" {
		t.Fatalf("first use: %q", r)
	}
	if r := is.Verify(ctx, p, "demo"); r != "replayed" {
		t.Fatalf("replayed while the store fails: %q", r)
	}
}
