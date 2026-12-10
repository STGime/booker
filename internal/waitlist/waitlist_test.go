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
	if l, err := s.Confirm(ctx, token); err != nil || l != "de" {
		t.Fatalf("a second click on a link that worked: %v %v", l, err)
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
	_ = s.Join(ctx, waitlist.Join{Email: "a@example.com"}) // logged, not shown: the answer is the same for everyone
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

func TestResendLimitsAndOldLinks(t *testing.T) {
	s, mem, box, now := setup()
	ctx := context.Background()
	_ = s.Join(ctx, waitlist.Join{Email: "v@example.com", Source: "=HYPERLINK(1)"})
	_, first := box.last(t)
	if e, _ := mem.GetWaitlist(ctx, waitlist.ID("v@example.com")); e.Source != "" {
		t.Fatalf("free text as source: %q", e.Source)
	}
	for i := 0; i < 5; i++ {
		*now = now.Add(waitlist.ResendAfter + time.Second)
		_ = s.Join(ctx, waitlist.Join{Email: "v@example.com"})
	}
	if len(box.msgs) != waitlist.MaxSendsPerDay {
		t.Fatalf("at most %d emails a day, got %d", waitlist.MaxSendsPerDay, len(box.msgs))
	}
	*now = now.Add(24 * time.Hour)
	_ = s.Join(ctx, waitlist.Join{Email: "v@example.com"})
	if len(box.msgs) != waitlist.MaxSendsPerDay+1 {
		t.Fatal("a new day allows another email")
	}
	_, latest := box.last(t)
	if _, err := s.Confirm(ctx, first); !errors.Is(err, waitlist.ErrToken) {
		t.Fatalf("a link two emails back: %v", err)
	}
	if _, err := s.Confirm(ctx, latest); err != nil {
		t.Fatal(err)
	}
}

func TestPrevLinkAndPurgeAfterResend(t *testing.T) {
	s, mem, box, now := setup()
	ctx := context.Background()
	_ = s.Join(ctx, waitlist.Join{Email: "p@example.com"})
	_, first := box.last(t)
	// someone signs the address up again on day 6: the first link keeps working
	*now = now.Add(6*24*time.Hour + 23*time.Hour)
	_ = s.Join(ctx, waitlist.Join{Email: "p@example.com"})
	*now = now.Add(2 * time.Hour)
	if n, _ := s.Purge(ctx); n != 0 {
		t.Fatal("purged although a fresh link is out")
	}
	if _, err := s.Confirm(ctx, first); err != nil {
		t.Fatalf("first link after a resend: %v", err)
	}
	if e, _ := mem.GetWaitlist(ctx, waitlist.ID("p@example.com")); e.ConfirmedAt == nil {
		t.Fatal("not confirmed")
	}
}

func TestGateAndBackground(t *testing.T) {
	s, _, box, _ := setup()
	ctx := context.Background()
	open := false
	s.Gate = func() bool { return open }
	if err := s.Join(ctx, waitlist.Join{Email: "g@example.com"}); !errors.Is(err, waitlist.ErrBusy) {
		t.Fatalf("no budget: %v", err)
	}
	open = true
	var jobs []func()
	s.Go = func(f func()) { jobs = append(jobs, f) }
	if err := s.Join(ctx, waitlist.Join{Email: "g@example.com"}); err != nil || len(box.msgs) != 0 || len(jobs) != 1 {
		t.Fatalf("sent in the background: %v %d %d", err, len(box.msgs), len(jobs))
	}
	jobs[0]()
	if len(box.msgs) != 1 {
		t.Fatal("background send")
	}
	// confirmed or waiting addresses take no budget
	open = false
	if err := s.Join(ctx, waitlist.Join{Email: "g@example.com"}); err != nil {
		t.Fatalf("waiting address: %v", err)
	}
}

func TestPurgeAfterMaxKeep(t *testing.T) {
	s, mem, box, now := setup()
	ctx := context.Background()
	_ = s.Join(ctx, waitlist.Join{Email: "old@example.com"})
	_, tok := box.last(t)
	_, _ = s.Confirm(ctx, tok)
	*now = now.Add(waitlist.MaxKeep - time.Hour)
	_ = s.Join(ctx, waitlist.Join{Email: "new@example.com"})
	_, tok = box.last(t)
	_, _ = s.Confirm(ctx, tok)
	if n, _ := s.Purge(ctx); n != 0 {
		t.Fatal("purged a confirmed entry before its time")
	}
	*now = now.Add(2 * time.Hour)
	if n, err := s.Purge(ctx); err != nil || n != 1 {
		t.Fatalf("purge after %v: %d %v", waitlist.MaxKeep, n, err)
	}
	all, _ := mem.WaitlistEntries(ctx)
	if len(all) != 1 || all[0].Email != "new@example.com" {
		t.Fatalf("kept: %+v", all)
	}
}

// password pulls the demo password out of the access email.
func password(t *testing.T, m notify.Message) string {
	t.Helper()
	p := regexp.MustCompile(`(?m)^(?:Password|Passwort): (\S+)$`).FindStringSubmatch(m.Text)
	if p == nil {
		t.Fatalf("no password in %q", m.Text)
	}
	return p[1]
}

func TestDemoAccess(t *testing.T) {
	s, mem, box, now := setup()
	s.Demo, s.AppURL = true, "https://site.test/app/"
	ctx := context.Background()
	_ = s.Join(ctx, waitlist.Join{Email: "anna@example.com", Lang: "en"})
	_, token := box.last(t)
	if _, err := s.Confirm(ctx, token); err != nil {
		t.Fatal(err)
	}
	// confirming sends the way in: the address and a simple password
	m := box.msgs[len(box.msgs)-1]
	pw := password(t, m)
	if !strings.Contains(m.Text, "anna@example.com") || !strings.Contains(m.Text, "https://site.test/app/") || !regexp.MustCompile(`^[a-z]+-\d{6}$`).MatchString(pw) {
		t.Fatalf("access email: %q", m.Text)
	}
	// it is the welcome: a greeting and what to try first, in text and HTML
	if !strings.Contains(m.Subject, "Welcome") || !strings.Contains(m.Text, "Five things to try") || strings.Count(m.HTML, "<li") != 5 || strings.Count(m.Text, "\n1. ") != 1 || !strings.Contains(m.Text, "\n5. ") {
		t.Fatalf("welcome: %s / %q", m.Subject, m.Text)
	}
	e, _ := mem.GetWaitlist(ctx, waitlist.ID("anna@example.com"))
	if e.DemoHash == nil || strings.Contains(*e.DemoHash, pw) {
		t.Fatalf("password not stored as a hash: %+v", e.DemoHash)
	}
	// a second click on the link sends nothing more
	n := len(box.msgs)
	_, _ = s.Confirm(ctx, token)
	if len(box.msgs) != n {
		t.Fatal("second confirmation sent again")
	}

	// signing in: the address (any case) and the password
	if _, err := s.DemoLogin(ctx, " Anna@Example.com", pw); err != nil {
		t.Fatalf("login: %v", err)
	}
	for _, bad := range [][2]string{{"anna@example.com", pw + "x"}, {"anna@example.com", ""}, {"bob@example.com", pw}, {"nope", pw}} {
		if _, err := s.DemoLogin(ctx, bad[0], bad[1]); !errors.Is(err, waitlist.ErrLogin) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	// unconfirmed addresses get no access
	_ = s.Join(ctx, waitlist.Join{Email: "bob@example.com"})
	if _, err := s.DemoLogin(ctx, "bob@example.com", ""); !errors.Is(err, waitlist.ErrLogin) {
		t.Fatal("unconfirmed login")
	}

	// lost the email: signing up again sends a new password; the one
	// before keeps working (someone else typing the address can't lock
	// its owner out), the one before that stops
	*now = now.Add(waitlist.ResendAfter + time.Minute)
	if err := s.Join(ctx, waitlist.Join{Email: "anna@example.com"}); err != nil {
		t.Fatal(err)
	}
	pw2 := password(t, box.msgs[len(box.msgs)-1])
	if pw2 == pw {
		t.Fatal("same password again")
	}
	for _, p := range []string{pw, pw2} {
		if _, err := s.DemoLogin(ctx, "anna@example.com", p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	*now = now.Add(waitlist.ResendAfter + time.Minute)
	_ = s.Join(ctx, waitlist.Join{Email: "anna@example.com"})
	pw3 := password(t, box.msgs[len(box.msgs)-1])
	if _, err := s.DemoLogin(ctx, "anna@example.com", pw); !errors.Is(err, waitlist.ErrLogin) {
		t.Fatal("password from two emails ago still works")
	}
	for _, p := range []string{pw2, pw3} {
		if _, err := s.DemoLogin(ctx, "anna@example.com", p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	// but not more often than the confirmation emails
	k := len(box.msgs)
	_ = s.Join(ctx, waitlist.Join{Email: "anna@example.com"})
	if len(box.msgs) != k {
		t.Fatal("resent within ResendAfter")
	}

	// without the demo, confirming sends nothing more (as before)
	s2, _, box2, _ := setup()
	_ = s2.Join(ctx, waitlist.Join{Email: "c@example.com"})
	_, tok := box2.last(t)
	_, _ = s2.Confirm(ctx, tok)
	if len(box2.msgs) != 1 {
		t.Fatal("access email without the demo")
	}
}

func TestDemoAccessGerman(t *testing.T) {
	s, _, box, _ := setup()
	s.Demo, s.AppURL = true, "https://site.test/app/"
	ctx := context.Background()
	_ = s.Join(ctx, waitlist.Join{Email: "jan@example.com", Lang: "de"})
	_, token := box.last(t)
	_, _ = s.Confirm(ctx, token)
	m := box.msgs[len(box.msgs)-1]
	if !strings.Contains(m.Subject, "Willkommen") || !strings.Contains(m.Subject, "Demo") || password(t, m) == "" || !strings.Contains(m.HTML, "Passwort") || strings.Count(m.HTML, "<li") != 5 || strings.Contains(m.Text, "{") {
		t.Fatalf("german access email: %s / %q", m.Subject, m.Text)
	}
}
