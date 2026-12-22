package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Importing bookings from CentralPlanner's bookings export (.xlsx). The
// venue sets up its resources and offers first and says which offer each
// CentralPlanner area ("Raum") is and which resource each table ("Tisch")
// is. Then the import is best effort:
//   - upcoming bookings are checked like a staff booking (opening hours,
//     slot grid, durations, guests, what is already booked) and booked
//     onto the mapped tables, or listed with the reason they don't fit;
//   - past bookings become history: on their tables when they fit,
//     else without a place in the day plan (they still count as visits);
//   - cancelled and declined ones are kept as such, deleted ones skipped.
//
// Guests get no emails. A booking keeps an id made from its CentralPlanner
// id, so importing the same file again adds nothing twice. The guest
// details in the rows complete the guest records like the contacts import.

// MaxImportBookings: bookings per import.
const MaxImportBookings = 20000

// ErrNotBookingExport: the file isn't a bookings export we know.
var ErrNotBookingExport = errors.New("not a CentralPlanner bookings export")

// ImportBooking is one booking read from an export.
type ImportBooking struct {
	Row      int            `json:"row"`
	SourceID string         `json:"sourceId"`
	Date     string         `json:"date"` // YYYY-MM-DD
	Time     engine.Minutes `json:"time"` // minutes after midnight
	Guests   int            `json:"guests"`
	Duration engine.Minutes `json:"duration"` // 0: the offer's first
	Area     string         `json:"area"`
	Tables   []string       `json:"tables,omitempty"`
	Note     string         `json:"note,omitempty"`
	// Status: confirmed, requested, cancelled, declined or no_show.
	Status  string `json:"status"`
	Online  bool   `json:"online,omitempty"` // booked in CentralPlanner's web form
	Deleted bool   `json:"deleted,omitempty"`
	Name    string `json:"name"`
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
}

// ImportMapping: which offer a CentralPlanner area is and which resource
// a table is. An empty value skips the area (its bookings aren't
// imported) or ignores the table (the engine picks one).
type ImportMapping struct {
	Areas  map[string]string `json:"areas"`
	Tables map[string]string `json:"tables"`
}

// ImportName is an area or table found in the file, how many bookings
// use it, and the offer or resource that looks like it ("" if none).
type ImportName struct {
	Name     string `json:"name"`
	Bookings int    `json:"bookings"`
	Suggest  string `json:"suggest"`
}

// ImportScan: the areas and tables of a file.
type ImportScan struct {
	Bookings int          `json:"bookings"`
	Areas    []ImportName `json:"areas"`
	Tables   []ImportName `json:"tables"`
}

// ImportFailure: a booking that wasn't imported, with why (an error code
// as the API has them, or unmapped_area, unknown_status, erased, bad_row).
type ImportFailure struct {
	Row      int    `json:"row"`
	SourceID string `json:"sourceId"`
	Date     string `json:"date"`
	Time     string `json:"time"`
	Name     string `json:"name"`
	Area     string `json:"area"`
	Guests   int    `json:"guests"`
	Code     string `json:"code"`
}

// BookingImportResult counts bookings by what happened to them.
type BookingImportResult struct {
	Bookings    int             `json:"bookings"`
	Upcoming    int             `json:"upcoming"`    // booked (from now on)
	History     int             `json:"history"`     // past ones in the day plan
	HistoryOnly int             `json:"historyOnly"` // past ones that didn't fit: kept as visits only
	Cancelled   int             `json:"cancelled"`   // cancelled or declined ones, kept as such
	Existing    int             `json:"existing"`    // imported before
	Skipped     int             `json:"skipped"`     // deleted in CentralPlanner, or of a skipped area
	Failed      []ImportFailure `json:"failed"`      // upcoming ones that don't fit, and bad rows
	Guests      ImportResult    `json:"guests"`      // the guest records completed from the rows
}

