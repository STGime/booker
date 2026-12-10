package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webhook"
)

func TestWebhooks(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	var heads []http.Header
	var bodies [][]byte
	rcv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(b, &p)
		mu.Lock()
		got, heads, bodies = append(got, p), append(heads, r.Header), append(bodies, b)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer rcv.Close()

	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	api := httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"},
		Webhooks: &webhook.Service{Store: svc.Store, Now: svc.Now, AllowPrivate: true}})
	ts := httptest.NewServer(api)
	defer ts.Close()
	adm := ts.URL + "/v1/admin/venues/schwarzlicht-insel"

	var created httpapi.WebhookView
	if code := call(t, "POST", adm+"/webhooks", "secret", map[string]any{"url": rcv.URL + "/in", "events": []string{"booking.created", "booking.cancelled"}, "description": "CRM"}, &created); code != 201 || !strings.HasPrefix(created.Secret, "whsec_") {
		t.Fatalf("create: %d %+v", code, created)
	}
	var list struct {
		Webhooks []map[string]any
		Events   []string
	}
	call(t, "GET", adm+"/webhooks", "secret", nil, &list)
	if len(list.Webhooks) != 1 || list.Webhooks[0]["secret"] != nil || len(list.Events) != 5 {
		t.Fatalf("list: %+v", list)
	}

	// an online booking and its cancellation reach the endpoint, signed
	body := map[string]any{"offer": "bowling", "guests": 4, "date": "2026-12-05", "duration": 60, "start": "2026-12-05T16:00:00+01:00",
		"name": "Anna", "email": "anna@example.com"}
	var b struct {
		ID, ManageToken string
	}
	if code := call(t, "POST", ts.URL+v+"/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/cancel?notify=0", "secret", nil, nil); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	api.WaitEmails()
	mu.Lock()
	// events can arrive out of order (each is sent on its own)
	if len(got) == 2 && got[0]["type"] == "booking.cancelled" {
		got[0], got[1], heads[0], heads[1], bodies[0], bodies[1] = got[1], got[0], heads[1], heads[0], bodies[1], bodies[0]
	}
	if len(got) != 2 || got[0]["type"] != "booking.created" || got[1]["type"] != "booking.cancelled" {
		t.Fatalf("events: %+v", got)
	}
	bk := got[0]["data"].(map[string]any)["booking"].(map[string]any)
	if bk["id"] != b.ID || bk["email"] != "anna@example.com" || bk["manage_token"] != "" {
		t.Fatalf("payload booking: %+v", bk)
	}
	tsec, _ := strconv.ParseInt(heads[0].Get("webhook-timestamp"), 10, 64)
	if heads[0].Get("webhook-signature") != webhook.Sign(created.Secret, heads[0].Get("webhook-id"), tsec, bodies[0]) {
		t.Fatal("bad signature")
	}
	mu.Unlock()

	// test, log, rotate, switch off, delete
	var d store.Delivery
	if code := call(t, "POST", adm+"/webhooks/"+created.ID+"/test", "secret", nil, &d); code != 200 || d.Status != store.EmailSent || d.Event != "ping" {
		t.Fatalf("test: %d %+v", code, d)
	}
	var log struct{ Deliveries []store.Delivery }
	call(t, "GET", adm+"/webhooks/"+created.ID+"/deliveries", "secret", nil, &log)
	if len(log.Deliveries) != 3 { // (same time here: the order is by id)
		t.Fatalf("log: %+v", log)
	}
	var rot httpapi.WebhookView
	if call(t, "POST", adm+"/webhooks/"+created.ID+"/secret", "secret", nil, &rot); rot.Secret == "" || rot.Secret == created.Secret {
		t.Fatal("rotate")
	}
	var upd httpapi.WebhookView
	if code := call(t, "PATCH", adm+"/webhooks/"+created.ID, "secret", map[string]any{"disabled": true}, &upd); code != 200 || !upd.Disabled || upd.Secret != "" {
		t.Fatalf("patch: %d %+v", code, upd)
	}
	if code := call(t, "PATCH", adm+"/webhooks/"+created.ID, "secret", map[string]any{"url": "https://localhost/x"}, nil); code != 200 {
		// AllowPrivate is on in this test server; the check itself is in the webhook tests
		t.Fatalf("patch url: %d", code)
	}
	if code := call(t, "POST", adm+"/webhooks", "secret", map[string]any{"url": rcv.URL, "events": []string{"booking.exploded"}}, nil); code != 400 {
		t.Fatalf("bad event: %d", code)
	}
	if code := call(t, "DELETE", adm+"/webhooks/"+created.ID, "secret", nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code := call(t, "DELETE", adm+"/webhooks/"+created.ID, "secret", nil, nil); code != 404 {
		t.Fatalf("delete again: %d", code)
	}

	// API keys can't manage webhooks, not even admin keys
	var key struct{ Secret string }
	call(t, "POST", adm+"/api-keys", "secret", map[string]any{"name": "Setup", "scope": "admin"}, &key)
	if code := call(t, "GET", adm+"/webhooks", key.Secret, nil, nil); code != 403 {
		t.Fatalf("admin key: %d", code)
	}
	if code := call(t, "POST", adm+"/webhooks", key.Secret, map[string]any{"url": rcv.URL, "events": []string{"booking.created"}}, nil); code != 403 {
		t.Fatalf("admin key create: %d", code)
	}
	if code := call(t, "GET", adm+"/webhooks", "", nil, nil); code != 401 {
		t.Fatalf("no auth: %d", code)
	}
}
