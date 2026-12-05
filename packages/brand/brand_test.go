package brand

import "testing"

func TestEmbeddedBrandIsValid(t *testing.T) {
	b := Get()
	if b.Name == "" || b.Slug == "" {
		t.Fatalf("brand incomplete: %+v", b)
	}
}

func TestParseRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"no name":     `{"slug":"x","widgetTag":"x-y","domain":"d"}`,
		"bad slug":    `{"name":"N","slug":"Bad Slug","widgetTag":"x-y","domain":"d"}`,
		"tag no dash": `{"name":"N","slug":"x","widgetTag":"booking","domain":"d"}`,
		"no domain":   `{"name":"N","slug":"x","widgetTag":"x-y"}`,
		"not json":    `{`,
	}
	for name, in := range cases {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
