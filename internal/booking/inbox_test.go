package booking_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/store"
)

func TestInbox(t *testing.T) {
	ctx := context.Background()
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	if err := svc.SetVenue(ctx, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	const v = "schwarzlicht-insel"
	tick := func() { now = now.Add(time.Minute) }

	// invalid input
	for _, c := range [][2]string{{"", "x"}, {"a\nb", "x"}, {"ok", ""}, {"ok", strings.Repeat("x", booking.MaxMessageBody+1)}} {
		if _, err := svc.StartThread(ctx, v, booking.FromVenue, "o@x.test", c[0], c[1]); !errors.Is(err, booking.ErrInvalid) {
			t.Fatalf("%q: %v", c, err)
		}
	}
	if _, err := svc.StartThread(ctx, "nope", booking.FromVenue, "o@x.test", "s", "b"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown venue: %v", err)
	}

	// the venue asks: open, unread for the platform, read for the venue
	th, err := svc.StartThread(ctx, v, booking.FromVenue, "o@x.test", "  Widget  ", "Wie binde ich das Widget ein?")
	if err != nil || th.Status != store.ThreadOpen || th.Subject != "Widget" {
		t.Fatalf("start: %+v %v", th, err)
	}
	if _, n, _ := svc.VenueThreads(ctx, v); n != 0 {
		t.Fatalf("venue unread after writing: %d", n)
	}
	ps, n, _ := svc.PlatformThreads(ctx)
	if n != 1 || len(ps) != 1 || !ps[0].Unread || ps[0].VenueName != "Schwarzlicht-Insel" {
		t.Fatalf("platform: %d %+v", n, ps)
	}

	// the platform reads it, notes something internal, answers: waiting
	tick()
	if d, err := svc.ReadThread(ctx, th.ID, ""); err != nil || len(d.Messages) != 1 {
		t.Fatalf("platform read: %+v %v", d, err)
	}
	if _, n, _ := svc.PlatformThreads(ctx); n != 0 {
		t.Fatalf("read: %d", n)
	}
	tick()
	if x, m, err := svc.Reply(ctx, th.ID, "", "boss@x.test", "Kunde ist neu", true); err != nil || !m.Internal || x.Status != store.ThreadOpen {
		t.Fatalf("note: %+v %+v %v", x, m, err)
	}
	if _, n, _ := svc.VenueThreads(ctx, v); n != 0 {
		t.Fatalf("a note is nothing new for the venue: %d", n)
	}
	tick()
	if x, _, err := svc.Reply(ctx, th.ID, "", "boss@x.test", "Unter Einstellungen → Widget.", false); err != nil || x.Status != store.ThreadWaiting || x.LastFrom != "platform" {
		t.Fatalf("answer: %+v %v", x, err)
	}
	vs, n, _ := svc.VenueThreads(ctx, v)
	if n != 1 || !vs[0].Unread {
		t.Fatalf("venue unread: %d %+v", n, vs)
	}
	// the venue reads: no internal note
	tick()
	d, err := svc.ReadThread(ctx, th.ID, v)
	if err != nil || len(d.Messages) != 2 || d.Messages[1].Body != "Unter Einstellungen → Widget." || d.Messages[1].Author != "" || d.Messages[0].Author != "o@x.test" {
		t.Fatalf("venue read (no superuser address): %+v %v", d, err)
	}
	if _, n, _ := svc.VenueThreads(ctx, v); n != 0 {
		t.Fatalf("venue read: %d", n)
	}
	// the venue answers: open again
	tick()
	if x, _, err := svc.Reply(ctx, th.ID, v, "o@x.test", "Danke!", true); err != nil || x.Status != store.ThreadOpen {
		t.Fatalf("venue reply (internal ignored): %+v %v", x, err)
	}
	if ms, _ := svc.Store.ThreadMessages(ctx, th.ID); ms[len(ms)-1].Internal {
		t.Fatal("a venue can't write notes")
	}
	// other venues don't see it
	if _, err := svc.ReadThread(ctx, th.ID, "other"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other venue: %v", err)
	}
	if _, _, err := svc.Reply(ctx, th.ID, "other", "x@x.test", "hi", false); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("other venue reply: %v", err)
	}
	// status by the platform
	if x, err := svc.SetThreadStatus(ctx, th.ID, store.ThreadClosed); err != nil || x.Status != store.ThreadClosed {
		t.Fatalf("close: %+v %v", x, err)
	}
	if _, err := svc.SetThreadStatus(ctx, th.ID, "lost"); !errors.Is(err, booking.ErrInvalid) {
		t.Fatal(err)
	}

	// an announcement: in the venue's list, unread, no replies
	tick()
	ann, err := svc.Announce(ctx, "boss@x.test", "Neu: Rechnungen", "Ab heute …")
	if err != nil || !ann.Announcement {
		t.Fatal(err)
	}
	vs, n, _ = svc.VenueThreads(ctx, v)
	if n != 1 || len(vs) != 2 || vs[0].ID != ann.ID || !vs[0].Unread {
		t.Fatalf("announcement: %d %+v", n, vs)
	}
	if _, _, err := svc.Reply(ctx, ann.ID, v, "o@x.test", "?", false); !errors.Is(err, booking.ErrAnnouncement) {
		t.Fatalf("reply to announcement: %v", err)
	}
	if _, err := svc.ReadThread(ctx, ann.ID, v); err != nil {
		t.Fatal(err)
	}
	// the platform starts one: waiting for the venue, unread there
	tick()
	p, err := svc.StartThread(ctx, v, booking.FromPlatform, "boss@x.test", "Ihr Testzeitraum", "Wie läuft es?")
	if err != nil || p.Status != store.ThreadWaiting {
		t.Fatal(p, err)
	}
	if _, n, _ := svc.VenueThreads(ctx, v); n != 1 {
		t.Fatalf("from the platform: %d", n)
	}
	// at most MaxOpenThreads waiting for an answer
	for i := 0; i < booking.MaxOpenThreads; i++ {
		if _, err := svc.StartThread(ctx, v, booking.FromVenue, "o@x.test", "s", "b"); err != nil {
			if !errors.Is(err, booking.ErrTooManyThreads) || i < booking.MaxOpenThreads-1 {
				t.Fatalf("%d: %v", i, err)
			}
		}
	}
	if _, err := svc.StartThread(ctx, v, booking.FromVenue, "o@x.test", "s", "b"); !errors.Is(err, booking.ErrTooManyThreads) {
		t.Fatalf("cap: %v", err)
	}
	// the export: the venue's threads with their messages, no notes
	cs, err := svc.VenueConversations(ctx, v)
	if err != nil || len(cs) != 2+booking.MaxOpenThreads {
		t.Fatalf("export: %d %v", len(cs), err)
	}
	for _, c := range cs {
		for _, m := range c.Messages {
			if m.Internal {
				t.Fatal("note exported")
			}
		}
	}
	info, err := svc.CreateBackup(ctx, v, "manual")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := svc.BackupFile(ctx, v, info.Name)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var b booking.Backup
	if err := json.NewDecoder(zr).Decode(&b); err != nil || len(b.Conversations) != 2+booking.MaxOpenThreads {
		t.Fatalf("in the backup: %d %v", len(b.Conversations), err)
	}
}
