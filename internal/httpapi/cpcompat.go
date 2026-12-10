package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// A migration aid: endpoints shaped like CentralPlanner's API v1 (/api/…),
// so a venue's existing integrations keep working after switching. They
// take one of the venue's API keys in the x-api-key header (or the apikey
// query parameter, as CentralPlanner allows). Mapping:
//   - areas: the venue's offers (what guests book; default duration = the
//     offer's first duration), tables: its resources (area_id = the first
//     offer that books their type)
//   - contacts: guests (id = guest key), tags: guest tags (id = the name),
//     custom_field_types: the venue's own fields
//   - bookings: bookings; statuses mapped (requested = open, confirmed =
//     accepted or auto_accepted for online bookings, cancelled = declined,
//     no-show = no_show, past = completed)
//
// Ids are strings here (CentralPlanner's are numbers). Configuration
// (areas, tables, tags, field types) and contacts are read-only; bookings
// can be read, made (POST /api/reservations, validated like the widget)
// and cancelled (DELETE).

type cpKey struct{}

// cpErr answers in CentralPlanner's error shape.
func cpErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": code, "description": msg})
}

func cpFail(w http.ResponseWriter, err error) {
	switch code := booking.ErrorCode(err); {
	case code == "not_found":
		cpErr(w, 404, "not-found", "record not found")
	case code == "unavailable":
		cpErr(w, 422, "unprocessable-entity", "the slot is no longer available")
	case strings.HasPrefix(code, "invalid") || code == "unknown_offer" || code == "in_past" || code == "too_late" || code == "wrong_state":
		cpErr(w, 422, "unprocessable-entity", err.Error())
	case code == "busy":
		cpErr(w, 409, "busy", "try again in a moment")
	default:
		fail(w, err)
	}
}

// cpAuth: a venue API key with at least the given access level.
func (a *API) cpAuth(need string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("x-api-key")
		if tok == "" {
			tok = r.URL.Query().Get("apikey")
		}
		if !booking.LooksLikeAPIKey(tok) {
			cpErr(w, 401, "not-authorized", "authentication is required and has not been provided")
			return
		}
		ip := a.clientIP(r)
		if a.badKey.full(ip) {
			cpErr(w, 429, "rate-limited", "too many invalid API keys from this address")
			return
		}
		k, err := a.svc.AuthAPIKey(r.Context(), tok)
		if errors.Is(err, booking.ErrAPIKey) {
			a.badKey.allow(ip)
			cpErr(w, 401, "not-authorized", "invalid or revoked API key")
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		if !a.keyLim.allow(k.ID) {
			cpErr(w, 429, "rate-limited", "too many requests for this API key")
			return
		}
		if store.RoleLevel(k.Scope) < store.RoleLevel(need) {
			cpErr(w, 403, "forbidden", "this API key needs "+need+" access")
			return
		}
		ctx := context.WithValue(r.Context(), cpKey{}, k)
		ctx = context.WithValue(ctx, ctxKey{}, principal{UserID: "key:" + k.ID[:12], Email: "API key " + k.Name, Key: &k})
		h(w, r.WithContext(ctx))
	}
}

func cpVenue(r *http.Request) string { return r.Context().Value(cpKey{}).(store.APIKey).VenueID }

