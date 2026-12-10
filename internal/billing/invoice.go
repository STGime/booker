package billing

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
	"github.com/go-pdf/fpdf"
)

// Invoices: one per paid payment, in this product's own gap-free series
// (<PREFIX>-<year>-<number>, e.g. TB-2026-000001). The EU's invoicing rules
// allow several series; the prefix keeps numbers unique across the
// company's products. The seller is the company (Eurobase OÜ), the product
// name is on top. Not VAT registered: no VAT on the invoice.

// The seller: the company behind the product (as on Eurobase's invoices).
const (
	SellerName     = "Eurobase OÜ"
	SellerAddress  = "Ahtri 12, Tallinn 15551"
	SellerCountry  = "Estonia"
	SellerRegistry = "17557586"
	SellerEmail    = "contact@eurobase.app"
	SellerVATNote  = "Not VAT-registered under Estonian VAT Act §19 (below the €40,000 taxable-turnover threshold)."
	// AccountingCopy: every invoice email also goes here.
	AccountingCopy = "billing@eurobase.app"
)

// InvoicePrefix: the series of this product (from its API key prefix, e.g. TB).
func InvoicePrefix() string { return strings.ToUpper(brand.Get().APIKeyPrefix) }

// InvoiceNo is how an invoice's number is printed.
func InvoiceNo(inv store.Invoice) string {
	return fmt.Sprintf("%s-%d-%06d", InvoicePrefix(), inv.IssuedAt.Year(), inv.Number)
}

// Issue makes the invoice of a paid payment (once: a second call answers
// the same invoice). The number is the next free one in the register.
func (s *Service) Issue(ctx context.Context, p store.BillingPayment) (store.Invoice, error) {
	if inv, err := s.Svc.Store.InvoiceByPayment(ctx, p.ID); err == nil {
		return inv, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return inv, err
	}
	// one issuer per payment, across instances
	// (a claim per attempt window: a crashed issuer's claim doesn't block
	// the retry from housekeeping 15 minutes later)
	window := s.Svc.Now().UTC().Truncate(10 * time.Minute).Format("200601021504")
	if ok, err := s.Svc.Store.ClaimOnce(ctx, "invoice:"+p.ID+":"+window, s.Svc.Now().Add(20*time.Minute)); err != nil {
		return store.Invoice{}, err
	} else if !ok {
		return store.Invoice{}, fmt.Errorf("billing: invoice of %s is being issued", p.ID)
	}
	now := s.Svc.Now().UTC()
	inv := store.Invoice{PaymentID: p.ID, VenueID: p.VenueID, BuyerName: p.VenueName, BuyerEmail: p.PayerEmail,
		Description: fmt.Sprintf("%s %s – %s", brand.Get().Name, strings.ToUpper(p.Tier[:1])+p.Tier[1:], p.VenueName),
		Amount:      p.Amount, Currency: p.Currency, IssuedAt: now, PaidAt: now, Status: "paid"}
	if p.PaidAt != nil {
		inv.PaidAt = p.PaidAt.UTC()
	}
	inv.PeriodFrom, inv.PeriodTo = inv.PaidAt, inv.PaidAt.AddDate(0, 1, 0)
	if p.PeriodStart != nil && p.PeriodEnd != nil {
		inv.PeriodFrom, inv.PeriodTo = p.PeriodStart.UTC(), p.PeriodEnd.UTC()
	}
	if e, err := s.Svc.Engine(ctx, p.VenueID); err == nil {
		c := e.Venue().Contact
		inv.BuyerStreet = c.Street
		inv.BuyerCity = strings.TrimSpace(c.Zip + " " + c.City)
		inv.BuyerCountry = c.Country
		if inv.BuyerName == "" {
			inv.BuyerName = e.Venue().Name
		}
	}
	for try := 0; try < 20; try++ {
		last, err := s.Svc.Store.LastInvoiceNumber(ctx)
		if err != nil {
			return inv, err
		}
		inv.Number = last + 1
		inv.ID = store.InvoiceID(inv.Number)
		err = s.Svc.Store.InsertInvoice(ctx, inv)
		if errors.Is(err, store.ErrConflict) { // taken meanwhile: the next one
			continue
		}
		return inv, err
	}
	return inv, fmt.Errorf("billing: no free invoice number for %s", p.ID)
}

