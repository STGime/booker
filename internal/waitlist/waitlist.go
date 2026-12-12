// Package waitlist is the marketing site's waiting list with double opt-in:
// someone enters their email, we send one confirmation link (only to that
// address), and the entry counts once the link was used. Entries never
// confirmed are deleted after 7 days (Purge, run by the emails job).
//
// The answer to a sign-up is the same whether the address was new, waiting
// or already confirmed, so the form can't tell anyone who is on the list.
package waitlist

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// Consent is the version of the sign-up text people agree to; change it
// when the wording next to the form changes.
const Consent = "waitlist-v2"

const (
	// TokenTTL: how long a confirmation link works; unconfirmed entries
	// are deleted after it.
	TokenTTL = 7 * 24 * time.Hour
	// MaxKeep: confirmed entries are deleted this long after the sign-up
	// (the privacy policy promises at most 24 months).
	MaxKeep = 730 * 24 * time.Hour
	// ResendAfter: another sign-up with the same address within this time
	// sends no new email (nobody can flood someone's inbox through us).
	ResendAfter = 10 * time.Minute
	// MaxSendsPerDay: confirmation emails to one address per 24 hours.
	MaxSendsPerDay = 3
)

// Kinds of venue people can pick on the form.
var Kinds = []string{"bowling", "minigolf", "activity", "party", "restaurant", "other"}

var (
	ErrEmail = errors.New("that doesn't look like an email address")
	ErrToken = errors.New("this confirmation link doesn't work (anymore)")
	// ErrBusy: the hourly email budget (Service.Gate) is used up.
	ErrBusy = errors.New("lots of sign-ups right now, try again in a bit")
)

// sourceRe: the page a sign-up came from, a site path (no free text: the
// value ends up in a spreadsheet).
var sourceRe = regexp.MustCompile(`^/[a-z0-9/_-]{0,199}$`)

//go:embed i18n/*.json
var i18nFS embed.FS

type texts struct{ Subject, Hello, Ask, Button, After, NotYou, Footer string }

var mailTexts = func() map[string]texts {
	out := map[string]texts{}
	for _, l := range engine.AllLangs {
		b, err := i18nFS.ReadFile("i18n/" + l + ".json")
		if err != nil {
			panic(err)
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			panic(err)
		}
		r := strings.NewReplacer("{brand}", brand.Get().Name)
		out[l] = texts{r.Replace(m["subject"]), r.Replace(m["hello"]), r.Replace(m["ask"]), r.Replace(m["button"]),
			r.Replace(m["after"]), r.Replace(m["notYou"]), r.Replace(m["footer"])}
	}
	return out
}()

// Service runs the waiting list.
type Service struct {
	Store   store.Store
	Sender  notify.Sender
	From    string // From header of the confirmation email
	SiteURL string // e.g. https://example.com; the link points to /waitlist/confirm there
	Now     func() time.Time
	// Gate takes a slot of the overall email budget before an email goes
	// out; false = none left (ErrBusy). nil = no budget.
	Gate func() bool
	// Go runs the sending in the background (so a sign-up answers at once
	// whether or not an email goes out); nil = send before returning.
	Go func(func())
	// Demo: confirmed addresses get a password for trying the app (see
	// DemoLogin); AppURL is where they sign in.
	Demo   bool
	AppURL string
}