func (a *API) cpRoutes(m interface {
	HandleFunc(string, http.HandlerFunc)
}) {
	m.HandleFunc("GET /api/check_connection", a.cpAuth("view", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"status": "ok"})
	}))
	m.HandleFunc("GET /api/me", a.cpAuth("view", a.cpMe))
	m.HandleFunc("GET /api/availabilities", a.cpAuth("view", a.cpAvailabilities))
	m.HandleFunc("POST /api/reservations", a.cpAuth("book", a.cpReserve))
	m.HandleFunc("GET /api/bookings", a.cpAuth("view", a.cpBookings))
	m.HandleFunc("GET /api/bookings/count", a.cpAuth("view", a.cpBookingCount))
	m.HandleFunc("GET /api/bookings/{id}", a.cpAuth("view", a.cpBooking))
	m.HandleFunc("DELETE /api/bookings/{id}", a.cpAuth("book", a.cpCancel))
	m.HandleFunc("GET /api/areas", a.cpAuth("view", a.cpAreas))
	m.HandleFunc("GET /api/areas/{id}", a.cpAuth("view", a.cpArea))
	m.HandleFunc("GET /api/tables", a.cpAuth("view", a.cpTables))
	m.HandleFunc("GET /api/tables/{id}", a.cpAuth("view", a.cpTable))
	m.HandleFunc("GET /api/contacts", a.cpAuth("book", a.cpContacts))
	m.HandleFunc("GET /api/contacts/search", a.cpAuth("book", a.cpContacts))
	m.HandleFunc("GET /api/contacts/count", a.cpAuth("book", a.cpContactCount))
	m.HandleFunc("GET /api/contacts/{id}", a.cpAuth("book", a.cpContact))
	m.HandleFunc("GET /api/tags", a.cpAuth("book", a.cpTags))
	m.HandleFunc("GET /api/tags/search", a.cpAuth("book", a.cpTags))
	m.HandleFunc("GET /api/tags/{id}", a.cpAuth("book", a.cpTag))
	m.HandleFunc("GET /api/custom_field_types", a.cpAuth("view", a.cpFieldTypes))
	m.HandleFunc("GET /api/custom_field_types/{id}", a.cpAuth("view", a.cpFieldTypes))
	// writes this API keeps in the admin (or /v1)
	readOnly := func(w http.ResponseWriter, r *http.Request) {
		cpErr(w, 405, "not-supported", "this is read-only here: change it in the admin or with the /v1 API (see /v1/docs)")
	}
	for _, p := range []string{"POST /api/areas", "PUT /api/areas/{id}", "DELETE /api/areas/{id}", "POST /api/tables", "PUT /api/tables/{id}",
		"DELETE /api/tables/{id}", "POST /api/contacts", "PUT /api/contacts/{id}", "DELETE /api/contacts/{id}", "POST /api/tags",
		"PUT /api/tags/{id}", "DELETE /api/tags/{id}", "POST /api/bookings", "PUT /api/bookings/{id}"} {
		m.HandleFunc(p, a.cpAuth("view", readOnly))
	}
}

// ---- account ----

func (a *API) cpMe(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	k := r.Context().Value(cpKey{}).(store.APIKey)
	writeJSON(w, 200, map[string]any{
		"user": map[string]any{"id": k.ID[:12], "username": k.Name, "mail": nil},
		"accounts": []map[string]any{{"id": v.ID, "name": v.Name, "fullname": v.Name, "industry": v.Industry, "mail": v.Contact.Email,
			"speech": v.DefaultLang, "timezone": v.TimeZone, "phone": v.Contact.Phone, "city": v.Contact.City, "zip": v.Contact.Zip,
			"street": v.Contact.Street, "description": v.Description.Get(v.DefaultLang), "daily_summary_hour": v.Emails.Summary()}},
	})
}

// ---- areas and tables ----

func cpOfferName(o engine.Offer, lang string) string { return o.Name.Get(lang) }

func (a *API) cpAreaJSON(v engine.Venue, o engine.Offer, pos int, withTables bool) map[string]any {
	dur := 0
	if len(o.Durations) > 0 {
		dur = int(o.Durations[0])
	}
	m := map[string]any{"id": o.ID, "account_id": v.ID, "name": cpOfferName(o, v.DefaultLang), "position": pos + 1,
		"default_duration": dur, "max_slots": o.MaxGuests, "online_status": true}
	if withTables {
		var ts []map[string]any
		for i, res := range v.Resources {
			if o.Needs(res.TypeID) {
				ts = append(ts, cpTableJSON(v, res, i))
			}
		}
		m["tables"] = ts
	}
	return m
}

