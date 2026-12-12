// Ready-made looks for the booking widget: one click sets colours, corners,
// font and light/dark together; the venue can change details afterwards.
// "standard" is the widget's own default (an empty theme).
export const PRESETS = {
  standard: {},
  neon: { mode: 'dark', primary: '#ff2bd6', onPrimary: '#14061f', background: '#0b0614', text: '#f5f0ff', surface: '#170d27', line: '#2d1f45', radius: 12, font: 'rounded' },
  minimal: { primary: '#111111', onPrimary: '#ffffff', background: '#ffffff', text: '#111111', surface: '#f5f5f5', line: '#e5e5e5', radius: 2, font: 'system' },
  warm: { primary: '#c2410c', onPrimary: '#ffffff', background: '#fffaf5', text: '#2b1d14', surface: '#fbefe4', line: '#efdccb', radius: 10, font: 'serif' },
  kids: { primary: '#ff7a00', onPrimary: '#1f2a44', background: '#fffdf6', text: '#1f2a44', surface: '#fff2cc', line: '#ffe08a', radius: 20, font: 'rounded' },
  fresh: { primary: '#0c7a5c', onPrimary: '#ffffff', background: '#ffffff', text: '#0f2a22', surface: '#eef8f4', line: '#d3ebe2', radius: 14, font: 'system' },
  elegant: { mode: 'dark', primary: '#c8a96a', onPrimary: '#1a1712', background: '#15130f', text: '#f1ece2', surface: '#201d17', line: '#353026', radius: 4, font: 'serif' },
};

const KEYS = ['mode', 'primary', 'onPrimary', 'background', 'text', 'surface', 'line', 'radius', 'font'];

// The theme a preset gives (a fresh copy to put into the config).
export function presetTheme(id) {
  return { ...(PRESETS[id] || {}) };
}

// Which preset the theme is exactly, or '' when it has been changed.
export function presetOf(theme) {
  const norm = (th) => KEYS.map((k) => {
    const v = th?.[k];
    if (k === 'mode') return v === 'dark' ? 'dark' : '';
    if (k === 'font') return v && v !== 'system' ? v : '';
    return v === undefined || v === null ? '' : String(v).toLowerCase();
  }).join('|');
  const n = norm(theme);
  return Object.keys(PRESETS).find((id) => norm(PRESETS[id]) === n) || '';
}
