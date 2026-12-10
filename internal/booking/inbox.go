package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// The inbox: conversations between the platform (superusers) and a
// venue's admins, one thread per topic, and announcements every venue sees.
// A venue's message opens its thread (the platform owes an answer); the
// platform's answer makes it wait for the venue; internal notes are for
// superusers only and change nothing else.

// Sides of a conversation.
const (
	FromVenue    = "venue"
	FromPlatform = "platform"
)

// MaxMessageBody: characters of one inbox message.
const MaxMessageBody = 5000

// ErrAnnouncement: announcements take no replies.
var ErrAnnouncement = errors.New("announcements take no replies")

// MaxOpenThreads: conversations a venue may have waiting for an answer.
const MaxOpenThreads = 10

// ErrTooManyThreads: the venue has MaxOpenThreads waiting already.
var ErrTooManyThreads = errors.New("too many open conversations: please write in one of them")

// ThreadView: a thread in a list, with whether the reader has unread
// messages in it.
type ThreadView struct {
	store.Thread
	Unread    bool   `json:"unread"`
	VenueName string `json:"venueName,omitempty"`
}

// ThreadDetail: a thread with its messages (the venue's view leaves the
// internal notes out).
type ThreadDetail struct {
	Thread   store.Thread          `json:"thread"`
	Messages []store.ThreadMessage `json:"messages"`
}

func checkMessage(subject, body string, needSubject bool) (string, string, error) {
	subject, body = strings.TrimSpace(subject), strings.TrimSpace(body)
	if needSubject && (subject == "" || utf8.RuneCountInString(subject) > engine.MaxEmailSubject || strings.ContainsAny(subject, "\r\n")) {
		return "", "", fmt.Errorf("%w: a subject of one line, at most %d characters", ErrInvalid, engine.MaxEmailSubject)
	}
	if body == "" || utf8.RuneCountInString(body) > MaxMessageBody || !utf8.ValidString(body) {
		return "", "", fmt.Errorf("%w: a message of at most %d characters", ErrInvalid, MaxMessageBody)
	}
	return subject, body, nil
}

// StartThread starts a conversation about venueID: from the venue (it
// waits for the platform) or from the platform (it waits for the venue).
func (s *Service) StartThread(ctx context.Context, venueID, from, author, subject, body string) (store.Thread, error) {
	subject, body, err := checkMessage(subject, body, true)
	if err != nil {
		return store.Thread{}, err
	}
	if venueID == "" {
		return store.Thread{}, fmt.Errorf("%w: a venue is needed", ErrInvalid)
	}
	if _, err := s.Store.GetVenue(ctx, venueID); err != nil {
		return store.Thread{}, err
	}
	if from == FromVenue {
		ts, err := s.Store.Threads(ctx, venueID)
		if err != nil {
			return store.Thread{}, err
		}
		n := 0
		for _, t := range ts {
			if t.Status == store.ThreadOpen {
				n++
			}
		}
		if n >= MaxOpenThreads {
			return store.Thread{}, ErrTooManyThreads
		}
	}
	now := s.Now().UTC()
	t := store.Thread{ID: newID(), VenueID: venueID, Subject: subject, Status: store.ThreadOpen, CreatedAt: now, CreatedBy: author,
		UpdatedAt: now, LastFrom: from}
	if from == FromPlatform {
		t.Status = store.ThreadWaiting
	}
	if err := s.Store.PutThread(ctx, t); err != nil {
		return t, err
	}
	if err := s.Store.InsertThreadMessage(ctx, store.ThreadMessage{ID: newID(), ThreadID: t.ID, VenueID: venueID, From: from, Author: author,
		Body: body, CreatedAt: now}); err != nil {
		return t, err
	}
	reader := ""
	if from == FromVenue {
		reader = venueID
	}
	return t, s.markRead(ctx, t.ID, party(reader))
}

