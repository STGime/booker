package httpapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/STGime/booker/internal/auth"
	"github.com/STGime/booker/internal/billing"
	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/billing/mollietest"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/notify"
	"github.com/STGime/booker/internal/store"
)

// A frozen venue pays: checkout, Mollie's webhook, open again, the
// invoice emailed (with a copy to accounting) and downloadable.
func TestBillingEndToEnd(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, berlin)
	fa := adminAuth{fakeAuth: fakeAuth{users: map[string]*auth.User{
		"owner": {ID: "owner", Email: "owner@x.test", EmailConfirmedAt: &now},
		"staff": {ID: "staff", Email: "staff@x.test", EmailConfirmedAt: &now},
	}}, mu: &sync.Mutex{}}
	svc := booking.New(store.NewMemory())
	clock := now
	svc.Now = func() time.Time { return clock }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, m := range []store.Membership{
		{VenueID: "schwarzlicht-insel", UserID: "owner", Email: "owner@x.test", Role: booking.RoleAdmin, CreatedAt: now},
		{VenueID: "schwarzlicht-insel", UserID: "staff", Email: "staff@x.test", Role: booking.RoleBook, CreatedAt: now},
	} {
		svc.Store.PutMembership(ctx, m)
	}
	ended := now.Add(-time.Hour)
	svc.Store.PutPlan(ctx, store.Plan{ID: "schwarzlicht-insel", Plan: store.PlanTrial, TrialEnds: &ended})

	fake := mollietest.New()
	mts := httptest.NewServer(fake)
	defer mts.Close()
	bill := &billing.Service{Svc: svc, Mollie: mollie.NewClient(mollie.Config{APIKey: "test_x", Env: mollie.EnvTest, BaseURL: mts.URL}),
		WebhookURL: "https://api.test/v1/billing/mollie", ReturnURL: "https://app.test/app/"}
	capt := &notify.Capture{}
	n := &notify.Notifier{Svc: svc, Sender: capt, From: "res@mail.example", AppURL: "https://app.test/app/", Now: svc.Now}
	api := httpapi.New(svc, httpapi.Config{Auth: fa, Notifier: n, Billing: bill})
	ts := httptest.NewServer(api)
	defer ts.Close()
	base := ts.URL + "/v1/admin/venues/schwarzlicht-insel/billing"

	// only admins
	if code := call(t, "POST", base+"/checkout", "tok-staff", map[string]string{"tier": "basic"}, nil); code != 403 {
		t.Fatalf("staff: %d", code)
	}
	var out map[string]string
	// the billing address first
	if code := call(t, "POST", base+"/checkout", "tok-owner", map[string]string{"tier": "basic", "lang": "de"}, &out); code != 409 || out["error"] != "billing_details_missing" {
		t.Fatalf("checkout without an address: %d %v", code, out)
	}
	var view map[string]any
	if code := call(t, "PUT", base+"/details", "tok-owner", map[string]string{"company": "Schwarzlicht GmbH", "name": "Ada Lovelace",
		"street": "Hauptstr. 1", "zip": "10115", "city": "Berlin", "country": "DE"}, &view); code != 200 || view["detailsComplete"] != true {
		t.Fatalf("details: %d %v", code, view)
	}
	if code := call(t, "POST", base+"/checkout", "tok-owner", map[string]string{"tier": "basic", "lang": "de"}, &out); code != 200 || out["url"] == "" {
		t.Fatalf("checkout: %d %v", code, out)
	}
	pay := fake.LastPayment()
	fake.Set(pay, "paid", "mdt_1")
	hook := func(id string) int {
		res, err := http.PostForm(ts.URL+"/v1/billing/mollie", url.Values{"id": {id}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	capt.Fail = errors.New("smtp down") // the emails fail: housekeeping sends them later
	if code := hook(pay); code != 200 {
		t.Fatalf("webhook: %d", code)
	}
	hook("sub_1") // not a payment: ignored
	api.WaitEmails()
	if len(capt.Sent()) != 0 {
		t.Fatalf("sent while failing: %v", subjects(capt.Sent()))
	}
	capt.Fail = nil
	clock = clock.Add(20 * time.Minute) // a later attempt window (and past the access cache)
	rec, _ := svc.Store.GetBillingPayment(ctx, pay)
	paidAt := clock.Add(-16 * time.Minute)
	rec.PaidAt = &paidAt
	svc.Store.PutBillingPayment(ctx, rec)
	api.Housekeeping(ctx)
	api.WaitEmails()

	var bv httpapi.BillingView
	if code := call(t, "GET", base, "tok-owner", nil, &bv); code != 200 || bv.Access.State != booking.AccessOK || bv.Tier != "basic" || !bv.Subscribed ||
		len(bv.Payments) != 1 || bv.Payments[0].Invoice == nil || bv.Payments[0].Invoice.No != "TB-2026-000001" {
		t.Fatalf("after paying: %d %+v", code, bv)
	}
	if code := call(t, "GET", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings?from=2026-12-12&to=2026-12-13", "tok-owner", nil, nil); code != 200 {
		t.Fatalf("still closed: %d", code)
	}
	mine, copy := capt.To("owner@x.test"), capt.To(billing.AccountingCopy)
	if len(mine) != 1 || len(copy) != 1 || !strings.Contains(mine[0].Subject, "TB-2026-000001") || !strings.Contains(mine[0].Text, "€39.00") {
		t.Fatalf("invoice emails: %v", subjects(capt.Sent()))
	}
	// one email to the buyer with the PDF, saying so; the accounting copy
	// is marked as one (English) and carries it too
	if len(mine[0].Attachments) != 1 || mine[0].Attachments[0].Filename != "TB-2026-000001.pdf" ||
		mine[0].Attachments[0].ContentType != "application/pdf" || !strings.HasPrefix(string(mine[0].Attachments[0].Content), "%PDF-") ||
		!strings.Contains(mine[0].Text, "PDF") {
		t.Fatalf("buyer's email: %+v %q", len(mine[0].Attachments), mine[0].Text)
	}
	if len(copy[0].Attachments) != 1 || !strings.HasPrefix(copy[0].Subject, "[copy] ") || !strings.Contains(copy[0].Subject, "TB-2026-000001") ||
		!strings.Contains(copy[0].Text, "owner@x.test") {
		t.Fatalf("copy: %q %q", copy[0].Subject, copy[0].Text)
	}
	if inv, _ := svc.Store.InvoiceByPayment(ctx, pay); inv.MailedAt == nil || inv.CopiedAt == nil {
		t.Fatalf("not recorded: %+v", inv)
	}
	// housekeeping again: nothing twice
	clock = clock.Add(20 * time.Minute)
	api.Housekeeping(ctx)
	api.WaitEmails()
	if len(capt.To(billing.AccountingCopy)) != 1 {
		t.Fatalf("copy twice: %v", subjects(capt.Sent()))
	}

	// billing details: the VAT number checked, prices for the venue
	if code := call(t, "PUT", base+"/details", "tok-owner", map[string]string{"country": "DE", "vatId": "nope"}, nil); code != 400 {
		t.Fatalf("bad VAT number: %d", code)
	}
	bill.Tax = billing.TaxConfig{Enabled: true, SellerVATID: "EE102345678", RateBP: 2400}
	bv = httpapi.BillingView{}
	if code := call(t, "PUT", base+"/details", "tok-owner", map[string]string{"country": "AT", "vatId": "ATU12345678"}, &bv); code != 200 ||
		bv.Country != "AT" || bv.VATID != "ATU12345678" || !bv.VAT || !bv.Prices["basic"].ReverseCharge || bv.Prices["basic"].Gross != 3900 {
		t.Fatalf("details: %d %+v", code, bv)
	}
	if code := call(t, "PUT", base+"/details", "tok-staff", map[string]string{"country": "AT"}, nil); code != 403 {
		t.Fatalf("staff details: %d", code)
	}
	bv = httpapi.BillingView{}
	call(t, "PUT", base+"/details", "tok-owner", map[string]string{}, &bv)
	if p := bv.Prices["pro"]; p.Net != 5900 || p.VAT != 1416 || p.Gross != 7316 {
		t.Fatalf("Estonian VAT: %+v", p)
	}
	bill.Tax = billing.TaxConfig{}
	// the PDF
	req, _ := http.NewRequest("GET", base+"/invoices/1", nil)
	req.Header.Set("Authorization", "Bearer tok-owner")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(string(body), "%PDF-") ||
		!strings.Contains(res.Header.Get("Content-Disposition"), "TB-2026-000001.pdf") {
		t.Fatalf("pdf: %d %s", res.StatusCode, res.Header)
	}
	if code := call(t, "GET", base+"/invoices/2", "tok-owner", nil, nil); code != 404 {
		t.Fatalf("other invoice: %d", code)
	}
	// the webhook again: nothing twice
	hook(pay)
	api.WaitEmails()
	if len(capt.To("owner@x.test")) != 1 {
		t.Fatalf("emailed twice: %v", subjects(capt.Sent()))
	}
	// cancel, resume
	if code := call(t, "POST", base+"/cancel", "tok-owner", nil, &bv); code != 200 || bv.CanceledAt == nil {
		t.Fatalf("cancel: %d %+v", code, bv)
	}
	if code := call(t, "POST", base+"/cancel", "tok-owner", nil, nil); code != 409 {
		t.Fatalf("cancel twice: %d", code)
	}
	bv = httpapi.BillingView{}
	if code := call(t, "POST", base+"/resume", "tok-owner", nil, &bv); code != 200 || bv.CanceledAt != nil {
		t.Fatalf("resume: %d %+v", code, bv)
	}
}
