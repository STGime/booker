package booking

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/store"
)

// API keys let an integrator's system (a POS, a website, a script) use one
// venue's admin API without a person's login. The secret is shown once;
// only its SHA-256 is stored. A key has one of the access levels of team
// members (view, book, admin); admin keys still cannot manage the team or
// API keys, which takes a person.
const (
	// APIKeyPrefix starts every secret, so leaked keys are easy to find.
	APIKeyPrefix = "vk_"
	// MaxAPIKeys: active keys per venue.
	MaxAPIKeys = 10
)

// ErrAPIKey: the key is unknown or revoked.
var ErrAPIKey = errors.New("invalid or revoked API key")

// LooksLikeAPIKey: a bearer token that is an API key (not a login).
func LooksLikeAPIKey(tok string) bool { return strings.HasPrefix(tok, APIKeyPrefix) }

// validKeyFormat: exactly as CreateAPIKey makes them (prefix + 40 base62),
// so malformed tokens never reach the store.
func validKeyFormat(tok string) bool {
	rest, ok := strings.CutPrefix(tok, APIKeyPrefix)
	if !ok || len(rest) != apiKeyLen {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if strings.IndexByte(base62, rest[i]) < 0 {
			return false
		}
	}
	return true
}

func hashKey(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// apiKeyLen: base62 characters after the prefix.
const apiKeyLen = 40

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

func newSecret() string {
	b := make([]byte, apiKeyLen)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(base62))))
		if err != nil {
			panic(err)
		}
		b[i] = base62[n.Int64()]
	}
	return APIKeyPrefix + string(b)
}

// CreateAPIKey makes a key for the venue and returns its secret (shown
// once) with the stored key.
func (s *Service) CreateAPIKey(ctx context.Context, venueID, name, scope, by string) (string, store.APIKey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 60 || strings.ContainsAny(name, "\r\n") {
		return "", store.APIKey{}, fmt.Errorf("%w: a key needs a name of at most 60 characters", ErrInvalid)
	}
	if scope = store.NormRole(scope); scope == "" {
		return "", store.APIKey{}, fmt.Errorf("%w: scope is view, book or admin", ErrInvalid)
	}
	if _, err := s.Engine(ctx, venueID); err != nil {
		return "", store.APIKey{}, err
	}
	unlock := s.lock("apikeys-" + venueID)
	defer unlock()
	ks, err := s.Store.APIKeys(ctx, venueID)
	if err != nil {
		return "", store.APIKey{}, err
	}
	active := 0
	for _, k := range ks {
		if k.RevokedAt == nil {
			active++
		}
	}
	if active >= MaxAPIKeys {
		return "", store.APIKey{}, fmt.Errorf("%w: at most %d API keys per venue; revoke one first", ErrInvalid, MaxAPIKeys)
	}
	secret := newSecret()
	k := store.APIKey{ID: hashKey(secret), VenueID: venueID, Name: name, Prefix: secret[:len(APIKeyPrefix)+6], Scope: scope,
		CreatedBy: by, CreatedAt: s.Now().UTC()}
	if err := s.Store.InsertAPIKey(ctx, k); err != nil {
		return "", store.APIKey{}, err
	}
	return secret, k, nil
}

// APIKeys lists a venue's keys (without secrets), revoked ones included.
func (s *Service) APIKeys(ctx context.Context, venueID string) ([]store.APIKey, error) {
	return s.Store.APIKeys(ctx, venueID)
}

// RevokeAPIKey stops a key at once on this instance (others within
// apiKeyCacheTTL).
func (s *Service) RevokeAPIKey(ctx context.Context, venueID, id string) (store.APIKey, error) {
	k, err := s.Store.GetAPIKey(ctx, id)
	if err != nil || k.VenueID != venueID {
		return store.APIKey{}, store.ErrNotFound
	}
	if k.RevokedAt == nil {
		now := s.Now().UTC()
		k.RevokedAt = &now
		if err := s.Store.UpdateAPIKey(ctx, k, "revoked_at"); err != nil {
			return store.APIKey{}, err
		}
	}
	s.keyRevoked.Store(k.ID, struct{}{}) // before dropping the cache: no lookup in flight can re-add it
	s.keyCache.Delete(k.ID)
	return k, nil
}

// apiKeyCacheTTL: how long a checked key is trusted without reading it
// again (so a revoke reaches other instances within this time).
const apiKeyCacheTTL = 30 * time.Second

type keyCacheEntry struct {
	k  store.APIKey
	at time.Time
}

// keyUsed: last_used_at is written at most this often per key.
const keyUsedEvery = 10 * time.Minute

// AuthAPIKey checks a secret and returns its key.
func (s *Service) AuthAPIKey(ctx context.Context, secret string) (store.APIKey, error) {
	if !validKeyFormat(secret) {
		return store.APIKey{}, ErrAPIKey
	}
	id := hashKey(secret)
	now := s.Now()
	if _, gone := s.keyRevoked.Load(id); gone {
		return store.APIKey{}, ErrAPIKey
	}
	if c, ok := s.keyCache.Load(id); ok {
		if e := c.(keyCacheEntry); now.Sub(e.at) >= 0 && now.Sub(e.at) < apiKeyCacheTTL {
			return e.k, nil
		}
	}
	k, err := s.Store.GetAPIKey(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.APIKey{}, ErrAPIKey
	}
	if err != nil {
		return store.APIKey{}, err
	}
	if k.RevokedAt != nil {
		s.keyCache.Delete(id)
		return store.APIKey{}, ErrAPIKey
	}
	if k.LastUsedAt == nil || now.Sub(*k.LastUsedAt) > keyUsedEvery {
		t := now.UTC()
		k.LastUsedAt = &t
		_ = s.Store.UpdateAPIKey(ctx, k, "last_used_at") // best effort
	}
	s.keyCache.Store(id, keyCacheEntry{k: k, at: now})
	if _, gone := s.keyRevoked.Load(id); gone { // revoked while we read it
		s.keyCache.Delete(id)
		return store.APIKey{}, ErrAPIKey
	}
	return k, nil
}