func cpTableJSON(v engine.Venue, res engine.Resource, pos int) map[string]any {
	area := ""
	for _, o := range v.Offers {
		if o.Needs(res.TypeID) {
			area = o.ID
			break
		}
	}
	online := true
	for _, t := range v.ResourceTypes {
		if t.ID == res.TypeID && t.OnlineOff != nil {
			online = false
		}
	}
	if res.OnlineOff != nil {
		online = false
	}
	return map[string]any{"id": res.ID, "account_id": v.ID, "area_id": area, "position": pos + 1, "people_count": max(res.Seats, res.Capacity),
		"name": res.Name, "online_status": online}
}

func (a *API) cpAreas(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	tables := strings.Contains(r.URL.Query().Get("includes"), "tables") || r.URL.Query().Get("includes") == "all"
	out := []map[string]any{}
	for i, o := range v.Offers {
		out = append(out, a.cpAreaJSON(v, o, i, tables))
	}
	writeJSON(w, 200, cpPage(r, out))
}

func (a *API) cpArea(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	for i, o := range v.Offers {
		if o.ID == r.PathValue("id") {
			writeJSON(w, 200, a.cpAreaJSON(v, o, i, true))
			return
		}
	}
	cpFail(w, store.ErrNotFound)
}

func (a *API) cpTables(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	out := []map[string]any{}
	for i, res := range v.Resources {
		out = append(out, cpTableJSON(v, res, i))
	}
	writeJSON(w, 200, cpPage(r, out))
}

func (a *API) cpTable(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	for i, res := range v.Resources {
		if res.ID == r.PathValue("id") {
			writeJSON(w, 200, cpTableJSON(v, res, i))
			return
		}
	}
	cpFail(w, store.ErrNotFound)
}

