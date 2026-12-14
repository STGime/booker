package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

// Roles at a venue (access levels, see store.RoleView): the same three
// for team members and API keys.
const (
	RoleAdmin = store.RoleAdmin // everything, incl. settings, team, API keys, backups, GDPR
	RoleBook  = store.RoleBook  // bookings and the day's work: blocks, guests, attachments
	RoleView  = store.RoleView  // sees the day plan and bookings only
)

// MaxOwnVenues: venues one account may create by itself.
const MaxOwnVenues = 5

var (
	ErrLastOwner  = errors.New("a venue needs at least one admin")
	ErrTooMany    = errors.New("too many venues for one account")
	ErrBadRole    = errors.New("role must be admin, book or view")
	ErrNotAMember = errors.New("no access to this venue")
)

// Member returns the user's membership at the venue (ErrNotAMember if none).
func (s *Service) Member(ctx context.Context, venueID, userID string) (store.Membership, error) {
	ms, err := s.Store.UserMemberships(ctx, userID)
	if err != nil {
		return store.Membership{}, err
	}
	for _, m := range ms {
		if m.VenueID == venueID {
			return m, nil
		}
	}
	return store.Membership{}, ErrNotAMember
}

// MyVenue is a venue the user may open, with their role.
type MyVenue struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	// Plan: trial or paid; TrialEnds for a trial.
	Plan      string     `json:"plan"`
	TrialEnds *time.Time `json:"trialEnds,omitempty"`
	Tier      string     `json:"tier,omitempty"`
	// Access: whether the venue can be used (see AccessOf).
	Access Access `json:"access"`
	// Features: what its plan includes (AI search, API, webhooks, team).
	Features Features `json:"features"`
	// DPA: the venue may take bookings as far as the data processing
	// agreement goes (accepted, or not needed); false: the admin banner.
	DPA bool `json:"dpa"`
}

// TrialDays: the test period of a new venue.
const TrialDays = 7

// GraceDays: how long a venue stays open after a charge failed.
const GraceDays = 5

// Access states of a venue.
const (
	AccessOK     = "ok"
	AccessGrace  = "grace"  // a charge failed: open until LockAt
	AccessFrozen = "frozen" // the trial or a cancelled plan ended
	AccessLocked = "locked" // a charge failed GraceDays ago
)

// Access says whether a venue can be used. Frozen and locked venues are
// closed: the team sees only the paywall, the booking widget is paused,
// existing bookings stay.
type Access struct {
	State  string     `json:"state"`
	Reason string     `json:"reason,omitempty"` // trial_ended, cancelled, payment_failed
	LockAt *time.Time `json:"lockAt,omitempty"` // grace: when it locks
}

// Open: the venue can be used.
func (a Access) Open() bool { return a.State == AccessOK || a.State == AccessGrace }

// AccessOf works out a plan's access at now.
func AccessOf(p store.Plan, now time.Time) Access {
	switch {
	case p.Plan != store.PlanPaid:
		if p.TrialEnds != nil && !now.Before(*p.TrialEnds) {
			return Access{State: AccessFrozen, Reason: "trial_ended"}
		}
	case p.PastDueSince != nil:
		lock := p.PastDueSince.Add(GraceDays * 24 * time.Hour)
		if !now.Before(lock) {
			return Access{State: AccessLocked, Reason: "payment_failed"}
		}
		return Access{State: AccessGrace, Reason: "payment_failed", LockAt: &lock}
	case p.CanceledAt != nil && p.PaidUntil != nil && !now.Before(*p.PaidUntil):
		return Access{State: AccessFrozen, Reason: "cancelled"}
	}
	return Access{State: AccessOK}
}

