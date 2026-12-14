package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// Bookings made and changed by staff tools through the CentralPlanner-shaped
// API (POST /api/bookings, PUT /api/bookings/{id}): booked like a booking in
// the admin (no online lead time, deposits are collected on site), for a
// known contact. POST /api/reservations stays the webform-like way.

type cpBookingIn struct {
	NumberGuests      *int              `json:"number_guests"`
	Type              *string           `json:"type"`
	ContactID         json.RawMessage   `json:"contact_id"`
	AreaID            json.RawMessage   `json:"area_id"`
	Date              *string           `json:"date"`
	Hour              *int              `json:"hour"`
	Minute            *int              `json:"minute"`
	Note              *string           `json:"note"`
	Duration          *int              `json:"duration"`
	SendConfirmation  *bool             `json:"send_confirmation"`
	TableIDs          []json.RawMessage `json:"table_ids"`
	RecurringSpacing  *string           `json:"recurring_spacing"`
	RecurringLastDate *string           `json:"recurring_last_date"`
	CustomFields      json.RawMessage   `json:"custom_fields"`
}

// cpID: an id sent as a string or a number; "" when missing or null.
func cpID(raw json.RawMessage) string {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "null" {
		return ""
	}
	return s
}

func (in cpBookingIn) tables() []string {
	var out []string
	for _, t := range in.TableIDs {
		if id := cpID(t); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// fields: the custom fields given (nil: not given; empty: remove all).
func (in cpBookingIn) fields() ([]cpCustomField, bool, error) {
	raw := strings.TrimSpace(string(in.CustomFields))
	if raw == "" {
		return nil, false, nil
	}
	if raw == "null" {
		return []cpCustomField{}, true, nil
	}
	var fs []cpCustomField
	err := json.Unmarshal(in.CustomFields, &fs)
	return fs, true, err
}

// cpSpacing: CentralPlanner's recurring_spacing (d-N, w-N, m-N, e-N, last)
// as a series rule.
func cpSpacing(s string) (repeat string, every int, ok bool) {
	if s == "last" {
		return "monthly_last", 1, true
	}
	kind, n, found := strings.Cut(s, "-")
	every, err := strconv.Atoi(n)
	if !found || err != nil || every < 1 || every > 52 {
		return "", 0, false
	}
	switch kind {
	case "d":
		return "daily", every, true
	case "w":
		return "weekly", every, true
	case "m":
		return "monthly", every, true
	case "e":
		return "monthly_nth", every, true
	}
	return "", 0, false
}

// cpWhen: the start of date hour:minute in the venue's time zone.
func cpWhen(e *engine.Engine, date string, hour, minute int) (time.Time, error) {
	d, err := time.ParseInLocation("2006-01-02", date, e.Location())
	if err != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return time.Time{}, errors.New("bad date")
	}
	return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, e.Location()), nil
}

// cpSelection: everyone in the offer's one guest category, or (several)
// the change in guests taken up by the first category.
func cpSelection(o engine.Offer, guests int, cur engine.Selection) *engine.Selection {
	if len(o.Price.Categories) == 0 {
		return nil
	}
	sel := engine.Selection{Categories: map[string]int{}}
	for k, v := range cur.Categories {
		sel.Categories[k] = v
	}
	sel.AddOns = cur.AddOns
	if len(o.Price.Categories) == 1 || len(cur.Categories) == 0 {
		sel.Categories = map[string]int{o.Price.Categories[0].ID: guests}
		return &sel
	}
	n := 0
	for _, v := range sel.Categories {
		n += v
	}
	first := o.Price.Categories[0].ID
	sel.Categories[first] = max(sel.Categories[first]+guests-n, 0)
	return &sel
}

