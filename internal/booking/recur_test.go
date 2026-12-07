package booking

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSeriesDates(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse("2006-01-02", s); return d }
	cases := []struct {
		name          string
		first, repeat string
		every, count  int
		until         string
		want          string // dates joined by space; "error" for a refusal
	}{
		{"weekly", "2027-01-05", "weekly", 1, 3, "", "2027-01-05 2027-01-12 2027-01-19"},
		{"empty repeat is weekly", "2027-01-05", "", 2, 3, "", "2027-01-05 2027-01-19 2027-02-02"},
		{"every 3 days", "2027-01-30", "daily", 3, 3, "", "2027-01-30 2027-02-02 2027-02-05"},
		{"monthly same day", "2027-01-15", "monthly", 1, 3, "", "2027-01-15 2027-02-15 2027-03-15"},
		{"monthly 31st skips short months", "2027-01-31", "monthly", 1, 4, "", "2027-01-31 2027-03-31 2027-05-31 2027-07-31"},
		{"every 2 months", "2027-01-10", "monthly", 2, 3, "", "2027-01-10 2027-03-10 2027-05-10"},
		{"2nd Tuesday", "2027-01-12", "monthly_nth", 1, 4, "", "2027-01-12 2027-02-09 2027-03-09 2027-04-13"},
		{"5th Friday only where there is one", "2027-01-29", "monthly_nth", 1, 3, "", "2027-01-29 2027-04-30 2027-07-30"},
		{"last Friday", "2027-01-29", "monthly_last", 1, 4, "", "2027-01-29 2027-02-26 2027-03-26 2027-04-30"},
		{"last Sunday across the year", "2027-11-28", "monthly_last", 1, 3, "", "2027-11-28 2027-12-26 2028-01-30"},
		{"until a date", "2027-01-05", "weekly", 1, 0, "2027-01-26", "2027-01-05 2027-01-12 2027-01-19 2027-01-26"},
		{"until excludes later", "2027-01-05", "weekly", 1, 0, "2027-01-25", "2027-01-05 2027-01-12 2027-01-19"},
		{"until monthly", "2027-01-15", "monthly", 1, 0, "2027-04-14", "2027-01-15 2027-02-15 2027-03-15"},
		{"count and until", "2027-01-05", "weekly", 1, 3, "2027-02-01", "error"},
		{"neither", "2027-01-05", "weekly", 1, 0, "", "error"},
		{"one date only", "2027-01-05", "weekly", 1, 0, "2027-01-06", "error"},
		{"until before first", "2027-01-05", "weekly", 1, 0, "2027-01-01", "error"},
		{"too many until", "2027-01-01", "daily", 1, 0, "2027-06-01", "error"},
		{"until past two years", "2027-01-01", "monthly", 1, 0, "2029-06-01", "error"},
		{"count too big", "2027-01-05", "weekly", 1, 53, "", "error"},
		{"every too big", "2027-01-05", "weekly", 9, 3, "", "error"},
		{"unknown repeat", "2027-01-05", "yearly", 1, 3, "", "error"},
		{"daily every 30", "2027-01-01", "daily", 30, 2, "", "2027-01-01 2027-01-31"},
		{"last Friday from a date that isn't one", "2027-01-15", "monthly_last", 1, 3, "", "error"},
		{"count beyond two years", "2027-01-10", "monthly", 12, 5, "", "error"},
		{"weekly every 8 can't fit 52", "2027-01-05", "weekly", 8, 52, "", "error"},
		{"count exactly two years", "2027-01-01", "monthly", 12, 3, "", "2027-01-01 2028-01-01 2029-01-01"},
	}
	for _, c := range cases {
		ds, err := seriesDates(day(c.first), c.repeat, c.every, c.count, c.until)
		got := "error"
		if err == nil {
			var s []string
			for _, d := range ds {
				s = append(s, d.Format("2006-01-02"))
			}
			got = strings.Join(s, " ")
		} else if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v is not ErrInvalid", c.name, err)
		}
		if got != c.want {
			t.Errorf("%s: got %s, want %s (%v)", c.name, got, c.want, err)
		}
	}
}
