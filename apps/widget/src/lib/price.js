// Prices by time: the offer's price of a quote made without a start time
// (no add-ons, no time price), and the discount of a cheaper start time.

export function plainPrice(quote) {
  if (!quote?.lines) return 0;
  return quote.lines.filter((l) => l.kind !== 'addon' && l.kind !== 'time').reduce((sum, l) => sum + l.amount, 0);
}

// timeOff: whole percent a start time is cheaper (slot.price is its offer
// price without add-ons), 0 when it isn't.
export function timeOff(quote, slot) {
  const plain = plainPrice(quote);
  if (plain <= 0 || !(slot?.price < plain)) return 0;
  return Math.round(((plain - slot.price) * 100) / plain);
}
