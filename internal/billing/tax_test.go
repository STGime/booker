package billing_test

import (
	"testing"

	"github.com/STGime/booker/internal/billing"
)

func TestTax(t *testing.T) {
	off := billing.TaxConfig{}
	on := billing.TaxConfig{Enabled: true, SellerVATID: "EE102345678", RateBP: 2400}
	for name, c := range map[string]struct {
		cfg              billing.TaxConfig
		country, vatID   string
		vat, gross, rate int
		reverse          bool
		note             string
	}{
		"off":                         {off, "DE", "", 0, 2900, 0, false, "Not VAT-registered"},
		"Estonia":                     {on, "EE", "EE100000001", 696, 3596, 2400, false, ""},
		"no country: Estonian":        {on, "", "", 696, 3596, 2400, false, ""},
		"EU business":                 {on, "DE", "DE123456789", 0, 2900, 0, true, "Reverse charge"},
		"Greece (EL)":                 {on, "GR", "EL123456789", 0, 2900, 0, true, "Reverse charge"},
		"EU without a VAT ID":         {on, "DE", "", 696, 3596, 2400, false, ""},
		"VAT ID of another country":   {on, "DE", "FR12345678901", 696, 3596, 2400, false, ""},
		"country from the VAT ID":     {on, "", "ATU12345678", 0, 2900, 0, true, "Reverse charge"},
		"non-EU VAT prefix: Estonian": {on, "", "US12345678", 696, 3596, 2400, false, ""},
		"outside the EU":              {on, "CH", "CHE123456789", 0, 2900, 0, false, "Outside the scope"},
	} {
		l := c.cfg.For(2900, c.country, c.vatID)
		if l.Net != 2900 || l.VAT != c.vat || l.Gross != c.gross || l.RateBP != c.rate || l.ReverseCharge != c.reverse ||
			c.note != "" && !contains(l.Note, c.note) {
			t.Errorf("%s: %+v", name, l)
		}
	}
	for v, ok := range map[string]bool{"DE123456789": true, "de 123 456 789": true, "ATU12345678": true, "X1": false, "DE": false, "nope": false, "DEABCDEFGH": false, "DE1234": false, "IE1234567WA": true, "CHE123456789": true, "DE12345678901234567": false} {
		if billing.ValidVATID(v) != ok {
			t.Errorf("ValidVATID(%q) = %v", v, !ok)
		}
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || len(s) >= len(sub) && (s[:len(sub)] == sub || contains(s[1:], sub))
}
