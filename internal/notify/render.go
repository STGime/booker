package notify

import (
	"embed"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

//go:embed i18n/*.json
var files embed.FS

type texts struct {
	Templates map[string]Text   `json:"templates"`
	Labels    map[string]string `json:"labels"`
	Weekdays  []string          `json:"weekdays"`
}

// Text is a subject and body with {placeholders}.
type Text struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

var catalog = load()

func load() map[string]texts {
	out := map[string]texts{}
	for _, lang := range engine.EmailLangs {
		raw, err := files.ReadFile("i18n/" + lang + ".json")
		if err != nil {
			panic(err)
		}
		var t texts
		if err := json.Unmarshal(raw, &t); err != nil {
			panic(fmt.Sprintf("notify/i18n/%s.json: %v", lang, err))
		}
		out[lang] = t
	}
	return out
}

// Defaults returns the built-in texts: language → kind → text.
func Defaults() map[string]map[string]Text {
	out := map[string]map[string]Text{}
	for lang, t := range catalog {
		out[lang] = map[string]Text{}
		for _, k := range engine.EmailKinds {
			out[lang][k] = t.Templates[k]
		}
	}
	return out
}

// Placeholders that templates can use. details, manage and refund are
// blocks: alone in a paragraph they render as a table, a button and a
// sentence (and the paragraph is dropped when empty).
var Placeholders = []string{"name", "venue", "offer", "date", "time", "end", "guests", "total", "deposit",
	"reference", "details", "manage", "refund", "review", "dates", "count", "bookings", "email", "phone", "notes"}

// blocks render as more than text when alone in a paragraph.
var blocks = map[string]bool{"details": true, "manage": true, "refund": true, "review": true, "dates": true, "bookings": true}

// Extras: what some emails show besides one booking.
type Extras struct {
	Series []store.Booking // the dates of a recurring booking
	Day    []store.Booking // the day's bookings (daily summary)
	Date   time.Time       // the summary's day
}

// Rendered is a finished email.
type Rendered struct {
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text"`
}

// Lang picks a supported email language.
func Lang(want, fallback string) string {
	for _, l := range []string{want, fallback} {
		if _, ok := catalog[l]; ok {
			return l
		}
	}
	return "en"
}

// template returns the venue's text for kind/lang, else the default.
func template(v engine.Venue, kind, lang string) Text {
	d := catalog[lang].Templates[kind]
	t := v.Emails.Templates[kind]
	if s := strings.TrimSpace(t.Subject[lang]); s != "" {
		d.Subject = t.Subject[lang]
	}
	if s := strings.TrimSpace(t.Body[lang]); s != "" {
		d.Body = t.Body[lang]
	}
	return d
}

type view struct {
	v      engine.Venue
	loc    *time.Location
	b      store.Booking
	lang   string
	kind   string
	l      map[string]string
	manage string // the guest's manage link, or ""
	review string // the venue's review link, or ""
	x      Extras
	values map[string]string
}

func newView(v engine.Venue, loc *time.Location, b store.Booking, kind, lang string, x Extras) *view {
	w := &view{v: v, loc: loc, b: b, lang: lang, kind: kind, l: catalog[lang].Labels, x: x}
	if kind == "thank_you" {
		w.review = v.Emails.ReviewURL
	}
	if !strings.HasPrefix(kind, "staff_") && v.Emails.ManageURL != "" && b.ManageToken != "" && b.Status != store.Cancelled {
		if u, err := url.Parse(v.Emails.ManageURL); err == nil {
			u.Fragment = ""
			u.RawFragment = ""
			w.manage = u.String() + "#" + url.Values{"booking": {b.ID}, "token": {b.ManageToken}, "venue": {v.ID}}.Encode()
		}
	}
	dash := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "–"
		}
		return s
	}
	refund := ""
	if b.RefundDue > 0 {
		refund = strings.ReplaceAll(w.l["refund"], "{amount}", w.money(b.RefundDue))
	}
	manage := ""
	if w.manage != "" {
		manage = strings.ReplaceAll(w.l["manage_text"], "{link}", w.manage)
	}
	start, end := b.Start.In(loc), b.End.In(loc)
	w.values = map[string]string{
		"name": b.Name, "venue": v.Name, "offer": w.offer(), "date": w.date(start), "time": w.clock(start),
		"end": w.clock(end), "guests": fmt.Sprint(b.Guests), "total": w.money(b.Price), "deposit": w.money(b.Deposit),
		"reference": Reference(b.ID), "email": dash(b.Email), "phone": dash(b.Phone), "notes": dash(b.Notes),
		"refund": refund, "manage": manage, "details": w.detailsText(),
		"count": fmt.Sprint(len(x.Series)), "dates": strings.Join(w.dateLines(), "\n"), "review": "",
	}
	if w.review != "" {
		w.values["review"] = strings.ReplaceAll(w.l["review_text"], "{link}", w.review)
	}
	if kind == "staff_daily" {
		guests := 0
		for _, d := range x.Day {
			guests += d.Guests
		}
		w.values["date"] = w.date(x.Date.In(loc))
		w.values["count"] = fmt.Sprint(len(x.Day))
		w.values["guests"] = fmt.Sprint(guests)
		w.values["bookings"] = strings.Join(w.dayLines(), "\n")
	}
	return w
}

