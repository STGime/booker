package engine

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Everything shown is escaped where it is shown (admin, widget, emails,
// exports), so markup in text can't run anywhere. Text is still cleaned
// when it comes in, so what is stored is what people meant to type:
// markup tags, control characters, invisible characters and the Unicode
// controls that make text display in a different order than it is
// written (a classic for disguising names) are removed.

// tagRe: an HTML tag or comment (not a lone "<" as in "<3" or "5 < 6").
var tagRe = regexp.MustCompile(`<!--[\s\S]*?-->|</?[A-Za-z][A-Za-z0-9-]*(\s[^<>]*)?/?>`)

// invisible reports runes removed from text: controls other than line
// breaks and tabs, zero-width characters, and directional overrides.
func invisible(r rune) bool {
	switch {
	case r == '\n' || r == '\t':
		return false
	case unicode.IsControl(r):
		return true
	case r >= 0x200B && r <= 0x200D, r == 0x2060, r == 0xFEFF: // zero-width
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069: // embeddings, overrides, isolates
		return true
	}
	return false
}

func strip(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = tagRe.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == utf8.RuneError || invisible(r) {
			return -1
		}
		if r == '\t' {
			return ' '
		}
		return r
	}, s)
}

// CleanLine: one line of text (a name, a phone number, a tag), spaces
// collapsed.
func CleanLine(s string) string {
	return strings.Join(strings.Fields(strip(s)), " ")
}

// CleanText: text that may have several lines (notes); line ends trimmed,
// at most one empty line in a row.
func CleanText(s string) string {
	lines := strings.Split(strip(s), "\n")
	var out []string
	blank := 0
	for _, l := range lines {
		l = strings.TrimRightFunc(strings.TrimLeft(l, " "), unicode.IsSpace)
		if l == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

var phoneRe = regexp.MustCompile(`^\+?[0-9 ()./-]+$`)

// ValidPhone: a phone number as people write it: digits with spaces and
// ( ) - / . between them, a + only in front; 3 to 20 digits.
func ValidPhone(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) > 40 || !phoneRe.MatchString(s) {
		return false
	}
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n >= 3 && n <= 20
}
