package engine_test

import (
	"testing"

	"github.com/STGime/booker/internal/engine"
)

// Text people type is stored clean: no markup, no invisible or control
// characters, no tricks that turn text around; ordinary text untouched.
func TestCleanText(t *testing.T) {
	for _, c := range []struct {
		in, line, multi string
	}{
		{"Anna Müller", "Anna Müller", "Anna Müller"},
		{"  Anna   Müller  ", "Anna Müller", "Anna   Müller"},
		{"Ömer & Söhne <3", "Ömer & Söhne <3", "Ömer & Söhne <3"},
		{"5 < 6 > 4", "5 < 6 > 4", "5 < 6 > 4"},
		{"<script>alert(1)</script>Bob", "alert(1)Bob", "alert(1)Bob"},
		{"<b>Bob</b>", "Bob", "Bob"},
		{`<img src=x onerror="alert(1)">Eve`, "Eve", "Eve"},
		{"<!-- x -->Eve", "Eve", "Eve"},
		{"Bob\u202Egnp.exe", "Bobgnp.exe", "Bobgnp.exe"},
		{"zero\u200Bwidth\uFEFF", "zerowidth", "zerowidth"},
		{"null\x00byte\x07", "nullbyte", "nullbyte"},
		{"line1\r\nline2", "line1 line2", "line1\nline2"},
		{"a\n\n\n\n\nb", "a b", "a\n\nb"},
		{"tab\there", "tab here", "tab here"},
		{"bad \xff utf8", "bad utf8", "bad  utf8"},
		{"家族の予約 🎳", "家族の予約 🎳", "家族の予約 🎳"},
		{"Ben = 1+1", "Ben = 1+1", "Ben = 1+1"},
	} {
		if got := engine.CleanLine(c.in); got != c.line {
			t.Errorf("line %q: %q, want %q", c.in, got, c.line)
		}
		if got := engine.CleanText(c.in); got != c.multi {
			t.Errorf("text %q: %q, want %q", c.in, got, c.multi)
		}
	}
}

func TestValidPhone(t *testing.T) {
	for _, p := range []string{"+49 30 1234567", "030/123 45 67", "(0)176-000000", "0176.000.000", "0301"} {
		if !engine.ValidPhone(p) {
			t.Errorf("%q refused", p)
		}
	}
	for _, p := range []string{"2234e5r65643", "call me", "12", "++49 1234", "49+1234", "<script>", "0176 0000 0000 0000 0000 0000 0000 0000 0000 00"} {
		if engine.ValidPhone(p) {
			t.Errorf("%q accepted", p)
		}
	}
}
