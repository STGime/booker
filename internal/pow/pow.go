// Package pow is a self-hosted robot check: a proof of work, in the format
// of ALTCHA (altcha.org). The server hands out a signed challenge; the
// browser tries numbers until sha256(salt + number) matches, which takes it
// a moment; the server checks the answer and accepts each one only once.
// No third party, no cookies, nothing about the visitor stored.
//
// It does not stop a determined bot on its own: it makes every request cost
// work and ties it to a fresh, short-lived challenge. The rate limits in
// front of the expensive call do the rest.
package pow

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TTL: how long a challenge can be answered.
const TTL = 5 * time.Minute

var (
	ErrInvalid = errors.New("pow: invalid solution")
	ErrExpired = errors.New("pow: challenge expired")
	ErrUsed    = errors.New("pow: challenge already used")
)

// Challenge: what the browser gets (ALTCHA's field names).
type Challenge struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	MaxNumber int    `json:"maxnumber"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

// Solution: what it sends back.
type Solution struct {
	Algorithm string `json:"algorithm"`
	Challenge string `json:"challenge"`
	Number    int    `json:"number"`
	Salt      string `json:"salt"`
	Signature string `json:"signature"`
}

// Issuer makes and checks challenges. Key must be the same on every
// instance of the API, or an answer only works on the one that asked.
// Used answers are remembered per instance: with several instances one
// answer can be used once on each, which the rate limits cover.
type Issuer struct {
	Key []byte
	Max int // the secret number is drawn from 0..Max; the browser tries half on average
	Now func() time.Time

	mu    sync.Mutex
	used  map[string]time.Time // challenge → when it expires
	swept time.Time
}

func (is *Issuer) now() time.Time {
	if is.Now != nil {
		return is.Now()
	}
	return time.Now()
}

func (is *Issuer) sign(challenge string) string {
	m := hmac.New(sha256.New, is.Key)
	m.Write([]byte(challenge))
	return hex.EncodeToString(m.Sum(nil))
}

// New makes a challenge that is only valid for scope (a venue).
func (is *Issuer) New(scope string) Challenge {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	q := url.Values{"expires": {strconv.FormatInt(is.now().Add(TTL).Unix(), 10)}, "scope": {scope}}
	// ends with "&" like ALTCHA: the answer's digits can't extend the scope
	salt := hex.EncodeToString(b) + "?" + q.Encode() + "&"
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(is.Max)+1))
	h := sha256.Sum256([]byte(salt + n.String()))
	ch := hex.EncodeToString(h[:])
	return Challenge{Algorithm: "SHA-256", Challenge: ch, MaxNumber: is.Max, Salt: salt, Signature: is.sign(ch)}
}

// Verify accepts a correct answer for scope once.
func (is *Issuer) Verify(s Solution, scope string) error {
	if s.Algorithm != "SHA-256" || s.Challenge == "" || s.Number < 0 || s.Number > is.Max {
		return ErrInvalid
	}
	if !hmac.Equal([]byte(is.sign(s.Challenge)), []byte(s.Signature)) {
		return ErrInvalid
	}
	h := sha256.Sum256([]byte(s.Salt + strconv.Itoa(s.Number)))
	if hex.EncodeToString(h[:]) != s.Challenge {
		return ErrInvalid
	}
	// the salt is covered by the signature through the challenge
	_, query, ok := strings.Cut(s.Salt, "?")
	q, err := url.ParseQuery(strings.TrimSuffix(query, "&"))
	if !ok || !strings.HasSuffix(query, "&") || err != nil || q.Get("scope") != scope {
		return ErrInvalid
	}
	exp, err := strconv.ParseInt(q.Get("expires"), 10, 64)
	if err != nil {
		return ErrInvalid
	}
	now := is.now()
	if now.Unix() > exp {
		return ErrExpired
	}
	is.mu.Lock()
	defer is.mu.Unlock()
	if is.used == nil {
		is.used = map[string]time.Time{}
	}
	if now.Sub(is.swept) > 30*time.Second { // not on every call: the map can be large
		is.swept = now
		for c, until := range is.used {
			if now.After(until) {
				delete(is.used, c)
			}
		}
	}
	if _, seen := is.used[s.Challenge]; seen {
		return ErrUsed
	}
	is.used[s.Challenge] = time.Unix(exp, 0)
	return nil
}

// Remembered: how many used challenges are kept (for tests).
func (is *Issuer) Remembered() int {
	is.mu.Lock()
	defer is.mu.Unlock()
	return len(is.used)
}
