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
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/goregular"
)

// Invoices: one per paid payment, in this product's own gap-free series
// (<PREFIX>-<year>-<number>, e.g. TB-2026-000001). The EU's invoicing rules
// allow several series; the prefix keeps numbers unique across the
// company's products. The seller is the company (Eurobase OÜ), the product
// name is on top. VAT: see invoiceTax (off until the company is VAT
// registered).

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

// tallinn: the seller's time zone (invoice dates and the number's year).
func tallinn() *time.Location {
	if l, err := time.LoadLocation("Europe/Tallinn"); err == nil {
		return l
	}
	return time.FixedZone("EET", 2*3600)
}

// InvoiceNo is how an invoice's number is printed: the series' running
// number (it doesn't restart each year) after the year it was issued in.
func InvoiceNo(inv store.Invoice) string {
	return fmt.Sprintf("%s-%d-%06d", InvoicePrefix(), inv.IssuedAt.In(tallinn()).Year(), inv.Number)
}

func sellerLines() string {
	return strings.Join([]string{SellerName, SellerAddress, SellerCountry, "Registry code: " + SellerRegistry, SellerEmail}, "\n")
}

// title: "basic" → "Basic".
func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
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
		Description: fmt.Sprintf("%s %s – %s", brand.Get().Name, title(p.Tier), p.VenueName),
		Amount:      p.Amount, Currency: p.Currency, IssuedAt: now, PaidAt: now, Status: "paid",
		Product: brand.Get().Name, Seller: sellerLines(), TaxNote: SellerVATNote}
	if p.PaidAt != nil {
		inv.PaidAt = p.PaidAt.UTC()
	}
	s.invoiceTax(ctx, &inv, p)
	inv.PeriodFrom, inv.PeriodTo = inv.PaidAt, inv.PaidAt.AddDate(0, 1, 0)
	if p.PeriodStart != nil && p.PeriodEnd != nil {
		inv.PeriodFrom, inv.PeriodTo = p.PeriodStart.UTC(), p.PeriodEnd.UTC()
	}
	// who it's made out to: the billing details, else the venue's address
	if plan, err := s.Svc.Plan(ctx, p.VenueID); err == nil && DetailsOf(plan).Complete() {
		d := DetailsOf(plan)
		inv.BuyerName = d.Name
		if d.Company != "" {
			inv.BuyerName = d.Company
			if d.Name != "" {
				inv.BuyerContact = d.Name
			}
		}
		inv.BuyerStreet, inv.BuyerCity, inv.BuyerCountry = d.Street, strings.TrimSpace(d.Zip+" "+d.City), CountryName(d.Country)
	} else if e, err := s.Svc.Engine(ctx, p.VenueID); err == nil {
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

// invoiceTax: the VAT lines of a payment's invoice. VAT off: no VAT, the
// note says why (Estonian VAT Act §19). On: the split as charged, both VAT
// numbers, the note for reverse charge or a buyer outside the EU.
func (s *Service) invoiceTax(ctx context.Context, inv *store.Invoice, p store.BillingPayment) {
	inv.Net, inv.VAT, inv.VATRate, inv.ReverseCharge = p.Net, p.VAT, p.VATRate, p.ReverseCharge
	if inv.Net == 0 && inv.VAT == 0 { // recorded before the split was kept
		inv.Net = p.Amount
	}
	if p.TaxNote != "" || p.SellerVATID != "" { // as charged
		inv.BuyerVATID, inv.SellerVATID, inv.TaxNote = p.BuyerVATID, p.SellerVATID, p.TaxNote
		return
	}
	// recorded before the details were kept with the payment
	plan, _ := s.Svc.Plan(ctx, p.VenueID)
	inv.BuyerVATID = plan.VATID
	switch {
	case p.VATRate > 0 && p.VAT > 0:
		inv.TaxNote = ""
	case p.ReverseCharge:
		inv.TaxNote = NoteReverseCharge
	case !s.Tax.Enabled:
		inv.TaxNote = SellerVATNote
		return
	default:
		inv.TaxNote = s.Tax.For(inv.Net, plan.Country, plan.VATID).Note
		if inv.TaxNote == "" { // paid before VAT was switched on
			inv.TaxNote = SellerVATNote
			return
		}
	}
	inv.SellerVATID = s.Tax.SellerVATID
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

// FormatRate: a rate in basis points as a percentage (24%, 20.5%).
func FormatRate(bp int) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", bp/100, bp%100), "0"), ".") + "%"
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
// Eurobase's, with the product on top; as issued (seller and note from
// the invoice), dates in Tallinn time. Go fonts: any Latin script.
func RenderInvoice(inv store.Invoice) ([]byte, error) {
	br := brand.Get()
	loc := tallinn()
	product, seller, note := inv.Product, inv.Seller, inv.TaxNote
	if product == "" { // issued before the snapshot was kept
		product = br.Name
	}
	if seller == "" {
		seller = sellerLines()
	}
	vatRegistered := inv.SellerVATID != ""
	if note == "" && !vatRegistered {
		note = SellerVATNote
	}
	net := inv.Net
	if net == 0 && inv.VAT == 0 { // issued before the split was kept
		net = inv.Amount
	}
	sellerRows := strings.Split(seller, "\n")
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.AddUTF8FontFromBytes("Go", "I", goitalic.TTF)
	pdf.SetMargins(20, 20, 20)
	pdf.SetTitle(InvoiceNo(inv), true)
	pdf.SetAuthor(sellerRows[0], true)
	pdf.AddPage()

	// header: the product, from the company
	pdf.SetFont("Go", "B", 20)
	pdf.SetTextColor(hexColor(br.Colors["primary"]))
	pdf.Cell(0, 12, product)
	pdf.Ln(9)
	pdf.SetFont("Go", "", 10)
	pdf.SetTextColor(107, 114, 128)
	pdf.Cell(0, 5, "from "+sellerRows[0])
	pdf.Ln(6)
	pdf.Cell(0, 5, "Invoice")
	pdf.Ln(13)

	label := func(x float64, s string) {
		pdf.SetX(x)
		pdf.SetFont("Go", "B", 11)
		pdf.Cell(80, 6, s)
		pdf.Ln(5)
	}
	line := func(x float64, s string) {
		if s == "" {
			return
		}
		pdf.SetX(x)
		pdf.SetFont("Go", "", 10)
		pdf.Cell(85, 5, s)
		pdf.Ln(5)
	}
	y := pdf.GetY()
	pdf.SetTextColor(17, 24, 39)
	label(20, "Invoice number")
	line(20, InvoiceNo(inv))
	pdf.Ln(3)
	label(20, "Issued")
	line(20, inv.IssuedAt.In(loc).Format("2 January 2006"))
	pdf.Ln(3)
	label(20, "Paid")
	line(20, inv.PaidAt.In(loc).Format("2 January 2006"))

	pdf.SetY(y)
	label(110, "Seller")
	for _, s := range sellerRows {
		line(110, s)
	}
	if vatRegistered {
		line(110, "VAT no. "+inv.SellerVATID)
	}
	pdf.Ln(10)

	label(20, "Buyer")
	for _, s := range []string{inv.BuyerName, inv.BuyerContact, inv.BuyerStreet, inv.BuyerCity, inv.BuyerCountry, inv.BuyerEmail} {
		line(20, s)
	}
	if inv.BuyerVATID != "" {
		line(20, "VAT no. "+inv.BuyerVATID)
	}
	pdf.Ln(10)

	pdf.SetFont("Go", "B", 10)
	pdf.SetFillColor(243, 244, 246)
	pdf.CellFormat(100, 8, "Description", "1", 0, "L", true, 0, "")
	pdf.CellFormat(45, 8, "Period", "1", 0, "L", true, 0, "")
	pdf.CellFormat(25, 8, "Amount", "1", 0, "R", true, 0, "")
	pdf.Ln(-1)
	pdf.SetFont("Go", "", 10)
	desc := inv.Description
	for pdf.GetStringWidth(desc) > 96 && len(desc) > 0 {
		_, n := lastRune(strings.TrimSuffix(desc, "…"))
		desc = strings.TrimSuffix(desc, "…")
		desc = desc[:len(desc)-n] + "…"
	}
	pdf.CellFormat(100, 8, desc, "1", 0, "L", false, 0, "")
	period := inv.PeriodFrom.In(loc).Format("2 Jan") + "–" + inv.PeriodTo.In(loc).Format("2 Jan 2006")
	pdf.CellFormat(45, 8, period, "1", 0, "L", false, 0, "")
	pdf.CellFormat(25, 8, FormatMoney(net, inv.Currency), "1", 0, "R", false, 0, "")
	pdf.Ln(-1)
	if vatRegistered {
		pdf.CellFormat(145, 8, "Net", "1", 0, "R", false, 0, "")
		pdf.CellFormat(25, 8, FormatMoney(net, inv.Currency), "1", 0, "R", false, 0, "")
		pdf.Ln(-1)
		pdf.CellFormat(145, 8, "VAT "+FormatRate(inv.VATRate), "1", 0, "R", false, 0, "")
		pdf.CellFormat(25, 8, FormatMoney(inv.VAT, inv.Currency), "1", 0, "R", false, 0, "")
		pdf.Ln(-1)
	}
	pdf.SetFont("Go", "B", 11)
	pdf.CellFormat(145, 10, "Total", "1", 0, "R", false, 0, "")
	pdf.CellFormat(25, 10, FormatMoney(inv.Amount, inv.Currency), "1", 0, "R", false, 0, "")
	pdf.Ln(15)

	pdf.SetFont("Go", "I", 9)
	pdf.SetTextColor(107, 114, 128)
	pdf.MultiCell(0, 5, note, "", "L", false)

	pdf.SetY(-30)
	pdf.SetFont("Go", "", 8)
	pdf.SetTextColor(156, 163, 175)
	pdf.CellFormat(0, 4, strings.Join(sellerRows[:min(len(sellerRows), 4)], " · "), "", 1, "C", false, 0, "")
	pdf.CellFormat(0, 4, br.Domain, "", 1, "C", false, 0, "")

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
