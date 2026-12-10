package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// The platform's key figures and what needs attention (superusers). The
// website's demo venue and demo sessions are left out. Bookings are those
// made in a period (by created_at), imported ones left out.

// Overview: GET /v1/platform/overview.
type Overview struct {
	Venues struct {
		Total       int `json:"total"`
		Paid        int `json:"paid"`
		Trial       int `json:"trial"`
		TrialEnding int `json:"trialEnding"` // trials ending within 7 days
		Grace       int `json:"grace"`       // a charge failed, not locked yet
		Closed      int `json:"closed"`      // frozen or locked
	} `json:"venues"`
	// Bookings made today (Berlin), in the last 7 and 30 days; Online: of
	// those, made by guests (the widget or the API) rather than staff.
	Bookings struct {
		Today    int `json:"today"`
		Days7    int `json:"days7"`
		Days30   int `json:"days30"`
		Online7  int `json:"online7"`
		Online30 int `json:"online30"`
	} `json:"bookings"`
	// Guests30: different guests who booked in the last 30 days.
	Guests30 int `json:"guests30"`
	Waitlist struct {
		Confirmed int `json:"confirmed"`
		Pending   int `json:"pending"`
	} `json:"waitlist"`
	// FreeText: free-text questions in the last 24 hours against the daily
	// cap (this server instance; history in the statistics).
	FreeText struct {
		Used int `json:"used"`
		Cap  int `json:"cap"`
	} `json:"freeText"`
	Attention []Attention `json:"attention"`
	// Snoozed: entries hidden until their snooze ends.
	Snoozed int `json:"snoozed"`
}

// Attention: one thing that needs a look. Key identifies it (for snoozing);
// Venue is set when it is about a venue.
type Attention struct {
	Key       string     `json:"key"`
	Kind      string     `json:"kind"` // trial_ending, payment, closed, inactive, setup, dpa, email_failures, message, question, backup, housekeeping
	Venue     string     `json:"venue,omitempty"`
	VenueName string     `json:"venueName,omitempty"`
	Detail    string     `json:"detail,omitempty"` // a date, a count, what is missing (comma separated)
	Since     *time.Time `json:"since,omitempty"`
	ID        string     `json:"id,omitempty"` // a question's or a thread's id
}

const (
	settingSnooze    = "attention_snooze"
	settingHeartbeat = "cron_runs"
	// inactiveDays: a venue that made no booking for this long (and is
	// older than that) needs a look.
	inactiveDays = 14
)

var berlinLoc = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return time.UTC
	}
	return l
}()

func (a *API) platformOverview(w http.ResponseWriter, r *http.Request) {
	o, err := a.overview(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, o)
}

func (a *API) snoozes(ctx context.Context) (map[string]time.Time, error) {
	m := map[string]time.Time{}
	b, err := a.svc.Store.GetSetting(ctx, settingSnooze)
	if errors.Is(err, store.ErrNotFound) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(b, &m)
	return m, nil
}

// heartbeat records when a job last ran (housekeeping: overdue ones show
// on the overview).
func (a *API) heartbeat(ctx context.Context, job string) {
	m := map[string]time.Time{}
	if b, err := a.svc.Store.GetSetting(ctx, settingHeartbeat); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	m[job] = a.svc.Now().UTC()
	b, _ := json.Marshal(m)
	_ = a.svc.Store.PutSetting(ctx, settingHeartbeat, b)
}

