package engine_test

import (
	"testing"

	"github.com/STGime/booker/internal/engine"
)

func TestLangs(t *testing.T) {
	for in, want := range map[string]string{"en": "en", "de": "de", "fr": "fr", "": "en", "es": "en", "FR": "en"} {
		if got := engine.NormLang(in); got != want {
			t.Errorf("NormLang(%q) = %q, want %q", in, got, want)
		}
	}
	if !engine.CommaDecimal("fr") || engine.CommaDecimal("en") {
		t.Fatal("CommaDecimal")
	}
}
