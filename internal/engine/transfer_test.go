package engine_test

import (
	"strings"
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/fixture"
)

// UC: deposits can also be paid by bank transfer. The venue keeps its
// account and rules in the settings; an offer with a deposit can offer the
// transfer, but only once an account is set.
func TestBankTransferConfig(t *testing.T) {
	good := func() engine.Venue {
		v := fixture.Schwarzlicht()
		v.Transfer = &engine.BankTransfer{Holder: "Schwarzlicht-Insel GmbH", IBAN: "DE89 3704 0044 0532 0130 00", BIC: "COBADEFFXXX",
			PayWithinDays: 7, RemindAfterDays: 4, OnMissed: engine.MissedCancel}
		v.Offers[0].Price.Deposit = 2000
		v.Offers[0].Price.Transfer = true
		return v
	}
	v := good()
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := v.Transfer.IBANCompact(); got != "DE89370400440532013000" {
		t.Fatalf("compact %q", got)
	}
	for name, mut := range map[string]func(*engine.Venue){
		"bad checksum":        func(v *engine.Venue) { v.Transfer.IBAN = "DE89 3704 0044 0532 0130 01" },
		"not an iban":         func(v *engine.Venue) { v.Transfer.IBAN = "12345" },
		"no holder":           func(v *engine.Venue) { v.Transfer.Holder = " " },
		"bad bic":             func(v *engine.Venue) { v.Transfer.BIC = "COBA" },
		"pay within 0":        func(v *engine.Venue) { v.Transfer.PayWithinDays = 0 },
		"pay within 61":       func(v *engine.Venue) { v.Transfer.PayWithinDays = 61 },
		"reminder after due":  func(v *engine.Venue) { v.Transfer.RemindAfterDays = 7 },
		"unknown on missed":   func(v *engine.Venue) { v.Transfer.OnMissed = "shout" },
		"transfer, no acct":   func(v *engine.Venue) { v.Transfer = nil },
		"transfer, no iban":   func(v *engine.Venue) { v.Transfer.IBAN = "" },
		"transfer no deposit": func(v *engine.Venue) { v.Offers[0].Price.Deposit = 0 },
	} {
		v := good()
		mut(&v)
		err := v.Validate()
		if err == nil || !strings.Contains(err.Error(), "transfer") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// no reminder and doing nothing is fine; so is an account with no offer using it
	v = good()
	v.Transfer.RemindAfterDays, v.Transfer.OnMissed = 0, ""
	v.Offers[0].Price.Transfer = false
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
}

// The transfer is due at the end of the venue's day PayWithinDays after
// booking; it is only offered for bookings starting after that day.
func TestTransferDue(t *testing.T) {
	v := fixture.Schwarzlicht()
	v.Transfer = &engine.BankTransfer{Holder: "X", IBAN: "DE89370400440532013000", PayWithinDays: 7}
	v.Offers[0].Price.Deposit, v.Offers[0].Price.Transfer = 2000, true
	berlin, _ := time.LoadLocation("Europe/Berlin")
	booked := time.Date(2026, 12, 1, 23, 30, 0, 0, berlin)
	due := v.TransferDue(booked)
	if want := time.Date(2026, 12, 8, 23, 59, 59, 0, berlin); !due.Equal(want) {
		t.Fatalf("due %v, want %v", due, want)
	}
	o := v.Offers[0]
	if !v.TransferOffered(o, booked, time.Date(2026, 12, 9, 10, 0, 0, 0, berlin)) {
		t.Fatal("not offered the day after")
	}
	if v.TransferOffered(o, booked, time.Date(2026, 12, 8, 20, 0, 0, 0, berlin)) {
		t.Fatal("offered on the due day")
	}
	o.Price.Transfer = false
	if v.TransferOffered(o, booked, due.AddDate(0, 1, 0)) {
		t.Fatal("offered without the offer's tick")
	}
}
