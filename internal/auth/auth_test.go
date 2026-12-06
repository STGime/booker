package auth_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
)

var ctx = context.Background()

type fake struct {
	key       *ecdsa.PrivateKey
	kid       string
	jwksCalls atomic.Int32
	users     map[string]*auth.User
}

func newFake(t *testing.T) (*fake, *auth.Eurobase) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	f := &fake{key: k, kid: "k1", users: map[string]*auth.User{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/auth/.well-known/jwks.json":
			f.jwksCalls.Add(1)
			b := func(n []byte) string { return base64.RawURLEncoding.EncodeToString(n) }
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]string{"kid": f.kid, "kty": "EC", "crv": "P-256",
				"x": b(f.key.X.FillBytes(make([]byte, 32))), "y": b(f.key.Y.FillBytes(make([]byte, 32)))}}})
		case r.URL.Path == "/v1/auth/admin/users":
			// like a fuzzy search: everything that contains the text
			var out []auth.User
			for _, u := range f.users {
				if strings.Contains(u.Email, r.URL.Query().Get("email")) {
					out = append(out, *u)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"users": out, "total": len(out)})
		case strings.HasPrefix(r.URL.Path, "/v1/auth/admin/users/"):
			if r.Header.Get("apikey") != "eb_sk_test" {
				w.WriteHeader(401)
				return
			}
			rest := strings.TrimPrefix(r.URL.Path, "/v1/auth/admin/users/")
			id, action, _ := strings.Cut(rest, "/")
			u, ok := f.users[id]
			if !ok {
				w.WriteHeader(404)
				return
			}
			if action == "suspend" {
				now := time.Now()
				if r.Method == http.MethodPost {
					if u.BannedAt != nil {
						w.WriteHeader(404)
						return
					}
					u.BannedAt = &now
				} else {
					u.BannedAt = nil
				}
			}
			_ = json.NewEncoder(w).Encode(u)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return f, &auth.Eurobase{BaseURL: srv.URL, SecretKey: "eb_sk_test", ProjectID: "proj"}
}

func (f *fake) token(t *testing.T, claims map[string]any, mods ...func(h map[string]any)) string {
	h := map[string]any{"alg": "ES256", "kid": f.kid, "typ": "JWT"}
	for _, m := range mods {
		m(h)
	}
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	in := enc(h) + "." + enc(claims)
	sum := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, f.key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	sig := append(r.FillBytes(make([]byte, 32)), s.FillBytes(make([]byte, 32))...)
	return in + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func good() map[string]any {
	return map[string]any{"sub": "u1", "email": "Anna@Example.com", "iss": "eurobase", "aud": "proj", "type": "enduser", "exp": time.Now().Add(time.Hour).Unix()}
}

func TestVerify(t *testing.T) {
	f, e := newFake(t)
	c, err := e.Verify(ctx, "Bearer "+f.token(t, good()))
	if err != nil || c.UserID != "u1" || c.Email != "anna@example.com" {
		t.Fatalf("%+v %v", c, err)
	}
	with := func(k string, v any) map[string]any { m := good(); m[k] = v; return m }
	bad := map[string]string{
		"expired":       f.token(t, with("exp", time.Now().Add(-time.Second).Unix())),
		"other project": f.token(t, with("aud", "other")),
		"platform":      f.token(t, with("type", "platform")),
		"issuer":        f.token(t, with("iss", "someone")),
		"no subject":    f.token(t, with("sub", "")),
		"hs256":         f.token(t, good(), func(h map[string]any) { h["alg"] = "HS256" }),
		"unknown key":   f.token(t, good(), func(h map[string]any) { h["kid"] = "nope" }),
		"garbage":       "a.b.c",
		"empty":         "",
	}
	tampered := f.token(t, good())
	p := strings.Split(tampered, ".")
	b, _ := json.Marshal(with("sub", "admin"))
	p[1] = base64.RawURLEncoding.EncodeToString(b)
	bad["tampered"] = strings.Join(p, ".")
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	f2 := &fake{key: other, kid: f.kid}
	bad["other key"] = f2.token(t, good())
	for name, tok := range bad {
		if _, err := e.Verify(ctx, tok); !errors.Is(err, auth.ErrToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// keys are cached: unknown kids don't hammer the key endpoint
	if n := f.jwksCalls.Load(); n > 2 {
		t.Errorf("jwks fetched %d times", n)
	}
}

func TestUserCacheAndSuspend(t *testing.T) {
	f, e := newFake(t)
	f.users["u1"] = &auth.User{ID: "u1", Email: "anna@example.com"}
	u, err := e.User(ctx, "u1")
	if err != nil || u.BannedAt != nil {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := e.User(ctx, "gone"); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("gone: %v", err)
	}
	if err := e.Suspend(ctx, "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := e.Suspend(ctx, "u1", true); err != nil {
		t.Fatalf("suspending twice: %v", err)
	}
	if u, _ := e.User(ctx, "u1"); u.BannedAt == nil {
		t.Fatal("suspension not seen (cache not dropped)")
	}
	if err := e.Suspend(ctx, "u1", false); err != nil {
		t.Fatal(err)
	}
	if u, _ := e.User(ctx, "u1"); u.BannedAt != nil {
		t.Fatal("unsuspend not seen")
	}
}

func TestUserByEmailExactOnly(t *testing.T) {
	f, e := newFake(t)
	f.users["u1"] = &auth.User{ID: "u1", Email: "max@x.de"}
	f.users["u2"] = &auth.User{ID: "u2", Email: "max@x.de.evil"}
	if u, err := e.UserByEmail(ctx, " MAX@x.de "); err != nil || u.ID != "u1" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, err := e.UserByEmail(ctx, "ax@x.de"); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("partial match accepted: %v", err)
	}
}

func TestUserByEmailNoUnicodeFolding(t *testing.T) {
	f, e := newFake(t)
	f.users["u1"] = &auth.User{ID: "u1", Email: "\u212aim@x.de"} // Kelvin sign
	if _, err := e.UserByEmail(ctx, "kim@x.de"); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("kelvin sign matched k: %v", err)
	}
}

func TestUnknownKidsDontHammerTheKeySet(t *testing.T) {
	f, e := newFake(t)
	if _, err := e.Verify(ctx, f.token(t, good())); err != nil {
		t.Fatal(err)
	}
	before := f.jwksCalls.Load()
	done := make(chan struct{})
	for i := 0; i < 50; i++ {
		go func() {
			_, _ = e.Verify(ctx, f.token(t, good(), func(h map[string]any) { h["kid"] = "made-up" }))
			done <- struct{}{}
		}()
	}
	for i := 0; i < 50; i++ {
		<-done
	}
	if n := f.jwksCalls.Load() - before; n > 0 {
		t.Fatalf("key set fetched %d times for made-up kids right after a fetch", n)
	}
}
