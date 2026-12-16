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

	"github.com/STGime/booker/internal/booking"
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
	"reference", "details", "manage", "refund", "review", "newsletter", "dates", "count", "bookings", "email", "phone", "notes",
	"venue_address", "venue_phone", "venue_email", "venue_website"}

// blocks render as more than text when alone in a paragraph.
var blocks = map[string]bool{"details": true, "manage": true, "refund": true, "review": true, "newsletter": true, "dates": true, "bookings": true}

// Extras: what some emails show besides one booking.
type Extras struct {
	Series []store.Booking // the dates of a recurring booking
	Day    []store.Booking // the day's bookings (daily summary)
	Date   time.Time       // the summary's day
	// Invited: the guest got a calendar invitation for this booking (so a
	// cancellation sends a calendar cancellation)
	Invited bool
	// ImageURL: the venue's logo or banner (see Notifier.withImage).
	ImageURL string
	// NewsletterURL: the guest's link to confirm the newsletter.
	NewsletterURL string
	// StaffTo: for a staff email, these addresses instead of the venue's
	// staff addresses (a trial sends only to the team, see SendWith).
	StaffTo []string
	// ManagePage: the page guests manage their bookings on (see
	// engine.Venue.ManagePage); "" falls back to the venue's own page.
	ManagePage string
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
		if _, ok := catalog[l]; ok && engine.IsLang(l) {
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
	if !strings.HasPrefix(kind, "staff_") {
		w.manage = manageLink(v, b, x.ManagePage)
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
		"count": fmt.Sprint(len(x.Series)), "dates": strings.Join(w.dateLines(), "\n"), "review": "", "newsletter": "",
		"venue_address": v.Contact.Address(), "venue_phone": v.Contact.Phone, "venue_email": v.Contact.Email, "venue_website": v.Contact.Website,
	}
	if v.Transfer.HasAccount() {
		w.values["due"] = w.date(w.transferDue())
		var lines []string
		for _, r := range w.bankRows() {
			lines = append(lines, r.label+": "+r.value)
		}
		w.values["bank"] = strings.Join(lines, "\n")
	} else {
		w.values["due"], w.values["bank"] = "", ""
	}
	if x.NewsletterURL != "" {
		w.values["newsletter"] = strings.ReplaceAll(w.l["newsletter_text"], "{link}", x.NewsletterURL)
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

// manageLink: the guest's change/cancel link on the venue's booking page
// (page, else the venue's own page; "" without a page, a token, or for a
// cancelled booking).
func manageLink(v engine.Venue, b store.Booking, page string) string {
	if page == "" {
		page = v.Emails.ManageURL
	}
	if page == "" || b.ManageToken == "" || b.Status == store.Cancelled {
		return ""
	}
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	u.Fragment = ""
	u.RawFragment = ""
	return u.String() + "#" + url.Values{"booking": {b.ID}, "token": {b.ManageToken}, "venue": {v.ID}}.Encode()
}

// Reference is the short booking number guests see.
func Reference(id string) string { return booking.Reference(id) }

func (w *view) offer() string {
	for _, o := range w.v.Offers {
		if o.ID == w.b.OfferID {
			return o.Name.Get(w.lang)
		}
	}
	return w.b.OfferID
}

// transferDue: when the booking's transfer is due (for previews: when it
// would be).
func (w *view) transferDue() time.Time {
	if w.b.TransferDue != nil {
		return w.b.TransferDue.In(w.loc)
	}
	return w.v.TransferDue(w.b.CreatedAt).In(w.loc)
}

// bankRows: what a guest needs for the transfer.
func (w *view) bankRows() []row {
	t := w.v.Transfer
	rs := []row{{w.l["bank_holder"], t.Holder}, {w.l["bank_iban"], t.IBANGroups()}}
	if t.BIC != "" {
		rs = append(rs, row{w.l["bank_bic"], t.BIC})
	}
	if t.Bank != "" {
		rs = append(rs, row{w.l["bank_name"], t.Bank})
	}
	return append(rs, row{w.l["bank_amount"], w.money(w.b.Deposit)}, row{w.l["reference"], Reference(w.b.ID)},
		row{w.l["bank_due"], w.date(w.transferDue())})
}

func (w *view) date(t time.Time) string {
	wd := catalog[w.lang].Weekdays[t.Weekday()]
	switch w.lang {
	case "de":
		return fmt.Sprintf("%s, %s", wd, t.Format("02.01.2006"))
	case "fr":
		return fmt.Sprintf("%s %s", wd, t.Format("02/01/2006"))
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
	switch w.lang {
	case "de":
		sep, dec = ".", ","
	case "fr":
		sep, dec = "\u202f", "," // narrow no-break space: 1 234,50 €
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
	switch w.lang {
	case "de":
		return n + " €"
	case "fr":
		return n + "\u00a0€" // no-break space: 12,50 €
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
	if a := w.v.Contact.Address(); a != "" {
		rs = append(rs, row{w.l["where"], w.v.Name + ", " + a})
	}
	for _, ln := range b.Lines {
		rs = append(rs, row{w.l["price"], w.priceLine(ln)})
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

// priceLine: one line of the price, saying what is counted and what one
// costs: "4 Personen × 7,50 € = 30,00 €"; "Schuhe: 2,00 €" for a single
// named item; "Pro Buchung: 4,00 €"; without the unit price when the
// amount isn't simply quantity × unit (e.g. priced per hour).
func (w *view) priceLine(ln engine.Line) string {
	colon := ": "
	if w.lang == "fr" {
		colon = "\u00a0: "
	}
	name := ln.Name.Get(w.lang)
	if ln.Kind == "booking" || name != "" && ln.Quantity <= 1 {
		if name == "" {
			name = w.l["line_booking"]
		}
		return name + colon + w.money(ln.Amount)
	}
	if name == "" {
		name = w.l["line_"+ln.Kind]
		if ln.Quantity == 1 && w.l["line_"+ln.Kind+"_one"] != "" {
			name = w.l["line_"+ln.Kind+"_one"]
		}
	}
	what := fmt.Sprintf("%d %s", ln.Quantity, name)
	if ln.Unit > 0 && int64(ln.Quantity)*ln.Unit == ln.Amount {
		return what + " × " + w.money(ln.Unit) + " = " + w.money(ln.Amount)
	}
	return what + colon + w.money(ln.Amount)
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
	c := w.colours()
	primary, onPrimary := c.accent, c.onAccent // buttons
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
		case "{bank}":
			if w.values["bank"] == "" {
				continue
			}
			txt = append(txt, w.values["bank"])
			var b strings.Builder
			b.WriteString(`<table role="presentation" style="width:100%;border-collapse:collapse;margin:0 0 18px;background:#f7f6fb;border-radius:8px">`)
			for _, r := range w.bankRows() {
				fmt.Fprintf(&b, `<tr><td style="padding:6px 14px;color:#6b6878;white-space:nowrap;vertical-align:top">%s</td><td style="padding:6px 14px;font-weight:600">%s</td></tr>`,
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
		case "{newsletter}":
			if w.x.NewsletterURL == "" {
				continue
			}
			txt = append(txt, w.values["newsletter"])
			htm = append(htm, fmt.Sprintf(`<p style="margin:0 0 18px"><a href="%s" style="display:inline-block;background:%s;color:%s;padding:12px 20px;border-radius:8px;text-decoration:none;font-weight:600">%s</a></p>`,
				html.EscapeString(w.x.NewsletterURL), primary, onPrimary, html.EscapeString(w.l["newsletter"])))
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
	// the venue's address and contact details under every email
	if c := w.contactLines(); len(c) > 0 {
		txt = append(txt, strings.Join(c, "\n"))
		var b strings.Builder
		b.WriteString(`<p style="margin:8px 0 0;padding-top:16px;border-top:1px solid #eeecf3;color:#6b6878;font-size:13px;line-height:1.5">`)
		b.WriteString(`<strong style="color:#16151a">` + html.EscapeString(w.v.Name) + `</strong>`)
		ct := w.v.Contact
		if a := ct.Address(); a != "" {
			b.WriteString("<br>" + html.EscapeString(a))
		}
		if ct.Phone != "" {
			tel := strings.Map(func(r rune) rune {
				if r == '+' || r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, ct.Phone)
			b.WriteString(`<br>` + html.EscapeString(w.l["phone"]) + `: <a href="tel:` + html.EscapeString(tel) + `" style="color:inherit">` + html.EscapeString(ct.Phone) + `</a>`)
		}
		if ct.Email != "" {
			b.WriteString(`<br>` + html.EscapeString(w.l["email"]) + `: <a href="mailto:` + html.EscapeString(ct.Email) + `" style="color:inherit">` + html.EscapeString(ct.Email) + `</a>`)
		}
		if ct.Website != "" {
			b.WriteString(`<br><a href="` + html.EscapeString(ct.Website) + `" style="color:inherit">` + html.EscapeString(ct.Website) + `</a>`)
		}
		b.WriteString(`</p>`)
		htm = append(htm, b.String())
	}
	txt = append(txt, "--\n"+footer)
	page := fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head>`+
		`<body style="margin:0;padding:0;background:%s;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">`+
		`<table role="presentation" width="100%%" style="border-collapse:collapse;background:%s"><tr><td align="center" style="padding:24px 12px">`+
		`<table role="presentation" width="100%%" style="max-width:560px;border-collapse:separate;background:#ffffff;border-radius:12px;overflow:hidden">`+
		`%s`+
		`<tr><td style="padding:28px;color:#16151a;font-size:15px;line-height:1.55">%s</td></tr></table>`+
		`<p style="color:%s;font-size:12px;margin:16px 0 0">%s</p></td></tr></table></body></html>`,
		w.lang, html.EscapeString(subject), c.page, c.page, w.header(c), strings.Join(htm, ""), c.pageMuted, html.EscapeString(footer))
	return Rendered{Subject: subject, HTML: page, Text: strings.Join(txt, "\n\n") + "\n"}
}

// contactLines: the venue's name, address and contact details (text).
func (w *view) contactLines() []string {
	ct := w.v.Contact
	if ct == (engine.Contact{}) {
		return nil
	}
	out := []string{w.v.Name}
	if a := ct.Address(); a != "" {
		out = append(out, a)
	}
	if ct.Phone != "" {
		out = append(out, w.l["phone"]+": "+ct.Phone)
	}
	if ct.Email != "" {
		out = append(out, w.l["email"]+": "+ct.Email)
	}
	if ct.Website != "" {
		out = append(out, ct.Website)
	}
	return out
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

// Invite is a calendar invitation (iCalendar, RFC 5545/5546) for one or
// more bookings: METHOD:REQUEST to add or update the events, METHOD:CANCEL
// to remove them. Events keep their UID (booking id), and SEQUENCE grows
// with time, so a later email updates or removes what an earlier one added.
type Invite struct {
	Venue     engine.Venue
	Bookings  []store.Booking
	Lang      string
	Stamp     time.Time
	Cancel    bool
	Organizer string // the venue's address (ORGANIZER)
	Manage    func(store.Booking) string
}

func (in Invite) ics() []byte {
	ctl := func(s string) string { // RFC 5545 forbids control characters in TEXT
		return strings.Map(func(r rune) rune {
			if r < 0x20 && r != '\n' || r == 0x7f {
				return -1
			}
			return r
		}, s)
	}
	escR := strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`)
	paramR := strings.NewReplacer(`"`, "", ";", " ", ":", " ", ",", " ", "\n", " ")
	esc := struct{ Replace func(string) string }{func(s string) string { return escR.Replace(ctl(s)) }}
	param := struct{ Replace func(string) string }{func(s string) string { return paramR.Replace(ctl(s)) }}
	l := catalog[in.Lang].Labels
	v, br := in.Venue, brand.Get()
	f := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	method := "REQUEST"
	if in.Cancel {
		method = "CANCEL"
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//" + esc.Replace(br.Name) + "//booking//EN", "CALSCALE:GREGORIAN", "METHOD:" + method}
	where := v.Name
	if a := v.Contact.Address(); a != "" {
		where += ", " + a
	}
	for _, b := range in.Bookings {
		offer := b.OfferID
		for _, o := range v.Offers {
			if o.ID == b.OfferID {
				offer = o.Name.Get(in.Lang)
			}
		}
		desc := []string{l["reference"] + ": " + Reference(b.ID), strings.ReplaceAll(l["guests_line"], "{n}", fmt.Sprint(b.Guests))}
		if v.Contact.Phone != "" {
			desc = append(desc, l["phone"]+": "+v.Contact.Phone)
		}
		if v.Contact.Email != "" {
			desc = append(desc, l["email"]+": "+v.Contact.Email)
		}
		manage := ""
		if in.Manage != nil && !in.Cancel {
			manage = in.Manage(b)
		}
		if manage != "" {
			desc = append(desc, l["manage_plain"]+": "+manage)
		}
		status := "CONFIRMED"
		if in.Cancel {
			status = "CANCELLED"
		}
		lines = append(lines, "BEGIN:VEVENT",
			"UID:"+b.ID+"@"+br.Domain,
			// grows with time in 1/10 s (above the earlier seconds-based
			// values; fits 32 bits until 2030)
			"SEQUENCE:"+fmt.Sprint(max(0, (in.Stamp.UnixMilli()-1_700_000_000_000)/100)),
			"DTSTAMP:"+f(in.Stamp), "DTSTART:"+f(b.Start), "DTEND:"+f(b.End),
			"SUMMARY:"+esc.Replace(offer+" – "+v.Name),
			"LOCATION:"+esc.Replace(where),
			"DESCRIPTION:"+esc.Replace(strings.Join(desc, "\n")),
			"STATUS:"+status, "TRANSP:OPAQUE")
		if in.Organizer != "" {
			lines = append(lines, `ORGANIZER;CN="`+param.Replace(v.Name)+`":mailto:`+in.Organizer)
		}
		if engine.ValidEmail(b.Email) {
			lines = append(lines, `ATTENDEE;CN="`+param.Replace(b.Name)+`";ROLE=REQ-PARTICIPANT;PARTSTAT=ACCEPTED;RSVP=FALSE:mailto:`+b.Email)
		}
		if manage != "" {
			lines = append(lines, "URL:"+manage)
		}
		if v.Contact.Website != "" && manage == "" {
			lines = append(lines, "URL:"+v.Contact.Website)
		}
		if !in.Cancel {
			alarm := strings.NewReplacer("{offer}", offer, "{venue}", v.Name).Replace(l["invite_alarm"])
			lines = append(lines, "BEGIN:VALARM", "ACTION:DISPLAY", "TRIGGER:-PT1H", "DESCRIPTION:"+esc.Replace(alarm), "END:VALARM")
		}
		lines = append(lines, "END:VEVENT")
	}
	lines = append(lines, "END:VCALENDAR")
	var out strings.Builder
	for _, line := range lines {
		// fold lines longer than 75 octets (RFC 5545), not inside a UTF-8
		// sequence; continuation lines start with a space
		max := 75
		for len(line) > max {
			cut := max
			for cut > 1 && line[cut]&0xC0 == 0x80 {
				cut--
			}
			out.WriteString(line[:cut] + "\r\n ")
			line = line[cut:]
			max = 74
		}
		out.WriteString(line + "\r\n")
	}
	return []byte(out.String())
}

// Attachments returns the invitation as email attachments: one file per
// booking (calendar apps take one event per invitation). Sent as plain
// attachments: Gmail and Apple Calendar offer to add them; Outlook shows
// a file rather than a meeting card (Resend can't send a calendar part).
func (in Invite) Attachments() []Attachment {
	method, name := "REQUEST", "invite"
	if in.Cancel {
		method, name = "CANCEL", "cancel"
	}
	var out []Attachment
	for i, b := range in.Bookings {
		one := in
		one.Bookings = []store.Booking{b}
		file := name + ".ics"
		if len(in.Bookings) > 1 {
			file = fmt.Sprintf("%s-%d.ics", name, i+1)
		}
		out = append(out, Attachment{Filename: file, ContentType: "text/calendar; charset=utf-8; method=" + method, Content: one.ics()})
	}
	return out
}

// colours of an email: the venue's email look, else the widget's colours,
// else the defaults; text colours on top of them follow their brightness.
type colours struct{ headBg, headFg, accent, onAccent, page, pageMuted string }

func (w *view) colours() colours {
	l, th := w.v.Emails.Look, w.v.Theme
	primary := firstOf(th.Primary, brand.Get().Colors["primary"], "#5b3df5")
	c := colours{headBg: firstOf(l.HeaderBg, primary), accent: firstOf(l.Accent, primary), page: firstOf(l.Background, "#f4f3f8")}
	onPrimary := firstOf(th.OnPrimary, "#ffffff")
	c.headFg = l.HeaderFg
	if c.headFg == "" {
		c.headFg = onPrimary
		if l.HeaderBg != "" {
			c.headFg = textOn(l.HeaderBg)
		}
	}
	c.onAccent = onPrimary
	if l.Accent != "" {
		c.onAccent = textOn(l.Accent)
	}
	c.pageMuted = "#8a8794"
	if dark(c.page) {
		c.pageMuted = "#c9c6d2"
	}
	return c
}

// header: the venue's name on the header colour, its logo above the name,
// or a banner image across the top.
func (w *view) header(c colours) string {
	name := html.EscapeString(w.v.Name)
	l, src := w.v.Emails.Look, html.EscapeString(w.x.ImageURL)
	if src != "" && l.ImageW > 0 && l.ImageH > 0 {
		switch l.Header {
		case "banner":
			h := clamp(l.ImageH*560/l.ImageW, 1, 400) // at most 400 px high
			return fmt.Sprintf(`<tr><td style="background:%s;padding:0;line-height:0"><img src="%s" width="560" height="%d" alt="%s" style="display:block;width:100%%;max-width:560px;height:auto;border:0"></td></tr>`,
				c.headBg, src, h, name)
		case "logo":
			// at most 80 px high and 240 px wide, never enlarged
			wd, ht := l.ImageW, l.ImageH
			if ht > 80 {
				wd, ht = wd*80/ht, 80
			}
			if wd > 240 {
				wd, ht = 240, ht*240/wd
			}
			wd, ht = clamp(wd, 1, 240), clamp(ht, 1, 80)
			return fmt.Sprintf(`<tr><td align="center" style="background:%s;color:%s;padding:24px 28px 18px;text-align:center"><img src="%s" width="%d" height="%d" alt="" style="display:block;margin:0 auto 10px;border:0;height:auto;max-width:100%%"><div style="font-size:18px;font-weight:700">%s</div></td></tr>`,
				c.headBg, c.headFg, src, wd, ht, name)
		}
	}
	return fmt.Sprintf(`<tr><td style="background:%s;color:%s;padding:20px 28px;font-size:20px;font-weight:700">%s</td></tr>`, c.headBg, c.headFg, name)
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// dark: a "#rrggbb" colour on which white text reads better than black.
func dark(hex string) bool {
	if len(hex) != 7 || hex[0] != '#' {
		return false
	}
	var r, g, b int
	if _, err := fmt.Sscanf(hex[1:], "%02x%02x%02x", &r, &g, &b); err != nil {
		return false
	}
	// relative brightness (ITU-R BT.601), 0..255
	return (299*r+587*g+114*b)/1000 < 150
}

func textOn(bg string) string {
	if dark(bg) {
		return "#ffffff"
	}
	return "#16151a"
}

func clamp(n, lo, hi int) int { return max(lo, min(n, hi)) }
