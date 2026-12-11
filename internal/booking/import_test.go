package booking_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
)

// The columns of CentralPlanner's contacts export ("Kontakte"), in its order.
var cpHead = []string{"CentralPlanner Kontakt ID", "Offizielle Anrede", "Formelle Anrede", "Informelle Anrede", "Anrede", "Titel",
	"Vorname", "Nachname", "Telefon", "Telefon (alternativ)", "E-Mail", "Firmenname", "Straße & Hausnummer", "Postleitzahl",
	"Stadt", "Land", "Bemerkung", "Geschlecht", "Schlagworte", "Newsletter", "Anzahl der Buchungen", "Erstellzeitpunkt", "Letzte Reservierung"}

// cpRow builds a row from column name → value.
func cpRow(v map[string]string) []string {
	r := make([]string, len(cpHead))
	for i, h := range cpHead {
		r[i] = v[h]
	}
	return r
}

func TestParseCentralPlanner(t *testing.T) {
	rows := [][]string{cpHead,
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "1", "Anrede": "Herr", "Titel": "Dr.", "Vorname": "David", "Nachname": "Bowie",
			"Telefon": "030 1234567", "Telefon (alternativ)": "0171 555 66", "E-Mail": " David@Example.com ", "Firmenname": "Kegelclub Nord",
			"Straße & Hausnummer": "Hauptstr. 1", "Postleitzahl": "10115", "Stadt": "Berlin", "Land": "Deutschland",
			"Bemerkung": "mag Bahn 3", "Geschlecht": "male", "Schlagworte": "VIP, Stammgast; #Firma, vip", "Newsletter": "Newsletter"}),
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "2", "Vorname": "Anna", "Geschlecht": "female", "E-Mail": "kaputt@", "Telefon": "abc", "Newsletter": "Kein Newsletter"}),
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "3", "Stadt": "Berlin"}), // neither name nor company
		{}, // an empty row at the end
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "4", "Firmenname": "Schule am See", "Geschlecht": "unknown"}),
	}
	cs, probs, err := booking.ParseCentralPlanner(rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 {
		t.Fatalf("contacts: %+v", cs)
	}
	want := store.GuestProfile{Salutation: "mr", Name: "Dr. David Bowie", Company: "Kegelclub Nord", Street: "Hauptstr. 1", Zip: "10115",
		City: "Berlin", Country: "Deutschland", Email: "David@Example.com", Phone: "030 1234567", Phone2: "0171 555 66", Tags: []string{"VIP", "Stammgast", "Firma"}}
	if c := cs[0]; !reflect.DeepEqual(c.Profile, want) || c.Note != "mag Bahn 3" || c.Row != 2 || c.SourceID != "1" || !c.Newsletter {
		t.Fatalf("first: %+v", c)
	}
	// a broken email or phone is left out (and reported), the rest imported
	if c := cs[1]; c.Profile.Name != "Anna" || c.Profile.Salutation != "ms" || c.Profile.Email != "" || c.Profile.Phone != "" || c.Newsletter {
		t.Fatalf("second: %+v", c)
	}
	if c := cs[2]; c.Profile.Company != "Schule am See" || c.Profile.Name != "" || c.Profile.Salutation != "" || c.Row != 6 {
		t.Fatalf("company: %+v", c)
	}
	wantProbs := []booking.ImportProblem{{Row: 3, Code: "invalid_email", Value: "kaputt@"}, {Row: 3, Code: "invalid_phone", Value: "abc"}, {Row: 4, Code: "no_name"}}
	if !reflect.DeepEqual(probs, wantProbs) {
		t.Fatalf("problems: %+v", probs)
	}

	// columns in another order are found by their headings
	swapped := [][]string{{"Nachname", "Vorname", "E-Mail"}, {"Bowie", "David", "d@example.com"}}
	if cs, _, err := booking.ParseCentralPlanner(swapped); err != nil || len(cs) != 1 || cs[0].Profile.Name != "David Bowie" {
		t.Fatalf("swapped: %+v %v", cs, err)
	}
	// anything else is refused
	for _, rows := range [][][]string{nil, {{"Name", "Email"}, {"x", "y"}}} {
		if _, _, err := booking.ParseCentralPlanner(rows); !errors.Is(err, booking.ErrNotContactExport) {
			t.Fatalf("%q: %v", rows, err)
		}
	}
	// a long broken email is reported once; tags beyond the limit are reported as such
	many := [][]string{{"Vorname", "E-Mail", "Schlagworte"}, {"Al", strings.Repeat("x", 100) + "@", "a,b,c,d,e,f,g,h,i,j,k"}}
	if _, probs, _ := booking.ParseCentralPlanner(many); len(probs) != 2 || probs[0].Code != "invalid_email" || probs[1].Code != "too_many_tags" || len([]rune(probs[0].Value)) > 41 {
		t.Fatalf("problems: %+v", probs)
	}
	// more rows than an import takes are refused before any work on them;
	// problems are reported up to a limit
	big := [][]string{{"Vorname", "E-Mail"}}
	for i := 0; i <= booking.MaxImportContacts; i++ {
		big = append(big, []string{"A", "kaputt@"})
	}
	if _, _, err := booking.ParseCentralPlanner(big); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("too many rows: %v", err)
	}
	if _, probs, _ := booking.ParseCentralPlanner(big[:1000]); len(probs) != 200 {
		t.Fatalf("problems: %d", len(probs))
	}
	// CentralPlanner's newsletter states: only a confirmed one is taken over
	states := [][]string{{"Vorname", "Newsletter"}, {"A", "Newsletter"}, {"B", "Kein Newsletter"}, {"C", "Abgemeldet"},
		{"D", "Warte auf Opt-in"}, {"E", "not_subscribed"}, {"F", "subscribed"}, {"G", "vielleicht"},
		{"H", "Abonniert: Nein"}, {"I", "Ehemals abonniert"}, {"J", "ja"}, {"K", "x"}, {"L", "confirmed: false"}}
	cs, probs, _ = booking.ParseCentralPlanner(states)
	var subscribed []string
	for _, c := range cs {
		if c.Newsletter {
			subscribed = append(subscribed, c.Profile.Name)
		}
	}
	if !reflect.DeepEqual(subscribed, []string{"A", "F"}) || len(probs) != 6 || probs[0].Code != "newsletter_unknown" || probs[0].Value != "vielleicht" {
		t.Fatalf("newsletter states: %v %+v", subscribed, probs)
	}
	// over-long values are cut and reported
	long := [][]string{{"Vorname", "Stadt", "Bemerkung"}, {"Al", strings.Repeat("x", 300), strings.Repeat("y", booking.MaxGuestNote+5)}}
	cs, probs, _ = booking.ParseCentralPlanner(long)
	if len([]rune(cs[0].Profile.City)) != booking.MaxProfileField || len([]rune(cs[0].Note)) != booking.MaxGuestNote || len(probs) != 2 || probs[0].Code != "too_long" {
		t.Fatalf("long: %+v %+v", cs, probs)
	}
}

