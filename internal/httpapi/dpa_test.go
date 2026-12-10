package httpapi_test

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

func TestDPA(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return now }
	ctx := context.Background()
	if err := httpapi.Seed(ctx, svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	svc.Store.PutMembership(ctx, store.Membership{VenueID: "schwarzlicht-insel", UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now})
	svc.Store.PutMembership(ctx, store.Membership{VenueID: "schwarzlicht-insel", UserID: "staff", Email: "staff@x.test", Role: booking.RoleBook, CreatedAt: now})
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{Auth: fa}))
	defer ts.Close()
	url := ts.URL + "/v1/admin/venues/schwarzlicht-insel/dpa"

	var v httpapi.DPAView
	if code := call(t, "GET", url, "tok-owner", nil, &v); code != 200 || v.Version != booking.DPAVersion || v.Current || v.AcceptedAt != nil {
		t.Fatalf("not yet: %d %+v", code, v)
	}
	if code := call(t, "POST", url, "tok-staff", map[string]string{"version": booking.DPAVersion}, nil); code != 403 {
		t.Fatalf("staff: %d", code)
	}
	if code := call(t, "POST", url, "tok-owner", map[string]string{"version": "2001-01-01"}, nil); code != 400 {
		t.Fatalf("old version: %d", code)
	}
	v = httpapi.DPAView{}
	if code := call(t, "POST", url, "tok-owner", map[string]string{"version": booking.DPAVersion}, &v); code != 200 || !v.Current ||
		v.AcceptedBy != "owner@x.test" || v.AcceptedAt == nil || !v.AcceptedAt.Equal(now) {
		t.Fatalf("accepted: %d %+v", code, v)
	}
}
