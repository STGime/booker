// Package connect is Mollie Connect for venues: a venue connects its own
// Mollie account, and guests' deposits are paid into it (never through
// the platform's account). Tokens are kept encrypted.
package connect

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/store"
)

// Errors.
var (
	ErrOff          = errors.New("connect: Mollie Connect is not set up")
	ErrNotConnected = errors.New("connect: the venue has no Mollie account connected")
	ErrBadState     = errors.New("connect: the link is invalid or expired")
)

// Service connects venues' Mollie accounts and makes their payments.
type Service struct {
	Store store.Store
	OAuth *mollie.OAuth
	// RedirectURI: our callback, as registered with the Mollie app.
	RedirectURI string
	// Testmode: payments in Mollie's test mode (staging).
	Testmode bool
	// APIBase and HTTPClient: for tests.
	APIBase    string
	HTTPClient *http.Client
	Now        func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	on bool
	at time.Time
}

// On: Mollie Connect is set up (client id and secret).
func (s *Service) On() bool { return s != nil && s.OAuth.Configured() }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// key: the token and state key, from the client secret (rotating the
// secret means venues reconnect).
func (s *Service) key(purpose string) []byte {
	h := sha256.Sum256([]byte(purpose + ":" + s.OAuth.ClientSecret))
	return h[:]
}

func (s *Service) seal(plain string) (string, error) {
	block, err := aes.NewCipher(s.key("tokens"))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func (s *Service) open(sealed string) (string, error) {
	raw, err := base64.RawStdEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(s.key("tokens"))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("connect: bad token")
	}
	out, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	return string(out), err
}

// State: signed venue, person and expiry (30 minutes), sent through
// Mollie and checked on the way back.
func (s *Service) state(venueID, by string) string {
	exp := strconv.FormatInt(s.now().Add(30*time.Minute).Unix(), 10)
	payload := base64.RawURLEncoding.EncodeToString([]byte(venueID + "\n" + by + "\n" + exp))
	mac := hmac.New(sha256.New, s.key("state"))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *Service) checkState(st string) (venueID, by string, err error) {
	payload, sig, ok := strings.Cut(st, ".")
	if !ok {
		return "", "", ErrBadState
	}
	mac := hmac.New(sha256.New, s.key("state"))
	mac.Write([]byte(payload))
	want := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return "", "", ErrBadState
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return "", "", ErrBadState
	}
	parts := strings.Split(string(raw), "\n")
	if len(parts) != 3 {
		return "", "", ErrBadState
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || s.now().Unix() > exp {
		return "", "", ErrBadState
	}
	return parts[0], parts[1], nil
}

// AuthURL: where the venue's owner approves the connection in Mollie.
func (s *Service) AuthURL(venueID, by, lang string) (string, error) {
	if !s.On() {
		return "", ErrOff
	}
	locale := map[string]string{"de": "de_DE", "fr": "fr_FR", "en": "en_US"}[lang]
	return s.OAuth.Authorize(s.state(venueID, by), s.RedirectURI, locale), nil
}

func (s *Service) client(token string) *mollie.Client {
	return mollie.NewClient(mollie.Config{APIKey: token, Env: mollie.EnvOAuth, BaseURL: s.APIBase, HTTPClient: s.HTTPClient})
}

// Finish: back from Mollie with a code. Stores the venue's tokens, its
// organization's name and its (first active) website profile.
func (s *Service) Finish(ctx context.Context, code, st string) (string, error) {
	if !s.On() {
		return "", ErrOff
	}
	venueID, by, err := s.checkState(st)
	if err != nil {
		return "", err
	}
	tok, err := s.OAuth.Exchange(ctx, code, s.RedirectURI)
	if err != nil {
		return venueID, err
	}
	c := s.client(tok.AccessToken)
	org, err := c.Organization(ctx)
	if err != nil {
		return venueID, err
	}
	profiles, err := c.Profiles(ctx, s.Testmode)
	if err != nil {
		return venueID, err
	}
	profile := "" // the first verified profile, else the first
	for _, p := range profiles {
		if p.Status == "verified" {
			profile = p.ID
			break
		}
		if profile == "" {
			profile = p.ID
		}
	}
	if profile == "" {
		return venueID, fmt.Errorf("connect: the Mollie account has no website profile yet")
	}
	l := store.MollieLink{ID: venueID, ExpiresAt: s.now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC(), ProfileID: profile, OrgName: org.Name, Testmode: s.Testmode,
		ConnectedAt: s.now().UTC(), ConnectedBy: by}
	if l.AccessToken, err = s.seal(tok.AccessToken); err != nil {
		return venueID, err
	}
	if l.RefreshToken, err = s.seal(tok.RefreshToken); err != nil {
		return venueID, err
	}
	if err := s.Store.PutMollieLink(ctx, l); err != nil {
		return venueID, err
	}
	s.forget(venueID)
	slog.Info("connect: venue connected Mollie", "venue", venueID, "testmode", s.Testmode)
	return venueID, nil
}

// Link: the venue's connection (ErrNotConnected when there is none).
func (s *Service) Link(ctx context.Context, venueID string) (store.MollieLink, error) {
	l, err := s.Store.GetMollieLink(ctx, venueID)
	if errors.Is(err, store.ErrNotFound) {
		return l, ErrNotConnected
	}
	return l, err
}

