package booking_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

func TestSandbox(t *testing.T) {
	ctx := context.Background()
	s, mem, c := setup(t) // schwarzlicht-insel plays the demo venue here
	expires := c.now().Add(booking.SandboxTTL)

	id, err := s.CreateSandbox(ctx, "schwarzlicht-insel", expires)
	if err != nil || !store.IsSandbox(id) {
		t.Fatalf("create: %q %v", id, err)
	}
	// a full copy, on trial until the session ends (so it sends no emails)
	v, err := s.Store.GetVenue(ctx, id)
	if err != nil || v.Name != "Schwarzlicht-Insel" || len(v.Offers) == 0 {
		t.Fatalf("copy: %+v %v", v.Name, err)
	}
	if paid, _ := s.Paid(ctx, id); paid {
		t.Fatal("sandbox on a paid plan")
	}
	// with bookings over the next days, so the day plan isn't empty
	bs, _ := s.Store.Bookings(ctx, id, c.now(), c.now().AddDate(0, 0, 3))
	if len(bs) < 6 {
		t.Fatalf("sample bookings: %d", len(bs))
	}
	// it is the copy that changes, never the original
	before, _ := s.Store.Bookings(ctx, "schwarzlicht-insel", store.AllFrom, store.AllTo)
	if len(before) != 0 {
		t.Fatalf("original got bookings: %d", len(before))
	}

	// files go with it
	_ = mem.PutFile(ctx, store.EmailImageKey(id, "x.png"), "image/png", []byte("x"))
	if err := s.DeleteSandbox(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine(ctx, id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("engine still cached: %v", err)
	}
	if _, _, err := mem.GetFile(ctx, store.EmailImageKey(id, "x.png")); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("file left: %v", err)
	}
	// real venues can't be deleted this way
	if err := s.DeleteSandbox(ctx, "schwarzlicht-insel"); err == nil {
		t.Fatal("deleted a real venue")
	}

	// expired copies are cleared up
	old, _ := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(time.Hour))
	live, _ := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(3*time.Hour))
	c.add(2 * time.Hour)
	if n, err := s.PurgeSandboxes(ctx); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, err := s.Store.GetVenue(ctx, old); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("expired copy kept")
	}
	if _, err := s.Store.GetVenue(ctx, live); err != nil {
		t.Fatal("live copy deleted")
	}
	// not in a superuser's venue list
	vs, _ := s.MyVenues(ctx, "", true)
	for _, x := range vs {
		if store.IsSandbox(x.ID) {
			t.Fatal("sandbox listed")
		}
	}
}