// cpPage: page and perpage (at most 250) over a list.
func cpPage[T any](r *http.Request, all []T) []T {
	per, _ := strconv.Atoi(r.URL.Query().Get("perpage"))
	if per <= 0 || per > 250 {
		per = 250
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	from := (page - 1) * per
	if from >= len(all) {
		return []T{}
	}
	return all[from:min(from+per, len(all))]
}

// ---- availability and reservations ----

func (a *API) cpAvailabilities(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	people, err := strconv.Atoi(qs.Get("people_count"))
	if err != nil || people < 1 {
		cpErr(w, 422, "unprocessable-entity", "people_count is required")
		return
	}
	from, to := qs.Get("date"), qs.Get("date")
	if from == "" {
		from, to = qs.Get("date_from"), qs.Get("date_to")
	}
	if from == "" || to == "" {
		cpErr(w, 422, "unprocessable-entity", "date, or date_from and date_to, are required")
		return
	}
	if d, err := time.Parse("2006-01-02", to); err != nil || d.After(a.svc.Now().AddDate(1, 0, 1)) {
		cpErr(w, 422, "unprocessable-entity", "dates are YYYY-MM-DD, at most a year ahead")
		return
	}
	venueID := cpVenue(r)
	e, err := a.svc.Engine(r.Context(), venueID)
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	type slot struct {
		Start    time.Time `json:"start"`
		AreaID   string    `json:"area_id"`
		AreaName string    `json:"area_name"`
		Duration int       `json:"duration"`
	}
	days := map[string][]slot{}
	var dates []string
	for _, o := range v.Offers {
		if qs.Get("area_id") != "" && qs.Get("area_id") != o.ID {
			continue
		}
		if len(o.Durations) == 0 || people < o.MinGuests || o.MaxGuests > 0 && people > o.MaxGuests {
			continue
		}
		q := engine.Query{OfferID: o.ID, Guests: people, Duration: o.Durations[0], Channel: engine.Online}
		ds, err := a.svc.AvailabilityRange(r.Context(), venueID, q, from, to)
		if err != nil {
			cpFail(w, err)
			return
		}
		for _, d := range ds {
			if _, ok := days[d.Date]; !ok {
				days[d.Date] = []slot{}
				dates = append(dates, d.Date)
			}
			for _, op := range d.Options {
				days[d.Date] = append(days[d.Date], slot{Start: op.Start.In(e.Location()), AreaID: o.ID, AreaName: cpOfferName(o, v.DefaultLang), Duration: int(o.Durations[0])})
			}
		}
	}
	sort.Strings(dates)
	out := []map[string]any{}
	for _, d := range dates {
		ss := days[d]
		sort.SliceStable(ss, func(i, j int) bool { return ss[i].Start.Before(ss[j].Start) })
		out = append(out, map[string]any{"date": d, "slots": ss})
	}
	writeJSON(w, 200, map[string]any{"days": out})
}

type cpCustomField struct {
	Name   string `json:"name"`
	TypeID string `json:"custom_field_type_id"`
}

func (a *API) cpReserve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reservation struct {
			Start        time.Time       `json:"start"`
			AreaID       json.RawMessage `json:"area_id"`
			PeopleCount  int             `json:"people_count"`
			Note         string          `json:"note"`
			SkipMail     bool            `json:"skip_confirmation_mail"`
			Newsletter   bool            `json:"newsletter_opt_in"`
			CustomFields []cpCustomField `json:"custom_fields"`
			Contact      struct {
				First        string          `json:"first"`
				Last         string          `json:"last"`
				Mail         string          `json:"mail"`
				Phone        string          `json:"phone"`
				CustomFields []cpCustomField `json:"custom_fields"`
			} `json:"contact"`
		} `json:"reservation"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		cpErr(w, 422, "unprocessable-entity", "invalid JSON: "+err.Error())
		return
	}
	res := in.Reservation
	area := strings.Trim(string(res.AreaID), `"`)
	if res.Start.IsZero() || area == "" || res.PeopleCount < 1 || strings.TrimSpace(res.Contact.Last) == "" {
		cpErr(w, 422, "unprocessable-entity", "start, area_id, people_count and contact.last are required")
		return
	}
	venueID := cpVenue(r)
	e, err := a.svc.Engine(r.Context(), venueID)
	if err != nil {
		cpFail(w, err)
		return
	}
	o, ok := e.Offer(area)
	if !ok || len(o.Durations) == 0 {
		cpErr(w, 422, "unprocessable-entity", "unknown area_id")
		return
	}
	req := booking.Request{OfferID: o.ID, Guests: res.PeopleCount, Duration: o.Durations[0], Start: res.Start,
		Name: strings.TrimSpace(res.Contact.First + " " + res.Contact.Last), Email: res.Contact.Mail, Phone: res.Contact.Phone,
		Notes: res.Note, Lang: e.Venue().DefaultLang, Newsletter: res.Newsletter, Channel: engine.Online}
	if len(o.Price.Categories) > 0 { // CentralPlanner has no guest categories: all in the first
		req.Selection.Categories = map[string]int{o.Price.Categories[0].ID: res.PeopleCount}
	}
	if fs := append(res.CustomFields, res.Contact.CustomFields...); len(fs) > 0 {
		req.Fields = map[string]string{}
		for _, f := range fs {
			req.Fields[f.TypeID] = f.Name
		}
	}
	// the business date: the start's day, or the day before (a 00:30 start
	// can belong to the evening before)
	local := res.Start.In(e.Location())
	var b store.Booking
	for _, d := range []string{local.Format("2006-01-02"), local.AddDate(0, 0, -1).Format("2006-01-02")} {
		req.Date = d
		if b, err = a.svc.Book(r.Context(), venueID, req); !errors.Is(err, engine.ErrUnavailable) && !errors.Is(err, engine.ErrDate) {
			break
		}
	}
	if err != nil {
		cpFail(w, err)
		return
	}
	a.notify(r.Context(), notify.Booked, b, engine.Online, "", !res.SkipMail)
	writeJSON(w, 201, a.cpBookingJSON(r.Context(), e, b, "all"))
}

// ---- bookings ----

func cpStatus(b store.Booking, now time.Time) string {
	switch {
	case b.Status == store.Cancelled:
		return "declined"
	case b.Status == store.Requested || b.Status == store.PendingPayment:
		return "open"
	case b.Stage == store.StageNoShow:
		return "no_show"
	case !now.Before(b.End):
		return "completed"
	case !now.Before(b.Start):
		return "currently_active"
	case b.Channel == engine.Online:
		return "auto_accepted"
	}
	return "accepted"
}

