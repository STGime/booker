// Package booking turns availability into bookings: it takes holds, writes all
// allocations of a package at once, and verifies after writing so that two
// concurrent guests can never both get the same lane — even on storage that
// cannot enforce constraints (Eurobase shared plan).
package booking

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/mail"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Errors for callers to map to HTTP responses.
var (
	ErrUnavailable  = engine.ErrUnavailable
	ErrInvalid      = errors.New("invalid request")
	ErrForbidden    = errors.New("forbidden")
	ErrWrongState   = errors.New("booking is not in a state that allows this")
	ErrBlockOverlap = errors.New("block overlaps existing bookings")
)

// Service is safe for concurrent use.
type Service struct {
	Store   store.Store
	Now     func() time.Time
	HoldTTL time.Duration
	// EngineTTL: how long a venue config is cached before it is reloaded, so
	// config changes made through another instance take effect.
	EngineTTL time.Duration
	// Background runs work that needn't hold up a request (e.g. a demo
	// copy's sample bookings); nil runs it right away.
	Background func(func())
	// DPAExempt: venues that may take bookings without an accepted data
	// processing agreement (the website's demo, demo sessions); nil: the
	// check is off (tests, tools). See DPAOK.
	DPAExempt func(venueID string) bool
	// FullFeatures: venues that get every feature whatever their plan
	// (the website's demo, demo sessions, the testing phase); nil: none.
	FullFeatures func(venueID string) bool
	// OnlinePayments: whether guests of the venue can pay deposits online
	// (nil: yes). Without, a deposit is paid by bank transfer where the
	// offer allows it (the booking is reserved until then), else on site.
	OnlinePayments func(venueID string) bool

	mu      sync.Mutex
	locks   map[string]*sync.Mutex
	engines map[string]cachedEngine
	// guestCache: per venue, the bookings the guest list is built from
	guestCache sync.Map
	// importing: venues with a guest import running on this instance
	importing sync.Map
	// plan locks (LockPlan)
	planMu    sync.Mutex
	planLocks map[string]*sync.Mutex
	// keyCache: API key hash -> keyCacheEntry (apikeys.go)
	keyCache sync.Map
	// keyRevoked: ids of keys revoked on this instance (never trusted again here)
	keyRevoked sync.Map
	// notesCache: per venue, the guest records for the list (same TTL)
	notesCache     sync.Map
	keysBackfilled sync.Map
	// nlKey: the platform's newsletter link key (newsletter.go)
	nlMu  sync.Mutex
	nlKey []byte
}

type cachedEngine struct {
	e      *engine.Engine
	loaded time.Time
}

// New returns a service with a 15-minute payment hold.
func New(s store.Store) *Service {
	return &Service{Store: s, Now: time.Now, HoldTTL: 15 * time.Minute,
		EngineTTL: 30 * time.Second,
		locks:     map[string]*sync.Mutex{}, engines: map[string]cachedEngine{}}
}

func (s *Service) lock(venueID string) func() {
	s.mu.Lock()
	l, ok := s.locks[venueID]
	if !ok {
		l = &sync.Mutex{}
		s.locks[venueID] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Engine returns the (cached) engine for a venue.
func (s *Service) Engine(ctx context.Context, venueID string) (*engine.Engine, error) {
	s.mu.Lock()
	c, ok := s.engines[venueID]
	s.mu.Unlock()
	if ok && time.Since(c.loaded) < s.EngineTTL {
		return c.e, nil
	}
	v, err := s.Store.GetVenue(ctx, venueID)
	if err != nil {
		return nil, err
	}
	e, err := engine.New(v)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.engines[venueID] = cachedEngine{e, time.Now()}
	s.mu.Unlock()
	return e, nil
}

// forgetEngine drops the cached engine (the config changed in the store).
func (s *Service) forgetEngine(venueID string) {
	s.mu.Lock()
	delete(s.engines, venueID)
	s.mu.Unlock()
}

// SetVenue validates and stores a venue configuration.
func (s *Service) SetVenue(ctx context.Context, v engine.Venue) error {
	e, err := engine.New(v)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	// the account stays while guests are told to transfer to it
	if !v.Transfer.HasAccount() {
		if old, err := s.Store.GetVenue(ctx, v.ID); err == nil && old.Transfer.HasAccount() {
			open, err := s.openTransfers(ctx, v.ID)
			if err != nil {
				return err
			}
			if len(open) > 0 {
				return ErrTransfersOutstanding
			}
		}
	}
	if err := s.Store.PutVenue(ctx, v); err != nil {
		return err
	}
	s.mu.Lock()
	s.engines[v.ID] = cachedEngine{e, time.Now()}
	s.mu.Unlock()
	return nil
}

// ErrConfigConflict: the new configuration removes resources that still have
// future bookings or blocks.
var ErrConfigConflict = errors.New("removed resources still have future bookings")

// Orphan is a future allocation on a resource that a new configuration removes.
type Orphan struct {
	BookingID  string    `json:"booking_id,omitempty"`
	BlockID    string    `json:"block_id,omitempty"`
	ResourceID string    `json:"resource_id"`
	Start      time.Time `json:"start"`
}

// UpdateVenue validates and stores a new configuration for an existing
// venue. Removing a resource that still has future bookings or blocks is
// refused (with the list) unless force is set.
func (s *Service) UpdateVenue(ctx context.Context, v engine.Venue, force bool) ([]Orphan, error) {
	if _, err := engine.New(v); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	endWrite, err := s.beginWrite(ctx, v.ID)
	if err != nil {
		return nil, err
	}
	defer endWrite()
	unlock := s.lock(v.ID)
	defer unlock()
	keep := map[string]bool{}
	for _, r := range v.Resources {
		keep[r.ID] = true
	}
	// Only resources this change removes count (not ones removed earlier).
	removed := map[string]bool{}
	if old, err := s.Store.GetVenue(ctx, v.ID); err == nil {
		for _, r := range old.Resources {
			if !keep[r.ID] {
				removed[r.ID] = true
			}
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	} else if store.IsSandbox(v.ID) {
		return nil, err // a demo copy that was deleted stays deleted
	}
	now := s.Now()
	as, err := s.Store.Allocations(ctx, v.ID, now, now.AddDate(2, 0, 0))
	if err != nil {
		return nil, err
	}
	var orphans []Orphan
	for _, a := range as {
		if a.Active(now) && removed[a.ResourceID] {
			orphans = append(orphans, Orphan{a.BookingID, a.BlockID, a.ResourceID, a.Start})
		}
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].Start.Before(orphans[j].Start) })
	if len(orphans) > 0 && !force {
		return orphans, ErrConfigConflict
	}
	// slot discounts change only through Add/RemoveSlotDiscount: a config
	// loaded in the settings before one was added must not drop it
	if old, err := s.Store.GetVenue(ctx, v.ID); err == nil {
		v.SlotDiscounts = old.SlotDiscounts
	}
	return orphans, s.SetVenue(ctx, v)
}

// AddSlotDiscount adds a discount on one date's start window (from the day
// plan). Discounts more than a week past their day are dropped on the way.
func (s *Service) AddSlotDiscount(ctx context.Context, venueID string, sd engine.SlotDiscount) (engine.SlotDiscount, error) {
	sd.ID = "d-" + newID()[:12]
	err := s.editSlotDiscounts(ctx, venueID, func(e *engine.Engine, ds []engine.SlotDiscount) ([]engine.SlotDiscount, error) {
		cut := s.Now().In(e.Location()).AddDate(0, 0, -7).Format("2006-01-02")
		kept := []engine.SlotDiscount{}
		for _, d := range ds {
			if d.Date >= cut {
				kept = append(kept, d)
			}
		}
		if len(kept) >= MaxSlotDiscounts {
			return nil, fmt.Errorf("%w: at most %d discounts", ErrInvalid, MaxSlotDiscounts)
		}
		return append(kept, sd), nil
	})
	return sd, err
}

// MaxSlotDiscounts: discounts a venue can have at once.
const MaxSlotDiscounts = 200

// RemoveSlotDiscount removes one.
func (s *Service) RemoveSlotDiscount(ctx context.Context, venueID, id string) error {
	return s.editSlotDiscounts(ctx, venueID, func(_ *engine.Engine, ds []engine.SlotDiscount) ([]engine.SlotDiscount, error) {
		for i, d := range ds {
			if d.ID == id {
				return append(ds[:i:i], ds[i+1:]...), nil
			}
		}
		return nil, store.ErrNotFound
	})
}

func (s *Service) editSlotDiscounts(ctx context.Context, venueID string, edit func(*engine.Engine, []engine.SlotDiscount) ([]engine.SlotDiscount, error)) error {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return err
	}
	v, err := s.Store.GetVenue(ctx, venueID)
	if err != nil {
		return err
	}
	if v.SlotDiscounts, err = edit(e, v.SlotDiscounts); err != nil {
		return err
	}
	return s.SetVenue(ctx, v)
}