// Join is what the form sends.
type Join struct {
	Email  string `json:"email"`
	Lang   string `json:"lang"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// CleanEmail lower-cases and checks an address; "" if it isn't one.
func CleanEmail(raw string) string {
	e := strings.ToLower(strings.TrimSpace(raw))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 254 {
		return ""
	}
	_, domain, _ := strings.Cut(e, "@")
	if !strings.Contains(domain, ".") || strings.HasSuffix(domain, ".") || strings.HasPrefix(domain, ".") {
		return ""
	}
	return e
}

// ID of an address's entry: the hex SHA-256 of the cleaned address.
func ID(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:])
}

func lang(l string) string { return engine.NormLang(l) }

// Join puts someone on the list (unconfirmed) and emails them the link.
func (s *Service) Join(ctx context.Context, in Join) error {
	email := CleanEmail(in.Email)
	if email == "" {
		return ErrEmail
	}
	kind := ""
	if slices.Contains(Kinds, in.Kind) {
		kind = in.Kind
	}
	source := ""
	if src := strings.ToLower(strings.TrimSpace(in.Source)); sourceRe.MatchString(src) {
		source = src
	}
	now := s.now()
	e, err := s.Store.GetWaitlist(ctx, ID(email))
	switch {
	case errors.Is(err, store.ErrNotFound):
		e = store.WaitlistEntry{ID: ID(email), Email: email, Lang: lang(in.Lang), Kind: kind, Source: source,
			Consent: Consent, CreatedAt: now}
		if !s.budget() {
			return ErrBusy
		}
		token, hash := newToken()
		e.TokenHash, e.TokenSentAt, e.Sends, e.SendsSince = &hash, &now, 1, &now
		if err := s.Store.InsertWaitlist(ctx, e); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return nil // the same address at the same moment (a double click)
			}
			return err
		}
		s.dispatch(e, token)
		return nil
	case err != nil:
		return err
	case e.ConfirmedAt != nil && !s.Demo:
		return nil // already on the list
	case e.TokenSentAt != nil && now.Sub(*e.TokenSentAt) < ResendAfter:
		return nil // the link (or the demo password) is on its way
	}
	if e.SendsSince == nil || now.Sub(*e.SendsSince) >= 24*time.Hour {
		e.Sends, e.SendsSince = 0, &now
	}
	if e.Sends >= MaxSendsPerDay {
		return nil // enough emails to this address for today
	}
	if !s.budget() {
		return ErrBusy
	}
	if e.ConfirmedAt != nil {
		// on the list already: a new demo password instead (lost the email)
		e.TokenSentAt, e.Sends = &now, e.Sends+1
		if err := s.Store.UpdateWaitlist(ctx, e, "token_sent_at", "sends", "sends_since"); err != nil {
			return err
		}
		s.grantDemoLater(e)
		return nil
	}
	token, hash := newToken()
	// the link sent before keeps working until it expires
	e.PrevTokenHash, e.TokenHash, e.TokenSentAt, e.Sends = e.TokenHash, &hash, &now, e.Sends+1
	fields := []string{"prev_token_hash", "token_hash", "token_sent_at", "sends", "sends_since"}
	if l := lang(in.Lang); in.Lang != "" && l != e.Lang {
		e.Lang = l
		fields = append(fields, "lang")
	}
	if kind != "" {
		e.Kind = kind
		fields = append(fields, "kind")
	}
	if err := s.Store.UpdateWaitlist(ctx, e, fields...); err != nil {
		return err
	}
	s.dispatch(e, token)
	return nil
}

func (s *Service) budget() bool { return s.Gate == nil || s.Gate() }

// dispatch sends the email, in the background when Go is set.
func (s *Service) dispatch(e store.WaitlistEntry, token string) {
	if s.Go == nil {
		_ = s.send(context.Background(), e, token)
		return
	}
	s.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = s.send(ctx, e, token)
	})
}

// send emails the confirmation link. If that fails, the address may sign
// up again right away (the next try isn't held back by ResendAfter).
func (s *Service) send(ctx context.Context, e store.WaitlistEntry, token string) error {
	m := confirmMail(e.Lang, s.link(e.Lang, token))
	m.From, m.To, m.ReplyTo = s.From, []string{e.Email}, brand.Get().SupportEmail
	m.IdempotencyKey = "waitlist-" + (*e.TokenHash)[:32]
	if _, err := s.Sender.Send(ctx, m); err != nil {
		e.TokenSentAt = nil
		_ = s.Store.UpdateWaitlist(ctx, e, "token_sent_at")
		err = fmt.Errorf("waitlist: confirmation email: %w", err)
		slog.Error("waitlist", "err", err)
		return err
	}
	return nil
}

func (s *Service) link(l, token string) string {
	path := map[string]string{"de": "/de/warteliste/bestaetigen", "fr": "/fr/liste-attente/confirmer"}[l]
	if path == "" {
		path = "/waitlist/confirm"
	}
	return strings.TrimRight(s.SiteURL, "/") + path + "?t=" + token
}

// Confirm uses a confirmation link and returns the entry's language. Using
// a link again after it worked is ErrToken.
func (s *Service) Confirm(ctx context.Context, token string) (string, error) {
	if len(token) < 20 || len(token) > 100 {
		return "", ErrToken
	}
	e, err := s.Store.WaitlistByToken(ctx, hashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrToken
	}
	if err != nil {
		return "", err
	}
	if e.ConfirmedAt != nil {
		return e.Lang, nil // a second click on a link that worked
	}
	// a link is good for TokenTTL after the latest email (TokenSentAt is
	// cleared when a send failed: then from the sign-up)
	if s.now().Sub(lastSent(e)) > TokenTTL {
		return "", ErrToken
	}
	now := s.now()
	e.ConfirmedAt = &now
	if err := s.Store.UpdateWaitlist(ctx, e, "confirmed_at"); err != nil {
		return "", err
	}
	if s.Demo && s.budget() {
		s.grantDemoLater(e)
	}
	return e.Lang, nil
}

// Leave takes an address off the list (the link in later emails, or a
// request by email to support).
func (s *Service) Leave(ctx context.Context, email string) error {
	if email = CleanEmail(email); email == "" {
		return ErrEmail
	}
	return s.Store.DeleteWaitlist(ctx, ID(email))
}

// Purge deletes entries that were not confirmed within TokenTTL; it
// returns how many.
func (s *Service) Purge(ctx context.Context) (int, error) {
	es, err := s.Store.WaitlistEntries(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range es {
		stale := e.ConfirmedAt == nil && s.now().Sub(lastSent(e)) > TokenTTL
		if stale || (!e.CreatedAt.IsZero() && s.now().Sub(e.CreatedAt) > MaxKeep) {
			if err := s.Store.DeleteWaitlist(ctx, e.ID); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// Entries lists the confirmed entries, oldest first (the platform's list).
func (s *Service) Entries(ctx context.Context) ([]store.WaitlistEntry, error) {
	es, err := s.Store.WaitlistEntries(ctx)
	out := []store.WaitlistEntry{}
	for _, e := range es {
		if e.ConfirmedAt != nil {
			e.TokenHash, e.PrevTokenHash = nil, nil
			out = append(out, e)
		}
	}
	return out, err
}

// lastSent: when the latest confirmation email went out (else the sign-up).
func lastSent(e store.WaitlistEntry) time.Time {
	if e.TokenSentAt != nil && e.TokenSentAt.After(e.CreatedAt) {
		return *e.TokenSentAt
	}
	return e.CreatedAt
}

func newToken() (token, hash string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, hashToken(token)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// confirmMail is the double opt-in email: plain words, one link.
func confirmMail(l, link string) notify.Message {
	t := mailTexts[lang(l)]
	text := t.Hello + "\n\n" + t.Ask + "\n\n" + link + "\n\n" + t.After + "\n\n" + t.NotYou + "\n\n" + t.Footer + "\n"
	h := html.EscapeString
	br := brand.Get()
	page := `<!doctype html><html lang="` + lang(l) + `"><body style="margin:0;padding:24px;font-family:system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;color:#1c1b22;background:#ffffff;">` +
		`<div style="max-width:480px;margin:0 auto;font-size:16px;line-height:1.5;">` +
		`<p style="font-size:22px;font-weight:800;color:` + h(br.Colors["primary"]) + `;margin:0 0 24px;">` + h(br.Name) + `</p>` +
		`<p>` + h(t.Hello) + `</p><p>` + h(t.Ask) + `</p>` +
		`<p style="margin:24px 0;"><a href="` + h(link) + `" style="display:inline-block;padding:14px 20px;background:` + h(br.Colors["primary"]) + `;color:#ffffff;text-decoration:none;font-weight:700;border-radius:8px;">` + h(t.Button) + `</a></p>` +
		`<p>` + h(t.After) + `</p>` +
		`<p style="color:#6b6878;font-size:14px;">` + h(t.NotYou) + `</p>` +
		`<p style="color:#6b6878;font-size:14px;margin-top:32px;">` + h(t.Footer) + `</p>` +
		`</div></body></html>`
	return notify.Message{Subject: t.Subject, Text: text, HTML: page}
}
