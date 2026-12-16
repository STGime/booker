package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// The inbox (use case #55): a venue's admins write to the platform
// (Contact support) and read its answers and announcements; superusers
// answer, keep internal notes and saved replies. New messages are emailed
// with a link: the platform's to the venue's admins, the venues' to the
// superusers.

// InboxList: threads, newest first, and how many have unread messages.
type InboxList struct {
	Threads []booking.ThreadView `json:"threads"`
	Unread  int                  `json:"unread"`
	// Counts by status (the platform's list).
	Counts map[string]int `json:"counts,omitempty"`
}

func inboxFail(w http.ResponseWriter, err error) {
	if errors.Is(err, booking.ErrAnnouncement) {
		writeJSON(w, 409, apiError{Code: "announcement", Message: err.Error()})
		return
	}
	if errors.Is(err, booking.ErrTooManyThreads) {
		writeJSON(w, 409, apiError{Code: "too_many_threads", Message: err.Error()})
		return
	}
	fail(w, err)
}

// ---- the venue's side ----

// postAllowed: a venue writes at most 30 messages a day (per instance).
func (a *API) postAllowed(w http.ResponseWriter, venueID string) bool {
	if !a.msgLim.allow(venueID) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "that's a lot of messages for today: we'll answer the ones you sent"})
		return false
	}
	return true
}

func (a *API) venueInbox(w http.ResponseWriter, r *http.Request) {
	ts, n, err := a.svc.VenueThreads(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, InboxList{Threads: ts, Unread: n})
}

func (a *API) venueStartThread(w http.ResponseWriter, r *http.Request) {
	var in struct{ Subject, Body string }
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	venueID := r.PathValue("venue")
	if !a.postAllowed(w, venueID) {
		return
	}
	t, err := a.svc.StartThread(r.Context(), venueID, booking.FromVenue, who(r).Email, in.Subject, in.Body)
	if err != nil {
		inboxFail(w, err)
		return
	}
	a.tellPlatform(r.Context(), t, strings.TrimSpace(in.Body))
	a.venueThread(w, r, t.ID)
}

func (a *API) venueReadThread(w http.ResponseWriter, r *http.Request) {
	a.venueThread(w, r, r.PathValue("thread"))
}

