package httpapi_test

import (
	"context"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/httpapi"
	"github.com/STGime/booker/internal/store"
)

// UC: a guest books a package with a deposit online, chooses to pay it by
// bank transfer; staff mark the transfer as received.
func TestTransferAPI(t *testing.T) {
	ts, svc := server(t)
	ctx := context.Background()
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	v := e.Venue()
	v.Transfer = &engine.BankTransfer{Holder: "Schwarzlicht-Insel GmbH", IBAN: "DE89370400440532013000", PayWithinDays: 7, RemindAfterDays: 4, OnMissed: engine.MissedCancel}
	for i := range v.Offers {
		if v.Offers[i].ID == "kids-party" {
			v.Offers[i].Price.Transfer = true
		}
	}
	if err := svc.SetVenue(ctx, v); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"offer": "kids-party", "guests": 9, "date": "2026-12-19", "duration": 120,
		"start": time.Date(2026, 12, 19, 16, 0, 0, 0, berlin), "name": "Anna", "email": "anna@example.com",
		"selection": map[string]any{"categories": map[string]int{"kids": 9}}}
	var b struct {
		ID, Status, ManageToken string
		Transfer                *struct {
			IBAN   string
			Amount int64
			Chosen bool
		}
	}
	if code := call(t, "POST", ts.URL+"/v1/venues/schwarzlicht-insel/bookings", "", body, &b); code != 201 {
		t.Fatalf("book: %d", code)
	}
	if b.Status != "pending_payment" || b.Transfer == nil || b.Transfer.Chosen || b.Transfer.IBAN != "DE89 3704 0044 0532 0130 00" {
		t.Fatalf("offer: %+v", b)
	}
	// someone without the token
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/transfer?token=wrong", "", nil, nil); code != 403 {
		t.Fatalf("wrong token: %d", code)
	}
	var after struct {
		Status   string
		Transfer *struct{ Chosen bool }
	}
	if code := call(t, "POST", ts.URL+"/v1/bookings/"+b.ID+"/transfer?token="+b.ManageToken, "", nil, &after); code != 200 || after.Status != "pending_payment" || after.Transfer == nil || !after.Transfer.Chosen {
		t.Fatalf("choose: %d %+v", code, after)
	}
	var staff struct {
		Status    string `json:"status"`
		PaymentID string `json:"payment_id"`
		PayMethod string `json:"pay_method"`
	}
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/transfer-received", "secret", nil, &staff); code != 200 ||
		staff.Status != "confirmed" || staff.PaymentID != "transfer" || staff.PayMethod != "transfer" {
		t.Fatalf("received: %d %+v", code, staff)
	}
	var got struct{ Status string }
	call(t, "GET", ts.URL+"/v1/bookings/"+b.ID+"?token="+b.ManageToken, "", nil, &got)
	if got.Status != "confirmed" {
		t.Fatalf("after received: %+v", got)
	}
	// again: 200 (nothing changes); a booking without transfer: 409
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+b.ID+"/transfer-received", "secret", nil, nil); code != 200 {
		t.Fatalf("again: %d", code)
	}
	var other struct{ ID string }
	b2 := map[string]any{"offer": "bowling", "guests": 2, "date": "2026-12-05", "duration": 60,
		"start": time.Date(2026, 12, 5, 14, 0, 0, 0, berlin), "name": "Bert", "email": "bert@example.com"}
	call(t, "POST", ts.URL+"/v1/admin/venues/schwarzlicht-insel/bookings", "secret", b2, &other)
	if code := call(t, "POST", ts.URL+"/v1/admin/bookings/"+other.ID+"/transfer-received", "secret", nil, nil); code != 409 {
		t.Fatalf("no transfer: %d", code)
	}
}

// the emails job cancels a booking whose transfer is overdue
func TestTransferJobCancelsMissed(t *testing.T) {
	ctx := context.Background()
	ts, svc := server(t)
	_ = ts
	e, _ := svc.Engine(ctx, "schwarzlicht-insel")
	v := e.Venue()
	v.Transfer = &engine.BankTransfer{Holder: "X", IBAN: "DE89370400440532013000", PayWithinDays: 7, OnMissed: engine.MissedCancel}
	for i := range v.Offers {
		if v.Offers[i].ID == "kids-party" {
			v.Offers[i].Price.Transfer = true
		}
	}
	if err := svc.SetVenue(ctx, v); err != nil {
		t.Fatal(err)
	}
	api := httpapi.New(svc, httpapi.Config{AdminToken: "secret"})
	r := booking.Request{OfferID: "kids-party", Guests: 9, Date: "2026-12-19", Duration: 120, Start: time.Date(2026, 12, 19, 16, 0, 0, 0, berlin),
		Name: "Anna", Email: "anna@example.com", Channel: engine.Online, Selection: engine.Selection{Categories: map[string]int{"kids": 9}}}
	b, err := svc.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if b, err = svc.ChooseTransfer(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	api.Housekeeping(ctx) // not due: nothing
	if got, _ := svc.Store.GetBooking(ctx, b.ID); got.Status != store.PendingPayment {
		t.Fatalf("early: %s", got.Status)
	}
	due := b.TransferDue.Add(time.Minute)
	svc.Now = func() time.Time { return due }
	api.Housekeeping(ctx)
	if got, _ := svc.Store.GetBooking(ctx, b.ID); got.Status != store.Cancelled {
		t.Fatalf("overdue: %s", got.Status)
	}
}