// ValidateVenue checks a configuration without storing it.
func (s *Service) ValidateVenue(v engine.Venue) error {
	_, err := engine.New(v)
	return err
}

// dayRange covers a booking date generously (packages and venues open past midnight).
func dayRange(e *engine.Engine, date string) (time.Time, time.Time, error) {
	d, err := time.ParseInLocation("2006-01-02", date, e.Location())
	if err != nil {
		return time.Time{}, time.Time{}, engine.ErrDate
	}
	return d.Add(-6 * time.Hour), d.Add(36 * time.Hour), nil
}

func (s *Service) occupancy(ctx context.Context, venueID string, from, to time.Time, excludeOwner string) ([]engine.Allocation, error) {
	as, err := s.Store.Allocations(ctx, venueID, from, to)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	var out []engine.Allocation
	for _, a := range as {
		if a.Active(now) && (excludeOwner == "" || a.BookingID != excludeOwner) {
			out = append(out, a.Engine())
		}
	}
	return out, nil
}

// Quote prices an offer for a party and selection without booking it.
func (s *Service) Quote(ctx context.Context, venueID, offerID string, guests int, d engine.Minutes, sel engine.Selection) (engine.Quote, error) {
	return s.quoteFor(ctx, venueID, offerID, guests, d, sel, engine.Online, "", time.Time{})
}

// QuoteAt prices like Quote for a start on the business day date, with the
// offer's price for that time (engine.TimePrice).
func (s *Service) QuoteAt(ctx context.Context, venueID, offerID string, guests int, d engine.Minutes, sel engine.Selection, date string, start time.Time) (engine.Quote, error) {
	return s.quoteFor(ctx, venueID, offerID, guests, d, sel, engine.Online, date, start)
}

// quoteFor prices for a channel (staff may book other lengths, see
// engine.DurationOK).
func (s *Service) quoteFor(ctx context.Context, venueID, offerID string, guests int, d engine.Minutes, sel engine.Selection, ch engine.Channel, date string, start time.Time) (engine.Quote, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return engine.Quote{}, err
	}
	o, ok := e.Offer(offerID)
	if !ok {
		return engine.Quote{}, engine.ErrUnknownOffer
	}
	if guests < o.MinGuests || guests > o.MaxGuests {
		return engine.Quote{}, fmt.Errorf("%w (%d–%d)", engine.ErrGuests, o.MinGuests, o.MaxGuests)
	}
	if !e.DurationOK(o, d, ch) {
		return engine.Quote{}, engine.ErrDuration
	}
	return e.QuoteAt(o, date, start, guests, d, sel, nil, nil)
}

// Availability lists bookable starts for a query.
func (s *Service) Availability(ctx context.Context, venueID string, q engine.Query) ([]engine.Option, error) {
	return s.AvailabilityFor(ctx, venueID, q, "")
}

// AvailabilityFor lists bookable starts as if the booking `exclude` were not
// there: the times it could be changed to (its own slot stays bookable).
func (s *Service) AvailabilityFor(ctx context.Context, venueID string, q engine.Query, exclude string) ([]engine.Option, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, err
	}
	from, to, err := dayRange(e, q.Date)
	if err != nil {
		return nil, err
	}
	q.Now = s.Now()
	occ, err := s.occupancy(ctx, venueID, from, to, exclude)
	if err != nil {
		return nil, err
	}
	return e.Options(q, occ)
}

// Suggest returns alternatives near the desired start, across ±3 days.
func (s *Service) Suggest(ctx context.Context, venueID string, q engine.Query, desired time.Time, max int) ([]engine.Option, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, err
	}
	from, to, err := dayRange(e, q.Date)
	if err != nil {
		return nil, err
	}
	q.Now = s.Now()
	occ, err := s.occupancy(ctx, venueID, from.AddDate(0, 0, -3), to.AddDate(0, 0, 3), "")
	if err != nil {
		return nil, err
	}
	return e.Suggest(q, desired, occ, max)
}

