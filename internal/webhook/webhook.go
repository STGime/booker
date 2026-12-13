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
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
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

// MaxAge: a delivery not sent by then is given up (the backoff ends
// about then too).
const MaxAge = 26 * time.Hour

// MaxAttempts: tries before a delivery is given up.
var MaxAttempts = len(Backoff) + 1

// ErrInvalid wraps booking.ErrInvalid (400 invalid_request).
var ErrInvalid = booking.ErrInvalid

// Service sends and manages a venue's webhooks.
type Service struct {
	Store store.Store
	Now   func() time.Time
	// Allowed: whether the venue's plan includes webhooks (nil: all do).
	// Events of a venue without them are not recorded or sent.
	Allowed func(ctx context.Context, venueID string) bool
	// AllowPrivate lets endpoints use http:// and private or local
	// addresses (tests and local development only).
	AllowPrivate bool
	// Client: nil = the safe default (no redirects, public addresses only).
	Client *http.Client

	mu    sync.Mutex
	tests map[string]time.Time // endpoint -> last test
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
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if p := u.Port(); p != "" && !allowedPort(uint16(atoi(p))) {
		return fmt.Errorf("%w: the webhook URL may only use port 443 or 8443", ErrInvalid)
	}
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
	if err != nil {
		return nil, err
	}
	if len(ds) > limit {
		ds = ds[:limit]
	}
	return ds, nil
}

// ---- sending ----

// Parallel: deliveries sent at once (per Fire call, and per Retry run).
const Parallel = 4

// FireBudget: how long Fire keeps sending one endpoint's queue; the rest
// is left to Retry. PendingGrace: Retry leaves untried deliveries alone
// this long (Fire may still be sending them), well above FireBudget.
const (
	FireBudget   = 2 * time.Minute
	PendingGrace = 15 * time.Minute
)

// sendSlots caps outgoing sends across the process.
var sendSlots = make(chan struct{}, 16)

// RetryBudget: the longest a Retry run sends (the rest waits for the next
// run), so one venue's slow endpoints never hold up other jobs.
var RetryBudget = 3 * time.Minute

// eventID: once-only events (a booking is created or paid once) get an id
// derived from the booking, so a repeated call (a retried series request)
// can't report them twice; others get a random one.
func eventID(webhookID, event, bookingID string) string {
	if bookingID != "" && (event == Created || event == Paid) {
		h := sha256.Sum256([]byte(webhookID + "\x00" + event + "\x00" + bookingID))
		return "evt_" + hex.EncodeToString(h[:12])
	}
	return newID("evt_")
}

// Fire records and sends events about bookings to every endpoint of the
// venue that wants them. All deliveries are logged before the first send,
// so none is lost if the server stops; failures are retried later (Retry).
// Fire never fails its caller.
func (s *Service) Fire(ctx context.Context, venueID, event string, bookingIDs ...string) {
	if s == nil || len(bookingIDs) == 0 {
		return
	}
	if s.Allowed != nil && !s.Allowed(ctx, venueID) {
		return
	}
	ws, err := s.Store.Webhooks(ctx, venueID)
	if err != nil {
		slog.Warn("webhooks", "venue", venueID, "err", err)
		return
	}
	type job struct {
		w store.Webhook
		d store.Delivery
	}
	var jobs []job
	for _, w := range ws {
		if w.Disabled || !slices.Contains(w.Events, event) {
			continue
		}
		for _, id := range bookingIDs {
			d := store.Delivery{ID: eventID(w.ID, event, id), VenueID: venueID, WebhookID: w.ID, Event: event, BookingID: id,
				Status: store.EmailPending, CreatedAt: s.now().UTC()}
			if err := s.Store.InsertDelivery(ctx, d); errors.Is(err, store.ErrConflict) {
				continue // reported before
			} else if err != nil {
				slog.Warn("webhook log", "venue", venueID, "err", err)
				continue
			}
			jobs = append(jobs, job{w, d})
		}
	}
	// one queue per endpoint (in order), endpoints side by side
	byHook := map[string][]job{}
	var order []string
	for _, j := range jobs {
		if _, ok := byHook[j.w.ID]; !ok {
			order = append(order, j.w.ID)
		}
		byHook[j.w.ID] = append(byHook[j.w.ID], j)
	}
	queues := make([]func(), 0, len(order))
	for _, id := range order {
		q := byHook[id]
		queues = append(queues, func() {
			start := time.Now()
			for _, j := range q {
				if time.Since(start) > FireBudget {
					return // the rest is Retry's
				}
				if d := s.deliver(ctx, j.w, j.d); d.Status != store.EmailSent {
					return // this endpoint is failing: the rest waits for Retry
				}
			}
		})
	}
	runAll(queues)
}

// runAll runs fs with at most Parallel at a time and waits for them.
func runAll(fs []func()) {
	sem := make(chan struct{}, Parallel)
	var wg sync.WaitGroup
	for _, f := range fs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			f()
		}()
	}
	wg.Wait()
}