var cpBookingColumns = map[string][]string{
	"id":       {"id", "buchungs-id", "booking id", "reservierungs-id", "id réservation", "n° de réservation"},
	"date":     {"datum", "date"},
	"time":     {"uhrzeit", "zeit", "time", "heure"},
	"guests":   {"anzahl gäste", "gäste", "personen", "guests", "number of guests", "persons", "nombre de personnes", "personnes", "couverts"},
	"duration": {"dauer in minuten", "dauer", "duration in minutes", "duration", "durée en minutes", "durée"},
	"area":     {"raum", "bereich", "area", "room", "salle", "zone"},
	"tables":   {"tisch", "tische", "table", "tables"},
	"note":     {"notiz", "note", "remarque", "commentaire"},
	"status":   {"status"},
	"online":   {"webformular", "web form", "webform", "formulaire web"},
	"deleted":  {"gelöscht?", "gelöscht", "deleted?", "deleted", "supprimé ?", "supprimé"},
	"first":    {"vorname", "first name", "prénom"},
	"last":     {"nachname", "last name", "nom"},
	"title":    {"titel", "title", "titre"},
	"company":  {"firmenname", "company", "entreprise"},
	"phone":    {"telefon", "phone", "téléphone"},
	"email":    {"e-mail", "email", "courriel"},
}

// cpStatus maps CentralPlanner's booking states (labels and API names).
func cpStatus(v string) string {
	v = strings.Join(strings.Fields(strings.ToLower(v)), " ")
	switch v {
	case "akzeptiert", "bestätigt", "accepted", "confirmed", "erschienen", "angekommen", "arrived", "abgeschlossen", "completed", "platziert", "seated", "acceptée", "accepté", "confirmée", "confirmé", "arrivé", "terminée":
		return "confirmed"
	case "angefragt", "anfrage", "offen", "neu", "unbestätigt", "requested", "request", "pending", "open", "new", "demandée", "demande", "en attente", "nouvelle":
		return "requested"
	case "storniert", "abgesagt", "cancelled", "canceled", "gecancelt", "annulée", "annulé":
		return "cancelled"
	case "abgelehnt", "declined", "rejected", "refusée", "refusé":
		return "declined"
	case "nicht erschienen", "no-show", "no show", "noshow", "no_show", "absent", "non présenté":
		return "no_show"
	}
	return ""
}

func yes(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "ja", "yes", "true", "1", "x", "wahr":
		return true
	}
	return false
}

// cpDate reads "10.12.2026", "2026-12-10" or an Excel day number.
func cpDate(v string) (string, bool) {
	v = strings.TrimSpace(v)
	for _, f := range []string{"02.01.2006", "2.1.2006", "2006-01-02", "02/01/2006"} {
		if t, err := time.Parse(f, v); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	if n, err := strconv.ParseFloat(v, 64); err == nil && n > 20000 && n < 80000 { // Excel serial
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)).Format("2006-01-02"), true
	}
	return "", false
}

// cpTime reads "13:30", "13:30:00" or an Excel day fraction.
func cpTime(v string) (engine.Minutes, bool) {
	v = strings.TrimSpace(v)
	if h, m, ok := strings.Cut(v, ":"); ok {
		m, _, _ = strings.Cut(m, ":")
		hh, err1 := strconv.Atoi(h)
		mm, err2 := strconv.Atoi(m)
		if err1 == nil && err2 == nil && hh >= 0 && hh < 24 && mm >= 0 && mm < 60 {
			return engine.Minutes(hh*60 + mm), true
		}
		return 0, false
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 && f < 1 {
		return engine.Minutes(int(f*24*60 + 0.5)), true
	}
	return 0, false
}

// splitTables: "3", "3, 4", "Bahn 3 + Bahn 4".
func splitTables(v string) []string {
	var out []string
	for _, t := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == '+' || r == '/' || r == '|' }) {
		if t = strings.TrimSpace(t); t != "" && len(out) < 20 {
			out = append(out, clip(t, MaxProfileField))
		}
	}
	return out
}

