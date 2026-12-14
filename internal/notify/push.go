package notify

import (
	"fmt"
	"strings"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

// Push notifications to the team (#29): a new online booking (or request,
// or a booking waiting for its transfer) and a guest's cancellation —
// when the team's emails staff_new and staff_cancelled go out.

// PushKind: "new", "request", "transfer" or "cancelled" for the staff
// email kinds an event sends; "" when the team isn't told.
func PushKind(kinds []string, b store.Booking) string {
	for _, k := range kinds {
		switch k {
		case "staff_new":
			switch {
			case b.Status == store.Requested:
				return "request"
			case b.PayMethod == store.PayTransfer && b.Status == store.PendingPayment:
				return "transfer"
			}
			return "new"
		case "staff_cancelled":
			return "cancelled"
		case "staff_changed":
			return "changed"
		}
	}
	return ""
}

// PushText: the notification's title and text in lang, e.g. "Neue
// Buchung" / "Sa., 12.12.2026 · 16:00–18:00 · Kindergeburtstag ·
// 9 Personen · Anna Gast".
func PushText(v engine.Venue, loc *time.Location, b store.Booking, kind, lang string) (string, string) {
	lang = Lang(lang, v.DefaultLang)
	w := newView(v, loc, b, "push", lang, Extras{})
	s, e := b.Start.In(loc), b.End.In(loc)
	parts := []string{w.date(s), w.clock(s) + "–" + w.clock(e), w.offer(), strings.ReplaceAll(w.l["guests_short"], "{n}", fmt.Sprint(b.Guests))}
	if b.Name != "" {
		parts = append(parts, b.Name)
	}
	title := w.l["push_"+kind]
	if v.Name != "" {
		title += " · " + v.Name
	}
	return title, strings.Join(parts, " · ")
}
