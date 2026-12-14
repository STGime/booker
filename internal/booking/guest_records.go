package booking

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Guest records: staff can keep a guest's salutation, company, address and
// a second phone, create guests by hand (a club before its first booking)
// and merge two guests that are one person (booked once with the email,
// once with the phone). A merge moves the bookings and leaves a pointer, so
// later bookings with the old email or phone land with the merged guest.

// MaxProfileField: characters per field of a guest record.
const MaxProfileField = 200

// ErrGuestExists: a guest with this email or phone number already exists.
var ErrGuestExists = errors.New("a guest with this email or phone number exists")

// GuestExistsError names the existing guest.
type GuestExistsError struct{ Key string }

func (e GuestExistsError) Error() string { return ErrGuestExists.Error() }
func (e GuestExistsError) Unwrap() error { return ErrGuestExists }

var salutations = map[string]bool{"": true, "mr": true, "ms": true, "mx": true}

func cleanProfile(p store.GuestProfile) (store.GuestProfile, error) {
	for _, f := range []*string{&p.Salutation, &p.Name, &p.Company, &p.Street, &p.Zip, &p.City, &p.Country, &p.Email, &p.Phone, &p.Phone2} {
		*f = engine.CleanLine(*f)
		if utf8.RuneCountInString(*f) > MaxProfileField || strings.ContainsAny(*f, "\r\n") {
			return p, fmt.Errorf("%w: guest fields are one line of at most %d characters", ErrInvalid, MaxProfileField)
		}
	}
	tags, err := cleanTags(p.Tags)
	if err != nil {
		return p, err
	}
	p.Tags = tags
	p.Newsletter = nil // only the guest gives or confirms consent
	if !salutations[p.Salutation] {
		return p, fmt.Errorf("%w: unknown salutation", ErrInvalid)
	}
	if p.Email != "" && !engine.ValidEmail(p.Email) {
		return p, fmt.Errorf("%w: invalid email", ErrInvalid)
	}
	return p, nil
}

// guestNotes: the venue's guest records by key, and which keys were merged
// into which.
func (s *Service) guestNotes(ctx context.Context, venueID string) (map[string]store.GuestNote, map[string]string, error) {
	ns, err := s.Store.GuestNotes(ctx, venueID)
	if err != nil {
		return nil, nil, err
	}
	notes, merged := map[string]store.GuestNote{}, map[string]string{}
	for _, n := range ns {
		if n.MergedInto != "" {
			merged[n.Key] = n.MergedInto
			continue
		}
		notes[n.Key] = n
	}
	return notes, merged, nil
}

// follow a key through merges (a few hops at most; a loop stops).
func follow(merged map[string]string, k string) string {
	for i := 0; i < 8; i++ {
		next, ok := merged[k]
		if !ok || next == "" {
			return k
		}
		k = next
	}
	return k
}

// resolveGuest: the guest a key belongs to now (after merges).
func (s *Service) resolveGuest(ctx context.Context, venueID, key string) string {
	for i := 0; i < 8; i++ {
		n, err := s.Store.GetGuestNote(ctx, venueID, key)
		if err != nil || n.MergedInto == "" {
			return key
		}
		key = n.MergedInto
	}
	return key
}

