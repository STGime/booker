package booking

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// SandboxTTL: how long a demo session's copy of the demo venue lives at
// most (signing out deletes it earlier).
const SandboxTTL = 8 * time.Hour

// ErrNotSandbox: only the session copies can be deleted this way.
var ErrNotSandbox = errors.New("not a demo copy")

// CreateSandbox copies the demo venue (from) for one person trying the
// app: same setup, a trial plan ending at expires (so it sends no emails
// to guests), and some bookings over the next days so the day plan has
// something to show. Changes there never touch the demo venue itself.
func (s *Service) CreateSandbox(ctx context.Context, from string, expires time.Time) (string, error) {
	src, err := s.Engine(ctx, from)
	if err != nil {
		return "", err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	v := src.Venue()
	v.ID = store.SandboxPrefix + hex.EncodeToString(b)
	// the plan first: it says when the copy goes (a copy without one is
	// cleared up as left over)
	end := expires.UTC()
	if err := s.Store.PutPlan(ctx, store.Plan{ID: v.ID, Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: s.Now().UTC()}); err != nil {
		return "", err
	}
	if err := s.SetVenue(ctx, v); err != nil {
		_ = s.DeleteSandbox(context.WithoutCancel(ctx), v.ID)
		return "", err
	}
	// the sample bookings take a round trip each: in the background when
	// the service has one (the admin reloads the day plan meanwhile)
	if s.Background != nil {
		bg := context.WithoutCancel(ctx)
		s.Background(func() { s.sampleBookings(bg, v) })
	} else {
		s.sampleBookings(ctx, v)
	}
	return v.ID, nil
}

// sample guests for the copies (invented names, example.com addresses)
var sampleGuests = []struct{ name, email string }{
	{"Alex Beispiel", "alex@example.com"}, {"Mia Schneider", "mia@example.com"}, {"Jonas Weber", "jonas@example.com"},
	{"Lea Fischer", "lea@example.com"}, {"Noah Wagner", "noah@example.com"}, {"Emma Becker", "emma@example.com"},
	{"Ben Hoffmann", "ben@example.com"}, {"Sophie Koch", "sophie@example.com"}, {"Paul Richter", "paul@example.com"},
	{"Hannah Klein", "hannah@example.com"},
}

// sampleBookings books a handful of times today and on the next two days,
// skipping any that don't fit (past, full, outside the hours).
func (s *Service) sampleBookings(ctx context.Context, v engine.Venue) {
	e, err := s.Engine(ctx, v.ID)
	if err != nil || len(v.Offers) == 0 {
		return
	}
	loc := e.Location()
	today := s.Now().In(loc)
	// a few each day from today on, at hours still ahead (someone trying
	// the app in the evening still sees today's plan filled)
	made, try := 0, 0
	for d := 0; d < 4 && made < 12; d++ {
		day := time.Date(today.Year(), today.Month(), today.Day()+d, 0, 0, 0, 0, loc)
		perDay := 0
		for _, h := range []int{12, 14, 15, 16, 17, 18, 19, 20, 21} {
			start := day.Add(time.Duration(h) * time.Hour)
			if perDay >= 4 || !start.After(today.Add(30*time.Minute)) {
				continue
			}
			o := v.Offers[try%len(v.Offers)]
			g := sampleGuests[try%len(sampleGuests)]
			try++
			if len(o.Durations) == 0 {
				continue
			}
			guests := max(o.MinGuests, 2+try%5)
			if o.MaxGuests > 0 {
				guests = min(guests, o.MaxGuests)
			}
			r := Request{OfferID: o.ID, Guests: guests, Date: day.Format("2006-01-02"), Duration: o.Durations[0],
				Start: start, Name: g.name, Email: g.email, Lang: v.DefaultLang, Channel: engine.Staff}
			if _, err := s.Book(ctx, v.ID, r); err == nil {
				made++
				perDay++
			}
		}
	}
}

// DeleteSandbox removes a session copy with everything in it. It refuses
// anything that doesn't look like one (an sbx- id, no team, a trial plan
// or none), so a real venue is never deleted by mistake.
func (s *Service) DeleteSandbox(ctx context.Context, id string) error {
	if !store.IsSandbox(id) {
		return fmt.Errorf("%w: %s", ErrNotSandbox, id)
	}
	if ms, err := s.Store.VenueMembers(ctx, id); err != nil {
		return err
	} else if len(ms) > 0 {
		return fmt.Errorf("%w: %s has a team", ErrNotSandbox, id)
	}
	if p, err := s.Store.GetPlan(ctx, id); err == nil && p.Plan != store.PlanTrial {
		return fmt.Errorf("%w: %s is on plan %s", ErrNotSandbox, id, p.Plan)
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	for _, prefix := range []string{"attachments/" + id + "/", store.EmailImageKey(id, "")} {
		if fs, err := s.Store.ListFiles(ctx, prefix); err == nil {
			for _, f := range fs {
				_ = s.Store.DeleteFile(ctx, f.Key)
			}
		}
	}
	err := s.Store.DeleteVenue(ctx, id)
	s.forgetEngine(id)
	return err
}

// PurgeSandboxes deletes the copies whose session has ended, and copies
// left without a plan (a crash while creating one); it returns how many.
func (s *Service) PurgeSandboxes(ctx context.Context) (int, error) {
	// venues first: a copy gets its plan before its venue, so one created
	// in between still has its plan in the second read
	ids, err := s.Store.VenueIDs(ctx)
	if err != nil {
		return 0, err
	}
	ps, err := s.Store.Plans(ctx)
	if err != nil {
		return 0, err
	}
	now := s.Now()
	gone := map[string]bool{}
	planned := map[string]bool{}
	for _, p := range ps {
		planned[p.ID] = true
		if store.IsSandbox(p.ID) && (p.TrialEnds == nil || now.After(*p.TrialEnds)) {
			gone[p.ID] = true
		}
	}
	for _, id := range ids {
		if store.IsSandbox(id) && !planned[id] {
			gone[id] = true
		}
	}
	n := 0
	var errs []error
	for id := range gone {
		if err := s.DeleteSandbox(ctx, id); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}