// ParseCentralPlannerBookings reads the rows of a bookings export (first
// row: headings). Rows with an unreadable date, time or guest number are
// reported and left out.
func ParseCentralPlannerBookings(rows [][]string) ([]ImportBooking, []ImportFailure, error) {
	if len(rows) == 0 {
		return nil, nil, ErrNotBookingExport
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.ToLower(strings.TrimSpace(h))
		for f, names := range cpBookingColumns {
			for _, n := range names {
				if _, dup := col[f]; h == n && !dup {
					col[f] = i
				}
			}
		}
	}
	for _, need := range []string{"id", "date", "time", "area"} {
		if _, ok := col[need]; !ok {
			return nil, nil, ErrNotBookingExport
		}
	}
	n := 0
	for _, r := range rows[1:] {
		if !blank(r) {
			if n++; n > MaxImportBookings {
				return nil, nil, fmt.Errorf("%w: at most %d bookings per import", ErrInvalid, MaxImportBookings)
			}
		}
	}
	var out []ImportBooking
	var bad []ImportFailure
	for i, r := range rows[1:] {
		if blank(r) {
			continue
		}
		get := func(f string, max int) string {
			if c, ok := col[f]; ok && c < len(r) {
				return engine.CleanLine(clip(r[c], max))
			}
			return ""
		}
		b := ImportBooking{Row: i + 2, SourceID: get("id", 64), Area: get("area", MaxProfileField),
			Tables: splitTables(get("tables", 1000)), Online: yes(get("online", 20)), Deleted: yes(get("deleted", 20))}
		if c, ok := col["note"]; ok && c < len(r) {
			b.Note = engine.CleanText(clip(r[c], 4*MaxGuestNote))
			if rs := []rune(b.Note); len(rs) > 2000 {
				b.Note = string(rs[:2000])
			}
		}
		b.Name = strings.Join(strings.Fields(get("title", 400)+" "+get("first", 400)+" "+get("last", 400)), " ")
		if b.Name == "" {
			b.Name = get("company", 400)
		}
		if rs := []rune(b.Name); len(rs) > 200 {
			b.Name = string(rs[:200])
		}
		if e := get("email", 400); engine.ValidEmail(e) && len(e) <= 254 {
			b.Email = e
		}
		if p := get("phone", 100); engine.ValidPhone(p) {
			b.Phone = p
		}
		fail := func(code string) {
			if len(bad) < maxImportProblems {
				bad = append(bad, ImportFailure{Row: b.Row, SourceID: b.SourceID, Date: get("date", 40), Time: get("time", 40), Name: b.Name, Area: b.Area, Code: code})
			}
		}
		if b.SourceID == "" { // without its id it can't be told apart on a second import
			fail("no_id")
			continue
		}
		var ok bool
		if b.Date, ok = cpDate(get("date", 40)); !ok {
			fail("invalid_date")
			continue
		}
		if b.Time, ok = cpTime(get("time", 40)); !ok {
			fail("invalid_time")
			continue
		}
		g, err := strconv.Atoi(get("guests", 20))
		if _, has := col["guests"]; !has {
			g, err = 1, nil
		}
		if err != nil || g < 1 || g > 10000 {
			fail("invalid_guests")
			continue
		}
		b.Guests = g
		if d := get("duration", 20); d != "" {
			m, err := strconv.Atoi(d)
			if err != nil || m <= 0 || m > 24*60 {
				fail("invalid_duration")
				continue
			}
			b.Duration = engine.Minutes(m)
		}
		if _, has := col["status"]; !has {
			b.Status = "confirmed"
		} else if b.Status = cpStatus(get("status", 60)); b.Status == "" {
			fail("unknown_status")
			continue
		}
		out = append(out, b)
	}
	return out, bad, nil
}

// contactRows: the export's rows as a contacts export (for the guest
// records): the booking note is not the guest's remark.
func contactRows(rows [][]string) [][]string {
	if len(rows) == 0 {
		return rows
	}
	head := append([]string(nil), rows[0]...)
	for i, h := range head {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "notiz", "note", "id":
			head[i] = ""
		}
	}
	return append([][]string{head}, rows[1:]...)
}

// ImportContactsFromBookings: the guest details of a bookings export, for
// guests with an email address or phone number (their records join their
// bookings).
func ImportContactsFromBookings(rows [][]string) []ImportContact {
	cs, _, err := ParseCentralPlanner(contactRows(rows))
	if err != nil {
		return nil
	}
	out := cs[:0]
	for _, c := range cs {
		if c.Profile.Email != "" || c.Profile.Phone != "" {
			out = append(out, c)
		}
	}
	return out
}