// LockPlan serialises changes of a venue's plan (the platform's and the
// payment provider's), in this process and across instances (a store
// lock). ErrBusy if it can't be had within a few seconds.
func (s *Service) LockPlan(ctx context.Context, venueID string) (func(), error) {
	s.planMu.Lock()
	if s.planLocks == nil {
		s.planLocks = map[string]*sync.Mutex{}
	}
	l := s.planLocks[venueID]
	if l == nil {
		l = &sync.Mutex{}
		s.planLocks[venueID] = l
	}
	s.planMu.Unlock()
	l.Lock()
	key, token := "plan-"+venueID, newID()
	for try := 0; ; try++ {
		err := s.Store.Lock(ctx, key, token, 3*time.Minute) // longer than a few slow Mollie calls
		if err == nil {
			break
		}
		if !errors.Is(err, store.ErrLocked) || try == 40 {
			l.Unlock()
			if errors.Is(err, store.ErrLocked) {
				return nil, ErrBusy
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			l.Unlock()
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return func() {
		_ = s.Store.Unlock(context.WithoutCancel(ctx), key, token)
		l.Unlock()
	}, nil
}

// VenueAccess is AccessOf for a venue's plan now.
func (s *Service) VenueAccess(ctx context.Context, venueID string) (Access, error) {
	p, err := s.Plan(ctx, venueID)
	if err != nil {
		return Access{}, err
	}
	return AccessOf(p, s.Now()), nil
}

// Plan returns the venue's plan; a venue without one is on trial.
func (s *Service) Plan(ctx context.Context, venueID string) (store.Plan, error) {
	p, err := s.Store.GetPlan(ctx, venueID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Plan{ID: venueID, Plan: store.PlanTrial}, nil
	}
	return p, err
}

// Paid reports whether the venue is on a paid plan.
func (s *Service) Paid(ctx context.Context, venueID string) (bool, error) {
	p, err := s.Plan(ctx, venueID)
	return err == nil && p.Plan == store.PlanPaid, err
}

// SetPlan changes a venue's plan (platform only). A trial keeps its end
// unless trialEnds is given.
func (s *Service) SetPlan(ctx context.Context, venueID, plan string, trialEnds *time.Time) (store.Plan, error) {
	if plan != store.PlanTrial && plan != store.PlanPaid {
		return store.Plan{}, fmt.Errorf("%w: plan must be trial or paid", ErrInvalid)
	}
	if _, err := s.Store.GetVenue(ctx, venueID); err != nil {
		return store.Plan{}, err
	}
	unlock, err := s.LockPlan(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	old, err := s.Plan(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	if plan == store.PlanTrial && old.MollieSubscription != "" && old.CanceledAt == nil {
		return store.Plan{}, fmt.Errorf("%w: the venue pays by subscription; it has to be cancelled first", ErrWrongState)
	}
	// the billing fields stay; setting paid (or a new trial end) by hand
	// also opens a frozen or locked venue again
	p := old
	p.ID, p.Plan, p.UpdatedAt = venueID, plan, s.Now().UTC()
	p.TrialEnds = nil
	if plan == store.PlanTrial {
		p.TrialEnds = old.TrialEnds
		if trialEnds != nil {
			t := trialEnds.UTC()
			p.TrialEnds = &t
		}
	} else {
		p.PastDueSince, p.CanceledAt = nil, nil
	}
	return p, s.Store.PutPlan(ctx, p)
}

func (s *Service) myVenue(ctx context.Context, v engine.Venue, role string) MyVenue {
	mv := MyVenue{ID: v.ID, Name: v.Name, Role: role, Plan: store.PlanTrial}
	if p, err := s.Plan(ctx, v.ID); err == nil {
		mv.Plan, mv.TrialEnds, mv.Tier = p.Plan, p.TrialEnds, p.Tier
		mv.Access = AccessOf(p, s.Now())
	} else {
		mv.Access = Access{State: AccessOK}
	}
	if ok, err := s.DPAOK(ctx, v.ID); err == nil {
		mv.DPA = ok
	} else {
		mv.DPA = true // shown only; bookings check it themselves
	}
	if f, err := s.Features(ctx, v.ID); err == nil {
		mv.Features = f
	} else {
		mv.Features = proFeatures // shown only; the server checks each use
	}
	return mv
}

// MyVenues lists the venues of a user (all venues for a superuser, as owner).
func (s *Service) MyVenues(ctx context.Context, userID string, super bool) ([]MyVenue, error) {
	out := []MyVenue{}
	if super {
		ids, err := s.Store.VenueIDs(ctx)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if store.IsSandbox(id) { // someone's demo session
				continue
			}
			if v, err := s.Store.GetVenue(ctx, id); err == nil {
				out = append(out, s.myVenue(ctx, v, RoleAdmin))
			}
		}
		return out, nil
	}
	ms, err := s.Store.UserMemberships(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		v, err := s.Store.GetVenue(ctx, m.VenueID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, s.myVenue(ctx, v, m.Role))
	}
	return out, nil
}

// CreateVenue is self-service signup: a new venue from the starter
// configuration, with the user as its owner.
// setup: the signup wizard's answers (kind of venue, size, hours); none
// gives the bowling template with its defaults.
func (s *Service) CreateVenue(ctx context.Context, userID, email, name, timeZone, lang string, setup ...fixture.Setup) (engine.Venue, error) {
	su := fixture.Setup{DefaultHours: true}
	if len(setup) > 0 {
		su = setup[0]
	}
	su.Description = strings.TrimSpace(su.Description)
	if len([]rune(su.Description)) > engine.MaxDescription {
		return engine.Venue{}, fmt.Errorf("%w: the description can have at most %d characters", ErrInvalid, engine.MaxDescription)
	}
	if !su.DefaultHours {
		if su.Opens < 0 || su.Opens >= 24*60 || su.Closes < 0 || su.Closes > 24*60 || su.Opens%15 != 0 || su.Closes%15 != 0 || su.Opens == su.Closes {
			return engine.Venue{}, fmt.Errorf("%w: opening hours must be two different times of day in steps of 15 minutes", ErrInvalid)
		}
		open := su.Closes - su.Opens
		if open <= 0 {
			open += 24 * 60 // past midnight
		}
		kind := su.Kind
		if _, ok := fixture.Kinds[kind]; !ok {
			kind = "bowling"
		}
		if need := fixture.MinOpen[kind]; open < need {
			return engine.Venue{}, fmt.Errorf("%w: open at least %d minutes a day, or nothing can be booked", ErrInvalid, need)
		}
	}
	if su.Units < 0 || su.Units > fixture.MaxUnits {
		return engine.Venue{}, fmt.Errorf("%w: between %d and %d lanes, rooms or tables", ErrInvalid, fixture.MinUnits, fixture.MaxUnits)
	}
	shut := map[time.Weekday]bool{}
	for _, d := range su.Closed {
		shut[d] = true
	}
	if len(shut) >= 7 {
		return engine.Venue{}, fmt.Errorf("%w: the venue must be open on at least one day", ErrInvalid)
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return engine.Venue{}, fmt.Errorf("%w: the name must be 1 to 80 characters", ErrInvalid)
	}
	if _, err := time.LoadLocation(timeZone); err != nil || timeZone == "" {
		return engine.Venue{}, fmt.Errorf("%w: unknown time zone", ErrInvalid)
	}
	lang = engine.NormLang(lang)
	// one signup per account at a time, so the cap holds
	utok := newID()
	if err := s.Store.Lock(ctx, "signup-"+userID, utok, time.Minute); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return engine.Venue{}, ErrBusy
		}
		return engine.Venue{}, err
	}
	defer func() { _ = s.Store.Unlock(context.WithoutCancel(ctx), "signup-"+userID, utok) }()
	ms, err := s.Store.UserMemberships(ctx, userID)
	if err != nil {
		return engine.Venue{}, err
	}
	owned := 0
	for _, m := range ms {
		if m.Role == RoleAdmin {
			owned++
		}
	}
	if owned >= MaxOwnVenues {
		return engine.Venue{}, ErrTooMany
	}
	base := slug(name)
	for i := 1; i <= 50; i++ {
		id := base
		if i > 1 {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		// claim the id across instances before checking it's free
		tok := newID()
		if err := s.Store.Lock(ctx, "new-venue-"+id, tok, time.Minute); err != nil {
			if errors.Is(err, store.ErrLocked) {
				continue
			}
			return engine.Venue{}, err
		}
		v, err := s.createVenue(ctx, id, userID, email, name, timeZone, lang, su)
		_ = s.Store.Unlock(context.WithoutCancel(ctx), "new-venue-"+id, tok)
		if errors.Is(err, errTaken) {
			continue
		}
		return v, err
	}
	return engine.Venue{}, fmt.Errorf("%w: choose another name", ErrInvalid)
}

var errTaken = errors.New("taken")

// reservedIDs can't be taken by self-service signup (pilot venues, and
// words that would look official in a URL).
var reservedIDs = map[string]bool{"schwarzlicht-insel": true, "admin": true, "api": true, "www": true, "app": true,
	"support": true, "help": true, "status": true, "billing": true, "platform": true, "demo": true, "test": true}

func (s *Service) createVenue(ctx context.Context, id, userID, email, name, tz, lang string, su fixture.Setup) (engine.Venue, error) {
	if reservedIDs[id] || store.IsSandbox(id) {
		return engine.Venue{}, errTaken
	}
	if _, err := s.Store.GetVenue(ctx, id); err == nil {
		return engine.Venue{}, errTaken
	} else if !errors.Is(err, store.ErrNotFound) {
		return engine.Venue{}, err
	}
	// memberships left over from a failed signup would make strangers
	// owners of the new venue: such an id stays unused
	if ms, err := s.Store.VenueMembers(ctx, id); err != nil {
		return engine.Venue{}, err
	} else if len(ms) > 0 {
		return engine.Venue{}, errTaken
	}
	// the trial first: a venue must never exist without its plan
	end := s.Now().UTC().AddDate(0, 0, TrialDays)
	if err := s.Store.PutPlan(ctx, store.Plan{ID: id, Plan: store.PlanTrial, TrialEnds: &end, UpdatedAt: s.Now().UTC()}); err != nil {
		return engine.Venue{}, err
	}
	// the owner next: a venue nobody can open must never exist
	m := store.Membership{VenueID: id, UserID: userID, Email: strings.ToLower(email), Role: RoleAdmin, CreatedAt: s.Now().UTC()}
	if err := s.Store.PutMembership(ctx, m); err != nil {
		return engine.Venue{}, err
	}
	v := fixture.Template(id, name, tz, lang, su)
	// the owner hears about new bookings from the start (Settings → Emails)
	if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
		v.Emails.StaffTo = []string{e}
	}
	if err := s.SetVenue(ctx, v); err != nil {
		if derr := s.Store.DeleteMembership(context.WithoutCancel(ctx), id, userID); derr != nil {
			slog.Error("signup: membership of a venue that wasn't created is left", "venue", id, "err", derr)
		}
		return engine.Venue{}, err
	}
	return v, nil
}

// slug makes a venue id from a name: "Café Kugel & Co" → "cafe-kugel-co".
func slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		if b.Len() >= 40 {
			break
		}
		if x, ok := fold[r]; ok {
			b.WriteString(x)
			dash = false
			continue
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) < 3 {
		s = "venue-" + newID()[:6]
	}
	if store.IsSandbox(s) || s == "sbx" {
		s = "venue-" + s // demo copies are sbx-…, and are deleted
	}
	return s
}

var fold = func() map[rune]string {
	m := map[rune]string{'ä': "ae", 'ö': "oe", 'ü': "ue", 'ß': "ss", 'æ': "ae", 'ø': "o", 'å': "a", 'œ': "oe", 'ł': "l"}
	for _, g := range []struct{ to, from string }{
		{"a", "àáâãāăą"}, {"c", "çćč"}, {"e", "èéêëēėęě"}, {"i", "ìíîïī"}, {"n", "ñńň"},
		{"o", "òóôõōő"}, {"u", "ùúûūůű"}, {"y", "ýÿ"}, {"s", "śšş"}, {"z", "źżž"}, {"r", "ř"}, {"d", "ď"}, {"t", "ť"},
	} {
		for _, r := range g.from {
			m[r] = g.to
		}
	}
	return m
}()

// Members lists a venue's team.
func (s *Service) Members(ctx context.Context, venueID string) ([]store.Membership, error) {
	return s.Store.VenueMembers(ctx, venueID)
}

// teamLock: one team change per venue at a time, across instances.
func (s *Service) teamLock(ctx context.Context, venueID string) (func(), error) {
	key, tok := "team-"+venueID, newID()
	if err := s.Store.Lock(ctx, key, tok, time.Minute); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = s.Store.Unlock(context.WithoutCancel(ctx), key, tok) }, nil
}