func (a *API) venueThread(w http.ResponseWriter, r *http.Request, id string) {
	d, err := a.svc.ReadThread(r.Context(), id, r.PathValue("venue"))
	if err != nil {
		inboxFail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

func (a *API) venueReply(w http.ResponseWriter, r *http.Request) {
	var in struct{ Body string }
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if !a.postAllowed(w, r.PathValue("venue")) {
		return
	}
	t, _, err := a.svc.Reply(r.Context(), r.PathValue("thread"), r.PathValue("venue"), who(r).Email, in.Body, false)
	if err != nil {
		inboxFail(w, err)
		return
	}
	a.tellPlatform(r.Context(), t, strings.TrimSpace(in.Body))
	a.venueReadThread(w, r)
}

// ---- the platform's side ----

func (a *API) platformInbox(w http.ResponseWriter, r *http.Request) {
	ts, n, err := a.svc.PlatformThreads(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	out := InboxList{Threads: []booking.ThreadView{}, Unread: n, Counts: map[string]int{}}
	status := r.URL.Query().Get("status")
	for _, t := range ts {
		if !t.Announcement {
			out.Counts[t.Status]++
		}
		if status == "" || status == "all" || t.Status == status && !t.Announcement || status == "announcements" && t.Announcement {
			out.Threads = append(out.Threads, t)
		}
	}
	writeJSON(w, 200, out)
}

// platformStartThread: a new conversation with a venue's admins, or an
// announcement to every venue (no venueId; email: also by email).
func (a *API) platformStartThread(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VenueID, Subject, Body string
		Email                  bool
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	ctx := r.Context()
	var t store.Thread
	var err error
	if in.VenueID == "" {
		t, err = a.svc.Announce(ctx, who(r).Email, in.Subject, in.Body)
	} else {
		t, err = a.svc.StartThread(ctx, in.VenueID, booking.FromPlatform, who(r).Email, in.Subject, in.Body)
	}
	if err != nil {
		inboxFail(w, err)
		return
	}
	if !t.Announcement || in.Email {
		a.tellVenues(ctx, t, strings.TrimSpace(in.Body), false)
	}
	a.platformThread(w, r, t.ID)
}

func (a *API) platformReadThread(w http.ResponseWriter, r *http.Request) {
	a.platformThread(w, r, r.PathValue("thread"))
}

func (a *API) platformThread(w http.ResponseWriter, r *http.Request, id string) {
	d, err := a.svc.ReadThread(r.Context(), id, "")
	if err != nil {
		inboxFail(w, err)
		return
	}
	writeJSON(w, 200, d)
}

// platformReply: an answer (emailed to the venue's admins) or an internal
// note ({"internal": true}).
func (a *API) platformReply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Body     string
		Internal bool
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	t, _, err := a.svc.Reply(r.Context(), r.PathValue("thread"), "", who(r).Email, in.Body, in.Internal)
	if err != nil {
		inboxFail(w, err)
		return
	}
	if !in.Internal {
		a.tellVenues(r.Context(), t, strings.TrimSpace(in.Body), true)
	}
	a.platformReadThread(w, r)
}

func (a *API) platformThreadStatus(w http.ResponseWriter, r *http.Request) {
	var in struct{ Status string }
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if _, err := a.svc.SetThreadStatus(r.Context(), r.PathValue("thread"), in.Status); err != nil {
		inboxFail(w, err)
		return
	}
	a.platformReadThread(w, r)
}

// SavedReply: a text superusers reuse in answers.
type SavedReply struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

const settingSavedReplies = "saved_replies"

func (a *API) savedReplies(w http.ResponseWriter, r *http.Request) {
	out := []SavedReply{}
	if b, err := a.svc.Store.GetSetting(r.Context(), settingSavedReplies); err == nil {
		_ = json.Unmarshal(b, &out)
	} else if !errors.Is(err, store.ErrNotFound) {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"replies": out})
}

func (a *API) putSavedReplies(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Replies []SavedReply `json:"replies"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if len(in.Replies) > 100 {
		bad(w, "at most 100 saved replies")
		return
	}
	seen := map[string]bool{}
	for i, x := range in.Replies {
		x.ID, x.Title, x.Body = strings.TrimSpace(x.ID), strings.TrimSpace(x.Title), strings.TrimSpace(x.Body)
		if x.ID == "" || seen[x.ID] || len(x.ID) > 40 || x.Title == "" || utf8.RuneCountInString(x.Title) > 100 ||
			x.Body == "" || utf8.RuneCountInString(x.Body) > booking.MaxMessageBody {
			bad(w, "each saved reply needs a unique id, a title (at most 100 characters) and a text")
			return
		}
		seen[x.ID] = true
		in.Replies[i] = x
	}
	b, _ := json.Marshal(in.Replies)
	if err := a.svc.Store.PutSetting(r.Context(), settingSavedReplies, b); err != nil {
		fail(w, err)
		return
	}
	a.savedReplies(w, r)
}

// ---- emails ----

// tellPlatform: a venue wrote; the superusers get an email.
func (a *API) tellPlatform(ctx context.Context, t store.Thread, body string) {
	name := t.VenueID
	if e, err := a.svc.Engine(ctx, t.VenueID); err == nil {
		name = e.Venue().Name
	}
	d := notify.PlatformData{Venue: name, Subject: t.Subject, Message: body, Path: "#platform/inbox"}
	for _, to := range a.cfg.Superusers {
		a.sendPlatform(ctx, "platform_inbox_venue", "en", to, t.VenueID, d)
	}
}

// tellVenues: the platform wrote; the venue's admins (an announcement:
// every venue's) get an email with a link to the thread. An answer to the
// venue's own message says so in the subject ("Re: …"), so it isn't missed.
func (a *API) tellVenues(ctx context.Context, t store.Thread, body string, answer bool) {
	ids := []string{t.VenueID}
	if t.Announcement {
		all, err := a.svc.Store.VenueIDs(ctx)
		if err != nil {
			return
		}
		ids = all
	}
	for _, id := range ids {
		if store.IsSandbox(id) || id == a.cfg.DemoVenue && t.Announcement {
			continue
		}
		e, err := a.svc.Engine(ctx, id)
		if err != nil {
			continue
		}
		ms, err := a.svc.Members(ctx, id)
		if err != nil {
			continue
		}
		v := e.Venue()
		subject := t.Subject
		if answer {
			subject = "Re: " + subject
		}
		d := notify.PlatformData{Venue: v.Name, Subject: subject, Message: body, Loc: e.Location(), Path: "?venue=" + id + "#messages"}
		for _, m := range ms {
			if m.Role == booking.RoleAdmin {
				a.sendPlatform(ctx, "platform_inbox_message", v.DefaultLang, m.Email, id, d)
			}
		}
	}
}
