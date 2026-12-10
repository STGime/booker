package engine

import (
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// EmailKinds are the emails the venue sends. Guest emails go to the
// booking's address, staff_* emails to EmailSettings.StaffTo.
var EmailKinds = []string{
	"confirmation", "request_received", "request_accepted", "request_declined",
	"changed", "cancelled", "reminder", "thank_you", "newsletter_confirm",
	"series_confirmation", "series_changed", "series_cancelled",
	"transfer_details", "transfer_reminder", "transfer_cancelled", "manage_link",
	"staff_new", "staff_changed", "staff_cancelled", "staff_daily",
}

// EmailsOffByDefault: kinds a venue switches on itself (EmailTemplate.On).
var EmailsOffByDefault = map[string]bool{"thank_you": true, "staff_daily": true}

// EmailLangs: languages email templates can be written in.
var EmailLangs = []string{"en", "de"}

// IsEmailKind reports whether k is one of EmailKinds.
func IsEmailKind(k string) bool {
	for _, x := range EmailKinds {
		if x == k {
			return true
		}
	}
	return false
}

// EmailSettings: how the venue's emails go out. Everything is optional;
// empty template texts use the built-in defaults.
type EmailSettings struct {
	// ReplyTo: the venue's address guests' replies go to.
	ReplyTo string `json:"replyTo,omitempty"`
	// StaffTo: addresses that get the staff emails (new, changed and
	// cancelled online bookings); none = no staff emails.
	StaffTo []string `json:"staffTo,omitempty"`
	// ManageURL: the page with the booking widget; emails link to it so
	// guests can change or cancel (the link carries the booking's secret
	// in the URL fragment). Empty: no manage link.
	ManageURL string `json:"manageUrl,omitempty"`
	// ReminderHours before the start (0 = 24).
	ReminderHours int `json:"reminderHours,omitempty"`
	// ThankYouHours after the end (0 = 2).
	ThankYouHours int `json:"thankYouHours,omitempty"`
	// ReviewURL: where guests can leave a review (https), for the
	// thank-you email's {review} button.
	ReviewURL string `json:"reviewUrl,omitempty"`
	// SummaryHour: venue-local hour of the team's daily summary (0 = 7).
	SummaryHour int `json:"summaryHour,omitempty"`
	// Templates by kind (see EmailKinds).
	Templates map[string]EmailTemplate `json:"templates,omitempty"`
	// Look: colours, header and image of the venue's emails.
	Look EmailLook `json:"look,omitempty"`
}

// EmailLook is how the venue's emails look. Empty colours use the widget's
// colours (Theme), then the defaults.
type EmailLook struct {
	// Header: "name" (default: the venue's name on the header colour),
	// "logo" (the image above the name) or "banner" (the image across
	// the top, no name).
	Header string `json:"header,omitempty"`
	// Image: the uploaded image's file name (content hash and type, see
	// EmailImageName); ImageW and ImageH its size in pixels.
	Image  string `json:"image,omitempty"`
	ImageW int    `json:"imageW,omitempty"`
	ImageH int    `json:"imageH,omitempty"`
	// HeaderBg, HeaderFg: the header's background and text; Accent:
	// buttons and links; Background: around the email. "#rrggbb".
	HeaderBg   string `json:"headerBg,omitempty"`
	HeaderFg   string `json:"headerFg,omitempty"`
	Accent     string `json:"accent,omitempty"`
	Background string `json:"background,omitempty"`
}

// MaxEmailImageSide: the largest width or height of an email image.
const MaxEmailImageSide = 4000

var emailImageRe = regexp.MustCompile(`^[0-9a-f]{64}\.(png|jpg|gif)$`)

// EmailImageName reports whether name is an uploaded email image's name.
func EmailImageName(name string) bool { return emailImageRe.MatchString(name) }

// Validate checks a look on its own (e.g. an unsaved one to preview).
func (l EmailLook) Validate() error { return l.validate() }

func (l EmailLook) validate() error {
	switch l.Header {
	case "", "name", "logo", "banner":
	default:
		return cfgErr("email_look", A{"field": "header"})
	}
	for _, c := range []string{l.HeaderBg, l.HeaderFg, l.Accent, l.Background} {
		if c != "" && !hexColor(c) {
			return cfgErr("email_look", A{"field": "colour"})
		}
	}
	if l.Image != "" || l.Header == "logo" || l.Header == "banner" {
		if !EmailImageName(l.Image) || l.ImageW < 1 || l.ImageH < 1 || l.ImageW > MaxEmailImageSide || l.ImageH > MaxEmailImageSide {
			return cfgErr("email_look", A{"field": "image"})
		}
	}
	return nil
}

// EmailTemplate overrides one email. Subject and Body per language; a
// missing language uses the default text.
type EmailTemplate struct {
	// Off switches an email off; On switches on one of EmailsOffByDefault.
	Off     bool `json:"off,omitempty"`
	On      bool `json:"on,omitempty"`
	Subject I18n `json:"subject,omitempty"`
	Body    I18n `json:"body,omitempty"`
}

// Limits for email settings.
const (
	MaxStaffEmails  = 5
	MaxEmailSubject = 200
	MaxEmailBody    = 20000
)

// Enabled reports whether the venue sends this kind of email.
func (e EmailSettings) Enabled(kind string) bool {
	t := e.Templates[kind]
	if EmailsOffByDefault[kind] {
		return t.On && !t.Off
	}
	return !t.Off
}

// ThankYou returns the delay of the thank-you email after the end.
func (e EmailSettings) ThankYou() int {
	if e.ThankYouHours <= 0 {
		return 2
	}
	return e.ThankYouHours
}

// Summary returns the venue-local hour of the daily summary.
func (e EmailSettings) Summary() int {
	if e.SummaryHour <= 0 {
		return 7
	}
	return e.SummaryHour
}

// Reminder returns the reminder lead time in hours.
func (e EmailSettings) Reminder() int {
	if e.ReminderHours <= 0 {
		return 24
	}
	return e.ReminderHours
}

// ValidEmail: one plain address (no display name, no line breaks).
func ValidEmail(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, "\r\n<>,;\" ?%") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && strings.Contains(s[strings.LastIndex(s, "@")+1:], ".")
}

