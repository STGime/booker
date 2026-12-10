package booking

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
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
// a note it doesn't have yet. Newsletter consent is not taken over
// (guests give and confirm it themselves).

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
	Newsletter bool               `json:"newsletter,omitempty"` // subscribed in CentralPlanner
}

// ImportProblem: something in a row that wasn't imported as it was.
// Codes: invalid_email, invalid_phone (left out), too_long (cut),
// no_name (row skipped).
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
	Newsletter int             `json:"newsletter"` // subscribed in CentralPlanner, not taken over
	Problems   []ImportProblem `json:"problems"`
}

// Column headings (lower case) of CentralPlanner's export, German and
// English, by the field they fill.
var cpColumns = map[string][]string{
	"id":         {"centralplanner kontakt id", "centralplanner contact id", "kontakt id", "contact id"},
	"salutation": {"anrede", "salutation"},
	"title":      {"titel", "title"},
	"first":      {"vorname", "first name", "firstname"},
	"last":       {"nachname", "last name", "lastname", "surname"},
	"phone":      {"telefon", "phone", "telephone"},
	"phone2":     {"telefon (alternativ)", "phone (alternative)", "alternative phone"},
	"email":      {"e-mail", "email"},
	"company":    {"firmenname", "firma", "company", "company name"},
	"street":     {"straße & hausnummer", "strasse & hausnummer", "straße", "street", "street & number"},
	"zip":        {"postleitzahl", "plz", "zip", "postal code", "zip code"},
	"city":       {"stadt", "ort", "city"},
	"country":    {"land", "country"},
	"note":       {"bemerkung", "notiz", "note", "notes", "remark"},
	"gender":     {"geschlecht", "gender"},
	"tags":       {"schlagworte", "tags"},
	"newsletter": {"newsletter"},
}