// Announce posts an announcement every venue sees in its list.
func (s *Service) Announce(ctx context.Context, author, subject, body string) (store.Thread, error) {
	subject, body, err := checkMessage(subject, body, true)
	if err != nil {
		return store.Thread{}, err
	}
	now := s.Now().UTC()
	t := store.Thread{ID: newID(), Subject: subject, Announcement: true, Status: store.ThreadClosed, CreatedAt: now, CreatedBy: author,
		UpdatedAt: now, LastFrom: FromPlatform}
	if err := s.Store.PutThread(ctx, t); err != nil {
		return t, err
	}
	if err := s.Store.InsertThreadMessage(ctx, store.ThreadMessage{ID: newID(), ThreadID: t.ID, From: FromPlatform, Author: author,
		Body: body, CreatedAt: now}); err != nil {
		return t, err
	}
	return t, s.markRead(ctx, t.ID, store.PlatformParty)
}

// Reply adds a message to a thread. venueID: the venue writing (its own
// threads only), or "" for the platform. Internal: a note for superusers
// (the platform only).
func (s *Service) Reply(ctx context.Context, threadID, venueID, author, body string, internal bool) (store.Thread, store.ThreadMessage, error) {
	_, body, err := checkMessage("", body, false)
	if err != nil {
		return store.Thread{}, store.ThreadMessage{}, err
	}
	t, err := s.thread(ctx, threadID, venueID)
	if err != nil {
		return t, store.ThreadMessage{}, err
	}
	from := FromPlatform
	if venueID != "" {
		from = FromVenue
		internal = false
	}
	if t.Announcement && !internal {
		return t, store.ThreadMessage{}, ErrAnnouncement
	}
	now := s.Now().UTC()
	m := store.ThreadMessage{ID: newID(), ThreadID: t.ID, VenueID: t.VenueID, From: from, Author: author, Body: body, Internal: internal, CreatedAt: now}
	if err := s.Store.InsertThreadMessage(ctx, m); err != nil {
		return t, m, err
	}
	if !internal {
		t.UpdatedAt, t.LastFrom = now, from
		t.Status = store.ThreadOpen
		if from == FromPlatform {
			t.Status = store.ThreadWaiting
		}
		if err := s.Store.PutThread(ctx, t); err != nil {
			return t, m, err
		}
	}
	return t, m, s.markRead(ctx, t.ID, party(venueID))
}

// ReadThread: a thread with its messages for the venue (venueID; marks it
// read for the venue, internal notes left out) or the platform ("").
func (s *Service) ReadThread(ctx context.Context, threadID, venueID string) (ThreadDetail, error) {
	t, err := s.thread(ctx, threadID, venueID)
	if err != nil {
		return ThreadDetail{}, err
	}
	ms, err := s.Store.ThreadMessages(ctx, t.ID)
	if err != nil {
		return ThreadDetail{}, err
	}
	out := ThreadDetail{Thread: t, Messages: []store.ThreadMessage{}}
	for _, m := range ms {
		if venueID != "" && m.Internal {
			continue
		}
		out.Messages = append(out.Messages, m)
	}
	if venueID != "" {
		out = forVenue(out)
	}
	return out, s.markRead(ctx, t.ID, party(venueID))
}

// SetThreadStatus: the platform sets a thread open, waiting or closed.
func (s *Service) SetThreadStatus(ctx context.Context, threadID, status string) (store.Thread, error) {
	if status != store.ThreadOpen && status != store.ThreadWaiting && status != store.ThreadClosed {
		return store.Thread{}, fmt.Errorf("%w: status is open, waiting or closed", ErrInvalid)
	}
	t, err := s.Store.GetThread(ctx, threadID)
	if err != nil {
		return t, err
	}
	if t.Announcement {
		return t, ErrAnnouncement
	}
	t.Status = status
	return t, s.Store.PutThread(ctx, t)
}

// VenueThreads: the venue's threads and the announcements, newest first;
// unread: those with something from the platform the venue hasn't read.
func (s *Service) VenueThreads(ctx context.Context, venueID string) ([]ThreadView, int, error) {
	own, err := s.Store.Threads(ctx, venueID)
	if err != nil {
		return nil, 0, err
	}
	ann, err := s.Store.Threads(ctx, "")
	if err != nil {
		return nil, 0, err
	}
	reads, err := s.Store.ThreadReads(ctx, venueID)
	if err != nil {
		return nil, 0, err
	}
	all := append(own, ann...)
	sortThreadViews(all)
	out, unread := make([]ThreadView, 0, len(all)), 0
	for _, t := range all {
		r, ok := reads[t.ID]
		u := t.LastFrom == FromPlatform && (!ok || t.UpdatedAt.After(r))
		if u {
			unread++
		}
		t.CreatedBy = "" // not who on the platform wrote
		out = append(out, ThreadView{Thread: t, Unread: u})
	}
	return out, unread, nil
}

