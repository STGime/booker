package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

var ctx = context.Background()

type receiver struct {
	mu   sync.Mutex
	code int
	got  []*http.Request
	body [][]byte
}

func (r *receiver) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	b, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got, r.body = append(r.got, req), append(r.body, b)
	w.WriteHeader(r.code)
}

func (r *receiver) n() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func setup(t *testing.T) (*Service, *store.Memory, *receiver, string, *time.Time) {
	t.Helper()
	mem := store.NewMemory()
	if err := mem.PutVenue(ctx, engine.Venue{ID: "v", Name: "V", TimeZone: "Europe/Berlin"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	rcv := &receiver{code: 204}
	ts := httptest.NewServer(rcv)
	t.Cleanup(ts.Close)
	s := &Service{Store: mem, Now: func() time.Time { return now }, AllowPrivate: true}
	return s, mem, rcv, ts.URL, &now
}

func strp(s string) *string          { return &s }
func evs(e ...string) *[]string      { return &e }
func boolp(b bool) *bool             { return &b }
func in(u string, e ...string) Input { return Input{URL: strp(u), Events: evs(e...)} }

func TestCreateValidates(t *testing.T) {
	s := &Service{Store: store.NewMemory()}
	for _, c := range []struct {
		url    string
		events []string
	}{
		{"http://hooks.example.com/x", []string{Created}},     // not https
		{"https://localhost/x", []string{Created}},            // local
		{"https://127.0.0.1/x", []string{Created}},            // loopback
		{"https://10.1.2.3/x", []string{Created}},             // private
		{"https://[::1]/x", []string{Created}},                // loopback v6
		{"https://169.254.169.254/latest", []string{Created}}, // metadata
		{"https://user:pw@hooks.example.com/x", []string{Created}},
		{"https://intranet/x", []string{Created}},
		{"https://hooks.example.com/x", nil},
		{"https://hooks.example.com/x", []string{"booking.deleted"}},
		{"https://hooks.example.com/" + strings.Repeat("a", MaxURL), []string{Created}},
		{"https://hooks.example.com:22/x", []string{Created}}, // other ports
		{"https://localhost./x", []string{Created}},
	} {
		if _, err := s.Create(ctx, "v", "me", in(c.url, c.events...)); !errors.Is(err, booking.ErrInvalid) {
			t.Errorf("%s %v: %v", c.url, c.events, err)
		}
	}
	w, err := s.Create(ctx, "v", "me", in("https://hooks.example.com/x", Created, Created, Paid))
	if err != nil || len(w.Events) != 2 || !strings.HasPrefix(w.Secret, "whsec_") || w.CreatedBy != "me" {
		t.Fatalf("create: %+v %v", w, err)
	}
	for i := 1; i < MaxPerVenue; i++ {
		if _, err := s.Create(ctx, "v", "me", in("https://hooks.example.com/x", Created)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(ctx, "v", "me", in("https://hooks.example.com/x", Created)); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("limit: %v", err)
	}
	// another venue's webhook is not found
	if _, err := s.Update(ctx, "other", w.ID, Input{Disabled: boolp(true)}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other venue: %v", err)
	}
	old := w.Secret
	if w, err = s.RotateSecret(ctx, "v", w.ID); err != nil || w.Secret == old {
		t.Fatalf("rotate: %v", err)
	}
}

func TestFireSignsAndLogs(t *testing.T) {
	s, mem, rcv, url, _ := setup(t)
	b := store.Booking{ID: "bk1", VenueID: "v", Name: "Anna", Email: "anna@example.com", ManageToken: "secret-token", Status: store.Confirmed}
	if err := mem.InsertBooking(ctx, b); err != nil {
		t.Fatal(err)
	}
	w, err := s.Create(ctx, "v", "me", in(url+"/hook", Created, Cancelled))
	if err != nil {
		t.Fatal(err)
	}
	off, _ := s.Create(ctx, "v", "me", Input{URL: strp(url + "/off"), Events: evs(Created), Disabled: boolp(true)})
	s.Fire(ctx, "v", Created, "bk1")
	s.Fire(ctx, "v", Paid, "bk1") // not subscribed
	if rcv.n() != 1 {
		t.Fatalf("sent %d", rcv.n())
	}
	r, body := rcv.got[0], rcv.body[0]
	ts, _ := strconv.ParseInt(r.Header.Get("webhook-timestamp"), 10, 64)
	if r.Header.Get("webhook-signature") != Sign(w.Secret, r.Header.Get("webhook-id"), ts, body) || r.URL.Path != "/hook" {
		t.Fatalf("signature: %v", r.Header)
	}
	var p Payload
	if err := json.Unmarshal(body, &p); err != nil || p.Type != Created || p.ID != r.Header.Get("webhook-id") || p.VenueID != "v" {
		t.Fatalf("payload: %s", body)
	}
	if strings.Contains(string(body), "secret-token") || !strings.Contains(string(body), "anna@example.com") {
		t.Fatalf("booking in payload: %s", body)
	}
	ds, _ := s.Deliveries(ctx, "v", w.ID, 50)
	if len(ds) != 1 || ds[0].Status != store.EmailSent || ds[0].Code != 204 || ds[0].Attempts != 1 {
		t.Fatalf("log: %+v", ds)
	}
	if ds, _ := s.Deliveries(ctx, "v", off.ID, 50); len(ds) != 0 {
		t.Fatalf("disabled got: %+v", ds)
	}
}

func TestSignatureMatchesStandardWebhooks(t *testing.T) {
	// the example from the Standard Webhooks spec
	got := Sign("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, []byte(`{"test": 2432232314}`))
	if got != "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=" {
		t.Fatalf("got %s", got)
	}
}

func TestRetriesWithBackoffThenGivesUp(t *testing.T) {
	s, mem, rcv, url, now := setup(t)
	_ = mem.InsertBooking(ctx, store.Booking{ID: "bk1", VenueID: "v"})
	w, _ := s.Create(ctx, "v", "me", in(url, Changed))
	rcv.code = 500
	s.Fire(ctx, "v", Changed, "bk1")
	ds, _ := s.Deliveries(ctx, "v", w.ID, 50)
	if ds[0].Status != store.EmailFailed || ds[0].Code != 500 {
		t.Fatalf("failed: %+v", ds[0])
	}
	s.Retry(ctx) // too early
	if rcv.n() != 1 {
		t.Fatalf("retried early: %d", rcv.n())
	}
	for i, b := range Backoff {
		*now = now.Add(b)
		s.Retry(ctx)
		if rcv.n() != i+2 {
			t.Fatalf("after backoff %d: %d", i, rcv.n())
		}
	}
	ds, _ = s.Deliveries(ctx, "v", w.ID, 50)
	if ds[0].Status != store.EmailGaveUp || ds[0].Attempts != MaxAttempts {
		t.Fatalf("given up: %+v", ds[0])
	}
	*now = now.Add(24 * time.Hour)
	s.Retry(ctx)
	if rcv.n() != MaxAttempts {
		t.Fatal("sent after giving up")
	}

	// a failure that recovers
	rcv.code = 500
	s.Fire(ctx, "v", Changed, "bk1")
	rcv.code = 200
	*now = now.Add(time.Minute)
	s.Retry(ctx)
	ds, _ = s.Deliveries(ctx, "v", w.ID, 1)
	if ds[0].Status != store.EmailSent || ds[0].Attempts != 2 {
		t.Fatalf("recovered: %+v", ds[0])
	}
	// switched off: open deliveries are given up
	rcv.code = 500
	s.Fire(ctx, "v", Changed, "bk1")
	if _, err := s.Update(ctx, "v", w.ID, Input{Disabled: boolp(true)}); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(time.Hour)
	n := rcv.n()
	s.Retry(ctx)
	ds, _ = s.Deliveries(ctx, "v", w.ID, 1)
	if rcv.n() != n || ds[0].Status != store.EmailGaveUp {
		t.Fatalf("off: %+v", ds[0])
	}
	// old log entries are removed
	*now = now.Add(KeepLog + time.Hour)
	s.Retry(ctx)
	if ds, _ := s.Deliveries(ctx, "v", w.ID, 50); len(ds) != 0 {
		t.Fatalf("kept: %d", len(ds))
	}
}

func TestPingIsNotRetried(t *testing.T) {
	s, _, rcv, url, now := setup(t)
	w, _ := s.Create(ctx, "v", "me", in(url, Created))
	rcv.code = 503
	d, err := s.Test(ctx, "v", w.ID)
	if err != nil || d.Status != store.EmailGaveUp || d.Code != 503 {
		t.Fatalf("ping: %+v %v", d, err)
	}
	*now = now.Add(time.Hour)
	s.Retry(ctx)
	if rcv.n() != 1 {
		t.Fatal("ping retried")
	}
}

func TestNoRedirectsAndNoPrivateAddresses(t *testing.T) {
	target := &receiver{code: 200}
	tts := httptest.NewServer(target)
	defer tts.Close()
	redir := httptest.NewServer(http.RedirectHandler(tts.URL, http.StatusFound))
	defer redir.Close()
	s, mem, _, _, _ := setup(t)
	_ = mem.InsertBooking(ctx, store.Booking{ID: "bk1", VenueID: "v"})
	w, _ := s.Create(ctx, "v", "me", in(redir.URL, Created))
	s.Fire(ctx, "v", Created, "bk1")
	ds, _ := s.Deliveries(ctx, "v", w.ID, 1)
	if target.n() != 0 || ds[0].Status != store.EmailFailed || ds[0].Code != 302 {
		t.Fatalf("followed redirect: %d %+v", target.n(), ds[0])
	}
	// the real client refuses internal addresses at dial time (a public
	// name that resolves to one included)
	if _, err := strictClient.Get(tts.URL); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("dialled loopback: %v", err)
	}
	for _, a := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fc00::1", "fe80::1", "::ffff:127.0.0.1", "0.0.0.0", "0.1.2.3", "240.0.0.1", "64:ff9b:1::1", "2002:a00:1::1", "::7f00:1", "fec0::1", "2001::1"} {
		if public(netip.MustParseAddr(a)) {
			t.Errorf("%s counted as public", a)
		}
	}
	if !public(netip.MustParseAddr("51.158.0.1")) || !public(netip.MustParseAddr("2001:bc8::1")) {
		t.Error("public address refused")
	}
}

func TestGoneBookingIsGivenUp(t *testing.T) {
	s, _, rcv, url, _ := setup(t)
	w, _ := s.Create(ctx, "v", "me", in(url, Created))
	s.Fire(ctx, "v", Created, "missing")
	ds, _ := s.Deliveries(ctx, "v", w.ID, 1)
	if rcv.n() != 0 || ds[0].Status != store.EmailGaveUp {
		t.Fatalf("missing booking: %+v", ds[0])
	}
}

func TestOnceOnlyEventsAndDeadlines(t *testing.T) {
	s, mem, rcv, url, now := setup(t)
	_ = mem.InsertBooking(ctx, store.Booking{ID: "bk1", VenueID: "v"})
	_ = mem.InsertBooking(ctx, store.Booking{ID: "bk2", VenueID: "v"})
	w, _ := s.Create(ctx, "v", "me", in(url, Created, Changed))
	// a repeated call (a retried series request) doesn't report a creation twice
	s.Fire(ctx, "v", Created, "bk1", "bk2")
	s.Fire(ctx, "v", Created, "bk1", "bk2")
	if rcv.n() != 2 {
		t.Fatalf("sent %d", rcv.n())
	}
	// changes are reported every time
	s.Fire(ctx, "v", Changed, "bk1")
	s.Fire(ctx, "v", Changed, "bk1")
	if rcv.n() != 4 {
		t.Fatalf("changes: %d", rcv.n())
	}
	// a run cut short by our own deadline doesn't count as a try
	rcv.code = 500
	s.Fire(ctx, "v", Changed, "bk2")
	*now = now.Add(time.Hour)
	done, cancel := context.WithCancel(ctx)
	cancel()
	s.Retry(done)
	ds, _ := s.Deliveries(ctx, "v", w.ID, 50)
	for _, d := range ds {
		if d.BookingID == "bk2" && d.Event == Changed && (d.Attempts != 1 || d.Status != store.EmailFailed) {
			t.Fatalf("deadline counted: %+v", d)
		}
	}
}

func TestFailingEndpointCostsOneTryPerRun(t *testing.T) {
	s, mem, rcv, url, now := setup(t)
	good := &receiver{code: 200}
	gts := httptest.NewServer(good)
	defer gts.Close()
	var ids []string
	for i := 0; i < 5; i++ {
		id := "bk" + strconv.Itoa(i)
		ids = append(ids, id)
		_ = mem.InsertBooking(ctx, store.Booking{ID: id, VenueID: "v"})
	}
	_, _ = s.Create(ctx, "v", "me", in(url, Changed))
	_, _ = s.Create(ctx, "v", "me", in(gts.URL, Changed))
	rcv.code = 500
	s.Fire(ctx, "v", Changed, ids...)
	if rcv.n() != 1 || good.n() != 5 {
		t.Fatalf("fire: broken %d, good %d", rcv.n(), good.n())
	}
	*now = now.Add(time.Hour)
	s.Retry(ctx)
	if rcv.n() != 2 {
		t.Fatalf("retry tried a failing endpoint %d times", rcv.n()-1)
	}
	rcv.code = 200
	*now = now.Add(time.Hour)
	s.Retry(ctx)
	if rcv.n() != 2+5 {
		t.Fatalf("after recovery: %d", rcv.n())
	}
}

func TestRefusedAddressSaysNothingMore(t *testing.T) {
	s := &Service{Store: store.NewMemory()}
	_ = s.Store.PutVenue(ctx, engine.Venue{ID: "v", Name: "V", TimeZone: "Europe/Berlin"})
	// stored directly: a name that resolves to an internal address
	w := store.Webhook{ID: "wh1", VenueID: "v", URL: "https://127.0.0.1.nip.example:443/x", Events: []string{Created}, Secret: NewSecret()}
	_ = s.Store.PutWebhook(ctx, w)
	_, err := s.post(ctx, store.Webhook{URL: "https://127.0.0.1/x", Secret: w.Secret}, "evt_1", []byte("{}"))
	if err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("err: %v", err)
	}
	c := newClient(false)
	_, err = c.Get("https://127.0.0.1:443/")
	if !errors.Is(err, errAddress) {
		t.Fatalf("dial: %v", err)
	}
}

func TestOldDeliveriesAreGivenUp(t *testing.T) {
	s, mem, rcv, url, now := setup(t)
	for _, id := range []string{"bk1", "bk2", "bk3"} {
		_ = mem.InsertBooking(ctx, store.Booking{ID: id, VenueID: "v"})
	}
	w, _ := s.Create(ctx, "v", "me", in(url, Changed))
	rcv.code = 500
	s.Fire(ctx, "v", Changed, "bk1", "bk2", "bk3") // the first fails, the rest waits behind it
	*now = now.Add(MaxAge + time.Hour)
	s.Retry(ctx)
	ds, _ := s.Deliveries(ctx, "v", w.ID, 50)
	for _, d := range ds {
		if d.Status != store.EmailGaveUp {
			t.Fatalf("still open: %+v", d)
		}
	}
	if rcv.n() != 1 {
		t.Fatalf("sent %d", rcv.n())
	}
}

// A venue whose plan has no webhooks (downgraded) records and sends no
// events; once it has them again, new events go out.
func TestFireOnlyWhenThePlanAllows(t *testing.T) {
	s, mem, rcv, url, _ := setup(t)
	if err := mem.InsertBooking(ctx, store.Booking{ID: "bk1", VenueID: "v", Status: store.Confirmed}); err != nil {
		t.Fatal(err)
	}
	w, err := s.Create(ctx, "v", "me", in(url+"/hook", Created, Changed))
	if err != nil {
		t.Fatal(err)
	}
	allowed := false
	s.Allowed = func(_ context.Context, venueID string) bool { return venueID == "v" && allowed }
	s.Fire(ctx, "v", Created, "bk1")
	if ds, _ := s.Deliveries(ctx, "v", w.ID, 50); rcv.n() != 0 || len(ds) != 0 {
		t.Fatalf("not allowed: sent %d, logged %d", rcv.n(), len(ds))
	}
	allowed = true
	s.Fire(ctx, "v", Changed, "bk1")
	if rcv.n() != 1 {
		t.Fatalf("allowed: sent %d", rcv.n())
	}
}
