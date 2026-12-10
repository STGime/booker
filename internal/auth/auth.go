// Package auth checks who calls the API: venue staff signed in with
// Eurobase Auth (ES256 access tokens, checked locally against the
// project's public keys) and reads their account (suspended? email
// confirmed?) through the Eurobase user admin API.
package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrToken     = errors.New("invalid or expired sign-in")
	ErrSuspended = errors.New("account suspended")
	ErrNoUser    = errors.New("user not found")
)

// Claims of a verified end-user access token.
type Claims struct {
	UserID string
	Email  string
	Expiry time.Time
	// IssuedAt: when the token was made (zero if it doesn't say).
	IssuedAt time.Time
}

// User is an account as the Eurobase user admin API returns it.
type User struct {
	ID               string          `json:"id"`
	Email            string          `json:"email"`
	DisplayName      string          `json:"display_name"`
	Locale           *string         `json:"locale"`
	Metadata         json.RawMessage `json:"metadata,omitempty"`
	BannedAt         *time.Time      `json:"banned_at"`
	LastSignInAt     *time.Time      `json:"last_sign_in_at"`
	EmailConfirmedAt *time.Time      `json:"email_confirmed_at"`
	CreatedAt        time.Time       `json:"created_at"`
}

// Eurobase talks to one project's auth endpoints.
type Eurobase struct {
	BaseURL   string // https://<project>.eurobase.app
	SecretKey string // eb_sk_…, for the user admin API
	ProjectID string // optional: required token audience
	HTTP      *http.Client
	Now       func() time.Time

	mu      sync.Mutex
	fetchMu sync.Mutex // one key-set fetch at a time
	keys    map[string]*ecdsa.PublicKey
	fetched time.Time
	failed  time.Time
	users   map[string]cachedUser
}

type cachedUser struct {
	u   User
	err error
	at  time.Time
}

// UserTTL: how long account state (suspension, confirmation) is cached.
const UserTTL = time.Minute

func (e *Eurobase) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Eurobase) client() *http.Client {
	if e.HTTP != nil {
		return e.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// Verify checks an access token's signature (ES256, project key),
// issuer, audience, type and expiry.
func (e *Eurobase) Verify(ctx context.Context, token string) (Claims, error) {
	token = strings.TrimSpace(strings.TrimPrefix(token, "Bearer "))
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, ErrToken
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if decodePart(parts[0], &hdr) != nil || hdr.Alg != "ES256" {
		return Claims{}, ErrToken
	}
	key, err := e.key(ctx, hdr.Kid)
	if err != nil {
		return Claims{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return Claims{}, ErrToken
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(key, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return Claims{}, ErrToken
	}
	var c struct {
		Sub   string `json:"sub"`
		Email string `json:"email"`
		Exp   int64  `json:"exp"`
		Iat   int64  `json:"iat"`
		Iss   string `json:"iss"`
		Aud   any    `json:"aud"`
		Type  string `json:"type"`
	}
	if decodePart(parts[1], &c) != nil || c.Sub == "" || c.Iss != "eurobase" || c.Type != "enduser" {
		return Claims{}, ErrToken
	}
	if e.ProjectID != "" && !hasAudience(c.Aud, e.ProjectID) {
		return Claims{}, ErrToken
	}
	exp := time.Unix(c.Exp, 0)
	if !e.now().Before(exp) {
		return Claims{}, ErrToken
	}
	var iat time.Time
	if c.Iat > 0 {
		iat = time.Unix(c.Iat, 0)
	}
	return Claims{UserID: c.Sub, Email: asciiLower(c.Email), Expiry: exp, IssuedAt: iat}, nil
}

func hasAudience(aud any, want string) bool {
	switch a := aud.(type) {
	case string:
		return a == want
	case []any:
		for _, x := range a {
			if x == want {
				return true
			}
		}
	}
	return false
}

func decodePart(s string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key returns the project's public key with this id, fetching the key set
// at most once an hour (and once more for an unknown id, at most every
// 30 seconds, after a key rotation).
func (e *Eurobase) key(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	e.mu.Lock()
	k, ok := e.keys[kid]
	stale := e.now().Sub(e.fetched) > time.Hour
	recent := e.now().Sub(e.fetched) < 30*time.Second
	e.mu.Unlock()
	if ok && !stale {
		return k, nil
	}
	if !ok && recent && e.keys != nil {
		return nil, ErrToken
	}
	e.fetchMu.Lock()
	defer e.fetchMu.Unlock()
	e.mu.Lock()
	if k2, ok2 := e.keys[kid]; ok2 && e.now().Sub(e.fetched) <= time.Hour { // fetched meanwhile
		e.mu.Unlock()
		return k2, nil
	} else if !ok2 && e.keys != nil && e.now().Sub(e.fetched) < 30*time.Second { // just fetched: unknown kid
		e.mu.Unlock()
		return nil, ErrToken
	}
	backoff := e.now().Sub(e.failed) < 10*time.Second
	e.mu.Unlock()
	if backoff {
		if ok {
			return k, nil
		}
		return nil, errors.New("auth: key set unavailable")
	}
	keys, err := e.fetchKeys(ctx)
	if err != nil {
		e.mu.Lock()
		e.failed = e.now()
		e.mu.Unlock()
		if ok { // keep using the known key if the fetch fails
			return k, nil
		}
		return nil, err
	}
	e.mu.Lock()
	e.keys, e.fetched = keys, e.now()
	e.mu.Unlock()
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, ErrToken
}

func (e *Eurobase) fetchKeys(ctx context.Context) (map[string]*ecdsa.PublicKey, error) {
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	if err := e.call(ctx, http.MethodGet, "/v1/auth/.well-known/jwks.json", false, nil, &set); err != nil {
		return nil, fmt.Errorf("auth: fetching keys: %w", err)
	}
	keys := map[string]*ecdsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "EC" || k.Crv != "P-256" {
			continue
		}
		x, err1 := base64.RawURLEncoding.DecodeString(k.X)
		y, err2 := base64.RawURLEncoding.DecodeString(k.Y)
		if err1 != nil || err2 != nil {
			continue
		}
		pk := &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}
		if !pk.Curve.IsOnCurve(pk.X, pk.Y) {
			continue
		}
		keys[k.Kid] = pk
	}
	if len(keys) == 0 {
		return nil, errors.New("auth: no usable keys")
	}
	return keys, nil
}

// User returns an account, cached for UserTTL. ErrNoUser if it is gone.
func (e *Eurobase) User(ctx context.Context, id string) (User, error) {
	e.mu.Lock()
	c, ok := e.users[id]
	e.mu.Unlock()
	if ok && e.now().Sub(c.at) < UserTTL {
		return c.u, c.err
	}
	var u User
	err := e.call(ctx, http.MethodGet, "/v1/auth/admin/users/"+url.PathEscape(id), true, nil, &u)
	var he *HTTPError
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		err = ErrNoUser
	}
	if err != nil && !errors.Is(err, ErrNoUser) {
		return User{}, err // not cached: try again on the next request
	}
	e.mu.Lock()
	if e.users == nil {
		e.users = map[string]cachedUser{}
	}
	e.users[id] = cachedUser{u, err, e.now()}
	e.mu.Unlock()
	return u, err
}

// Forget drops a cached account (after suspending it, say).
func (e *Eurobase) Forget(id string) {
	e.mu.Lock()
	delete(e.users, id)
	e.mu.Unlock()
}

// Users lists accounts, newest first (page from 1).
func (e *Eurobase) Users(ctx context.Context, page, perPage int, search string) ([]User, int, error) {
	q := url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(perPage)}}
	if search != "" {
		q.Set("search", search)
	}
	var r struct {
		Users []User `json:"users"`
		Total int    `json:"total"`
	}
	err := e.call(ctx, http.MethodGet, "/v1/auth/admin/users?"+q.Encode(), true, nil, &r)
	return r.Users, r.Total, err
}

