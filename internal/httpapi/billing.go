package httpapi

import (
	"context"
	"errors"
	"fmt"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/notify"
)

// BillingView is what a venue's admins see about its plan and payments.
type BillingView struct {
	Access     booking.Access `json:"access"`
	Plan       string         `json:"plan"` // trial | paid
	Tier       string         `json:"tier,omitempty"`
	TrialEnds  *time.Time     `json:"trialEnds,omitempty"`
	PaidUntil  *time.Time     `json:"paidUntil,omitempty"`
	CanceledAt *time.Time     `json:"canceledAt,omitempty"`
	// Subscribed: paid by Mollie subscription (else trial, or paid set by
	// the platform).
	Subscribed bool           `json:"subscribed"`
	Tiers      []billing.Tier `json:"tiers"`
	// Online: payments through Mollie are set up on this server.
	Online bool `json:"online"`
	// Payments: the venue's payments, newest first (the last 24).
	Payments []BillingPaymentView `json:"payments"`
	// VAT: charged (else the tiers' prices are what's charged); Prices:
	// each tier's monthly price for this venue, split (by Country and
	// VATID, the venue's billing details).
	VAT     bool                       `json:"vat"`
	Prices  map[string]billing.TaxLine `json:"prices"`
	Country string                     `json:"country"`
	VATID   string                     `json:"vatId"`
	// Details: who invoices are made out to; DetailsComplete: enough to
	// pay (asked before the first payment). Suggest: to fill the form
	// with (the venue's name and address) while nothing is saved.
	Details         billing.Details `json:"details"`
	DetailsComplete bool            `json:"detailsComplete"`
	Suggest         billing.Details `json:"suggest"`
}

// InvoiceView: an invoice as the venue sees it (the PDF from
// …/billing/invoices/{number}).
type InvoiceView struct {
	Number   int64     `json:"number"`
	No       string    `json:"no"` // as printed, e.g. TB-2026-000001
	Amount   int       `json:"amount"`
	Currency string    `json:"currency"`
	IssuedAt time.Time `json:"issuedAt"`
	Status   string    `json:"status"`
}

// BillingPaymentView: one payment as the venue sees it.
type BillingPaymentView struct {
	ID        string     `json:"id"`
	Purpose   string     `json:"purpose"`
	Tier      string     `json:"tier"`
	Amount    int        `json:"amount"`
	Currency  string     `json:"currency"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"createdAt"`
	PaidAt    *time.Time `json:"paidAt,omitempty"`
	// VAT in Amount (0: none).
	VAT int `json:"vat"`
	// Invoice of a paid payment.
	Invoice *InvoiceView `json:"invoice,omitempty"`
}

func (a *API) billingView(w http.ResponseWriter, r *http.Request) {
	venueID := r.PathValue("venue")
	p, err := a.svc.Plan(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	ps, err := a.svc.Store.VenueBillingPayments(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	out := BillingView{Access: booking.AccessOf(p, a.svc.Now()), Plan: p.Plan, Tier: p.Tier, TrialEnds: p.TrialEnds, PaidUntil: p.PaidUntil,
		CanceledAt: p.CanceledAt, Subscribed: p.MollieSubscription != "", Tiers: billing.Tiers, Online: a.cfg.Billing.Online(), Payments: []BillingPaymentView{},
		Prices: map[string]billing.TaxLine{}, Country: p.Country, VATID: p.VATID, Details: billing.DetailsOf(p), DetailsComplete: billing.DetailsOf(p).Complete()}
	if e, err := a.svc.Engine(r.Context(), venueID); err == nil {
		v := e.Venue()
		out.Suggest = billing.Details{Company: v.Name, Street: v.Contact.Street, Zip: v.Contact.Zip, City: v.Contact.City}
		if c := strings.ToUpper(strings.TrimSpace(v.Contact.Country)); billing.BillingCountries[c] {
			out.Suggest.Country = c
		}
	}
	var tax billing.TaxConfig
	if a.cfg.Billing != nil {
		tax = a.cfg.Billing.Tax
	}
	out.VAT = tax.Enabled
	for _, t := range billing.Tiers {
		out.Prices[t.ID] = tax.For(t.Amount, p.Country, p.VATID)
	}
	invs, err := a.svc.Store.VenueInvoices(r.Context(), venueID)
	if err != nil {
		fail(w, err)
		return
	}
	byPay := map[string]*InvoiceView{}
	for _, inv := range invs {
		byPay[inv.PaymentID] = &InvoiceView{Number: inv.Number, No: billing.InvoiceNo(inv), Amount: inv.Amount, Currency: inv.Currency, IssuedAt: inv.IssuedAt, Status: inv.Status}
	}
	for _, x := range ps {
		if len(out.Payments) == 24 {
			break
		}
		if x.Purpose == billing.PurposeMethod || x.Status == "open" && a.svc.Now().Sub(x.CreatedAt) > time.Hour {
			continue // setting up a method, abandoned checkouts
		}
		out.Payments = append(out.Payments, BillingPaymentView{ID: x.ID, Purpose: x.Purpose, Tier: x.Tier, Amount: x.Amount, Currency: x.Currency,
			Status: x.Status, CreatedAt: x.CreatedAt, PaidAt: x.PaidAt, VAT: x.VAT, Invoice: byPay[x.ID]})
	}
	writeJSON(w, 200, out)
}

func (a *API) payer(r *http.Request) billing.Payer {
	p := who(r)
	return billing.Payer{Email: p.Email, Lang: r.URL.Query().Get("lang")}
}

func billingFail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrOffline):
		writeJSON(w, 503, apiError{Code: "billing_offline", Message: err.Error()})
	case errors.Is(err, billing.ErrWrongState):
		writeJSON(w, 409, apiError{Code: "wrong_state", Message: err.Error()})
	case errors.Is(err, billing.ErrUnknownTier):
		bad(w, err.Error())
	case errors.Is(err, billing.ErrNoDetails):
		writeJSON(w, 409, apiError{Code: "billing_details_missing", Message: err.Error()})
	case errors.Is(err, billing.ErrBadDetails):
		writeJSON(w, 400, apiError{Code: "invalid_vat_id", Message: err.Error()})
	default:
		slog.Error("billing", "err", err)
		fail(w, err)
	}
}

