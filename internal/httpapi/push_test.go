package httpapi_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/webpush"
)

type fakePusher struct {
	mu   sync.Mutex
	sent []map[string]string
	to   []string
	err  error
}

func (f *fakePusher) Send(_ context.Context, sub webpush.Subscription, payload []byte, _ time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var m map[string]string
	_ = json.Unmarshal(payload, &m)
	f.sent = append(f.sent, m)
	f.to = append(f.to, sub.Endpoint)
	return f.err
}

func (f *fakePusher) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }

func device(t *testing.T, name string) map[string]any {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	b := base64.RawURLEncoding
	return map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/" + name, "p256dh": b.EncodeToString(ua.PublicKey().Bytes()), "auth": b.EncodeToString(a), "lang": "de"}
}

// UC #29: team members get a push notification on their devices for new
// online bookings
func TestPushNotifications(t *testing.T) {
	now := time.Now()
	fa := fakeAuth{iat: map[string]time.Time{}, users: map[string]*auth.User{
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
		"other": {ID: "other", Email: "other@x.test", EmailConfirmedAt: &now},
	}}
	mem := store.NewMemory()
	svc := booking.New(mem)
	svc.Now = func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, berlin) }
	ctx := context.Background()
	if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	_ = mem.PutMembership(ctx, store.Membership{ID: store.MembershipID("schwarzlicht-insel", "staff"), VenueID: "schwarzlicht-insel", UserID: "staff", Email: "staff@x.test", Role: "view"})
	fp := &fakePusher{}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AdminToken: "secret", AllowedOrigins: []string{"*"}, Auth: fa,
		AuthURL: "https://p.eurobase.app", AuthPublicKey: "eb_pk_x", Pusher: fp}))
	t.Cleanup(ts.Close)
	vb := ts.URL + "/v1/admin/venues/schwarzlicht-insel"

	var key struct{ PublicKey string }
	if code := call(t, "GET", ts.URL+"/v1/push/key", "", nil, &key); code != 200 || len(key.PublicKey) != 87 {
		t.Fatalf("key: %d %q", code, key.PublicKey)
	}
	// a view member subscribes their phone; not strangers, not the dev token, not other URLs
	if code := call(t, "POST", vb+"/push", "tok-staff", device(t, "phone"), nil); code != 201 {
		t.Fatalf("subscribe: %d", code)
	}
	if code := call(t, "POST", vb+"/push", "tok-other", device(t, "x"), nil); code != 403 {
		t.Fatalf("stranger: %d", code)
	}
	if code := call(t, "POST", vb+"/push", "secret", device(t, "y"), nil); code != 400 {
		t.Fatalf("dev token: %d", code)
	}
	d := device(t, "z")
	d["endpoint"] = "https://evil.example/push"
	if code := call(t, "POST", vb+"/push", "tok-staff", d, nil); code != 400 {
		t.Fatalf("other endpoint: %d", code)
	}

	// an online booking without deposit → "Neue Buchung" with the details
	book := func(name string, h int) {
		body := map[string]any{"offer": "bowling-table", "guests": 4, "date": "2026-12-05", "duration": 120,
			"start": time.Date(2026, 12, 5, h, 0, 0, 0, berlin), "name": name, "email": "g@example.com"}
		if code := call(t, "POST", ts.URL+"/v1/venues/schwarzlicht-insel/bookings", "", body, nil); code != 201 {
			t.Fatalf("book: %d", code)
		}
	}
	book("Anna Gast", 16)
	wait := func(n int) {
		for i := 0; i < 100 && fp.count() < n; i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}
	wait(1)
	if fp.count() != 1 || !strings.HasPrefix(fp.sent[0]["title"], "Neue Buchung") || !strings.Contains(fp.sent[0]["body"], "16:00–18:00") ||
		!strings.Contains(fp.sent[0]["body"], "Anna Gast") || fp.to[0] != "https://fcm.googleapis.com/fcm/send/phone" {
		t.Fatalf("push: %+v", fp.sent)
	}
	// staff bookings don't notify (the team made them)
	if code := call(t, "POST", vb+"/bookings", "secret", map[string]any{"offer": "bowling-table", "guests": 4, "date": "2026-12-05", "duration": 120,
		"start": time.Date(2026, 12, 5, 19, 0, 0, 0, berlin), "name": "Bert", "email": "b@example.com"}, nil); code != 201 {
		t.Fatal("staff booking")
	}
	time.Sleep(50 * time.Millisecond)
	if fp.count() != 1 {
		t.Fatal("pushed for a staff booking")
	}
	// a device that is gone is removed
	fp.err = webpush.ErrGone
	book("Bea", 14)
	wait(2)
	time.Sleep(50 * time.Millisecond)
	if subs, _ := mem.PushSubs(ctx, "schwarzlicht-insel"); len(subs) != 0 {
		t.Fatalf("gone device kept: %d", len(subs))
	}
	// someone who left the team gets nothing
	fp.err = nil
	call(t, "POST", vb+"/push", "tok-staff", device(t, "phone2"), nil)
	_ = mem.DeleteMembership(ctx, "schwarzlicht-insel", "staff")
	book("Cleo", 12)
	time.Sleep(100 * time.Millisecond)
	if fp.count() != 2 {
		t.Fatalf("pushed to someone who left: %d", fp.count())
	}
	// unsubscribing
	_ = mem.PutMembership(ctx, store.Membership{ID: store.MembershipID("schwarzlicht-insel", "staff"), VenueID: "schwarzlicht-insel", UserID: "staff", Email: "staff@x.test", Role: "view"})
	call(t, "POST", vb+"/push", "tok-staff", device(t, "phone3"), nil)
	if code := call(t, "DELETE", vb+"/push", "tok-staff", map[string]any{"endpoint": "https://fcm.googleapis.com/fcm/send/phone3"}, nil); code != 204 {
		t.Fatalf("unsubscribe: %d", code)
	}
	if subs, _ := mem.PushSubs(ctx, "schwarzlicht-insel"); len(subs) != 0 {
		t.Fatalf("after unsubscribe: %d", len(subs))
	}
}
