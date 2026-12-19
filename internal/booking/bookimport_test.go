package booking_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

// The columns of CentralPlanner's bookings export, in its order.
var cpBookHead = []string{"ID", "Datum", "Uhrzeit", "Anzahl Gäste", "Dauer in Minuten", "Raum", "Tisch", "Notiz", "Geschlecht", "Titel",
	"Vorname", "Nachname", "Firmenname", "Telefon", "Telefon (alternativ)", "E-Mail", "Straße & Hausnummer", "Postleitzahl", "Stadt", "Land",
	"Bemerkung", "Schlagworte", "Newsletter", "Anzahl der Buchungen", "Letzte Reservierung", "Reservierungsbestätigungen und Erinnerungen",
	"Tagesnotiz", "Status", "Webformular", "Erstellzeitpunkt", "gelöscht?"}

func cpBook(v map[string]string) []string {
	r := make([]string, len(cpBookHead))
	for i, h := range cpBookHead {
		r[i] = v[h]
	}
	return r
}

func TestParseCentralPlannerBookings(t *testing.T) {
	rows := [][]string{cpBookHead,
		cpBook(map[string]string{"ID": "36036487", "Datum": "10.12.2026", "Uhrzeit": "13:30", "Anzahl Gäste": "3", "Dauer in Minuten": "120",
			"Raum": "Allgemein", "Tisch": "3, 4", "Notiz": "Italian wines only!", "Vorname": "Luris", "Nachname": "Bluff", "Telefon": "12345678",
			"Bemerkung": "Stammgast", "Status": "akzeptiert", "Webformular": "nein", "gelöscht?": "nein"}),
		cpBook(map[string]string{"ID": "2", "Datum": "11.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "6", "Raum": "Bowling",
			"Firmenname": "Kegelclub", "Status": "storniert", "Webformular": "ja", "gelöscht?": "ja"}),
		cpBook(map[string]string{"ID": "3", "Datum": "31.02.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "2", "Raum": "Bowling", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "4", "Datum": "12.12.2026", "Uhrzeit": "25:00", "Anzahl Gäste": "2", "Raum": "Bowling", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "5", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "zwei", "Raum": "Bowling", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "6", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "2", "Raum": "Bowling", "Status": "irgendwas"}),
		cpBook(map[string]string{"ID": "7", "Datum": "12.12.2026", "Uhrzeit": "19:00", "Anzahl Gäste": "2", "Raum": "Bowling", "Status": "Nicht erschienen"}),
		cpBook(map[string]string{"Datum": "12.12.2026", "Uhrzeit": "19:00", "Anzahl Gäste": "2", "Raum": "Bowling", "Status": "akzeptiert"}),
	}
	bs, bad, err := booking.ParseCentralPlannerBookings(rows)
	if err != nil {
		t.Fatal(err)
	}
	want := booking.ImportBooking{Row: 2, SourceID: "36036487", Date: "2026-12-10", Time: 13*60 + 30, Guests: 3, Duration: 120, Area: "Allgemein",
		Tables: []string{"3", "4"}, Note: "Italian wines only!", Status: "confirmed", Name: "Luris Bluff", Phone: "12345678"}
	if len(bs) != 3 || !reflect.DeepEqual(bs[0], want) {
		t.Fatalf("first: %+v", bs)
	}
	if b := bs[1]; b.Name != "Kegelclub" || b.Status != "cancelled" || !b.Online || !b.Deleted || b.Duration != 0 {
		t.Fatalf("second: %+v", b)
	}
	if bs[2].Status != "no_show" {
		t.Fatalf("no-show: %+v", bs[2])
	}
	var codes []string
	for _, f := range bad {
		codes = append(codes, f.Code)
	}
	if !reflect.DeepEqual(codes, []string{"invalid_date", "invalid_time", "invalid_guests", "unknown_status", "no_id"}) {
		t.Fatalf("bad rows: %+v", bad)
	}
	// the contacts in the rows: those with email or phone, the remark as note (not the booking note)
	cs := booking.ImportContactsFromBookings(rows)
	if len(cs) != 1 || cs[0].Profile.Name != "Luris Bluff" || cs[0].Note != "Stammgast" {
		t.Fatalf("contacts: %+v", cs)
	}
	if _, _, err := booking.ParseCentralPlannerBookings(cpHeadOnly()); !errors.Is(err, booking.ErrNotBookingExport) {
		t.Fatalf("contacts file: %v", err)
	}
}

func cpHeadOnly() [][]string { return [][]string{cpHead, cpRow(map[string]string{"Vorname": "A"})} }

func TestImportBookings(t *testing.T) {
	s, mem, clk := setup(t) // now: Fri 2026-12-04 10:00
	// already booked: lane 1 on Sat 16:00
	if _, err := s.Book(ctx, venue, req("bowling", 4, 60, at(16, 0))); err != nil {
		t.Fatal(err)
	}
	rows := [][]string{cpBookHead,
		// upcoming, on CP table "1" = lane 1: taken → fails; the others fit
		cpBook(map[string]string{"ID": "1", "Datum": "05.12.2026", "Uhrzeit": "16:00", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Tisch": "1", "Vorname": "Anna", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "2", "Datum": "05.12.2026", "Uhrzeit": "17:00", "Anzahl Gäste": "4", "Dauer in Minuten": "120", "Raum": "Bahnen", "Tisch": "2", "Vorname": "Ben", "E-Mail": "ben@example.com", "Firmenname": "Bens Firma", "Notiz": "Geburtstag", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "3", "Datum": "05.12.2026", "Uhrzeit": "17:00", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Tisch": "2", "Vorname": "Cleo", "Status": "akzeptiert"}), // the file's own booking 2 has lane 2
		cpBook(map[string]string{"ID": "4", "Datum": "05.12.2026", "Uhrzeit": "17:30", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Vorname": "Dora", "Status": "akzeptiert"}),               // off the hour grid
		cpBook(map[string]string{"ID": "5", "Datum": "06.12.2026", "Uhrzeit": "15:00", "Anzahl Gäste": "2", "Dauer in Minuten": "45", "Raum": "Golf", "Vorname": "Emil", "Status": "angefragt"}),
		cpBook(map[string]string{"ID": "6", "Datum": "06.12.2026", "Uhrzeit": "15:00", "Anzahl Gäste": "2", "Raum": "Bahnen", "Vorname": "Fritz", "Status": "storniert"}),
		cpBook(map[string]string{"ID": "7", "Datum": "06.12.2026", "Uhrzeit": "15:00", "Anzahl Gäste": "2", "Raum": "Bar", "Vorname": "Gina", "Status": "akzeptiert"}),       // skipped area
		cpBook(map[string]string{"ID": "8", "Datum": "06.12.2026", "Uhrzeit": "15:00", "Anzahl Gäste": "2", "Raum": "Unbekannt", "Vorname": "Hans", "Status": "akzeptiert"}), // not mapped
		// past: fits (in the day plan), doesn't fit (closed at 9:00: a visit only), a no-show, a deleted one
		cpBook(map[string]string{"ID": "9", "Datum": "28.11.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Tisch": "3", "Vorname": "Ben", "E-Mail": "ben@example.com", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "10", "Datum": "28.11.2026", "Uhrzeit": "09:00", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Vorname": "Ben", "E-Mail": "ben@example.com", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "11", "Datum": "29.11.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "4", "Dauer in Minuten": "60", "Raum": "Bahnen", "Vorname": "Ida", "Status": "nicht erschienen"}),
		cpBook(map[string]string{"ID": "12", "Datum": "29.11.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "4", "Raum": "Bahnen", "Vorname": "Jo", "Status": "akzeptiert", "gelöscht?": "ja"}),
	}
	bs, bad, err := booking.ParseCentralPlannerBookings(rows)
	if err != nil || len(bad) != 0 {
		t.Fatal(err, bad)
	}
	scan, err := s.ScanBookingImport(ctx, venue, bs)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Areas) != 4 || len(scan.Tables) != 3 || scan.Tables[0] != (booking.ImportName{Name: "1", Bookings: 1, Suggest: "lane-1"}) {
		t.Fatalf("scan: %+v", scan)
	}
	m := booking.ImportMapping{Areas: map[string]string{"Bahnen": "bowling", "Golf": "minigolf", "Bar": ""}, Tables: map[string]string{"1": "lane-1", "2": "lane-2", "3": "lane-3"}}
	contacts := booking.ImportContactsFromBookings(rows)

	dry, err := s.ImportBookings(ctx, venue, bs, m, contacts, true)
	if err != nil {
		t.Fatal(err)
	}
	failedCodes := func(r booking.BookingImportResult) map[string]string {
		out := map[string]string{}
		for _, f := range r.Failed {
			out[f.SourceID] = f.Code
		}
		return out
	}
	wantFailed := map[string]string{"1": "unavailable", "3": "unavailable", "4": "unavailable", "8": "unmapped_area"}
	if dry.Upcoming != 2 || dry.History != 2 || dry.HistoryOnly != 1 || dry.Cancelled != 1 || dry.Skipped != 2 || !reflect.DeepEqual(failedCodes(dry), wantFailed) {
		t.Fatalf("dry run: %+v", dry)
	}
	if all, _ := mem.Bookings(ctx, venue, at(0, 0).AddDate(0, 0, -30), at(0, 0).AddDate(0, 0, 30)); len(all) != 1 {
		t.Fatalf("dry run wrote: %d bookings", len(all))
	}

	r, err := s.ImportBookings(ctx, venue, bs, m, contacts, false)
	if err != nil || r.Upcoming != 2 || r.History != 2 || r.HistoryOnly != 1 || r.Cancelled != 1 || !reflect.DeepEqual(failedCodes(r), wantFailed) {
		t.Fatalf("import: %+v %v", r, err)
	}
	gs, _ := s.Guests(ctx, venue, "ben@example.com", 0)
	if len(gs) != 1 || gs[0].Upcoming != 1 || gs[0].Visits != 2 || gs[0].Company != "Bens Firma" {
		t.Fatalf("ben: %+v", gs)
	}
	_, ben, _ := s.GuestDetail(ctx, venue, gs[0].Key)
	var upcoming store.Booking
	for _, b := range ben {
		if b.Date == "2026-12-05" {
			upcoming = b
		}
	}
	if upcoming.Notes != "Geburtstag" || upcoming.Status != store.Confirmed || upcoming.Price == 0 || upcoming.End.Sub(upcoming.Start) != 2*time.Hour {
		t.Fatalf("upcoming: %+v", upcoming)
	}
	as, _ := mem.Allocations(ctx, venue, upcoming.Start, upcoming.End)
	onLane2 := false
	for _, a := range as {
		onLane2 = onLane2 || a.BookingID == upcoming.ID && a.ResourceID == "lane-2"
	}
	if !onLane2 {
		t.Fatalf("not on lane 2: %+v", as)
	}
	sat := func(id string) store.Booking {
		t.Helper()
		all, _ := mem.Bookings(ctx, venue, at(0, 0).AddDate(0, 0, -30), at(0, 0).AddDate(0, 0, 30))
		for _, b := range all {
			if b.Name == id {
				return b
			}
		}
		t.Fatalf("no booking of %s", id)
		return store.Booking{}
	}
	if b := sat("Emil"); b.Status != store.Requested {
		t.Errorf("request: %+v", b)
	}
	if b := sat("Fritz"); b.Status != store.Cancelled {
		t.Errorf("cancelled: %+v", b)
	}
	if b := sat("Ida"); b.Stage != store.StageNoShow {
		t.Errorf("no-show: %+v", b)
	}

	// again: nothing twice
	r, err = s.ImportBookings(ctx, venue, bs, m, contacts, false)
	if err != nil || r.Existing != 6 || r.Upcoming != 0 || r.History != 0 || r.HistoryOnly != 0 || r.Cancelled != 0 {
		t.Fatalf("again: %+v %v", r, err)
	}
	// a guest deleted here (by their phone key) isn't brought back by a row
	// that also has their email
	rq := staffReq("Kurt", "", "030 7654321", at(18, 0))
	kb, err := s.Book(ctx, venue, rq)
	if err != nil {
		t.Fatal(err)
	}
	_ = kb
	clk.set(time.Date(2026, 12, 6, 12, 0, 0, 0, berlin)) // after his booking: he can be deleted
	if _, err := s.ForgetGuest(ctx, venue, kb.GuestKey); err != nil {
		t.Fatal(err)
	}
	more, _, _ := booking.ParseCentralPlannerBookings([][]string{cpBookHead,
		cpBook(map[string]string{"ID": "20", "Datum": "20.12.2026", "Uhrzeit": "16:00", "Anzahl Gäste": "2", "Dauer in Minuten": "60", "Raum": "Bahnen", "Vorname": "Kurt", "E-Mail": "kurt@example.com", "Telefon": "+49 30 7654321", "Status": "akzeptiert"}),
		// too far back and too far ahead
		cpBook(map[string]string{"ID": "21", "Datum": "01.01.1990", "Uhrzeit": "16:00", "Anzahl Gäste": "2", "Raum": "Bahnen", "Vorname": "Alt", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "22", "Datum": "01.01.2035", "Uhrzeit": "16:00", "Anzahl Gäste": "2", "Raum": "Bahnen", "Vorname": "Neu", "Status": "akzeptiert"}),
	})
	r, err = s.ImportBookings(ctx, venue, more, m, nil, false)
	if err != nil || r.Upcoming != 0 || !reflect.DeepEqual(failedCodes(r), map[string]string{"20": "erased", "21": "out_of_range", "22": "out_of_range"}) {
		t.Fatalf("erased/out of range: %+v %v", r, err)
	}
	// a mapping to an offer or resource that doesn't exist is refused
	if _, err := s.ImportBookings(ctx, venue, bs, booking.ImportMapping{Areas: map[string]string{"Bahnen": "nope"}}, nil, true); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("bad mapping: %v", err)
	}
}

// On the days the clocks change, a booking keeps its wall-clock time; one
// running right now is booked like an upcoming one (checked, on the lock).
func TestImportBookingsClockChangeAndRunning(t *testing.T) {
	s, mem, clk := setup(t)
	clk.set(time.Date(2027, 3, 20, 12, 0, 0, 0, berlin))
	bs, _, _ := booking.ParseCentralPlannerBookings([][]string{cpBookHead,
		cpBook(map[string]string{"ID": "1", "Datum": "28.03.2027", "Uhrzeit": "18:00", "Anzahl Gäste": "2", "Dauer in Minuten": "60", "Raum": "B", "Vorname": "Spring", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "2", "Datum": "31.10.2027", "Uhrzeit": "18:00", "Anzahl Gäste": "2", "Dauer in Minuten": "60", "Raum": "B", "Vorname": "Autumn", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "3", "Datum": "20.03.2027", "Uhrzeit": "11:00", "Anzahl Gäste": "2", "Dauer in Minuten": "120", "Raum": "B", "Tisch": "1", "Vorname": "Now", "Status": "akzeptiert"}),
	})
	m := booking.ImportMapping{Areas: map[string]string{"B": "bowling"}, Tables: map[string]string{"1": "lane-1"}}
	r, err := s.ImportBookings(ctx, venue, bs, m, nil, false)
	if err != nil || r.Upcoming != 3 || len(r.Failed) != 0 {
		t.Fatalf("import: %+v %v", r, err)
	}
	all, _ := mem.Bookings(ctx, venue, time.Date(2027, 3, 1, 0, 0, 0, 0, berlin), time.Date(2027, 11, 30, 0, 0, 0, 0, berlin))
	for _, b := range all {
		if h := b.Start.In(berlin).Hour(); b.Name != "Now" && h != 18 {
			t.Errorf("%s at %s", b.Name, b.Start.In(berlin))
		}
	}
	// the running one holds lane 1: a staff booking on it now fails
	rq := staffReq("Walk-in", "", "", time.Date(2027, 3, 20, 12, 0, 0, 0, berlin))
	rq.Resources = []string{"lane-1"}
	if _, err := s.Book(ctx, venue, rq); err == nil {
		t.Fatal("lane 1 booked twice")
	}
}

// "Bahn 3" is lane 3, "Tisch 3" is party table T3: the word picks the
// kind of resource when the number alone matches several.
func TestScanSuggestsTablesByWordAndNumber(t *testing.T) {
	s, _, _ := setup(t)
	rows := [][]string{cpBookHead,
		cpBook(map[string]string{"ID": "1", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "4", "Raum": "Bowling", "Tisch": "Bahn 3, Bahn 4", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "2", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "8", "Raum": "Partyraum", "Tisch": "Tisch 3", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "3", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "8", "Raum": "Partyraum", "Tisch": "Tisch 7", "Status": "akzeptiert"}),
		cpBook(map[string]string{"ID": "4", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "8", "Raum": "Bowling", "Tisch": "Bahn 7", "Status": "akzeptiert"}), // no lane 7
		cpBook(map[string]string{"ID": "5", "Datum": "12.12.2026", "Uhrzeit": "18:00", "Anzahl Gäste": "8", "Raum": "Bowling", "Tisch": "5", "Status": "akzeptiert"}),      // the lane named "5"
	}
	bs, _, err := booking.ParseCentralPlannerBookings(rows)
	if err != nil {
		t.Fatal(err)
	}
	scan, err := s.ScanBookingImport(ctx, venue, bs)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, x := range scan.Tables {
		got[x.Name] = x.Suggest
	}
	want := map[string]string{"Bahn 3": "lane-3", "Bahn 4": "lane-4", "Tisch 3": "table-3", "Tisch 7": "table-7", "Bahn 7": "", "5": "lane-5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("suggestions: %v, want %v", got, want)
	}
}