// SetMember adds a user to the venue's team or changes their role.
func (s *Service) SetMember(ctx context.Context, venueID, userID, email, role string) (store.Membership, error) {
	if role = store.NormRole(role); role == "" {
		return store.Membership{}, ErrBadRole
	}
	release, err := s.teamLock(ctx, venueID)
	if err != nil {
		return store.Membership{}, err
	}
	defer release()
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return store.Membership{}, err
	}
	if role != RoleAdmin && lastOwner(ms, userID) {
		return store.Membership{}, ErrLastOwner
	}
	m := store.Membership{VenueID: venueID, UserID: userID, Email: strings.ToLower(email), Role: role, CreatedAt: s.Now().UTC()}
	var before *store.Membership
	for _, x := range ms {
		if x.UserID == userID {
			m.CreatedAt = x.CreatedAt
			before = &x
		}
	}
	if err := s.Store.PutMembership(ctx, m); err != nil {
		return store.Membership{}, err
	}
	if err := s.keepAnOwner(ctx, venueID, hasOwner(ms), func() error {
		if before != nil {
			return s.Store.PutMembership(context.WithoutCancel(ctx), *before)
		}
		return s.Store.DeleteMembership(context.WithoutCancel(ctx), venueID, userID)
	}); err != nil {
		return store.Membership{}, err
	}
	if before != nil && before.Role == RoleAdmin && role != RoleAdmin {
		s.dropInvitesBy(ctx, venueID, m.Email) // no longer an admin: their open invites go
	}
	return m, nil
}

