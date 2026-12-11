package booking

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/xlsx"
)

//go:embed i18n/export.*.json
var exportFS embed.FS

// ExportLangs: the languages of the guest export.
var ExportLangs = engine.Langs

var exportTexts = sync.OnceValue(func() map[string]map[string]string {
	m := map[string]map[string]string{}
	for _, l := range ExportLangs {
		b, err := exportFS.ReadFile("i18n/export." + l + ".json")
		if err != nil {
			panic(err)
		}
		t := map[string]string{}
		if err := json.Unmarshal(b, &t); err != nil {
			panic(err)
		}
		m[l] = t
	}
	return m
})

// ExportGuestXLSX is the guest's data (GDPR art. 15) as an Excel file the
// venue can send them: their details and the team's note, every booking,
// and the files kept with them, in lang (the venue's language if empty).
// It returns the file and a name for it.
func (s *Service) ExportGuestXLSX(ctx context.Context, venueID, key, lang string) ([]byte, string, error) {
	ex, err := s.ExportGuest(ctx, venueID, key)
	if err != nil {
		return nil, "", err
	}
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, "", err
	}
	v := e.Venue()
	if _, ok := exportTexts()[lang]; !ok {
		lang = v.DefaultLang
	}
	if _, ok := exportTexts()[lang]; !ok {
		lang = "en"
	}
	tx := exportTexts()[lang]
	t := func(k string, kv ...string) string {
		return strings.NewReplacer(kv...).Replace(tx[k])
	}
	loc, err := time.LoadLocation(v.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	dateFmt := "02.01.2006"
	if lang == "en" {
		dateFmt = "02/01/2006"
	}
	clock := "15:04"
	if v.TimeFormat == "12h" {
		clock = "3:04 PM"
	}
	day := func(x time.Time) string { return x.In(loc).Format(dateFmt) }
	hm := func(x time.Time) string { return x.In(loc).Format(clock) }
	offers := map[string]string{}
	for _, o := range v.Offers {
		offers[o.ID] = o.Name.Get(lang)
	}

	g := ex.Guest
	name := g.Name
	if name == "" {
		name = firstNonEmpty(g.Email, g.Phone)
	}
	row := func(label, value string) []xlsx.Cell {
		if value == "" {
			return nil
		}
		return []xlsx.Cell{xlsx.Head(label), xlsx.Wrap(value)}
	}
	num := func(label string, n int) []xlsx.Cell {
		return []xlsx.Cell{xlsx.Head(label), xlsx.Text(strconv.Itoa(n))}
	}
	guest := [][]xlsx.Cell{
		{xlsx.Head(t("title", "{venue}", v.Name, "{name}", name))},
		{xlsx.Text(t("asOf", "{when}", day(ex.Exported)+" "+hm(ex.Exported)))},
		{xlsx.Text(t("intro", "{venue}", v.Name))},
		{},
		row(t("name"), g.Name),
	}
	var p struct{ sal, street, zip, city, country, phone2 string }
	if g.Profile != nil {
		if g.Profile.Salutation != "" {
			p.sal = tx["sal_"+g.Profile.Salutation]
		}
		p.street, p.zip, p.city, p.country, p.phone2 = g.Profile.Street, g.Profile.Zip, g.Profile.City, g.Profile.Country, g.Profile.Phone2
	}
	addr := strings.TrimSpace(strings.Join(nonEmpty(p.street, strings.TrimSpace(p.zip+" "+p.city), p.country), ", "))
	guest = append(guest,
		row(t("salutation"), p.sal),
		row(t("company"), g.Company),
		row(t("email"), g.Email),
		row(t("phone"), g.Phone),
		row(t("phone2"), p.phone2),
		row(t("address"), addr),
		row(t("tags"), strings.Join(g.Tags, ", ")),
		row(t("note"), g.Note),
		num(t("visits"), g.Visits),
		num(t("upcoming"), g.Upcoming),
		num(t("cancelled"), g.Cancelled),
		num(t("noShows"), g.NoShows),
		[]xlsx.Cell{xlsx.Head(t("spent")), xlsx.Text(money(g.Spent, lang))},
	)
	// the venue's own fields, as the team named them
	fieldText := func(f engine.Field, val string) string {
		switch f.Type {
		case engine.FieldChoice:
			for _, o := range f.Options {
				if o.ID == val {
					return o.Name.Get(lang)
				}
			}
		case engine.FieldCheck:
			return tx["yes"]
		case engine.FieldDate:
			if d, err := time.Parse("2006-01-02", val); err == nil {
				return d.Format(dateFmt)
			}
		}
		return val
	}
	// newsletter consent, with the text the guest agreed to
	if c := g.Profile.NewsletterConsent(); c != nil {
		st := t("nl_pending", "{date}", day(c.AskedAt))
		switch {
		case c.Status == store.ConsentConfirmed && c.ConfirmedAt != nil:
			st = t("nl_confirmed", "{date}", day(*c.ConfirmedAt))
		case c.Status == store.ConsentUnsubscribed && c.UnsubscribedAt != nil:
			st = t("nl_unsubscribed", "{date}", day(*c.UnsubscribedAt))
		}
		guest = append(guest, row(t("newsletter"), st), row(t("nl_text"), c.Text))
	}
	var bookingFields []engine.Field
	for _, f := range v.Fields {
		switch f.For {
		case engine.ForGuest:
			if g.Profile != nil && g.Profile.Fields[f.ID] != "" {
				guest = append(guest, row(f.Name.Get(lang), fieldText(f, g.Profile.Fields[f.ID])))
			}
		case engine.ForBooking:
			bookingFields = append(bookingFields, f)
		}
	}

	bookings := [][]xlsx.Cell{{
		xlsx.Head(t("date")), xlsx.Head(t("time")), xlsx.Head(t("offer")), xlsx.Head(t("guests")), xlsx.Head(t("status")),
		xlsx.Head(t("price")), xlsx.Head(t("deposit")), xlsx.Head(t("channel")), xlsx.Head(t("name")), xlsx.Head(t("email")),
		xlsx.Head(t("phone")), xlsx.Head(t("notes")), xlsx.Head(t("created")),
	}}
	widths := []float64{12, 14, 30, 9, 16, 11, 13, 13, 22, 28, 18, 40, 18}
	for _, f := range bookingFields {
		bookings[0] = append(bookings[0], xlsx.Head(f.Name.Get(lang)))
		widths = append(widths, 20)
	}
	when := map[string]string{}
	for _, b := range ex.Bookings {
		when[b.ID] = day(b.Start) + " " + hm(b.Start)
		status := tx["st_"+string(b.Status)]
		if status == "" {
			status = string(b.Status)
		}
		ch := tx["ch_"+string(b.Channel)]
		bookings = append(bookings, []xlsx.Cell{
			xlsx.Text(day(b.Start)), xlsx.Text(hm(b.Start) + "–" + hm(b.End)), xlsx.Text(firstNonEmpty(offers[b.OfferID], b.OfferID)),
			xlsx.Num(float64(b.Guests)), xlsx.Text(status), xlsx.Money(b.Price), xlsx.Money(b.Deposit), xlsx.Text(ch),
			xlsx.Text(b.Name), xlsx.Text(b.Email), xlsx.Text(b.Phone), xlsx.Wrap(b.Notes),
			xlsx.Text(day(b.CreatedAt) + " " + hm(b.CreatedAt)),
		})
		last := len(bookings) - 1
		for _, f := range bookingFields {
			cell := xlsx.Cell{}
			if val := b.Fields[f.ID]; val != "" {
				cell = xlsx.Wrap(fieldText(f, val))
			}
			bookings[last] = append(bookings[last], cell)
		}
	}
	sheets := []xlsx.Sheet{
		{Name: t("sheetGuest"), Widths: []float64{26, 60}, Rows: dropNil(guest)},
		{Name: t("sheetBookings"), Widths: widths, Rows: bookings},
	}
	if len(ex.Attachments) > 0 {
		files := [][]xlsx.Cell{{xlsx.Head(t("file")), xlsx.Head(t("fileBooking")), xlsx.Head(t("fileSize")), xlsx.Head(t("fileAdded"))}}
		for _, a := range ex.Attachments {
			files = append(files, []xlsx.Cell{xlsx.Text(a.Name), xlsx.Text(when[a.BookingID]),
				xlsx.Num(float64((a.Size + 1023) / 1024)), xlsx.Text(day(a.CreatedAt) + " " + hm(a.CreatedAt))})
		}
		sheets = append(sheets, xlsx.Sheet{Name: t("sheetFiles"), Widths: []float64{40, 18, 12, 18}, Rows: files})
	}
	var buf bytes.Buffer
	if err := xlsx.Write(&buf, sheets); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fileSlug(t("fileName", "{venue}", v.Name, "{name}", name)) + ".xlsx", nil
}

var fileUnsafe = regexp.MustCompile(`[^\p{L}\p{N}._-]+`)

// fileSlug: a file name without spaces, slashes or quotes.
func fileSlug(s string) string {
	s = strings.Trim(fileUnsafe.ReplaceAllString(s, "-"), "-.")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	if s == "" {
		s = "export"
	}
	return s
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// dropNil leaves out the rows of empty fields (empty, non-nil rows stay as
// spacing).
func dropNil(rows [][]xlsx.Cell) [][]xlsx.Cell {
	var out [][]xlsx.Cell
	for _, r := range rows {
		if r != nil {
			out = append(out, r)
		}
	}
	return out
}

// money: cents as text, 1.234,50 (de) or 1,234.50 (en).
func money(cents int64, lang string) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole, frac := strconv.FormatInt(cents/100, 10), fmt.Sprintf("%02d", cents%100)
	sep, dec := ",", "."
	switch lang {
	case "de":
		sep, dec = ".", ","
	case "fr":
		sep, dec = "\u202f", ","
	}
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(r)
	}
	out := b.String() + dec + frac
	if neg {
		out = "-" + out
	}
	return out
}
