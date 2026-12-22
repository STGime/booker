package httpapi_test

import (
	"testing"

	"github.com/STGime/booker/internal/engine"
	"github.com/STGime/booker/internal/httpapi"
)

// The day plan adds and removes discounts on open slots; the free times
// of that window then carry the lower price.
func TestSlotDiscountEndpoints(t *testing.T) {
	ts, _ := server(t)
	base := ts.URL + "/v1/admin/venues/schwarzlicht-insel/slot-discounts"
	var out struct {
		Discount engine.SlotDiscount `json:"discount"`
	}
	sd := map[string]any{"date": "2026-12-07", "from": 15 * 60, "to": 16 * 60, "offers": []string{"bowling"}, "percent": -50, "name": map[string]string{"de": "Lückenrabatt"}}
	if code := call(t, "POST", base, "secret", sd, &out); code != 201 || out.Discount.ID == "" {
		t.Fatalf("add: %d %+v", code, out)
	}
	if code := call(t, "POST", base, "", sd, nil); code != 401 {
		t.Fatalf("without a sign-in: %d", code)
	}
	bad := map[string]any{"date": "2026-12-07", "from": 16 * 60, "to": 15 * 60, "percent": -10}
	if code := call(t, "POST", base, "secret", bad, nil); code != 400 && code != 422 {
		t.Fatalf("backwards window: %d", code)
	}
	var av struct{ Slots []httpapi.Slot }
	call(t, "GET", ts.URL+v+"/availability?offer=bowling&guests=4&date=2026-12-07&duration=60", "", nil, &av)
	var at15, at17 int64
	for _, s := range av.Slots {
		switch s.Start.In(berlin).Hour() {
		case 15:
			at15 = s.Price
		case 17:
			at17 = s.Price
		}
	}
	if at15 == 0 || at17 == 0 || at15 >= at17 {
		t.Fatalf("15:00 costs %d, 17:00 %d", at15, at17)
	}
	if code := call(t, "DELETE", base+"/"+out.Discount.ID, "secret", nil, nil); code != 204 && code != 200 {
		t.Fatalf("remove: %d", code)
	}
	if code := call(t, "DELETE", base+"/"+out.Discount.ID, "secret", nil, nil); code != 404 {
		t.Fatalf("remove again: %d", code)
	}
}