// RemoveMember takes a user off the venue's team (ErrNotFound if they
// are not on it).
func (s *Service) RemoveMember(ctx context.Context, venueID, userID string) error {
	release, err := s.teamLock(ctx, venueID)
	if err != nil {
		return err
	}
	defer release()
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return err
	}
	var gone *store.Membership
	for _, x := range ms {
		if x.UserID == userID {
			gone = &x
		}
	}
	if gone == nil {
		return store.ErrNotFound
	}
	if lastOwner(ms, userID) {
		return ErrLastOwner
	}
	if err := s.Store.DeleteMembership(ctx, venueID, userID); err != nil {
		return err
	}
	if err := s.keepAnOwner(ctx, venueID, hasOwner(ms), func() error { return s.Store.PutMembership(context.WithoutCancel(ctx), *gone) }); err != nil {
		return err
	}
	s.dropInvitesBy(ctx, venueID, gone.Email) // their open invites go with them
	return nil
}

// keepAnOwner checks after a team change that the venue still has an
// owner (a lock that expired, say); if not, undo puts the change back.
// Venues without any owner before the change (seeded, restored) are left
// as they are.
func (s *Service) keepAnOwner(ctx context.Context, venueID string, hadOwner bool, undo func() error) error {
	if !hadOwner {
		return nil
	}
	ms, err := s.Store.VenueMembers(ctx, venueID)
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.Role == RoleAdmin {
			return nil
		}
	}
	if err := undo(); err != nil {
		return err
	}
	return ErrLastOwner
}