// CreateGuest adds a guest by hand. With an email or phone number the guest
// gets the key their bookings will have, so they join up; GuestExistsError
// if that guest is already known.
func (s *Service) CreateGuest(ctx context.Context, venueID string, p store.GuestProfile, note string) (Guest, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID) // two creates of the same contact
	defer unlock()
	if p, err = cleanProfile(p); err != nil {
		return Guest{}, err
	}
	if p.Fields, err = s.guestFields(ctx, venueID, p.Fields); err != nil {
		return Guest{}, err
	}
	note = engine.CleanText(note)
	if p.Name == "" && p.Company == "" {
		return Guest{}, fmt.Errorf("%w: a guest needs a name or a company", ErrInvalid)
	}
	if utf8.RuneCountInString(note) > MaxGuestNote {
		return Guest{}, fmt.Errorf("%w: note longer than %d characters", ErrInvalid, MaxGuestNote)
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	p.Manual = true
	key := GuestKey(store.Booking{ID: "m-" + newID(), Email: p.Email, Phone: p.Phone}, CountryCode(e.Venue().TimeZone))
	if p.Email != "" || p.Phone != "" {
		key = s.resolveGuest(ctx, venueID, key)
		if _, _, err := s.GuestDetail(ctx, venueID, key); err == nil {
			return Guest{}, GuestExistsError{Key: key}
		} else if !errors.Is(err, store.ErrNotFound) {
			return Guest{}, err
		}
	}
	if err := s.Store.PutGuestNote(ctx, store.GuestNote{VenueID: venueID, Key: key, Note: note, Profile: &p, UpdatedAt: s.Now()}); err != nil {
		return Guest{}, err
	}
	s.guestsChanged(venueID)
	g, _, err := s.GuestDetail(ctx, venueID, key)
	return g, err
}

// SetGuestProfile stores a guest's record (an empty one removes it); the
// note stays as it is.
func (s *Service) SetGuestProfile(ctx context.Context, venueID, key string, p store.GuestProfile) (Guest, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID) // the guest's own consent changes may run meanwhile
	defer unlock()
	keepTags := p.Tags == nil // tags not given: the guest keeps theirs
	keepFields := p.Fields == nil
	if p, err = cleanProfile(p); err != nil {
		return Guest{}, err
	}
	if p.Fields, err = s.guestFields(ctx, venueID, p.Fields); err != nil {
		return Guest{}, err
	}
	cur, _, err := s.GuestDetail(ctx, venueID, key)
	if err != nil {
		return Guest{}, err
	}
	if p.Phone != "" && !engine.ValidPhone(p.Phone) {
		return Guest{}, fmt.Errorf("%w: that doesn't look like a phone number", ErrInvalid)
	}
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Guest{}, err
	}
	p.Manual = n.Profile != nil && n.Profile.Manual
	if n.Profile != nil && keepTags {
		p.Tags = n.Profile.Tags // tags are set on their own (SetGuestTags)
	}
	if n.Profile != nil && keepFields {
		p.Fields = n.Profile.Fields // fields not given: kept
	}
	if n.Profile != nil {
		p.Newsletter = n.Profile.Newsletter // changed by the guest (or withdrawn on its own)
	}
	old := n.Profile
	// a guest from bookings: a corrected phone number is corrected on
	// their bookings (where it is shown and exported); the guest key stays
	if !p.Manual && p.Phone != "" && p.Phone != cur.Phone {
		if err := s.correctPhone(ctx, venueID, key, p.Phone); err != nil {
			return Guest{}, err
		}
	}
	// … and so are the name and the email address (the form shows the
	// current ones): the bookings carry them (confirmations, reminders and
	// the booking go to the new address). A new address is a new guest key:
	// the guest moves there, or, if a guest has it already, guest_exists
	// (merge them instead).
	if !p.Manual {
		hadName := old != nil && old.Name != ""
		newName := p.Name != "" && p.Name != cur.Name
		if !newName && !hadName {
			p.Name = "" // the bookings' name, unchanged
		}
		newEmail := p.Email != "" && !strings.EqualFold(p.Email, cur.Email)
		if !newEmail && (old == nil || old.Email == "") {
			p.Email = ""
		}
		if newName || newEmail {
			g, moved, err := s.correctNameEmail(ctx, venueID, key, &n, &p, newName, newEmail)
			if err != nil || moved {
				return g, err
			}
		}
	}
	n.VenueID, n.Key, n.Profile, n.UpdatedAt = venueID, key, &p, s.Now()
	if p.Manual && p.Name == "" && p.Company == "" {
		return Guest{}, fmt.Errorf("%w: a guest needs a name or a company", ErrInvalid)
	}
	// a guest created by hand is found by their email or phone: a new one
	// moves the guest to the key their bookings will have
	if p.Manual && (p.Email != old.Email || p.Phone != old.Phone) && (p.Email != "" || p.Phone != "") {
		e, err := s.Engine(ctx, venueID)
		if err != nil {
			return Guest{}, err
		}
		nk := s.resolveGuest(ctx, venueID, GuestKey(store.Booking{Email: p.Email, Phone: p.Phone}, CountryCode(e.Venue().TimeZone)))
		if nk != key {
			if _, _, err := s.GuestDetail(ctx, venueID, nk); err == nil {
				return Guest{}, GuestExistsError{Key: nk}
			} else if !errors.Is(err, store.ErrNotFound) {
				return Guest{}, err
			}
			n.Key = nk
			if err := s.Store.PutGuestNote(ctx, n); err != nil {
				return Guest{}, err
			}
			// the old key points to the new one (its bookings follow)
			if err := s.Store.PutGuestNote(ctx, store.GuestNote{VenueID: venueID, Key: key, MergedInto: nk, UpdatedAt: s.Now()}); err != nil {
				return Guest{}, err
			}
			bs, err := s.Store.GuestBookings(ctx, venueID, key)
			if err != nil {
				return Guest{}, err
			}
			for _, b := range bs {
				b.GuestKey = nk
				if err := s.Store.UpdateBooking(ctx, b, "guest_key"); err != nil {
					return Guest{}, err
				}
			}
			s.guestsChanged(venueID)
			g, _, err := s.GuestDetail(ctx, venueID, nk)
			return g, err
		}
	}
	if n.Profile.Empty() {
		n.Profile = nil
	}
	if n.Profile != nil {
		n.Profile.Newsletter = s.latestConsent(ctx, venueID, key, n.Profile.Newsletter)
	}
	if n.Profile == nil && n.Note == "" {
		err = s.Store.DeleteGuestNote(ctx, venueID, key)
	} else {
		err = s.Store.PutGuestNote(ctx, n)
	}
	if err != nil {
		return Guest{}, err
	}
	s.guestsChanged(venueID)
	g, _, err := s.GuestDetail(ctx, venueID, key)
	return g, err
}

