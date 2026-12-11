package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/internal/waitlist"
)

// Trying the app: people on the waiting list who confirmed their address
// get a password by email (waitlist.Service.Demo). Signing in with it
// gives a session with its own copy of the demo venue (booking.CreateSandbox):
// everything can be changed there, nothing touches the demo venue, and the
// copy is deleted on sign-out or after booking.SandboxTTL.

// MaxSandboxes: demo sessions at the same time (each is a venue copy).
const MaxSandboxes = 300

const demoPrefix = "dm1."

type demoClaims struct {
	Email string `json:"e"`
	Venue string `json:"v"`
	Exp   int64  `json:"x"`
}

func (a *API) demoOn() bool {
	return a.cfg.DemoVenue != "" && a.cfg.Waitlist != nil && a.cfg.Waitlist.Demo
}

// demoToken signs a session: dm1.<claims>.<HMAC>.
func (a *API) demoToken(c demoClaims) string {
	b, _ := json.Marshal(c)
	body := base64.RawURLEncoding.EncodeToString(b)
	m := hmac.New(sha256.New, a.sessionKey)
	m.Write([]byte(demoPrefix + body))
	return demoPrefix + body + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *API) demoClaims(tok string) (demoClaims, bool) {
	rest, ok := strings.CutPrefix(tok, demoPrefix)
	body, sig, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 {
		return demoClaims{}, false
	}
	m := hmac.New(sha256.New, a.sessionKey)
	m.Write([]byte(demoPrefix + body))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, m.Sum(nil)) {
		return demoClaims{}, false
	}
	var c demoClaims
	b, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || json.Unmarshal(b, &c) != nil || !store.IsSandbox(c.Venue) || a.svc.Now().Unix() > c.Exp {
		return demoClaims{}, false
	}
	return c, true
}

func (a *API) demoLogin(w http.ResponseWriter, r *http.Request) {
	if !a.demoOn() {
		http.NotFound(w, r)
		return
	}
	var in struct{ Email, Password string }
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON")
		return
	}
	// guesses: wrong passwords per address (signing in again and again
	// with the right one is fine), and all tries per client address
	// (each try takes a slot first, so tries sent at once count too; a
	// right password gives it back)
	addr := waitlist.CleanEmail(in.Email)
	if !a.demoMail.allow(addr) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "too many tries, wait a bit"})
		return
	}
	e, err := a.cfg.Waitlist.DemoLogin(r.Context(), in.Email, in.Password)
	if err == nil {
		a.demoMail.undo(addr)
	}
	if errors.Is(err, waitlist.ErrLogin) {
		writeJSON(w, 401, apiError{Code: "unauthorized", Message: "email or password not right"})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	ps, err := a.svc.Store.Plans(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	n := 0
	for _, p := range ps {
		if store.IsSandbox(p.ID) {
			n++
		}
	}
	if n >= MaxSandboxes {
		writeJSON(w, 503, apiError{Code: "busy", Message: "many people are trying the app right now, try again soon"})
		return
	}
	// a new session starts fresh: the previous copy goes
	// (in the background: deleting takes a few round trips; until it's
	// done the old session still works, and a failure is cleared up later)
	if e.DemoVenue != nil {
		old, bg := *e.DemoVenue, context.WithoutCancel(r.Context())
		del := func() {
			if err := a.svc.DeleteSandbox(bg, old); err != nil {
				slog.Warn("demo: old copy", "venue", old, "err", err)
			}
		}
		if a.svc.Background != nil {
			a.svc.Background(del)
		} else {
			del()
		}
	}
	exp := a.svc.Now().Add(booking.SandboxTTL)
	id, err := a.svc.CreateSandbox(r.Context(), a.cfg.DemoVenue, exp)
	if err != nil {
		fail(w, err)
		return
	}
	if err := a.cfg.Waitlist.SetDemoVenue(r.Context(), e, id); err != nil {
		_ = a.svc.DeleteSandbox(r.Context(), id)
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"token": a.demoToken(demoClaims{Email: e.Email, Venue: id, Exp: exp.Unix()}), "venue": id, "expiresAt": exp.UTC()})
}

// demoLogout ends a session: its copy is deleted.
func (a *API) demoLogout(w http.ResponseWriter, r *http.Request) {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	c, ok := a.demoClaims(tok)
	if !ok {
		unauthorized(w)
		return
	}
	if err := a.svc.DeleteSandbox(r.Context(), c.Venue); err != nil {
		fail(w, err)
		return
	}
	if a.cfg.Waitlist != nil {
		if e, err := a.svc.Store.GetWaitlist(r.Context(), waitlist.ID(c.Email)); err == nil && e.DemoVenue != nil && *e.DemoVenue == c.Venue {
			_ = a.cfg.Waitlist.SetDemoVenue(r.Context(), e, "")
		}
	}
	w.WriteHeader(204)
}

