// Package billing: the venues' subscriptions (plans, prices, Mollie) and
// their invoices.
package billing

// Tier is a paid plan.
type Tier struct {
	ID     string `json:"tier"`   // basic | pro
	Amount int    `json:"amount"` // cents per month
	// Currency of Amount.
	Currency string `json:"currency"`
}

// Tiers: the paid plans, cheapest first. Eurobase OÜ is not VAT
// registered: the price is the total.
var Tiers = []Tier{
	{ID: "basic", Amount: 2900, Currency: "EUR"},
	{ID: "pro", Amount: 5900, Currency: "EUR"},
}

// TierByID finds a tier.
func TierByID(id string) (Tier, bool) {
	for _, t := range Tiers {
		if t.ID == id {
			return t, true
		}
	}
	return Tier{}, false
}

// Mollie: the connection to Mollie for the venues' subscriptions (API key
// of the Eurobase OÜ account, the profile for this product).
type Mollie struct {
	Key string
}
