package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// Platform emails come from the product itself (not from a venue): to
// venue owners and staff. They are sent on any plan; superusers edit their
// texts (stored as the "platform-emails" setting).
var PlatformKinds = []string{"platform_welcome", "platform_trial_ending", "platform_trial_ended", "platform_payment_failed", "platform_payment_overdue", "platform_invoice", "platform_locked",
	"platform_plan_ended", "platform_member_added", "platform_invite", "platform_message", "platform_inbox_message", "platform_inbox_venue"}

// PlatformPlaceholders can be used in platform emails. button is a block:
// a button that opens the admin app.
var PlatformPlaceholders = []string{"venue", "role", "days", "trial_end", "lock_date", "invoice_no", "amount", "subject", "message", "button", "brand", "email", "by"}

const platformSetting = "platform-emails"

// MaxMessage: characters of a superuser message.
const MaxMessage = 5000

// IsPlatformKind reports whether k is one of PlatformKinds.
func IsPlatformKind(k string) bool {
	for _, x := range PlatformKinds {
		if x == k {
			return true
		}
	}
	return false
}

// PlatformDefaults: language → kind → default text of the platform emails.
func PlatformDefaults() map[string]map[string]Text {
	out := map[string]map[string]Text{}
	for lang, t := range catalog {
		out[lang] = map[string]Text{}
		for _, k := range PlatformKinds {
			out[lang][k] = t.Templates[k]
		}
	}
	return out
}

