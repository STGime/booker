package fixture

import (
	"testing"
	"time"

	"github.com/STGime/booker/internal/engine"
)

// Every template must give a valid venue that can be booked right away,
// whatever the wizard was told within its limits.
func TestTemplatesAreValidAndBookable(t *testing.T) {
	for kind := range Kinds {
		for _, units := range []int{0, MinUnits, 2, 7, MaxUnits, MaxUnits + 5} {
			for _, hours := range [][2]engine.Minutes{{0, 0}, {h(9), h(17)}, {h(18), h(2)}} {
				v := Template("v", "V", "Europe/Berlin", "de", Setup{Kind: kind, Units: units, Opens: hours[0], Closes: hours[1], DefaultHours: hours[0] == 0 && hours[1] == 0, Closed: []time.Weekday{time.Monday}, Description: "Bowling am See"})
				e, err := engine.New(v)
				if err != nil {
					t.Fatalf("%s/%d/%v: %v", kind, units, hours, err)
				}
				if v.Industry != kind {
					t.Errorf("%s: industry %q", kind, v.Industry)
				}
				// a Saturday a few weeks ahead: every offer has a free time
				for _, o := range v.Offers {
					q := engine.Query{OfferID: o.ID, Guests: o.MinGuests, Date: "2027-01-16", Duration: o.Durations[0], Channel: engine.Online,
						Now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
					opts, err := e.Options(q, nil)
					if err != nil || len(opts) == 0 {
						t.Errorf("%s/%d/%v: %s not bookable (%v)", kind, units, hours, o.ID, err)
					}
				}
				if len(v.Hours[time.Monday]) != 0 {
					t.Errorf("%s: open on Monday", kind)
				}
			}
		}
	}
}

func TestTemplateUnknownKindIsBowling(t *testing.T) {
	if v := Template("v", "V", "Europe/Berlin", "en", Setup{Kind: "spa"}); v.Industry != "bowling" {
		t.Fatal(v.Industry)
	}
}
