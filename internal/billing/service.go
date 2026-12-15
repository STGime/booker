package billing

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/store"
	"github.com/STGime/booker/packages/brand"
)

// The venues' subscriptions through Mollie, following Eurobase's billing
// (same company, same Mollie account, a profile of its own):
//
//   - Checkout: a first payment of the tier's monthly price sets up the
//     mandate; when it's paid the subscription starts a month later on
//     that mandate. The plan is paid from then on.
//   - Each month Mollie charges the subscription. Paid: the paid period
//     moves on. Failed: the plan is past due (an email right away, the
//     reminders and the lock after GraceDays come from the notifier).
//   - Pay now settles an overdue plan: a first payment of one month (any
//     method that can be charged again), then the old subscription is
//     cancelled and a new one starts a month later on the new mandate.
//   - A new payment method: a first payment of 0 that only sets up a
//     mandate; the subscription moves to it.
//   - Cancel: the subscription is cancelled at Mollie; the venue stays
//     open until the end of the paid period, then it's frozen. Resume
//     before then starts a new subscription at the end of the period.
//   - A chargeback: the subscription is cancelled (further charges on the
//     disputed card bring further chargebacks) and the plan is past due:
//     Pay now with a new method settles it.
//
// Mollie doesn't sign its webhooks: each one is only an id, and its state
// is read back from Mollie with our key. Every change is idempotent.

// Purposes of a payment (in its metadata).
const (
	PurposeCheckout  = "checkout"
	PurposeRecurring = "recurring"
	PurposePayNow    = "pay_now"
	PurposeMethod    = "method"
)

// Errors of the billing actions (mapped to API codes by the caller).
var (
	ErrOffline    = errors.New("online payment is not set up")
	ErrWrongState = errors.New("not possible in the plan's current state")
	ErrBadDetails = errors.New("billing: invalid country or VAT number")
	// ErrNoDetails: who the invoices go to (a name or company, the address
	// and the country) is needed before the first payment.
	ErrNoDetails     = errors.New("billing: the billing name and address are missing")
	ErrUnknownTier   = errors.New("unknown tier")
	ErrNoCheckoutURL = errors.New("mollie returned no checkout page")
)

// Payer: who pays (the signed-in admin) and the venue's name for the
// payment description and the invoice.
type Payer struct {
	Email string
	Name  string
	Lang  string
}

// Service runs the venues' subscriptions.
type Service struct {
	Svc    *booking.Service
	Mollie *mollie.Client
	// WebhookURL: where Mollie posts (…/v1/billing/mollie); ReturnURL: the
	// admin app, where the payer comes back to ("?billing=…&venue=…" added).
	WebhookURL string
	ReturnURL  string
	// Notify sends a platform email about the venue to its admins:
	// platform_payment_failed (a charge failed or was charged back).
	Notify func(ctx context.Context, venueID, kind string)
	// Paid is told about every payment that went through (the invoice).
	Paid func(ctx context.Context, p store.BillingPayment)
	// Changed is told when a venue's plan changed (caches).
	Changed func(venueID string)
	// Tax: VAT (off: prices are charged as they are).
	Tax TaxConfig
}

// Price: the tier's monthly price for the venue (by its billing country
// and VAT number): the tier's price is the net.
func (s *Service) Price(p store.Plan, t Tier) TaxLine {
	return s.Tax.For(t.Amount, p.Country, p.VATID)
}

// split: a charged (gross) amount's split for the venue now (a monthly
// charge at an older price: the VAT is worked out of what was charged).
func (s *Service) split(p store.Plan, t Tier, gross int) TaxLine {
	l := s.Price(p, t)
	if l.Gross == gross {
		return l
	}
	l.Gross = gross
	if l.RateBP == 0 {
		l.Net, l.VAT = gross, 0
		return l
	}
	l.Net = (gross*10000 + (10000+l.RateBP)/2) / (10000 + l.RateBP)
	l.VAT = gross - l.Net
	return l
}

