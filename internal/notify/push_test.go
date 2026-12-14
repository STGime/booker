package notify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// UC: the team's devices hear about new, changed and cancelled online
// bookings, not about what staff did themselves.
func TestPushKind(t *testing.T) {
	b := store.Booking{Status: store.Confirmed}
	cases := []struct {
		ev     notify.Event
		by     engine.Channel
		before store.Status
		want   string
	}{
		{notify.Booked, engine.Online, "", "new"},
		{notify.Changed, engine.Online, store.Confirmed, "changed"},
		{notify.Cancelled, engine.Online, store.Confirmed, "cancelled"},
		{notify.Booked, engine.Staff, "", ""},
		{notify.Changed, engine.Staff, store.Confirmed, ""},
	}
	for _, c := range cases {
		bb := b
		if c.ev == notify.Cancelled {
			bb.Status = store.Cancelled
		}
		if got := notify.PushKind(notify.Kinds(c.ev, bb, c.by, c.before, true), bb); got != c.want {
			t.Errorf("%v by %v: %q, want %q", c.ev, c.by, got, c.want)
		}
	}
	berlin, _ := time.LoadLocation("Europe/Berlin")
	for lang, want := range map[string]string{"en": "Changed by the guest", "de": "Vom Gast geändert", "fr": "Modifiée par le client"} {
		title, _ := notify.PushText(engine.Venue{Name: "X", DefaultLang: "en"}, berlin, store.Booking{Start: time.Date(2026, 12, 19, 16, 0, 0, 0, berlin), End: time.Date(2026, 12, 19, 17, 0, 0, 0, berlin), Guests: 4}, "changed", lang)
		if !strings.HasPrefix(title, want) {
			t.Errorf("%s: %q", lang, title)
		}
	}
}
