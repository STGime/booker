package notify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// The price rows say what is counted and what one costs:
// "4 Personen × 7,50 € = 30,00 €", not "4 × Personen: 30,00 €".
func TestPriceLines(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	b := store.Booking{ID: "abcdef123456", Guests: 4, Status: store.Confirmed, Price: 3600,
		Start: time.Date(2026, 12, 14, 16, 0, 0, 0, berlin), End: time.Date(2026, 12, 14, 17, 0, 0, 0, berlin),
		Lines: []engine.Line{
			{Kind: "person", Quantity: 4, Unit: 750, Amount: 3000},
			{Kind: "addon", Name: engine.I18n{"de": "Schuhe", "en": "Shoes"}, Quantity: 1, Unit: 200, Amount: 200},
			{Kind: "booking", Quantity: 1, Unit: 400, Amount: 400},
			{Kind: "unit", Quantity: 2, Unit: 1500, Amount: 2400}, // not quantity × unit (e.g. per hour): no unit price
			{Kind: "person", Quantity: 1, Unit: 750, Amount: 750},
		}}
	v := engine.Venue{Name: "X", DefaultLang: "de"}
	cases := map[string][]string{
		"de": {"4 Personen × 7,50 € = 30,00 €", "Schuhe: 2,00 €", "Pro Buchung: 4,00 €", "2 Einheiten: 24,00 €", "1 Person × 7,50 € = 7,50 €"},
		"en": {"4 people × €7.50 = €30.00", "Shoes: €2.00", "Per booking: €4.00", "2 units: €24.00", "1 person × €7.50 = €7.50"},
		"fr": {"4 personnes × 7,50", "Par réservation : 4,00", "2 unités : 24,00", "1 personne × 7,50"},
	}
	for lang, want := range cases {
		text := notify.Render(v, berlin, b, "staff_new", lang, false).Text
		for _, w := range want {
			if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(text, " ", " "), " ", " "), w) {
				t.Errorf("%s: no %q in\n%s", lang, w, text)
			}
		}
		if strings.Contains(text, "4 × ") {
			t.Errorf("%s: old format in\n%s", lang, text)
		}
	}
}
