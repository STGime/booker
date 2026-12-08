// Package pow is the robot check in front of the free-text search: a
// proof of work with ALTCHA (altcha.org, open source, self-hosted), the
// same setup as the Eurobase console's signup. The API hands out a signed
// challenge; the browser searches for the counter whose PBKDF2 key starts
// with the given prefix (a few hundred derivations, about a second); the
// question carries the solution. No third party, no cookie.
//
// It makes every question cost the client CPU time; it does not prove a
// human. The rate limits in front of the model call do the rest.
package pow

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync"
	"time"

	altcha "github.com/altcha-org/altcha-lib-go/v2"
)

const (
	Algorithm = "PBKDF2/SHA-256"
	// Cost: PBKDF2 iterations per try.
	Cost = 5000
	// TTL: how long a challenge can be answered (typing included).
	TTL = 10 * time.Minute
	// The secret counter is drawn from [0, max): the browser tries from 0,
	// so about max/2 derivations. Many questions in a short time make new
	// challenges harder.
	DefaultMax     = 1000
	DefaultBusyMax = 5000
	BusyThreshold  = 60
	BusyWindow     = 15 * time.Minute
)

// Claimer records a used answer; false when it was used before. Shared by
// all instances (the store), so an answer works once anywhere.
type Claimer func(ctx context.Context, key string, until time.Time) (bool, error)

// Issuer makes and checks challenges. Secret (32+ bytes) must be the same
// on every instance.
type Issuer struct {
	Secret       string
	Claim        Claimer // nil: remembered in this instance only
	Max, BusyMax int     // 0: the defaults
	Now          func() time.Time

	mu     sync.Mutex
	recent []time.Time          // answered questions within BusyWindow
	used   map[string]time.Time // without Claim
}

func (is *Issuer) now() time.Time {
	if is.Now != nil {
		return is.Now()
	}
	return time.Now()
}

// the two HMAC keys of the protocol, derived from the one secret
func (is *Issuer) keys() (sig, key string) {
	return "booker/robot-check/signature/" + is.Secret, "booker/robot-check/key/" + is.Secret
}

// New makes a challenge that only counts for scope (a venue).
func (is *Issuer) New(scope string) (altcha.Challenge, error) {
	max := is.Max
	if max == 0 {
		max = DefaultMax
	}
	if is.Busy() {
		max = is.BusyMax
		if max == 0 {
			max = DefaultBusyMax
		}
	}
	counter := rand.IntN(max)
	expires := is.now().Add(TTL)
	sig, key := is.keys()
	return altcha.CreateChallenge(altcha.CreateChallengeOptions{
		Algorithm:              Algorithm,
		Cost:                   Cost,
		KeyLength:              32,
		Counter:                &counter,
		DeriveKey:              altcha.DeriveKeyPBKDF2(),
		ExpiresAt:              &expires,
		Data:                   map[string]any{"venue": scope},
		HMACSignatureSecret:    sig,
		HMACKeySignatureSecret: key,
	})
}

// Verify checks an answer for scope and uses it up. It returns why it was
// refused ("invalid", "expired", "replayed"), or "" when it is good.
func (is *Issuer) Verify(ctx context.Context, p altcha.Payload, scope string) string {
	pp := p.Challenge.Parameters
	// only challenges as we issue them: refusing others early keeps a
	// forged cost from reaching the slow path
	if pp.Algorithm != Algorithm || pp.Cost != Cost || pp.KeyLength != 32 || pp.KeySignature == "" || pp.ExpiresAt == 0 {
		return "invalid"
	}
	if v, _ := pp.Data["venue"].(string); v != scope {
		return "invalid"
	}
	if is.now().Unix() > pp.ExpiresAt {
		return "expired"
	}
	sig, key := is.keys()
	res, err := altcha.VerifySolution(altcha.VerifySolutionOptions{
		Challenge: p.Challenge, Solution: p.Solution, DeriveKey: altcha.DeriveKeyPBKDF2(),
		HMACSignatureSecret: sig, HMACKeySignatureSecret: key,
	})
	switch {
	case err != nil || !res.Verified && !res.Expired:
		return "invalid"
	case res.Expired:
		return "expired"
	}
	// the signature is unique per challenge (random nonce and salt)
	until := time.Unix(pp.ExpiresAt, 0).Add(time.Minute)
	if is.Claim != nil {
		ok, err := is.Claim(ctx, "robot:"+p.Challenge.Signature, until)
		if err == nil {
			if !ok {
				return "replayed"
			}
			return ""
		}
		// store trouble (e.g. throttled during a flood): fall back to this
		// instance's memory, so an answer still can't be replayed here
		slog.Warn("robot check: shared replay check failed; checking locally", "err", err)
	}
	is.mu.Lock()
	defer is.mu.Unlock()
	if is.used == nil {
		is.used = map[string]time.Time{}
	}
	now := is.now()
	for k, u := range is.used {
		if now.After(u) {
			delete(is.used, k)
		}
	}
	if _, seen := is.used[p.Challenge.Signature]; seen {
		return "replayed"
	}
	is.used[p.Challenge.Signature] = until
	return ""
}

// Record counts an answered question, for the harder challenges when busy.
// Counted per instance: with several instances the threshold applies to each.
// Only questions that got through count, so refused ones can't make it
// harder for everyone.
func (is *Issuer) Record() {
	is.mu.Lock()
	defer is.mu.Unlock()
	is.pruneLocked()
	is.recent = append(is.recent, is.now())
}

// Busy reports whether many questions came in lately.
func (is *Issuer) Busy() bool {
	is.mu.Lock()
	defer is.mu.Unlock()
	is.pruneLocked()
	return len(is.recent) >= BusyThreshold
}

func (is *Issuer) pruneLocked() {
	cut := is.now().Add(-BusyWindow)
	i := 0
	for i < len(is.recent) && is.recent[i].Before(cut) {
		i++
	}
	is.recent = is.recent[i:]
}
