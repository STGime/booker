package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Importing guests from CentralPlanner: its contacts export ("Kontakte",
// an .xlsx) becomes guest records. Contacts with an email or phone number
// get the guest key their bookings have, so they join existing guests and
// later bookings; the rest get a key from their CentralPlanner id, so
// importing the same file twice creates no twins. Existing records keep
// what staff entered: an import only fills empty fields, adds tags and
// a note it doesn't have yet. A newsletter subscription that CentralPlanner
// shows as confirmed is taken over as confirmed (the venue, as controller,
// had it confirmed there), marked as taken over, for guests with an email
// address who have no consent here and never unsubscribed here; pending,
// withdrawn or unclear ones are not.

// MaxImportContacts: contacts per import.
const MaxImportContacts = 20000

// ErrNotContactExport: the file isn't a contacts export we know.
var ErrNotContactExport = errors.New("not a CentralPlanner contacts export")

// ImportContact is one contact read from an export.
type ImportContact struct {
	Row        int                `json:"row"`      // row in the sheet (1 = headings)
	SourceID   string             `json:"sourceId"` // CentralPlanner Kontakt ID
	Profile    store.GuestProfile `json:"profile"`
	Note       string             `json:"note,omitempty"`
	Newsletter bool               `json:"newsletter,omitempty"` // subscription confirmed in CentralPlanner
}

// ImportProblem: something in a row that wasn't imported as it was.
// Codes: invalid_email, invalid_phone (left out), too_long (cut),
// too_many_tags (the rest left out), no_name, invalid (row skipped),
// erased (the guest's data was deleted: not brought back),
// newsletter_unknown, newsletter_no_email, newsletter_opted_out (the
// subscription is not taken over).
type ImportProblem struct {
	Row   int    `json:"row"`
	Code  string `json:"code"`
	Value string `json:"value,omitempty"`
}

// ImportResult counts guests (contacts that are one person count once).
type ImportResult struct {
	Contacts   int             `json:"contacts"`
	Created    int             `json:"created"`
	Updated    int             `json:"updated"`
	Unchanged  int             `json:"unchanged"`
	Newsletter int             `json:"newsletter"` // subscriptions taken over (dry run: that would be)
	Problems   []ImportProblem `json:"problems"`
}

// Column headings (lower case) of CentralPlanner's export, German and
// English, by the field they fill.
var cpColumns = map[string][]string{
	"id":         {"centralplanner kontakt id", "centralplanner contact id", "kontakt id", "contact id", "id contact", "id du contact"},
	"salutation": {"anrede", "salutation", "civilité", "civilite"},
	"title":      {"titel", "title", "titre"},
	"first":      {"vorname", "first name", "firstname", "prénom", "prenom"},
	"last":       {"nachname", "last name", "lastname", "surname", "nom", "nom de famille"},
	"phone":      {"telefon", "phone", "telephone", "téléphone"},
	"phone2":     {"telefon (alternativ)", "phone (alternative)", "alternative phone", "téléphone (alternatif)", "autre téléphone"},
	"email":      {"e-mail", "email", "courriel", "adresse e-mail"},
	"company":    {"firmenname", "firma", "company", "company name", "entreprise", "société", "nom de l'entreprise"},
	"street":     {"straße & hausnummer", "strasse & hausnummer", "straße", "street", "street & number", "rue", "adresse", "rue & numéro"},
	"zip":        {"postleitzahl", "plz", "zip", "postal code", "zip code", "code postal"},
	"city":       {"stadt", "ort", "city", "ville"},
	"country":    {"land", "country", "pays"},
	"note":       {"bemerkung", "notiz", "note", "notes", "remark", "remarque", "remarques", "commentaire"},
	"gender":     {"geschlecht", "gender", "genre", "sexe"},
	"tags":       {"schlagworte", "tags", "étiquettes", "mots-clés"},
	"newsletter": {"newsletter"},
}

var cpSalutation = map[string]string{"herr": "mr", "mr": "mr", "mr.": "mr", "frau": "ms", "ms": "ms", "mrs": "ms", "ms.": "ms", "mrs.": "ms", "divers": "mx", "mx": "mx", "m.": "mr", "monsieur": "mr", "mme": "ms", "mme.": "ms", "madame": "ms"}
var cpGender = map[string]string{"male": "mr", "männlich": "mr", "female": "ms", "weiblich": "ms", "diverse": "mx", "divers": "mx", "homme": "mr", "masculin": "mr", "femme": "ms", "féminin": "ms"}

// ParseCentralPlanner reads the rows of a contacts export (first row:
// headings, in any order). Rows without a name or company are skipped;
// a broken email or phone number is left out; both are reported.
func ParseCentralPlanner(rows [][]string) ([]ImportContact, []ImportProblem, error) {
	if len(rows) == 0 {
		return nil, nil, ErrNotContactExport
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(h))
		for f, names := range cpColumns {
			for _, n := range names {
				if h == n {
					if _, dup := col[f]; !dup {
						col[f] = i
					}
				}
			}
		}
	}
	_, first := col["first"]
	_, last := col["last"]
	_, company := col["company"]
	if !first && !last && !company {
		return nil, nil, ErrNotContactExport
	}
	var out []ImportContact
	var probs []ImportProblem
	contacts := 0
	for _, r := range rows[1:] {
		if !blank(r) {
			if contacts++; contacts > MaxImportContacts {
				return nil, nil, fmt.Errorf("%w: at most %d contacts per import", ErrInvalid, MaxImportContacts)
			}
		}
	}
	report := func(p ImportProblem) {
		if len(probs) < maxImportProblems {
			probs = append(probs, p)
		}
	}
	for i, r := range rows[1:] {
		rowNum := i + 2
		raw := func(f string, max int) string {
			if c, ok := col[f]; ok && c < len(r) {
				return clip(r[c], max)
			}
			return ""
		}
		// a line field is cut to a few times its limit before cleaning
		get := func(f string) string { return engine.CleanLine(raw(f, 4*MaxProfileField)) }
		cut := func(s string, max int) string {
			if utf8.RuneCountInString(s) > max {
				report(ImportProblem{Row: rowNum, Code: "too_long", Value: short(s)})
				return string([]rune(s)[:max])
			}
			return s
		}
		if blank(r) {
			continue
		}
		c := ImportContact{Row: rowNum, SourceID: get("id")}
		p := &c.Profile
		p.Name = strings.Join(strings.Fields(strings.Join([]string{get("title"), get("first"), get("last")}, " ")), " ")
		p.Company = get("company")
		if p.Name == "" && p.Company == "" {
			report(ImportProblem{Row: rowNum, Code: "no_name"})
			continue
		}
		p.Salutation = cpSalutation[strings.ToLower(get("salutation"))]
		if p.Salutation == "" {
			p.Salutation = cpGender[strings.ToLower(get("gender"))]
		}
		if p.Name == "" {
			p.Salutation = ""
		}
		if e := get("email"); e != "" {
			if engine.ValidEmail(e) && utf8.RuneCountInString(e) <= MaxProfileField {
				p.Email = e
			} else {
				report(ImportProblem{Row: rowNum, Code: "invalid_email", Value: short(e)})
			}
		}
		for _, ph := range []struct {
			f   string
			dst *string
		}{{"phone", &p.Phone}, {"phone2", &p.Phone2}} {
			if v := get(ph.f); v != "" {
				if engine.ValidPhone(v) {
					*ph.dst = v
				} else {
					report(ImportProblem{Row: rowNum, Code: "invalid_phone", Value: short(v)})
				}
			}
		}
		if p.Phone == "" && p.Phone2 != "" {
			p.Phone, p.Phone2 = p.Phone2, ""
		}
		for _, f := range []*string{&p.Name, &p.Company} {
			*f = cut(*f, MaxProfileField)
		}
		p.Street, p.Zip = cut(get("street"), MaxProfileField), cut(get("zip"), MaxProfileField)
		p.City, p.Country = cut(get("city"), MaxProfileField), cut(get("country"), MaxProfileField)
		c.Note = cut(engine.CleanText(raw("note", 4*MaxGuestNote)), MaxGuestNote)
		seen := map[string]bool{}
		for _, t := range strings.FieldsFunc(get("tags"), func(r rune) bool { return r == ',' || r == ';' || r == '|' }) {
			t = strings.TrimSpace(strings.ReplaceAll(t, "#", ""))
			if t == "" || seen[strings.ToLower(t)] {
				continue
			}
			seen[strings.ToLower(t)] = true
			if len(p.Tags) == MaxGuestTags {
				report(ImportProblem{Row: rowNum, Code: "too_many_tags", Value: short(t)})
				break
			}
			p.Tags = append(p.Tags, cut(t, MaxTagLen))
		}
		switch nl := get("newsletter"); newsletterState(nl) {
		case "confirmed":
			c.Newsletter = true
		case "unknown":
			report(ImportProblem{Row: rowNum, Code: "newsletter_unknown", Value: short(nl)})
		}
		out = append(out, c)
	}
	return out, probs, nil
}