// setSplit records a payment's split and the tax details as charged (the
// invoice is built from these).
func (s *Service) setSplit(rec *store.BillingPayment, p store.Plan, l TaxLine) {
	rec.Amount, rec.Net, rec.VAT, rec.VATRate, rec.ReverseCharge = l.Gross, l.Net, l.VAT, l.RateBP, l.ReverseCharge
	rec.BuyerVATID, rec.TaxNote, rec.SellerVATID = p.VATID, l.Note, ""
	if s.Tax.Enabled {
		rec.SellerVATID = s.Tax.SellerVATID
	} else {
		rec.TaxNote = SellerVATNote
	}
}

// taxMeta: a price's split in Mollie's metadata (for the books).
func taxMeta(m map[string]string, l TaxLine) map[string]string {
	m["net"], m["vat"], m["vat_rate"] = strconv.Itoa(l.Net), strconv.Itoa(l.VAT), strconv.Itoa(l.RateBP)
	if l.ReverseCharge {
		m["reverse_charge"] = "1"
	}
	return m
}

// Online: Mollie is set up (a nil Service is offline).
func (s *Service) Online() bool { return s != nil && s.Mollie != nil && s.Mollie.Configured() }

// lock: the venue's plan lock (shared with the platform's plan changes).
func (s *Service) lock(ctx context.Context, venueID string) (func(), error) {
	return s.Svc.LockPlan(ctx, venueID)
}

func nonce() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Service) changed(venueID string) {
	if s.Changed != nil {
		s.Changed(venueID)
	}
}

func (s *Service) notify(ctx context.Context, venueID, kind string) {
	if s.Notify != nil {
		s.Notify(ctx, venueID, kind)
	}
}

// returnURL: back to the admin app after paying.
func (s *Service) returnURL(venueID, what string) string {
	sep := "?"
	if strings.Contains(s.ReturnURL, "?") {
		sep = "&"
	}
	return s.ReturnURL + sep + "billing=" + what + "&venue=" + venueID
}

// live: the plan has a running Mollie subscription.
func live(p store.Plan) bool { return p.Plan == store.PlanPaid && p.MollieSubscription != "" }

// customer returns the venue's Mollie customer, created on first use.
func (s *Service) customer(ctx context.Context, p *store.Plan, venueName string, payer Payer) (string, error) {
	if p.MollieCustomer != "" {
		return p.MollieCustomer, nil
	}
	locale := mollieLocale(payer.Lang)
	c, err := s.Mollie.CreateCustomer(ctx, mollie.CustomerCreateRequest{Name: venueName, Email: payer.Email, Locale: locale,
		Metadata: map[string]string{"venue": p.ID, "product": brand.Get().Slug}}, mollie.WithIdempotencyKey("customer:"+p.ID))
	if err != nil {
		return "", fmt.Errorf("billing: create customer: %w", err)
	}
	p.MollieCustomer = c.ID
	return c.ID, s.Svc.Store.PutPlan(ctx, *p)
}

// firstPayment creates a first payment (it sets up a mandate) and records
// it; returns the checkout page.
func (s *Service) firstPayment(ctx context.Context, p *store.Plan, venueName string, payer Payer, purpose string, t Tier, price TaxLine) (string, error) {
	amount := price.Gross
	cust, err := s.customer(ctx, p, venueName, payer)
	if err != nil {
		return "", err
	}
	desc := fmt.Sprintf("%s %s – %s", brand.Get().Name, title(t.ID), venueName)
	if purpose == PurposeMethod {
		desc = fmt.Sprintf("%s – %s (new payment method)", brand.Get().Name, venueName)
	}
	locale := mollieLocale(payer.Lang)
	req := mollie.PaymentCreateRequest{Amount: mollie.AmountFromCents(amount, t.Currency), Description: desc,
		RedirectURL: s.returnURL(p.ID, purpose), WebhookURL: s.WebhookURL, CustomerID: cust, SequenceType: mollie.SequenceTypeFirst,
		Locale: locale, Metadata: taxMeta(map[string]string{"venue": p.ID, "tier": t.ID, "purpose": purpose, "product": brand.Get().Slug}, price)}
	if amount == 0 {
		req.Method = mollie.MandateMethods // a zero payment works with these only
	}
	pay, err := s.Mollie.CreatePayment(ctx, req, mollie.WithIdempotencyKey(purpose+":"+p.ID+":"+nonce()))
	if err != nil {
		return "", fmt.Errorf("billing: create payment: %w", err)
	}
	if pay.Links.Checkout == nil || pay.Links.Checkout.Href == "" {
		return "", ErrNoCheckoutURL
	}
	rec := store.BillingPayment{ID: pay.ID, VenueID: p.ID, Purpose: purpose, Tier: t.ID, Currency: t.Currency,
		Status: "open", CreatedAt: s.Svc.Now().UTC(), VenueName: venueName, PayerEmail: payer.Email}
	s.setSplit(&rec, *p, price)
	if err := s.Svc.Store.PutBillingPayment(ctx, rec); err != nil {
		return "", err
	}
	slog.Info("billing: payment started", "venue", p.ID, "purpose", purpose, "tier", t.ID, "payment", pay.ID)
	return pay.Links.Checkout.Href, nil
}

