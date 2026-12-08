package pow_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/STGime/booker/internal/pow"
)

// solve does what the widget does: try numbers until the hash matches.
func solve(t *testing.T, c pow.Challenge) pow.Solution {
	t.Helper()
	for n := 0; n <= c.MaxNumber; n++ {
		h := sha256.Sum256([]byte(c.Salt + strconv.Itoa(n)))
		if hex.EncodeToString(h[:]) == c.Challenge {
			return pow.Solution{Algorithm: c.Algorithm, Challenge: c.Challenge, Number: n, Salt: c.Salt, Signature: c.Signature}
		}
	}
	t.Fatal("no solution")
	return pow.Solution{}
}

func setup() (*pow.Issuer, *time.Time) {
	now := time.Date(2026, 12, 8, 22, 0, 0, 0, time.UTC)
	return &pow.Issuer{Key: []byte("k"), Max: 2000, Now: func() time.Time { return now }}, &now
}

func TestSolveOnce(t *testing.T) {
	is, _ := setup()
	c := is.New("demo")
	if c.Algorithm != "SHA-256" || c.MaxNumber != 2000 || c.Signature == "" {
		t.Fatalf("challenge: %+v", c)
	}
	s := solve(t, c)
	if err := is.Verify(s, "demo"); err != nil {
		t.Fatalf("valid solution: %v", err)
	}
	if err := is.Verify(s, "demo"); !errors.Is(err, pow.ErrUsed) {
		t.Fatalf("second use: %v", err)
	}
}

func TestRejects(t *testing.T) {
	is, now := setup()
	other := &pow.Issuer{Key: []byte("other"), Max: 2000, Now: is.Now}
	cases := map[string]func() (pow.Solution, string){
		"other venue": func() (pow.Solution, string) { return solve(t, is.New("demo")), "elsewhere" },
		"wrong number": func() (pow.Solution, string) {
			s := solve(t, is.New("demo"))
			s.Number++
			return s, "demo"
		},
		"forged signature": func() (pow.Solution, string) { return solve(t, other.New("demo")), "demo" },
		"changed salt": func() (pow.Solution, string) {
			s := solve(t, is.New("demo"))
			s.Salt += "x"
			return s, "demo"
		},
		"empty": func() (pow.Solution, string) { return pow.Solution{}, "demo" },
		"expired": func() (pow.Solution, string) {
			s := solve(t, is.New("demo"))
			*now = now.Add(pow.TTL + time.Second)
			return s, "demo"
		},
	}
	for name, f := range cases {
		s, scope := f()
		if err := is.Verify(s, scope); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestDifficultyVaries(t *testing.T) {
	is, _ := setup()
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		seen[is.New("demo").Challenge] = true
	}
	if len(seen) < 19 {
		t.Fatalf("challenges repeat: %d distinct of 20", len(seen))
	}
}

func TestUsedForgottenAfterExpiry(t *testing.T) {
	is, now := setup()
	for i := 0; i < 50; i++ {
		_ = is.Verify(solve(t, is.New("demo")), "demo")
	}
	*now = now.Add(pow.TTL * 2)
	_ = is.Verify(solve(t, is.New("demo")), "demo") // sweeps: more than 30 s since the last
	if n := is.Remembered(); n != 1 {
		t.Fatalf("used challenges kept after expiry: %d", n)
	}
}

func TestScopeNotExtendable(t *testing.T) {
	// sha256(salt+"95052") == sha256(salt+"9"+"5052"): moving the first
	// digit of the answer onto the salt must not make it valid elsewhere
	is, _ := setup()
	for tries := 0; tries < 200; tries++ {
		s := solve(t, is.New("demo"))
		d := strconv.Itoa(s.Number)
		if len(d) < 2 || d[1] == '0' {
			continue
		}
		s.Salt += d[:1]
		s.Number, _ = strconv.Atoi(d[1:])
		if err := is.Verify(s, "demo"+d[:1]); err == nil {
			t.Fatal("answer accepted for another venue")
		}
		return
	}
	t.Fatal("no suitable challenge")
}