// newsletterState reads CentralPlanner's newsletter column (its labels, de
// and en, and its API's status names): confirmed, pending, unsubscribed,
// none, or unknown. Only an exact confirmed label counts as confirmed;
// anything else that isn't clearly a no is unknown (reported, and the
// guest is not subscribed).
func newsletterState(v string) string {
	v = strings.Join(strings.Fields(strings.ToLower(v)), " ")
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(v, w) {
				return true
			}
		}
		return false
	}
	switch {
	case v == "":
		return "none"
	case has("abgemeldet", "abbestellt", "widerruf", "unsubscribed", "ausgetragen", "désinscrit", "desinscrit", "désabonné"):
		return "unsubscribed"
	case has("warte", "waiting", "opt-in", "opt_in", "optin", "ausstehend", "unbestätigt", "nicht bestätigt", "pending", "angefragt", "en attente", "non confirmé"):
		return "pending"
	case cpConfirmed[v]:
		return "confirmed"
	case has("kein", "nicht", "not_", "not ", "none") || v == "no" || v == "nein" || v == "non" || v == "false" || v == "0":
		return "none"
	}
	return "unknown"
}

// cpConfirmed: CentralPlanner's labels for a confirmed subscription.
var cpConfirmed = map[string]bool{
	"newsletter": true, "abonniert": true, "newsletter abonniert": true, "angemeldet": true, "newsletter angemeldet": true,
	"bestätigt": true, "newsletter bestätigt": true, "subscribed": true, "confirmed": true, "inscrit": true, "abonné": true, "confirmé": true,
}

