package waitlist

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// ErrLogin: the address and password don't open the demo (one error for
// every reason, so the answer doesn't tell who is on the list).
var ErrLogin = errors.New("email or password not right")

// demo texts, from the same translation files as the confirmation email
var demoTexts = func() map[string]map[string]string {
	out := map[string]map[string]string{}
	r := strings.NewReplacer("{brand}", brand.Get().Name)
	for _, l := range []string{"en", "de"} {
		b, err := i18nFS.ReadFile("i18n/" + l + ".json")
		if err != nil {
			panic(err)
		}
		var m map[string]string
		if err := json.Unmarshal(b, &m); err != nil {
			panic(err)
		}
		t := map[string]string{}
		for k, v := range m {
			if strings.HasPrefix(k, "demo") {
				t[k] = r.Replace(v)
			}
		}
		out[l] = t
	}
	return out
}()

// password words: easy to type, the same in English and German
var pwWords = []string{"bowling", "minigolf", "strike", "spare", "laser", "party", "neon", "kegel",
	"lane", "glow", "pin", "ball", "turbo", "rocket", "comet", "planet"}

// newPassword: a word and four digits, e.g. "comet-4821".
func newPassword() string {
	w, _ := rand.Int(rand.Reader, big.NewInt(int64(len(pwWords))))
	n, _ := rand.Int(rand.Reader, big.NewInt(9000))
	return fmt.Sprintf("%s-%d", pwWords[w.Int64()], 1000+n.Int64())
}

func hashPassword(pw string) string {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	sum := argon2.IDKey([]byte(pw), salt, 2, 19*1024, 1, 32)
	return "argon2id$" + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(sum)
}

func checkPassword(hash, pw string) bool {
	parts := strings.Split(hash, "$")
	if len(parts) != 3 || parts[0] != "argon2id" {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[1])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(want) != 32 {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, 2, 19*1024, 1, 32)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// grantDemo gives a confirmed address a new demo password and emails it.
func (s *Service) grantDemo(ctx context.Context, e store.WaitlistEntry) error {
	pw := newPassword()
	h := hashPassword(pw)
	e.DemoHash = &h
	if err := s.Store.UpdateWaitlist(ctx, e, "demo_hash"); err != nil {
		return err
	}
	m := demoMail(e.Lang, e.Email, pw, s.AppURL)
	m.From, m.To, m.ReplyTo = s.From, []string{e.Email}, brand.Get().SupportEmail
	if _, err := s.Sender.Send(ctx, m); err != nil {
		err = fmt.Errorf("waitlist: demo access email: %w", err)
		slog.Error("waitlist", "err", err)
		return err
	}
	return nil
}

// grantDemoLater sends the access email like the confirmation: in the
// background when Go is set.
func (s *Service) grantDemoLater(e store.WaitlistEntry) {
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = s.grantDemo(ctx, e)
	}
	if s.Go == nil {
		run()
		return
	}
	s.Go(run)
}

// DemoLogin checks an address and its demo password; it returns the
// confirmed entry.
func (s *Service) DemoLogin(ctx context.Context, email, password string) (store.WaitlistEntry, error) {
	email = CleanEmail(email)
	if email == "" || password == "" || len(password) > 100 {
		return store.WaitlistEntry{}, ErrLogin
	}
	e, err := s.Store.GetWaitlist(ctx, ID(email))
	if errors.Is(err, store.ErrNotFound) {
		return store.WaitlistEntry{}, ErrLogin
	}
	if err != nil {
		return store.WaitlistEntry{}, err
	}
	if e.ConfirmedAt == nil || e.DemoHash == nil || !checkPassword(*e.DemoHash, strings.TrimSpace(password)) {
		return store.WaitlistEntry{}, ErrLogin
	}
	return e, nil
}

// SetDemoVenue records the copy of the demo venue of the session signed in
// now ("" = none).
func (s *Service) SetDemoVenue(ctx context.Context, e store.WaitlistEntry, venueID string) error {
	if venueID == "" {
		e.DemoVenue = nil
	} else {
		e.DemoVenue = &venueID
	}
	return s.Store.UpdateWaitlist(ctx, e, "demo_venue")
}

// demoMail: the address, the password and the way in.
func demoMail(l, email, pw, appURL string) notify.Message {
	t := demoTexts[lang(l)]
	text := t["demoHello"] + "\n\n" + t["demoIntro"] + "\n\n" + appURL + "\n\n" +
		t["demoEmail"] + ": " + email + "\n" + t["demoPassword"] + ": " + pw + "\n\n" +
		t["demoHow"] + "\n\n" + t["demoAsk"] + "\n\n" + t["demoLost"] + "\n\n" + mailTexts[lang(l)].Footer + "\n"
	h := html.EscapeString
	br := brand.Get()
	page := `<!doctype html><html lang="` + lang(l) + `"><body style="margin:0;padding:24px;font-family:system-ui,-apple-system,'Segoe UI',Roboto,Arial,sans-serif;color:#1c1b22;background:#ffffff;">` +
		`<div style="max-width:480px;margin:0 auto;font-size:16px;line-height:1.5;">` +
		`<p style="font-size:22px;font-weight:800;color:` + h(br.Colors["primary"]) + `;margin:0 0 24px;">` + h(br.Name) + `</p>` +
		`<p>` + h(t["demoHello"]) + `</p><p>` + h(t["demoIntro"]) + `</p>` +
		`<table role="presentation" style="margin:20px 0;border-collapse:collapse;background:#f6f5f9;border-radius:8px;"><tr><td style="padding:12px 16px;color:#6b6878;">` + h(t["demoEmail"]) +
		`</td><td style="padding:12px 16px;font-weight:600;">` + h(email) + `</td></tr><tr><td style="padding:0 16px 12px;color:#6b6878;">` + h(t["demoPassword"]) +
		`</td><td style="padding:0 16px 12px;font-weight:600;font-family:ui-monospace,Menlo,monospace;font-size:18px;">` + h(pw) + `</td></tr></table>` +
		`<p style="margin:24px 0;"><a href="` + h(appURL) + `" style="display:inline-block;padding:14px 20px;background:` + h(br.Colors["primary"]) + `;color:#ffffff;text-decoration:none;font-weight:700;border-radius:8px;">` + h(t["demoButton"]) + `</a></p>` +
		`<p>` + h(t["demoHow"]) + `</p><p>` + h(t["demoAsk"]) + `</p>` +
		`<p style="color:#6b6878;font-size:14px;">` + h(t["demoLost"]) + `</p>` +
		`<p style="color:#6b6878;font-size:14px;margin-top:32px;">` + h(mailTexts[lang(l)].Footer) + `</p>` +
		`</div></body></html>`
	return notify.Message{Subject: t["demoSubject"], Text: text, HTML: page}
}
