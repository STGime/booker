package engine

import (
	"net/mail"
	"net/url"
	"strings"
	"unicode/utf8"
)

// EmailKinds are the emails the venue sends. Guest emails go to the
// booking's address, staff_* emails to EmailSettings.StaffTo.
var EmailKinds = []string{
	"confirmation", "request_received", "request_accepted", "request_declined",
	"changed", "cancelled", "reminder",
	"staff_new", "staff_changed", "staff_cancelled",
}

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
	// Templates by kind (see EmailKinds).
	Templates map[string]EmailTemplate `json:"templates,omitempty"`
}

// EmailTemplate overrides one email. Subject and Body per language; a
// missing language uses the default text.
type EmailTemplate struct {
	Off     bool `json:"off,omitempty"`
	Subject I18n `json:"subject,omitempty"`
	Body    I18n `json:"body,omitempty"`
}

// Limits for email settings.
const (
	MaxStaffEmails  = 5
	MaxEmailSubject = 200
	MaxEmailBody    = 20000
)

// Reminder returns the reminder lead time in hours.
func (e EmailSettings) Reminder() int {
	if e.ReminderHours <= 0 {
		return 24
	}
	return e.ReminderHours
}

// ValidEmail: one plain address (no display name, no line breaks).
func ValidEmail(s string) bool {
	if s == "" || len(s) > 254 || strings.ContainsAny(s, "\r\n<>,;\" ") {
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