// blank: a row without any text.
func blank(r []string) bool {
	for _, v := range r {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

// clip: at most max bytes of a cell (no field keeps more; longer cells are
// cut before any other work on them).
func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	s = s[:max]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// short: a value as shown in a problem (40 characters).
func short(s string) string {
	n := 0
	for i := range s {
		if n == 40 {
			return s[:i] + "…"
		}
		n++
	}
	return s
}

// importKey: the guest key a contact gets (see the package comment above).
// A contact without email, phone and CentralPlanner id gets a key of its
// own (two people of the same name stay two guests).
func importKey(c ImportContact, cc string) string {
	id := "cp:" + c.SourceID
	if c.SourceID == "" {
		id = "import:" + newID()
	}
	return GuestKey(store.Booking{ID: id, Email: c.Profile.Email, Phone: c.Profile.Phone}, cc)
}

// fillProfile fills p's empty fields from add and adds its tags; true if
// anything changed.
func fillProfile(p *store.GuestProfile, add store.GuestProfile) bool {
	changed := false
	for _, f := range []struct{ dst, src *string }{
		{&p.Salutation, &add.Salutation}, {&p.Name, &add.Name}, {&p.Company, &add.Company}, {&p.Street, &add.Street},
		{&p.Zip, &add.Zip}, {&p.City, &add.City}, {&p.Country, &add.Country}, {&p.Email, &add.Email},
		{&p.Phone, &add.Phone}, {&p.Phone2, &add.Phone2},
	} {
		if *f.dst == "" && *f.src != "" {
			*f.dst, changed = *f.src, true
		}
	}
	if tags := joinTags(p.Tags, add.Tags); len(tags) > len(p.Tags) {
		p.Tags, changed = tags, true
	}
	return changed
}

// addNote appends add to note unless it is in there already.
func addNote(note, add string) string {
	if add == "" || strings.Contains(note, add) {
		return note
	}
	if note != "" {
		note += "\n\n"
	}
	note += add
	if utf8.RuneCountInString(note) > MaxGuestNote {
		note = string([]rune(note)[:MaxGuestNote])
	}
	return note
}

// importGuest is what the file says about one guest (contacts that are one
// person joined: the first value of each field wins).
type importGuest struct {
	key     string
	row     int
	profile store.GuestProfile
	note    string
	// newsletter: the address and contact of a subscription to take over
	// ("" if none)
	newsletter, sourceID string
}

// apply adds g to the record n (fill empty fields, add tags and note);
// true if n changed. A new record (Profile nil) is created as manual when
// manual is set (no bookings: email and phone come from the record).
func (g *importGuest) apply(n *store.GuestNote, manual bool) bool {
	if n.Profile == nil {
		n.Profile = &store.GuestProfile{Manual: manual}
	} else {
		p := n.Profile.Clone()
		n.Profile = &p
	}
	changed := fillProfile(n.Profile, g.profile)
	if note := addNote(n.Note, g.note); note != n.Note {
		n.Note, changed = note, true
	}
	return changed
}

// importBatch: guests written per write lease (it is taken again for each
// batch, so a long import neither outlives it nor keeps a restore waiting
// long), and how many are written at a time.
const (
	importBatch    = 100
	importParallel = 8
)

// ImportGuests stores the contacts as guest records; with dry, it only
// counts what an import would do (from the records as they are now).
// Records are read again right before each is written, so changes made
// meanwhile (a newsletter confirmation, a staff edit) stay; guests whose
// data was deleted (GDPR) are not brought back.
func (s *Service) ImportGuests(ctx context.Context, venueID string, cs []ImportContact, dry bool) (ImportResult, error) {
	return s.importGuests(ctx, venueID, cs, dry, false)
}

// importGuests: held = the caller already marked the venue as importing.
func (s *Service) importGuests(ctx context.Context, venueID string, cs []ImportContact, dry, held bool) (ImportResult, error) {
	res := ImportResult{Contacts: len(cs), Problems: []ImportProblem{}}
	if len(cs) > MaxImportContacts {
		return res, fmt.Errorf("%w: at most %d contacts per import", ErrInvalid, MaxImportContacts)
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return res, err
	}
	cc := CountryCode(e.Venue().TimeZone)
	notes, merged, err := s.guestNotes(ctx, venueID)
	if err != nil {
		return res, err
	}
	erased, err := s.erasedKeys(ctx, venueID)
	if err != nil {
		return res, err
	}
	problem := func(row int, code string) {
		if len(res.Problems) < maxImportProblems {
			res.Problems = append(res.Problems, ImportProblem{Row: row, Code: code})
		}
	}

	optedOut, err := s.optOutCheck(ctx, venueID)
	if err != nil {
		return res, err
	}
	byKey := map[string]*importGuest{}
	var guests []*importGuest
	for _, c := range cs {
		p, err := cleanProfile(c.Profile)
		if err != nil {
			problem(c.Row, "invalid")
			continue
		}
		if p.Name == "" && p.Company == "" {
			problem(c.Row, "no_name")
			continue
		}
		p.Fields = nil
		if c.Newsletter && p.Email == "" {
			problem(c.Row, "newsletter_no_email")
		}
		key := follow(merged, importKey(c, cc))
		if erased[key] {
			problem(c.Row, "erased")
			continue
		}
		g := byKey[key]
		if g == nil {
			g = &importGuest{key: key, row: c.Row}
			byKey[key] = g
			guests = append(guests, g)
		}
		fillProfile(&g.profile, p)
		g.note = addNote(g.note, engine.CleanText(c.Note))
		if c.Newsletter && p.Email != "" && g.newsletter == "" {
			if out, err := optedOut(p.Email); err != nil {
				return res, err
			} else if out {
				problem(c.Row, "newsletter_opted_out")
			} else {
				g.newsletter, g.sourceID = p.Email, c.SourceID
			}
		}
	}

	if dry {
		// new guests count as new; known from bookings or not, that is
		// decided when writing
		for _, g := range guests {
			n, had := notes[g.key]
			if g.newsletter != "" && n.Profile.NewsletterConsent() == nil {
				res.Newsletter++
			}
			switch {
			case !had:
				res.Created++
			case g.apply(&n, false):
				res.Updated++
			default:
				res.Unchanged++
			}
		}
		return res, nil
	}

	if !held {
		if _, running := s.importing.LoadOrStore(venueID, true); running {
			return res, ErrBusy
		}
		defer s.importing.Delete(venueID)
	}
	defer s.guestsChanged(venueID)
	// the import goes on if the browser goes away (a half import would
	// look finished in the list); each write still has its own limits
	ctx = context.WithoutCancel(ctx)
	nlKey, err := s.newsletterKey(ctx)
	if err != nil {
		return res, err
	}
	var mu sync.Mutex
	for start := 0; start < len(guests); start += importBatch {
		batch := guests[start:min(start+importBatch, len(guests))]
		endWrite, err := s.beginWrite(ctx, venueID)
		if err != nil {
			return res, err
		}
		if erased, err = s.erasedKeys(ctx, venueID); err != nil {
			endWrite()
			return res, err
		}
		var wg sync.WaitGroup
		var firstErr error
		sem := make(chan struct{}, importParallel)
		for _, g := range batch {
			if erased[g.key] {
				problem(g.row, "erased")
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(g *importGuest) {
				defer func() { <-sem; wg.Done() }()
				outcome, subscribed, err := s.importOne(ctx, venueID, g, nlKey)
				mu.Lock()
				defer mu.Unlock()
				if subscribed {
					res.Newsletter++
				}
				switch {
				case err != nil:
					if firstErr == nil {
						firstErr = err
					}
				case outcome == "created":
					res.Created++
				case outcome == "updated":
					res.Updated++
				default:
					res.Unchanged++
				}
			}(g)
		}
		wg.Wait()
		// verify after write: a guest deleted (GDPR) while the batch ran
		// is deleted again
		if now, err := s.erasedKeys(ctx, venueID); err == nil {
			for _, g := range batch {
				if now[g.key] && !erased[g.key] {
					if err := s.Store.DeleteGuestNote(ctx, venueID, g.key); err != nil && firstErr == nil {
						firstErr = err
					}
				}
			}
		} else if firstErr == nil {
			firstErr = err
		}
		endWrite()
		if firstErr != nil {
			return res, firstErr
		}
	}
	return res, nil
}

const maxImportProblems = 200

// erasedKeys: the guest keys whose data was deleted (GDPR).
func (s *Service) erasedKeys(ctx context.Context, venueID string) (map[string]bool, error) {
	es, err := s.Store.Erasures(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(es))
	for _, e := range es {
		out[e.Key] = true
	}
	return out, nil
}

// importOne writes one guest: the record as it is at that moment,
// completed. Read and write happen under the venue's lock, like every
// other change of guest records (a staff edit, a newsletter confirmation
// or a merge in between is kept).
func (s *Service) importOne(ctx context.Context, venueID string, g *importGuest, nlKey []byte) (string, bool, error) {
	// outside the lock: is the guest known from bookings (for a new record)
	_, err := s.Store.GetGuestNote(ctx, venueID, g.key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", false, err
	}
	booked := false
	if err != nil {
		bs, err := s.Store.GuestBookings(ctx, venueID, g.key)
		if err != nil {
			return "", false, err
		}
		booked = len(bs) > 0
	}
	unlock := s.lock(venueID)
	defer unlock()
	n, err := s.Store.GetGuestNote(ctx, venueID, g.key)
	had := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", false, err
	}
	if n.MergedInto != "" { // merged since the import started
		return "unchanged", false, nil
	}
	outcome := "updated" // a guest known from bookings gets their record
	if !had {
		if !booked {
			outcome = "created"
		}
		n = store.GuestNote{VenueID: venueID, Key: g.key}
	}
	changed := g.apply(&n, !had && !booked)
	// the subscription, unless the guest has any consent here (given,
	// asked or withdrawn: theirs stands)
	subscribed := false
	if g.newsletter != "" && n.Profile.Newsletter == nil {
		now := s.Now().UTC().Truncate(time.Microsecond)
		c := &store.Consent{Status: store.ConsentConfirmed, Email: g.newsletter, Name: n.Profile.Name, Source: "centralplanner",
			Text:  fmt.Sprintf("Newsletter subscription taken over from CentralPlanner (contact %s), where it was confirmed.", g.sourceID),
			Nonce: newID(), AskedAt: now, ConfirmedAt: &now}
		c.Proof = s.consentProof(ctx, nlKey, venueID, c)
		n.Profile.Newsletter = c
		changed, subscribed = true, true
	}
	if !changed {
		return "unchanged", false, nil
	}
	n.UpdatedAt = s.Now()
	if err := s.Store.PutGuestNote(ctx, n); err != nil {
		return "", false, err
	}
	return outcome, subscribed, nil
}

// optOutCheck: a test whether an address unsubscribed from the venue's
// newsletter here (the opt-out log outlives deleted records and restores).
func (s *Service) optOutCheck(ctx context.Context, venueID string) (func(email string) (bool, error), error) {
	key, err := s.existingKey(ctx)
	if err != nil {
		return nil, err
	}
	if key == nil { // no key: no opt-out was ever logged
		return func(string) (bool, error) { return false, nil }, nil
	}
	gone, err := s.optOuts(ctx, venueID)
	if err != nil {
		return nil, err
	}
	return func(email string) (bool, error) {
		h, err := s.optOutHash(ctx, venueID, email)
		_, out := gone[h]
		return out, err
	}, nil
}
