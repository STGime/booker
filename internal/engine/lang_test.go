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

func TestSetFrench(t *testing.T) {
	t.Cleanup(func() { engine.SetFrench(true) })
	engine.SetFrench(false)
	if engine.IsLang("fr") || engine.NormLang("fr") != "en" || !engine.KnownLang("fr") || len(engine.Langs) != 2 {
		t.Fatalf("off: Langs %v", engine.Langs)
	}
	engine.SetFrench(true)
	if !engine.IsLang("fr") || engine.NormLang("fr") != "fr" || len(engine.AllLangs) != 3 {
		t.Fatalf("on: Langs %v", engine.Langs)
	}
}