// Request is a booking request from the widget or staff.
type Request struct {
	OfferID   string           `json:"offer"`
	Guests    int              `json:"guests"`
	Date      string           `json:"date"`
	Duration  engine.Minutes   `json:"duration"`
	Start     time.Time        `json:"start"`
	Name      string           `json:"name"`
	Email     string           `json:"email"`
	Phone     string           `json:"phone"`
	Notes     string           `json:"notes"`
	Lang      string           `json:"lang"`
	Selection engine.Selection `json:"selection"`
	// Resources: staff can book these exact resources (e.g. lanes 1 and 2).
	Resources []string `json:"resources"`
	// Seating: the guest's choice of resource type (terrace); empty = any.
	Seating string `json:"seating"`
	// Fields: answers to the venue's booking fields (online: those asked
	// in the widget).
	Fields map[string]string `json:"fields"`
	// Newsletter: the guest ticked the newsletter box (online only; they
	// confirm by email before they are subscribed).
	Newsletter bool           `json:"newsletter,omitempty"`
	Channel    engine.Channel `json:"-"`
	// ForGuest: book for this known guest (their key), not the guest the
	// contact details make (the CentralPlanner-compatible API's contact_id).
	ForGuest string `json:"-"`
	// prefer: resources to try first (recurring bookings keep their lanes).
	prefer   []string
	seriesID string
	seriesNo int
}

func (r *Request) validate() error {
	// stored clean: no markup, control or invisible characters
	r.Name, r.Email, r.Phone = engine.CleanLine(r.Name), engine.CleanLine(r.Email), engine.CleanLine(r.Phone)
	r.Notes = engine.CleanText(r.Notes)
	if r.Name == "" {
		return fmt.Errorf("%w: name required", ErrInvalid)
	}
	if r.Channel != engine.Staff {
		if _, err := mail.ParseAddress(r.Email); err != nil {
			return fmt.Errorf("%w: valid email required", ErrInvalid)
		}
	}
	if r.Phone != "" && !engine.ValidPhone(r.Phone) {
		return fmt.Errorf("%w: that doesn't look like a phone number", ErrInvalid)
	}
	if len(r.Notes) > 2000 || len(r.Name) > 200 || len(r.Email) > 254 || len(r.Phone) > 40 {
		return fmt.Errorf("%w: text too long", ErrInvalid)
	}
	r.Lang = engine.NormLang(r.Lang)
	if r.Channel != engine.Staff {
		r.Resources = nil // guests can't choose lanes
	}
	return nil
}

// checkResources: staff-chosen resources must exist and be of a type the
// offer books.
func checkResources(e *engine.Engine, o engine.Offer, ids []string) error {
	for _, id := range ids {
		res, ok := e.Resource(id)
		if !ok || !o.Needs(res.TypeID) {
			return fmt.Errorf("%w: %s can't be used for this booking", ErrInvalid, id)
		}
	}
	return nil
}

// hasResources: the option uses every one of the chosen resources.
func hasResources(opt engine.Option, ids []string) error {
	got := map[string]bool{}
	for _, a := range opt.Allocations {
		got[a.ResourceID] = true
	}
	for _, id := range ids {
		if !got[id] {
			return fmt.Errorf("%w: %s is not free", ErrUnavailable, id)
		}
	}
	return nil
}