func (a *API) cpBookingJSON(ctx context.Context, e *engine.Engine, b store.Booking, includes string) map[string]any {
	v := e.Venue()
	local := b.Start.In(e.Location())
	typ := "SingleBooking"
	if b.SeriesID != "" {
		typ = "RecurringBooking"
	}
	m := map[string]any{"id": b.ID, "account_id": b.VenueID, "type": typ, "group_id": nilIfEmpty(b.SeriesID), "area_id": b.OfferID,
		"contact_id": b.GuestKey, "date": local.Format("2006-01-02"), "hour": local.Hour(), "minute": local.Minute(),
		"start": local, "number_guests": b.Guests, "duration": int(b.End.Sub(b.Start).Minutes()), "status": cpStatus(b, a.svc.Now()),
		"webform": b.Channel == engine.Online, "note": b.Notes, "created_at": b.CreatedAt, "updated_at": b.CreatedAt}
	inc := func(x string) bool { return includes == "all" || strings.Contains(" "+includes+" ", " "+x+" ") }
	if inc("contact") {
		first, last := splitName(b.Name)
		m["contact"] = map[string]any{"id": b.GuestKey, "first": first, "last": last, "mail": b.Email, "phone": b.Phone}
	}
	if inc("area") {
		if o, ok := e.Offer(b.OfferID); ok {
			m["area"] = a.cpAreaJSON(v, o, 0, false)
		}
	}
	if inc("tables") {
		ts := []map[string]any{}
		if allocs, err := a.svc.Store.Allocations(ctx, b.VenueID, b.Start.Add(-time.Hour), b.End.Add(time.Hour)); err == nil {
			seen := map[string]bool{}
			for _, al := range allocs {
				for i, res := range v.Resources {
					if al.BookingID == b.ID && res.ID == al.ResourceID && !seen[res.ID] {
						seen[res.ID] = true
						ts = append(ts, cpTableJSON(v, res, i))
					}
				}
			}
		}
		m["tables"] = ts
	}
	if inc("custom_fields") {
		fs := []map[string]any{}
		for _, f := range v.Fields {
			if val := b.Fields[f.ID]; val != "" && f.For == engine.ForBooking {
				fs = append(fs, map[string]any{"name": val, "type_name": f.Name.Get(v.DefaultLang), "custom_field_type_id": f.ID})
			}
		}
		m["custom_fields"] = fs
	}
	return m
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// splitName: "Ada Lovelace" -> Ada, Lovelace (the last word is the last name).
func splitName(n string) (string, string) {
	n = strings.TrimSpace(n)
	if i := strings.LastIndex(n, " "); i > 0 {
		return n[:i], n[i+1:]
	}
	return "", n
}

// cpDayBookings: the bookings of one date, or (no date) of the next year.
func (a *API) cpDayBookings(r *http.Request) ([]store.Booking, *engine.Engine, error) {
	venueID := cpVenue(r)
	e, err := a.svc.Engine(r.Context(), venueID)
	if err != nil {
		return nil, nil, err
	}
	from := a.svc.Now().Add(-24 * time.Hour)
	to := from.AddDate(1, 0, 0)
	date := r.URL.Query().Get("date")
	if date != "" {
		d, err := time.ParseInLocation("2006-01-02", date, e.Location())
		if err != nil {
			return nil, nil, booking.ErrInvalid
		}
		from, to = d.Add(-6*time.Hour), d.Add(36*time.Hour) // business dates can run past midnight
	}
	bs, err := a.svc.Store.Bookings(r.Context(), venueID, from, to)
	if err != nil {
		return nil, nil, err
	}
	out := bs[:0]
	for _, b := range bs {
		if (date == "" || b.Date == date) && b.Status != store.PendingPayment {
			out = append(out, b)
		}
	}
	return out, e, nil
}

func (a *API) cpBookings(w http.ResponseWriter, r *http.Request) {
	bs, e, err := a.cpDayBookings(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	order := r.URL.Query().Get("order")
	field, dir, _ := strings.Cut(order, "-")
	desc := dir == "desc"
	sort.SliceStable(bs, func(i, j int) bool {
		x, y := bs[i].Start, bs[j].Start
		if field == "created_at" {
			x, y = bs[i].CreatedAt, bs[j].CreatedAt
		}
		if x.Equal(y) {
			return bs[i].ID < bs[j].ID
		}
		return x.Before(y) != desc
	})
	bs = cpPage(r, bs)
	out := make([]map[string]any, len(bs))
	for i, b := range bs {
		out[i] = a.cpBookingJSON(r.Context(), e, b, r.URL.Query().Get("includes"))
	}
	writeJSON(w, 200, out)
}

func (a *API) cpBookingCount(w http.ResponseWriter, r *http.Request) {
	bs, _, err := a.cpDayBookings(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"total_entries": len(bs), "total_size": len(bs)})
}

// cpOwnBooking: a booking of the key's venue (another venue's is not found).
func (a *API) cpOwnBooking(r *http.Request) (store.Booking, *engine.Engine, error) {
	b, err := a.svc.Store.GetBooking(r.Context(), r.PathValue("id"))
	if err != nil {
		return b, nil, err
	}
	if b.VenueID != cpVenue(r) {
		return b, nil, store.ErrNotFound
	}
	e, err := a.svc.Engine(r.Context(), b.VenueID)
	return b, e, err
}

func (a *API) cpBooking(w http.ResponseWriter, r *http.Request) {
	b, e, err := a.cpOwnBooking(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, a.cpBookingJSON(r.Context(), e, b, r.URL.Query().Get("includes")))
}

func (a *API) cpCancel(w http.ResponseWriter, r *http.Request) {
	b, e, err := a.cpOwnBooking(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	before := b.Status
	if b, err = a.svc.CancelAs(r.Context(), b.ID, engine.Staff); err != nil {
		cpFail(w, err)
		return
	}
	a.notify(r.Context(), notify.Cancelled, b, engine.Staff, before, true)
	writeJSON(w, 200, a.cpBookingJSON(r.Context(), e, b, ""))
}

// ---- contacts, tags, field types ----

func cpNewsletter(p *store.GuestProfile) string {
	c := p.NewsletterConsent()
	switch {
	case c == nil:
		return "not_subscribed"
	case c.Status == store.ConsentConfirmed:
		return "subscribed"
	case c.Status == store.ConsentPending:
		return "waiting_for_opt_in"
	}
	return "unsubscribed"
}

func cpContactJSON(v engine.Venue, g booking.Guest) map[string]any {
	first, last := splitName(g.Name)
	m := map[string]any{"id": g.Key, "account_id": v.ID, "first": first, "last": last, "mail": g.Email, "phone": g.Phone,
		"company": g.Company, "note": g.Note, "completed_bookings_count": g.Visits, "newsletter": cpNewsletter(g.Profile), "tags": g.Tags}
	if p := g.Profile; p != nil {
		m["title"] = map[string]string{"mr": "Mr", "ms": "Ms", "mx": "Mx"}[p.Salutation]
		m["phone2"], m["street"], m["zip"], m["city"] = p.Phone2, p.Street, p.Zip, p.City
		var fs []map[string]any
		for _, f := range v.Fields {
			if val := p.Fields[f.ID]; val != "" && f.For == engine.ForGuest {
				fs = append(fs, map[string]any{"name": val, "type_name": f.Name.Get(v.DefaultLang), "custom_field_type_id": f.ID})
			}
		}
		m["custom_fields"] = fs
	}
	return map[string]any{"contact": m}
}

// cpGuests: the venue's guests matching the request's filters.
func (a *API) cpGuests(r *http.Request) ([]booking.Guest, engine.Venue, error) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		return nil, engine.Venue{}, err
	}
	qs := r.URL.Query()
	q := strings.TrimSpace(strings.Join(nonBlank(qs.Get("last"), qs.Get("first"), qs.Get("mail"), qs.Get("phone"), qs.Get("company")), " "))
	gs, err := a.svc.Guests(r.Context(), cpVenue(r), q, 0)
	if err != nil {
		return nil, engine.Venue{}, err
	}
	out := gs[:0]
	for _, g := range gs {
		if qs.Get("only_with_mail") == "true" && g.Email == "" {
			continue
		}
		if qs.Get("only_with_newsletter") == "true" && cpNewsletter(g.Profile) != "subscribed" {
			continue
		}
		out = append(out, g)
	}
	return out, e.Venue(), nil
}