// Test sends a ping to one endpoint now and returns the logged delivery.
// At most one test per endpoint every TestEvery.
func (s *Service) Test(ctx context.Context, venueID, id string) (store.Delivery, error) {
	w, err := s.Get(ctx, venueID, id)
	if err != nil {
		return store.Delivery{}, err
	}
	if !s.testAllowed(w.ID) {
		return store.Delivery{}, fmt.Errorf("%w: wait a few seconds before the next test", ErrInvalid)
	}
	d := store.Delivery{ID: newID("evt_"), VenueID: venueID, WebhookID: w.ID, Event: Ping, Status: store.EmailPending, CreatedAt: s.now().UTC()}
	if err := s.Store.InsertDelivery(ctx, d); err != nil {
		return d, err
	}
	return s.deliver(ctx, w, d), nil
}

// TestEvery: the shortest time between two tests of one endpoint.
const TestEvery = 10 * time.Second

func (s *Service) testAllowed(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tests == nil {
		s.tests = map[string]time.Time{}
	}
	now := s.now()
	for k, t := range s.tests {
		if now.Sub(t) > TestEvery {
			delete(s.tests, k)
		}
	}
	if _, ok := s.tests[id]; ok {
		return false
	}
	s.tests[id] = now
	return true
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
	sendSlots <- struct{}{}
	defer func() { <-sendSlots }()
	now := s.now().UTC()
	d.Attempts++
	d.TriedAt = &now
	body, err := s.payload(ctx, d)
	if err == nil {
		d.Code, err = s.post(ctx, w, d.ID, body)
	}
	if err != nil && ctx.Err() != nil {
		return d // our own deadline, not the endpoint's fault: tried again later as it was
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

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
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
		switch {
		case errors.Is(err, errAddress):
			return 0, errAddress // never say what a name resolved to
		case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
			return 0, errors.New("no answer in time")
		}
		return 0, errors.New("no answer (connection failed)")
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
	if s.AllowPrivate {
		return openClient
	}
	return strictClient
}

// errAddress: the endpoint's address is not public.
var errAddress = errors.New("address not allowed")

// strictClient: no proxy, no redirects, and connections to public
// addresses on the allowed ports only, checked on the address actually
// dialled (so a name that resolves to an internal address is refused
// too). openClient: the same without the address check (development).
var strictClient, openClient = newClient(false), newClient(true)

func newClient(allowPrivate bool) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		if allowPrivate {
			return nil
		}
		ap, err := netip.ParseAddrPort(address)
		if err != nil || !public(ap.Addr()) || !allowedPort(ap.Port()) {
			return errAddress
		}
		return nil
	}}
	return &http.Client{
		Timeout: Timeout,
		Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second,
			ResponseHeaderTimeout: Timeout, MaxIdleConns: 20, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// allowedPort: https endpoints on the usual ports only (no probing of
// other services through the platform's address).
func allowedPort(p uint16) bool { return p == 443 || p == 8443 }

// notPublic: special-purpose ranges beyond what netip reports.
var notPublic = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64",
		"2001::/32", "2001:db8::/32", "2002::/16", "fec0::/10"} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// public: a globally routable unicast address.
func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// Retry sends failed deliveries again when their backoff has passed and
// removes old log entries. It sends for at most RetryBudget, endpoints
// side by side, and stops an endpoint's queue at its first failure, so a
// slow or broken endpoint costs one try per run.
func (s *Service) Retry(ctx context.Context) []error {
	if s == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, RetryBudget)
	defer cancel()
	ids, err := s.Store.VenueIDs(ctx)
	if err != nil {
		return []error{err}
	}
	var errs []error
	now := s.now()
	var queues []func()
	if len(ids) > 1 { // a different start each run: no venue always last
		k := int(now.UnixNano() % int64(len(ids)))
		ids = append(ids[k:], ids[:k]...)
	}
	for _, vid := range ids {
		if ctx.Err() != nil {
			break
		}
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
		byHook := map[string][]store.Delivery{}
		for _, d := range open {
			i := slices.IndexFunc(ws, func(w store.Webhook) bool { return w.ID == d.WebhookID })
			if i < 0 || ws[i].Disabled {
				d.Status, d.Error = store.EmailGaveUp, "webhook removed or switched off"
				_ = s.Store.UpdateDelivery(ctx, d)
				continue
			}
			if now.Sub(d.CreatedAt) > MaxAge { // also those queued behind a dead endpoint
				d.Status, d.Error = store.EmailGaveUp, "not delivered within a day"
				_ = s.Store.UpdateDelivery(ctx, d)
				continue
			}
			if due(d, now) {
				byHook[d.WebhookID] = append(byHook[d.WebhookID], d)
			}
		}
		for _, w := range ws {
			q := byHook[w.ID]
			if len(q) == 0 {
				continue
			}
			queues = append(queues, func() {
				for _, d := range q {
					if ctx.Err() != nil {
						return
					}
					if d = s.deliver(ctx, w, d); d.Status != store.EmailSent {
						return // failing: one try per run
					}
				}
			})
		}
	}
	runAll(queues)
	return errs
}

// due: a pending delivery not tried yet (after PendingGrace: Fire may
// still be sending it), or a failed one whose backoff has passed.
func due(d store.Delivery, now time.Time) bool {
	if d.TriedAt == nil {
		return now.Sub(d.CreatedAt) >= PendingGrace
	}
	n := max(d.Attempts, 1)
	if n > len(Backoff) {
		return true
	}
	return !now.Before(d.TriedAt.Add(Backoff[n-1]))
}
