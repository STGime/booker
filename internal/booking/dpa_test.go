package booking_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

func TestAcceptDPA(t *testing.T) {
	ctx := context.Background()
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	if err := svc.SetVenue(ctx, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptDPA(ctx, "schwarzlicht-insel", "2020-01-01", "o@x.test"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("old version: %v", err)
	}
	if _, err := svc.AcceptDPA(ctx, "schwarzlicht-insel", booking.DPAVersion, "o@x.test"); err != nil {
		t.Fatal(err)
	}
	p, _ := svc.Plan(ctx, "schwarzlicht-insel")
	if p.DPAVersion != booking.DPAVersion || p.DPAAcceptedBy != "o@x.test" || !p.DPAAcceptedAt.Equal(now) || p.Plan != store.PlanTrial {
		t.Fatalf("accepted: %+v", p)
	}
	// a plan change keeps it
	if p, _ = svc.SetPlan(ctx, "schwarzlicht-insel", store.PlanPaid, nil); p.DPAVersion != booking.DPAVersion {
		t.Fatalf("after plan change: %+v", p)
	}
}

// The site shows the version the API asks venues to accept.
func TestDPAVersionOnSite(t *testing.T) {
	b, err := os.ReadFile("../../apps/site/src/lib/legal.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "export const DPA_VERSION = '"+booking.DPAVersion+"';") {
		t.Fatalf("apps/site/src/lib/legal.js: DPA_VERSION is not %s", booking.DPAVersion)
	}
}