// QuestionsPerHour: "Ask us!" messages per demo session and hour;
// MaxQuestion: the longest message (characters).
const (
	QuestionsPerHour = 5
	MaxQuestion      = 2000
)

// demoQuestion keeps a question from someone trying the app ("Ask us!")
// for the platform's superusers, and emails it to QuestionsTo if set.
func (a *API) demoQuestion(w http.ResponseWriter, r *http.Request) {
	p := who(r)
	if p.DemoVenue == "" {
		writeJSON(w, 403, apiError{Code: "forbidden", Message: "only while trying the app"})
		return
	}
	var in struct{ Message, Page, Lang string }
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON")
		return
	}
	in.Message = strings.TrimSpace(in.Message)
	if in.Message == "" || utf8.RuneCountInString(in.Message) > MaxQuestion || !utf8.ValidString(in.Message) {
		bad(w, "a message of at most 2000 characters is needed")
		return
	}
	if !a.questLim.allow(p.UserID) {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "that's a lot of questions, we'll answer the ones you sent first"})
		return
	}
	page := ""
	if pageRe.MatchString(in.Page) {
		page = in.Page
	}
	lang := engine.NormLang(in.Lang)
	if err := a.keepQuestion(r.Context(), p.Email, in.Message, page, lang, "demo"); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 202, map[string]string{"status": "received"})
}

// keepQuestion stores an "Ask us!" question for the superusers and emails
// it to QuestionsTo (reply goes to the asker). from: demo or site.
func (a *API) keepQuestion(ctx context.Context, email, message, page, lang, from string) error {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	q := store.Question{ID: hex.EncodeToString(b), Email: email, Message: message, Page: page, Lang: lang, CreatedAt: a.svc.Now().UTC()}
	if err := a.svc.Store.InsertQuestion(ctx, q); err != nil {
		return err
	}
	if a.cfg.QuestionsTo != "" && a.cfg.Notifier != nil && a.cfg.Notifier.Sender != nil {
		m := notify.Message{From: a.cfg.Notifier.From, To: []string{a.cfg.QuestionsTo}, ReplyTo: email,
			Subject: "Question from " + email, Text: message + "\n\n-- " + email + " (" + from + ", " + page + ", " + lang + ")\n"}
		a.mails.Add(1)
		go func() {
			defer a.mails.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if _, err := a.cfg.Notifier.Sender.Send(ctx, m); err != nil {
				slog.Warn("question email", "err", err)
			}
		}()
	}
	return nil
}

// siteQuestion: "Ask us!" on the website, for people who aren't signed in:
// their email address and the question. A honeypot field, limits per
// network and per address, and a cap for everyone together per hour.
func (a *API) siteQuestion(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email, Message, Page, Lang string
		Website                    string `json:"website"` // honeypot: empty for people
	}
	if err := decode(r, &in); err != nil {
		bad(w, "invalid JSON")
		return
	}
	ok := map[string]string{"status": "received"}
	if in.Website != "" { // a bot filled in the hidden field: answer as usual, keep nothing
		slog.Info("site question: honeypot", "ip", a.clientIP(r))
		writeJSON(w, 202, ok)
		return
	}
	email := waitlist.CleanEmail(in.Email)
	if email == "" {
		writeJSON(w, 400, apiError{Code: "invalid_email", Message: "an email address is needed, so we can answer"})
		return
	}
	in.Message = strings.TrimSpace(in.Message)
	if in.Message == "" || utf8.RuneCountInString(in.Message) > MaxQuestion || !utf8.ValidString(in.Message) {
		bad(w, "a message of at most 2000 characters is needed")
		return
	}
	if !a.siteQWide.allow(widePrefix(a.clientIP(r))) || !a.siteQAddr.allow(email) || !a.siteQAll.allow("all") {
		writeJSON(w, 429, apiError{Code: "rate_limited", Message: "that's a lot of questions, please try again later"})
		return
	}
	page := "site"
	if p := strings.Trim(strings.ToLower(in.Page), "/"); p != "" {
		if c := "site/" + p; pageRe.MatchString(c) {
			page = c
		}
	}
	lang := engine.NormLang(in.Lang)
	if err := a.keepQuestion(r.Context(), email, in.Message, page, lang, "site"); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 202, ok)
}

// pageRe: where in the app a question was asked (a route, no free text)
var pageRe = regexp.MustCompile(`^[a-z/]{0,40}$`)

func (a *API) platformQuestions(w http.ResponseWriter, r *http.Request) {
	qs, err := a.svc.Store.Questions(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"questions": qs})
}

func (a *API) answerQuestion(w http.ResponseWriter, r *http.Request) {
	now := a.svc.Now().UTC()
	if err := a.svc.Store.UpdateQuestion(r.Context(), store.Question{ID: r.PathValue("id"), AnsweredAt: &now}, "answered_at"); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(204)
}

func (a *API) deleteQuestion(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.Store.DeleteQuestion(r.Context(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(204)
}