func (a *API) billingCheckout(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tier string `json:"tier"`
		Lang string `json:"lang"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	pay := a.payer(r)
	pay.Lang = in.Lang
	url, err := a.cfg.Billing.Checkout(r.Context(), r.PathValue("venue"), in.Tier, pay)
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

// billingDetails sets the venue's billing country and VAT number (VAT).
func (a *API) billingDetails(w http.ResponseWriter, r *http.Request) {
	var in billing.Details
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if a.cfg.Billing == nil {
		billingFail(w, billing.ErrOffline)
		return
	}
	if _, err := a.cfg.Billing.SetDetails(r.Context(), r.PathValue("venue"), in); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

func (a *API) billingPayNow(w http.ResponseWriter, r *http.Request) {
	url, err := a.cfg.Billing.PayNow(r.Context(), r.PathValue("venue"), a.payer(r))
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *API) billingMethod(w http.ResponseWriter, r *http.Request) {
	url, err := a.cfg.Billing.UpdateMethod(r.Context(), r.PathValue("venue"), a.payer(r))
	if err != nil {
		billingFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *API) billingCancel(w http.ResponseWriter, r *http.Request) {
	if _, err := a.cfg.Billing.Cancel(r.Context(), r.PathValue("venue")); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

func (a *API) billingTier(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tier string `json:"tier"`
	}
	if err := decode(r, &in); err != nil {
		bad(w, err.Error())
		return
	}
	if _, err := a.cfg.Billing.ChangeTier(r.Context(), r.PathValue("venue"), in.Tier); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

func (a *API) billingResume(w http.ResponseWriter, r *http.Request) {
	if _, err := a.cfg.Billing.Resume(r.Context(), r.PathValue("venue")); err != nil {
		billingFail(w, err)
		return
	}
	a.billingView(w, r)
}

// mollieID: a payment id as Mollie writes them.
var mollieID = regexp.MustCompile(`^tr_[A-Za-z0-9]{1,40}$`)

// mollieWebhook: Mollie posts an id (form field "id"). Always 200: Mollie
// retries anything else, and an id that isn't ours changes nothing.
func (a *API) mollieWebhook(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	id := ""
	if err := r.ParseForm(); err == nil {
		id = r.PostForm.Get("id")
	}
	if !a.mollieLim.allow(a.clientIP(r)) {
		w.WriteHeader(429)
		return
	}
	if mollieID.MatchString(id) && a.cfg.Billing.Online() {
		if err := a.cfg.Billing.Webhook(context.WithoutCancel(r.Context()), id); err != nil {
			slog.Error("billing webhook", "id", id, "err", err)
			w.WriteHeader(500) // Mollie retries (state changes are idempotent)
			return
		}
	}
	w.WriteHeader(200)
}

// billingNotify emails a venue's admins (platform email).
func (a *API) billingNotify(ctx context.Context, venueID, kind string) {
	e, err := a.svc.Engine(ctx, venueID)
	if err != nil {
		return
	}
	v := e.Venue()
	ms, err := a.svc.Members(ctx, venueID)
	if err != nil {
		return
	}
	loc, _ := time.LoadLocation(v.TimeZone)
	d := notify.PlatformData{Venue: v.Name, Loc: loc}
	if p, err := a.svc.Plan(ctx, venueID); err == nil {
		d.LockAt = booking.AccessOf(p, a.svc.Now()).LockAt
	}
	for _, m := range ms {
		if m.Role == booking.RoleAdmin {
			a.sendPlatform(ctx, kind, v.DefaultLang, m.Email, venueID, d)
		}
	}
}

// invoicePaid issues the invoice of a payment that went through and emails
// it to who paid, with a copy to accounting (once each).
func (a *API) invoicePaid(ctx context.Context, p store.BillingPayment) {
	inv, err := a.cfg.Billing.Issue(ctx, p)
	if err != nil {
		slog.Error("billing: invoice", "payment", p.ID, "err", err)
		return
	}
	n := a.cfg.Notifier
	if n == nil || inv.MailedAt != nil && inv.CopiedAt != nil {
		return
	}
	lang := "en"
	if e, err := a.svc.Engine(ctx, p.VenueID); err == nil {
		lang = e.Venue().DefaultLang
	}
	// one email to who paid, with the PDF (also in the app); a plain copy
	// for the books, in English and marked as a copy
	pdf, err := billing.RenderInvoice(inv)
	if err != nil {
		slog.Error("billing: invoice pdf", "invoice", inv.ID, "err", err)
		return // housekeeping retries
	}
	files := []notify.Attachment{{Filename: billing.InvoiceNo(inv) + ".pdf", ContentType: "application/pdf", Content: pdf}}
	venueName := p.VenueName
	if venueName == "" {
		venueName = inv.BuyerName
	}
	d := notify.PlatformData{Venue: venueName, InvoiceNo: billing.InvoiceNo(inv), Amount: billing.FormatMoney(inv.Amount, inv.Currency), Path: "#settings/billing",
		Attachments: files}
	cp := notify.PlatformData{Venue: venueName, Path: "#settings/billing", Attachments: files,
		Subject: fmt.Sprintf("[copy] %s invoice %s", brand.Get().Name, billing.InvoiceNo(inv)),
		Message: fmt.Sprintf("Copy of invoice %s for %s (%s, venue %s), %s, sent to %s.", billing.InvoiceNo(inv), billing.FormatMoney(inv.Amount, inv.Currency),
			inv.BuyerName, p.VenueID, inv.IssuedAt.Format("2006-01-02"), or(inv.BuyerEmail, "nobody (no address)"))}
	// one send per email and attempt window (a failed one is retried by
	// housekeeping in a later window; within one, a second attempt is a
	// no-op, ErrConflict, and the first one records it)
	window := a.svc.Now().UTC().Truncate(10 * time.Minute).Format("200601021504")
	a.mails.Add(1)
	go func() {
		defer a.mails.Done()
		ctx := context.WithoutCancel(ctx)
		send := func(kind, lang, to, id string, d notify.PlatformData) bool {
			err := n.SendPlatform(ctx, kind, lang, to, p.VenueID, id+"-"+window, d)
			if err != nil && !errors.Is(err, store.ErrConflict) {
				slog.Warn("billing: invoice email", "invoice", inv.ID, "to", id, "err", err)
			}
			return err == nil
		}
		now := a.svc.Now().UTC()
		mailed := inv.MailedAt == nil && (inv.BuyerEmail == "" || send("platform_invoice", lang, inv.BuyerEmail, "invoice-"+inv.ID, d))
		copied := inv.CopiedAt == nil && send("platform_message", "en", billing.AccountingCopy, "invoice-"+inv.ID+"-copy", cp)
		var m, c *time.Time
		if mailed {
			m = &now
		}
		if copied {
			c = &now
		}
		// only these fields (a concurrent sender's or a chargeback's stay)
		if err := a.svc.Store.MarkInvoiceMailed(ctx, inv.ID, m, c); err != nil {
			slog.Warn("billing: invoice mailed", "invoice", inv.ID, "err", err)
		}
	}()
}

// invoicePDF: one of the venue's invoices as a PDF.
func (a *API) invoicePDF(w http.ResponseWriter, r *http.Request) {
	num, err := strconv.ParseInt(r.PathValue("number"), 10, 64)
	if err != nil || num <= 0 {
		fail(w, store.ErrNotFound)
		return
	}
	invs, err := a.svc.Store.VenueInvoices(r.Context(), r.PathValue("venue"))
	if err != nil {
		fail(w, err)
		return
	}
	for _, inv := range invs {
		if inv.Number != num {
			continue
		}
		pdf, err := billing.RenderInvoice(inv)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="`+billing.InvoiceNo(inv)+`.pdf"`)
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write(pdf)
		return
	}
	fail(w, store.ErrNotFound)
}

// missingInvoices: paid payments of the last days without an invoice (the
// issuer failed, or its email didn't go out) get it now.
func (a *API) missingInvoices(ctx context.Context) (errs []error) {
	if !a.cfg.Billing.Online() {
		return nil
	}
	ps, err := a.svc.Store.Plans(ctx)
	if err != nil {
		return []error{err}
	}
	for _, p := range ps {
		if p.MollieCustomer == "" {
			continue
		}
		pays, err := a.svc.Store.VenueBillingPayments(ctx, p.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, x := range pays {
			if x.Status != "paid" || x.Amount <= 0 || x.PaidAt == nil || a.svc.Now().Sub(*x.PaidAt) > 30*24*time.Hour || a.svc.Now().Sub(*x.PaidAt) < 15*time.Minute {
				continue
			}
			inv, err := a.svc.Store.InvoiceByPayment(ctx, x.ID)
			if err == nil && inv.MailedAt != nil && inv.CopiedAt != nil {
				continue
			}
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				errs = append(errs, err)
				continue
			}
			a.invoicePaid(ctx, x)
		}
	}
	return errs
}

// or: a, else b.
func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
