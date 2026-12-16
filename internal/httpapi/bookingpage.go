package httpapi

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// The venue's booking page (GET /book/{venue}): the booking widget in the
// venue's look, its contact details and opening hours, and its legal and
// privacy notices, for venues without a website of their own. The venue
// switches it on in the widget settings; emails link here for changes when
// the venue has no page of its own. Rendered here (not in the browser), so
// links shared in chats and social media show the venue's name and logo.

//go:embed i18n/bookingpage.json
var bookingPageJSON []byte

var bookingPageText = func() map[string]map[string]string {
	var m map[string]map[string]string
	if err := json.Unmarshal(bookingPageJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

// font stacks of the theme's fonts (as in the widget's lib/theme.js)
var pageFonts = map[string]string{
	"system":  "system-ui,-apple-system,'Segoe UI',sans-serif",
	"inherit": "system-ui,-apple-system,'Segoe UI',sans-serif",
	"serif":   "Georgia,'Times New Roman',serif",
	"rounded": "ui-rounded,'SF Pro Rounded','Nunito',system-ui,sans-serif",
	"mono":    "ui-monospace,'SFMono-Regular',Menlo,monospace",
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// pageLink: Href is built here from checked parts (tel: from digits, mailto:
// a valid address, the venue's http(s) website), so it is trusted.
type pageLink struct {
	Label string
	Href  template.URL
}

type pageHours struct{ Days, Times string }

type pageLang struct{ Code, Href string }

type bookingPageView struct {
	Lang, Title, Description, Venue, VenueID, URL, Image, Script, WidgetTag, API string
	Index                                                                        bool
	Style                                                                        template.CSS
	ThemeColor, Mode                                                             string
	Address                                                                      string
	Actions                                                                      []pageLink
	Hours                                                                        []pageHours
	Imprint, Privacy                                                             []string // paragraphs
	Langs                                                                        []pageLang
	T                                                                            map[string]string
	By, BrandURL                                                                 string
	Unavailable                                                                  bool
}

var bookingPageTmpl = template.Must(template.New("book").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>{{.Title}}</title>
{{if .Unavailable}}<meta name="robots" content="noindex">{{else}}{{if not .Index}}<meta name="robots" content="noindex">{{end}}
<meta name="description" content="{{.Description}}">
<link rel="canonical" href="{{.URL}}">
<meta property="og:type" content="website"><meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}"><meta property="og:url" content="{{.URL}}">
{{if .Image}}<meta property="og:image" content="{{.Image}}"><link rel="icon" href="{{.Image}}">{{end}}
<meta name="theme-color" content="{{.ThemeColor}}">
{{range .Langs}}<link rel="alternate" hreflang="{{.Code}}" href="{{.Href}}">
{{end}}{{end}}
<style>
:root{ {{.Style}} }
*{box-sizing:border-box}
html{-webkit-text-size-adjust:100%;text-size-adjust:100%}
body{margin:0;min-height:100vh;min-height:100dvh;background:var(--pg);color:var(--fg);font:16px/1.5 var(--font);overflow-wrap:anywhere}
.page{max-width:688px;margin:0 auto;padding:max(24px,env(safe-area-inset-top)) max(24px,env(safe-area-inset-right)) max(32px,env(safe-area-inset-bottom)) max(24px,env(safe-area-inset-left))}
.page>[venue]{display:block}
body .page .w{max-width:none;width:100%}
.card{margin-top:16px;padding:20px;background:var(--card);border:1px solid var(--line);border-radius:var(--radius-lg)}
h2{font-size:1rem;margin:0 0 8px}
.cols{display:grid;gap:20px}
@media (min-width:560px){.cols.two{grid-template-columns:1fr 1fr}}
address{font-style:normal;margin:0 0 12px}
.actions{display:flex;flex-wrap:wrap;gap:8px}
.actions a{display:inline-flex;align-items:center;min-height:44px;padding:8px 14px;border:1px solid var(--line);border-radius:999px;color:inherit;text-decoration:none;font-weight:600;font-size:.95rem}
.actions a:hover,.actions a:focus-visible{border-color:var(--fg)}
table{border-collapse:collapse;width:100%}
th,td{text-align:left;padding:3px 0;vertical-align:top;font-weight:400}
th{padding-right:16px;white-space:nowrap;color:var(--muted)}
td{font-variant-numeric:tabular-nums}
footer{margin-top:24px;font-size:.875rem;color:var(--muted)}
footer a{color:inherit}
details{border-top:1px solid var(--line);padding:2px 0}
details:last-of-type{border-bottom:1px solid var(--line)}
summary{cursor:pointer;padding:10px 0;color:var(--fg)}
details p{margin:0 0 10px;white-space:pre-line}
.by{margin:14px 0 0}
.gone{margin-top:12vh;text-align:center}
.gone h1{font-size:1.3rem}
noscript p{padding:16px;border:1px solid var(--line);border-radius:var(--radius-lg);background:var(--card)}
@media (max-width:480px){
 .page{padding:0 0 max(24px,env(safe-area-inset-bottom))}
 body .page .w{border-left:0;border-right:0;border-top:0;border-radius:0}
 .card{margin:12px 0 0;border-left:0;border-right:0;border-radius:0;padding:16px max(16px,env(safe-area-inset-left))}
 footer{padding:0 max(16px,env(safe-area-inset-left))}
}
</style></head>
<body{{if eq .Mode "dark"}} class="dark"{{end}}>
<main class="page">
{{if .Unavailable}}<div class="gone"><h1>{{.T.unavailable_title}}</h1><p>{{.T.unavailable}}</p></div>
{{else}}
<h1 hidden>{{.Venue}}</h1>
{{.WidgetHTML}}
<noscript><p>{{.T.noscript}}</p></noscript>
{{if or .Address .Actions .Hours}}<section class="card cols{{if and .Hours (or .Address .Actions)}} two{{end}}">
{{if or .Address .Actions}}<div><h2>{{.T.contact}}</h2>
{{if .Address}}<address>{{.Venue}}<br>{{.Address}}</address>{{end}}
{{if .Actions}}<div class="actions">{{range .Actions}}<a href="{{.Href}}"{{if or (eq .Label $.T.directions) (eq .Label $.T.website)}} target="_blank" rel="noopener"{{end}}>{{.Label}}</a>{{end}}</div>{{end}}
</div>{{end}}
{{if .Hours}}<div><h2>{{.T.hours}}</h2><table>{{range .Hours}}<tr><th scope="row">{{.Days}}</th><td>{{.Times}}</td></tr>{{end}}</table></div>{{end}}
</section>{{end}}
<footer>
{{if .Imprint}}<details><summary>{{.T.imprint}}</summary>{{range .Imprint}}<p>{{.}}</p>{{end}}</details>{{end}}
{{if .Privacy}}<details><summary>{{.T.privacy}}</summary>{{range .Privacy}}<p>{{.}}</p>{{end}}</details>{{end}}
<p class="by"><a href="{{.BrandURL}}" target="_blank" rel="noopener">{{.By}}</a></p>
</footer>
{{end}}
</main>
{{if not .Unavailable}}<script src="{{.Script}}" defer></script>{{end}}
</body></html>`))

// WidgetHTML: the widget element (its tag name comes from the brand).
func (v bookingPageView) WidgetHTML() template.HTML {
	return template.HTML(fmt.Sprintf(`<%s api="%s" venue="%s" lang="%s"></%s>`, v.WidgetTag,
		template.HTMLEscapeString(v.API), template.HTMLEscapeString(v.VenueID), template.HTMLEscapeString(v.Lang), v.WidgetTag))
}

// pageLangOf: ?lang=, else the browser's first language the platform
// speaks, else the venue's default.
func pageLangOf(r *http.Request, venueDefault string) string {
	if l := r.URL.Query().Get("lang"); slices.Contains(engine.Langs, l) {
		return l
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if len(tag) >= 2 && slices.Contains(engine.Langs, tag[:2]) {
			return tag[:2]
		}
	}
	if slices.Contains(engine.Langs, venueDefault) {
		return venueDefault
	}
	return "en"
}

func (a *API) bookingPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("venue")
	var v engine.Venue
	found := idRe.MatchString(id)
	if found {
		e, err := a.svc.Engine(r.Context(), id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			found = false
		case err != nil:
			slog.Error("booking page", "venue", id, "err", err)
			http.Error(w, "error", http.StatusInternalServerError)
			return
		default:
			v = e.Venue()
			found = v.BookingPageOn()
		}
	}
	lang := pageLangOf(r, v.DefaultLang)
	l := bookingPageText[lang]
	b := brand.Get()
	view := bookingPageView{Lang: lang, T: l, WidgetTag: b.WidgetTag, Script: a.widgetScript(), BrandURL: "https://" + b.Domain,
		By: strings.ReplaceAll(l["by"], "{brand}", b.Name), Index: a.cfg.IndexPages}
	style := pageStyle(v.Theme)
	view.Style, view.Mode, view.ThemeColor = style.css, style.mode, style.themeColor
	status := http.StatusOK
	if !found {
		view.Unavailable, view.Title = true, l["unavailable_title"]
		view.Style, view.Mode = pageStyle(engine.Theme{}).css, "light"
		status = http.StatusNotFound
	} else {
		a.fillBookingPage(&view, v, r)
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Language", lang)
	h.Set("Vary", "Accept-Language")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src "+a.scriptSrc()+"; connect-src 'self'; img-src 'self' data:; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	if !view.Index || view.Unavailable {
		h.Set("X-Robots-Tag", "noindex")
	}
	w.WriteHeader(status)
	if err := bookingPageTmpl.Execute(w, view); err != nil {
		slog.Warn("booking page", "err", err)
	}
}

func (a *API) fillBookingPage(view *bookingPageView, v engine.Venue, r *http.Request) {
	l := view.T
	base := a.cfg.PublicURL
	if base == "" { // local runs: the address it was asked at
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	page := strings.TrimSuffix(base, "/") + engine.BookingPagePath(v.ID)
	view.Venue, view.VenueID, view.API = v.Name, v.ID, strings.TrimSuffix(base, "/")
	view.URL = page
	if view.Lang != v.DefaultLang {
		view.URL = page + "?lang=" + view.Lang
	}
	view.Title = strings.ReplaceAll(l["title"], "{venue}", v.Name)
	view.Description = strings.TrimSpace(v.Description.Get(view.Lang))
	if view.Description == "" {
		view.Description = strings.ReplaceAll(l["description"], "{venue}", v.Name)
	}
	if v.Theme.Logo != "" && engine.PictureID(v.Theme.Logo) {
		view.Image = strings.TrimSuffix(base, "/") + "/v1/venues/" + url.PathEscape(v.ID) + "/pictures/" + v.Theme.Logo
	}
	c := v.Contact
	view.Address = c.Address()
	if view.Address != "" {
		view.Actions = append(view.Actions, pageLink{l["directions"], template.URL("https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(v.Name+", "+view.Address))})
	}
	if tel := telHref(c.Phone); tel != "" {
		view.Actions = append(view.Actions, pageLink{l["call"] + " " + c.Phone, template.URL(tel)})
	}
	if c.Email != "" {
		view.Actions = append(view.Actions, pageLink{l["email"], template.URL("mailto:" + url.PathEscape(c.Email))})
	}
	if c.Website != "" {
		view.Actions = append(view.Actions, pageLink{l["website"], template.URL(c.Website)})
	}
	view.Hours = pageHoursOf(v, strings.Split(l["days"], ","), l["closed"])
	if p := v.BookingPage; p != nil {
		view.Imprint, view.Privacy = paragraphs(p.Imprint), paragraphs(p.Privacy)
	}
	for _, code := range engine.Langs {
		href := page
		if code != v.DefaultLang {
			href += "?lang=" + code
		}
		view.Langs = append(view.Langs, pageLang{Code: code, Href: href})
	}
}

// telHref: a tel: link for a phone number as people write it ("" if it
// has no digits).
func telHref(phone string) string {
	var b strings.Builder
	for i, r := range phone {
		if r >= '0' && r <= '9' || r == '+' && i == strings.IndexFunc(phone, func(r rune) bool { return r != ' ' }) {
			b.WriteRune(r)
		}
	}
	if strings.Trim(b.String(), "+") == "" {
		return ""
	}
	return "tel:" + b.String()
}

func paragraphs(s string) []string {
	var out []string
	for _, p := range strings.Split(strings.ReplaceAll(strings.TrimSpace(s), "\r\n", "\n"), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// pageHoursOf: the opening hours from Monday to Sunday, days with the same
// hours in a row as one line ("Mon–Thu").
func pageHoursOf(v engine.Venue, days []string, closed string) []pageHours {
	if len(days) != 7 || len(v.Hours) == 0 {
		return nil
	}
	clock := func(m engine.Minutes) string {
		if m == 24*60 && v.TimeFormat != "12h" {
			return "24:00" // "until midnight"
		}
		m %= 24 * 60
		h, min := int(m)/60, int(m)%60
		if v.TimeFormat == "12h" {
			suffix := "AM"
			if h >= 12 {
				suffix = "PM"
			}
			h12 := h % 12
			if h12 == 0 {
				h12 = 12
			}
			return fmt.Sprintf("%d:%02d %s", h12, min, suffix)
		}
		return fmt.Sprintf("%02d:%02d", h, min)
	}
	times := func(d time.Weekday) string {
		ws := v.Hours[d]
		if len(ws) == 0 {
			return closed
		}
		var parts []string
		for _, w := range ws {
			parts = append(parts, clock(w.From)+"–"+clock(w.To))
		}
		return strings.Join(parts, ", ")
	}
	var out []pageHours
	start := 0
	for i := 0; i < 7; i++ {
		t := times(time.Weekday((i + 1) % 7))
		if i < 6 && times(time.Weekday((i+2)%7)) == t {
			continue
		}
		label := days[start]
		if i > start {
			label += "–" + days[i]
		}
		out = append(out, pageHours{Days: label, Times: t})
		start = i + 1
	}
	return out
}

type pageTheme struct {
	css              template.CSS
	mode, themeColor string
}

// pageStyle: the page's colours from the venue's widget theme: the page
// behind the widget in the theme's surface colour, cards like the widget.
func pageStyle(th engine.Theme) pageTheme {
	dark := th.Mode == "dark"
	col := func(c, light, darkDefault string) string {
		if hexColor.MatchString(c) {
			return c
		}
		if dark {
			return darkDefault
		}
		return light
	}
	card := col(th.Background, "#ffffff", "#121117")
	pg := col(th.Surface, "#f6f5f9", "#1c1b23")
	fg := col(th.Text, "#16151a", "#f2f1f6")
	line := col(th.Line, "#e4e2ea", "#2b2934")
	primary := col(th.Primary, "#5b3df5", "#ffd23f")
	radius := 10
	if th.Radius != nil && *th.Radius >= 0 && *th.Radius <= 24 {
		radius = *th.Radius
	}
	font, ok := pageFonts[th.Font]
	if !ok {
		font = pageFonts["system"]
	}
	mode := "light"
	if dark {
		mode = "dark"
	}
	css := fmt.Sprintf("--pg:%s;--card:%s;--fg:%s;--muted:color-mix(in srgb,%s 72%%,%s);--line:%s;--primary:%s;--radius-lg:%dpx;--font:%s;color-scheme:%s",
		pg, card, fg, fg, card, line, primary, radius*14/10, font, mode)
	return pageTheme{css: template.CSS(css), mode: mode, themeColor: pg}
}

// widgetScript: where the page loads the widget from (the web container
// serves it on the same address as the API).
func (a *API) widgetScript() string {
	if a.cfg.WidgetScript != "" {
		return a.cfg.WidgetScript
	}
	return "/widget.js"
}

func (a *API) scriptSrc() string {
	src := "'self'"
	if u, err := url.Parse(a.widgetScript()); err == nil && u.Host != "" {
		src += " " + u.Scheme + "://" + u.Host
	}
	return src
}
