// Package webhook reports a venue's booking events to the endpoints the
// venue registered: signed JSON POSTs (Standard Webhooks headers), logged
// per endpoint and retried with backoff by the emails job.
package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// Events a webhook can subscribe to.
const (
	Created   = "booking.created"   // a new booking (any status)
	Confirmed = "booking.confirmed" // staff confirmed a request
	Changed   = "booking.changed"   // moved, resized or details changed
	Cancelled = "booking.cancelled" // cancelled or declined
	Paid      = "booking.paid"      // the deposit was paid
	Ping      = "ping"              // the test button (never retried)
)

// Events lists the events endpoints can subscribe to.
var Events = []string{Created, Confirmed, Changed, Cancelled, Paid}

// Limits.
const (
	MaxPerVenue    = 10
	MaxURL         = 500
	MaxDescription = 100
	// Timeout per delivery.
	Timeout = 10 * time.Second
	// KeepLog: deliveries older than this are removed.
	KeepLog = 30 * 24 * time.Hour
)

// Backoff after the n-th failed attempt (n = 1 …); after the last one the
// delivery is given up (about a day after the event).
var Backoff = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}

// MaxAttempts: tries before a delivery is given up.
var MaxAttempts = len(Backoff) + 1

// ErrInvalid wraps booking.ErrInvalid (400 invalid_request).
var ErrInvalid = booking.ErrInvalid

// Service sends and manages a venue's webhooks.
type Service struct {
	Store store.Store
	Now   func() time.Time
	// AllowPrivate lets endpoints use http:// and private or local
	// addresses (tests and local development only).
	AllowPrivate bool
	// Client: nil = the safe default (no redirects, public addresses only).
	Client *http.Client
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func newID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// NewSecret: "whsec_" + base64 of 24 random bytes (Standard Webhooks).
func NewSecret() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return "whsec_" + base64.StdEncoding.EncodeToString(b[:])
}

// Sign returns the webhook-signature header for a payload.
func Sign(secret, id string, ts int64, body []byte) string {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		key = []byte(secret)
	}
	m := hmac.New(sha256.New, key)
	fmt.Fprintf(m, "%s.%d.", id, ts)
	m.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// ---- endpoints ----

// Input is what staff set on a webhook.
type Input struct {
	URL         *string   `json:"url"`
	Events      *[]string `json:"events"`
	Description *string   `json:"description"`
	Disabled    *bool     `json:"disabled"`
}

func (s *Service) checkURL(raw string) error {
	u, err := url.Parse(raw)
	switch {
	case err != nil || len(raw) > MaxURL || u.Host == "" || u.User != nil || u.Fragment != "":
		return fmt.Errorf("%w: the webhook URL must be a full https:// address", ErrInvalid)
	case u.Scheme != "https" && !(s.AllowPrivate && u.Scheme == "http"):
		return fmt.Errorf("%w: the webhook URL must start with https://", ErrInvalid)
	}
	if s.AllowPrivate {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") {
		return fmt.Errorf("%w: the webhook URL must be a public address", ErrInvalid)
	}
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil && !public(ip) {
		return fmt.Errorf("%w: the webhook URL must be a public address", ErrInvalid)
	}
	return nil
}

