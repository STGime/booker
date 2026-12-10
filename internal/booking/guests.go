package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// A guest is not a stored record: it is everyone's bookings grouped by
// email (or, without one, phone number). Only staff notes are stored. This
// keeps one source of truth and makes GDPR deletion simple.

// How far back and ahead the guest list looks.
const (
	guestHistory = 3 * 365 * 24 * time.Hour // the list; details read everything
	guestFuture  = 2 * 365 * 24 * time.Hour
	// MaxGuestNote limits staff notes.
	MaxGuestNote = 2000
)

// ErrFutureBookings: a guest's data can't be deleted while they still have
// upcoming bookings (cancel those first).
var ErrFutureBookings = errors.New("the guest has upcoming bookings")

// GuestKey identifies a guest within a venue: a hash of the normalised
// email, else of the phone number in international form, else of the
// booking itself (walk-ins without contact details stay single bookings).
// cc is the venue's country calling code, used for national numbers
// ("030 …" in Berlin = "+49 30 …"). Hashes keep contact data out of URLs.
func GuestKey(b store.Booking, cc string) string {
	id := ""
	if e := strings.ToLower(strings.TrimSpace(b.Email)); e != "" {
		id = "e:" + e
	} else if p := intlPhone(b.Phone, cc); p != "" {
		id = "p:" + p
	} else {
		id = "b:" + b.ID
	}
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:12])
}