func (w *view) dateLines() []string {
	var out []string
	for _, b := range w.x.Series {
		s, e := b.Start.In(w.loc), b.End.In(w.loc)
		out = append(out, fmt.Sprintf("%s, %s–%s", w.date(s), w.clock(s), w.clock(e)))
	}
	return out
}

func (w *view) dayLine(b store.Booking) (when, what string) {
	s, e := b.Start.In(w.loc), b.End.In(w.loc)
	offer := b.OfferID
	for _, o := range w.v.Offers {
		if o.ID == b.OfferID {
			offer = o.Name.Get(w.lang)
		}
	}
	what = fmt.Sprintf("%s · %s · %s", offer, strings.ReplaceAll(w.l["guests_short"], "{n}", fmt.Sprint(b.Guests)), b.Name)
	if b.Status == store.Requested {
		what += " (" + w.l["requested_short"] + ")"
	}
	return w.clock(s) + "–" + w.clock(e), what
}

func (w *view) dayLines() []string {
	if len(w.x.Day) == 0 {
		return []string{w.l["no_bookings"]}
	}
	var out []string
	for _, b := range w.x.Day {
		when, what := w.dayLine(b)
		out = append(out, when+"  "+what)
	}
	return out
}

// Reference is the short booking number guests see.
func Reference(id string) string {
	if len(id) > 8 {
		id = id[:8]
	}
	return strings.ToUpper(id)
}

func (w *view) offer() string {
	for _, o := range w.v.Offers {
		if o.ID == w.b.OfferID {
			return o.Name.Get(w.lang)
		}
	}
	return w.b.OfferID
}

func (w *view) date(t time.Time) string {
	wd := catalog[w.lang].Weekdays[t.Weekday()]
	if w.lang == "de" {
		return fmt.Sprintf("%s, %s", wd, t.Format("02.01.2006"))
	}
	return fmt.Sprintf("%s %s", wd, t.Format("02/01/2006"))
}