func (a *API) cpCreateBooking(w http.ResponseWriter, r *http.Request) {
	var in cpBookingIn
	if !cpBody(w, r, "booking", &in) {
		return
	}
	bad := map[string]string{}
	for f, missing := range map[string]bool{"area_id": cpID(in.AreaID) == "", "contact_id": cpID(in.ContactID) == "", "date": in.Date == nil,
		"hour": in.Hour == nil, "minute": in.Minute == nil, "number_guests": in.NumberGuests == nil || *in.NumberGuests < 1} {
		if missing {
			bad[f] = "has to be filled"
		}
	}
	recurring := str(in.Type) == "RecurringBooking"
	if in.Type != nil && !recurring && *in.Type != "SingleBooking" {
		bad["type"] = "is not included in the list"
	}
	repeat, every, okSpacing := cpSpacing(str(in.RecurringSpacing))
	if recurring && !okSpacing {
		bad["recurring_spacing"] = "has to be d-N, w-N, m-N, e-N or last"
	}
	if recurring && in.RecurringLastDate == nil {
		bad["recurring_last_date"] = "has to be filled"
	}
	if len(bad) > 0 {
		cpFields(w, bad)
		return
	}
	ctx, venueID := r.Context(), cpVenue(r)
	e, err := a.svc.Engine(ctx, venueID)
	if err != nil {
		cpFail(w, err)
		return
	}
	o, ok := e.Offer(cpID(in.AreaID))
	if !ok || len(o.Durations) == 0 {
		cpFields(w, map[string]string{"area_id": "does not exist"})
		return
	}
	g, _, err := a.svc.GuestDetail(ctx, venueID, cpID(in.ContactID))
	if errors.Is(err, store.ErrNotFound) {
		cpFields(w, map[string]string{"contact_id": "does not exist"})
		return
	} else if err != nil {
		cpFail(w, err)
		return
	}
	start, err := cpWhen(e, *in.Date, *in.Hour, *in.Minute)
	if err != nil {
		cpFields(w, map[string]string{"date": "is not a valid date and time"})
		return
	}
	dur := o.Durations[0]
	if in.Duration != nil && *in.Duration > 0 {
		dur = engine.Minutes(*in.Duration)
	}
	name := g.Name
	if name == "" {
		name = g.Company
	}
	req := booking.Request{OfferID: o.ID, Guests: *in.NumberGuests, Duration: dur, Start: start, Date: *in.Date, Name: name, Email: g.Email,
		Phone: g.Phone, Notes: str(in.Note), Lang: e.Venue().DefaultLang, Resources: in.tables(), Channel: engine.Staff, ForGuest: g.Key}
	if sel := cpSelection(o, req.Guests, engine.Selection{}); sel != nil {
		req.Selection = *sel
	}
	fs, given, err := in.fields()
	if err != nil {
		cpFields(w, map[string]string{"custom_fields": "is invalid"})
		return
	}
	if given && len(fs) > 0 {
		req.Fields = map[string]string{}
		for _, f := range fs {
			if f.Name != "" {
				req.Fields[cpID(f.TypeID)] = f.Name
			}
		}
	}
	mail := in.SendConfirmation != nil && *in.SendConfirmation
	if recurring {
		res, err := a.svc.BookSeries(ctx, venueID, booking.SeriesRequest{Request: req, Repeat: repeat, Every: every, Until: *in.RecurringLastDate})
		if err != nil {
			cpFail(w, err)
			return
		}
		first := ""
		for _, oc := range res.Occurrences {
			if oc.Error == "" && oc.BookingID != "" && first == "" {
				first = oc.BookingID
			}
		}
		if first == "" {
			cpErr(w, 422, "unprocessable-entity", "none of the dates is free")
			return
		}
		r2 := r.Clone(ctx)
		q := r2.URL.Query()
		q.Set("notify", map[bool]string{true: "1", false: "0"}[mail])
		r2.URL.RawQuery = q.Encode()
		a.notifySeries(r2, notify.SeriesBooked, res, "ser-"+venueID+"-"+res.SeriesID)
		b, err := a.svc.Store.GetBooking(ctx, first)
		if err != nil {
			cpFail(w, err)
			return
		}
		out := a.cpBookingJSON(ctx, e, b, r.URL.Query().Get("includes"))
		out["recurring_failed_dates"] = cpFailedDates(res)
		writeJSON(w, 201, out)
		return
	}
	b, err := a.svc.Book(ctx, venueID, req)
	if err != nil && start.Hour() < 6 && (errors.Is(err, engine.ErrUnavailable) || errors.Is(err, engine.ErrDate)) {
		// after midnight: the evening before's business date
		req.Date = start.AddDate(0, 0, -1).Format("2006-01-02")
		if b2, err2 := a.svc.Book(ctx, venueID, req); err2 == nil {
			b, err = b2, nil
		}
	}
	if err != nil {
		cpFail(w, err)
		return
	}
	a.notify(ctx, notify.Booked, b, engine.Staff, "", mail)
	writeJSON(w, 201, a.cpBookingJSON(ctx, e, b, r.URL.Query().Get("includes")))
}

