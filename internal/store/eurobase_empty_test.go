package store_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/STGime/booker/internal/store"
)

// An empty table lists as an empty list, not nil: handlers send it as JSON
// and the admin reads null as "still loading".
func TestEurobaseEmptyListIsNotNil(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[],"count":0}`))
	}))
	defer ts.Close()
	s := &store.Eurobase{BaseURL: ts.URL, Key: "eb_sk_test", Prefix: "t_", HTTP: ts.Client()}
	qs, err := s.Questions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(qs)
	if string(b) != "[]" {
		t.Fatalf("empty questions as JSON: %s, want []", b)
	}
}