// MarkInvoice sets the status of a payment's invoice (charged_back).
func (s *Service) MarkInvoice(ctx context.Context, paymentID, status string) error {
	inv, err := s.Svc.Store.InvoiceByPayment(ctx, paymentID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	inv.Status = status
	return s.Svc.Store.UpdateInvoice(ctx, inv)
}

// FormatMoney: €29.00 (locale-neutral, as on Eurobase's invoices).
func FormatMoney(cents int, currency string) string {
	prefix := currency + " "
	if currency == "EUR" || currency == "" {
		prefix = "€"
	}
	if cents < 0 {
		cents, prefix = -cents, "-"+prefix
	}
	return fmt.Sprintf("%s%d.%02d", prefix, cents/100, cents%100)
}

func hexColor(h string) (int, int, int) {
	var r, g, b int
	if _, err := fmt.Sscanf(strings.TrimPrefix(h, "#"), "%02x%02x%02x", &r, &g, &b); err != nil {
		return 91, 61, 245
	}
	return r, g, b
}

// RenderInvoice: the invoice as a PDF (A4, one page), laid out like
// Eurobase's, with this product on top.
func RenderInvoice(inv store.Invoice) ([]byte, error) {
	br := brand.Get()
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(20, 20, 20)
	pdf.SetTitle(InvoiceNo(inv), true)
	pdf.SetAuthor(SellerName, true)
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("") // UTF-8 → cp1252 (€, §, Ü, –)

	// header: the product, from the company
	pdf.SetFont("Helvetica", "B", 20)
	pdf.SetTextColor(hexColor(br.Colors["primary"]))
	pdf.Cell(0, 12, tr(br.Name))
	pdf.Ln(9)
	pdf.SetFont("Helvetica", "", 10)
	pdf.SetTextColor(107, 114, 128)
	pdf.Cell(0, 5, tr("from "+SellerName))
	pdf.Ln(6)
	pdf.Cell(0, 5, tr("Invoice"))
	pdf.Ln(13)

	label := func(x float64, s string) {
		pdf.SetX(x)
		pdf.SetFont("Helvetica", "B", 11)
		pdf.Cell(80, 6, tr(s))
		pdf.Ln(5)
	}
	line := func(x float64, s string) {
		if s == "" {
			return
		}
		pdf.SetX(x)
		pdf.SetFont("Helvetica", "", 10)
		pdf.Cell(80, 5, tr(s))
		pdf.Ln(5)
	}
	y := pdf.GetY()
	pdf.SetTextColor(17, 24, 39)
	label(20, "Invoice number")
	line(20, InvoiceNo(inv))
	pdf.Ln(3)
	label(20, "Issued")
	line(20, inv.IssuedAt.Format("2 January 2006"))
	pdf.Ln(3)
	label(20, "Paid")
	line(20, inv.PaidAt.Format("2 January 2006"))
	if inv.Status == "charged_back" {
		pdf.Ln(3)
		label(20, "Status")
		line(20, "Charged back")
	}

	pdf.SetY(y)
	label(110, "Seller")
	for _, s := range []string{SellerName, SellerAddress, SellerCountry, "Registry code: " + SellerRegistry, SellerEmail} {
		line(110, s)
	}
	pdf.Ln(10)

	label(20, "Buyer")
	for _, s := range []string{inv.BuyerName, inv.BuyerStreet, inv.BuyerCity, inv.BuyerCountry, inv.BuyerEmail} {
		line(20, s)
	}
	pdf.Ln(10)

	pdf.SetFont("Helvetica", "B", 10)
	pdf.SetFillColor(243, 244, 246)
	pdf.CellFormat(100, 8, tr("Description"), "1", 0, "L", true, 0, "")
	pdf.CellFormat(45, 8, tr("Period"), "1", 0, "L", true, 0, "")
	pdf.CellFormat(25, 8, tr("Amount"), "1", 0, "R", true, 0, "")
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "", 10)
	desc := inv.Description
	if pdf.GetStringWidth(tr(desc)) > 96 {
		for pdf.GetStringWidth(tr(desc+"…")) > 96 && len(desc) > 0 {
			_, n := lastRune(desc)
			desc = desc[:len(desc)-n]
		}
		desc += "…"
	}
	pdf.CellFormat(100, 8, tr(desc), "1", 0, "L", false, 0, "")
	period := inv.PeriodFrom.Format("2 Jan") + "–" + inv.PeriodTo.Format("2 Jan 2006")
	pdf.CellFormat(45, 8, tr(period), "1", 0, "L", false, 0, "")
	pdf.CellFormat(25, 8, tr(FormatMoney(inv.Amount, inv.Currency)), "1", 0, "R", false, 0, "")
	pdf.Ln(-1)
	pdf.SetFont("Helvetica", "B", 11)
	pdf.CellFormat(145, 10, tr("Total"), "1", 0, "R", false, 0, "")
	pdf.CellFormat(25, 10, tr(FormatMoney(inv.Amount, inv.Currency)), "1", 0, "R", false, 0, "")
	pdf.Ln(15)

	pdf.SetFont("Helvetica", "I", 9)
	pdf.SetTextColor(107, 114, 128)
	pdf.MultiCell(0, 5, tr(SellerVATNote), "", "L", false)

	pdf.SetY(-30)
	pdf.SetFont("Helvetica", "", 8)
	pdf.SetTextColor(156, 163, 175)
	pdf.CellFormat(0, 4, tr(SellerName+" · "+SellerAddress+", "+SellerCountry+" · Registry code "+SellerRegistry), "", 1, "C", false, 0, "")
	pdf.CellFormat(0, 4, tr(br.Domain+" · "+SellerEmail), "", 1, "C", false, 0, "")

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("billing: render invoice: %w", err)
	}
	return buf.Bytes(), nil
}

func lastRune(s string) (rune, int) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i]&0xC0 != 0x80 {
			return rune(s[i]), len(s) - i
		}
	}
	return 0, 1
}
