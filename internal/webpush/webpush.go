// Package webpush sends Web Push notifications (RFC 8030) with an
// encrypted payload (RFC 8291, aes128gcm) and VAPID (RFC 8292), using only
// the standard library.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// Subscription: what the browser's PushManager gives (keys base64url).
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// pushHosts: the push services browsers use. Endpoints come from the
// browser, so the server only ever posts to these (no requests to
// addresses someone typed in).
var pushHosts = []string{
	"fcm.googleapis.com",                // Chrome, Edge, Android
	"updates.push.services.mozilla.com", // Firefox
	"push.apple.com",                    // Safari, iOS (web.push.apple.com)
	"notify.windows.com",                // Edge on Windows (*.notify.windows.com)
}

// AllowedEndpoint reports whether an endpoint is an https URL of a known
// push service.
func AllowedEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(endpoint) > 1000 {
		return false
	}
	h := u.Hostname()
	for _, r := range h { // plain ASCII only: Unicode case folding (İ → i) must not turn a lookalike domain into a push service
		if r > 0x7e || r < 0x21 {
			return false
		}
	}
	h = asciiLower(h)
	for _, p := range pushHosts {
		if h == p || strings.HasSuffix(h, "."+p) {
			return true
		}
	}
	return false
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// Keys: the server's VAPID key pair (P-256).
type Keys struct{ priv *ecdsa.PrivateKey }

// NewKeys makes a key pair.
func NewKeys() (*Keys, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Keys{k}, nil
}

// Private: the private scalar (32 bytes) to store; KeysFrom reads it back.
func (k *Keys) Private() []byte {
	return k.priv.D.FillBytes(make([]byte, 32))
}

// KeysFrom restores a key pair from Private().
func KeysFrom(d []byte) (*Keys, error) {
	if len(d) != 32 {
		return nil, errors.New("webpush: bad private key")
	}
	pk, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return nil, err
	}
	pub := pk.PublicKey().Bytes() // 0x04 || X || Y
	priv := &ecdsa.PrivateKey{D: new(big.Int).SetBytes(d)}
	priv.Curve = elliptic.P256()
	priv.X, priv.Y = new(big.Int).SetBytes(pub[1:33]), new(big.Int).SetBytes(pub[33:])
	return &Keys{priv}, nil
}

// PublicKey: the uncompressed public key, base64url (the browser's
// applicationServerKey).
func (k *Keys) PublicKey() string { return b64.EncodeToString(k.publicBytes()) }

func (k *Keys) publicBytes() []byte {
	out := make([]byte, 65)
	out[0] = 4
	k.priv.X.FillBytes(out[1:33])
	k.priv.Y.FillBytes(out[33:])
	return out
}

// VAPID: the Authorization header for a push to endpoint (RFC 8292).
func (k *Keys) VAPID(endpoint, subject string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	signing := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signing + "." + b64.EncodeToString(sig) + ", k=" + k.PublicKey(), nil
}

// recordSize: the record size written in the header (one record).
const recordSize = 4096

// MaxPayload: the longest plaintext that fits one record.
const MaxPayload = recordSize - 16 - 1 - 86

// Encrypt encrypts a payload for a subscription (RFC 8291, aes128gcm, one
// record).
func Encrypt(sub Subscription, plaintext []byte) ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return encrypt(sub, plaintext, as, salt)
}

func encrypt(sub Subscription, plaintext []byte, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plaintext) > MaxPayload {
		return nil, errors.New("webpush: payload too long")
	}
	uaRaw, err := b64.DecodeString(strings.TrimRight(sub.P256dh, "="))
	if err != nil {
		return nil, fmt.Errorf("webpush: p256dh: %w", err)
	}
	auth, err := b64.DecodeString(strings.TrimRight(sub.Auth, "="))
	if err != nil || len(auth) != 16 {
		return nil, errors.New("webpush: bad auth secret")
	}
	ua, err := ecdh.P256().NewPublicKey(uaRaw)
	if err != nil {
		return nil, fmt.Errorf("webpush: p256dh: %w", err)
	}
	secret, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	prkKey, err := hkdf.Extract(sha256.New, secret, auth)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(uaRaw)+string(asPub), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record := append(append([]byte{}, plaintext...), 0x02) // last record
	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(recordSize))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(gcm.Seal(nil, nonce, record, nil))
	return out.Bytes(), nil
}

// ErrGone: the subscription no longer exists (unsubscribed, expired);
// remove it.
var ErrGone = errors.New("webpush: subscription gone")

// Sender posts notifications.
type Sender struct {
	Keys    *Keys
	Subject string // "mailto:…" contact for the push services
	Client  *http.Client
	Now     func() time.Time
}

// Send pushes payload to sub (TTL: how long the service keeps it for an
// offline device). Endpoints that aren't known push services are refused.
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, ttl time.Duration) error {
	if !AllowedEndpoint(sub.Endpoint) {
		return errors.New("webpush: not a push service endpoint")
	}
	return s.send(ctx, sub, payload, ttl)
}

func (s *Sender) send(ctx context.Context, sub Subscription, payload []byte, ttl time.Duration) error {
	body, err := Encrypt(sub, payload)
	if err != nil {
		return err
	}
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	auth, err := s.Keys.VAPID(sub.Endpoint, s.Subject, now())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(ttl.Seconds())))
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", auth)
	c := s.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := c.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone || res.StatusCode == http.StatusForbidden:
		return ErrGone // 403: made with another VAPID key, can never work again
	case res.StatusCode >= 300:
		return fmt.Errorf("webpush: push service answered %d", res.StatusCode)
	}
	return nil
}
