package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

func bookingPageServer(t *testing.T, cfg httpapi.Config, mut func(*engine.Venue)) *httptest.Server {
	t.Helper()
	svc := booking.New(store.NewMemory())
	svc.Now = func() time.Time { return time.Date(2026, 12, 1, 10, 0, 0, 0, berlin) }
	v := fixture.Schwarzlicht()
	if mut != nil {
		mut(&v)
	}
	if err := httpapi.Seed(context.Background(), svc, v); err != nil {
		t.Fatal(err)
	}
	cfg.AdminToken = "secret"
	ts := httptest.NewServer(httpapi.New(svc, cfg))
	t.Cleanup(ts.Close)
	return ts
}

func getPage(t *testing.T, u, acceptLang string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest("GET", u, nil)
	if acceptLang != "" {
		req.Header.Set("Accept-Language", acceptLang)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, b.String(), res.Header
}

func TestBookingPageOffByDefault(t *testing.T) {
	ts := bookingPageServer(t, httpapi.Config{}, nil)
	if code, _, _ := getPage(t, ts.URL+"/book/bad%20id", ""); code != 404 {
		t.Errorf("bad id: %d", code)
	}
	for _, path := range []string{"/book/schwarzlicht-insel", "/book/nobody"} {
		code, body, h := getPage(t, ts.URL+path, "")
		if code != 404 || !strings.Contains(body, "Diese Buchungsseite ist nicht verfügbar") && !strings.Contains(body, "This booking page isn") {
			t.Errorf("%s: %d\n%s", path, code, body)
		}
		if strings.Contains(body, "<script") || h.Get("X-Robots-Tag") != "noindex" {
			t.Errorf("%s: unavailable page loads the widget or may be indexed", path)
		}
	}
}

func TestBookingPage(t *testing.T) {
	r := 4
	ts := bookingPageServer(t, httpapi.Config{PublicURL: "https://platform.example"}, func(v *engine.Venue) {
		v.BookingPage = &engine.BookingPage{On: true, Imprint: "Insel GmbH\nMusterstr. 1\n\nHRB 123 <b>", Privacy: "We keep your data safe."}
		v.Theme = engine.Theme{Mode: "dark", Primary: "#ff00aa", Surface: "#101010", Radius: &r, Font: "serif", Logo: "0123456789abcdef0123.png"}
		v.Contact = engine.Contact{Street: "Bowlingweg 2", Zip: "10115", City: "Berlin", Phone: "+49 (30) 123 45", Email: "hi@insel.example", Website: "https://insel.example"}
		v.Description = engine.I18n{"de": "Bowling & Minigolf im Schwarzlicht."}
	})
	code, body, h := getPage(t, ts.URL+"/book/schwarzlicht-insel", "")
	if code != 200 {
		t.Fatalf("%d\n%s", code, body)
	}
	tag := brand.Get().WidgetTag
	for _, want := range []string{
		`<html lang="de">`, // the venue's default language
		`<title>Schwarzlicht-Insel – online buchen</title>`,
		`<meta name="description" content="Bowling &amp; Minigolf im Schwarzlicht.">`,
		`<link rel="canonical" href="https://platform.example/book/schwarzlicht-insel">`,
		`<meta property="og:image" content="https://platform.example/v1/venues/schwarzlicht-insel/pictures/0123456789abcdef0123.png">`,
		`<` + tag + ` api="https://platform.example" venue="schwarzlicht-insel" lang="de"></` + tag + `>`,
		`<script src="/widget.js" defer></script>`,
		`<body class="dark">`, "--pg:#101010", "--primary:#ff00aa", "--radius-lg:5px", "Georgia",
		"Bowlingweg 2, 10115 Berlin",
		`href="tel:&#43;493012345"`, `href="mailto:hi@insel.example"`, `href="https://insel.example"`,
		"https://www.google.com/maps/search/?api=1&amp;query=Schwarzlicht-Insel%2C&#43;Bowlingweg&#43;2%2C&#43;10115&#43;Berlin",
		"<th scope=\"row\">Mo–Do</th><td>14:00–22:00</td>", "<th scope=\"row\">Fr</th><td>14:00–24:00</td>",
		"<th scope=\"row\">Sa</th><td>11:00–24:00</td>", "<th scope=\"row\">So</th><td>11:00–22:00</td>",
		"<summary>Impressum</summary><p>Insel GmbH\nMusterstr. 1</p><p>HRB 123 &lt;b&gt;</p>",
		"<summary>Datenschutz</summary><p>We keep your data safe.</p>",
		`<link rel="alternate" hreflang="en" href="https://platform.example/book/schwarzlicht-insel?lang=en">`,
		"Online-Buchung mit " + brand.Get().Name,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if !strings.Contains(body, `<meta name="robots" content="noindex">`) || h.Get("X-Robots-Tag") != "noindex" {
		t.Error("indexed outside production")
	}
	csp := h.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("csp %q", csp)
	}

	// the guest's browser language, and ?lang= over it
	_, body, _ = getPage(t, ts.URL+"/book/schwarzlicht-insel", "en-GB,en;q=0.8")
	if !strings.Contains(body, `<html lang="en">`) || !strings.Contains(body, "Mon–Thu") || !strings.Contains(body, `lang="en"></`+tag) || !strings.Contains(body, "Legal notice") {
		t.Error("English for an English browser")
	}
	_, body, _ = getPage(t, ts.URL+"/book/schwarzlicht-insel?lang=de", "en")
	if !strings.Contains(body, `<html lang="de">`) {
		t.Error("?lang= wins")
	}
}

func TestBookingPageIndexAndScript(t *testing.T) {
	ts := bookingPageServer(t, httpapi.Config{IndexPages: true, WidgetScript: "http://localhost:5174/widget.js"}, func(v *engine.Venue) {
		v.BookingPage = &engine.BookingPage{On: true}
		v.TimeFormat = "12h"
	})
	code, body, h := getPage(t, ts.URL+"/book/schwarzlicht-insel", "en")
	if code != 200 || strings.Contains(body, "noindex") || h.Get("X-Robots-Tag") != "" {
		t.Errorf("%d: should be indexable", code)
	}
	if !strings.Contains(body, `<script src="http://localhost:5174/widget.js"`) || !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self' http://localhost:5174;") {
		t.Error("widget script from elsewhere")
	}
	// local run: links on the address asked at; 12-hour venue
	if !strings.Contains(body, `rel="canonical" href="`+ts.URL+`/book/schwarzlicht-insel?lang=en"`) || !strings.Contains(body, "2:00 PM–10:00 PM") {
		t.Errorf("canonical / 12h:\n%s", body)
	}
	// nothing to show: no contact card, no legal details
	if strings.Contains(body, "<details>") || strings.Contains(body, "<address>") {
		t.Error("empty sections shown")
	}
}

// The public venue offers "find my booking" once the booking page is on.
func TestBookingPageEnablesFindBooking(t *testing.T) {
	ts := bookingPageServer(t, httpapi.Config{PublicURL: "https://platform.example"}, func(v *engine.Venue) {
		v.BookingPage = &engine.BookingPage{On: true}
	})
	var pv httpapi.PublicVenue
	call(t, "GET", ts.URL+v, "", nil, &pv)
	if !pv.FindBooking {
		t.Error("find booking off")
	}
}
