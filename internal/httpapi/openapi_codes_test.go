package httpapi

import (
	"encoding/json"
	"slices"
	"testing"
)

// Every error code the API can send is listed in the spec's Error enum (so
// clients can translate all of them).
func TestOpenAPIErrorCodes(t *testing.T) {
	var spec struct {
		Components struct {
			Schemas struct {
				Error struct {
					Properties struct {
						Error struct{ Enum []string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(openapiTemplate, &spec); err != nil {
		t.Fatal(err)
	}
	enum := spec.Components.Schemas.Error.Properties.Error.Enum
	codes := []string{"unauthorized", "rate_limited", "invalid_config", "config_conflict", "block_overlap", "internal"}
	for c := range statusOf {
		codes = append(codes, c)
	}
	for _, c := range codes {
		if !slices.Contains(enum, c) {
			t.Errorf("error code %q not in the spec", c)
		}
	}
}
