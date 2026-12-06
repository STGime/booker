// Time of day for staff and guests. 24-hour time is the default (Europe);
// 12-hour (AM/PM) is a per-venue option. Values are minutes since midnight.

export function formatMinutes(min, fmt = '24h') {
  const m = ((min % 1440) + 1440) % 1440;
  const h = Math.floor(m / 60);
  const mm = String(m % 60).padStart(2, '0');
  if (fmt === '12h') return `${h % 12 || 12}:${mm} ${h < 12 ? 'AM' : 'PM'}`;
  return `${String(h).padStart(2, '0')}:${mm}`;
}

export function hourLabel(min, fmt = '24h') {
  const h = Math.floor((((min % 1440) + 1440) % 1440) / 60);
  if (fmt === '12h') return `${h % 12 || 12} ${h < 12 ? 'AM' : 'PM'}`;
  return `${String(h).padStart(2, '0')}:00`;
}

// Parses what staff type: "16:30", "16.30", "1630", "16", "24:00", and also
// "4pm", "4:30 PM", "11.45 a.m.". Returns minutes or null.
export function parseTime(input) {
  const s = String(input ?? '')
    .trim()
    .toLowerCase()
    .replace(/\s+/g, '')
    .replace(/([ap])\.?m\.?$/, '$1m')
    .replace(/\./g, ':');
  const m = s.match(/^(\d{1,2})(?::?(\d{2}))?(am|pm|a|p)?$/);
  if (!m) return null;
  let h = Number(m[1]);
  const min = m[2] === undefined ? 0 : Number(m[2]);
  if (m[2] === undefined && m[1].length > 2) return null;
  if (min > 59) return null;
  const suffix = m[3]?.[0];
  if (suffix) {
    if (h < 1 || h > 12) return null;
    if (suffix === 'a') h = h === 12 ? 0 : h;
    else h = h === 12 ? 12 : h + 12;
  } else if (h > 24 || (h === 24 && min > 0)) {
    return null;
  }
  return h * 60 + min;
}
