// Package connecttest is a fake Mollie for Mollie Connect: OAuth tokens,
// the organization and its profiles, payments and refunds.
package connecttest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/STGime/booker/internal/billing/mollie"
	"github.com/STGime/booker/internal/connect"
	"github.com/STGime/booker/internal/store"
)

// Fake Mollie.
type Fake struct {
	*httptest.Server
	mu        sync.Mutex
	n         int
	Payments  map[string]map[string]any // id → the created payment (+ "status")
	Refunds   []map[string]any
	Refreshes int
	// Token: the access token handed out (changes on refresh).
	Token string
	// RefuseRefresh: the venue revoked the app.
	RefuseRefresh bool
}

// New starts a fake Mollie.
func New() *Fake {
	f := &Fake{Payments: map[string]map[string]any{}, Token: "acc_1"}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// Service: a connect.Service talking to this fake.
func (f *Fake) Service(st store.Store, testmode bool) *connect.Service {
	return &connect.Service{Store: st, Testmode: testmode, RedirectURI: "https://api.test/v1/mollie/connect/callback", APIBase: f.URL + "/v2",
		OAuth: &mollie.OAuth{ClientID: "app_test", ClientSecret: "secret", TokenURL: f.URL + "/oauth2/tokens", AuthorizeURL: f.URL + "/oauth2/authorize"}}
}

// SetStatus sets a payment's status (paid, expired …).
func (f *Fake) SetStatus(id, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Payments[id]["status"] = status
}

// LastPayment: the id of the last payment made.
func (f *Fake) LastPayment() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return fmt.Sprintf("tr_%d", f.n)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == "/oauth2/tokens" {
		if u, p, ok := r.BasicAuth(); !ok || u != "app_test" || p != "secret" {
			w.WriteHeader(401)
			return
		}
		_ = r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != "good-code" {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
		case "refresh_token":
			if f.RefuseRefresh {
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			f.Refreshes++
			f.Token = fmt.Sprintf("acc_%d", f.Refreshes+1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.Token, "refresh_token": "ref_1", "expires_in": 3600, "token_type": "bearer"})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.Token {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"status":401,"title":"Unauthorized Request"}`))
		return
	}
	switch {
	case r.URL.Path == "/v2/organizations/me":
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "org_1", "name": "Kegelwelt GmbH"})
	case r.URL.Path == "/v2/profiles":
		_ = json.NewEncoder(w).Encode(map[string]any{"_embedded": map[string]any{"profiles": []map[string]any{
			{"id": "pfl_unverified", "status": "unverified"}, {"id": "pfl_1", "status": "verified"}}}})
	case r.URL.Path == "/v2/payments" && r.Method == http.MethodPost:
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.n++
		id := fmt.Sprintf("tr_%d", f.n)
		p["id"], p["status"] = id, "open"
		f.Payments[id] = p
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "open", "metadata": p["metadata"],
			"_links": map[string]any{"checkout": map[string]any{"href": "https://mollie.test/checkout/" + id}}})
	case strings.HasPrefix(r.URL.Path, "/v2/payments/") && strings.HasSuffix(r.URL.Path, "/refunds"):
		var rf map[string]any
		_ = json.NewDecoder(r.Body).Decode(&rf)
		rf["payment"] = strings.Split(r.URL.Path, "/")[3]
		f.Refunds = append(f.Refunds, rf)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "re_1", "status": "pending"})
	case strings.HasPrefix(r.URL.Path, "/v2/payments/"):
		p, ok := f.Payments[strings.TrimPrefix(r.URL.Path, "/v2/payments/")]
		if !ok {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"status":404,"title":"Not Found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": p["id"], "status": p["status"], "metadata": p["metadata"], "mode": map[bool]string{true: "test", false: "live"}[r.URL.Query().Get("testmode") == "true"]})
	default:
		w.WriteHeader(404)
	}
}
