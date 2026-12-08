package waitlist_test

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
)

type outbox struct {
	mu   sync.Mutex
	msgs []notify.Message
	fail bool
}

func (o *outbox) Send(_ context.Context, m notify.Message) (string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail {
		return "", errors.New("down")
	}
	o.msgs = append(o.msgs, m)
	return "id", nil
}

func (o *outbox) last(t *testing.T) (notify.Message, string) {
	t.Helper()
	if len(o.msgs) == 0 {
		t.Fatal("no email sent")
	}
	m := o.msgs[len(o.msgs)-1]
	link := regexp.MustCompile(`https://site\.test/[^\s]+`).FindString(m.Text)
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("t") == "" {
		t.Fatalf("no link in %q", m.Text)
	}
	return m, u.Query().Get("t")
}

func setup() (*waitlist.Service, *store.Memory, *outbox, *time.Time) {
	mem := store.NewMemory()
	box := &outbox{}
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	s := &waitlist.Service{Store: mem, Sender: box, From: "X <hello@site.test>", SiteURL: "https://site.test/", Now: func() time.Time { return now }}
	return s, mem, box, &now
}

func TestJoinAndConfirm(t *testing.T) {
	s, mem, box, now := setup()
	ctx := context.Background()
	if err := s.Join(ctx, waitlist.Join{Email: "  Anna@Example.COM ", Lang: "de", Kind: "bowling", Source: "/de"}); err != nil {
		t.Fatal(err)
	}
	m, token := box.last(t)
	if m.To[0] != "anna@example.com" || !strings.Contains(m.Text, "/de/warteliste/bestaetigen?t=") || !strings.Contains(m.Subject, "Warteliste") {
		t.Fatalf("german email to the cleaned address: %+v", m)
	}
	e, _ := mem.GetWaitlist(ctx, waitlist.ID("anna@example.com"))
	if e.Kind != "bowling" || e.ConfirmedAt != nil || e.Consent != waitlist.Consent || e.TokenHash == nil || *e.TokenHash == token {
		t.Fatalf("stored unconfirmed, token only hashed: %+v", e)
	}
	// a second sign-up right away sends nothing new
	_ = s.Join(ctx, waitlist.Join{Email: "anna@example.com"})
	if len(box.msgs) != 1 {
		t.Fatalf("resent too soon: %d", len(box.msgs))
	}
	if l, err := s.Confirm(ctx, token); err != nil || l != "de" {
		t.Fatalf("confirm: %v %v", l, err)
	}
	if _, err := s.Confirm(ctx, token); !errors.Is(err, waitlist.ErrToken) {
		t.Fatalf("link used twice: %v", err)
	}
	// confirmed: joining again sends nothing and changes nothing
	*now = now.Add(time.Hour)
	_ = s.Join(ctx, waitlist.Join{Email: "anna@example.com", Lang: "en"})
	if len(box.msgs) != 1 {
		t.Fatal("confirmed address got another email")
	}
	if es, _ := s.Entries(ctx); len(es) != 1 || es[0].TokenHash != nil || es[0].Lang != "de" {
		t.Fatalf("entries: %+v", es)
	}
	if err := s.Leave(ctx, "ANNA@example.com"); err != nil {
		t.Fatal(err)
	}
	if es, _ := s.Entries(ctx); len(es) != 0 {
		t.Fatal("left the list")
	}
}

func TestBadInputAndOldLinks(t *testing.T) {
	s, _, box, now := setup()
	ctx := context.Background()
	for _, e := range []string{"", "nope", "a@b", "a@.com", "x@y.z.", "a b@c.de", "<a@b.de>", strings.Repeat("a", 250) + "@b.de"} {
		if err := s.Join(ctx, waitlist.Join{Email: e}); !errors.Is(err, waitlist.ErrEmail) {
			t.Errorf("%q: %v", e, err)
		}
	}
	if _, err := s.Confirm(ctx, "short"); !errors.Is(err, waitlist.ErrToken) {
		t.Fatal(err)
	}
	if _, err := s.Confirm(ctx, strings.Repeat("x", 43)); !errors.Is(err, waitlist.ErrToken) {
		t.Fatal(err)
	}
	_ = s.Join(ctx, waitlist.Join{Email: "late@example.com", Kind: "spaceship"})
	_, token := box.last(t)
	*now = now.Add(waitlist.TokenTTL + time.Minute)
	if _, err := s.Confirm(ctx, token); !errors.Is(err, waitlist.ErrToken) {
		t.Fatalf("expired link: %v", err)
	}
	// a new sign-up after ResendAfter sends a fresh link, the old one stops working
	_ = s.Join(ctx, waitlist.Join{Email: "late@example.com", Lang: "en"})
	m, fresh := box.last(t)
	if fresh == token || !strings.Contains(m.Text, "https://site.test/waitlist/confirm?t=") {
		t.Fatalf("fresh english link: %s", m.Text)
	}
	if _, err := s.Confirm(ctx, fresh); err != nil {
		t.Fatal(err)
	}
}

func TestFailedSendAndPurge(t *testing.T) {
	s, mem, box, now := setup()
	ctx := context.Background()
	box.fail = true
	if err := s.Join(ctx, waitlist.Join{Email: "a@example.com"}); err == nil {
		t.Fatal("send failure must show")
	}
	box.fail = false
	if err := s.Join(ctx, waitlist.Join{Email: "a@example.com"}); err != nil || len(box.msgs) != 1 {
		t.Fatalf("retry right away after a failed send: %v %d", err, len(box.msgs))
	}
	_ = s.Join(ctx, waitlist.Join{Email: "b@example.com"})
	_, tok := box.last(t)
	_, _ = s.Confirm(ctx, tok)
	*now = now.Add(waitlist.TokenTTL + time.Hour)
	n, err := s.Purge(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	all, _ := mem.WaitlistEntries(ctx)
	if len(all) != 1 || all[0].Email != "b@example.com" {
		t.Fatalf("kept: %+v", all)
	}
}