func cleanEvents(in []string) ([]string, error) {
	var out []string
	for _, e := range in {
		if !slices.Contains(Events, e) {
			return nil, fmt.Errorf("%w: unknown webhook event %q", ErrInvalid, e)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: choose at least one event", ErrInvalid)
	}
	return out, nil
}

func (s *Service) apply(w *store.Webhook, in Input) error {
	if in.URL != nil {
		u := strings.TrimSpace(*in.URL)
		if err := s.checkURL(u); err != nil {
			return err
		}
		w.URL = u
	}
	if in.Events != nil {
		ev, err := cleanEvents(*in.Events)
		if err != nil {
			return err
		}
		w.Events = ev
	}
	if in.Description != nil {
		d := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(d) > MaxDescription || strings.ContainsAny(d, "\r\n") {
			return fmt.Errorf("%w: the description is one line of at most %d characters", ErrInvalid, MaxDescription)
		}
		w.Description = d
	}
	if in.Disabled != nil {
		w.Disabled = *in.Disabled
	}
	return nil
}

// Create adds an endpoint; the answer holds its secret (the only time).
func (s *Service) Create(ctx context.Context, venueID, by string, in Input) (store.Webhook, error) {
	if in.URL == nil || in.Events == nil {
		return store.Webhook{}, fmt.Errorf("%w: url and events are required", ErrInvalid)
	}
	ws, err := s.Store.Webhooks(ctx, venueID)
	if err != nil {
		return store.Webhook{}, err
	}
	if len(ws) >= MaxPerVenue {
		return store.Webhook{}, fmt.Errorf("%w: at most %d webhooks", ErrInvalid, MaxPerVenue)
	}
	w := store.Webhook{ID: newID("wh_"), VenueID: venueID, Secret: NewSecret(), CreatedBy: by, CreatedAt: s.now().UTC()}
	if err := s.apply(&w, in); err != nil {
		return store.Webhook{}, err
	}
	return w, s.Store.PutWebhook(ctx, w)
}

// Get: the venue's endpoint (ErrNotFound for another venue's).
func (s *Service) Get(ctx context.Context, venueID, id string) (store.Webhook, error) {
	ws, err := s.Store.Webhooks(ctx, venueID)
	if err != nil {
		return store.Webhook{}, err
	}
	for _, w := range ws {
		if w.ID == id {
			return w, nil
		}
	}
	return store.Webhook{}, store.ErrNotFound
}

// Update changes the given settings.
func (s *Service) Update(ctx context.Context, venueID, id string, in Input) (store.Webhook, error) {
	w, err := s.Get(ctx, venueID, id)
	if err != nil {
		return w, err
	}
	if err := s.apply(&w, in); err != nil {
		return store.Webhook{}, err
	}
	return w, s.Store.PutWebhook(ctx, w)
}

// RotateSecret gives the endpoint a new secret (returned once).
func (s *Service) RotateSecret(ctx context.Context, venueID, id string) (store.Webhook, error) {
	w, err := s.Get(ctx, venueID, id)
	if err != nil {
		return w, err
	}
	w.Secret = NewSecret()
	return w, s.Store.PutWebhook(ctx, w)
}

// Delete removes an endpoint (its log stays until it ages out).
func (s *Service) Delete(ctx context.Context, venueID, id string) error {
	return s.Store.DeleteWebhook(ctx, venueID, id)
}

// Deliveries: an endpoint's recent deliveries, newest first.
func (s *Service) Deliveries(ctx context.Context, venueID, id string, limit int) ([]store.Delivery, error) {
	if _, err := s.Get(ctx, venueID, id); err != nil {
		return nil, err
	}
	ds, err := s.Store.WebhookDeliveries(ctx, venueID, id)
	if len(ds) > limit {
		ds = ds[:limit]
	}
	return ds, err
}

// ---- sending ----

// Fire records and sends an event about a booking to every endpoint of
// the venue that wants it. Failures are retried later (Retry); Fire never
// fails its caller.
func (s *Service) Fire(ctx context.Context, venueID, event, bookingID string) {
	if s == nil {
		return
	}
	ws, err := s.Store.Webhooks(ctx, venueID)
	if err != nil {
		slog.Warn("webhooks", "venue", venueID, "err", err)
		return
	}
	for _, w := range ws {
		if w.Disabled || !slices.Contains(w.Events, event) {
			continue
		}
		d := store.Delivery{ID: newID("evt_"), VenueID: venueID, WebhookID: w.ID, Event: event, BookingID: bookingID,
			Status: store.EmailPending, CreatedAt: s.now().UTC()}
		if err := s.Store.InsertDelivery(ctx, d); err != nil {
			slog.Warn("webhook log", "venue", venueID, "err", err)
			continue
		}
		s.deliver(ctx, w, d)
	}
}

// Test sends a ping to one endpoint now and returns the logged delivery.
func (s *Service) Test(ctx context.Context, venueID, id string) (store.Delivery, error) {
	w, err := s.Get(ctx, venueID, id)
	if err != nil {
		return store.Delivery{}, err
	}
	d := store.Delivery{ID: newID("evt_"), VenueID: venueID, WebhookID: w.ID, Event: Ping, Status: store.EmailPending, CreatedAt: s.now().UTC()}
	if err := s.Store.InsertDelivery(ctx, d); err != nil {
		return d, err
	}
	return s.deliver(ctx, w, d), nil
}

// Payload is what an endpoint receives.
type Payload struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	CreatedAt time.Time `json:"createdAt"`
	VenueID   string    `json:"venueId"`
	// Data: {"booking": …} as it is when sent (retries send the current
	// state); empty for ping.
	Data map[string]any `json:"data"`
}

func (s *Service) payload(ctx context.Context, d store.Delivery) ([]byte, error) {
	p := Payload{ID: d.ID, Type: d.Event, CreatedAt: d.CreatedAt, VenueID: d.VenueID, Data: map[string]any{}}
	if d.BookingID != "" {
		b, err := s.Store.GetBooking(ctx, d.BookingID)
		if err != nil {
			return nil, err
		}
		if b.VenueID != d.VenueID {
			return nil, store.ErrNotFound
		}
		b.ManageToken = "" // the guest's secret
		p.Data["booking"] = b
	}
	return json.Marshal(p)
}