// Connected: whether the venue's guests can pay deposits online (a
// minute's cache: the booking flow asks often).
func (s *Service) Connected(ctx context.Context, venueID string) bool {
	if !s.On() || s.Store == nil {
		return false
	}
	s.mu.Lock()
	if c, ok := s.cache[venueID]; ok && s.now().Sub(c.at) < time.Minute {
		s.mu.Unlock()
		return c.on
	}
	s.mu.Unlock()
	l, err := s.Store.GetMollieLink(ctx, venueID)
	on := err == nil && l.FailedAt == nil
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string]cached{}
	}
	s.cache[venueID] = cached{on: on, at: s.now()}
	s.mu.Unlock()
	return on
}

func (s *Service) forget(venueID string) {
	s.mu.Lock()
	delete(s.cache, venueID)
	s.mu.Unlock()
}

// Disconnect removes the venue's connection (Mollie keeps the account;
// the owner can revoke the app there too).
func (s *Service) Disconnect(ctx context.Context, venueID string) error {
	err := s.Store.DeleteMollieLink(ctx, venueID)
	s.forget(venueID)
	return err
}

// api: a client with a current access token (refreshed when it is about
// to run out). A refresh Mollie refuses marks the link failed: the venue
// reconnects.
func (s *Service) api(ctx context.Context, venueID string) (*mollie.Client, store.MollieLink, error) {
	if !s.On() {
		return nil, store.MollieLink{}, ErrOff
	}
	l, err := s.Link(ctx, venueID)
	if err != nil {
		return nil, l, err
	}
	if l.FailedAt != nil {
		return nil, l, ErrNotConnected
	}
	if s.now().Add(2 * time.Minute).Before(l.ExpiresAt) {
		tok, err := s.open(l.AccessToken)
		if err == nil {
			return s.client(tok), l, nil
		}
	}
	refresh, err := s.open(l.RefreshToken)
	if err != nil {
		return nil, l, err
	}
	tok, err := s.OAuth.Refresh(ctx, refresh)
	if errors.Is(err, mollie.ErrUnauthorized) || errors.Is(err, mollie.ErrInvalidRequest) {
		t := s.now().UTC()
		l.FailedAt = &t
		_ = s.Store.PutMollieLink(ctx, l)
		s.forget(venueID)
		slog.Warn("connect: refresh refused, venue must reconnect", "venue", venueID, "err", err)
		return nil, l, ErrNotConnected
	}
	if err != nil {
		return nil, l, err
	}
	if l.AccessToken, err = s.seal(tok.AccessToken); err != nil {
		return nil, l, err
	}
	if tok.RefreshToken != "" {
		if l.RefreshToken, err = s.seal(tok.RefreshToken); err != nil {
			return nil, l, err
		}
	}
	l.ExpiresAt = s.now().Add(time.Duration(tok.ExpiresIn) * time.Second).UTC()
	if err := s.Store.PutMollieLink(ctx, l); err != nil {
		return nil, l, err
	}
	return s.client(tok.AccessToken), l, nil
}

// Deposit asks the guest to pay a booking's deposit into the venue's
// account: the checkout URL. Mollie calls webhookURL on every change.
func (s *Service) Deposit(ctx context.Context, b store.Booking, currency, description, locale, redirectURL, webhookURL string) (string, error) {
	c, l, err := s.api(ctx, b.VenueID)
	if err != nil {
		return "", err
	}
	p, err := c.CreatePayment(ctx, mollie.PaymentCreateRequest{
		Amount: mollie.AmountFromCents(int(b.Deposit), currency), Description: description, RedirectURL: redirectURL, WebhookURL: webhookURL,
		Metadata: map[string]string{"booking": b.ID, "venue": b.VenueID}, Locale: locale, ProfileID: l.ProfileID, Testmode: l.Testmode,
	}, mollie.WithIdempotencyKey("deposit:"+b.ID+":"+strconv.FormatInt(b.Deposit, 10)+":"+s.now().UTC().Format("200601021504")))
	if err != nil {
		return "", err
	}
	if p.Links.Checkout == nil || p.Links.Checkout.Href == "" {
		return "", fmt.Errorf("connect: no checkout link from Mollie")
	}
	return p.Links.Checkout.Href, nil
}

// Payment: a deposit payment's status and its booking (from the venue's
// account, as Mollie's webhook only names the id).
func (s *Service) Payment(ctx context.Context, venueID, paymentID string) (status, bookingID string, err error) {
	c, l, err := s.api(ctx, venueID)
	if err != nil {
		return "", "", err
	}
	p, err := c.GetPaymentTest(ctx, paymentID, l.Testmode)
	if err != nil {
		return "", "", err
	}
	if p.Metadata["venue"] != venueID {
		return "", "", fmt.Errorf("connect: payment of another venue")
	}
	return p.Status, p.Metadata["booking"], nil
}

// Refund pays a deposit back (once per booking: Mollie keeps the
// idempotency key for a day, and the caller clears the amount due).
func (s *Service) Refund(ctx context.Context, b store.Booking, currency string) error {
	if b.RefundDue <= 0 || !strings.HasPrefix(b.PaymentID, "tr_") {
		return nil
	}
	c, l, err := s.api(ctx, b.VenueID)
	if err != nil {
		return err
	}
	_, err = c.CreateRefund(ctx, b.PaymentID, mollie.RefundCreateRequest{Amount: mollie.AmountFromCents(int(b.RefundDue), currency),
		Description: "Cancelled booking " + strings.ToUpper(b.ID[:min(8, len(b.ID))]), Metadata: map[string]string{"booking": b.ID}, Testmode: l.Testmode},
		mollie.WithIdempotencyKey("refund:"+b.ID))
	return err
}