func (e EmailSettings) validate() error {
	if e.ReplyTo != "" && !ValidEmail(e.ReplyTo) {
		return cfgErr("email_address", A{"address": e.ReplyTo})
	}
	if len(e.StaffTo) > MaxStaffEmails {
		return cfgErr("email_address", A{"address": e.StaffTo[MaxStaffEmails]})
	}
	for _, a := range e.StaffTo {
		if !ValidEmail(a) {
			return cfgErr("email_address", A{"address": a})
		}
	}
	if e.ManageURL != "" {
		u, err := url.Parse(e.ManageURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(e.ManageURL) > 500 {
			return cfgErr("manage_url", A{"url": e.ManageURL})
		}
	}
	if e.ReminderHours < 0 || e.ReminderHours > 168 {
		return cfgErr("reminder_hours", A{"hours": e.ReminderHours})
	}
	if e.ThankYouHours < 0 || e.ThankYouHours > 72 {
		return cfgErr("thank_you_hours", A{"hours": e.ThankYouHours})
	}
	if e.SummaryHour < 0 || e.SummaryHour > 23 {
		return cfgErr("summary_hour", A{"hour": e.SummaryHour})
	}
	if e.ReviewURL != "" {
		u, err := url.Parse(e.ReviewURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(e.ReviewURL) > 500 {
			return cfgErr("review_url", A{"url": e.ReviewURL})
		}
	}
	if err := e.Look.validate(); err != nil {
		return err
	}
	for k, t := range e.Templates {
		if !IsEmailKind(k) {
			return cfgErr("email_kind", A{"kind": k})
		}
		for _, part := range []struct {
			texts I18n
			max   int
			line  bool
		}{{t.Subject, MaxEmailSubject, true}, {t.Body, MaxEmailBody, false}} {
			for lang, s := range part.texts {
				ok := lang == "en" || lang == "de"
				if !ok || utf8.RuneCountInString(s) > part.max || !utf8.ValidString(s) || (part.line && strings.ContainsAny(s, "\r\n")) {
					return cfgErr("email_template", A{"kind": k, "lang": lang})
				}
			}
		}
	}
	return nil
}