// Book creates one booking with all allocations of the offer, or nothing.
func (s *Service) Book(ctx context.Context, venueID string, r Request) (store.Booking, error) {
	if err := r.validate(); err != nil {
		return store.Booking{}, err
	}
	if err := s.needDPA(ctx, venueID); err != nil {
		return store.Booking{}, err
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return store.Booking{}, err
	}
	offer, ok := e.Offer(r.OfferID)
	if !ok {
		return store.Booking{}, engine.ErrUnknownOffer
	}
	from, to, err := dayRange(e, r.Date)
	if err != nil {
		return store.Booking{}, err
	}
	if err := checkResources(e, offer, r.Resources); err != nil {
		return store.Booking{}, err
	}
	prefer := r.Resources
	if len(prefer) == 0 {
		prefer = r.prefer
	}
	q := engine.Query{OfferID: r.OfferID, Guests: r.Guests, Date: r.Date, Duration: r.Duration, Channel: r.Channel, Prefer: prefer, Exact: r.Resources, Seating: r.Seating}

	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()

	now := s.Now()
	q.Now = now
	occ, err := s.occupancy(ctx, venueID, from, to, "")
	if err != nil {
		return store.Booking{}, err
	}
	opt, err := e.Check(q, r.Start, occ)
	if err != nil {
		return store.Booking{}, err
	}
	if err := hasResources(opt, r.Resources); err != nil {
		return store.Booking{}, err
	}
	if r.Channel != engine.Staff && len(offer.Price.Categories) > 0 && len(r.Selection.Categories) == 0 {
		return store.Booking{}, fmt.Errorf("%w: %w: say how many guests are in each category", ErrInvalid, engine.ErrSelection)
	}
	quote, err := e.QuoteAt(offer, r.Date, opt.Start, r.Guests, r.Duration, r.Selection, r.Resources, opt.Allocations)
	if err != nil {
		return store.Booking{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	fields, err := e.Venue().CheckFields(engine.ForBooking, r.Fields, r.Channel != engine.Staff)
	if err != nil {
		return store.Booking{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	b := store.Booking{
		ID: newID(), VenueID: venueID, OfferID: r.OfferID, Channel: r.Channel,
		Guests: r.Guests, Date: r.Date, Duration: r.Duration, Start: opt.Start, End: opt.End,
		Name: r.Name, Email: r.Email, Phone: r.Phone, Notes: r.Notes, Lang: r.Lang,
		Price: quote.Total, Deposit: quote.Deposit, Lines: quote.Lines, Selection: quote.Selection,
		Seating: r.Seating, Fields: fields, ManageToken: newID() + newID(), CreatedAt: now,
		Status: store.Confirmed, SeriesID: r.seriesID, SeriesNo: r.seriesNo,
	}
	var expires *time.Time
	switch {
	case r.Channel == engine.Staff:
		b.Deposit = 0 // staff collect on site
	case quote.Deposit > 0 && s.OnlinePayments != nil && !s.OnlinePayments(venueID):
		// no online payment: by bank transfer (reserved until it is due), else on site
		v := e.Venue()
		if v.TransferOffered(offer, now, opt.Start) {
			if err := s.transferRoom(ctx, venueID, r.Email, GuestKey(store.Booking{Name: r.Name, Email: r.Email, Phone: r.Phone, ID: b.ID}, CountryCode(v.TimeZone))); err != nil {
				return store.Booking{}, err
			}
			due := v.TransferDue(now)
			b.Status, b.PayMethod, b.TransferDue = store.PendingPayment, store.PayTransfer, &due
		} else {
			b.Deposit = 0 // collected on site
			if offer.RequestOnly {
				b.Status = store.Requested
			}
		}
	case quote.Deposit > 0:
		b.Status = store.PendingPayment
		t := now.Add(s.HoldTTL)
		expires, b.HoldExpires = &t, &t
	case offer.RequestOnly:
		b.Status = store.Requested
	}

	// a guest merged into another one: the booking goes to that one
	b.GuestKey = s.resolveGuest(ctx, venueID, GuestKey(b, CountryCode(e.Venue().TimeZone)))
	if r.ForGuest != "" {
		b.GuestKey = s.resolveGuest(ctx, venueID, r.ForGuest)
	}
	defer s.guestsChanged(venueID) // after the write
	if err := s.Store.InsertBooking(ctx, b); err != nil {
		return store.Booking{}, err
	}
	if err := s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, expires, from, to); err != nil {
		s.rollback(ctx, b)
		return store.Booking{}, err
	}
	if r.Newsletter && r.Channel == engine.Online {
		// the booking stands even if this fails (the guest can ask again)
		if err := s.askNewsletter(ctx, e, b); err != nil {
			slog.Warn("newsletter consent", "booking", b.ID, "err", err)
		}
	}
	return b, nil
}

// writeAllocations stores allocations under owner, then verifies them
// against every other active allocation except those of ignore (the
// booking's own old allocations during a change).
func (s *Service) writeAllocations(ctx context.Context, e *engine.Engine, venueID, owner, ignore string, opts []engine.Allocation, expires *time.Time, from, to time.Time) error {
	stamp := s.Now()
	allocs := make([]store.Allocation, len(opts))
	for i, a := range opts {
		allocs[i] = store.Allocation{ID: newID(), VenueID: venueID, BookingID: owner, ResourceID: a.ResourceID,
			Start: a.Start, End: a.End, Units: a.Units, ExpiresAt: expires, CreatedAt: stamp}
	}
	if err := s.Store.InsertAllocations(ctx, allocs); err != nil {
		return err
	}
	return s.verify(ctx, e, venueID, owner, ignore, from, to)
}

// rollback must finish even if the request was cancelled.
func (s *Service) rollback(ctx context.Context, b store.Booking) {
	ctx = context.WithoutCancel(ctx)
	_ = s.Store.DeleteBookingAllocations(ctx, b.ID)
	b.Status = store.Cancelled
	b.HoldExpires = nil
	_ = s.Store.UpdateBooking(ctx, b, store.StatusFields...)
}

// verify re-reads the stored allocations and checks that the booking's
// allocations fit together with every other active allocation. A writer that
// sees any conflict rolls back. Because each writer inserts before it
// verifies, of two racing writers (in any process) the one that verifies
// second always sees the other's rows, so both can never succeed. When both
// see each other, both roll back: safe, the guest simply retries.
func (s *Service) verify(ctx context.Context, e *engine.Engine, venueID, owner, ignore string, from, to time.Time) error {
	as, err := s.Store.Allocations(ctx, venueID, from, to)
	if err != nil {
		return err
	}
	now := s.Now()
	var mine, others []store.Allocation
	for _, a := range as {
		if !a.Active(now) || (ignore != "" && a.BookingID == ignore) {
			continue
		}
		if a.BookingID == owner {
			mine = append(mine, a)
		} else {
			others = append(others, a)
		}
	}
	if len(mine) == 0 {
		return fmt.Errorf("verify: allocations of %s not found after write", owner)
	}
	for _, m := range mine {
		r, ok := e.Resource(m.ResourceID)
		if !ok {
			return ErrUnavailable
		}
		pool := false
		for _, t := range e.Venue().ResourceTypes {
			if t.ID == r.TypeID {
				pool = t.Pool
			}
		}
		// Include this booking's own other allocations on the same resource
		// (packages may use one pool twice).
		var same []engine.Allocation
		for _, o := range others {
			if o.ResourceID == m.ResourceID {
				same = append(same, o.Engine())
			}
		}
		for _, o := range mine {
			if o.ID != m.ID && o.ResourceID == m.ResourceID {
				same = append(same, o.Engine())
			}
		}
		used := peakUnits(same, m.Start, m.End)
		if !pool && used > 0 || pool && used+m.Units > r.Capacity {
			return ErrUnavailable
		}
	}
	return nil
}

func peakUnits(as []engine.Allocation, s, e time.Time) int {
	points := []time.Time{s}
	for _, a := range as {
		if a.Start.After(s) && a.Start.Before(e) {
			points = append(points, a.Start)
		}
	}
	max := 0
	for _, p := range points {
		sum := 0
		for _, a := range as {
			if !a.Start.After(p) && a.End.After(p) {
				sum += a.Units
			}
		}
		if sum > max {
			max = sum
		}
	}
	return max
}

// ConfirmPayment marks a held booking as paid and makes its allocations
// permanent. If the hold already expired, the booking is re-allocated from
// scratch (the original lanes may have been sold meanwhile); if nothing fits
// any more it returns ErrUnavailable and the caller refunds.
func (s *Service) ConfirmPayment(ctx context.Context, bookingID, paymentID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	unlock := s.lock(b.VenueID)
	defer unlock()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	// Re-read under the lock: a cancel may have happened meanwhile.
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	if b.Status == store.Confirmed {
		return b, nil
	}
	if b.Status != store.PendingPayment {
		return b, ErrWrongState
	}
	if b.HoldExpires != nil && !b.HoldExpires.After(s.Now()) {
		e, err := s.Engine(ctx, b.VenueID)
		if err != nil {
			return b, err
		}
		from, to, _ := dayRange(e, b.Date)
		if err := s.Store.DeleteBookingAllocations(ctx, b.ID); err != nil {
			return b, err
		}
		occ, err := s.occupancy(ctx, b.VenueID, from, to, "")
		if err != nil {
			return b, err
		}
		q := engine.Query{OfferID: b.OfferID, Guests: b.Guests, Date: b.Date, Duration: b.Duration, Channel: engine.Staff}
		opt, err := e.Check(q, b.Start, occ)
		if err == nil {
			err = s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, nil, from, to)
		}
		if err != nil {
			s.rollback(ctx, b)
			return b, ErrUnavailable
		}
	} else if err := s.Store.ClearExpiry(ctx, b.ID); err != nil {
		return b, err
	}
	b.Status, b.HoldExpires, b.PaymentID = store.Confirmed, nil, paymentID
	defer s.guestsChanged(b.VenueID)
	return b, s.Store.UpdateBooking(ctx, b, store.StatusFields...)
}

// ConfirmRequest lets staff accept a request-only booking.
func (s *Service) ConfirmRequest(ctx context.Context, bookingID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	unlock := s.lock(b.VenueID)
	defer unlock()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	if b.Status != store.Requested {
		return b, ErrWrongState
	}
	b.Status = store.Confirmed
	defer s.guestsChanged(b.VenueID)
	return b, s.Store.UpdateBooking(ctx, b, store.StatusFields...)
}

// ErrBusy: another request (maybe on another instance) is changing the
// same booking right now.
var ErrBusy = errors.New("being changed right now (another change or a restore), try again in a moment")

// lockBooking serialises writers of one booking across all instances.
func (s *Service) lockBooking(ctx context.Context, id string) (func(), error) {
	key, tok := "booking-"+id, newID()
	// Long enough for the slowest change (a dozen store calls with
	// timeouts); a crashed holder blocks the booking at most this long.
	if err := s.Store.Lock(ctx, key, tok, 10*time.Minute); err != nil {
		if errors.Is(err, store.ErrLocked) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return func() { _ = s.Store.Unlock(context.WithoutCancel(ctx), key, tok) }, nil
}

// ErrTooLate: the guest's change or cancellation deadline has passed.
var ErrTooLate = errors.New("too late to change or cancel this booking online")

// ErrNotOnline: the venue doesn't let guests make this change or
// cancellation online (only staff can).
var ErrNotOnline = errors.New("the venue doesn't allow this online; please contact the venue")

// Cancel releases a booking's resources (staff).
func (s *Service) Cancel(ctx context.Context, bookingID string) (store.Booking, error) {
	return s.CancelAs(ctx, bookingID, engine.Staff)
}

// CancelAs cancels a booking. Guests (Online) must cancel before the offer's
// cancellation deadline and get a paid deposit back only within the refund
// rule; when staff cancel, a paid deposit is always due back. RefundDue
// records the amount; paying it out is the payment provider's job.
func (s *Service) CancelAs(ctx context.Context, bookingID string, ch engine.Channel) (store.Booking, error) {
	return s.cancel(ctx, bookingID, ch, new(store.Status), false)
}

// Decline turns a request (request-only offer) down: it is cancelled with
// the stage "declined", so the guest gets the declined email and the guest
// history shows it apart from cancellations. Only requests can be declined.
func (s *Service) Decline(ctx context.Context, bookingID string) (store.Booking, error) {
	b, _, err := s.DeclineReport(ctx, bookingID)
	return b, err
}

// DeclineReport declines like Decline and returns the status before (for
// the guest's email).
func (s *Service) DeclineReport(ctx context.Context, bookingID string) (store.Booking, store.Status, error) {
	var before store.Status
	b, err := s.cancel(ctx, bookingID, engine.Staff, &before, true)
	return b, before, err
}

// Stages staff can record on a confirmed booking: a no-show ("" undoes it).
var stageFrom = map[string]time.Duration{"": 0, store.StageNoShow: 0}

// SetStage marks a confirmed booking as a no-show once it started, or ""
// to undo that. A no-show keeps its lanes: staff move or shorten it to
// free them.
func (s *Service) SetStage(ctx context.Context, bookingID, stage string) (store.Booking, error) {
	early, ok := stageFrom[stage]
	if !ok {
		return store.Booking{}, fmt.Errorf("%w: unknown stage %q", ErrInvalid, stage)
	}
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID) // not during a restore
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	if b.Status != store.Confirmed {
		return b, ErrWrongState
	}
	if stage != "" && s.Now().Before(b.Start.Add(-early)) {
		return b, fmt.Errorf("%w: too early to mark this booking", ErrWrongState)
	}
	if b.Stage == stage {
		return b, nil
	}
	b.Stage = stage
	defer s.guestsChanged(b.VenueID)
	return b, s.Store.UpdateBooking(ctx, b, "stage")
}

// CancelReport cancels like CancelAs and also returns the status the
// booking had just before, read under the booking's lock: Cancelled means
// this call changed nothing (e.g. a concurrent cancel won).
func (s *Service) CancelReport(ctx context.Context, bookingID string, ch engine.Channel) (store.Booking, store.Status, error) {
	var before store.Status
	b, err := s.cancel(ctx, bookingID, ch, &before, false)
	return b, before, err
}

func (s *Service) cancel(ctx context.Context, bookingID string, ch engine.Channel, before *store.Status, decline bool, guard ...func(store.Booking) error) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	unlock := s.lock(b.VenueID)
	defer unlock()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	*before = b.Status
	for _, g := range guard { // the caller's condition, checked under the lock
		if err := g(b); err != nil {
			return b, err
		}
	}
	if decline && b.Status == store.Cancelled && b.Stage == store.StageDeclined {
		return b, nil // a retried decline
	}
	if decline && b.Status != store.Requested {
		return b, ErrWrongState
	}
	// staff cancelling a request is declining it (the guest gets that email)
	decline = decline || ch == engine.Staff && b.Status == store.Requested
	if b.Status == store.Cancelled {
		return b, nil
	}
	now := s.Now()
	var policy engine.Policy
	if ch != engine.Staff { // guests: without the policy we can't decide
		e, err := s.Engine(ctx, b.VenueID)
		if err != nil {
			return b, err
		}
		o, ok := e.Offer(b.OfferID)
		if !ok {
			return b, engine.ErrUnknownOffer
		}
		policy = o.Policy
	}
	if ch != engine.Staff && policy.NoCancel {
		return b, ErrNotOnline
	}
	if ch != engine.Staff && !policy.CanCancel(b.Start, now) {
		return b, ErrTooLate
	}
	if b.PaymentID != "" && b.Deposit > 0 && (ch == engine.Staff || policy.Refunds(b.Start, now)) {
		b.RefundDue = b.Deposit
	}
	if err := s.Store.DeleteBookingAllocations(ctx, b.ID); err != nil {
		return b, err
	}
	b.Status, b.HoldExpires, b.Stage = store.Cancelled, nil, ""
	if decline {
		b.Stage = store.StageDeclined
	}
	defer s.guestsChanged(b.VenueID)
	return b, s.Store.UpdateBooking(ctx, b, store.StatusFields...)
}

// fixedParts refuses a guest change the offer's policy doesn't allow online.
// Sending the current value of a fixed part is fine.
func fixedParts(p engine.Policy, b store.Booking, r ChangeRequest) error {
	if !p.GuestChanges() {
		return ErrNotOnline
	}
	part := func(name string, changed bool) error {
		if changed && p.IsFixed(name) {
			return fmt.Errorf("%w: the %s can't be changed online", ErrNotOnline, name)
		}
		return nil
	}
	return errors.Join(
		part("time", (!r.Start.IsZero() && !r.Start.Equal(b.Start)) || (r.Date != "" && r.Date != b.Date)),
		part("duration", r.Duration != 0 && r.Duration != b.Duration),
		part("guests", (r.Guests != 0 && r.Guests != b.Guests) || (r.Selection != nil && !maps.Equal(r.Selection.Categories, b.Selection.Categories))),
	)
}

// ChangeRequest changes a booking. Zero fields keep the current value.
type ChangeRequest struct {
	Start time.Time `json:"start"`
	// Date: the business date the new start belongs to (needed for starts
	// after midnight). Empty: the date whose opening hours contain Start.
	Date      string            `json:"date"`
	Duration  engine.Minutes    `json:"duration"`
	Guests    int               `json:"guests"`
	Selection *engine.Selection `json:"selection"`
	// Resources: staff can move a booking onto these resources (e.g. lane 4).
	Resources []string       `json:"resources"`
	Channel   engine.Channel `json:"-"`
}

// Change moves or resizes a booking all-or-nothing. The new allocations are
// written under a temporary owner and verified; then they are handed to the
// booking, the booking's schedule is updated and only then are the old
// allocations removed by id. A failure before the hand-over leaves the old
// booking as it was; a crash after it can leave the old allocations in place
// as well (the lanes stay blocked, never double-booked). Guest changes of a
// request-only offer go back to staff for approval.
func (s *Service) Change(ctx context.Context, bookingID string, r ChangeRequest) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return store.Booking{}, err
	}
	defer endWrite()
	unlock := s.lock(b.VenueID)
	defer unlock()
	release, err := s.lockBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	defer release()
	if b, err = s.Store.GetBooking(ctx, bookingID); err != nil {
		return b, err
	}
	now := s.Now()
	switch {
	case b.Status == store.Confirmed, b.Status == store.Requested:
	case b.Status == store.PendingPayment && b.HoldExpires != nil && b.HoldExpires.After(now):
	case b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer: // reserved until the transfer is due
	default:
		return b, ErrWrongState
	}
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	offer, ok := e.Offer(b.OfferID)
	if !ok {
		return b, engine.ErrUnknownOffer
	}
	if r.Channel != engine.Staff {
		if err := fixedParts(offer.Policy, b, r); err != nil {
			return b, err
		}
	}
	if r.Channel != engine.Staff && !offer.Policy.CanChange(b.Start, now, b.PaymentID != "" && b.Deposit > 0) {
		return b, ErrTooLate
	}
	start, dur, guests := r.Start, r.Duration, r.Guests
	if start.IsZero() {
		start = b.Start
	}
	// a guest waiting to pay by transfer can't move the booking before the
	// transfer is due, or beyond the year the transfer covers
	if r.Channel != engine.Staff && b.Status == store.PendingPayment && b.PayMethod == store.PayTransfer && b.TransferDue != nil &&
		(!start.After(*b.TransferDue) || start.After(b.CreatedAt.AddDate(0, 0, engine.MaxTransferAheadDays))) {
		return b, fmt.Errorf("%w: while the transfer is outstanding, the booking can only move to after %s", ErrTooLate, b.TransferDue.Format("2006-01-02"))
	}
	if dur == 0 {
		dur = b.Duration
	}
	if guests == 0 {
		guests = b.Guests
	}
	sel := b.Selection
	if r.Selection != nil {
		sel = *r.Selection
	} else if guests != b.Guests {
		if len(offer.Price.Categories) > 0 {
			return b, fmt.Errorf("%w: %w: say how many guests are in each category", ErrInvalid, engine.ErrSelection)
		}
	}
	quote, err := e.Quote(offer, guests, dur, sel, r.Resources)
	if err != nil {
		return b, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	date, from, to, err := changeDate(e, b, r, start)
	if err != nil {
		return b, err
	}
	if err := checkResources(e, offer, r.Resources); err != nil {
		return b, err
	}
	oldAllocs, err := s.bookingAllocations(ctx, b)
	if err != nil {
		return b, err
	}
	prefer := r.Resources
	if len(prefer) == 0 { // keep the same lanes/tables where possible
		for _, a := range oldAllocs {
			prefer = append(prefer, a.ResourceID)
		}
	}
	occ, err := s.occupancy(ctx, b.VenueID, from, to, b.ID)
	if err != nil {
		return b, err
	}
	q := engine.Query{OfferID: b.OfferID, Guests: guests, Date: date, Duration: dur, Channel: r.Channel, Now: now, Prefer: prefer, Exact: r.Resources, Seating: b.Seating}
	if len(r.Resources) > 0 || !slices.Contains(e.SeatingChoices(b.OfferID), b.Seating) {
		q.Seating = "" // staff chose the resources, or the choice is gone from the offer
	}
	if r.Channel == engine.Staff && start.Equal(b.Start) {
		q.Now = time.Time{} // staff may extend or rearrange a booking that already started; only moves must be ahead
	}
	opt, err := e.Check(q, start, occ)
	if err != nil {
		return b, err
	}
	if err := hasResources(opt, r.Resources); err != nil { // staff asked for these exact resources
		return b, err
	}
	if quote, err = e.QuoteAt(offer, date, opt.Start, guests, dur, sel, r.Resources, opt.Allocations); err != nil {
		return b, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	tmp := "chg-" + newID()
	// The temporary rows expire by themselves if we crash before the
	// hand-over; long enough for the slowest store round trips.
	tmpExpiry := now.Add(10 * time.Minute)
	if err := s.writeAllocations(ctx, e, b.VenueID, tmp, b.ID, opt.Allocations, &tmpExpiry, from, to); err != nil {
		_ = s.Store.DeleteBookingAllocations(context.WithoutCancel(ctx), tmp)
		return b, err
	}
	discard := func() { _ = s.Store.DeleteBookingAllocations(context.WithoutCancel(ctx), tmp) }

	// Another instance may have cancelled, confirmed or changed the booking
	// meanwhile: re-read it and its allocations and give up on any difference.
	cur, err := s.Store.GetBooking(ctx, b.ID)
	if err != nil {
		discard()
		return b, err
	}
	curAllocs, err := s.bookingAllocations(ctx, cur)
	if err != nil {
		discard()
		return b, err
	}
	if cur.Status != b.Status || !cur.Start.Equal(b.Start) || !cur.End.Equal(b.End) || !sameIDs(oldAllocs, curAllocs) {
		discard()
		return cur, fmt.Errorf("%w: the booking was changed meanwhile, try again", ErrWrongState)
	}
	newAllocs, err := s.Store.Allocations(ctx, b.VenueID, from.Add(-48*time.Hour), to.Add(48*time.Hour))
	if err != nil {
		discard()
		return b, err
	}
	var newIDs []string
	for _, a := range newAllocs {
		if a.BookingID == tmp {
			newIDs = append(newIDs, a.ID)
		}
	}

	ctx = context.WithoutCancel(ctx) // from here on, finish or undo
	var expires *time.Time
	if b.Status == store.PendingPayment {
		expires = b.HoldExpires
	}
	if err := s.Store.ReassignAllocations(ctx, tmp, b.ID, expires); err != nil {
		// some rows may already belong to the booking: remove exactly ours
		_ = s.Store.DeleteAllocations(ctx, newIDs)
		discard()
		return b, err
	}
	nb := b
	nb.Date, nb.Start, nb.End, nb.Duration, nb.Guests = date, opt.Start, opt.End, dur, guests
	nb.Price, nb.Lines, nb.Selection = quote.Total, quote.Lines, quote.Selection
	fields := store.ScheduleFields
	if r.Channel != engine.Staff && offer.RequestOnly && nb.Status == store.Confirmed {
		nb.Status = store.Requested // staff must approve the new time/size
		fields = append(append([]string{}, fields...), "status")
	}
	// a no-show belonged to the old time
	if nb.Stage != "" && (!nb.Start.Equal(b.Start) || nb.Date != b.Date || nb.Status != store.Confirmed) {
		nb.Stage = ""
		fields = append(append([]string{}, fields...), "stage")
	}
	if err := s.Store.UpdateBooking(ctx, nb, fields...); err != nil && !s.changeApplied(ctx, b, nb, newIDs, err) {
		return b, err
	}
	s.guestsChanged(b.VenueID)
	oldIDs := make([]string, len(oldAllocs))
	for i, a := range oldAllocs {
		oldIDs[i] = a.ID
	}
	if err := s.Store.DeleteAllocations(ctx, oldIDs); err != nil {
		// The booking now holds old and new rows: nothing is double-booked,
		// the old lanes stay blocked until staff cancel or change it again.
		slog.Warn("change: old allocations not removed", "booking", b.ID, "err", err)
	}
	return nb, nil
}

// changeApplied decides after a failed schedule update: the write may have
// happened anyway (lost response). Our new rows are removed only if the
// booking provably still has its old schedule; if it is unclear, old and new
// rows are both kept (extra lanes blocked, never double-booked).
func (s *Service) changeApplied(ctx context.Context, old, nb store.Booking, newIDs []string, err error) bool {
	cur, gerr := s.Store.GetBooking(ctx, old.ID)
	if gerr == nil && cur.Start.Equal(nb.Start) && cur.End.Equal(nb.End) {
		return true
	}
	if gerr == nil && cur.Start.Equal(old.Start) && cur.End.Equal(old.End) {
		_ = s.Store.DeleteAllocations(ctx, newIDs)
		return false
	}
	slog.Warn("change: unclear whether the booking was updated; keeping old and new allocations", "booking", old.ID, "err", err)
	return false
}

// bookingAllocations returns the allocations a booking holds.
func (s *Service) bookingAllocations(ctx context.Context, b store.Booking) ([]store.Allocation, error) {
	all, err := s.Store.Allocations(ctx, b.VenueID, b.Start.Add(-48*time.Hour), b.End.Add(48*time.Hour))
	if err != nil {
		return nil, err
	}
	var out []store.Allocation
	for _, a := range all {
		if a.BookingID == b.ID {
			out = append(out, a)
		}
	}
	return out, nil
}

func sameIDs(a, b []store.Allocation) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]bool{}
	for _, x := range a {
		set[x.ID] = true
	}
	for _, x := range b {
		if !set[x.ID] {
			return false
		}
	}
	return true
}