// correctNameEmail writes a guest's corrected name and email address on
// their bookings (n, p: the guest's record as it will be saved). With a new
// address the guest's key changes: the record and the bookings move to the
// new key and the old one points there (moved: done, g is the guest there).
func (s *Service) correctNameEmail(ctx context.Context, venueID, key string, n *store.GuestNote, p *store.GuestProfile, newName, newEmail bool) (Guest, bool, error) {
	nk := key
	if newEmail {
		e, err := s.Engine(ctx, venueID)
		if err != nil {
			return Guest{}, false, err
		}
		nk = s.resolveGuest(ctx, venueID, GuestKey(store.Booking{Email: p.Email}, CountryCode(e.Venue().TimeZone)))
		if nk != key {
			if _, _, err := s.GuestDetail(ctx, venueID, nk); err == nil {
				return Guest{}, false, GuestExistsError{Key: nk}
			} else if !errors.Is(err, store.ErrNotFound) {
				return Guest{}, false, err
			}
		}
	}
	bs, err := s.Store.GuestBookings(ctx, venueID, key)
	if err != nil {
		return Guest{}, false, err
	}
	for _, b := range bs {
		if b.Name == "" && b.Email == "" && b.Phone == "" { // anonymised
			continue
		}
		var fields []string
		if newName && b.Name != p.Name {
			b.Name, fields = p.Name, append(fields, "name")
		}
		if newEmail && b.Email != p.Email {
			b.Email, fields = p.Email, append(fields, "email")
		}
		if b.GuestKey != nk {
			b.GuestKey, fields = nk, append(fields, "guest_key")
		}
		if len(fields) > 0 {
			if err := s.Store.UpdateBooking(ctx, b, fields...); err != nil {
				return Guest{}, false, err
			}
		}
	}
	// the bookings carry them now: no override on the record
	if newName {
		p.Name = ""
	}
	if newEmail {
		p.Email = ""
	}
	if nk == key {
		return Guest{}, false, nil
	}
	n.Key, n.Profile, n.UpdatedAt = nk, p, s.Now()
	if n.Profile.Empty() {
		n.Profile = nil
	}
	if n.Profile != nil || n.Note != "" {
		if err := s.Store.PutGuestNote(ctx, *n); err != nil {
			return Guest{}, false, err
		}
	}
	if err := s.Store.PutGuestNote(ctx, store.GuestNote{VenueID: venueID, Key: key, MergedInto: nk, UpdatedAt: s.Now()}); err != nil {
		return Guest{}, false, err
	}
	s.guestsChanged(venueID)
	g, _, err := s.GuestDetail(ctx, venueID, nk)
	return g, true, err
}

