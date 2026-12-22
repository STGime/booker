import { describe, it, expect } from 'vitest';
import { plainPrice, timeOff } from '../src/lib/price.js';

// A start time that is cheaper by the venue's price by time shows its
// discount (−20 %) next to the time; dearer times show nothing extra.
describe('prices by time in the widget', () => {
  const quote = { total: 5800, lines: [
    { kind: 'booking', amount: 3000 }, { kind: 'person', amount: 2000 }, { kind: 'addon', amount: 800 },
  ] };
  it('the offer price without add-ons and without a time price', () => {
    expect(plainPrice(quote)).toBe(5000);
    expect(plainPrice({ ...quote, lines: [...quote.lines, { kind: 'time', amount: -1000 }] })).toBe(5000);
    expect(plainPrice(null)).toBe(0);
  });
  it('a cheaper start shows its discount in whole percent', () => {
    expect(timeOff(quote, { price: 4000 })).toBe(20);
    expect(timeOff(quote, { price: 3333 })).toBe(33);
  });
  it('the normal price, a dearer one or no quote: nothing', () => {
    expect(timeOff(quote, { price: 5000 })).toBe(0);
    expect(timeOff(quote, { price: 7000 })).toBe(0);
    expect(timeOff(null, { price: 4000 })).toBe(0);
    expect(timeOff({ lines: [] }, { price: 0 })).toBe(0);
  });
});