// changeDate picks the business date of a changed booking: the requested
// one, else the booking's own date or the start's calendar date or the day
// before, whichever opening day contains the start (late-night starts after
// midnight belong to the previous day).
func changeDate(e *engine.Engine, b store.Booking, r ChangeRequest, start time.Time) (string, time.Time, time.Time, error) {
	if r.Date != "" {
		from, to, err := dayRange(e, r.Date)
		return r.Date, from, to, err
	}
	local := start.In(e.Location())
	cands := []string{b.Date, local.Format("2006-01-02"), local.AddDate(0, 0, -1).Format("2006-01-02")}
	for _, d := range cands {
		from, to, err := dayRange(e, d)
		if err != nil {
			continue
		}
		if e.Opens(d, start) {
			return d, from, to, nil
		}
	}
	d := local.Format("2006-01-02")
	from, to, err := dayRange(e, d)
	return d, from, to, err
}

// GetByToken returns a booking for the guest's manage link.
func (s *Service) GetByToken(ctx context.Context, id, token string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, id)
	if err != nil {
		return b, err
	}
	if token == "" || !constEq(b.ManageToken, token) {
		return store.Booking{}, ErrForbidden
	}
	return b, nil
}

func constEq(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var v byte
	for i := 0; i < len(a); i++ {
		v |= a[i] ^ b[i]
	}
	return v == 0
}

