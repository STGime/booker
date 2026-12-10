package httpapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/packages/brand"
)

// Every route of the API is documented in openapi.json and every documented
// route exists. (Regenerate with: python3 scripts/gen-openapi.py)
func TestOpenAPIMatchesRoutes(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	cp, err := os.ReadFile("cpcompat.go") // the CentralPlanner-shaped routes
	if err != nil {
		t.Fatal(err)
	}
	src = append(src, cp...)
	routes := map[string]bool{}
	// registrations are lines "\tm.HandleFunc(\"METHOD /path\", …)" (comments don't count)
	for _, m := range regexp.MustCompile(`(?m)^\s*m\.HandleFunc\("([A-Z]+) ([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		routes[strings.ToLower(m[1])+" "+m[2]] = true
	}
	ts, _ := server(t)
	res, err := http.Get(ts.URL + "/v1/openapi.json")
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("serve: %v %v", err, res)
	}
	defer res.Body.Close()
	var spec struct {
		Info  struct{ Title string }
		Paths map[string]map[string]any
	}
	if err := json.NewDecoder(res.Body).Decode(&spec); err != nil {
		t.Fatal(err)
	}
	if spec.Info.Title != brand.Get().Name+" API" {
		t.Fatalf("title %q", spec.Info.Title)
	}
	documented := map[string]bool{}
	methods := map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true}
	for p, ops := range spec.Paths {
		for m := range ops {
			if methods[m] {
				if p == "/" {
					p = "/{$}" // the mux pattern for exactly "/"
				}
				documented[m+" "+p] = true
			}
		}
	}
	var missing, extra []string
	for r := range routes {
		if !documented[r] {
			missing = append(missing, r)
		}
	}
	for d := range documented {
		if !routes[d] {
			extra = append(extra, d)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing)+len(extra) > 0 {
		t.Fatalf("not documented: %v\ndocumented but no route: %v", missing, extra)
	}
}

// The documented request bodies decode into the API's real request types
// (which reject unknown fields), so a client built from the spec works.
func TestOpenAPIRequestSchemasMatchTypes(t *testing.T) {
	raw, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any
				AllOf      []struct {
					Ref        string `json:"$ref"`
					Properties map[string]any
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	props := func(name string) map[string]any {
		out := map[string]any{}
		sc := spec.Components.Schemas[name]
		for k := range sc.Properties {
			out[k] = nil
		}
		for _, part := range sc.AllOf {
			for k := range part.Properties {
				out[k] = nil
			}
			if part.Ref != "" {
				for k := range spec.Components.Schemas[strings.TrimPrefix(part.Ref, "#/components/schemas/")].Properties {
					out[k] = nil
				}
			}
		}
		if len(out) == 0 {
			t.Fatalf("schema %s has no properties", name)
		}
		return out
	}
	for name, target := range map[string]any{
		"BookingRequest": &booking.Request{}, "GuestBookingRequest": &booking.Request{}, "ChangeRequest": &booking.ChangeRequest{},
		"SeriesRequest": &booking.SeriesRequest{}, "BlockRequest": &booking.BlockRequest{},
	} {
		body, _ := json.Marshal(props(name)) // every documented field, as null
		d := json.NewDecoder(strings.NewReader(string(body)))
		d.DisallowUnknownFields()
		if err := d.Decode(target); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every documented admin operation refuses requests without the token.
func TestOpenAPIAdminRoutesNeedToken(t *testing.T) {
	raw, _ := os.ReadFile("openapi.json")
	var spec struct {
		Paths map[string]map[string]struct{ Security []map[string]any }
	}
	_ = json.Unmarshal(raw, &spec)
	ts, _ := server(t)
	n := 0
	for p, ops := range spec.Paths {
		for m, o := range ops {
			if len(o.Security) == 0 {
				continue
			}
			n++
			url := strings.NewReplacer("{venue}", "schwarzlicht-insel", "{id}", "x", "{key}", "0123456789abcdef01234567", "{att}", "x", "{name}", "x", "{user}", "x").Replace(p)
			req, _ := http.NewRequest(strings.ToUpper(m), ts.URL+url, strings.NewReader("{}"))
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 401 {
				t.Errorf("%s %s without token: %d", m, p, res.StatusCode)
			}
		}
	}
	if n < 15 {
		t.Fatalf("only %d admin operations documented", n)
	}
}