// MergeGuests makes drop part of keep: drop's bookings move to keep, empty
// fields of keep's record are filled from drop's, the notes are joined, and
// drop points to keep from now on.
func (s *Service) MergeGuests(ctx context.Context, venueID, keep, drop string) (Guest, error) {
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID) // no booking gets a key while we move them
	defer unlock()
	if keep == drop {
		return Guest{}, fmt.Errorf("%w: a guest can't be merged with itself", ErrInvalid)
	}
	if _, _, err := s.GuestDetail(ctx, venueID, keep); err != nil {
		return Guest{}, err
	}
	dn, err := s.Store.GetGuestNote(ctx, venueID, drop)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Guest{}, err
	}
	// a merge that stopped halfway (drop already points here): repeating
	// it moves what is left
	resume := dn.MergedInto == keep
	if !resume {
		if _, _, err := s.GuestDetail(ctx, venueID, drop); err != nil {
			return Guest{}, err
		}
	}
	kn, err := s.Store.GetGuestNote(ctx, venueID, keep)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Guest{}, err
	}
	// keep's record first (with drop's details), then the pointer, then
	// the bookings: whatever step fails, repeating the merge completes it
	ptr := store.GuestNote{VenueID: venueID, Key: drop, MergedInto: keep, UpdatedAt: s.Now()}
	// keep's record: its own values win, drop's fill the gaps
	kn.VenueID, kn.Key, kn.UpdatedAt = venueID, keep, s.Now()
	if !resume && !dn.Profile.Empty() {
		p := store.GuestProfile{}
		if kn.Profile != nil {
			p = *kn.Profile
		}
		d := *dn.Profile
		for _, f := range []struct{ to, from *string }{{&p.Salutation, &d.Salutation}, {&p.Name, &d.Name}, {&p.Company, &d.Company},
			{&p.Street, &d.Street}, {&p.Zip, &d.Zip}, {&p.City, &d.City}, {&p.Country, &d.Country}, {&p.Email, &d.Email},
			{&p.Phone, &d.Phone}, {&p.Phone2, &d.Phone2}} {
			if *f.to == "" {
				*f.to = *f.from
			}
		}
		p.Manual = kn.Profile != nil && kn.Profile.Manual // keep's key decides
		p.Tags = joinTags(p.Tags, d.Tags)
		if p.Fields == nil {
			p.Fields = d.Fields
		}
		p.Newsletter = newerConsent(p.Newsletter, d.Newsletter)
		kn.Profile = &p
	}
	if !resume && dn.Note != "" && !strings.Contains(kn.Note, dn.Note) {
		kn.Note = strings.TrimSpace(kn.Note + "\n\n" + dn.Note)
		if utf8.RuneCountInString(kn.Note) > MaxGuestNote {
			kn.Note = string([]rune(kn.Note)[:MaxGuestNote])
		}
	}
	if !resume && (kn.Note != "" || !kn.Profile.Empty()) {
		if err := s.Store.PutGuestNote(ctx, kn); err != nil {
			return Guest{}, err
		}
	}
	if !resume {
		if err := s.Store.PutGuestNote(ctx, ptr); err != nil {
			return Guest{}, err
		}
	}
	bs, err := s.Store.GuestBookings(ctx, venueID, drop)
	if err != nil {
		return Guest{}, err
	}
	for _, b := range bs {
		b.GuestKey = keep
		if err := s.Store.UpdateBooking(ctx, b, "guest_key"); err != nil {
			return Guest{}, err
		}
	}
	// guests merged into drop earlier now point to keep
	ns, err := s.Store.GuestNotes(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	for _, n := range ns {
		if n.MergedInto == drop {
			n.MergedInto = keep
			if err := s.Store.PutGuestNote(ctx, n); err != nil {
				return Guest{}, err
			}
		}
	}
	s.guestsChanged(venueID)
	g, _, err := s.GuestDetail(ctx, venueID, keep)
	return g, err
}