// BlockRequest blocks resources for a private event or maintenance.
type BlockRequest struct {
	ResourceIDs []string  `json:"resource_ids"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Reason      string    `json:"reason"`
	// Force creates the block even if bookings overlap (staff resolve them).
	Force bool `json:"force"`
}

// Conflict is a booking that overlaps a requested block.
type Conflict struct {
	BookingID  string    `json:"booking_id"`
	ResourceID string    `json:"resource_id"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
}

// AddBlock blocks resources. Without Force it refuses when bookings overlap
// and returns them, so staff see conflicts before saving.
func (s *Service) AddBlock(ctx context.Context, venueID string, r BlockRequest) (store.Block, []Conflict, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return store.Block{}, nil, err
	}
	if !r.End.After(r.Start) || len(r.ResourceIDs) == 0 {
		return store.Block{}, nil, fmt.Errorf("%w: need resources and end after start", ErrInvalid)
	}
	for _, id := range r.ResourceIDs {
		if _, ok := e.Resource(id); !ok {
			return store.Block{}, nil, fmt.Errorf("%w: unknown resource %s", ErrInvalid, id)
		}
	}
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return store.Block{}, nil, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	as, err := s.Store.Allocations(ctx, venueID, r.Start, r.End)
	if err != nil {
		return store.Block{}, nil, err
	}
	want := map[string]bool{}
	for _, id := range r.ResourceIDs {
		want[id] = true
	}
	var conflicts []Conflict
	now := s.Now()
	for _, a := range as {
		if a.Active(now) && a.BookingID != "" && want[a.ResourceID] {
			conflicts = append(conflicts, Conflict{a.BookingID, a.ResourceID, a.Start, a.End})
		}
	}
	sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Start.Before(conflicts[j].Start) })
	if len(conflicts) > 0 && !r.Force {
		return store.Block{}, conflicts, ErrBlockOverlap
	}
	bl := store.Block{ID: newID(), VenueID: venueID, ResourceIDs: r.ResourceIDs, Start: r.Start, End: r.End, Reason: r.Reason, CreatedAt: now}
	if err := s.Store.InsertBlock(ctx, bl); err != nil {
		return bl, nil, err
	}
	var allocs []store.Allocation
	for _, id := range r.ResourceIDs {
		res, _ := e.Resource(id)
		units := 1
		if res.Capacity > 1 {
			units = res.Capacity
		}
		allocs = append(allocs, store.Allocation{ID: newID(), VenueID: venueID, BlockID: bl.ID, ResourceID: id,
			Start: r.Start, End: r.End, Units: units, CreatedAt: now})
	}
	rollback := func() {
		cctx := context.WithoutCancel(ctx)
		_ = s.Store.DeleteBlockAllocations(cctx, bl.ID)
		_ = s.Store.DeleteBlock(cctx, bl.ID)
	}
	if err := s.Store.InsertAllocations(ctx, allocs); err != nil {
		rollback()
		return bl, nil, err
	}
	// verify after write, as bookings do: another API instance may have
	// booked one of these resources between our check and our write. Our
	// block is now visible to its verify, and its booking to ours, so at
	// least one of the two backs off (a forced block keeps them on purpose).
	if !r.Force {
		after, err := s.Store.Allocations(ctx, venueID, r.Start, r.End)
		if err != nil {
			rollback()
			return bl, nil, err
		}
		for _, a := range after {
			if a.Active(s.Now()) && a.BookingID != "" && want[a.ResourceID] {
				conflicts = append(conflicts, Conflict{a.BookingID, a.ResourceID, a.Start, a.End})
			}
		}
		if len(conflicts) > 0 {
			rollback()
			sort.Slice(conflicts, func(i, j int) bool { return conflicts[i].Start.Before(conflicts[j].Start) })
			return store.Block{}, conflicts, ErrBlockOverlap
		}
	}
	return bl, conflicts, nil
}