// PlatformThreads: every venue's threads and the announcements, newest
// first (with the venue's name); unread: the venues' messages the
// platform hasn't read.
func (s *Service) PlatformThreads(ctx context.Context) ([]ThreadView, int, error) {
	all, err := s.Store.AllThreads(ctx)
	if err != nil {
		return nil, 0, err
	}
	reads, err := s.Store.ThreadReads(ctx, store.PlatformParty)
	if err != nil {
		return nil, 0, err
	}
	names := map[string]string{}
	out, unread := make([]ThreadView, 0, len(all)), 0
	for _, t := range all {
		r, ok := reads[t.ID]
		u := t.LastFrom == FromVenue && (!ok || t.UpdatedAt.After(r))
		if u {
			unread++
		}
		v := ThreadView{Thread: t, Unread: u}
		if t.VenueID != "" {
			if _, ok := names[t.VenueID]; !ok {
				if e, err := s.Store.GetVenue(ctx, t.VenueID); err == nil {
					names[t.VenueID] = e.Name
				} else {
					names[t.VenueID] = t.VenueID
				}
			}
			v.VenueName = names[t.VenueID]
		}
		out = append(out, v)
	}
	return out, unread, nil
}

// VenueConversations: the venue's threads with their messages (no internal
// notes), for its data export.
func (s *Service) VenueConversations(ctx context.Context, venueID string) ([]ThreadDetail, error) {
	ts, err := s.Store.Threads(ctx, venueID)
	if err != nil {
		return nil, err
	}
	out := []ThreadDetail{}
	for _, t := range ts {
		ms, err := s.Store.ThreadMessages(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		d := ThreadDetail{Thread: t, Messages: []store.ThreadMessage{}}
		for _, m := range ms {
			if !m.Internal {
				d.Messages = append(d.Messages, m)
			}
		}
		out = append(out, forVenue(d))
	}
	return out, nil
}

// forVenue: what a venue sees of a thread: not who on the platform's side
// wrote (the team writes).
func forVenue(d ThreadDetail) ThreadDetail {
	if d.Thread.LastFrom == FromPlatform && d.Thread.Announcement || d.Thread.CreatedBy != "" && isPlatformStart(d) {
		d.Thread.CreatedBy = ""
	}
	for i := range d.Messages {
		if d.Messages[i].From == FromPlatform {
			d.Messages[i].Author = ""
		}
	}
	return d
}

// isPlatformStart: the platform wrote the thread's first message.
func isPlatformStart(d ThreadDetail) bool {
	return len(d.Messages) > 0 && d.Messages[0].From == FromPlatform
}

// thread: a thread the reader may see: a venue its own and the
// announcements (others answer not found), the platform all.
func (s *Service) thread(ctx context.Context, id, venueID string) (store.Thread, error) {
	t, err := s.Store.GetThread(ctx, id)
	if err != nil {
		return t, err
	}
	if venueID != "" && t.VenueID != venueID && !t.Announcement {
		return store.Thread{}, store.ErrNotFound
	}
	return t, nil
}

// party: whose read marks: the reading venue's, or the platform's ("").
func party(venueID string) string {
	if venueID != "" {
		return venueID
	}
	return store.PlatformParty
}

func (s *Service) markRead(ctx context.Context, threadID, party string) error {
	return s.Store.PutThreadRead(ctx, store.ThreadRead{ID: store.ThreadReadID(threadID, party), ThreadID: threadID, Party: party, ReadAt: s.Now().UTC()})
}

func sortThreadViews(ts []store.Thread) {
	for i := 1; i < len(ts); i++ { // newest first; few threads
		for j := i; j > 0 && ts[j].UpdatedAt.After(ts[j-1].UpdatedAt); j-- {
			ts[j], ts[j-1] = ts[j-1], ts[j]
		}
	}
}