func (s *Service) venueName(ctx context.Context, venueID string) (string, error) {
	e, err := s.Svc.Engine(ctx, venueID)
	if err != nil {
		return "", err
	}
	return e.Venue().Name, nil
}

// Checkout starts a subscription of the tier: the checkout page of the
// first payment. Not while a subscription runs (unless it's cancelled,
// then it starts anew) or a payment is overdue (that's Pay now).
func (s *Service) Checkout(ctx context.Context, venueID, tierID string, payer Payer) (string, error) {
	if !s.Online() {
		return "", ErrOffline
	}
	t, ok := TierByID(tierID)
	if !ok {
		return "", ErrUnknownTier
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return "", err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return "", err
	}
	// not while a subscription runs, a payment is overdue, or a cancelled
	// plan is still paid for (that's Resume: no month paid twice)
	if p.PastDueSince != nil || live(p) && p.CanceledAt == nil || p.CanceledAt != nil && p.PaidUntil != nil && s.Svc.Now().Before(*p.PaidUntil) {
		return "", ErrWrongState
	}
	if !DetailsOf(p).Complete() {
		return "", ErrNoDetails
	}
	name, err := s.venueName(ctx, venueID)
	if err != nil {
		return "", err
	}
	return s.firstPayment(ctx, &p, name, payer, PurposeCheckout, t, s.Price(p, t))
}

// PayNow settles an overdue plan: one month's price with any method that
// can be charged again.
func (s *Service) PayNow(ctx context.Context, venueID string, payer Payer) (string, error) {
	if !s.Online() {
		return "", ErrOffline
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return "", err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return "", err
	}
	t, ok := TierByID(p.Tier)
	if p.PastDueSince == nil || !ok {
		return "", ErrWrongState
	}
	name, err := s.venueName(ctx, venueID)
	if err != nil {
		return "", err
	}
	return s.firstPayment(ctx, &p, name, payer, PurposePayNow, t, s.Price(p, t))
}

// UpdateMethod sets up a new payment method for the running subscription
// (nothing is charged). Overdue plans use Pay now.
func (s *Service) UpdateMethod(ctx context.Context, venueID string, payer Payer) (string, error) {
	if !s.Online() {
		return "", ErrOffline
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return "", err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return "", err
	}
	t, ok := TierByID(p.Tier)
	if !live(p) || p.CanceledAt != nil || p.PastDueSince != nil || !ok {
		return "", ErrWrongState
	}
	name, err := s.venueName(ctx, venueID)
	if err != nil {
		return "", err
	}
	return s.firstPayment(ctx, &p, name, payer, PurposeMethod, t, TaxLine{})
}

// Cancel ends the subscription at the end of the paid period (nothing is
// refunded).
func (s *Service) Cancel(ctx context.Context, venueID string) (store.Plan, error) {
	if !s.Online() {
		return store.Plan{}, ErrOffline
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return p, err
	}
	if !live(p) || p.CanceledAt != nil {
		return p, ErrWrongState
	}
	if _, err := s.Mollie.CancelSubscription(ctx, p.MollieCustomer, p.MollieSubscription); err != nil && !errors.Is(err, mollie.ErrNotFound) {
		return p, fmt.Errorf("billing: cancel subscription: %w", err)
	}
	now := s.Svc.Now().UTC()
	p.CanceledAt, p.UpdatedAt = &now, now
	if p.PaidUntil == nil {
		p.PaidUntil = &now
	}
	if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
		return p, err
	}
	s.changed(venueID)
	slog.Info("billing: cancelled", "venue", venueID, "until", p.PaidUntil)
	return p, nil
}

