package notify_test

import (
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// The bank details email: amount, account, reference and due date, in
// text and HTML, in both languages.
func TestTransferEmails(t *testing.T) {
	v := fixture.Schwarzlicht()
	v.Transfer = &engine.BankTransfer{Holder: "Schwarzlicht-Insel GmbH", IBAN: "DE89370400440532013000", BIC: "COBADEFFXXX", PayWithinDays: 7}
	loc, _ := time.LoadLocation("Europe/Berlin")
	due := time.Date(2026, 12, 11, 23, 59, 59, 0, loc)
	b := store.Booking{ID: "abcdef1234567890", VenueID: v.ID, OfferID: "kids-party", Status: store.PendingPayment, Name: "Anna", Guests: 9,
		Deposit: 5000, Start: time.Date(2026, 12, 19, 16, 0, 0, 0, loc), End: time.Date(2026, 12, 19, 18, 0, 0, 0, loc),
		CreatedAt: time.Date(2026, 12, 4, 10, 0, 0, 0, loc), PayMethod: store.PayTransfer, TransferDue: &due, ManageToken: "x"}
	for lang, want := range map[string][]string{
		"de": {"Kontoinhaber", "Schwarzlicht-Insel GmbH", "DE89 3704 0044 0532 0130 00", "COBADEFFXXX", "ABCDEF12", "11.12.2026", "50,00"},
		"en": {"Account holder", "DE89 3704 0044 0532 0130 00", "ABCDEF12", "11/12/2026", "50.00"},
		"fr": {"Titulaire du compte", "DE89 3704 0044 0532 0130 00", "ABCDEF12", "11/12/2026", "50,00\u00a0€"},
	} {
		for _, kind := range []string{"transfer_details", "transfer_reminder"} {
			r := notify.Render(v, loc, b, kind, lang, false)
			for _, w := range want {
				if !strings.Contains(r.Text, w) || !strings.Contains(r.HTML, w) {
					t.Errorf("%s %s: %q missing", lang, kind, w)
				}
			}
			if strings.Contains(r.Text+r.HTML+r.Subject, "{") {
				t.Errorf("%s %s: placeholder left: %s", lang, kind, r.Text)
			}
		}
		c := b
		c.Status = store.Cancelled
		r := notify.Render(v, loc, c, "transfer_cancelled", lang, false)
		if strings.Contains(r.Text, "{") || !strings.Contains(r.Text, map[string]string{"de": "11.12.2026", "en": "11/12/2026", "fr": "11/12/2026"}[lang]) {
			t.Errorf("%s cancelled: %s", lang, r.Text)
		}
	}
	// the guest's email when choosing a transfer, and the team's
	if got := notify.Kinds(notify.TransferChosen, b, engine.Online, store.PendingPayment, true); strings.Join(got, ",") != "transfer_details,staff_new" {
		t.Fatalf("kinds: %v", got)
	}
}

// cancelling a booking reserved for a transfer is a real cancellation
// (the guest was told it is reserved); an unpaid online hold is not
func TestTransferCancelKinds(t *testing.T) {
	b := store.Booking{Status: store.Cancelled, PayMethod: store.PayTransfer}
	if got := notify.Kinds(notify.Cancelled, b, engine.Staff, store.PendingPayment, true); strings.Join(got, ",") != "cancelled" {
		t.Fatalf("staff cancel: %v", got)
	}
	if got := notify.Kinds(notify.Cancelled, b, engine.Online, store.PendingPayment, true); strings.Join(got, ",") != "cancelled,staff_cancelled" {
		t.Fatalf("guest cancel: %v", got)
	}
	b.PayMethod = ""
	if got := notify.Kinds(notify.Cancelled, b, engine.Online, store.PendingPayment, true); len(got) != 0 {
		t.Fatalf("hold: %v", got)
	}
}
