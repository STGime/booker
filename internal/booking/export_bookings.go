package booking

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/xlsx"
)

// MaxExportRows: bookings one export may hold (a narrower period beyond).
const MaxExportRows = 100000

// ExportBookingsXLSX is the venue's bookings from fromDate to toDate
// (YYYY-MM-DD, both included; empty = no limit on that side) as an Excel
// file, one row per booking with the resources it takes, in time order.
// Cancelled bookings only with cancelled. It returns the file and a name.
func (s *Service) ExportBookingsXLSX(ctx context.Context, venueID, fromDate, toDate string, cancelled bool, lang string) ([]byte, string, error) {
	e, err := s.Engine(ctx, venueID)
	if err != nil {
		return nil, "", err
	}
	v := e.Venue()
	loc := e.Location()
	// the period: whole business dates; open sides reach far enough
	from := time.Date(2000, 1, 1, 0, 0, 0, 0, loc)
	to := s.Now().AddDate(20, 0, 0)
	if fromDate != "" {
		f, _, err := dayRange(e, fromDate)
		if err != nil {
			return nil, "", fmt.Errorf("%w: from is a date (YYYY-MM-DD)", ErrInvalid)
		}
		from = f
	}
	if toDate != "" {
		_, t, err := dayRange(e, toDate)
		if err != nil {
			return nil, "", fmt.Errorf("%w: to is a date (YYYY-MM-DD)", ErrInvalid)
		}
		to = t
	}
	if fromDate != "" && toDate != "" && toDate < fromDate {
		return nil, "", fmt.Errorf("%w: to is before from", ErrInvalid)
	}
	bs, err := s.Store.Bookings(ctx, venueID, from, to)
	if err != nil {
		return nil, "", err
	}
	var rows []store.Booking
	for _, b := range bs {
		if (fromDate != "" && b.Date < fromDate) || (toDate != "" && b.Date > toDate) {
			continue // the wider read covers late nights; dates decide
		}
		if b.Status == store.Cancelled && !cancelled {
			continue
		}
		rows = append(rows, b)
	}
	if len(rows) > MaxExportRows {
		return nil, "", fmt.Errorf("%w: more than %d bookings, choose a shorter period", ErrInvalid, MaxExportRows)
	}
	sort.Slice(rows, func(i, j int) bool {
		if !rows[i].Start.Equal(rows[j].Start) {
			return rows[i].Start.Before(rows[j].Start)
		}
		return rows[i].ID < rows[j].ID
	})
	// the resources each booking takes ("Bowlingbahn 3, Partytisch 2")
	as, err := s.Store.Allocations(ctx, venueID, from, to)
	if err != nil {
		return nil, "", err
	}

	if _, ok := exportTexts()[lang]; !ok {
		lang = v.DefaultLang
	}
	if _, ok := exportTexts()[lang]; !ok {
		lang = "en"
	}
	tx := exportTexts()[lang]
	t := func(k string, kv ...string) string { return strings.NewReplacer(kv...).Replace(tx[k]) }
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

	typeName := map[string]string{}
	for _, ty := range v.ResourceTypes {
		typeName[ty.ID] = ty.Name.Get(lang)
	}
	resName, order := map[string]string{}, map[string]int{}
	for i, r := range v.Resources {
		resName[r.ID] = strings.TrimSpace(typeName[r.TypeID] + " " + r.Name)
		order[r.ID] = i
	}
	byBooking := map[string][]string{}
	for _, a := range as {
		if a.BookingID == "" {
			continue
		}
		byBooking[a.BookingID] = append(byBooking[a.BookingID], a.ResourceID)
	}
	resources := func(id string) string {
		ids := byBooking[id]
		sort.SliceStable(ids, func(i, j int) bool { return order[ids[i]] < order[ids[j]] })
		var out []string
		seen := map[string]bool{}
		for _, r := range ids {
			if seen[r] {
				continue
			}
			seen[r] = true
			out = append(out, firstNonEmpty(resName[r], r))
		}
		return strings.Join(out, ", ")
	}
	offers := map[string]string{}
	for _, o := range v.Offers {
		offers[o.ID] = o.Name.Get(lang)
	}
	var fields []engine.Field
	for _, f := range v.Fields {
		if f.For == engine.ForBooking {
			fields = append(fields, f)
		}
	}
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

	head := []xlsx.Cell{
		xlsx.Head(t("date")), xlsx.Head(t("time")), xlsx.Head(t("offer")), xlsx.Head(t("resources")), xlsx.Head(t("guests")),
		xlsx.Head(t("status")), xlsx.Head(t("price")), xlsx.Head(t("deposit")), xlsx.Head(t("channel")), xlsx.Head(t("name")),
		xlsx.Head(t("email")), xlsx.Head(t("phone")), xlsx.Head(t("notes")), xlsx.Head(t("created")),
	}
	widths := []float64{12, 14, 30, 30, 9, 16, 11, 13, 13, 22, 28, 18, 40, 18}
	for _, f := range fields {
		head = append(head, xlsx.Head(f.Name.Get(lang)))
		widths = append(widths, 20)
	}
	head = append(head, xlsx.Head(t("bookingId")))
	widths = append(widths, 24)
	out := [][]xlsx.Cell{head}
	for _, b := range rows {
		status := firstNonEmpty(tx["st_"+string(b.Status)], string(b.Status))
		row := []xlsx.Cell{
			xlsx.Text(day(b.Start)), xlsx.Text(hm(b.Start) + "–" + hm(b.End)), xlsx.Text(firstNonEmpty(offers[b.OfferID], b.OfferID)),
			xlsx.Wrap(resources(b.ID)), xlsx.Num(float64(b.Guests)), xlsx.Text(status), xlsx.Money(b.Price), xlsx.Money(b.Deposit),
			xlsx.Text(tx["ch_"+string(b.Channel)]), xlsx.Text(b.Name), xlsx.Text(b.Email), xlsx.Text(b.Phone), xlsx.Wrap(b.Notes),
			xlsx.Text(day(b.CreatedAt) + " " + hm(b.CreatedAt)),
		}
		for _, f := range fields {
			cell := xlsx.Cell{}
			if val := b.Fields[f.ID]; val != "" {
				cell = xlsx.Wrap(fieldText(f, val))
			}
			row = append(row, cell)
		}
		out = append(out, append(row, xlsx.Text(b.ID)))
	}
	var buf bytes.Buffer
	if err := xlsx.Write(&buf, []xlsx.Sheet{{Name: t("sheetAll"), Widths: widths, Rows: out}}); err != nil {
		return nil, "", err
	}
	rng := t("allRange")
	switch {
	case fromDate != "" && toDate != "":
		rng = fromDate + "-" + toDate
	case fromDate != "":
		rng = fromDate + "-"
	case toDate != "":
		rng = "-" + toDate
	}
	return buf.Bytes(), fileSlug(t("allFileName", "{venue}", v.Name, "{range}", rng)) + ".xlsx", nil
}
