package booking_test

import (
	"errors"
	"testing"
	"time"

	"github.com/STGime/booker/internal/booking"
	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/store"
)

func withTransfer(onMissed string) func(*engine.Venue) {
	return func(v *engine.Venue) {
		v.Transfer = &engine.BankTransfer{Holder: "Schwarzlicht-Insel GmbH", IBAN: "DE89370400440532013000",
			PayWithinDays: 7, RemindAfterDays: 4, OnMissed: onMissed}
		for i := range v.Offers {
			if v.Offers[i].ID == "kids-party" {
				v.Offers[i].Price.Transfer = true
			}
		}
	}
}

// a kids' party two weeks ahead (time enough for a transfer)
func laterParty() booking.Request {
	r := req("kids-party", 9, 120, at(16, 0).AddDate(0, 0, 14))
	r.Date = "2026-12-19"
	return r
}

// UC: the guest pays the deposit by bank transfer instead of online; the
// booking stays reserved, staff confirm it when the money arrives.
func TestTransferChosenAndReceived(t *testing.T) {
	s, mem, c := setup(t, withTransfer(engine.MissedNothing))
	b, err := s.Book(ctx, "schwarzlicht-insel", laterParty())
	if err != nil || b.Status != store.PendingPayment {
		t.Fatalf("book: %v %s", err, b.Status)
	}
	info := s.Transfer(ctx, b)
	if info == nil || info.Chosen || info.Amount != b.Deposit || info.IBAN != "DE89 3704 0044 0532 0130 00" || info.Due.Sub(b.CreatedAt) < 7*24*time.Hour || info.Due.Sub(b.CreatedAt) > 8*24*time.Hour {
		t.Fatalf("offer: %+v", info)
	}
	b, err = s.ChooseTransfer(ctx, b.ID)
	if err != nil || b.PayMethod != store.PayTransfer || b.HoldExpires != nil || b.TransferDue == nil {
		t.Fatalf("choose: %v %+v", err, b)
	}
	// long after the online hold would have run out, the lanes stay taken
	c.add(3 * time.Hour)
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", b.Start.Add(-time.Hour), b.End.Add(time.Hour))
	held := 0
	for _, a := range as {
		if a.BookingID == b.ID && a.Active(c.now()) {
			held++
		}
	}
	if held == 0 {
		t.Fatal("reservation released")
	}
	if again, err := s.ChooseTransfer(ctx, b.ID); err != nil || again.PayMethod != store.PayTransfer {
		t.Fatalf("choosing again: %v", err)
	}
	if got := s.Transfer(ctx, b); got == nil || !got.Chosen {
		t.Fatalf("after choosing: %+v", got)
	}
	b, err = s.TransferReceived(ctx, b.ID)
	if err != nil || b.Status != store.Confirmed || b.PaymentID != "transfer" {
		t.Fatalf("received: %v %+v", err, b)
	}
	if s.Transfer(ctx, b) != nil {
		t.Fatal("transfer offered on a paid booking")
	}
}

func TestTransferNotOffered(t *testing.T) {
	s, _, c := setup(t, withTransfer(engine.MissedNothing))
	// tomorrow: no time for a transfer
	soon, _ := s.Book(ctx, "schwarzlicht-insel", req("kids-party", 9, 120, at(16, 0)))
	if s.Transfer(ctx, soon) != nil {
		t.Fatal("offered for tomorrow")
	}
	if _, err := s.ChooseTransfer(ctx, soon.ID); !errors.Is(err, booking.ErrInvalid) {
		t.Fatalf("chosen for tomorrow: %v", err)
	}
	// an offer that doesn't allow it (bowling has a deposit too)
	r := req("bowling", 4, 60, at(14, 0).AddDate(0, 0, 14))
	r.Date = "2026-12-19"
	bw, err := s.Book(ctx, "schwarzlicht-insel", r)
	if err != nil {
		t.Fatal(err)
	}
	if s.Transfer(ctx, bw) != nil {
		t.Fatal("offered without the offer's tick")
	}
	// the hold ran out before choosing
	late, _ := s.Book(ctx, "schwarzlicht-insel", laterParty())
	c.add(time.Hour)
	if _, err := s.ChooseTransfer(ctx, late.ID); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("after the hold: %v", err)
	}
	// staff can't mark an online-pending booking as transferred
	if _, err := s.TransferReceived(ctx, bw.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("received without transfer: %v", err)
	}
}

