package engine

import "slices"

// AllLangs are the languages the product has texts for. Every language
// but English must be complete.
var AllLangs = []string{"en", "de", "fr"}

// Langs are the languages offered: AllLangs, without French unless it is
// switched on (SetFrench, the LANG_FR setting). Texts of every language
// are still loaded and stored; only the choice of a language goes by Langs.
var Langs = slices.Clone(AllLangs)

// SetFrench switches French on or off. Call it once at start-up.
func SetFrench(on bool) {
	Langs = slices.DeleteFunc(slices.Clone(AllLangs), func(l string) bool { return l == "fr" && !on })
}

// IsLang reports whether l is offered (one of Langs).
func IsLang(l string) bool { return slices.Contains(Langs, l) }

// KnownLang reports whether the product has texts in l (one of AllLangs),
// offered or not: stored texts in a switched-off language stay valid.
func KnownLang(l string) bool { return slices.Contains(AllLangs, l) }

// NormLang returns l when it is offered, else English.
func NormLang(l string) string {
	if IsLang(l) {
		return l
	}
	return "en"
}

// CommaDecimal reports whether the language writes 12,50 rather than 12.50.
func CommaDecimal(l string) bool { return l == "de" || l == "fr" }