func (w *view) clock(t time.Time) string {
	if w.v.TimeFormat == "12h" {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

// money formats cents in euros the way the language writes them.
func (w *view) money(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole, frac := cents/100, cents%100
	digits := fmt.Sprint(whole)
	sep, dec := ",", "."
	if w.lang == "de" {
		sep, dec = ".", ","
	}
	var b strings.Builder
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	n := fmt.Sprintf("%s%s%02d", b.String(), dec, frac)
	if neg {
		n = "-" + n
	}
	if w.lang == "de" {
		return n + " €"
	}
	return "€" + n
}

type row struct{ label, value string }

func (w *view) rows() []row {
	b := w.b
	start, end := b.Start.In(w.loc), b.End.In(w.loc)
	rs := []row{
		{w.l["what"], w.offer()},
		{w.l["when"], fmt.Sprintf("%s, %s–%s", w.date(start), w.clock(start), w.clock(end))},
		{w.l["guests"], fmt.Sprint(b.Guests)},
	}
	for _, ln := range b.Lines {
		name := ln.Name.Get(w.lang)
		if name == "" {
			name = w.l["line_"+ln.Kind]
		}
		rs = append(rs, row{w.l["price"], fmt.Sprintf("%d × %s: %s", ln.Quantity, name, w.money(ln.Amount))})
	}
	if b.Price > 0 {
		rs = append(rs, row{w.l["total"], w.money(b.Price)})
	}
	if b.Deposit > 0 && b.PaymentID != "" {
		rs = append(rs, row{w.l["deposit_paid"], w.money(b.Deposit)})
	} else if b.Deposit > 0 {
		rs = append(rs, row{w.l["deposit_due"], w.money(b.Deposit)})
	}
	rs = append(rs, row{w.l["reference"], Reference(b.ID)})
	if b.Status == store.Requested {
		rs = append(rs, row{"", w.l["status_requested"]})
	}
	return rs
}

func (w *view) detailsText() string {
	var out []string
	for _, r := range w.rows() {
		if r.label == "" {
			out = append(out, r.value)
		} else {
			out = append(out, r.label+": "+r.value)
		}
	}
	return strings.Join(out, "\n")
}

var placeholderRe = regexp.MustCompile(`\{([a-z_]+)\}`)

// fill replaces known placeholders; esc escapes literal text and values.
func (w *view) fill(s string, esc func(string) string) string {
	var b strings.Builder
	last := 0
	for _, m := range placeholderRe.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(esc(s[last:m[0]]))
		if v, ok := w.values[s[m[2]:m[3]]]; ok {
			b.WriteString(esc(v))
		} else {
			b.WriteString(esc(s[m[0]:m[1]]))
		}
		last = m[1]
	}
	b.WriteString(esc(s[last:]))
	return b.String()
}

var paraRe = regexp.MustCompile(`\n[ \t]*\n+`)

func paragraphs(body string) []string {
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	return paraRe.Split(strings.TrimSpace(body), -1)
}

func (w *view) render(t Text, test bool) Rendered {
	subject := strings.Join(strings.Fields(w.fill(t.Subject, func(s string) string { return s })), " ")
	primary, onPrimary := w.v.Theme.Primary, w.v.Theme.OnPrimary
	if primary == "" {
		primary = brand.Get().Colors["primary"]
	}
	if primary == "" {
		primary = "#5b3df5"
	}
	if onPrimary == "" {
		onPrimary = "#ffffff"
	}
	var txt, htm []string
	if test {
		txt = append(txt, w.l["test_banner"])
		htm = append(htm, `<p style="margin:0 0 18px;padding:10px 12px;background:#fff6d6;border-radius:8px;font-size:13px">`+html.EscapeString(w.l["test_banner"])+`</p>`)
	}
	for _, p := range paragraphs(t.Body) {
		block := strings.TrimSpace(p)
		switch block {
		case "{details}":
			txt = append(txt, w.values["details"])
			var b strings.Builder
			b.WriteString(`<table role="presentation" style="width:100%;border-collapse:collapse;margin:0 0 18px;background:#f7f6fb;border-radius:8px">`)
			for _, r := range w.rows() {
				if r.label == "" {
					fmt.Fprintf(&b, `<tr><td colspan="2" style="padding:6px 14px;color:#8a5a00">%s</td></tr>`, html.EscapeString(r.value))
					continue
				}
				fmt.Fprintf(&b, `<tr><td style="padding:6px 14px;color:#6b6878;white-space:nowrap;vertical-align:top">%s</td><td style="padding:6px 14px">%s</td></tr>`,
					html.EscapeString(r.label), html.EscapeString(r.value))
			}
			b.WriteString(`</table>`)
			htm = append(htm, b.String())
			continue
		case "{manage}":
			if w.manage == "" {
				continue
			}
			txt = append(txt, w.values["manage"])
			htm = append(htm, fmt.Sprintf(`<p style="margin:0 0 18px"><a href="%s" style="display:inline-block;background:%s;color:%s;padding:12px 20px;border-radius:8px;text-decoration:none;font-weight:600">%s</a></p>`,
				html.EscapeString(w.manage), primary, onPrimary, html.EscapeString(w.l["manage"])))
			continue
		case "{review}":
			if w.review == "" {
				continue
			}
			txt = append(txt, w.values["review"])
			htm = append(htm, fmt.Sprintf(`<p style="margin:0 0 18px"><a href="%s" style="display:inline-block;background:%s;color:%s;padding:12px 20px;border-radius:8px;text-decoration:none;font-weight:600">%s</a></p>`,
				html.EscapeString(w.review), primary, onPrimary, html.EscapeString(w.l["review"])))
			continue
		case "{dates}":
			txt = append(txt, w.values["dates"])
			var b strings.Builder
			b.WriteString(`<ul style="margin:0 0 18px;padding:12px 14px 12px 32px;background:#f7f6fb;border-radius:8px">`)
			for _, l := range w.dateLines() {
				fmt.Fprintf(&b, `<li style="padding:2px 0">%s</li>`, html.EscapeString(l))
			}
			b.WriteString(`</ul>`)
			htm = append(htm, b.String())
			continue
		case "{bookings}":
			txt = append(txt, w.values["bookings"])
			if len(w.x.Day) == 0 {
				htm = append(htm, `<p style="margin:0 0 18px">`+html.EscapeString(w.l["no_bookings"])+`</p>`)
				continue
			}
			var b strings.Builder
			b.WriteString(`<table role="presentation" style="width:100%;border-collapse:collapse;margin:0 0 18px;background:#f7f6fb;border-radius:8px">`)
			for _, d := range w.x.Day {
				when, what := w.dayLine(d)
				fmt.Fprintf(&b, `<tr><td style="padding:6px 14px;white-space:nowrap;vertical-align:top;font-weight:600">%s</td><td style="padding:6px 14px">%s</td></tr>`,
					html.EscapeString(when), html.EscapeString(what))
			}
			b.WriteString(`</table>`)
			htm = append(htm, b.String())
			continue
		case "{refund}":
			if w.values["refund"] == "" {
				continue
			}
		}
		t := w.fill(p, func(s string) string { return s })
		if strings.TrimSpace(t) == "" {
			continue
		}
		txt = append(txt, t)
		h := w.fill(p, html.EscapeString)
		htm = append(htm, `<p style="margin:0 0 18px">`+strings.ReplaceAll(h, "\n", "<br>")+`</p>`)
	}
	footer := strings.NewReplacer("{brand}", brand.Get().Name, "{venue}", w.v.Name).Replace(w.l["footer"])
	txt = append(txt, "--\n"+footer)
	page := fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head>`+
		`<body style="margin:0;padding:0;background:#f4f3f8;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">`+
		`<table role="presentation" width="100%%" style="border-collapse:collapse"><tr><td align="center" style="padding:24px 12px">`+
		`<table role="presentation" width="100%%" style="max-width:560px;border-collapse:separate;background:#ffffff;border-radius:12px;overflow:hidden">`+
		`<tr><td style="background:%s;color:%s;padding:20px 28px;font-size:20px;font-weight:700">%s</td></tr>`+
		`<tr><td style="padding:28px;color:#16151a;font-size:15px;line-height:1.55">%s</td></tr></table>`+
		`<p style="color:#8a8794;font-size:12px;margin:16px 0 0">%s</p></td></tr></table></body></html>`,
		w.lang, html.EscapeString(subject), primary, onPrimary, html.EscapeString(w.v.Name), strings.Join(htm, ""), html.EscapeString(footer))
	return Rendered{Subject: subject, HTML: page, Text: strings.Join(txt, "\n\n") + "\n"}
}

// Render builds an email of kind about booking b.
func Render(v engine.Venue, loc *time.Location, b store.Booking, kind, lang string, test bool) Rendered {
	return RenderWith(v, loc, b, kind, lang, test, Extras{})
}

// RenderWith renders with the series dates or the day's bookings.
func RenderWith(v engine.Venue, loc *time.Location, b store.Booking, kind, lang string, test bool, x Extras) Rendered {
	lang = Lang(lang, v.DefaultLang)
	return newView(v, loc, b, kind, lang, x).render(template(v, kind, lang), test)
}

// calendar returns an iCalendar file for the booking.
func calendar(v engine.Venue, bs []store.Booking, lang string, stamp time.Time) []byte {
	esc := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`, "\r", "")
	offer := bs[0].OfferID
	for _, o := range v.Offers {
		if o.ID == bs[0].OfferID {
			offer = o.Name.Get(lang)
		}
	}
	f := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//" + esc.Replace(brand.Get().Name) + "//booking//EN", "METHOD:PUBLISH"}
	for _, b := range bs {
		lines = append(lines, "BEGIN:VEVENT", "UID:"+b.ID+"@"+brand.Get().Domain, "DTSTAMP:"+f(stamp),
			"DTSTART:"+f(b.Start), "DTEND:"+f(b.End),
			"SUMMARY:"+esc.Replace(offer+" – "+v.Name),
			"DESCRIPTION:"+esc.Replace(catalog[lang].Labels["reference"]+": "+Reference(b.ID)),
			"END:VEVENT")
	}
	lines = append(lines, "END:VCALENDAR")
	var out strings.Builder
	for _, l := range lines {
		// fold lines longer than 75 octets (RFC 5545), not inside a UTF-8 sequence
		for len(l) > 75 {
			cut := 75
			for cut > 1 && l[cut]&0xC0 == 0x80 {
				cut--
			}
			out.WriteString(l[:cut] + "\r\n ")
			l = l[cut:]
		}
		out.WriteString(l + "\r\n")
	}
	return []byte(out.String())
}