func hasOwner(ms []store.Membership) bool {
	for _, m := range ms {
		if m.Role == RoleAdmin {
			return true
		}
	}
	return false
}

// lastOwner: userID is the venue's only owner.
func lastOwner(ms []store.Membership, userID string) bool {
	owners, isOwner := 0, false
	for _, m := range ms {
		if m.Role == RoleAdmin {
			owners++
			isOwner = isOwner || m.UserID == userID
		}
	}
	return isOwner && owners == 1
}

// VenueAs: one venue as the venue list shows it, with the given role (a
// demo session's copy).
func (s *Service) VenueAs(ctx context.Context, venueID, role string) (MyVenue, error) {
	v, err := s.Store.GetVenue(ctx, venueID)
	if err != nil {
		return MyVenue{}, err
	}
	return s.myVenue(ctx, v, role), nil
}

// DPAVersion: the current data processing agreement (Art. 28 GDPR) venues
// accept; the site shows it (apps/site/src/lib/legal.js DPA_VERSION, kept
// in step by a test).
const DPAVersion = "2026-12-10"

// ErrDPA: the venue's admins haven't accepted the current data processing
// agreement yet, so it takes no bookings (no guest data is processed for
// it before that); 403 dpa_required.
var ErrDPA = errors.New("an admin of this venue must accept the data processing agreement first")

// DPAOK: whether the venue may process guest data: its admins accepted the
// current data processing agreement, or DPAExempt says it needs none (the
// website's demo, demo sessions), or the check is off (DPAExempt nil).
func (s *Service) DPAOK(ctx context.Context, venueID string) (bool, error) {
	if s.DPAExempt == nil || s.DPAExempt(venueID) {
		return true, nil
	}
	p, err := s.Plan(ctx, venueID)
	if err != nil {
		return false, err
	}
	return p.DPAVersion == DPAVersion, nil
}

func (s *Service) needDPA(ctx context.Context, venueID string) error {
	ok, err := s.DPAOK(ctx, venueID)
	if err == nil && !ok {
		err = ErrDPA
	}
	return err
}

// AcceptDPA records that an admin (by: their email) accepted the data
// processing agreement's version for the venue; only the current version.
func (s *Service) AcceptDPA(ctx context.Context, venueID, version, by string) (store.Plan, error) {
	if version != DPAVersion {
		return store.Plan{}, fmt.Errorf("%w: not the current data processing agreement (%s)", ErrInvalid, DPAVersion)
	}
	unlock, err := s.LockPlan(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	p, err := s.Plan(ctx, venueID)
	if err != nil {
		return p, err
	}
	now := s.Now().UTC()
	p.DPAVersion, p.DPAAcceptedAt, p.DPAAcceptedBy, p.UpdatedAt = version, &now, by, now
	return p, s.Store.PutPlan(ctx, p)
}

// Slug makes an id from a name ("Raum Süd" → "raum-sued"), of at most 40
// characters; taken reports ids in use, and a number is added until free.
func Slug(name, fallback string, taken func(string) bool) string {
	base := slug(name)
	if strings.HasPrefix(base, "venue-") { // too short, or a demo-copy name
		base = fallback
	}
	id := base
	for i := 2; taken(id); i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}

// Active: a booking that holds its place (confirmed, requested, or a live hold).
func Active(b store.Booking, now time.Time) bool { return active(b, now) }
