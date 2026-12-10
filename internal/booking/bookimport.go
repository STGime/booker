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
	"id":       {"id", "buchungs-id", "booking id", "reservierungs-id"},
	"date":     {"datum", "date"},
	"time":     {"uhrzeit", "zeit", "time"},
	"guests":   {"anzahl gäste", "gäste", "personen", "guests", "number of guests", "persons"},
	"duration": {"dauer in minuten", "dauer", "duration in minutes", "duration"},
	"area":     {"raum", "bereich", "area", "room"},
	"tables":   {"tisch", "tische", "table", "tables"},
	"note":     {"notiz", "note"},
	"status":   {"status"},
	"online":   {"webformular", "web form", "webform"},
	"deleted":  {"gelöscht?", "gelöscht", "deleted?", "deleted"},
	"first":    {"vorname", "first name"},
	"last":     {"nachname", "last name"},
	"title":    {"titel", "title"},
	"company":  {"firmenname", "company"},
	"phone":    {"telefon", "phone"},
	"email":    {"e-mail", "email"},
}

// cpStatus maps CentralPlanner's booking states (labels and API names).
func cpStatus(v string) string {
	v = strings.Join(strings.Fields(strings.ToLower(v)), " ")
	switch v {
	case "akzeptiert", "bestätigt", "accepted", "confirmed", "erschienen", "angekommen", "arrived", "abgeschlossen", "completed", "platziert", "seated":
		return "confirmed"
	case "angefragt", "anfrage", "offen", "neu", "unbestätigt", "requested", "request", "pending", "open", "new":
		return "requested"
	case "storniert", "abgesagt", "cancelled", "canceled", "gecancelt":
		return "cancelled"
	case "abgelehnt", "declined", "rejected":
		return "declined"
	case "nicht erschienen", "no-show", "no show", "noshow", "no_show":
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
	for _, need := range []string{"date", "time", "area"} {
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
	future bool
	src    ImportBooking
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
	cc := CountryCode(e.Venue().TimeZone)
	now := s.Now()
	failed := func(b ImportBooking, code string) {
		if len(res.Failed) < 1000 {
			h := int(b.Time)
			res.Failed = append(res.Failed, ImportFailure{Row: b.Row, SourceID: b.SourceID, Date: b.Date, Time: fmt.Sprintf("%02d:%02d", h/60, h%60),
				Name: b.Name, Area: b.Area, Guests: b.Guests, Code: code})
		}
	}

	// the day's occupancy, read once and grown by the file's own bookings
	occ := map[string][]engine.Allocation{}
	dayOcc := func(date string) ([]engine.Allocation, error) {
		if o, ok := occ[date]; ok {
			return o, nil
		}
		from, to, err := dayRange(e, date)
		if err != nil {
			return nil, err
		}
		o, err := s.occupancy(ctx, venueID, from, to, "")
		if err != nil {
			return nil, err
		}
		occ[date] = o
		return o, nil
	}
	// bookings imported before: read once for the file's dates
	have := map[string]bool{}
	if len(bs) > 0 {
		first, last := bs[0].Date, bs[0].Date
		for _, b := range bs {
			first, last = min(first, b.Date), max(last, b.Date)
		}
		from, _, err1 := dayRange(e, first)
		_, to, err2 := dayRange(e, last)
		if err1 == nil && err2 == nil {
			old, err := s.Store.Bookings(ctx, venueID, from, to)
			if err != nil {
				return res, err
			}
			for _, b := range old {
				have[b.ID] = true
			}
		}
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
		}
		o, _ := e.Offer(offerID)
		id := importBookingID(venueID, ib.SourceID)
		if seen[id] { // the same booking twice in the file
			continue
		}
		seen[id] = true
		if have[id] {
			res.Existing++
			continue
		}
		d := ib.Duration
		if d == 0 && len(o.Durations) > 0 {
			d = o.Durations[0]
		}
		day, err := time.ParseInLocation("2006-01-02", ib.Date, e.Location())
		if err != nil {
			failed(ib, "invalid_date")
			continue
		}
		start := day.Add(time.Duration(ib.Time) * time.Minute)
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
			Notes: ib.Note, Lang: e.Venue().DefaultLang, ManageToken: newID() + newID(), CreatedAt: now, Status: store.Confirmed}
		if b.Lang != "de" {
			b.Lang = "en"
		}
		b.GuestKey = GuestKey(b, cc)
		if erased[b.GuestKey] {
			failed(ib, "erased")
			continue
		}
		future := start.After(now)
		status := ib.Status
		if !future && status == "requested" { // never accepted
			status = "cancelled"
		}
		switch status {
		case "cancelled", "declined":
			b.Status = store.Cancelled
			if status == "declined" {
				b.Stage = store.StageDeclined
			}
			res.Cancelled++
			plan = append(plan, planned{b: b, start: start, src: ib})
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
		if future {
			q.Now = now
		}
		day0, err := dayOcc(ib.Date)
		if err != nil {
			return res, err
		}
		opt, err := e.Check(q, start, day0)
		if err == nil {
			err = hasResources(opt, exact)
		}
		if err != nil {
			if future {
				failed(ib, ErrorCode(err))
				continue
			}
			res.HistoryOnly++ // a visit, not in the day plan
			plan = append(plan, planned{b: b, start: start, src: ib})
			continue
		}
		if future {
			quote, err := e.QuoteBooked(o, ib.Guests, d, engine.Selection{}, exact, opt.Allocations)
			if err == nil {
				b.Price, b.Lines, b.Selection = quote.Total, quote.Lines, quote.Selection
			}
			res.Upcoming++
		} else {
			res.History++
		}
		b.Start, b.End = opt.Start, opt.End
		occ[ib.Date] = append(day0, opt.Allocations...)
		plan = append(plan, planned{b: b, allocs: opt.Allocations, q: q, start: start, future: future, src: ib})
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

	// past and cancelled ones: written as they are, several at a time;
	// upcoming ones: one by one, checked again under the venue's lock
	var history, upcoming []planned
	for _, p := range plan {
		if p.future {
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
		var mu sync.Mutex
		var firstErr error
		sem := make(chan struct{}, importParallel)
		for _, p := range batch {
			wg.Add(1)
			sem <- struct{}{}
			go func(p planned) {
				defer func() { <-sem; wg.Done() }()
				if err := s.writeImported(ctx, p); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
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
		if err := s.bookImported(ctx, e, p); err != nil {
			if code := ErrorCode(err); code == "unavailable" || code == "in_past" || code == "busy" {
				res.Upcoming--
				failed(p.src, code)
				continue
			}
			return res, err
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

// writeImported writes a past or cancelled booking (an existing id: it was
// imported meanwhile, nothing to do).
func (s *Service) writeImported(ctx context.Context, p planned) error {
	if err := s.Store.InsertBooking(ctx, p.b); errors.Is(err, store.ErrConflict) {
		return nil
	} else if err != nil {
		return err
	}
	if len(p.allocs) == 0 {
		return nil
	}
	stamp := s.Now()
	as := make([]store.Allocation, len(p.allocs))
	for i, a := range p.allocs {
		as[i] = store.Allocation{ID: newID(), VenueID: p.b.VenueID, BookingID: p.b.ID, ResourceID: a.ResourceID,
			Start: a.Start, End: a.End, Units: a.Units, CreatedAt: stamp}
	}
	return s.Store.InsertAllocations(ctx, as)
}

// bookImported books an upcoming booking like a staff booking: checked
// again against what is booked now, written, verified.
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
	p.q.Now = s.Now()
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
		return nil
	} else if err != nil {
		return err
	}
	if err := s.writeAllocations(ctx, e, b.VenueID, b.ID, "", opt.Allocations, nil, from, to); err != nil {
		s.rollback(ctx, b)
		return err
	}
	return nil
}