// Tag limits: per guest, and characters per tag.
const (
	MaxGuestTags = 10
	MaxTagLen    = 30
)

// cleanTags trims tags and drops empty ones and repeats (ignoring case;
// the guest's first spelling wins), keeping their order.
func cleanTags(in []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, t := range in {
		t = engine.CleanLine(t)
		if t == "" || seen[strings.ToLower(t)] {
			continue
		}
		if utf8.RuneCountInString(t) > MaxTagLen || strings.ContainsAny(t, ",#") {
			return nil, fmt.Errorf("%w: a tag has at most %d characters and no comma or #", ErrInvalid, MaxTagLen)
		}
		seen[strings.ToLower(t)] = true
		out = append(out, t)
	}
	if len(out) > MaxGuestTags {
		return nil, fmt.Errorf("%w: at most %d tags per guest", ErrInvalid, MaxGuestTags)
	}
	return out, nil
}

// SetGuestTags sets a guest's tags; only the tags change (read and written
// inside the venue's write section, so a record edit at the same time stays).
func (s *Service) SetGuestTags(ctx context.Context, venueID, key string, tags []string) (Guest, error) {
	tags, err := cleanTags(tags)
	if err != nil {
		return Guest{}, err
	}
	endWrite, err := s.beginWrite(ctx, venueID)
	if err != nil {
		return Guest{}, err
	}
	defer endWrite()
	unlock := s.lock(venueID)
	if _, _, err := s.GuestDetail(ctx, venueID, key); err != nil {
		unlock()
		return Guest{}, err
	}
	n, err := s.Store.GetGuestNote(ctx, venueID, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		unlock()
		return Guest{}, err
	}
	p := store.GuestProfile{}
	if n.Profile != nil {
		p = *n.Profile
	}
	p.Tags = tags
	n.VenueID, n.Key, n.Profile, n.UpdatedAt = venueID, key, &p, s.Now()
	if n.Profile.Empty() {
		n.Profile = nil
	}
	if n.Profile == nil && n.Note == "" {
		err = s.Store.DeleteGuestNote(ctx, venueID, key)
	} else {
		err = s.Store.PutGuestNote(ctx, n)
	}
	unlock()
	if err != nil {
		return Guest{}, err
	}
	s.guestsChanged(venueID)
	g, _, err := s.GuestDetail(ctx, venueID, key)
	return g, err
}

