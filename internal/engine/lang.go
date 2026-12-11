package engine

import "slices"

// Langs are the languages of the product: admin, widget, emails, guest
// texts. English is the default; every other language must be complete.
var Langs = []string{"en", "de", "fr"}

// IsLang reports whether l is one of Langs.
func IsLang(l string) bool { return slices.Contains(Langs, l) }

// NormLang returns l when it is supported, else English.
func NormLang(l string) string {
	if IsLang(l) {
		return l
	}
	return "en"
}

// CommaDecimal reports whether the language writes 12,50 rather than 12.50.
func CommaDecimal(l string) bool { return l == "de" || l == "fr" }
