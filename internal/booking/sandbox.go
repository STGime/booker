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
	if err := s.SetVenue(ctx, v); err != nil {
		return "", err
	}
	end := expires.UTC()
	if err := s.Store.PutPlan(ctx, store.Plan{ID: v.ID, Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: s.Now().UTC()}); err != nil {
		_ = s.DeleteSandbox(context.WithoutCancel(ctx), v.ID)
		return "", err
	}
	s.sampleBookings(ctx, v)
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
	made, try := 0, 0
	for d := 0; d < 3 && made < 10; d++ {
		day := time.Date(today.Year(), today.Month(), today.Day()+d, 0, 0, 0, 0, loc)
		for _, h := range []int{15, 16, 17, 18, 19, 20} {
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
				Start: day.Add(time.Duration(h) * time.Hour), Name: g.name, Email: g.email, Lang: v.DefaultLang, Channel: engine.Staff}
			if _, err := s.Book(ctx, v.ID, r); err == nil {
				made++
			}
		}
	}
}

// DeleteSandbox removes a session copy with everything in it.
func (s *Service) DeleteSandbox(ctx context.Context, id string) error {
	if !store.IsSandbox(id) {
		return fmt.Errorf("%w: %s", ErrNotSandbox, id)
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

// PurgeSandboxes deletes the copies whose session has ended; it returns
// how many.
func (s *Service) PurgeSandboxes(ctx context.Context) (int, error) {
	ps, err := s.Store.Plans(ctx)
	if err != nil {
		return 0, err
	}
	now, n := s.Now(), 0
	var errs []error
	for _, p := range ps {
		if store.IsSandbox(p.ID) && p.TrialEnds != nil && now.After(*p.TrialEnds) {
			if err := s.DeleteSandbox(ctx, p.ID); err != nil {
				errs = append(errs, err)
				continue
			}
			n++
		}
	}
	return n, errors.Join(errs...)
}
