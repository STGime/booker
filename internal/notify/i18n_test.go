package notify_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
)

var placeholder = regexp.MustCompile(`\{[a-z_A-Z0-9]+\}`)

// flatten turns nested JSON into path → text.
func flatten(prefix string, v any, out map[string]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			flatten(prefix+"/"+k, c, out)
		}
	case []any:
		for i, c := range x {
			flatten(fmt.Sprintf("%s/%d", prefix, i), c, out)
		}
	case string:
		out[prefix] = x
	}
}

func readJSON(t *testing.T, path string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	out := map[string]string{}
	flatten("", v, out)
	return out
}

func sameKeys(t *testing.T, name string, en, other map[string]string) {
	t.Helper()
	for k, s := range en {
		o, ok := other[k]
		if !ok || o == "" {
			t.Errorf("%s: %s missing", name, k)
			continue
		}
		a, b := placeholder.FindAllString(s, -1), placeholder.FindAllString(o, -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(slices.Compact(a), slices.Compact(b)) {
			t.Errorf("%s: %s placeholders %v, want %v", name, k, b, a)
		}
	}
	for k := range other {
		if _, ok := en[k]; !ok {
			t.Errorf("%s: %s not in English", name, k)
		}
	}
}

// UC: every language is complete, with the same placeholders as English
// (emails, waiting list, exports, newsletter pages).
func TestTranslationsComplete(t *testing.T) {
	for _, l := range engine.Langs[1:] {
		for _, f := range []string{"i18n/%s.json", "../waitlist/i18n/%s.json", "../booking/i18n/export.%s.json"} {
			sameKeys(t, fmt.Sprintf(f, l), readJSON(t, fmt.Sprintf(f, "en")), readJSON(t, fmt.Sprintf(f, l)))
		}
		for _, f := range []string{"../httpapi/i18n/newsletter.json", "../engine/i18n/newsletter.json"} {
			all := readJSON(t, f)
			en, other := map[string]string{}, map[string]string{}
			for k, s := range all {
				switch {
				case k == "/en" || len(k) > 4 && k[:4] == "/en/":
					en[k[3:]] = s
				case k == "/"+l || len(k) > 4 && k[:4] == "/"+l+"/":
					other[k[3:]] = s
				}
			}
			sameKeys(t, f+" "+l, en, other)
		}
	}
}

func TestLangFrenchOff(t *testing.T) {
	t.Cleanup(func() { engine.SetFrench(true) })
	engine.SetFrench(false)
	if got := notify.Lang("fr", "de"); got != "de" {
		t.Fatalf("Lang(fr, de) with French off = %q, want de", got)
	}
	if got := notify.Lang("fr", "fr"); got != "en" {
		t.Fatalf("Lang(fr, fr) with French off = %q, want en", got)
	}
	engine.SetFrench(true)
	if got := notify.Lang("fr", "de"); got != "fr" {
		t.Fatalf("Lang(fr, de) with French on = %q, want fr", got)
	}
}