// norm: a name for matching ("Bahn 3" = "bahn 3").
func norm(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// kindsNamed: the resource types whose name contains a word of name
// (letters only, three or more), e.g. "Bahn 3" → the type "Bowlingbahn".
func kindsNamed(v engine.Venue, name string) map[string]bool {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) })
	out := map[string]bool{}
	for _, t := range v.ResourceTypes {
		names := []string{strings.ToLower(t.ID)}
		for _, x := range t.Name {
			names = append(names, strings.ToLower(x))
		}
		for _, w := range words {
			if len([]rune(w)) < 3 {
				continue
			}
			for _, n := range names {
				if strings.Contains(n, w) {
					out[t.ID] = true
				}
			}
		}
	}
	return out
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ScanBookingImport lists the file's areas and tables with the offers and
// resources that look like them.
func (s *Service) ScanBookingImport(ctx context.Context, venueID string, bs []ImportBooking) (ImportScan, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return ImportScan{}, err
	}
	v := e.Venue()
	areas, tables := map[string]int{}, map[string]int{}
	for _, b := range bs {
		areas[b.Area]++
		for _, t := range b.Tables {
			tables[t]++
		}
	}
	suggestOffer := func(name string) string {
		n := norm(name)
		for _, o := range v.Offers {
			if norm(o.ID) == n {
				return o.ID
			}
			for _, x := range o.Name {
				if norm(x) == n {
					return o.ID
				}
			}
		}
		if len(v.Offers) == 1 { // one offer: it is the one
			return v.Offers[0].ID
		}
		return ""
	}
	suggestRes := func(name string) string {
		n := norm(name)
		for _, r := range v.Resources {
			if norm(r.Name) == n || norm(r.ID) == n {
				return r.ID
			}
		}
		// "Bahn 3" = lane 3 when the word names a kind of resource
		// ("Bahn" in "Bowlingbahn", "Tisch" in "Partytisch"): only
		// resources of that kind count, and none if it has no number 3
		if d := digits(name); d != "" {
			if kinds := kindsNamed(v, name); len(kinds) > 0 {
				found := ""
				for _, r := range v.Resources {
					if kinds[r.TypeID] && digits(r.Name) == d {
						if found != "" {
							return ""
						}
						found = r.ID
					}
				}
				return found
			}
		}
		// "3" = "Bahn 3", when exactly one resource has that number
		if d := digits(name); d != "" {
			found := ""
			for _, r := range v.Resources {
				if digits(r.Name) == d {
					if found != "" {
						return ""
					}
					found = r.ID
				}
			}
			return found
		}
		return ""
	}
	out := ImportScan{Bookings: len(bs), Areas: []ImportName{}, Tables: []ImportName{}}
	for a, n := range areas {
		out.Areas = append(out.Areas, ImportName{Name: a, Bookings: n, Suggest: suggestOffer(a)})
	}
	for t, n := range tables {
		out.Tables = append(out.Tables, ImportName{Name: t, Bookings: n, Suggest: suggestRes(t)})
	}
	byName := func(xs []ImportName) {
		sort.Slice(xs, func(i, j int) bool { return xs[i].Name < xs[j].Name })
	}
	byName(out.Areas)
	byName(out.Tables)
	if len(out.Tables) > 500 {
		out.Tables = out.Tables[:500]
	}
	if len(out.Areas) > 500 {
		out.Areas = out.Areas[:500]
	}
	return out, nil
}

// importBookingID: the booking's id, the same on every import of the file
// (per venue: two venues may import the same export).
func importBookingID(venueID, sourceID string) string {
	if sourceID == "" {
		return newID()
	}
	h := sha256.Sum256([]byte("cp\x00" + venueID + "\x00" + sourceID))
	return "cp" + hex.EncodeToString(h[:11])
}

// planned is a booking ready to write.
type planned struct {
	b      store.Booking
	allocs []engine.Allocation
	q      engine.Query // upcoming: checked again when written
	start  time.Time
	future bool   // not over yet: booked under the lock, verified
	kind   string // what it counts as: upcoming, history, historyOnly, cancelled
	src    ImportBooking
}

// errImported: the booking was imported meanwhile (by another import).
var errImported = errors.New("imported meanwhile")

// Dates an import takes: some years back, a little ahead.
const (
	importYearsBack  = 15
	importYearsAhead = 2
)

// guestKeys: every guest key the booking's details lead to (email, phone,
// the booking itself), so a deleted guest is found by any of them.
func guestKeys(b store.Booking, cc string) []string {
	keys := []string{b.GuestKey}
	if b.Email != "" {
		keys = append(keys, GuestKey(store.Booking{ID: b.ID, Email: b.Email}, cc))
	}
	if b.Phone != "" {
		keys = append(keys, GuestKey(store.Booking{ID: b.ID, Phone: b.Phone}, cc))
	}
	return keys
}