func (a *API) overview(ctx context.Context) (Overview, error) {
	var o Overview
	o.Attention = []Attention{}
	now := a.svc.Now()
	add := func(x Attention) { o.Attention = append(o.Attention, x) }

	// bookings made in the last 30 days, by venue
	made, err := a.svc.Store.BookingsCreated(ctx, now.AddDate(0, 0, -30), now.Add(time.Minute))
	if err != nil {
		return o, err
	}
	y, m, d := now.In(berlinLoc).Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, berlinLoc)
	lastMade := map[string]time.Time{}
	guests := map[string]bool{}
	for _, b := range made {
		if store.IsSandbox(b.VenueID) || b.VenueID == a.cfg.DemoVenue || b.Source != "" || b.Status == store.PendingPayment && b.HoldExpires != nil {
			continue
		}
		if b.CreatedAt.After(lastMade[b.VenueID]) {
			lastMade[b.VenueID] = b.CreatedAt
		}
		online := b.Channel != engine.Staff
		o.Bookings.Days30++
		if online {
			o.Bookings.Online30++
		}
		if b.CreatedAt.After(now.AddDate(0, 0, -7)) {
			o.Bookings.Days7++
			if online {
				o.Bookings.Online7++
			}
		}
		if !b.CreatedAt.Before(today) {
			o.Bookings.Today++
		}
		if b.GuestKey != "" {
			guests[b.VenueID+"/"+b.GuestKey] = true
		}
	}
	o.Guests30 = len(guests)
	o.FreeText.Used, o.FreeText.Cap = a.askAll.used("all")

	ids, err := a.svc.Store.VenueIDs(ctx)
	if err != nil {
		return o, err
	}
	for _, id := range ids {
		if store.IsSandbox(id) || id == a.cfg.DemoVenue {
			continue
		}
		v, err := a.svc.Store.GetVenue(ctx, id)
		if err != nil {
			continue
		}
		p, err := a.svc.Plan(ctx, id)
		if err != nil {
			return o, err
		}
		o.Venues.Total++
		acc := booking.AccessOf(p, now)
		venue := func(kind, detail string, since *time.Time) {
			add(Attention{Key: kind + ":" + id, Kind: kind, Venue: id, VenueName: v.Name, Detail: detail, Since: since})
		}
		switch {
		case acc.State == booking.AccessFrozen || acc.State == booking.AccessLocked:
			o.Venues.Closed++
			venue("closed", string(acc.Reason), nil)
		case p.Plan == store.PlanPaid:
			o.Venues.Paid++
		default:
			o.Venues.Trial++
			if p.TrialEnds != nil && p.TrialEnds.Sub(now) < 7*24*time.Hour {
				o.Venues.TrialEnding++
				venue("trial_ending", "", p.TrialEnds)
			}
		}
		if acc.State == booking.AccessGrace {
			o.Venues.Grace++
			venue("payment", "", p.PastDueSince)
		}

		// how long it has been with us: its first member
		ms, err := a.svc.Members(ctx, id)
		if err != nil {
			return o, err
		}
		var since time.Time
		for _, m := range ms {
			if since.IsZero() || m.CreatedAt.Before(since) {
				since = m.CreatedAt
			}
		}
		if !since.IsZero() && now.Sub(since) > inactiveDays*24*time.Hour && now.Sub(lastMade[id]) > inactiveDays*24*time.Hour {
			var last *time.Time
			if t, ok := lastMade[id]; ok {
				last = &t
			}
			venue("inactive", "", last)
		}

		var missing []string
		if len(v.Resources) == 0 {
			missing = append(missing, "resources")
		}
		if len(v.Offers) == 0 {
			missing = append(missing, "offers")
		}
		if v.Contact.Email == "" {
			missing = append(missing, "contact_email")
		}
		if len(missing) > 0 {
			venue("setup", joinComma(missing), nil)
		}
		if p.DPAVersion != booking.DPAVersion {
			venue("dpa", p.DPAVersion, p.DPAAcceptedAt)
		}

		// emails that could not be sent in the last 7 days
		es, err := a.svc.Store.OpenEmails(ctx, id)
		if err != nil {
			return o, err
		}
		failed := 0
		var first *time.Time
		for _, e := range es {
			if (e.Status == store.EmailFailed || e.Status == store.EmailGaveUp) && now.Sub(e.CreatedAt) < 7*24*time.Hour {
				failed++
				if first == nil || e.CreatedAt.Before(*first) {
					t := e.CreatedAt
					first = &t
				}
			}
		}
		if failed > 0 {
			venue("email_failures", itoa(failed), first)
		}

		// the nightly backup (venues older than two days)
		if !since.IsZero() && now.Sub(since) > 48*time.Hour {
			bs, err := a.svc.Backups(ctx, id)
			if err != nil {
				return o, err
			}
			var last *time.Time
			for _, b := range bs {
				if b.Kind == "daily" && (last == nil || b.Created.After(*last)) {
					t := b.Created
					last = &t
				}
			}
			if last == nil || now.Sub(*last) > 36*time.Hour {
				venue("backup", "", last)
			}
		}
	}

	// questions from the demo nobody answered
	qs, err := a.svc.Store.Questions(ctx)
	if err != nil {
		return o, err
	}
	for _, q := range qs {
		if q.AnsweredAt == nil {
			t := q.CreatedAt
			add(Attention{Key: "question:" + q.ID, Kind: "question", ID: q.ID, Detail: q.Email, Since: &t})
		}
	}

	// conversations waiting for our answer
	ths, _, err := a.svc.PlatformThreads(ctx)
	if err != nil {
		return o, err
	}
	for _, th := range ths {
		if th.Status == store.ThreadOpen && !th.Announcement {
			t := th.UpdatedAt
			add(Attention{Key: "message:" + th.ID, Kind: "message", Venue: th.VenueID, VenueName: th.VenueName, ID: th.ID, Detail: th.Subject, Since: &t})
		}
	}

	// the waiting list
	if es, err := a.svc.Store.WaitlistEntries(ctx); err == nil {
		for _, e := range es {
			if e.ConfirmedAt != nil {
				o.Waitlist.Confirmed++
			} else {
				o.Waitlist.Pending++
			}
		}
	} else {
		return o, err
	}

	// housekeeping (reminders, retries, invoices) runs every few minutes
	hb := map[string]time.Time{}
	if b, err := a.svc.Store.GetSetting(ctx, settingHeartbeat); err == nil {
		_ = json.Unmarshal(b, &hb)
	}
	if last, ok := hb["housekeeping"]; ok && now.Sub(last) > 30*time.Minute {
		add(Attention{Key: "housekeeping", Kind: "housekeeping", Since: &last})
	} else if !ok && now.Sub(a.started) > 30*time.Minute {
		add(Attention{Key: "housekeeping", Kind: "housekeeping"})
	}

	// snoozed ones are counted, not listed
	sn, err := a.snoozes(ctx)
	if err != nil {
		return o, err
	}
	kept := o.Attention[:0]
	for _, x := range o.Attention {
		if until, ok := sn[x.Key]; ok && now.Before(until) {
			o.Snoozed++
			continue
		}
		kept = append(kept, x)
	}
	o.Attention = kept
	order := map[string]int{"housekeeping": 0, "backup": 1, "payment": 2, "email_failures": 3, "closed": 4, "trial_ending": 5, "message": 6, "question": 6, "dpa": 7, "setup": 8, "inactive": 9}
	sort.SliceStable(o.Attention, func(i, j int) bool { return order[o.Attention[i].Kind] < order[o.Attention[j].Kind] })
	return o, nil
}

// platformSnooze: hide an attention entry for some days ({"key", "days"};
// days 0 shows it again).
func (a *API) platformSnooze(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key  string `json:"key"`
		Days int    `json:"days"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if in.Key == "" || len(in.Key) > 200 || in.Days < 0 || in.Days > 90 {
		bad(w, "key, and days from 0 to 90")
		return
	}
	ctx := r.Context()
	sn, err := a.snoozes(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	now := a.svc.Now()
	for k, until := range sn { // the expired ones go
		if !now.Before(until) {
			delete(sn, k)
		}
	}
	if in.Days == 0 {
		delete(sn, in.Key)
	} else {
		sn[in.Key] = now.AddDate(0, 0, in.Days).UTC()
	}
	b, _ := json.Marshal(sn)
	if err := a.svc.Store.PutSetting(ctx, settingSnooze, b); err != nil {
		fail(w, err)
		return
	}
	a.platformOverview(w, r)
}

func joinComma(xs []string) string {
	out := ""
	for i, x := range xs {
		if i > 0 {
			out += ","
		}
		out += x
	}
	return out
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}