// ChangeTier switches a running subscription to another tier (upgrade or
// downgrade): the venue has the new tier's features at once, and the next
// monthly charge is the new tier's price (no partial months).
func (s *Service) ChangeTier(ctx context.Context, venueID, tierID string) (store.Plan, error) {
	if !s.Online() {
		return store.Plan{}, ErrOffline
	}
	t, ok := TierByID(tierID)
	if !ok {
		return store.Plan{}, ErrUnknownTier
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return p, err
	}
	if !live(p) || p.CanceledAt != nil || p.PastDueSince != nil || p.Tier == t.ID {
		return p, ErrWrongState
	}
	name, err := s.venueName(ctx, venueID)
	if err != nil {
		return p, err
	}
	price := s.Price(p, t)
	amt := mollie.AmountFromCents(price.Gross, t.Currency)
	if _, err := s.Mollie.UpdateSubscription(ctx, p.MollieCustomer, p.MollieSubscription, mollie.SubscriptionUpdateRequest{
		Amount: &amt, Metadata: subMeta(p, t, price), Description: fmt.Sprintf("%s %s – %s", brand.Get().Name, title(t.ID), name)}); err != nil {
		return p, fmt.Errorf("billing: change tier: %w", err)
	}
	from := p.Tier
	p.Tier, p.UpdatedAt = t.ID, s.Svc.Now().UTC()
	if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
		return p, err
	}
	s.changed(venueID)
	slog.Info("billing: tier changed", "venue", venueID, "from", from, "to", t.ID)
	return p, nil
}

// Resume undoes a cancel before the paid period ends: a new subscription
// on the same mandate, charged from the end of the period.
func (s *Service) Resume(ctx context.Context, venueID string) (store.Plan, error) {
	if !s.Online() {
		return store.Plan{}, ErrOffline
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return p, err
	}
	t, ok := TierByID(p.Tier)
	now := s.Svc.Now()
	if p.CanceledAt == nil || p.PaidUntil == nil || !now.Before(*p.PaidUntil) || p.MollieMandate == "" || p.PastDueSince != nil || !ok {
		return p, ErrWrongState
	}
	sub, err := s.subscribe(ctx, p, t, p.MollieMandate, mollieDate(*p.PaidUntil), "resume:"+p.ID+":"+p.CanceledAt.Format(time.RFC3339))
	if err != nil {
		return p, err
	}
	p.MollieSubscription, p.CanceledAt, p.UpdatedAt = sub.ID, nil, now.UTC()
	if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
		return p, err
	}
	s.changed(venueID)
	return p, nil
}

func amsterdam() *time.Location {
	if l, err := time.LoadLocation("Europe/Amsterdam"); err == nil {
		return l
	}
	return time.FixedZone("CET", 3600)
}

// mollieDate: a day as Mollie takes it (Amsterdam).
func mollieDate(t time.Time) string { return t.In(amsterdam()).Format("2006-01-02") }

// parseMollieDate: a Mollie day (Amsterdam), at midnight.
func parseMollieDate(d string) (time.Time, bool) {
	t, err := time.ParseInLocation("2006-01-02", d, amsterdam())
	return t.UTC(), err == nil
}

