package engine

import (
	"math/big"
	"regexp"
	"strings"
	"time"
)

// BankTransfer: the venue's account for deposits paid by bank transfer,
// and what happens while a transfer is outstanding. Offers opt in with
// Price.Transfer.
type BankTransfer struct {
	Holder string `json:"holder"`
	IBAN   string `json:"iban"`
	BIC    string `json:"bic,omitempty"`
	Bank   string `json:"bank,omitempty"`
	// PayWithinDays: the transfer is due this many days after booking.
	PayWithinDays int `json:"payWithinDays"`
	// RemindAfterDays: a reminder email this many days after booking
	// (before the due date); 0 = no reminder.
	RemindAfterDays int `json:"remindAfterDays,omitempty"`
	// OnMissed: what happens when nothing arrived by the due date.
	OnMissed string `json:"onMissed,omitempty"`
}

// What happens to a booking whose transfer is overdue.
const (
	MissedNothing = ""       // staff decide; the booking stays
	MissedCancel  = "cancel" // cancelled, with an email to the guest
)

// MaxPayWithinDays: the longest time a transfer may take.
const MaxPayWithinDays = 60

// MaxTransferAheadDays: the transfer is offered for bookings starting at
// most this many days after they are made (the job that reminds and
// cancels looks that far ahead).
const MaxTransferAheadDays = 365

var (
	ibanShape = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
	bicShape  = regexp.MustCompile(`^[A-Z]{4}[A-Z]{2}[A-Z0-9]{2}([A-Z0-9]{3})?$`)
)

func compact(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), "")) }

// IBANCompact: the IBAN without spaces, upper case.
func (t *BankTransfer) IBANCompact() string { return compact(t.IBAN) }

// IBANGroups: the IBAN in groups of four, as people write it.
func (t *BankTransfer) IBANGroups() string {
	s := t.IBANCompact()
	var out []string
	for len(s) > 4 {
		out = append(out, s[:4])
		s = s[4:]
	}
	return strings.Join(append(out, s), " ")
}

// ValidIBAN checks the shape and the ISO 13616 check digits (mod 97).
func ValidIBAN(iban string) bool {
	s := compact(iban)
	if !ibanShape.MatchString(s) {
		return false
	}
	var digits strings.Builder
	for _, r := range s[4:] + s[:4] {
		if r >= 'A' && r <= 'Z' {
			digits.WriteString(big.NewInt(int64(r - 'A' + 10)).String())
		} else {
			digits.WriteRune(r)
		}
	}
	n, ok := new(big.Int).SetString(digits.String(), 10)
	return ok && new(big.Int).Mod(n, big.NewInt(97)).Int64() == 1
}

// HasAccount: an account is set (offers may use the transfer).
func (t *BankTransfer) HasAccount() bool {
	return t != nil && strings.TrimSpace(t.IBAN) != ""
}

func (t *BankTransfer) validate() error {
	if t == nil {
		return nil
	}
	if strings.TrimSpace(t.IBAN) == "" && strings.TrimSpace(t.Holder) == "" {
		return nil // nothing entered: no account
	}
	if strings.TrimSpace(t.Holder) == "" || len([]rune(t.Holder)) > 70 || CleanLine(t.Holder) != strings.TrimSpace(t.Holder) {
		return cfgErr("transfer_holder", A{})
	}
	if !ValidIBAN(t.IBAN) {
		return cfgErr("transfer_iban", A{"iban": t.IBAN})
	}
	if t.BIC != "" && !bicShape.MatchString(compact(t.BIC)) {
		return cfgErr("transfer_bic", A{"bic": t.BIC})
	}
	if len([]rune(t.Bank)) > 70 || CleanLine(t.Bank) != strings.TrimSpace(t.Bank) {
		return cfgErr("transfer_bank", A{})
	}
	if t.PayWithinDays < 1 || t.PayWithinDays > MaxPayWithinDays {
		return cfgErr("transfer_days", A{"max": MaxPayWithinDays})
	}
	if t.RemindAfterDays < 0 || (t.RemindAfterDays > 0 && t.RemindAfterDays >= t.PayWithinDays) {
		return cfgErr("transfer_remind", A{"days": t.PayWithinDays})
	}
	if t.OnMissed != MissedNothing && t.OnMissed != MissedCancel {
		return cfgErr("transfer_on_missed", A{"value": t.OnMissed})
	}
	return nil
}

// validateTransfer: the account and rules, and offers that use them.
func (v *Venue) validateTransfer() error {
	if err := v.Transfer.validate(); err != nil {
		return err
	}
	for _, o := range v.Offers {
		if !o.Price.Transfer {
			continue
		}
		if !v.Transfer.HasAccount() {
			return cfgErr("transfer_no_account", A{"offer": o.ID})
		}
		if o.Price.Deposit <= 0 {
			return cfgErr("transfer_no_deposit", A{"offer": o.ID})
		}
	}
	return nil
}

// TransferDue: when a transfer for a booking made at booked is due: the
// end of the venue's day PayWithinDays later (guests read a date).
func (v Venue) TransferDue(booked time.Time) time.Time {
	days := MaxPayWithinDays
	if v.Transfer != nil && v.Transfer.PayWithinDays > 0 {
		days = v.Transfer.PayWithinDays
	}
	loc, err := time.LoadLocation(v.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	d := booked.In(loc)
	return time.Date(d.Year(), d.Month(), d.Day()+days+1, 0, 0, 0, 0, loc).Add(-time.Second)
}

// TransferOffered: the guest of an online booking of o made at booked,
// starting at start, may pay the deposit by transfer: the offer allows
// it, an account is set, and the booking starts after the day the
// transfer is due (time to check the account).
func (v Venue) TransferOffered(o Offer, booked, start time.Time) bool {
	if !o.Price.Transfer || o.Price.Deposit <= 0 || !v.Transfer.HasAccount() {
		return false
	}
	return start.After(v.TransferDue(booked)) && !start.After(booked.AddDate(0, 0, MaxTransferAheadDays))
}
