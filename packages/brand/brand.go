// Package brand is the single source of truth for the product name and
// everything derived from it. The product name is not decided yet: change
// brand.json, never hard-code a name anywhere else.
package brand

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
)

//go:embed brand.json
var raw []byte

// Brand holds the naming and identity values of the product.
type Brand struct {
	Placeholder   bool              `json:"placeholder"`
	Name          string            `json:"name"`
	Slug          string            `json:"slug"`
	Domain        string            `json:"domain"`
	SupportEmail  string            `json:"supportEmail"`
	MailFromName  string            `json:"mailFromName"`
	WidgetTag     string            `json:"widgetTag"`
	StoragePrefix string            `json:"storagePrefix"`
	APIKeyPrefix  string            `json:"apiKeyPrefix"`
	Colors        map[string]string `json:"colors"`
}

var (
	slugRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	// Custom element names must contain a hyphen and be lowercase.
	tagRe = regexp.MustCompile(`^[a-z][a-z0-9]*-[a-z0-9-]+$`)
)

// Parse decodes and validates brand JSON.
func Parse(b []byte) (Brand, error) {
	var br Brand
	if err := json.Unmarshal(b, &br); err != nil {
		return br, fmt.Errorf("brand: %w", err)
	}
	switch {
	case br.Name == "":
		return br, fmt.Errorf("brand: name is required")
	case !slugRe.MatchString(br.Slug):
		return br, fmt.Errorf("brand: slug %q must be lowercase letters, digits, hyphens", br.Slug)
	case !tagRe.MatchString(br.WidgetTag):
		return br, fmt.Errorf("brand: widgetTag %q is not a valid custom element name", br.WidgetTag)
	case br.Domain == "":
		return br, fmt.Errorf("brand: domain is required")
	}
	return br, nil
}

// Get returns the embedded brand. It panics on an invalid brand.json, which
// the tests catch before any build ships.
func Get() Brand {
	br, err := Parse(raw)
	if err != nil {
		panic(err)
	}
	return br
}
