package billing

import (
	"strings"
	"unicode"
)

// VAT on the subscriptions. Off (the default) while the company isn't
// VAT registered: prices are what's charged, the invoice says why there's
// no VAT. On (VAT_ENABLED with the company's VAT number): the tiers' prices
// are net and VAT is added by where the buyer is:
//   - Estonia, or no country given: Estonian VAT (RateBP);
//   - another EU country with a VAT number of that country: reverse
//     charge (no VAT, the buyer accounts for it);
//   - another EU country without one: Estonian VAT (below the EU-wide
//     €10,000 a year for sales to consumers; above it, the buyer
//     country's VAT through OSS — not done here);
//   - outside the EU: no VAT (outside the scope).
// VAT numbers are checked for their form only (VIES not asked).

// TaxConfig: whether VAT is charged, the company's VAT number and the
// Estonian rate in basis points (2400 = 24 %).
type TaxConfig struct {
	Enabled     bool
	SellerVATID string
	RateBP      int
}

// TaxLine is an amount split into net, VAT and gross.
type TaxLine struct {
	Net           int    `json:"net"`
	VAT           int    `json:"vat"`
	Gross         int    `json:"gross"`
	RateBP        int    `json:"rate"` // basis points
	ReverseCharge bool   `json:"reverseCharge,omitempty"`
	Note          string `json:"note,omitempty"` // printed on the invoice
}

// Notes on the invoice.
const (
	NoteReverseCharge = "Reverse charge: VAT to be accounted for by the recipient (Article 196, Council Directive 2006/112/EC)."
	NoteOutsideEU     = "Outside the scope of EU VAT: the place of supply is outside the EU."
)

var euCountries = map[string]bool{"AT": true, "BE": true, "BG": true, "CY": true, "CZ": true, "DE": true, "DK": true, "EE": true, "ES": true,
	"FI": true, "FR": true, "GR": true, "HR": true, "HU": true, "IE": true, "IT": true, "LT": true, "LU": true, "LV": true, "MT": true,
	"NL": true, "PL": true, "PT": true, "RO": true, "SE": true, "SI": true, "SK": true}

// NormVATID: upper case, no spaces, dots or dashes.
func NormVATID(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '.' || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, v)
}

// ValidVATID: a VAT number's form: two letters, then 6–13 letters and
// digits, at least two of them digits.
func ValidVATID(v string) bool {
	v = NormVATID(v)
	if len(v) < 8 || len(v) > 15 {
		return false
	}
	digits := 0
	for i, r := range v {
		switch {
		case i < 2 && (r < 'A' || r > 'Z'):
			return false
		case i >= 2 && r >= '0' && r <= '9':
			digits++
		case i >= 2 && (r < 'A' || r > 'Z'):
			return false
		}
	}
	return digits >= 2
}

// BillingCountries: the countries a venue's billing details may name (the
// EU and its neighbours; the admin app lists the same).
var BillingCountries = func() map[string]bool {
	m := map[string]bool{"CH": true, "GB": true, "IS": true, "LI": true, "NO": true, "US": true}
	for c := range euCountries {
		m[c] = true
	}
	return m
}()

// EUCountry: an EU member state (ISO code).
func EUCountry(c string) bool { return euCountries[c] }

// vatPrefix: the prefix of a country's VAT numbers (Greece: EL).
func vatPrefix(country string) string {
	if country == "GR" {
		return "EL"
	}
	return country
}

// For splits a net amount for a buyer in country (ISO code) with vatID.
func (c TaxConfig) For(net int, country, vatID string) TaxLine {
	if !c.Enabled {
		return TaxLine{Net: net, Gross: net, Note: SellerVATNote}
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	vatID = NormVATID(vatID)
	if country == "" && len(vatID) > 2 { // an EU VAT number says where
		if c := vatID[:2]; c == "EL" {
			country = "GR"
		} else if euCountries[c] {
			country = c
		}
	}
	switch {
	case country != "" && country != "EE" && !euCountries[country]:
		return TaxLine{Net: net, Gross: net, Note: NoteOutsideEU}
	case country != "" && country != "EE" && ValidVATID(vatID) && strings.HasPrefix(vatID, vatPrefix(country)):
		return TaxLine{Net: net, Gross: net, ReverseCharge: true, Note: NoteReverseCharge}
	}
	vat := (net*c.RateBP + 5000) / 10000
	return TaxLine{Net: net, VAT: vat, Gross: net + vat, RateBP: c.RateBP}
}

// countryNames: the billing countries in English (invoices).
var countryNames = map[string]string{"AT": "Austria", "BE": "Belgium", "BG": "Bulgaria", "HR": "Croatia", "CY": "Cyprus", "CZ": "Czechia",
	"DK": "Denmark", "EE": "Estonia", "FI": "Finland", "FR": "France", "DE": "Germany", "GR": "Greece", "HU": "Hungary", "IE": "Ireland",
	"IT": "Italy", "LV": "Latvia", "LT": "Lithuania", "LU": "Luxembourg", "MT": "Malta", "NL": "Netherlands", "PL": "Poland", "PT": "Portugal",
	"RO": "Romania", "SK": "Slovakia", "SI": "Slovenia", "ES": "Spain", "SE": "Sweden", "CH": "Switzerland", "GB": "United Kingdom",
	"IS": "Iceland", "LI": "Liechtenstein", "NO": "Norway", "US": "United States"}

// CountryName: a billing country's English name (the code if unknown).
func CountryName(code string) string {
	if n, ok := countryNames[code]; ok {
		return n
	}
	return code
}
