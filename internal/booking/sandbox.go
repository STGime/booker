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

// sample guests for the copies (invented names, example.com addresses,
// phone numbers from the range reserved for drama, 0170 00…); the first
// few come back often, like regulars do
var sampleGuests = []struct{ name, email, phone string }{
	{"Alex Beispiel", "alex@example.com", "+49 170 0000101"}, {"Mia Schneider", "mia@example.com", "+49 170 0000102"},
	{"Jonas Weber", "jonas@example.com", "+49 170 0000103"}, {"Lea Fischer", "lea@example.com", "+49 170 0000104"},
	{"Noah Wagner", "noah@example.com", ""}, {"Emma Becker", "emma@example.com", "+49 170 0000106"},
	{"Ben Hoffmann", "ben@example.com", ""}, {"Sophie Koch", "sophie@example.com", "+49 170 0000108"},
	{"Paul Richter", "paul@example.com", ""}, {"Hannah Klein", "hannah@example.com", "+49 170 0000110"},
	{"Luca Wolf", "luca@example.com", ""}, {"Marie Schröder", "marie@example.com", "+49 170 0000112"},
	{"Elias Neumann", "elias@example.com", ""}, {"Clara Schwarz", "clara@example.com", "+49 170 0000114"},
	{"Felix Zimmermann", "felix@example.com", ""}, {"Lina Braun", "lina@example.com", "+49 170 0000116"},
	{"Leon Krüger", "leon@example.com", ""}, {"Ida Hofmann", "ida@example.com", "+49 170 0000118"},
	{"Max Hartmann", "max@example.com", ""}, {"Frieda Lange", "frieda@example.com", "+49 170 0000120"},
	{"Theo Schmitt", "theo@example.com", ""}, {"Emilia Werner", "emilia@example.com", "+49 170 0000122"},
	{"Anton Krause", "anton@example.com", ""}, {"Greta Meier", "greta@example.com", "+49 170 0000124"},
	{"Oskar Lehmann", "oskar@example.com", ""}, {"Mila Köhler", "mila@example.com", "+49 170 0000126"},
	{"Jakob Herrmann", "jakob@example.com", ""}, {"Nora König", "nora@example.com", "+49 170 0000128"},
	{"Firma Kranich GmbH", "events@kranich.example.com", "+49 170 0000129"}, {"Kita Sonnenschein", "kita@example.com", "+49 170 0000130"},
}

// what guests write when they book, by language (sample content)
var sampleNotes = map[string][]string{
	"de": {"Kindergeburtstag, Max wird 8", "Bitte eine Bahn nebeneinander", "Wir kommen evtl. 10 Min. später", "Eine Person im Rollstuhl", "Teamevent, Rechnung an die Firma", "Vegetarisch für alle"},
	"fr": {"Anniversaire, Max fête ses 8 ans", "Des pistes côte à côte, s'il vous plaît", "Nous aurons peut-être 10 min de retard", "Une personne en fauteuil roulant", "Événement d'équipe, facture à l'entreprise", "Végétarien pour tout le monde"},
	"en": {"Birthday party, Max turns 8", "Lanes next to each other, please", "We may be 10 minutes late", "One guest uses a wheelchair", "Team event, invoice to the company", "Vegetarian for everyone"},
}

// FillSampleWeek gives a venue the sample bookings of a demo copy (local
// development and product screenshots).
func (s *Service) FillSampleWeek(ctx context.Context, venueID string) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return
	}
	s.sampleBookings(ctx, e.Venue())
}

// sampleBookings fills the week ahead: about a dozen bookings a day,
// twenty on Fridays and Saturdays, at hours still ahead, skipping any that don't fit (full, outside the hours).
func (s *Service) sampleBookings(ctx context.Context, v engine.Venue) {
	e, err := s.Engine(ctx, v.ID)
	if err != nil || len(v.Offers) == 0 {
		return
	}
	loc := e.Location()
	now := s.Now().In(loc)
	notes := sampleNotes[v.DefaultLang]
	if notes == nil {
		notes = sampleNotes["en"]
	}
	try := 0
	for d := 0; d < 7; d++ {
		day := time.Date(now.Year(), now.Month(), now.Day()+d, 0, 0, 0, 0, loc)
		perDay, want := 0, 11
		switch day.Weekday() {
		case time.Friday, time.Saturday:
			want = 20
		case time.Sunday:
			want = 14
		}
		for _, m := range []int{12 * 60, 14 * 60, 14*60 + 30, 15 * 60, 15*60 + 30, 16 * 60, 16*60 + 30, 17 * 60, 17*60 + 30, 18 * 60, 18*60 + 30, 19 * 60, 19*60 + 30, 20 * 60, 21 * 60} {
			start := day.Add(time.Duration(m) * time.Minute)
			if !start.After(now.Add(30 * time.Minute)) {
				continue
			}
			for k := 0; k < 2 && perDay < want; k++ { // two bookings may start together
				if ctx.Err() != nil {
					return
				}
				o := v.Offers[try%len(v.Offers)]
				// regulars: the first six guests take every third booking
				gi := (try*7 + d) % len(sampleGuests)
				if try%3 == 0 {
					gi = try / 3 % 6
				}
				g := sampleGuests[gi]
				try++
				if len(o.Durations) == 0 {
					continue
				}
				guests := max(o.MinGuests, 2+try%7)
				if o.MaxGuests > 0 {
					guests = min(guests, o.MaxGuests)
				}
				note := ""
				if try%4 == 0 {
					note = notes[try/4%len(notes)]
				}
				r := Request{OfferID: o.ID, Guests: guests, Date: day.Format("2006-01-02"), Duration: o.Durations[0],
					Start: start, Name: g.name, Email: g.email, Phone: g.phone, Notes: note, Lang: v.DefaultLang, Channel: engine.Staff}
				if _, err := s.Book(ctx, v.ID, r); err == nil {
					perDay++
				} else if errors.Is(err, store.ErrNotFound) {
					return // the copy is gone
				}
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