var cpSalutation = map[string]string{"herr": "mr", "mr": "mr", "mr.": "mr", "frau": "ms", "ms": "ms", "mrs": "ms", "ms.": "ms", "mrs.": "ms", "divers": "mx", "mx": "mx"}
var cpGender = map[string]string{"male": "mr", "männlich": "mr", "female": "ms", "weiblich": "ms", "diverse": "mx", "divers": "mx"}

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
	for i, r := range rows[1:] {
		rowNum := i + 2
		get := func(f string) string {
			if c, ok := col[f]; ok && c < len(r) {
				return engine.CleanLine(r[c])
			}
			return ""
		}
		cut := func(s string, max int) string {
			if utf8.RuneCountInString(s) > max {
				probs = append(probs, ImportProblem{Row: rowNum, Code: "too_long", Value: string([]rune(s)[:40]) + "…"})
				return string([]rune(s)[:max])
			}
			return s
		}
		empty := true
		for _, v := range r {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		c := ImportContact{Row: rowNum, SourceID: get("id")}
		p := &c.Profile
		p.Name = strings.Join(strings.Fields(strings.Join([]string{get("title"), get("first"), get("last")}, " ")), " ")
		p.Company = get("company")
		if p.Name == "" && p.Company == "" {
			probs = append(probs, ImportProblem{Row: rowNum, Code: "no_name"})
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
				probs = append(probs, ImportProblem{Row: rowNum, Code: "invalid_email", Value: cut(e, 60)})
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
					probs = append(probs, ImportProblem{Row: rowNum, Code: "invalid_phone", Value: cut(v, 60)})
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
		if n, ok := col["note"]; ok && n < len(r) {
			c.Note = cut(engine.CleanText(r[n]), MaxGuestNote)
		}
		seen := map[string]bool{}
		for _, t := range strings.FieldsFunc(get("tags"), func(r rune) bool { return r == ',' || r == ';' || r == '|' }) {
			t = strings.TrimSpace(strings.ReplaceAll(t, "#", ""))
			if t == "" || seen[strings.ToLower(t)] {
				continue
			}
			seen[strings.ToLower(t)] = true
			if len(p.Tags) == MaxGuestTags {
				probs = append(probs, ImportProblem{Row: rowNum, Code: "too_long", Value: t})
				break
			}
			p.Tags = append(p.Tags, cut(t, MaxTagLen))
		}
		nl := strings.ToLower(get("newsletter"))
		c.Newsletter = nl != "" && !strings.HasPrefix(nl, "kein") && !strings.HasPrefix(nl, "no") && nl != "false" && nl != "0" && nl != "nein"
		out = append(out, c)
	}
	return out, probs, nil
}

// importKey: the guest key a contact gets (see the package comment above).
func importKey(c ImportContact, cc string) string {
	id := "cp:" + c.SourceID
	if c.SourceID == "" { // not from CentralPlanner: name and company
		id = "import:" + strings.ToLower(c.Profile.Name+"\x00"+c.Profile.Company)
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
	if tags := joinTags(p.Tags, add.Tags); !reflect.DeepEqual(tags, p.Tags) && len(tags) > len(p.Tags) {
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

// ImportGuests stores the contacts as guest records; with dry, it only
// counts what an import would do.
func (s *Service) ImportGuests(ctx context.Context, venueID string, cs []ImportContact, dry bool) (ImportResult, error) {
	if len(cs) > MaxImportContacts {
		return ImportResult{}, fmt.Errorf("%w: at most %d contacts per import", ErrInvalid, MaxImportContacts)
	}
	if !dry {
		endWrite, err := s.beginWrite(ctx, venueID)
		if err != nil {
			return ImportResult{}, err
		}
		defer endWrite()
		unlock := s.lock(venueID)
		defer unlock()
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return ImportResult{}, err
	}
	cc := CountryCode(e.Venue().TimeZone)
	notes, merged, err := s.guestNotes(ctx, venueID)
	if err != nil {
		return ImportResult{}, err
	}
	// guests known from bookings (the recent ones the guest list shows;
	// for older ones the record is simply added to their key)
	booked := map[string]bool{}
	bs, err := s.recentBookings(ctx, venueID)
	if err != nil {
		return ImportResult{}, err
	}
	for _, b := range bs {
		if b.GuestKey != "" {
			booked[follow(merged, b.GuestKey)] = true
		}
	}

	res := ImportResult{Contacts: len(cs), Problems: []ImportProblem{}}
	type pending struct {
		n       store.GuestNote
		created bool
	}
	byKey := map[string]*pending{}
	var order []string
	for _, c := range cs {
		p, err := cleanProfile(c.Profile)
		if err != nil {
			res.Problems = append(res.Problems, ImportProblem{Row: c.Row, Code: "invalid"})
			continue
		}
		if p.Name == "" && p.Company == "" {
			res.Problems = append(res.Problems, ImportProblem{Row: c.Row, Code: "no_name"})
			continue
		}
		p.Fields = nil
		if c.Newsletter {
			res.Newsletter++
		}
		c.Profile = p
		key := follow(merged, importKey(c, cc))
		w := byKey[key]
		if w == nil {
			n, ok := notes[key]
			w = &pending{n: n, created: !ok && !booked[key]}
			if ok && n.Profile != nil {
				cp := n.Profile.Clone()
				w.n.Profile = &cp
			}
			w.n.VenueID, w.n.Key = venueID, key
			byKey[key] = w
			order = append(order, key)
		}
		if w.n.Profile == nil {
			w.n.Profile = &store.GuestProfile{Manual: w.created}
		}
		fillProfile(w.n.Profile, p)
		w.n.Note = addNote(w.n.Note, engine.CleanText(c.Note))
	}

	var writes []store.GuestNote
	for _, k := range order {
		w := byKey[k]
		old, had := notes[k]
		switch {
		case w.created:
			res.Created++
		case had && old.Note == w.n.Note && reflect.DeepEqual(old.Profile, w.n.Profile):
			res.Unchanged++
			continue
		default:
			res.Updated++
		}
		w.n.UpdatedAt = s.Now()
		writes = append(writes, w.n)
	}
	if len(res.Problems) > 200 {
		res.Problems = res.Problems[:200]
	}
	if dry || len(writes) == 0 {
		return res, nil
	}
	// a few writes at a time: thousands of contacts one by one take long
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, 6)
	for _, n := range writes {
		wg.Add(1)
		sem <- struct{}{}
		go func(n store.GuestNote) {
			defer func() { <-sem; wg.Done() }()
			if err := s.Store.PutGuestNote(ctx, n); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}(n)
	}
	wg.Wait()
	s.guestsChanged(venueID)
	return res, firstErr
}
