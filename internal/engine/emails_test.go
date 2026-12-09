package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
)

func TestValidateEmailSettings(t *testing.T) {
	long := strings.Repeat("x", 20001)
	cases := []struct {
		name string
		e    engine.EmailSettings
		code string
	}{
		{"defaults", engine.EmailSettings{}, ""},
		{"full", engine.EmailSettings{ReplyTo: "info@venue.de", StaffTo: []string{"a@venue.de", "b@venue.de"},
			ManageURL: "https://venue.de/booking", ReminderHours: 48,
			Templates: map[string]engine.EmailTemplate{
				"confirmation": {Subject: engine.I18n{"de": "Danke {name}"}, Body: engine.I18n{"de": "Hallo {name}\n\n{details}"}},
				"reminder":     {Off: true},
			}}, ""},
		{"reply-to", engine.EmailSettings{ReplyTo: "not an email"}, "email_address"},
		{"header injection", engine.EmailSettings{ReplyTo: "a@b.de\r\nBcc: x@y.z"}, "email_address"},
		{"staff address", engine.EmailSettings{StaffTo: []string{"ok@venue.de", "nope"}}, "email_address"},
		{"too many staff", engine.EmailSettings{StaffTo: []string{"a@v.de", "b@v.de", "c@v.de", "d@v.de", "e@v.de", "f@v.de"}}, "email_address"},
		{"manage url scheme", engine.EmailSettings{ManageURL: "javascript:alert(1)"}, "manage_url"},
		{"manage url http", engine.EmailSettings{ManageURL: "http://venue.de"}, "manage_url"},
		{"reminder hours", engine.EmailSettings{ReminderHours: 200}, "reminder_hours"},
		{"thank-you hours", engine.EmailSettings{ThankYouHours: 100}, "thank_you_hours"},
		{"summary hour", engine.EmailSettings{SummaryHour: 24}, "summary_hour"},
		{"review url", engine.EmailSettings{ReviewURL: "http://g.co/r"}, "review_url"},
		{"review ok", engine.EmailSettings{ReviewURL: "https://g.page/r/abc/review", ThankYouHours: 3, SummaryHour: 8}, ""},
		{"unknown kind", engine.EmailSettings{Templates: map[string]engine.EmailTemplate{"spam": {}}}, "email_kind"},
		{"unknown lang", engine.EmailSettings{Templates: map[string]engine.EmailTemplate{"confirmation": {Subject: engine.I18n{"fr": "x"}}}}, "email_template"},
		{"subject newline", engine.EmailSettings{Templates: map[string]engine.EmailTemplate{"confirmation": {Subject: engine.I18n{"en": "a\nb"}}}}, "email_template"},
		{"look", engine.EmailSettings{Look: engine.EmailLook{Header: "logo", Image: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png", ImageW: 400, ImageH: 200,
			HeaderBg: "#111111", HeaderFg: "#ffd23f", Accent: "#e4002b", Background: "#f0f0f0"}}, ""},
		{"look banner", engine.EmailSettings{Look: engine.EmailLook{Header: "banner", Image: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.jpg", ImageW: 1120, ImageH: 300}}, ""},
		{"look header kind", engine.EmailSettings{Look: engine.EmailLook{Header: "video"}}, "email_look"},
		{"look colour", engine.EmailSettings{Look: engine.EmailLook{HeaderBg: "red;background:url(x)"}}, "email_look"},
		{"look image name", engine.EmailSettings{Look: engine.EmailLook{Header: "logo", Image: "../x.png", ImageW: 1, ImageH: 1}}, "email_look"},
		{"look image needed", engine.EmailSettings{Look: engine.EmailLook{Header: "banner"}}, "email_look"},
		{"look image size", engine.EmailSettings{Look: engine.EmailLook{Header: "logo", Image: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.png"}}, "email_look"},
		{"body too long", engine.EmailSettings{Templates: map[string]engine.EmailTemplate{"confirmation": {Body: engine.I18n{"en": long}}}}, "email_template"},
	}
	for _, c := range cases {
		v := fixture.Schwarzlicht()
		v.Emails = c.e
		err := v.Validate()
		var ce *engine.ConfigError
		switch {
		case c.code == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.code != "" && (!errors.As(err, &ce) || ce.Code != c.code):
			t.Errorf("%s: want %s, got %v", c.name, c.code, err)
		}
	}
}

func TestEmailKinds(t *testing.T) {
	for _, k := range []string{"confirmation", "request_received", "request_accepted", "request_declined",
		"changed", "cancelled", "reminder", "staff_new", "staff_changed", "staff_cancelled"} {
		if !engine.IsEmailKind(k) {
			t.Errorf("missing kind %s", k)
		}
	}
	off := engine.EmailSettings{Templates: map[string]engine.EmailTemplate{"thank_you": {On: true}, "reminder": {Off: true}}}
	if (engine.EmailSettings{}).Enabled("thank_you") || !off.Enabled("thank_you") || off.Enabled("reminder") || !off.Enabled("confirmation") {
		t.Error("enabled")
	}
	if (engine.EmailSettings{}).Reminder() != 24 || (engine.EmailSettings{ReminderHours: 3}).Reminder() != 3 {
		t.Error("reminder default")
	}
}

func TestVenueContact(t *testing.T) {
	ok := engine.Contact{Street: "Hauptstr. 1", Zip: "12205", City: "Berlin", Phone: "+49 30 123", Email: "info@venue.de", Website: "https://venue.de"}
	if ok.Address() != "Hauptstr. 1, 12205 Berlin" {
		t.Errorf("address %q", ok.Address())
	}
	for name, c := range map[string]struct {
		c    engine.Contact
		code string
	}{
		"ok":      {ok, ""},
		"email":   {engine.Contact{Email: "nope"}, "email_address"},
		"website": {engine.Contact{Website: "javascript:alert(1)"}, "website"},
		"newline": {engine.Contact{Street: "a\nb"}, "contact"},
	} {
		v := fixture.Schwarzlicht()
		v.Contact = c.c
		err := v.Validate()
		var ce *engine.ConfigError
		if (c.code == "" && err != nil) || (c.code != "" && (!errors.As(err, &ce) || ce.Code != c.code)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
