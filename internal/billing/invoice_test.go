package billing_test

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/store"
)

func TestInvoices(t *testing.T) {
	r := setup(t)
	paid := r.now.Add(-time.Minute)
	until := paid.AddDate(0, 1, 0)
	p := store.BillingPayment{ID: "tr_10", VenueID: r.venue, Purpose: "checkout", Tier: "basic", Amount: 2900, Currency: "EUR", Status: "paid",
		CreatedAt: paid, PaidAt: &paid, PeriodStart: &paid, PeriodEnd: &until, VenueName: "Schwarzlicht-Insel", PayerEmail: "owner@x.test"}
	inv, err := r.bill.Issue(ctx, p)
	if err != nil || inv.Number != 1 || billing.InvoiceNo(inv) != "TB-2026-000001" || inv.Amount != 2900 || inv.BuyerEmail != "owner@x.test" ||
		!inv.PeriodTo.Equal(until) || !strings.Contains(inv.Description, "Basic – Schwarzlicht-Insel") {
		t.Fatalf("first: %+v %v", inv, err)
	}
	// the same payment again: the same invoice
	if again, _ := r.bill.Issue(ctx, p); again.Number != 1 {
		t.Fatalf("again: %+v", again)
	}
	// many at once: numbers without gaps or doubles
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			q := p
			q.ID = "tr_p" + string(rune('a'+i))
			if _, err := r.bill.Issue(ctx, q); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	all, _ := r.svc.Store.VenueInvoices(ctx, r.venue)
	if len(all) != 9 {
		t.Fatalf("invoices: %d", len(all))
	}
	for i, x := range all {
		if x.Number != int64(9-i) {
			t.Fatalf("numbers: %+v", all)
		}
	}
	// the PDF: a PDF, with the number and the amount (text is compressed: check the shape)
	pdf, err := billing.RenderInvoice(inv)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("%%EOF")) || len(pdf) < 1000 {
		t.Fatalf("pdf: %d bytes %v", len(pdf), err)
	}
	// a chargeback marks it
	if err := r.bill.MarkInvoice(ctx, "tr_10", "charged_back"); err != nil {
		t.Fatal(err)
	}
	if x, _ := r.svc.Store.InvoiceByPayment(ctx, "tr_10"); x.Status != "charged_back" {
		t.Fatalf("mark: %+v", x)
	}
}

func TestInvoiceVAT(t *testing.T) {
	r := setup(t)
	paid := r.now.Add(-time.Minute)
	pay := func(id string, gross, net, vat, rate int, rc bool) store.BillingPayment {
		return store.BillingPayment{ID: id, VenueID: r.venue, Purpose: "recurring", Tier: "basic", Amount: gross, Net: net, VAT: vat, VATRate: rate,
			ReverseCharge: rc, Currency: "EUR", Status: "paid", CreatedAt: paid, PaidAt: &paid, VenueName: "Schwarzlicht-Insel", PayerEmail: "o@x.test"}
	}
	// VAT off: no VAT, §19 note, no VAT numbers
	inv, _ := r.bill.Issue(ctx, pay("tr_1", 2900, 2900, 0, 0, false))
	if inv.Net != 2900 || inv.VAT != 0 || inv.TaxNote != billing.SellerVATNote || inv.SellerVATID != "" {
		t.Fatalf("off: %+v", inv)
	}
	r.bill.Tax = billing.TaxConfig{Enabled: true, SellerVATID: "EE102345678", RateBP: 2400}
	inv, _ = r.bill.Issue(ctx, pay("tr_2", 3596, 2900, 696, 2400, false))
	if inv.Amount != 3596 || inv.Net != 2900 || inv.VAT != 696 || inv.VATRate != 2400 || inv.TaxNote != "" || inv.SellerVATID != "EE102345678" {
		t.Fatalf("Estonian VAT: %+v", inv)
	}
	r.bill.SetDetails(ctx, r.venue, billing.Details{Country: "DE", VATID: "DE123456789"})
	inv, _ = r.bill.Issue(ctx, pay("tr_3", 2900, 2900, 0, 0, true))
	if !inv.ReverseCharge || inv.TaxNote != billing.NoteReverseCharge || inv.BuyerVATID != "DE123456789" || inv.SellerVATID != "EE102345678" {
		t.Fatalf("reverse charge: %+v", inv)
	}
	r.bill.SetDetails(ctx, r.venue, billing.Details{Country: "CH"})
	inv, _ = r.bill.Issue(ctx, pay("tr_4", 2900, 2900, 0, 0, false))
	if inv.TaxNote != billing.NoteOutsideEU || inv.VAT != 0 {
		t.Fatalf("outside the EU: %+v", inv)
	}
	for _, x := range []store.Invoice{inv} {
		if pdf, err := billing.RenderInvoice(x); err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
			t.Fatal(err)
		}
	}
	if billing.FormatRate(2400) != "24%" || billing.FormatRate(2050) != "20.5%" || billing.FormatRate(925) != "9.25%" {
		t.Fatal(billing.FormatRate(2050), billing.FormatRate(925))
	}
}