// joinTags: both guests' tags for a merge, repeats dropped, at most
// MaxGuestTags (the kept guest's first).
func joinTags(keep, drop []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range append(append([]string(nil), keep...), drop...) {
		if k := strings.ToLower(t); t != "" && !seen[k] && len(out) < MaxGuestTags {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}

// TagCount: a tag and how many guests have it.
type TagCount struct {
	Tag    string `json:"tag"`
	Guests int    `json:"guests"`
}

// GuestTags lists the venue's tags, most used first (for suggestions and
// the filter), each in its most used spelling.
func (s *Service) GuestTags(ctx context.Context, venueID string) ([]TagCount, error) {
	notes, _, err := s.listNotes(ctx, venueID)
	if err != nil {
		return nil, err
	}
	// one entry per tag ignoring case, shown in its most used spelling
	count, spellings := map[string]int{}, map[string]map[string]int{}
	for _, n := range notes {
		if n.Profile == nil {
			continue
		}
		for _, t := range n.Profile.Tags {
			k := strings.ToLower(t)
			if spellings[k] == nil {
				spellings[k] = map[string]int{}
			}
			spellings[k][t]++
			count[k]++
		}
	}
	spell := map[string]string{}
	for k, sp := range spellings {
		for t, c := range sp {
			if best, ok := spell[k]; !ok || c > sp[best] || c == sp[best] && t < best {
				spell[k] = t
			}
		}
	}
	out := []TagCount{}
	for k, c := range count {
		out = append(out, TagCount{Tag: spell[k], Guests: c})
	}
	// tags the venue keeps that no guest has (yet)
	if e, err := s.Engine(ctx, venueID); err == nil {
		for _, t := range e.Venue().GuestTags {
			if _, ok := count[strings.ToLower(t)]; !ok {
				count[strings.ToLower(t)] = 0
				out = append(out, TagCount{Tag: t})
			}
		}
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Guests != out[j].Guests {
			return out[i].Guests > out[j].Guests
		}
		return strings.ToLower(out[i].Tag) < strings.ToLower(out[j].Tag)
	})
	return out, nil
}

// guestFields checks the values of the venue's guest fields.
func (s *Service) guestFields(ctx context.Context, venueID string, values map[string]string) (map[string]string, error) {
	if values == nil {
		return nil, nil
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out, err := e.Venue().CheckFields(engine.ForGuest, values, false)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return out, nil
}

// SetBookingFields sets the answers to the venue's booking fields (staff:
// every field, none required). Nil or empty values clear them.
func (s *Service) SetBookingFields(ctx context.Context, bookingID string, values map[string]string) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	defer endWrite()
	e, err := s.Engine(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	f, err := e.Venue().CheckFields(engine.ForBooking, values, false)
	if err != nil {
		return b, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	b.Fields = f
	if err := s.Store.UpdateBooking(ctx, b, "fields"); err != nil {
		return b, err
	}
	return b, nil
}

// correctPhone sets the phone number on all of a guest's bookings
// (anonymised ones stay empty).
func (s *Service) correctPhone(ctx context.Context, venueID, key, phone string) error {
	bs, err := s.Store.GuestBookings(ctx, venueID, key)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if b.Phone == phone || (b.Name == "" && b.Email == "" && b.Phone == "") {
			continue
		}
		b.Phone = phone
		if err := s.Store.UpdateBooking(ctx, b, "phone"); err != nil {
			return err
		}
	}
	return nil
}

// BookingDetails: what SetBookingDetails changes (nil: unchanged).
type BookingDetails struct {
	Notes *string
	// GuestKey moves the booking to another known guest: their name, email
	// and phone go onto it.
	GuestKey *string
}

// SetBookingDetails changes a booking's notes or its guest (staff, and the
// CentralPlanner-compatible API).
func (s *Service) SetBookingDetails(ctx context.Context, bookingID string, d BookingDetails) (store.Booking, error) {
	b, err := s.Store.GetBooking(ctx, bookingID)
	if err != nil {
		return b, err
	}
	endWrite, err := s.beginWrite(ctx, b.VenueID)
	if err != nil {
		return b, err
	}
	defer endWrite()
	var fields []string
	if d.Notes != nil {
		n := engine.CleanText(*d.Notes)
		if len(n) > 2000 {
			return b, fmt.Errorf("%w: text too long", ErrInvalid)
		}
		if n != b.Notes {
			b.Notes, fields = n, append(fields, "notes")
		}
	}
	if d.GuestKey != nil && *d.GuestKey != b.GuestKey {
		g, _, err := s.GuestDetail(ctx, b.VenueID, *d.GuestKey)
		if err != nil {
			return b, err
		}
		b.Name, b.Email, b.Phone, b.GuestKey = g.Name, g.Email, g.Phone, g.Key
		fields = append(fields, "name", "email", "phone", "guest_key")
		defer s.guestsChanged(b.VenueID)
	}
	if len(fields) == 0 {
		return b, nil
	}
	return b, s.Store.UpdateBooking(ctx, b, fields...)
}