// UserByEmail finds an account by its exact email (ErrNoUser if none).
func (e *Eurobase) UserByEmail(ctx context.Context, email string) (User, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return User{}, ErrNoUser
	}
	q := url.Values{"email": {asciiLower(email)}, "per_page": {"50"}}
	var r struct {
		Users []User `json:"users"`
	}
	if err := e.call(ctx, http.MethodGet, "/v1/auth/admin/users?"+q.Encode(), true, nil, &r); err != nil {
		return User{}, err
	}
	// only an exact match counts, whatever the filter does
	want := asciiLower(email)
	var found []User
	for _, u := range r.Users {
		if asciiLower(strings.TrimSpace(u.Email)) == want {
			found = append(found, u)
		}
	}
	if len(found) != 1 {
		return User{}, ErrNoUser
	}
	return found[0], nil
}

// Suspend blocks sign-ins and revokes refresh tokens (on=false lifts it).
func (e *Eurobase) Suspend(ctx context.Context, id string, on bool) error {
	m := http.MethodPost
	if !on {
		m = http.MethodDelete
	}
	err := e.call(ctx, m, "/v1/auth/admin/users/"+url.PathEscape(id)+"/suspend", true, nil, nil)
	var he *HTTPError
	if errors.As(err, &he) && he.Status == http.StatusNotFound {
		// already in that state (or gone): check
		u, uerr := e.fresh(ctx, id)
		if uerr != nil {
			return uerr
		}
		if (u.BannedAt != nil) == on {
			err = nil
		}
	}
	e.Forget(id)
	return err
}

func (e *Eurobase) fresh(ctx context.Context, id string) (User, error) {
	e.Forget(id)
	return e.User(ctx, id)
}

// HTTPError is a non-2xx answer.
type HTTPError struct {
	Status int
	Code   string
	Msg    string
}

func (h *HTTPError) Error() string {
	return fmt.Sprintf("eurobase auth: %d %s %s", h.Status, h.Code, h.Msg)
}

func (e *Eurobase) call(ctx context.Context, method, path string, secret bool, body, out any) error {
	var rd *strings.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = strings.NewReader(string(b))
	}
	var req *http.Request
	var err error
	if rd != nil {
		req, err = http.NewRequestWithContext(ctx, method, strings.TrimRight(e.BaseURL, "/")+path, rd)
	} else {
		req, err = http.NewRequestWithContext(ctx, method, strings.TrimRight(e.BaseURL, "/")+path, nil)
	}
	if err != nil {
		return err
	}
	if secret {
		req.Header.Set("apikey", e.SecretKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := e.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var eb struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.NewDecoder(res.Body).Decode(&eb)
		return &HTTPError{Status: res.StatusCode, Code: eb.Code, Msg: eb.Error}
	}
	if out == nil || res.StatusCode == http.StatusNoContent {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// asciiLower lowercases A-Z only (no Unicode folding: "K" and the Kelvin
// sign are different addresses).
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
