package engine

import (
	"errors"
	"strings"
	"testing"
)

func TestManagePage(t *testing.T) {
	v := Venue{ID: "my venue"}
	cases := []struct {
		name string
		page *BookingPage
		own  string
		base string
		want string
	}{
		{"nothing", nil, "", "https://p.test", ""},
		{"page off", &BookingPage{}, "", "https://p.test", ""},
		{"page on", &BookingPage{On: true}, "", "https://p.test/", "https://p.test/book/my%20venue"},
		{"page on, no platform address", &BookingPage{On: true}, "", "", ""},
		{"own page wins", &BookingPage{On: true}, "https://venue.test/book", "https://p.test", "https://venue.test/book"},
		{"own page without booking page", nil, "https://venue.test/book", "", "https://venue.test/book"},
	}
	for _, c := range cases {
		v.BookingPage, v.Emails.ManageURL = c.page, c.own
		if got := v.ManagePage(c.base); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got, want := v.BookingPageOn(), c.page != nil && c.page.On; got != want {
			t.Errorf("%s: on %v", c.name, got)
		}
	}
}

func TestBookingPageValidate(t *testing.T) {
	for _, c := range []struct {
		page BookingPage
		code string
	}{
		{BookingPage{On: true, Imprint: strings.Repeat("ä", MaxImprint), Privacy: strings.Repeat("ö", MaxPrivacy)}, ""},
		{BookingPage{Imprint: strings.Repeat("a", MaxImprint+1)}, "booking_page_imprint"},
		{BookingPage{Privacy: strings.Repeat("a", MaxPrivacy+1)}, "booking_page_privacy"},
	} {
		err := c.page.validate()
		var ce *ConfigError
		switch {
		case c.code == "" && err != nil:
			t.Errorf("unexpected %v", err)
		case c.code != "" && (!errors.As(err, &ce) || ce.Code != c.code):
			t.Errorf("got %v, want %s", err, c.code)
		}
	}
}
