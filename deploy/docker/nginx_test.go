package docker

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Secrets travel in some query strings (sign-in links, the waiting-list
// confirmation, Mollie's sign-in code, CentralPlanner-style ?apikey=): the
// web container's access log must not write queries or referrers.
func TestAccessLogHasNoQueries(t *testing.T) {
	b, err := os.ReadFile("web.nginx.conf.template")
	if err != nil {
		t.Fatal(err)
	}
	conf := string(b)
	m := regexp.MustCompile(`(?s)log_format noquery (.*?);`).FindStringSubmatch(conf)
	if m == nil {
		t.Fatal("no log_format noquery")
	}
	for _, v := range []string{"$request ", "$request\"", "$request_uri", "$args", "$query_string", "$http_referer", "$is_args"} {
		if strings.Contains(m[1], v) {
			t.Errorf("the access log writes %s", v)
		}
	}
	for _, l := range regexp.MustCompile(`(?m)^\s*access_log\s+([^;]+);`).FindAllStringSubmatch(conf, -1) {
		if l[1] != "off" && !strings.HasSuffix(strings.TrimSpace(l[1]), " noquery") {
			t.Errorf("access_log %s doesn't use noquery", l[1])
		}
	}
	if !strings.Contains(conf, "access_log /dev/stdout noquery;") {
		t.Error("server has no access_log with noquery")
	}
}
