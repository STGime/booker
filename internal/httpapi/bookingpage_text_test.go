package httpapi

import (
	"strings"
	"testing"

	"github.com/STGime/booker/internal/engine"
)

func TestBookingPageTextsComplete(t *testing.T) {
	for _, l := range engine.AllLangs {
		for k := range bookingPageText["en"] {
			if strings.TrimSpace(bookingPageText[l][k]) == "" {
				t.Errorf("%s: missing %s", l, k)
			}
		}
		if n := len(strings.Split(bookingPageText[l]["days"], ",")); n != 7 {
			t.Errorf("%s: %d days", l, n)
		}
	}
}
