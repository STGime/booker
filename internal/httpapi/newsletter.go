package httpapi

import (
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// The guest's newsletter page (the link in the confirmation email): GET
// shows what the link does and a button, POST does it. A GET never
// changes anything, since mail scanners open links on their own.

//go:embed i18n/newsletter.json
var newsletterJSON []byte

var newsletterText = func() map[string]map[string]string {
	var m map[string]map[string]string
	if err := json.Unmarshal(newsletterJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

var newsletterPage = template.Must(template.New("nl").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>body{margin:0;background:#f4f3f8;font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;color:#1d1b26}
main{max-width:460px;margin:12vh auto;padding:28px;background:#fff;border-radius:14px;box-shadow:0 2px 14px #0001}
h1{font-size:20px;margin:0 0 14px}p{margin:0 0 18px}.hint{color:#6b6878;font-size:14px;margin:22px 0 8px}
button{font:inherit;font-weight:600;border:0;border-radius:8px;padding:12px 20px;background:#5b3df5;color:#fff;cursor:pointer}
button.quiet{background:none;color:#5b3df5;padding:0;text-decoration:underline}</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Message}}</p>
{{if .Action}}<form method="post"><input type="hidden" name="t" value="{{.Token}}"><input type="hidden" name="lang" value="{{.Lang}}">
<input type="hidden" name="a" value="{{.Action}}"><button>{{.Button}}</button></form>{{end}}
{{if .Offer}}<p class="hint">{{.Hint}}</p><form method="post"><input type="hidden" name="t" value="{{.Token}}"><input type="hidden" name="lang" value="{{.Lang}}">
<input type="hidden" name="a" value="unsubscribe"><button class="quiet">{{.OfferButton}}</button></form>{{end}}
</main></body></html>`))

type nlView struct {
	Lang, Title, Message, Token, Action, Button string
	Offer                                       bool // offer to unsubscribe
	Hint, OfferButton                           string
}

func (a *API) newsletterPage(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		r.Form = r.URL.Query()
	}
	token, action := r.Form.Get("t"), r.Form.Get("a")
	lang := r.Form.Get("lang")
	if _, ok := newsletterText[lang]; !ok {
		lang = "en"
	}
	l := newsletterText[lang]
	venue := ""
	fill := func(s, email string) string {
		return strings.NewReplacer("{venue}", venue, "{email}", email).Replace(s)
	}
	v := nlView{Lang: lang, Token: token}
	show := func(status int) {
		v.Title = fill(l["title"], "")
		if venue == "" {
			v.Title = l["title_plain"]
		}
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer") // the link's secret stays here
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		w.WriteHeader(status)
		if err := newsletterPage.Execute(w, v); err != nil {
			slog.Warn("newsletter page", "err", err)
		}
	}
	failed := func(err error) {
		if errors.Is(err, booking.ErrNewsletterLink) || errors.Is(err, store.ErrNotFound) {
			v.Message, v.Token = l["invalid"], ""
			show(http.StatusNotFound)
			return
		}
		slog.Error("newsletter", "err", err)
		v.Message, v.Token = l["error"], ""
		show(http.StatusInternalServerError)
	}
	var (
		b      store.Booking
		status string
		err    error
	)
	if r.Method == http.MethodPost {
		if action != booking.NewsletterConfirm && action != booking.NewsletterUnsubscribe {
			failed(booking.ErrNewsletterLink)
			return
		}
		b, status, err = a.svc.NewsletterAction(r.Context(), r.PathValue("id"), token, action)
	} else {
		b, status, err = a.svc.NewsletterLink(r.Context(), r.PathValue("id"), token)
	}
	if b.VenueID != "" {
		if e, eerr := a.svc.Engine(r.Context(), b.VenueID); eerr == nil {
			venue = e.Venue().Name
		}
	}
	if err != nil {
		failed(err)
		return
	}
	offer := func() {
		v.Offer, v.Hint, v.OfferButton = true, l["unsubscribe_hint"], l["unsubscribe"]
	}
	switch {
	case r.Method == http.MethodGet && action == booking.NewsletterUnsubscribe &&
		(status == store.ConsentConfirmed || status == store.ConsentPending):
		v.Message, v.Action, v.Button = fill(l["ask_unsubscribe"], b.Email), booking.NewsletterUnsubscribe, l["unsubscribe"]
	case status == store.ConsentPending && r.Method == http.MethodGet:
		ok, perr := a.svc.NewsletterPending(r.Context(), b)
		if perr != nil {
			failed(perr)
			return
		}
		if !ok { // a newer email holds the link
			failed(booking.ErrNewsletterLink)
			return
		}
		v.Message, v.Action, v.Button = fill(l["ask_confirm"], b.Email), booking.NewsletterConfirm, l["confirm"]
	case status == store.ConsentConfirmed:
		v.Message = fill(l["confirmed"], "")
		offer()
	case status == store.ConsentUnsubscribed:
		v.Message, v.Token = fill(l["unsubscribed"], ""), ""
	default:
		failed(booking.ErrNewsletterLink)
		return
	}
	show(http.StatusOK)
}

// withdrawNewsletter: staff record that a guest no longer wants the
// newsletter.
func (a *API) withdrawNewsletter(w http.ResponseWriter, r *http.Request) {
	g, err := a.svc.WithdrawNewsletter(r.Context(), r.PathValue("venue"), r.PathValue("key"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, g)
}

// newsletterSubscribers: the confirmed subscribers, as JSON or (format=csv)
// as a file for the venue's newsletter tool.
func (a *API) newsletterSubscribers(w http.ResponseWriter, r *http.Request) {
	subs, err := a.svc.NewsletterSubscribers(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	if r.URL.Query().Get("format") != "csv" {
		writeJSON(w, 200, map[string]any{"subscribers": subs})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="newsletter-subscribers.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"email", "name", "language", "confirmed_at", "source"})
	for _, s := range subs {
		src := s.Source
		if src == "" {
			src = "double_opt_in"
		}
		_ = cw.Write([]string{csvSafe(s.Email), csvSafe(s.Name), s.Lang, s.ConfirmedAt.UTC().Format(time.RFC3339), src})
	}
	cw.Flush()
}

// csvSafe keeps a spreadsheet from reading a cell as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// resendNewsletter: staff send a guest's newsletter confirmation again.
func (a *API) resendNewsletter(w http.ResponseWriter, r *http.Request) {
	n, ok := a.notifier(w)
	if !ok {
		return
	}
	b, err := a.svc.NewsletterResendBooking(r.Context(), r.PathValue("venue"), r.PathValue("key"))
	if err != nil {
		fail(w, err)
		return
	}
	rec, err := n.ResendNewsletter(r.Context(), b)
	switch {
	case errors.Is(err, notify.ErrResendLimit), errors.Is(err, store.ErrConflict):
		writeJSON(w, 429, apiError{Code: "too_soon", Message: "this confirmation was sent again often enough"})
	case errors.Is(err, notify.ErrTooSoon):
		writeJSON(w, 429, apiError{Code: "too_soon", Message: "sent again a moment ago; try in a few minutes"})
	case errors.Is(err, notify.ErrSkipped):
		writeJSON(w, 409, apiError{Code: "email_off", Message: "this email is switched off in the settings"})
	case errors.Is(err, notify.ErrNotPaid):
		writeJSON(w, 402, apiError{Code: "plan_required", Message: "emails are sent on a paid plan"})
	case errors.Is(err, notify.ErrLimit):
		writeJSON(w, 429, apiError{Code: "email_limit", Message: err.Error()})
	case err != nil && rec.ID == "":
		fail(w, err)
	default:
		w.WriteHeader(http.StatusNoContent) // sent (a failed send is logged and retried)
	}
}
