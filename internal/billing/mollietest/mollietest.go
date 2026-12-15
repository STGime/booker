// Package mollietest: a fake Mollie API for tests.
package mollietest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/STGime/booker/internal/billing/mollie"
)

// Fake is a Mollie API in memory (customers, payments, subscriptions,
// refunds), for tests: serve it with httptest and point mollie.Config.BaseURL at it.
type Fake struct {
	Mu       sync.Mutex
	n        int
	Payments map[string]*mollie.Payment
	Subs     map[string]*mollie.Subscription
	Refunds  []string
	keys     map[string]string // idempotency key → id it created
}

func (f *Fake) id(prefix string) string { f.n++; return fmt.Sprintf("%s_%d", prefix, f.n) }

func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	out := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
	key := r.Header.Get("Idempotency-Key")
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.Method == "POST" && r.URL.Path == "/customers":
		out(mollie.Customer{ID: f.id("cst")})
	case r.Method == "POST" && r.URL.Path == "/payments":
		var req mollie.PaymentCreateRequest
		json.NewDecoder(r.Body).Decode(&req)
		pay := &mollie.Payment{ID: f.id("tr"), Status: "open", Amount: req.Amount, CustomerID: req.CustomerID, SequenceType: req.SequenceType,
			Metadata: req.Metadata, CreatedAt: time.Now(), Links: mollie.PaymentLinks{Checkout: &mollie.LinkObject{Href: "https://mollie.test/checkout"}}}
		f.Payments[pay.ID] = pay
		out(pay)
	case r.Method == "GET" && len(p) == 2 && p[0] == "payments":
		pay, ok := f.Payments[p[1]]
		if !ok {
			w.WriteHeader(404)
			out(map[string]any{"status": 404, "title": "Not Found"})
			return
		}
		out(pay)
	case r.Method == "POST" && len(p) == 3 && p[2] == "refunds":
		f.Refunds = append(f.Refunds, p[1])
		out(mollie.Refund{ID: f.id("re"), PaymentID: p[1]})
	case r.Method == "POST" && len(p) == 3 && p[2] == "subscriptions":
		if id, ok := f.keys[key]; ok && key != "" {
			out(f.Subs[id])
			return
		}
		var req mollie.SubscriptionCreateRequest
		json.NewDecoder(r.Body).Decode(&req)
		sub := &mollie.Subscription{ID: f.id("sub"), CustomerID: p[1], Status: "active", Amount: req.Amount, Interval: req.Interval,
			StartDate: req.StartDate, NextPaymentDate: req.StartDate, MandateID: req.MandateID, Metadata: req.Metadata}
		f.Subs[sub.ID] = sub
		f.keys[key] = sub.ID
		out(sub)
	case len(p) == 4 && p[2] == "subscriptions":
		sub, ok := f.Subs[p[3]]
		if !ok {
			w.WriteHeader(404)
			out(map[string]any{"status": 404, "title": "Not Found"})
			return
		}
		switch r.Method {
		case "DELETE":
			sub.Status = "canceled"
		case "PATCH":
			var req mollie.SubscriptionUpdateRequest
			json.NewDecoder(r.Body).Decode(&req)
			if req.MandateID != "" {
				sub.MandateID = req.MandateID
			}
			if req.Amount != nil {
				sub.Amount = *req.Amount
			}
			if req.Metadata != nil {
				sub.Metadata = req.Metadata
			}
			if req.Description != "" {
				sub.Description = req.Description
			}
		}
		out(sub)
	default:
		w.WriteHeader(404)
		out(map[string]any{"status": 404})
	}
}

// Set: Mollie says the payment went through (or not), on this mandate.
func (f *Fake) Set(id, status, mandate string) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	p := f.Payments[id]
	p.Status, p.MandateID = status, mandate
	if status == "paid" {
		now := time.Now()
		p.PaidAt = &now
	}
}

// Charge: the subscription's monthly payment, with this status; its id.
func (f *Fake) Charge(subID, status string) string {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	sub := f.Subs[subID]
	pay := &mollie.Payment{ID: f.id("tr"), Status: status, Amount: sub.Amount, CustomerID: sub.CustomerID, SubscriptionID: subID,
		MandateID: sub.MandateID, SequenceType: mollie.SequenceTypeRecurring, Metadata: sub.Metadata, CreatedAt: time.Now()}
	if status == "paid" {
		now := time.Now()
		pay.PaidAt = &now
		next, _ := time.Parse("2006-01-02", sub.NextPaymentDate)
		sub.NextPaymentDate = next.AddDate(0, 1, 0).Format("2006-01-02")
	}
	f.Payments[pay.ID] = pay
	return pay.ID
}

// New makes an empty Fake.
func New() *Fake {
	return &Fake{Payments: map[string]*mollie.Payment{}, Subs: map[string]*mollie.Subscription{}, keys: map[string]string{}}
}

// LastPayment: the id of the last payment made.
func (f *Fake) LastPayment() string {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return fmt.Sprintf("tr_%d", f.n)
}
