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
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// Consent is the version of the sign-up text people agree to; change it
// when the wording next to the form changes.
const Consent = "waitlist-v1"

const (
	// TokenTTL: how long a confirmation link works; unconfirmed entries
	// are deleted after it.
	TokenTTL = 7 * 24 * time.Hour
	// ResendAfter: another sign-up with the same address within this time
	// sends no new email (nobody can flood someone's inbox through us).
	ResendAfter = 10 * time.Minute
)

// Kinds of venue people can pick on the form.
var Kinds = []string{"bowling", "minigolf", "activity", "party", "restaurant", "other"}

var (
	ErrEmail = errors.New("that doesn't look like an email address")
	ErrToken = errors.New("this confirmation link doesn't work (anymore)")
)

//go:embed i18n/*.json
var i18nFS embed.FS

type texts struct{ Subject, Hello, Ask, Button, After, NotYou, Footer string }

var mailTexts = func() map[string]texts {
	out := map[string]texts{}
	for _, l := range []string{"en", "de"} {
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

func lang(l string) string {
	if l == "de" {
		return "de"
	}
	return "en"
}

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
	now := s.now()
	e, err := s.Store.GetWaitlist(ctx, ID(email))
	switch {
	case errors.Is(err, store.ErrNotFound):
		token, hash := newToken()
		e = store.WaitlistEntry{ID: ID(email), Email: email, Lang: lang(in.Lang), Kind: kind, Source: cut(strings.TrimSpace(in.Source), 200),
			Consent: Consent, TokenHash: &hash, TokenSentAt: &now, CreatedAt: now}
		if err := s.Store.InsertWaitlist(ctx, e); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return nil // the same address at the same moment (a double click)
			}
			return err
		}
		return s.send(ctx, e, token)
	case err != nil:
		return err
	case e.ConfirmedAt != nil:
		return nil // already on the list
	case e.TokenSentAt != nil && now.Sub(*e.TokenSentAt) < ResendAfter:
		return nil // the link is on its way
	}
	token, hash := newToken()
	e.TokenHash, e.TokenSentAt, e.Lang = &hash, &now, lang(in.Lang)
	fields := []string{"token_hash", "token_sent_at", "lang"}
	if kind != "" {
		e.Kind = kind
		fields = append(fields, "kind")
	}
	if err := s.Store.UpdateWaitlist(ctx, e, fields...); err != nil {
		return err
	}
	return s.send(ctx, e, token)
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
		return fmt.Errorf("waitlist: confirmation email: %w", err)
	}
	return nil
}

func (s *Service) link(l, token string) string {
	path := "/waitlist/confirm"
	if l == "de" {
		path = "/de/warteliste/bestaetigen"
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
	sent := e.CreatedAt // TokenSentAt is cleared when a send failed
	if e.TokenSentAt != nil {
		sent = *e.TokenSentAt
	}
	if s.now().Sub(sent) > TokenTTL {
		return "", ErrToken
	}
	now := s.now()
	e.ConfirmedAt, e.TokenHash = &now, nil
	if err := s.Store.UpdateWaitlist(ctx, e, "confirmed_at", "token_hash"); err != nil {
		return "", err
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
		if e.ConfirmedAt == nil && s.now().Sub(e.CreatedAt) > TokenTTL {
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
			e.TokenHash = nil
			out = append(out, e)
		}
	}
	return out, err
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

func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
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