func TestImportGuests(t *testing.T) {
	s, _, _ := setup(t)
	// a guest known from a booking, with a record staff keep
	b, _ := s.Book(ctx, venue, req("bowling", 4, 60, at(16, 0))) // stefan@example.com
	if _, err := s.SetGuestProfile(ctx, venue, b.GuestKey, store.GuestProfile{City: "Potsdam"}); err != nil {
		t.Fatal(err)
	}
	cs, _, err := booking.ParseCentralPlanner([][]string{cpHead,
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "1", "Vorname": "Stefan", "Nachname": "G", "E-Mail": "STEFAN@example.com",
			"Firmenname": "Eurobase", "Stadt": "Berlin", "Schlagworte": "Stammgast", "Bemerkung": "kommt oft"}),
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "2", "Vorname": "David", "Nachname": "Bowie", "Telefon": "030 1234567"}),
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "3", "Vorname": "Ohne", "Nachname": "Kontakt"}),
		// the same person twice in the export: one guest
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "4", "Vorname": "David", "Nachname": "Bowie", "Telefon": "+49 30 1234567", "Stadt": "London"}),
		cpRow(map[string]string{"CentralPlanner Kontakt ID": "5", "Vorname": "Newsletter", "E-Mail": "n@example.com", "Newsletter": "Newsletter"}),
	})
	if err != nil {
		t.Fatal(err)
	}

	// a dry run counts and writes nothing
	r, err := s.ImportGuests(ctx, venue, cs, true)
	if err != nil || r.Created != 3 || r.Updated != 1 || r.Unchanged != 0 || r.Newsletter != 1 {
		t.Fatalf("dry run: %+v %v", r, err)
	}
	if gs, _ := s.Guests(ctx, venue, "bowie", 0); len(gs) != 0 {
		t.Fatalf("dry run wrote: %+v", gs)
	}

	r, err = s.ImportGuests(ctx, venue, cs, false)
	if err != nil || r.Created != 3 || r.Updated != 1 || r.Unchanged != 0 {
		t.Fatalf("import: %+v %v", r, err)
	}
	// the guest from bookings keeps what staff entered and gets what was missing
	g, _, _ := s.GuestDetail(ctx, venue, b.GuestKey)
	if g.Profile.City != "Potsdam" || g.Company != "Eurobase" || g.Name != "Stefan G" || !reflect.DeepEqual(g.Tags, []string{"Stammgast"}) || g.Note != "kommt oft" || g.Profile.Manual {
		t.Fatalf("existing guest: %+v %+v", g, g.Profile)
	}
	// new guests are found like ones created by hand, and join their bookings later
	gs, _ := s.Guests(ctx, venue, "bowie", 0)
	if len(gs) != 1 || gs[0].Phone != "030 1234567" || gs[0].Profile.City != "London" || !gs[0].Profile.Manual {
		t.Fatalf("bowie: %+v", gs)
	}
	rq := staffReq("David", "", "+49 30 1234567", at(18, 0))
	if nb, err := s.Book(ctx, venue, rq); err != nil {
		t.Fatalf("booking: %v", err)
	} else if nb.GuestKey != gs[0].Key {
		t.Fatalf("booking key %s, guest %s", nb.GuestKey, gs[0].Key)
	}
	if gs, _ := s.Guests(ctx, venue, "ohne kontakt", 0); len(gs) != 1 {
		t.Fatalf("without contact: %+v", gs)
	}
	// a subscription confirmed in CentralPlanner is taken over as confirmed
	// (marked as such) and is in the subscriber export
	if r.Newsletter != 1 {
		t.Fatalf("newsletter count: %+v", r)
	}
	gs, _ = s.Guests(ctx, venue, "newsletter", 0)
	if c := gs[0].Profile.Newsletter; c == nil || c.Status != store.ConsentConfirmed || c.Source != "centralplanner" || c.Email != "n@example.com" || !strings.Contains(c.Text, "contact 5") {
		t.Fatalf("newsletter: %+v", c)
	}
	if subs, err := s.NewsletterSubscribers(ctx, venue); err != nil || len(subs) != 1 || subs[0].Email != "n@example.com" || subs[0].Source != "centralplanner" {
		t.Fatalf("subscribers: %+v %v", subs, err)
	}
	// once withdrawn here, a later import doesn't subscribe them again
	if _, err := s.WithdrawNewsletter(ctx, venue, gs[0].Key); err != nil {
		t.Fatal(err)
	}

	// importing the same file again changes nothing, and creates no twins
	r, err = s.ImportGuests(ctx, venue, cs, false)
	if err != nil || r.Created != 0 || r.Updated != 0 || r.Unchanged != 4 || r.Newsletter != 0 {
		t.Fatalf("again: %+v %v", r, err)
	}
	if gs, _ := s.Guests(ctx, venue, "ohne kontakt", 0); len(gs) != 1 {
		t.Fatalf("twin: %+v", gs)
	}
	if subs, _ := s.NewsletterSubscribers(ctx, venue); len(subs) != 0 {
		t.Fatalf("subscribed again: %+v", subs)
	}
	// nor when their record is gone: the opt-out log remembers the address
	if _, err := s.ForgetGuest(ctx, venue, gs[0].Key); err != nil {
		t.Fatal(err)
	}
	if r, _ := s.ImportGuests(ctx, venue, cs[4:], true); r.Newsletter != 0 || len(r.Problems) != 1 || r.Problems[0].Code != "erased" {
		t.Fatalf("after forget: %+v", r)
	}
	if g, _, _ := s.GuestDetail(ctx, venue, b.GuestKey); g.Note != "kommt oft" {
		t.Fatalf("note repeated: %q", g.Note)
	}
	// a guest whose data was deleted (GDPR) is not brought back by an old export
	bowie, _ := s.Guests(ctx, venue, "bowie", 0)
	if _, err := s.ForgetGuest(ctx, venue, bowie[0].Key); err == nil {
		t.Fatal("bowie has an upcoming booking")
	}
	ohne, _ := s.Guests(ctx, venue, "ohne kontakt", 0)
	if _, err := s.ForgetGuest(ctx, venue, ohne[0].Key); err != nil {
		t.Fatal(err)
	}
	r, err = s.ImportGuests(ctx, venue, cs, false)
	if err != nil || r.Created != 0 || len(r.Problems) != 2 || r.Problems[0].Code != "erased" || r.Problems[0].Row != 4 {
		t.Fatalf("erased: %+v %v", r, err)
	}
	if gs, _ := s.Guests(ctx, venue, "ohne kontakt", 0); len(gs) != 0 {
		t.Fatalf("brought back: %+v", gs)
	}
	if _, err := s.ImportGuests(ctx, venue, make([]booking.ImportContact, booking.MaxImportContacts+1), true); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("too many: %v", err)
	}
}

// UC: a French CentralPlanner export (French column headings) imports too.
func TestParseCentralPlannerFrench(t *testing.T) {
	rows := [][]string{
		{"ID du contact", "Civilité", "Prénom", "Nom", "Téléphone", "E-mail", "Entreprise", "Code postal", "Ville", "Pays", "Remarque", "Newsletter"},
		{"7", "Madame", "Camille", "Martin", "+33 1 23 45 67 89", "camille@example.fr", "", "75001", "Paris", "France", "table près de la piste", "Abonné"},
	}
	cs, _, err := booking.ParseCentralPlanner(rows)
	if err != nil || len(cs) != 1 {
		t.Fatalf("%v %+v", err, cs)
	}
	c := cs[0]
	if c.SourceID != "7" || c.Profile.Salutation != "ms" || c.Profile.Name != "Camille Martin" || c.Profile.Email != "camille@example.fr" ||
		c.Profile.City != "Paris" || c.Profile.Zip != "75001" || c.Note != "table près de la piste" || !c.Newsletter {
		t.Fatalf("%+v", c)
	}
}