// deliver sends one try and logs it.
func (s *Service) deliver(ctx context.Context, w store.Webhook, d store.Delivery) store.Delivery {
	now := s.now().UTC()
	d.Attempts++
	d.TriedAt = &now
	body, err := s.payload(ctx, d)
	if err == nil {
		d.Code, err = s.post(ctx, w, d.ID, body)
	}
	switch {
	case err == nil:
		d.Status, d.Error, d.SentAt = store.EmailSent, "", &now
	case errors.Is(err, store.ErrNotFound) || d.Event == Ping || d.Attempts >= MaxAttempts:
		d.Status, d.Error = store.EmailGaveUp, short(err.Error())
	default:
		d.Status, d.Error = store.EmailFailed, short(err.Error())
	}
	if err := s.Store.UpdateDelivery(context.WithoutCancel(ctx), d); err != nil {
		slog.Warn("webhook log", "delivery", d.ID, "err", err)
	}
	return d
}

func short(s string) string {
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

func (s *Service) post(ctx context.Context, w store.Webhook, id string, body []byte) (int, error) {
	if err := s.checkURL(w.URL); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := s.now().Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", brand.Get().Name+"-Webhooks/1")
	req.Header.Set("webhook-id", id)
	req.Header.Set("webhook-timestamp", strconv.FormatInt(ts, 10))
	req.Header.Set("webhook-signature", Sign(w.Secret, id, ts, body))
	res, err := s.client().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is the venue's own; keep the reason short
		}
		return 0, fmt.Errorf("no answer: %v", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

func (s *Service) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return safeClient(s.AllowPrivate)
}

// safeClient: no proxy, no redirects, and (unless allowed) connections to
// public addresses only, checked on the address actually dialled (so a
// name that resolves to an internal address is refused too).
func safeClient(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if allowPrivate {
			return nil
		}
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !public(ap.Addr()) {
			return errors.New("address not allowed")
		}
		return nil
	}}
	return &http.Client{
		Timeout: Timeout,
		Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: Timeout, MaxIdleConns: 10, IdleConnTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// public: a globally routable unicast address.
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() &&
		!ip.IsUnspecified() && !ip.IsMulticast() && !cgnat.Contains(ip) &&
		!netip.MustParsePrefix("64:ff9b::/96").Contains(ip) && !netip.MustParsePrefix("2001:db8::/32").Contains(ip) &&
		!netip.MustParsePrefix("198.18.0.0/15").Contains(ip) && !netip.MustParsePrefix("192.0.0.0/24").Contains(ip)
}

// Retry sends failed deliveries again when their backoff has passed and
// removes old log entries. Run it with the emails job.
func (s *Service) Retry(ctx context.Context) []error {
	if s == nil {
		return nil
	}
	ids, err := s.Store.VenueIDs(ctx)
	if err != nil {
		return []error{err}
	}
	var errs []error
	now := s.now()
	for _, vid := range ids {
		if err := s.Store.DeleteDeliveries(ctx, vid, now.Add(-KeepLog)); err != nil {
			errs = append(errs, fmt.Errorf("%s: webhook log: %w", vid, err))
		}
		open, err := s.Store.OpenDeliveries(ctx, vid)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: webhooks: %w", vid, err))
			continue
		}
		if len(open) == 0 {
			continue
		}
		ws, err := s.Store.Webhooks(ctx, vid)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: webhooks: %w", vid, err))
			continue
		}
		for _, d := range open {
			i := slices.IndexFunc(ws, func(w store.Webhook) bool { return w.ID == d.WebhookID })
			if i < 0 || ws[i].Disabled {
				d.Status, d.Error = store.EmailGaveUp, "webhook removed or switched off"
				_ = s.Store.UpdateDelivery(ctx, d)
				continue
			}
			if !due(d, now) {
				continue
			}
			s.deliver(ctx, ws[i], d)
		}
	}
	return errs
}

// due: a pending delivery not tried yet (after a minute: it may still be
// sending), or a failed one whose backoff has passed.
func due(d store.Delivery, now time.Time) bool {
	if d.TriedAt == nil {
		return now.Sub(d.CreatedAt) >= time.Minute
	}
	n := max(d.Attempts, 1)
	if n > len(Backoff) {
		return true
	}
	return !now.Before(d.TriedAt.Add(Backoff[n-1]))
}