func nonBlank(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, strings.TrimSpace(x))
		}
	}
	return out
}

func (a *API) cpContacts(w http.ResponseWriter, r *http.Request) {
	gs, v, err := a.cpGuests(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	gs = cpPage(r, gs)
	out := make([]map[string]any, len(gs))
	for i, g := range gs {
		out[i] = cpContactJSON(v, g)
	}
	writeJSON(w, 200, out)
}

func (a *API) cpContactCount(w http.ResponseWriter, r *http.Request) {
	gs, _, err := a.cpGuests(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"total_entries": len(gs), "total_size": len(gs)})
}

func (a *API) cpContact(w http.ResponseWriter, r *http.Request) {
	g, _, err := a.svc.GuestDetail(r.Context(), cpVenue(r), r.PathValue("id"))
	if err != nil {
		cpFail(w, err)
		return
	}
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, cpContactJSON(e.Venue(), g))
}

func (a *API) cpTagList(r *http.Request) ([]map[string]any, error) {
	ts, err := a.svc.GuestTags(r.Context(), cpVenue(r))
	if err != nil {
		return nil, err
	}
	name := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("name")))
	out := []map[string]any{}
	for _, t := range ts {
		if name != "" && !strings.Contains(strings.ToLower(t.Tag), name) {
			continue
		}
		out = append(out, map[string]any{"tag": map[string]any{"id": t.Tag, "account_id": cpVenue(r), "name": t.Tag}})
	}
	return out, nil
}