func anyErased(erased map[string]bool, keys []string) bool {
	for _, k := range keys {
		if erased[k] {
			return true
		}
	}
	return false
}

// ImportBookings imports the bookings with the mapping (every area must be
// mapped, to an offer or to "" = skip). With dry it only says what would
// happen; the guest records are completed from contacts.
func (s *Service) ImportBookings(ctx context.Context, venueID string, bs []ImportBooking, m ImportMapping, contacts []ImportContact, dry bool) (BookingImportResult, error) {
	res := BookingImportResult{Bookings: len(bs), Failed: []ImportFailure{}}
	if len(bs) > MaxImportBookings {
		return res, fmt.Errorf("%w: at most %d bookings per import", ErrInvalid, MaxImportBookings)
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return res, err
	}
	for area, offer := range m.Areas {
		if _, ok := e.Offer(offer); offer != "" && !ok {
			return res, fmt.Errorf("%w: area %q: unknown offer %q", ErrInvalid, area, offer)
		}
	}
	for t, r := range m.Tables {
		if _, ok := e.Resource(r); r != "" && !ok {
			return res, fmt.Errorf("%w: table %q: unknown resource %q", ErrInvalid, t, r)
		}
	}
	erased, err := s.erasedKeys(ctx, venueID)
	if err != nil {
		return res, err
	}
	_, merged, err := s.guestNotes(ctx, venueID) // read once, not per booking
	if err != nil {
		return res, err
	}
	loc := e.Location()
	cc := CountryCode(e.Venue().TimeZone)
	now := s.Now()
	today := now.In(loc)
	earliest := time.Date(today.Year()-importYearsBack, 1, 1, 0, 0, 0, 0, loc).Format("2006-01-02")
	latest := today.AddDate(importYearsAhead, 0, 0).Format("2006-01-02")
	failed := func(b ImportBooking, code string) {
		if len(res.Failed) < 1000 {
			h := int(b.Time)
			res.Failed = append(res.Failed, ImportFailure{Row: b.Row, SourceID: b.SourceID, Date: b.Date, Time: fmt.Sprintf("%02d:%02d", h/60, h%60),
				Name: b.Name, Area: b.Area, Guests: b.Guests, Code: code})
		}
	}

	// per month: the occupancy and the bookings there (read once; the
	// occupancy grows by the file's own bookings)
	type month struct {
		occ  []engine.Allocation
		have map[string]bool
	}
	months := map[string]*month{}
	monthOf := func(date string) (*month, error) {
		key := date[:7]
		if mo, ok := months[key]; ok {
			return mo, nil
		}
		first, err := time.ParseInLocation("2006-01-02", key+"-01", loc)
		if err != nil {
			return nil, err
		}
		from, to := first.Add(-6*time.Hour), first.AddDate(0, 1, 0).Add(36*time.Hour)
		occ, err := s.occupancy(ctx, venueID, from, to, "")
		if err != nil {
			return nil, err
		}
		old, err := s.Store.Bookings(ctx, venueID, from, to)
		if err != nil {
			return nil, err
		}
		mo := &month{occ: occ, have: map[string]bool{}}
		for _, b := range old {
			mo.have[b.ID] = true
		}
		months[key] = mo
		return mo, nil
	}
	seen := map[string]bool{}
	var plan []planned
	for _, ib := range bs {
		if ib.Deleted {
			res.Skipped++
			continue
		}
		offerID, mapped := m.Areas[ib.Area]
		switch {
		case !mapped:
			failed(ib, "unmapped_area")
			continue
		case offerID == "":
			res.Skipped++
			continue
		case ib.Date < earliest || ib.Date > latest:
			failed(ib, "out_of_range")
			continue
		}
		o, _ := e.Offer(offerID)
		id := importBookingID(venueID, ib.SourceID)
		if seen[id] { // the same booking twice in the file
			continue
		}
		seen[id] = true
		mo, err := monthOf(ib.Date)
		if err != nil {
			return res, err
		}
		if mo.have[id] {
			res.Existing++
			continue
		}
		d := ib.Duration
		if d == 0 && len(o.Durations) > 0 {
			d = o.Durations[0]
		}
		day, err := time.ParseInLocation("2006-01-02", ib.Date, loc)
		if err != nil {
			failed(ib, "invalid_date")
			continue
		}
		// wall-clock time (on days the clocks change, not midnight + minutes)
		start := time.Date(day.Year(), day.Month(), day.Day(), 0, int(ib.Time), 0, 0, loc)
		name := ib.Name
		if name == "" {
			name = "#" + ib.SourceID
		}
		channel := engine.Staff
		if ib.Online {
			channel = engine.Online
		}
		b := store.Booking{ID: id, VenueID: venueID, OfferID: offerID, Channel: channel, Guests: ib.Guests, Date: ib.Date,
			Duration: d, Start: start, End: start.Add(time.Duration(d) * time.Minute), Name: name, Email: ib.Email, Phone: ib.Phone,
			Notes: ib.Note, Lang: e.Venue().DefaultLang, ManageToken: newID() + newID(), CreatedAt: now, Status: store.Confirmed,
			Source: "centralplanner"}
		b.Lang = engine.NormLang(b.Lang)
		b.GuestKey = follow(merged, GuestKey(b, cc))
		if anyErased(erased, guestKeys(b, cc)) {
			failed(ib, "erased")
			continue
		}
		// not over yet (upcoming, or running now): booked under the lock
		future := b.End.After(now)
		status := ib.Status
		if !start.After(now) && status == "requested" { // never accepted
			status = "cancelled"
		}
		switch status {
		case "cancelled", "declined":
			b.Status = store.Cancelled
			if status == "declined" {
				b.Stage = store.StageDeclined
			}
			res.Cancelled++
			plan = append(plan, planned{b: b, start: start, kind: "cancelled", src: ib})
			continue
		case "requested":
			b.Status = store.Requested
		case "no_show":
			b.Stage = store.StageNoShow
		}
		var exact []string
		for _, t := range ib.Tables {
			if r := m.Tables[t]; r != "" && !contains(exact, r) {
				exact = append(exact, r)
			}
		}
		if err := checkResources(e, o, exact); err != nil {
			if future {
				failed(ib, "table_not_in_offer")
				continue
			}
			exact = nil
		}
		q := engine.Query{OfferID: offerID, Guests: ib.Guests, Date: ib.Date, Duration: d, Channel: engine.Staff, Exact: exact, Prefer: exact}
		if start.After(now) { // a running one isn't "in the past"
			q.Now = now
		}
		opt, err := e.Check(q, start, mo.occ)
		if err == nil {
			err = hasResources(opt, exact)
		}
		if err != nil {
			if future {
				failed(ib, ErrorCode(err))
				continue
			}
			res.HistoryOnly++ // a visit, not in the day plan
			plan = append(plan, planned{b: b, start: start, kind: "historyOnly", src: ib})
			continue
		}
		kind := "history"
		if future {
			kind = "upcoming"
			quote, err := e.QuoteAt(o, ib.Date, opt.Start, ib.Guests, d, engine.Selection{}, exact, opt.Allocations)
			if err == nil {
				b.Price, b.Lines, b.Selection = quote.Total, quote.Lines, quote.Selection
			}
			res.Upcoming++
		} else {
			res.History++
		}
		b.Start, b.End = opt.Start, opt.End
		mo.occ = append(mo.occ, opt.Allocations...)
		plan = append(plan, planned{b: b, allocs: opt.Allocations, q: q, start: start, future: future, kind: kind, src: ib})
	}

	if dry {
		r, err := s.ImportGuests(ctx, venueID, contacts, true)
		res.Guests = r
		return res, err
	}
	if _, running := s.importing.LoadOrStore(venueID, true); running {
		return res, ErrBusy
	}
	defer s.importing.Delete(venueID)
	defer s.guestsChanged(venueID)
	ctx = context.WithoutCancel(ctx)

	uncount := func(kind string) {
		switch kind {
		case "upcoming":
			res.Upcoming--
		case "history":
			res.History--
		case "historyOnly":
			res.HistoryOnly--
		case "cancelled":
			res.Cancelled--
		}
	}
	var written []store.Booking
	var mu sync.Mutex
	// over (and cancelled) ones: written as they are, several at a time;
	// the rest one by one, checked again under the venue's lock
	var history, upcoming []planned
	for _, p := range plan {
		if p.future && p.kind != "cancelled" {
			upcoming = append(upcoming, p)
		} else {
			history = append(history, p)
		}
	}
	for start := 0; start < len(history); start += importBatch {
		batch := history[start:min(start+importBatch, len(history))]
		endWrite, err := s.beginWrite(ctx, venueID)
		if err != nil {
			return res, err
		}
		var wg sync.WaitGroup
		var firstErr error
		sem := make(chan struct{}, importParallel)
		for _, p := range batch {
			wg.Add(1)
			sem <- struct{}{}
			go func(p planned) {
				defer func() { <-sem; wg.Done() }()
				err := s.writeImported(ctx, p)
				mu.Lock()
				defer mu.Unlock()
				switch {
				case errors.Is(err, errImported):
					uncount(p.kind)
					res.Existing++
				case err != nil:
					if firstErr == nil {
						firstErr = err
					}
				default:
					written = append(written, p.b)
				}
			}(p)
		}
		wg.Wait()
		endWrite()
		if firstErr != nil {
			return res, firstErr
		}
	}
	for _, p := range upcoming {
		err := s.bookImported(ctx, e, p)
		switch code := ErrorCode(err); {
		case err == nil:
			written = append(written, p.b)
		case errors.Is(err, errImported):
			uncount(p.kind)
			res.Existing++
		case code == "unavailable" || code == "in_past" || code == "busy":
			uncount(p.kind)
			failed(p.src, code)
		default:
			return res, err
		}
	}
	// verify after write: a guest deleted (GDPR) while the import ran
	if now, err := s.erasedKeys(ctx, venueID); err != nil {
		return res, err
	} else {
		for _, b := range written {
			if keys := guestKeys(b, cc); anyErased(now, keys) && !anyErased(erased, keys) {
				if err := s.anonymize(ctx, b); err != nil {
					return res, err
				}
			}
		}
	}
	r, err := s.importGuests(ctx, venueID, contacts, false, true)
	res.Guests = r
	return res, err
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// writeImported writes a past or cancelled booking (errImported: it was
// imported meanwhile). Allocations first under the booking's id: a
// failure in between leaves no booking without its place.
func (s *Service) writeImported(ctx context.Context, p planned) error {
	if _, err := s.Store.GetBooking(ctx, p.b.ID); err == nil {
		return errImported
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	var ids []string
	if len(p.allocs) > 0 {
		stamp := s.Now()
		as := make([]store.Allocation, len(p.allocs))
		for i, a := range p.allocs {
			as[i] = store.Allocation{ID: newID(), VenueID: p.b.VenueID, BookingID: p.b.ID, ResourceID: a.ResourceID,
				Start: a.Start, End: a.End, Units: a.Units, CreatedAt: stamp}
			ids = append(ids, as[i].ID)
		}
		if err := s.Store.InsertAllocations(ctx, as); err != nil {
			return err
		}
	}
	err := s.Store.InsertBooking(ctx, p.b)
	if err != nil && len(ids) > 0 { // only ours: the booking may be another import's
		_ = s.Store.DeleteAllocations(context.WithoutCancel(ctx), ids)
	}
	if errors.Is(err, store.ErrConflict) {
		return errImported
	}
	return err
}

// bookImported books a booking that isn't over yet like a staff booking:
// checked again against what is booked now, written, verified.
func (s *Service) bookImported(ctx context.Context, e *engine.Engine, p planned) error {
	endWrite, err := s.beginWrite(ctx, p.b.VenueID)
	if err != nil {
		return err
	}
	defer endWrite()
	unlock := s.lock(p.b.VenueID)
	defer unlock()
	from, to, err := dayRange(e, p.b.Date)
	if err != nil {
		return err
	}
	occ, err := s.occupancy(ctx, p.b.VenueID, from, to, "")
	if err != nil {
		return err
	}
	if p.start.After(s.Now()) {
		p.q.Now = s.Now()
	} else {
		p.q.Now = time.Time{} // running: not "in the past"
	}
	opt, err := e.Check(p.q, p.start, occ)
	if err == nil {
		err = hasResources(opt, p.q.Exact)
	}
	if err != nil {
		return err
	}
	b := p.b
	b.Start, b.End = opt.Start, opt.End
	if err := s.Store.InsertBooking(ctx, b); errors.Is(err, store.ErrConflict) {
		return errImported
	} else if err != nil {
		return err
	}
	if err := s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, nil, from, to); err != nil {
		s.rollback(ctx, b)
		return err
	}
	return nil
}