// intlPhone: "+49 30 1234567", "0049 30 1234567" and (with cc 49)
// "030 1234567" all give "4930 1234567" without spaces. A national number
// without a known country stays as typed (with its leading 0) so it never
// merges with a foreign number. Too short numbers give "".
func intlPhone(s, cc string) string {
	t := strings.ReplaceAll(strings.TrimSpace(s), "(0)", "") // "+49 (0)30 …"
	plus := strings.HasPrefix(t, "+")
	d := digitsOnly(t)
	if len(d) < 6 {
		return ""
	}
	switch {
	case plus:
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case cc == "36" && strings.HasPrefix(d, "06"): // Hungary's national prefix
		d = cc + d[2:]
	case strings.HasPrefix(d, "0") && cc != "":
		if cc == "39" { // Italy keeps the 0 after the country code
			d = cc + d
		} else {
			d = cc + strings.TrimLeft(d, "0")
		}
	default:
		// no country code and no national prefix: a local number, or a
		// national one without a known country: keep it apart
		return "local:" + d
	}
	// "+49 030 …": a national 0 written after the country code
	for c, n := range countryCodes {
		_ = c
		if n != "39" && strings.HasPrefix(d, n+"0") {
			d = n + strings.TrimLeft(d[len(n):], "0")
			break
		}
	}
	return d
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// countryCodes by venue time zone (the venue's country).
var countryCodes = map[string]string{
	"Europe/Berlin": "49", "Europe/Vienna": "43", "Europe/Zurich": "41", "Europe/Amsterdam": "31", "Europe/Brussels": "32",
	"Europe/Luxembourg": "352", "Europe/Paris": "33", "Europe/Madrid": "34", "Europe/Rome": "39", "Europe/Lisbon": "351",
	"Europe/Copenhagen": "45", "Europe/Stockholm": "46", "Europe/Oslo": "47", "Europe/Helsinki": "358", "Europe/Warsaw": "48",
	"Europe/Prague": "420", "Europe/Budapest": "36", "Europe/Dublin": "353", "Europe/London": "44", "Europe/Athens": "30",
	"Europe/Tallinn": "372", "Europe/Riga": "371", "Europe/Vilnius": "370", "Europe/Bratislava": "421", "Europe/Ljubljana": "386",
	"Europe/Zagreb": "385", "Europe/Bucharest": "40", "Europe/Sofia": "359",
}

// CountryCode is the calling code for a venue time zone ("" if unknown).
func CountryCode(tz string) string { return countryCodes[tz] }

func (s *Service) guestKeyFor(ctx context.Context, b store.Booking) string {
	cc := ""
	if e, err := s.Engine(ctx, b.VenueID); err == nil {
		cc = CountryCode(e.Venue().TimeZone)
	}
	return s.resolveGuest(ctx, b.VenueID, GuestKey(b, cc))
}

// Guest is a summary of one guest's bookings at a venue.
type Guest struct {
	Key       string     `json:"key"`
	Name      string     `json:"name"`
	Email     string     `json:"email,omitempty"`
	Phone     string     `json:"phone,omitempty"`
	Visits    int        `json:"visits"`    // past bookings that took place
	Upcoming  int        `json:"upcoming"`  // future active bookings
	Cancelled int        `json:"cancelled"` // cancelled bookings
	NoShows   int        `json:"noShows"`   // confirmed bookings nobody came to
	Spent     int64      `json:"spent"`     // price of past visits (cents)
	LastVisit *time.Time `json:"lastVisit,omitempty"`
	NextVisit *time.Time `json:"nextVisit,omitempty"`
	Note      string     `json:"note,omitempty"`
	Company   string     `json:"company,omitempty"`
	Tags      []string   `json:"tags,omitempty"`
	// Profile: the details staff keep (salutation, address …); nil if none.
	Profile *store.GuestProfile `json:"profile,omitempty"`
}

// withNote adds what staff keep about the guest to the summary from
// bookings: the note, and the record's name, contact and company.
func (g *Guest) withNote(n store.GuestNote) {
	g.Note = n.Note
	if n.Profile.Empty() {
		return
	}
	p := *n.Profile
	g.Profile, g.Company, g.Tags = &p, p.Company, p.Tags
	if p.Name != "" {
		g.Name = p.Name
	}
	if g.Email == "" {
		g.Email = p.Email
	}
	if g.Phone == "" {
		g.Phone = p.Phone
	}
}

// recentBookings: the bookings the guest list is built from (the last
// guestHistory and next guestFuture), cached briefly per venue so a search
// that runs while staff type doesn't reread them each time. Details,
// export and deletion never use this: they read all of a guest's bookings
// by guest key.
func (s *Service) recentBookings(ctx context.Context, venueID string) ([]store.Booking, error) {
	if c, ok := s.guestCache.Load(venueID); ok {
		if e := c.(guestCacheEntry); s.Now().Sub(e.at) < guestCacheTTL && s.Now().Sub(e.at) >= 0 {
			return e.bookings, nil
		}
	}
	now := s.Now()
	bs, err := s.Store.Bookings(ctx, venueID, now.Add(-guestHistory), now.Add(guestFuture))
	if err != nil {
		return nil, err
	}
	s.guestCache.Store(venueID, guestCacheEntry{at: now, bookings: bs})
	return bs, nil
}

// Short, because other instances' writes don't clear it.
const guestCacheTTL = 15 * time.Second

type guestCacheEntry struct {
	at       time.Time
	bookings []store.Booking
}

// guestsChanged drops the cached guest list after a write on this instance.
func (s *Service) guestsChanged(venueID string) {
	s.guestCache.Delete(venueID)
	s.notesCache.Delete(venueID)
}

type notesCacheEntry struct {
	at     time.Time
	notes  map[string]store.GuestNote
	merged map[string]string
}

// listNotes: guestNotes for the guest list, cached briefly like its
// bookings (details always read fresh).
func (s *Service) listNotes(ctx context.Context, venueID string) (map[string]store.GuestNote, map[string]string, error) {
	if c, ok := s.notesCache.Load(venueID); ok {
		if e := c.(notesCacheEntry); s.Now().Sub(e.at) < guestCacheTTL && s.Now().Sub(e.at) >= 0 {
			return e.notes, e.merged, nil
		}
	}
	notes, merged, err := s.guestNotes(ctx, venueID)
	if err == nil {
		s.notesCache.Store(venueID, notesCacheEntry{at: s.Now(), notes: notes, merged: merged})
	}
	return notes, merged, err
}

// active: confirmed, requested, or pending payment with a live hold.
func active(b store.Booking, now time.Time) bool {
	switch b.Status {
	case store.Cancelled:
		return false
	case store.PendingPayment:
		return b.HoldExpires == nil || b.HoldExpires.After(now)
	}
	return true
}

func summarize(key string, bs []store.Booking, now time.Time) Guest {
	g := Guest{Key: key}
	sort.Slice(bs, func(i, j int) bool { return bs[i].Start.Before(bs[j].Start) })
	for _, b := range bs {
		// the latest contact details win
		if b.Name != "" {
			g.Name = b.Name
		}
		if b.Email != "" {
			g.Email = b.Email
		}
		if b.Phone != "" {
			g.Phone = b.Phone
		}
		switch {
		case b.Status == store.Cancelled:
			g.Cancelled++
		case b.Stage == store.StageNoShow:
			g.NoShows++
		case !active(b, now):
		case b.Start.Before(now):
			g.Visits++
			g.Spent += b.Price
			t := b.Start
			g.LastVisit = &t
		default:
			g.Upcoming++
			if g.NextVisit == nil {
				t := b.Start
				g.NextVisit = &t
			}
		}
	}
	return g
}

func (s *Service) groupByGuest(ctx context.Context, bs []store.Booking, merged map[string]string) map[string][]store.Booking {
	out := map[string][]store.Booking{}
	for _, b := range bs {
		k := b.GuestKey
		if k == "" {
			k = s.guestKeyFor(ctx, b) // written before guest keys existed
		}
		out[follow(merged, k)] = append(out[follow(merged, k)], b)
	}
	return out
}

// Guests lists a venue's guests, most recently seen first, optionally
// filtered by a search over name, email and phone.
// tag: only guests with this tag (any case); "" for all.
func (s *Service) Guests(ctx context.Context, venueID, q string, limit int, tag ...string) ([]Guest, error) {
	want := ""
	if len(tag) > 0 {
		want = strings.ToLower(strings.TrimSpace(tag[0]))
	}
	hasTag := func(g Guest) bool {
		if want == "" {
			return true
		}
		for _, t := range g.Tags {
			if strings.ToLower(t) == want {
				return true
			}
		}
		return false
	}
	bs, err := s.recentBookings(ctx, venueID)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	q = strings.ToLower(strings.TrimSpace(q))
	cc := ""
	if e, err := s.Engine(ctx, venueID); err == nil {
		cc = CountryCode(e.Venue().TimeZone)
	}
	qp := intlPhone(q, cc) // a phone number in any form
	qd := strings.TrimLeft(digitsOnly(q), "0")
	notes, merged, err := s.listNotes(ctx, venueID)
	if err != nil {
		return nil, err
	}
	groups := s.groupByGuest(ctx, bs, merged)
	for k, n := range notes { // guests created by hand, without bookings yet
		if _, ok := groups[k]; !ok && n.Profile != nil && n.Profile.Manual {
			groups[k] = nil
		}
	}
	match := func(g Guest) bool {
		phone := func(p string) bool {
			return p != "" && (qp != "" && intlPhone(p, cc) == qp || len(qd) >= 3 && strings.Contains(digitsOnly(p), qd))
		}
		if q == "" || strings.Contains(strings.ToLower(g.Name), q) || strings.Contains(strings.ToLower(g.Email), q) ||
			strings.Contains(strings.ToLower(g.Company), q) || phone(g.Phone) {
			return true
		}
		for _, t := range g.Tags { // a search word can be a tag
			if strings.ToLower(t) == q {
				return true
			}
		}
		return g.Profile != nil && phone(g.Profile.Phone2)
	}
	var out []Guest
	for k, list := range groups {
		g := summarize(k, list, now)
		if n, ok := notes[k]; ok {
			g.withNote(n)
		}
		if !match(g) || !hasTag(g) {
			continue
		}
		out = append(out, g)
	}
	seen := func(g Guest) time.Time {
		if g.NextVisit != nil {
			return *g.NextVisit
		}
		if g.LastVisit != nil {
			return *g.LastVisit
		}
		return time.Time{}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := seen(out[i]), seen(out[j])
		if !a.Equal(b) {
			return a.After(b)
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Key < out[j].Key
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// guestKeyOK: keys are 24 hex characters.
func guestKeyOK(k string) bool {
	if len(k) != 24 {
		return false
	}
	_, err := hex.DecodeString(k)
	return err == nil
}

// GuestDetail returns a guest's summary, note and all their bookings, of any
// date (newest first). ErrNotFound if there is neither a booking nor a note.
func (s *Service) GuestDetail(ctx context.Context, venueID, key string) (Guest, []store.Booking, error) {
	if !guestKeyOK(key) {
		return Guest{}, nil, store.ErrNotFound
	}
	if err := s.ensureGuestKeys(ctx, venueID, false); err != nil && !errors.Is(err, ErrBusy) {
		return Guest{}, nil, err // busy: a restore runs, the next view backfills
	}
	// the bookings and the venue's notes (this guest's, and which guests
	// were merged into it) at the same time: each is a round trip
	var (
		list       []store.Booking
		notes      map[string]store.GuestNote
		merged     map[string]string
		errB, errN error
		wg         sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		list, errB = s.Store.GuestBookings(ctx, venueID, key)
	}()
	notes, merged, errN = s.guestNotes(ctx, venueID)
	wg.Wait()
	if errB != nil {
		return Guest{}, nil, errB
	}
	if errN != nil {
		return Guest{}, nil, errN
	}
	if merged[key] != "" {
		return Guest{}, nil, store.ErrNotFound // merged into another guest
	}
	// bookings of guests merged into this one that still carry their old
	// key (written by an instance that hadn't seen the merge yet)
	var from []string
	for f, to := range merged {
		if to != "" && follow(merged, f) == key {
			from = append(from, f)
		}
	}
	more := make([][]store.Booking, len(from))
	errs := make([]error, len(from))
	for i, f := range from {
		wg.Add(1)
		go func() {
			defer wg.Done()
			more[i], errs[i] = s.Store.GuestBookings(ctx, venueID, f)
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return Guest{}, nil, err
	}
	for _, m := range more {
		list = append(list, m...)
	}
	n, hasNote := notes[key]
	g := summarize(key, append([]store.Booking(nil), list...), s.Now())
	switch {
	case hasNote:
		g.withNote(n)
	case len(list) == 0:
		return Guest{}, nil, store.ErrNotFound
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Start.After(list[j].Start) })
	for i := range list {
		list[i].ManageToken = "" // the guest's secret, not for staff screens
	}
	return g, list, nil
}

// SetGuestNote stores (or with an empty note removes) the staff note.
func (s *Service) SetGuestNote(ctx context.Context, venueID, key, note string) error {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return err
	}
	defer endWrite()
	unlock := s.lock(venueID) // the guest's own consent changes may run meanwhile
	defer unlock()
	note = strings.TrimSpace(note)
	if !guestKeyOK(key) {
		return store.ErrNotFound
	}
	cur, err := s.Store.GetGuestNote(ctx, venueID, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if cur.MergedInto != "" {
		return store.ErrNotFound
	}
	if note == "" && cur.Profile.Empty() {
		return s.Store.DeleteGuestNote(ctx, venueID, key) // also when no bookings are left
	}
	if _, _, err := s.GuestDetail(ctx, venueID, key); err != nil {
		return err
	}
	if len([]rune(note)) > MaxGuestNote {
		return fmt.Errorf("%w: note longer than %d characters", ErrInvalid, MaxGuestNote)
	}
	cur.VenueID, cur.Key, cur.Note, cur.UpdatedAt = venueID, key, note, s.Now()
	if cur.Profile != nil {
		cur.Profile.Newsletter = s.latestConsent(ctx, venueID, key, cur.Profile.Newsletter)
	}
	defer s.guestsChanged(venueID)
	return s.Store.PutGuestNote(ctx, cur)
}

// GuestExport is everything stored about a guest (GDPR art. 15/20).
type GuestExport struct {
	Venue    string          `json:"venue"`
	Exported time.Time       `json:"exported"`
	Guest    Guest           `json:"guest"`
	Bookings []store.Booking `json:"bookings"`
	// Attachments: the files kept with their bookings (download them in the
	// admin; listed here so the export is complete)
	Attachments []store.Attachment `json:"attachments"`
}

func (s *Service) ExportGuest(ctx context.Context, venueID, key string) (GuestExport, error) {
	g, bs, err := s.GuestDetail(ctx, venueID, key)
	if err != nil {
		return GuestExport{}, err
	}
	atts := []store.Attachment{}
	for _, b := range bs {
		as, err := s.Store.Attachments(ctx, venueID, b.ID)
		if err != nil {
			return GuestExport{}, err
		}
		atts = append(atts, as...)
	}
	return GuestExport{Venue: venueID, Exported: s.Now(), Guest: g, Bookings: bs, Attachments: atts}, nil
}

// ForgetGuest erases a guest's personal data (GDPR art. 17) for this email
// or phone number: the staff note is deleted, and name, email, phone, notes
// and the manage link are removed from all their bookings (of any date).
// The bookings stay, anonymous, for the venue's figures. Refused while any
// of their bookings has not ended yet, whatever its state (a cancelled one
// could be restored, a lapsed hold could still be paid). Safe to repeat
// after a failure.
func (s *Service) ForgetGuest(ctx context.Context, venueID, key string) (int, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return 0, err
	}
	defer endWrite()
	if !guestKeyOK(key) {
		return 0, store.ErrNotFound
	}
	// always look for bookings without a key (e.g. written by an older
	// version during a deploy): deletion must be complete
	if err := s.ensureGuestKeys(ctx, venueID, true); err != nil {
		return 0, err
	}
	return s.forgetGuest(ctx, venueID, key)
}

// forgetGuest deletes a guest's personal data. Unless again (re-applying
// a recorded deletion after a restore), it refuses guests with bookings
// still to come and records the deletion first, so it is never lost.
func (s *Service) forgetGuest(ctx context.Context, venueID, key string) (int, error) {
	// the guest and everyone merged into them: their bookings may still
	// carry the old key, and their pointer rows link email and phone
	keys := []string{key}
	if _, merged, err := s.guestNotes(ctx, venueID); err != nil {
		return 0, err
	} else {
		for k := range merged {
			if k != key && follow(merged, k) == key {
				keys = append(keys, k)
			}
		}
	}
	var bs []store.Booking
	for _, k := range keys {
		more, err := s.Store.GuestBookings(ctx, venueID, k)
		if err != nil {
			return 0, err
		}
		bs = append(bs, more...)
	}
	now := s.Now()
	for _, b := range bs {
		if b.End.After(now) {
			return 0, ErrFutureBookings
		}
	}
	// recorded first, so it is never lost; a repeated deletion moves the
	// time forward (it covers everything up to now)
	// (for every key, so a restored backup from before a merge is erased too)
	for _, k := range keys {
		if err := s.Store.PutErasure(ctx, store.Erasure{VenueID: venueID, Key: k, CreatedAt: now.UTC()}); err != nil {
			return 0, err
		}
	}
	for _, k := range keys {
		if err := s.Store.DeleteGuestNote(ctx, venueID, k); err != nil {
			return 0, err
		}
	}
	for _, b := range bs {
		if err := s.anonymize(ctx, b); err != nil {
			return 0, err
		}
	}
	s.guestsChanged(venueID)
	return len(bs), nil
}

// anonymize removes a booking's personal data and files.
func (s *Service) anonymize(ctx context.Context, b store.Booking) error {
	if err := s.deleteAllAttachments(ctx, b); err != nil { // files about the guest
		return err
	}
	b.Name, b.Email, b.Phone, b.Notes, b.ManageToken, b.Fields = "", "", "", "", "", nil
	b.GuestKey = GuestKey(b, "") // a key of its own: no longer this guest
	return s.Store.UpdateBooking(ctx, b, "name", "email", "phone", "notes", "manage_token", "guest_key", "fields")
}

// reapplyErasures deletes again the personal data a restore brought back:
// for every recorded deletion, the guest's bookings and note from before
// it. A guest who came back afterwards keeps what is newer. The caller
// holds the venue quiet (no lease needed).
func (s *Service) reapplyErasures(ctx context.Context, venueID string) (int, error) {
	es, err := s.Store.Erasures(ctx, venueID)
	if err != nil || len(es) == 0 {
		return 0, err
	}
	if _, err := s.backfillGuestKeys(ctx, venueID); err != nil {
		return 0, err
	}
	until := make(map[string]time.Time, len(es))
	for _, e := range es {
		until[e.Key] = e.CreatedAt
	}
	bs, err := s.Store.Bookings(ctx, venueID, store.AllFrom, store.AllTo)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range bs {
		if t, ok := until[b.GuestKey]; ok && !b.CreatedAt.After(t) {
			if err := s.anonymize(ctx, b); err != nil {
				return n, err
			}
			n++
		}
	}
	notes, err := s.Store.GuestNotes(ctx, venueID)
	if err != nil {
		return n, err
	}
	for _, x := range notes {
		if t, ok := until[x.Key]; ok && !x.UpdatedAt.After(t) {
			if err := s.Store.DeleteGuestNote(ctx, venueID, x.Key); err != nil {
				return n, err
			}
		}
	}
	s.guestsChanged(venueID)
	return n, nil
}

// Restore brings a cancelled booking back if its time is still free and in
// the future (staff undo). It is confirmed again; a refund that was due is
// cleared.
func (s *Service) Restore(ctx context.Context, bookingID string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	from, to, err := dayRange(e, b.Date)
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
	if b.Status != store.Cancelled || !b.Start.After(now) {
		return b, ErrWrongState
	}
	if b.Name == "" && b.Email == "" && b.Phone == "" {
		return b, fmt.Errorf("%w: the guest's data was deleted", ErrWrongState)
	}
	offer, _ := e.Offer(b.OfferID)
	if b.Deposit > 0 && b.PaymentID == "" {
		// the deposit was never paid: book again instead (with a new hold)
		return b, fmt.Errorf("%w: the deposit was not paid", ErrWrongState)
	}
	q := engine.Query{OfferID: b.OfferID, Guests: b.Guests, Date: b.Date, Duration: b.Duration, Channel: engine.Staff, Now: now}
	occ, err := s.occupancy(ctx, b.VenueID, from, to, "")
	if err != nil {
		return b, err
	}
	opt, err := e.Check(q, b.Start, occ)
	if err != nil {
		return b, err
	}
	if err := s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, nil, from, to); err != nil {
		_ = s.Store.DeleteBookingAllocations(context.WithoutCancel(ctx), b.ID) // no stray rows
		return b, err
	}
	// Refunds aren't paid out yet (no payment provider), so a due refund is
	// simply cleared. Once refunds are paid, a refunded booking must not be
	// restored as paid.
	b.Status, b.HoldExpires, b.RefundDue, b.Stage = store.Confirmed, nil, 0, ""
	if offer.RequestOnly && b.Channel != engine.Staff {
		b.Status = store.Requested
	}
	if err := s.Store.UpdateBooking(context.WithoutCancel(ctx), b, store.StatusFields...); err != nil {
		_ = s.Store.DeleteBookingAllocations(context.WithoutCancel(ctx), b.ID)
		return b, err
	}
	s.guestsChanged(b.VenueID)
	return b, nil
}

// ensureGuestKeys backfills keys once per venue and instance (always when
// force is set).
func (s *Service) ensureGuestKeys(ctx context.Context, venueID string, force bool) error {
	if _, done := s.keysBackfilled.Load(venueID); done && !force {
		return nil
	}
	if _, err := s.BackfillGuestKeys(ctx, venueID); err != nil {
		return err
	}
	s.keysBackfilled.Store(venueID, true)
	return nil
}

// BackfillGuestKeys sets the guest key on bookings written before keys
// existed (run at startup; does nothing once all have one).
func (s *Service) BackfillGuestKeys(ctx context.Context, venueID string) (int, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return 0, err
	}
	defer endWrite()
	return s.backfillGuestKeys(ctx, venueID)
}

func (s *Service) backfillGuestKeys(ctx context.Context, venueID string) (int, error) {
	bs, err := s.Store.Bookings(ctx, venueID, time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range bs {
		if b.GuestKey != "" {
			continue
		}
		b.GuestKey = s.guestKeyFor(ctx, b)
		if err := s.Store.UpdateBooking(ctx, b, "guest_key"); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
