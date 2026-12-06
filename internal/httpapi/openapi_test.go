package httpapi_test

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/STGime/booker/packages/brand"
)

// Every route of the API is documented in openapi.json and every documented
// route exists. (Regenerate with: python3 scripts/gen-openapi.py)
func TestOpenAPIMatchesRoutes(t *testing.T) {
	src, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`HandleFunc\("([A-Z]+) ([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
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
	for p, ops := range spec.Paths {
		for m := range ops {
			documented[m+" "+p] = true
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
