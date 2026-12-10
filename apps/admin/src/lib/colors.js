// Resource-type colours for the day plan: a palette to pick from, and how
// a booking's bar is painted from the colours of the types it takes.

export const PALETTE = ['#3b82f6', '#2e9e5b', '#f0a33a', '#9b2c35', '#6d4bb8', '#35796b', '#ea580c', '#db2777', '#a5844a', '#475a63'];

const HEX = /^#[0-9a-fA-F]{6}$/;

// the distinct colours of a booking: its types in the venue's order, each
// type once; uncoloured types count as `fallback`. Empty when no type of
// the booking has a colour (the bar keeps its normal look).
export function bookingColors(typeIds, types, fallback) {
  const mine = new Set(typeIds);
  const ordered = types.filter((t) => mine.has(t.id));
  if (!ordered.some((t) => HEX.test(t.color || ''))) return [];
  const out = [];
  for (const t of ordered) {
    const c = HEX.test(t.color || '') ? t.color.toLowerCase() : fallback;
    if (!out.includes(c)) out.push(c);
  }
  return out;
}

// CSS background: one colour, or horizontal bands of equal height
export function barBackground(colors) {
  if (!colors.length) return '';
  if (colors.length === 1) return colors[0];
  const step = 100 / colors.length;
  const stops = colors.map((c, i) => `${c} ${(i * step).toFixed(2)}% ${((i + 1) * step).toFixed(2)}%`);
  return `linear-gradient(to bottom, ${stops.join(', ')})`;
}