// RemoveBlock deletes a block and frees its resources.
func (s *Service) RemoveBlock(ctx context.Context, venueID, blockID string) error {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	defer unlock()
	bl, err := s.Store.GetBlock(ctx, blockID)
	if err != nil {
		return err
	}
	if bl.VenueID != venueID {
		return store.ErrNotFound
	}
	if err := s.Store.DeleteBlockAllocations(ctx, blockID); err != nil {
		return err
	}
	return s.Store.DeleteBlock(ctx, blockID)
}

// Day is everything the admin timeline needs for one date.
type Day struct {
	Date        string             `json:"date"`
	Venue       engine.Venue       `json:"venue"`
	Bookings    []store.Booking    `json:"bookings"`
	Blocks      []store.Block      `json:"blocks"`
	Allocations []store.Allocation `json:"allocations"`
	// Over lists when the day's bookings go over the venue's MaxGuestsAtOnce.
	// A warning only; bookings are never refused for it. Counts the day's
	// bookings that are not cancelled, including requests not yet accepted.
	Over []Crowd `json:"over,omitempty"`
}

// DayView loads a day for the admin timeline. Expired holds are left out.
func (s *Service) DayView(ctx context.Context, venueID, date string) (Day, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return Day{}, err
	}
	from, to, err := dayRange(e, date)
	if err != nil {
		return Day{}, err
	}
	d := Day{Date: date, Venue: e.Venue()}
	as, err := s.Store.Allocations(ctx, venueID, from, to)
	if err != nil {
		return d, err
	}
	now := s.Now()
	for _, a := range as {
		if a.Active(now) {
			d.Allocations = append(d.Allocations, a)
		}
	}
	bs, err := s.Store.Bookings(ctx, venueID, from, to)
	if err != nil {
		return d, err
	}
	for _, b := range bs {
		if b.Status == store.Cancelled || b.Date != date {
			continue
		}
		if b.Status == store.PendingPayment && b.HoldExpires != nil && !b.HoldExpires.After(now) {
			continue
		}
		b.ManageToken = ""
		d.Bookings = append(d.Bookings, b)
	}
	d.Over = Crowded(d.Bookings, d.Venue.MaxGuestsAtOnce)
	d.Blocks, err = s.Store.Blocks(ctx, venueID, from, to)
	return d, err
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