func (a *API) cpTags(w http.ResponseWriter, r *http.Request) {
	ts, err := a.cpTagList(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	writeJSON(w, 200, cpPage(r, ts))
}

func (a *API) cpTag(w http.ResponseWriter, r *http.Request) {
	ts, err := a.cpTagList(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	for _, t := range ts {
		if strings.EqualFold(t["tag"].(map[string]any)["name"].(string), r.PathValue("id")) {
			writeJSON(w, 200, t)
			return
		}
	}
	cpFail(w, store.ErrNotFound)
}

func (a *API) cpFieldTypes(w http.ResponseWriter, r *http.Request) {
	e, err := a.svc.Engine(r.Context(), cpVenue(r))
	if err != nil {
		cpFail(w, err)
		return
	}
	v := e.Venue()
	ftype := map[engine.FieldType]string{engine.FieldText: "string", engine.FieldNumber: "number", engine.FieldDate: "date",
		engine.FieldChoice: "select", engine.FieldCheck: "select"}
	out := []map[string]any{}
	for _, f := range v.Fields {
		cat := "Booking"
		if f.For == engine.ForGuest {
			cat = "Contact"
		}
		var opts []string
		switch f.Type {
		case engine.FieldChoice:
			for _, o := range f.Options {
				opts = append(opts, o.ID)
			}
		case engine.FieldCheck:
			opts = []string{"yes"}
		}
		m := map[string]any{"id": f.ID, "category": cat, "ftype": ftype[f.Type], "name": f.Name.Get(v.DefaultLang), "options": opts}
		if id := r.PathValue("id"); id != "" {
			if id == f.ID {
				writeJSON(w, 200, m)
				return
			}
			continue
		}
		out = append(out, m)
	}
	if r.PathValue("id") != "" {
		cpFail(w, store.ErrNotFound)
		return
	}
	writeJSON(w, 200, cpPage(r, out))
}
