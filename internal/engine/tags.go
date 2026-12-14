package engine

import (
	"strings"
	"unicode/utf8"
)

// Limits of the venue's own guest tags.
const (
	MaxVenueTags = 200
	MaxTagLen    = 30
)

func (v *Venue) validateGuestTags() error {
	if len(v.GuestTags) > MaxVenueTags {
		return cfgErr("guest_tags", A{"max": MaxVenueTags, "len": MaxTagLen})
	}
	seen := map[string]bool{}
	for _, t := range v.GuestTags {
		k := strings.ToLower(t)
		if t == "" || t != CleanLine(t) || utf8.RuneCountInString(t) > MaxTagLen || strings.ContainsAny(t, ",#") || seen[k] {
			return cfgErr("guest_tags", A{"max": MaxVenueTags, "len": MaxTagLen})
		}
		seen[k] = true
	}
	return nil
}
