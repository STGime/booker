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

// A venue someone signs up never looks like a demo copy, and the clean-up
// never deletes a real venue even if one does.
func TestSandboxOnlyCopies(t *testing.T) {
	ctx := context.Background()
	s, mem, c := setup(t)
	for _, name := range []string{"SBX Bowling", "sbx", "Sbx-Lounge"} {
		v, err := s.CreateVenue(ctx, "u-"+name, "o@example.com", name, "Europe/Berlin", "de")
		if err != nil || store.IsSandbox(v.ID) {
			t.Fatalf("%q → %q %v", name, v.ID, err)
		}
	}
	// a venue with an sbx- id that has a team, or isn't on a trial, stays
	end := c.now().Add(-time.Hour)
	for id, p := range map[string]store.Plan{
		"sbx-withteam": {ID: "sbx-withteam", Plan: store.PlanTrial, TrialEnds: &end},
		"sbx-paid":     {ID: "sbx-paid", Plan: "pro"},
	} {
		v, _ := s.Engine(ctx, "schwarzlicht-insel")
		cp := v.Venue()
		cp.ID = id
		_ = mem.PutVenue(ctx, cp)
		_ = mem.PutPlan(ctx, p)
	}
	_ = mem.PutMembership(ctx, store.Membership{VenueID: "sbx-withteam", UserID: "u9", Email: "t@example.com", Role: booking.RoleAdmin, CreatedAt: c.now()})
	if _, err := s.PurgeSandboxes(ctx); err == nil {
		t.Fatal("purge: no error for the venues it refused")
	}
	for _, id := range []string{"sbx-withteam", "sbx-paid"} {
		if err := s.DeleteSandbox(ctx, id); !errors.Is(err, booking.ErrNotSandbox) {
			t.Fatalf("%s: %v", id, err)
		}
		if _, err := mem.GetVenue(ctx, id); err != nil {
			t.Fatalf("%s deleted", id)
		}
	}
}

// After a copy is deleted, a change to its configuration can't bring it
// back; a copy left without a plan is cleared up too.
func TestSandboxNotRecreated(t *testing.T) {
	ctx := context.Background()
	s, mem, c := setup(t)
	id, _ := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(time.Hour))
	e, _ := s.Engine(ctx, id)
	v := e.Venue()
	if err := s.DeleteSandbox(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateVenue(ctx, v, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update of a deleted copy: %v", err)
	}
	if _, err := mem.GetVenue(ctx, id); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("copy recreated")
	}
	// a configuration without plan (left by a crash) goes with the purge
	v.ID = "sbx-orphan00000"
	_ = mem.PutVenue(ctx, v)
	if n, err := s.PurgeSandboxes(ctx); err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	if _, err := mem.GetVenue(ctx, v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("orphan kept")
	}
}

// With a background runner the copy is ready at once and the sample
// bookings follow; a copy deleted meanwhile gets none.
func TestSandboxSamplesInBackground(t *testing.T) {
	ctx := context.Background()
	s, mem, c := setup(t)
	var later []func()
	s.Background = func(f func()) { later = append(later, f) }
	id, err := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(time.Hour))
	if err != nil || len(later) != 1 {
		t.Fatalf("%v %d", err, len(later))
	}
	if bs, _ := mem.Bookings(ctx, id, store.AllFrom, store.AllTo); len(bs) != 0 {
		t.Fatal("samples before the background ran")
	}
	later[0]()
	if bs, _ := mem.Bookings(ctx, id, store.AllFrom, store.AllTo); len(bs) == 0 {
		t.Fatal("no samples")
	}
	// deleted before the samples run: nothing is written
	id2, _ := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(time.Hour))
	if err := s.DeleteSandbox(ctx, id2); err != nil {
		t.Fatal(err)
	}
	later[1]()
	if bs, _ := mem.Bookings(ctx, id2, store.AllFrom, store.AllTo); len(bs) != 0 {
		t.Fatalf("samples for a deleted copy: %d", len(bs))
	}
}

// A demo copy shows a busy week: bookings on every coming day, many
// different guests, some of them regulars.
func TestSandboxFullWeek(t *testing.T) {
	ctx := context.Background()
	s, mem, c := setup(t)
	id, err := s.CreateSandbox(ctx, "schwarzlicht-insel", c.now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	bs, _ := mem.Bookings(ctx, id, store.AllFrom, store.AllTo)
	days, guests := map[string]bool{}, map[string]int{}
	for _, b := range bs {
		days[b.Start.Format("2006-01-02")] = true
		guests[b.Email]++
	}
	regulars := 0
	for _, n := range guests {
		if n >= 3 {
			regulars++
		}
	}
	if len(bs) < 50 || len(days) < 6 || len(guests) < 20 || regulars < 3 {
		t.Fatalf("%d bookings on %d days, %d guests, %d regulars", len(bs), len(days), len(guests), regulars)
	}
}
