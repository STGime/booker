package httpapi_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/STGime/booker/internal/assistant"
	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/fixture"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

func TestAskEndpoint(t *testing.T) {
	svc := booking.New(store.NewMemory())
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, berlin)
	svc.Now = func() time.Time { return now }
	if err := httpapi.Seed(context.Background(), svc, fixture.Schwarzlicht()); err != nil {
		t.Fatal(err)
	}
	llm := assistant.Func(func(context.Context, string, string) (string, error) {
		return `{"offer":"bowling","guests":4,"date":"2026-12-05","from":"16:00","to":"18:00","duration":60}`, nil
	})
	as := &assistant.Assistant{Svc: svc, LLM: llm, Now: svc.Now}
	ts := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}, Assistant: as}))
	defer ts.Close()

	var pv httpapi.PublicVenue
	if call(t, "GET", ts.URL+v, "", nil, &pv); !pv.Assistant {
		t.Fatal("assistant should be announced")
	}
	var ans assistant.Answer
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]string{"text": "Bowling Samstag 16-18 Uhr, 4 Leute", "lang": "de"}, &ans); code != 200 ||
		len(ans.Proposals) == 0 || ans.Proposals[0].Offer != "bowling" {
		t.Fatalf("ask: %d %+v", code, ans)
	}
	if code := call(t, "POST", ts.URL+v+"/ask", "", map[string]string{"text": ""}, nil); code != 400 {
		t.Fatalf("empty: %d", code)
	}
	// without a model: off
	off := httptest.NewServer(httpapi.New(svc, httpapi.Config{AllowedOrigins: []string{"*"}}))
	defer off.Close()
	if code := call(t, "POST", off.URL+v+"/ask", "", map[string]string{"text": "hi"}, nil); code != 404 {
		t.Fatalf("no model: %d", code)
	}
	if call(t, "GET", off.URL+v, "", nil, &pv); pv.Assistant {
		t.Fatal("no model: not announced")
	}
}