// cpFailedDates: the dates of a series that couldn't be booked.
func cpFailedDates(res booking.SeriesResult) []string {
	out := []string{}
	for _, oc := range res.Occurrences {
		if oc.Error != "" {
			out = append(out, oc.Date)
		}
	}
	return out
}

func (a *API) cpUpdateBooking(w http.ResponseWriter, r *http.Request) {
	var in cpBookingIn
	if !cpBody(w, r, "booking", &in) {
		return
	}
	b, e, err := a.cpOwnBooking(r)
	if err != nil {
		cpFail(w, err)
		return
	}
	ctx := r.Context()
	if area := cpID(in.AreaID); area != "" && area != b.OfferID {
		cpFields(w, map[string]string{"area_id": "can't be changed here: cancel the booking and book the other area"})
		return
	}
	if in.NumberGuests != nil && *in.NumberGuests < 1 {
		cpFields(w, map[string]string{"number_guests": "must be greater than 0"})
		return
	}
	o, ok := e.Offer(b.OfferID)
	if !ok {
		cpFail(w, engine.ErrUnknownOffer)
		return
	}
	moved := in.Date != nil || in.Hour != nil || in.Minute != nil || in.Duration != nil || in.NumberGuests != nil || in.TableIDs != nil
	if moved {
		local := b.Start.In(e.Location())
		date, hour, minute := b.Date, local.Hour(), local.Minute()
		if in.Date != nil {
			date = *in.Date
		}
		if in.Hour != nil {
			hour = *in.Hour
		}
		if in.Minute != nil {
			minute = *in.Minute
		}
		// the booking's own date can be the evening before a start after midnight
		day := date
		if in.Date == nil {
			day = local.Format("2006-01-02")
		}
		start, err := cpWhen(e, day, hour, minute)
		if err != nil {
			cpFields(w, map[string]string{"date": "is not a valid date and time"})
			return
		}
		ch := booking.ChangeRequest{Start: start, Channel: engine.Staff, Resources: in.tables()}
		if in.Date != nil {
			ch.Date = date
		}
		if in.Duration != nil && *in.Duration > 0 {
			ch.Duration = engine.Minutes(*in.Duration)
		}
		if in.NumberGuests != nil {
			ch.Guests = *in.NumberGuests
			if *in.NumberGuests != b.Guests {
				ch.Selection = cpSelection(o, *in.NumberGuests, b.Selection)
			}
		}
		if b, err = a.svc.Change(ctx, b.ID, ch); err != nil {
			cpFail(w, err)
			return
		}
	}
	contactChanged := false
	if id := cpID(in.ContactID); id != "" || in.Note != nil {
		d := booking.BookingDetails{Notes: in.Note}
		if id != "" && id != b.GuestKey {
			d.GuestKey, contactChanged = &id, true
		}
		if b, err = a.svc.SetBookingDetails(ctx, b.ID, d); errors.Is(err, store.ErrNotFound) && contactChanged {
			cpFields(w, map[string]string{"contact_id": "does not exist"})
			return
		} else if err != nil {
			cpFail(w, err)
			return
		}
	}
	if fs, given, err := in.fields(); err != nil {
		cpFields(w, map[string]string{"custom_fields": "is invalid"})
		return
	} else if given {
		vals := map[string]string{}
		if len(fs) > 0 { // upsert; [] or null removes all
			for k, v := range b.Fields {
				vals[k] = v
			}
		}
		for _, f := range fs {
			if f.Name == "" {
				delete(vals, cpID(f.TypeID))
			} else {
				vals[cpID(f.TypeID)] = f.Name
			}
		}
		if b, err = a.svc.SetBookingFields(ctx, b.ID, vals); err != nil {
			cpFail(w, err)
			return
		}
	}
	mail := in.SendConfirmation != nil && *in.SendConfirmation && (moved || contactChanged)
	if moved || contactChanged {
		a.notify(ctx, notify.Changed, b, engine.Staff, "", mail)
	} else {
		a.fireHooks(ctx, b.VenueID, hookEvent(notify.Changed, ""), b.ID)
	}
	writeJSON(w, 200, a.cpBookingJSON(ctx, e, b, r.URL.Query().Get("includes")))
}