// UC: reminder after X days, then cancel (if the venue says so) at the
// due date.
func TestDueTransfers(t *testing.T) {
	s, mem, c := setup(t, withTransfer(engine.MissedCancel))
	b, _ := s.Book(ctx, "schwarzlicht-insel", laterParty())
	b, _ = s.ChooseTransfer(ctx, b.ID)
	due := func() (int, int) {
		r, m, err := s.DueTransfers(ctx, "schwarzlicht-insel")
		if err != nil {
			t.Fatal(err)
		}
		return len(r), len(m)
	}
	if r, m := due(); r != 0 || m != 0 {
		t.Fatalf("day 0: %d %d", r, m)
	}
	c.set(b.CreatedAt.AddDate(0, 0, 4))
	if r, m := due(); r != 1 || m != 0 {
		t.Fatalf("day 4: %d %d", r, m)
	}
	cur, _ := mem.GetBooking(ctx, b.ID)
	if err := s.TransferReminded(ctx, cur); err != nil {
		t.Fatal(err)
	}
	if r, _ := due(); r != 0 {
		t.Fatal("reminded twice")
	}
	// not yet due: no cancelling
	if _, _, err := s.CancelMissedTransfer(ctx, b.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("cancelled early: %v", err)
	}
	c.set(*b.TransferDue)
	if r, m := due(); r != 0 || m != 1 {
		t.Fatalf("due: %d %d", r, m)
	}
	got, before, err := s.CancelMissedTransfer(ctx, b.ID)
	if err != nil || got.Status != store.Cancelled || before != store.PendingPayment || got.RefundDue != 0 {
		t.Fatalf("cancel: %v %s %+v", err, before, got)
	}
	if _, m := due(); m != 0 {
		t.Fatal("still listed")
	}
	// paid meanwhile: not cancelled
	b2, _ := s.Book(ctx, "schwarzlicht-insel", laterParty())
	b2, _ = s.ChooseTransfer(ctx, b2.ID)
	c.set(b2.TransferDue.Add(time.Minute))
	if _, err := s.TransferReceived(ctx, b2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CancelMissedTransfer(ctx, b2.ID); !errors.Is(err, booking.ErrWrongState) {
		t.Fatalf("cancelled a paid booking: %v", err)
	}
	// "do nothing": listed for neither
	s3, _, c3 := setup(t, withTransfer(engine.MissedNothing))
	b3, _ := s3.Book(ctx, "schwarzlicht-insel", laterParty())
	b3, _ = s3.ChooseTransfer(ctx, b3.ID)
	c3.set(b3.TransferDue.Add(time.Hour))
	if _, m, _ := s3.DueTransfers(ctx, "schwarzlicht-insel"); len(m) != 0 {
		t.Fatal("missed listed though the venue does nothing")
	}
}

// review follow-ups: limits and edges of the transfer reservation
func TestTransferLimits(t *testing.T) {
	s, _, c := setup(t, withTransfer(engine.MissedNothing))
	at := func(days int) booking.Request {
		r := req("kids-party", 9, 120, at(16, 0).AddDate(0, 0, days))
		r.Date = at(16, 0).AddDate(0, 0, days).Format("2006-01-02")
		return r
	}
	// a guest has at most MaxOpenTransfers waiting
	var last store.Booking
	for i := 0; i <= booking.MaxOpenTransfers; i++ {
		b, err := s.Book(ctx, "schwarzlicht-insel", at(14+7*i))
		if err != nil {
			t.Fatal(err)
		}
		last, err = s.ChooseTransfer(ctx, b.ID)
		if i < booking.MaxOpenTransfers && err != nil {
			t.Fatalf("transfer %d: %v", i, err)
		}
		if i == booking.MaxOpenTransfers && !errors.Is(err, booking.ErrRateLimited) {
			t.Fatalf("one too many: %v", err)
		}
	}
	// not with less than the margin of the hold left
	r := at(14)
	r.Email, r.Name = "other@example.com", "Other"
	b, _ := s.Book(ctx, "schwarzlicht-insel", r)
	c.set(b.HoldExpires.Add(-booking.TransferMargin + time.Second))
	if _, err := s.ChooseTransfer(ctx, b.ID); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("at the end of the hold: %v", err)
	}
	// bookings more than a year ahead: no transfer
	far := at(400)
	far.Email = "far@example.com"
	if fb, err := s.Book(ctx, "schwarzlicht-insel", far); err == nil && s.Transfer(ctx, fb) != nil {
		t.Fatal("offered more than a year ahead")
	}
	_ = last
	// a reserved booking can be changed (moved) like a confirmed one
	open, _ := s.Book(ctx, "schwarzlicht-insel", func() booking.Request { r := at(21); r.Email = "mover@example.com"; return r }())
	open, _ = s.ChooseTransfer(ctx, open.ID)
	c.set(open.CreatedAt.Add(3 * time.Hour))
	if _, err := s.Change(ctx, open.ID, booking.ChangeRequest{Start: open.Start.Add(time.Hour), Channel: engine.Staff}); err != nil {
		t.Fatalf("change: %v", err)
	}
	// the guest can't move it to before the transfer is due (staff can)
	cur, _ := s.Store.GetBooking(ctx, open.ID)
	early := cur.TransferDue.Add(-24 * time.Hour)
	early = time.Date(early.Year(), early.Month(), early.Day(), 16, 0, 0, 0, berlin)
	if _, err := s.Change(ctx, open.ID, booking.ChangeRequest{Start: early, Date: early.Format("2006-01-02"), Channel: engine.Online}); !errors.Is(err, booking.ErrTooLate) {
		t.Fatalf("guest moved before the due date: %v", err)
	}
	later := cur.Start.AddDate(0, 0, 7)
	if _, err := s.Change(ctx, open.ID, booking.ChangeRequest{Start: later, Date: later.Format("2006-01-02"), Channel: engine.Online}); err != nil {
		t.Fatalf("guest moved later: %v", err)
	}
	// the account can't be removed while transfers are waiting
	e, _ := s.Engine(ctx, "schwarzlicht-insel")
	v := e.Venue()
	v.Transfer = nil
	for i := range v.Offers {
		v.Offers[i].Price.Transfer = false
	}
	if err := s.SetVenue(ctx, v); !errors.Is(err, booking.ErrTransfersOutstanding) {
		t.Fatalf("account removed: %v", err)
	}
}