// subscribe creates the monthly subscription on a mandate, first charged
// on start.
func (s *Service) subscribe(ctx context.Context, p store.Plan, t Tier, mandate, start, key string) (*mollie.Subscription, error) {
	name, err := s.venueName(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	price := s.Price(p, t)
	sub, err := s.Mollie.CreateSubscription(ctx, p.MollieCustomer, mollie.SubscriptionCreateRequest{
		Amount: mollie.AmountFromCents(price.Gross, t.Currency), Interval: "1 month", StartDate: start, MandateID: mandate,
		Description: fmt.Sprintf("%s %s – %s", brand.Get().Name, title(t.ID), name), WebhookURL: s.WebhookURL,
		Metadata: subMeta(p, t, price),
	}, mollie.WithIdempotencyKey(key))
	if err != nil {
		return nil, fmt.Errorf("billing: create subscription: %w", err)
	}
	return sub, nil
}

// subMeta: a subscription's metadata (Mollie copies it to its charges).
func subMeta(p store.Plan, t Tier, price TaxLine) map[string]string {
	return taxMeta(map[string]string{"venue": p.ID, "tier": t.ID, "purpose": PurposeRecurring, "product": brand.Get().Slug}, price)
}

// SyncPrice brings the running subscription's amount in line with the
// venue's price now (VAT switched on, the venue's VAT number or country
// changed). The next charge is at the new amount. Call under the lock.
func (s *Service) syncPrice(ctx context.Context, p store.Plan) error {
	t, ok := TierByID(p.Tier)
	if !s.Online() || !live(p) || p.CanceledAt != nil || !ok {
		return nil
	}
	price := s.Price(p, t)
	sub, err := s.Mollie.GetSubscription(ctx, p.MollieCustomer, p.MollieSubscription)
	if err != nil {
		return fmt.Errorf("billing: subscription: %w", err)
	}
	if sub.Amount.Currency == t.Currency && sub.Amount.Cents() == price.Gross {
		return nil
	}
	amt := mollie.AmountFromCents(price.Gross, t.Currency)
	if _, err := s.Mollie.UpdateSubscription(ctx, p.MollieCustomer, p.MollieSubscription,
		mollie.SubscriptionUpdateRequest{Amount: &amt, Metadata: subMeta(p, t, price)}); err != nil {
		return fmt.Errorf("billing: subscription amount: %w", err)
	}
	slog.Info("billing: subscription amount changed", "venue", p.ID, "from", sub.Amount.Value, "to", amt.Value)
	return nil
}

// SyncPrices: syncPrice for every running subscription (at start: VAT may
// have been switched on).
func (s *Service) SyncPrices(ctx context.Context) (errs []error) {
	if !s.Online() {
		return nil
	}
	ps, err := s.Svc.Store.Plans(ctx)
	if err != nil {
		return []error{err}
	}
	for _, p := range ps {
		if !live(p) || p.CanceledAt != nil {
			continue
		}
		unlock, err := s.lock(ctx, p.ID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if p, err = s.Svc.Plan(ctx, p.ID); err == nil {
			err = s.syncPrice(ctx, p)
		}
		unlock()
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// Details: the venue's billing country and VAT number.
type Details struct {
	Country string `json:"country"`
	VATID   string `json:"vatId"`
	Company string `json:"company"`
	Name    string `json:"name"`
	Street  string `json:"street"`
	Zip     string `json:"zip"`
	City    string `json:"city"`
}

// DetailsOf: a plan's billing details.
func DetailsOf(p store.Plan) Details {
	return Details{Country: p.Country, VATID: p.VATID, Company: p.BillingCompany, Name: p.BillingName,
		Street: p.BillingStreet, Zip: p.BillingZip, City: p.BillingCity}
}

// Complete: enough for an invoice (a person or company, street, postcode,
// city and country).
func (d Details) Complete() bool {
	return (d.Name != "" || d.Company != "") && d.Street != "" && d.Zip != "" && d.City != "" && d.Country != ""
}

// clean trims the details and checks their lengths.
func (d *Details) clean() bool {
	for _, f := range []struct {
		v   *string
		max int
	}{{&d.Company, 120}, {&d.Name, 120}, {&d.Street, 160}, {&d.Zip, 16}, {&d.City, 80}} {
		*f.v = strings.Join(strings.Fields(*f.v), " ")
		if len([]rune(*f.v)) > f.max {
			return false
		}
	}
	return true
}

// SetDetails sets the venue's billing country (ISO code, "" for none) and
// VAT number ("" for none); the running subscription's amount follows.
func (s *Service) SetDetails(ctx context.Context, venueID string, d Details) (store.Plan, error) {
	d.Country, d.VATID = strings.ToUpper(strings.TrimSpace(d.Country)), NormVATID(d.VATID)
	if d.Country != "" && !BillingCountries[d.Country] || d.VATID != "" && !ValidVATID(d.VATID) || !d.clean() {
		return store.Plan{}, ErrBadDetails
	}
	unlock, err := s.lock(ctx, venueID)
	if err != nil {
		return store.Plan{}, err
	}
	defer unlock()
	p, err := s.Svc.Plan(ctx, venueID)
	if err != nil {
		return p, err
	}
	p.Country, p.VATID, p.UpdatedAt = d.Country, d.VATID, s.Svc.Now().UTC()
	p.BillingCompany, p.BillingName, p.BillingStreet, p.BillingZip, p.BillingCity = d.Company, d.Name, d.Street, d.Zip, d.City
	if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
		return p, err
	}
	s.changed(venueID)
	if err := s.syncPrice(ctx, p); err != nil {
		slog.Error("billing: subscription amount not changed, retried at the next start", "venue", venueID, "err", err)
	}
	return p, nil
}

// Webhook handles one of Mollie's notifications: a payment id (Mollie
// posts only those, also for a subscription's charges). Ids that aren't
// ours (another product's, or made up) change nothing.
func (s *Service) Webhook(ctx context.Context, id string) error {
	if !s.Online() {
		return nil
	}
	switch {
	case strings.HasPrefix(id, "tr_"):
		pay, err := s.Mollie.GetPayment(ctx, id)
		if errors.Is(err, mollie.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return s.payment(ctx, pay)
	}
	return nil
}

// ours: the venue a Mollie object belongs to, if it's ours: our product's
// metadata and the venue's own Mollie customer.
func (s *Service) ours(ctx context.Context, meta map[string]string, customerID string) (store.Plan, bool, error) {
	venueID := meta["venue"]
	if venueID == "" || meta["product"] != brand.Get().Slug {
		return store.Plan{}, false, nil
	}
	p, err := s.Svc.Store.GetPlan(ctx, venueID)
	if errors.Is(err, store.ErrNotFound) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	return p, p.MollieCustomer != "" && p.MollieCustomer == customerID, nil
}

func (s *Service) payment(ctx context.Context, pay *mollie.Payment) error {
	p, ok, err := s.ours(ctx, pay.Metadata, pay.CustomerID)
	if err != nil || !ok {
		if err == nil {
			slog.Warn("billing: payment not ours", "payment", pay.ID)
		}
		return err
	}
	unlock, err := s.lock(ctx, p.ID)
	if err != nil {
		return err
	}
	defer unlock()
	p, err = s.Svc.Plan(ctx, p.ID) // again, under the lock
	if err != nil {
		return err
	}
	rec, err := s.Svc.Store.GetBillingPayment(ctx, pay.ID)
	if errors.Is(err, store.ErrNotFound) { // a monthly charge: first time we hear of it
		t, _ := TierByID(pay.Metadata["tier"])
		rec = store.BillingPayment{ID: pay.ID, VenueID: p.ID, Purpose: PurposeRecurring, Tier: t.ID,
			Currency: pay.Amount.Currency, Status: "open", CreatedAt: pay.CreatedAt.UTC()}
		s.setSplit(&rec, p, s.split(p, t, pay.Amount.Cents()))
		if name, err := s.venueName(ctx, p.ID); err == nil {
			rec.VenueName = name
		}
		if prev, _ := s.Svc.Store.VenueBillingPayments(ctx, p.ID); len(prev) > 0 {
			rec.PayerEmail = prev[0].PayerEmail
		}
	} else if err != nil {
		return err
	}
	if cb := chargedBack(pay); cb > 0 {
		return s.chargeback(ctx, p, rec, pay)
	}
	switch pay.Status {
	case "paid":
		if rec.Status == "paid" || rec.Status == "refunded" { // seen before
			return nil
		}
		return s.paid(ctx, p, rec, pay)
	case "failed", "canceled", "expired":
		if rec.Status != "open" {
			return nil
		}
		rec.Status = "failed"
		if err := s.Svc.Store.PutBillingPayment(ctx, rec); err != nil {
			return err
		}
		// a failed monthly charge of the running subscription: past due
		if rec.Purpose == PurposeRecurring && pay.SubscriptionID != "" && pay.SubscriptionID == p.MollieSubscription && p.PastDueSince == nil {
			now := s.Svc.Now().UTC()
			p.PastDueSince, p.UpdatedAt = &now, now
			if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
				return err
			}
			s.changed(p.ID)
			s.notify(ctx, p.ID, "platform_payment_failed")
			slog.Warn("billing: charge failed", "venue", p.ID, "payment", pay.ID)
		}
	}
	return nil
}

func chargedBack(pay *mollie.Payment) int {
	if pay.AmountChargedBack == nil {
		return 0
	}
	return pay.AmountChargedBack.Cents()
}

// paid applies a payment that went through.
func (s *Service) paid(ctx context.Context, p store.Plan, rec store.BillingPayment, pay *mollie.Payment) error {
	now := s.Svc.Now().UTC()
	paidAt := now
	if pay.PaidAt != nil {
		paidAt = pay.PaidAt.UTC()
	}
	t, ok := TierByID(rec.Tier)
	if !ok {
		t, ok = TierByID(pay.Metadata["tier"])
	}
	if !ok {
		return fmt.Errorf("billing: payment %s: unknown tier %q", pay.ID, rec.Tier)
	}
	refund := func(why string) error {
		slog.Warn("billing: refunding a payment that can't be used", "venue", p.ID, "payment", pay.ID, "why", why)
		if rec.Amount > 0 {
			if _, err := s.Mollie.CreateRefund(ctx, pay.ID, mollie.RefundCreateRequest{Amount: pay.Amount, Description: "Not needed: " + why},
				mollie.WithIdempotencyKey("refund:"+pay.ID)); err != nil {
				return fmt.Errorf("billing: refund %s: %w", pay.ID, err)
			}
		}
		rec.Status = "refunded"
		return s.Svc.Store.PutBillingPayment(ctx, rec)
	}
	start := mollie.DefaultRecurringStartDate(now)
	until, _ := parseMollieDate(start)

	// what was asked: the first payments as created (their price then);
	// a monthly charge at the venue's price now (a charge at an older
	// price only gets a warning)
	want := rec.Amount
	if rec.Purpose == PurposeRecurring {
		want = s.Price(p, t).Gross
	} else if rec.Net != t.Amount && !(rec.Net == 0 && rec.Amount == t.Amount) { // (0: before VAT was kept)
		want = -1
	}
	if rec.Purpose != PurposeMethod && (pay.Amount.Currency != t.Currency || pay.Amount.Cents() != want) {
		if rec.Purpose == PurposeRecurring {
			slog.Error("billing: monthly charge with an unexpected amount, check by hand", "venue", p.ID, "payment", pay.ID, "amount", pay.Amount.Value)
		} else {
			return refund("unexpected amount " + pay.Amount.Value + " " + pay.Amount.Currency)
		}
	}
	switch rec.Purpose {
	case PurposeCheckout, PurposePayNow:
		if rec.Purpose == PurposeCheckout && live(p) && p.CanceledAt == nil {
			return refund("a subscription is already running")
		}
		if rec.Purpose == PurposePayNow && p.PastDueSince == nil {
			return refund("nothing was overdue any more")
		}
		if pay.MandateID == "" {
			return refund("no mandate")
		}
		// the old subscription (cancelled, or the one whose charge failed)
		// stops; a new one starts a month from now on the new mandate
		if p.MollieSubscription != "" {
			if _, err := s.Mollie.CancelSubscription(ctx, p.MollieCustomer, p.MollieSubscription); err != nil && !errors.Is(err, mollie.ErrNotFound) {
				return fmt.Errorf("billing: cancel old subscription: %w", err)
			}
		}
		sub, err := s.subscribe(ctx, p, t, pay.MandateID, start, "activate:"+pay.ID)
		if err != nil {
			return err
		}
		p.Plan, p.Tier, p.TrialEnds = store.PlanPaid, t.ID, nil
		p.MollieSubscription, p.MollieMandate = sub.ID, pay.MandateID
		p.PaidUntil, p.PastDueSince, p.CanceledAt, p.UpdatedAt = &until, nil, nil, now
		rec.PeriodStart, rec.PeriodEnd = &paidAt, &until
	case PurposeRecurring:
		if pay.SubscriptionID == "" || pay.SubscriptionID != p.MollieSubscription {
			// a late charge of a subscription that was replaced
			return refund("charge of a replaced subscription")
		}
		from := paidAt
		if p.PaidUntil != nil {
			from = *p.PaidUntil
		}
		next := from.AddDate(0, 1, 0)
		if sub, err := s.Mollie.GetSubscription(ctx, p.MollieCustomer, p.MollieSubscription); err == nil {
			if d, ok := parseMollieDate(sub.NextPaymentDate); ok {
				next = d
			}
		}
		p.PaidUntil, p.PastDueSince, p.UpdatedAt = &next, nil, now
		rec.PeriodStart, rec.PeriodEnd = &from, &next
	case PurposeMethod:
		if !live(p) || pay.MandateID == "" {
			rec.Status = "paid"
			return s.Svc.Store.PutBillingPayment(ctx, rec)
		}
		if _, err := s.Mollie.UpdateSubscription(ctx, p.MollieCustomer, p.MollieSubscription, mollie.SubscriptionUpdateRequest{MandateID: pay.MandateID}); err != nil {
			return fmt.Errorf("billing: move subscription to the new mandate: %w", err)
		}
		p.MollieMandate, p.UpdatedAt = pay.MandateID, now
	default:
		return fmt.Errorf("billing: payment %s: unknown purpose %q", pay.ID, rec.Purpose)
	}
	rec.Status, rec.PaidAt = "paid", &paidAt
	if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
		return err
	}
	if err := s.Svc.Store.PutBillingPayment(ctx, rec); err != nil {
		return err
	}
	s.changed(p.ID)
	slog.Info("billing: paid", "venue", p.ID, "purpose", rec.Purpose, "payment", pay.ID, "until", p.PaidUntil)
	if rec.Amount > 0 && s.Paid != nil {
		s.Paid(ctx, rec)
	}
	return nil
}

// chargeback: the payer's bank took a payment back. The subscription is
// cancelled and the plan is past due (Pay now with a new method settles
// it). A partial chargeback is left to the platform (logged).
func (s *Service) chargeback(ctx context.Context, p store.Plan, rec store.BillingPayment, pay *mollie.Payment) error {
	if rec.Status == "charged_back" {
		return nil
	}
	if chargedBack(pay) < pay.Amount.Cents() {
		slog.Error("billing: partial chargeback, check by hand", "venue", p.ID, "payment", pay.ID, "charged_back", chargedBack(pay))
		return nil
	}
	refunded := rec.Status == "refunded"
	// it paid for the running plan: a charge of the current subscription,
	// or the first payment that set up its mandate
	current := pay.SubscriptionID != "" && pay.SubscriptionID == p.MollieSubscription ||
		(rec.Purpose == PurposeCheckout || rec.Purpose == PurposePayNow) && pay.MandateID != "" && pay.MandateID == p.MollieMandate
	rec.Status = "charged_back"
	if err := s.Svc.Store.PutBillingPayment(ctx, rec); err != nil {
		return err
	}
	if err := s.MarkInvoice(ctx, pay.ID, "charged_back"); err != nil {
		return err
	}
	if refunded || !current {
		slog.Error("billing: chargeback of a payment that doesn't pay for the running plan, check by hand", "venue", p.ID, "payment", pay.ID, "refunded", refunded)
		return nil
	}
	if p.Plan == store.PlanPaid && p.CanceledAt == nil {
		if p.MollieSubscription != "" {
			if _, err := s.Mollie.CancelSubscription(ctx, p.MollieCustomer, p.MollieSubscription); err != nil && !errors.Is(err, mollie.ErrNotFound) {
				return fmt.Errorf("billing: cancel after chargeback: %w", err)
			}
		}
		now := s.Svc.Now().UTC()
		if p.PastDueSince == nil {
			p.PastDueSince = &now
		}
		p.UpdatedAt = now
		if err := s.Svc.Store.PutPlan(ctx, p); err != nil {
			return err
		}
		s.changed(p.ID)
		s.notify(ctx, p.ID, "platform_payment_failed")
	}
	slog.Error("billing: chargeback", "venue", p.ID, "payment", pay.ID, "amount", rec.Amount)
	return nil
}

// mollieLocale is the Mollie checkout language for a product language.
func mollieLocale(lang string) string {
	switch lang {
	case "de":
		return "de_DE"
	case "fr":
		return "fr_FR"
	}
	return "en_US"
}