// PlatformTemplates returns the superusers' texts (kind → template).
func (n *Notifier) PlatformTemplates(ctx context.Context) (map[string]engine.EmailTemplate, error) {
	raw, err := n.Svc.Store.GetSetting(ctx, platformSetting)
	if errors.Is(err, store.ErrNotFound) {
		return map[string]engine.EmailTemplate{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]engine.EmailTemplate{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ValidatePlatform checks platform email texts.
func ValidatePlatform(ts map[string]engine.EmailTemplate) error {
	for k, t := range ts {
		if !IsPlatformKind(k) {
			return fmt.Errorf("%w: unknown email %q", booking.ErrInvalid, k)
		}
		for _, part := range []struct {
			texts engine.I18n
			max   int
			line  bool
		}{{t.Subject, engine.MaxEmailSubject, true}, {t.Body, engine.MaxEmailBody, false}} {
			for lang, s := range part.texts {
				if !engine.KnownLang(lang) || utf8.RuneCountInString(s) > part.max || !utf8.ValidString(s) || (part.line && strings.ContainsAny(s, "\r\n")) {
					return fmt.Errorf("%w: email %q (%s): the subject must be one line (at most %d characters), the text at most %d", booking.ErrInvalid, k, lang, engine.MaxEmailSubject, engine.MaxEmailBody)
				}
			}
		}
	}
	return nil
}

// SetPlatformTemplates stores the superusers' texts.
func (n *Notifier) SetPlatformTemplates(ctx context.Context, ts map[string]engine.EmailTemplate) error {
	if err := ValidatePlatform(ts); err != nil {
		return err
	}
	raw, err := json.Marshal(ts)
	if err != nil {
		return err
	}
	return n.Svc.Store.PutSetting(ctx, platformSetting, raw)
}

// PlatformData fills a platform email.
type PlatformData struct {
	Venue     string
	Role      string // owner | staff
	TrialEnds *time.Time
	Subject   string         // platform_message, platform_inbox_*: the subject
	Message   string         // platform_message, platform_inbox_*: the text
	Loc       *time.Location // the venue's time zone (dates); nil = Berlin
	Email     string         // platform_invite: the invited address
	By        string         // platform_invite: who invited
	Days      int            // platform_invite: days the invite is valid
	Path      string         // the button's link: the app's address plus this (e.g. "?a=signup&email=…")
	LockAt    *time.Time     // platform_payment_overdue: when the venue locks
	InvoiceNo string         // platform_invoice
	Amount    string         // platform_invoice: the amount, formatted
	// Attachments go with the email (platform_invoice: the PDF).
	Attachments []Attachment
}

// PlatformDailyLimit: automatic platform emails about one venue per day.
const PlatformDailyLimit = 20

// platformLog: where platform emails are logged. Never a venue id (slugs
// can't start with "_"), so they don't count against a venue's booking
// emails; per venue for the automatic ones, to cap them.
func platformLog(venueID string) string {
	if venueID == "" || venueID == "platform" {
		return "_platform"
	}
	return "_p-" + venueID
}

func (n *Notifier) platformText(ts map[string]engine.EmailTemplate, kind, lang string) Text {
	d := catalog[lang].Templates[kind]
	t := ts[kind]
	if s := strings.TrimSpace(t.Subject[lang]); s != "" {
		d.Subject = t.Subject[lang]
	}
	if s := strings.TrimSpace(t.Body[lang]); s != "" {
		d.Body = t.Body[lang]
	}
	return d
}

// RenderPlatform builds a platform email.
func (n *Notifier) RenderPlatform(ts map[string]engine.EmailTemplate, kind, lang string, d PlatformData, test bool) Rendered {
	lang = Lang(lang, "en")
	l := catalog[lang].Labels
	br := brand.Get()
	w := &view{lang: lang, l: l, v: engine.Venue{TimeFormat: "24h"}}
	trialEnd, days := "", ""
	if d.TrialEnds != nil {
		loc := d.Loc
		if loc == nil {
			loc = berlin()
		}
		trialEnd = w.date(d.TrialEnds.In(loc))
		days = fmt.Sprint(int(d.TrialEnds.Sub(n.now()).Hours()/24 + 0.5))
	}
	if kind == "platform_welcome" {
		days = fmt.Sprint(booking.TrialDays)
	}
	lockDate := ""
	if d.LockAt != nil {
		loc := d.Loc
		if loc == nil {
			loc = berlin()
		}
		lockDate = w.date(d.LockAt.In(loc))
	}
	role := l["role_"+store.NormRole(d.Role)]
	values := map[string]string{"venue": d.Venue, "role": role, "days": days, "trial_end": trialEnd, "lock_date": lockDate, "invoice_no": d.InvoiceNo, "amount": d.Amount,
		"subject": d.Subject, "message": d.Message, "brand": br.Name, "button": "", "email": d.Email, "by": d.By}
	if d.Days > 0 {
		values["days"] = fmt.Sprint(d.Days)
	}
	w.values = values
	t := n.platformText(ts, kind, lang)
	plain := func(s string) string { return s }
	subject := strings.Join(strings.Fields(w.fill(t.Subject, plain)), " ")
	primary := br.Colors["primary"]
	if primary == "" {
		primary = "#5b3df5"
	}
	button := strings.ReplaceAll(l["open_app"], "{brand}", br.Name)
	var txt, htm []string
	if test {
		txt = append(txt, l["test_banner"])
		htm = append(htm, `<p style="margin:0 0 18px;padding:10px 12px;background:#fff6d6;border-radius:8px;font-size:13px">`+html.EscapeString(l["test_banner"])+`</p>`)
	}
	for _, p := range paragraphs(t.Body) {
		switch strings.TrimSpace(p) {
		case "{button}":
			if n.AppURL == "" {
				continue
			}
			link := n.AppURL
			if d.Path != "" {
				sep := "?"
				if strings.Contains(link, "?") {
					sep = "&"
				}
				link += sep + strings.TrimPrefix(d.Path, "?")
			}
			txt = append(txt, button+": "+link)
			htm = append(htm, fmt.Sprintf(`<p style="margin:0 0 18px"><a href="%s" style="display:inline-block;background:%s;color:#ffffff;padding:11px 20px;border-radius:8px;text-decoration:none;font-weight:600">%s</a></p>`,
				html.EscapeString(link), primary, html.EscapeString(button)))
			continue
		case "{message}":
			// the message keeps its own paragraphs
			for _, mp := range paragraphs(d.Message) {
				txt = append(txt, mp)
				htm = append(htm, `<p style="margin:0 0 18px;padding:2px 0 2px 14px;border-left:3px solid #dedad1">`+strings.ReplaceAll(html.EscapeString(mp), "\n", "<br>")+`</p>`)
			}
			continue
		}
		s := w.fill(p, plain)
		if strings.TrimSpace(s) == "" {
			continue
		}
		txt = append(txt, s)
		htm = append(htm, `<p style="margin:0 0 18px">`+strings.ReplaceAll(w.fill(p, html.EscapeString), "\n", "<br>")+`</p>`)
	}
	footer := strings.ReplaceAll(l["platform_footer"], "{brand}", br.Name)
	txt = append(txt, "--\n"+footer)
	// the website's look: warm paper, a white card with a fine line, the
	// logo mark (violet square, yellow offset) and the name in ink, dark
	// text; violet only for the button
	accent := br.Colors["accent"]
	if accent == "" {
		accent = "#ffd23f"
	}
	page := fmt.Sprintf(`<!doctype html><html lang="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title></head>`+
		`<body style="margin:0;padding:0;background:#faf9f6;font-family:'IBM Plex Sans',-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif">`+
		`<table role="presentation" width="100%%" style="border-collapse:collapse"><tr><td align="center" style="padding:32px 12px">`+
		`<table role="presentation" width="100%%" style="max-width:560px;border-collapse:separate;background:#ffffff;border:1px solid #dedad1;border-radius:8px">`+
		`<tr><td style="padding:22px 28px 18px;border-bottom:1px solid #dedad1;color:#1c1b22;font-size:19px;font-weight:700;letter-spacing:-0.01em">`+
		`<span style="display:inline-block;width:13px;height:13px;background:%s;border-radius:3px;box-shadow:4px 4px 0 %s;margin:0 14px 0 0;vertical-align:-1px"></span>%s</td></tr>`+
		`<tr><td style="padding:26px 28px 10px;color:#1c1b22;font-size:15px;line-height:1.6">%s</td></tr></table>`+
		`<p style="color:#5c5a66;font-size:12px;margin:16px 0 0">%s</p></td></tr></table></body></html>`,
		lang, html.EscapeString(subject), primary, accent, html.EscapeString(br.Name), strings.Join(htm, ""), html.EscapeString(footer))
	return Rendered{Subject: subject, HTML: page, Text: strings.Join(txt, "\n\n") + "\n"}
}

func berlin() *time.Location {
	if l, err := time.LoadLocation("Europe/Berlin"); err == nil {
		return l
	}
	return time.UTC
}

// SendPlatform sends a platform email to one address and logs it under
// logVenue (a venue id, or "platform"). id: "" for a new one, or a fixed
// id that makes a second send a no-op (store.ErrConflict).
func (n *Notifier) SendPlatform(ctx context.Context, kind, lang, to, logVenue, id string, d PlatformData) error {
	if n == nil {
		return ErrSkipped
	}
	if !engine.ValidEmail(to) {
		return ErrSkipped
	}
	ts, err := n.PlatformTemplates(ctx)
	if err != nil {
		return err
	}
	// superusers' messages always go out; the automatic ones can be off
	if ts[kind].Off && kind != "platform_message" {
		return ErrSkipped
	}
	log := platformLog(logVenue)
	// written by people (superusers' messages, the inbox): not counted
	// against the venue's automatic platform emails (billing warnings
	// must not be crowded out); the inbox limits posting itself
	if kind != "platform_message" && kind != "platform_inbox_message" && kind != "platform_inbox_venue" {
		count, err := n.Svc.Store.CountEmails(ctx, log, n.now().Add(-24*time.Hour))
		if err != nil {
			return err
		}
		if count >= PlatformDailyLimit {
			return ErrLimit
		}
	}
	if id == "" {
		id = newID()
	}
	rec := store.Email{ID: id, VenueID: log, Kind: kind, Status: store.EmailPending, CreatedAt: n.now().UTC()}
	if err := n.Svc.Store.InsertEmail(ctx, rec); err != nil {
		return err
	}
	r := n.RenderPlatform(ts, kind, lang, d, false)
	br := brand.Get()
	m := Message{From: fromHeader(br.MailFromName, n.From), To: []string{to}, ReplyTo: br.SupportEmail,
		Subject: r.Subject, HTML: r.HTML, Text: r.Text, IdempotencyKey: rec.ID, Attachments: d.Attachments}
	pid, err := n.Sender.Send(ctx, m)
	rec.Attempts = 1
	if err != nil {
		// platform emails are not retried: the sender sees the error
		rec.Status, rec.Error = store.EmailGaveUp, Redact(err.Error())
	} else {
		t := n.now().UTC()
		rec.Status, rec.ProviderID, rec.SentAt = store.EmailSent, pid, &t
	}
	if uerr := n.Svc.Store.UpdateEmail(ctx, rec); uerr != nil && err == nil {
		err = uerr
	}
	if err != nil {
		return SendError{err}
	}
	return nil
}

// Platform sends a platform email in the background of a request (welcome,
// member added): errors are only logged.
func (n *Notifier) Platform(ctx context.Context, kind, lang, to, logVenue string, d PlatformData) {
	if n == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
	defer cancel()
	if err := n.SendPlatform(ctx, kind, lang, to, logVenue, "", d); err != nil && !errors.Is(err, ErrSkipped) && !errors.Is(err, ErrLimit) {
		slog.Warn("platform email", "kind", kind, "err", err)
	}
}

// trialReminders tells owners of venues on trial two days before the test
// period ends (once per venue and end date).
func (n *Notifier) trialReminders(ctx context.Context) error {
	ps, err := n.Svc.Store.Plans(ctx)
	if err != nil {
		return err
	}
	now := n.now()
	for _, p := range ps {
		if p.Plan != store.PlanTrial || p.TrialEnds == nil || !p.TrialEnds.After(now) || p.TrialEnds.Sub(now) > 48*time.Hour {
			continue
		}
		v, err := n.Svc.Store.GetVenue(ctx, p.ID)
		if err != nil {
			continue
		}
		ms, err := n.Svc.Members(ctx, p.ID)
		if err != nil {
			return err
		}
		for _, m := range ms {
			if m.Role != booking.RoleAdmin {
				continue
			}
			id := fmt.Sprintf("trial-%s-%s-%d", p.ID, m.UserID, p.TrialEnds.Unix())
			loc, _ := time.LoadLocation(v.TimeZone)
			err := n.SendPlatform(ctx, "platform_trial_ending", v.DefaultLang, m.Email, p.ID, id, PlatformData{Venue: v.Name, TrialEnds: p.TrialEnds, Loc: loc})
			if err != nil && !errors.Is(err, store.ErrConflict) && !errors.Is(err, ErrSkipped) {
				slog.Warn("trial reminder", "venue", p.ID, "err", err)
			}
		}
	}
	return nil
}

// billingNotices tells a venue's admins when it closes or will close:
// the trial ended, the paid period of a cancelled plan ended, a charge is
// overdue (day 1 and day 3, with the date it locks) and when it locked.
// Once each (the email id says which).
func (n *Notifier) billingNotices(ctx context.Context) error {
	ps, err := n.Svc.Store.Plans(ctx)
	if err != nil {
		return err
	}
	now := n.now()
	day := 24 * time.Hour
	for _, p := range ps {
		if store.IsSandbox(p.ID) {
			continue
		}
		a := booking.AccessOf(p, now)
		var kind, id string
		d := PlatformData{TrialEnds: p.TrialEnds, LockAt: a.LockAt}
		switch {
		case a.Reason == "trial_ended" && now.Sub(*p.TrialEnds) < 7*day:
			kind, id = "platform_trial_ended", fmt.Sprintf("trial-ended-%s-%d", p.ID, p.TrialEnds.Unix())
		case a.Reason == "cancelled" && now.Sub(*p.PaidUntil) < 7*day:
			kind, id = "platform_plan_ended", fmt.Sprintf("plan-ended-%s-%d", p.ID, p.PaidUntil.Unix())
		case a.State == booking.AccessLocked && now.Sub(*p.PastDueSince) < (booking.GraceDays+7)*day:
			kind, id = "platform_locked", fmt.Sprintf("locked-%s-%d", p.ID, p.PastDueSince.Unix())
		case a.State == booking.AccessGrace && now.Sub(*p.PastDueSince) >= 3*day:
			kind, id = "platform_payment_overdue", fmt.Sprintf("overdue-%s-%d-3", p.ID, p.PastDueSince.Unix())
		case a.State == booking.AccessGrace && now.Sub(*p.PastDueSince) >= day:
			kind, id = "platform_payment_overdue", fmt.Sprintf("overdue-%s-%d-1", p.ID, p.PastDueSince.Unix())
		default:
			continue
		}
		v, err := n.Svc.Store.GetVenue(ctx, p.ID)
		if err != nil {
			continue
		}
		ms, err := n.Svc.Members(ctx, p.ID)
		if err != nil {
			return err
		}
		d.Venue = v.Name
		d.Loc, _ = time.LoadLocation(v.TimeZone)
		for _, m := range ms {
			if m.Role != booking.RoleAdmin {
				continue
			}
			err := n.SendPlatform(ctx, kind, v.DefaultLang, m.Email, p.ID, id+"-"+m.UserID, d)
			if err != nil && !errors.Is(err, store.ErrConflict) && !errors.Is(err, ErrSkipped) {
				slog.Warn("billing notice", "kind", kind, "venue", p.ID, "err", err)
			}
		}
	}
	return nil
}

// PreviewPlatform renders a platform email with example data; t
// (optional) replaces the stored text.
func (n *Notifier) PreviewPlatform(ctx context.Context, kind, lang string, t *engine.EmailTemplate, test bool) (Rendered, error) {
	if !IsPlatformKind(kind) {
		return Rendered{}, fmt.Errorf("%w: unknown email %q", booking.ErrInvalid, kind)
	}
	ts, err := n.PlatformTemplates(ctx)
	if err != nil {
		return Rendered{}, err
	}
	if t != nil {
		ts[kind] = *t
		if err := ValidatePlatform(map[string]engine.EmailTemplate{kind: *t}); err != nil {
			return Rendered{}, err
		}
	}
	end := n.now().Add(48 * time.Hour)
	l := catalog[Lang(lang, "en")].Labels
	d := PlatformData{Venue: "Kugelbahn Nord", Role: "book", TrialEnds: &end, Subject: l["sample_subject"], Message: l["sample_message"],
		Email: "alex@example.com", By: "owner@example.com"}
	if kind == "platform_invite" {
		d.Days = int(booking.InviteTTL / (24 * time.Hour))
	}
	return n.RenderPlatform(ts, kind, lang, d, test), nil
}

// TestPlatform sends a platform email with example data to one address.
func (n *Notifier) TestPlatform(ctx context.Context, kind, lang, to string, t *engine.EmailTemplate) error {
	if !engine.ValidEmail(to) {
		return fmt.Errorf("%w: no valid address to send the test to", booking.ErrInvalid)
	}
	r, err := n.PreviewPlatform(ctx, kind, lang, t, true)
	if err != nil {
		return err
	}
	br := brand.Get()
	if _, err := n.Sender.Send(ctx, Message{From: fromHeader(br.MailFromName, n.From), To: []string{to}, ReplyTo: br.SupportEmail,
		Subject: r.Subject, HTML: r.HTML, Text: r.Text}); err != nil {
		return SendError{err}
	}
	return nil
}