// UC: a venue without online payment (as CentralPlanner venues ask for a
// transfer in the confirmation): a booking with a deposit is reserved
// straight away for a bank transfer; too soon for one, or where the offer
// takes none, the deposit is paid on site.
func TestTransferWithoutOnlinePayment(t *testing.T) {
	s, mem, c := setup(t, withTransfer(engine.MissedNothing))
	s.OnlinePayments = func(string) bool { return false }
	b, err := s.Book(ctx, "schwarzlicht-insel", laterParty())
	if err != nil || b.Status != store.PendingPayment || b.PayMethod != store.PayTransfer || b.HoldExpires != nil || b.TransferDue == nil || b.Deposit == 0 {
		t.Fatalf("book: %v %+v", err, b)
	}
	if info := s.Transfer(ctx, b); info == nil || !info.Chosen || info.Amount != b.Deposit {
		t.Fatalf("transfer: %+v", info)
	}
	c.add(3 * time.Hour) // the lanes stay taken (no hold that runs out)
	as, _ := mem.Allocations(ctx, "schwarzlicht-insel", b.Start.Add(-time.Hour), b.End.Add(time.Hour))
	held := false
	for _, a := range as {
		held = held || a.BookingID == b.ID && a.Active(c.now())
	}
	if !held {
		t.Fatal("reservation released")
	}
	// too soon for a transfer: booked, the deposit is paid on site
	soon := req("kids-party", 9, 120, at(16, 0).AddDate(0, 0, 2))
	soon.Date = at(16, 0).AddDate(0, 0, 2).Format("2006-01-02")
	if b2, err := s.Book(ctx, "schwarzlicht-insel", soon); err != nil || b2.Status != store.Confirmed || b2.Deposit != 0 || b2.PayMethod != "" {
		t.Fatalf("soon: %v %+v", err, b2)
	}
	// a guest has only a few transfers open
	r := laterParty()
	r.Start = r.Start.Add(2 * time.Hour)
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); err != nil {
		t.Fatalf("second: %v", err)
	}
	r.Start = r.Start.AddDate(0, 0, 1)
	r.Date = "2026-12-20"
	if _, err := s.Book(ctx, "schwarzlicht-insel", r); !errors.Is(err, booking.ErrRateLimited) {
		t.Fatalf("third open transfer: %v", err)
	}
}
