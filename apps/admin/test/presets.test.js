import { describe, it, expect } from 'vitest';
import { PRESETS, presetTheme, presetOf } from '../src/lib/presets.js';

const FONTS = ['system', 'inherit', 'serif', 'rounded', 'mono']; // engine.ThemeFonts
const hex = /^#[0-9a-f]{6}$/i;

// relative luminance contrast (WCAG)
const lum = (h) => {
  const c = [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
};
const contrast = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };

describe('widget style presets', () => {
  it('are valid themes the API accepts', () => {
    for (const [id, p] of Object.entries(PRESETS)) {
      for (const k of ['primary', 'onPrimary', 'background', 'text', 'surface', 'line']) if (p[k] !== undefined) expect(p[k], `${id}.${k}`).toMatch(hex);
      if (p.radius !== undefined) expect(p.radius >= 0 && p.radius <= 24).toBe(true);
      if (p.font) expect(FONTS).toContain(p.font);
      if (p.mode) expect(['light', 'dark']).toContain(p.mode);
    }
  });
  it('are readable: text on background and button text on the button (WCAG AA)', () => {
    for (const [id, p] of Object.entries(PRESETS)) {
      if (!p.primary) continue;
      expect(contrast(p.text, p.background), `${id} text`).toBeGreaterThanOrEqual(4.5);
      expect(contrast(p.onPrimary, p.primary), `${id} button`).toBeGreaterThanOrEqual(4.5);
    }
  });
  it('gives a copy and recognises a theme', () => {
    const th = presetTheme('neon');
    th.primary = '#000000';
    expect(PRESETS.neon.primary).toBe('#ff2bd6');
    expect(presetOf(presetTheme('warm'))).toBe('warm');
    expect(presetOf({ ...presetTheme('warm'), primary: '#C2410C' })).toBe('warm');
    expect(presetOf({})).toBe('standard');
    expect(presetOf({ mode: '' })).toBe('standard');
    expect(presetOf(th)).toBe('');
  });
});
