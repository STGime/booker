// The venue's theme (from its settings) as CSS variables (--v-*): defaults
// that CSS variables set by the page (--w-*) still win over.
export const FONTS = {
  system: "system-ui, -apple-system, 'Segoe UI', sans-serif",
  inherit: 'inherit',
  serif: "Georgia, 'Times New Roman', serif",
  rounded: "ui-rounded, 'SF Pro Rounded', 'Nunito', system-ui, sans-serif",
  mono: "ui-monospace, 'SFMono-Regular', Menlo, monospace",
};
const hex = (c) => (/^#[0-9a-fA-F]{6}$/.test(c || '') ? c : '');

// mode: the mode shown. The venue's colours were chosen for its own mode:
// if the page forces the other mode, that mode's defaults are used instead.
export function themeStyle(th = {}, mode = 'light') {
  const own = mode === (th.mode || 'light');
  const col = (c) => (own ? hex(c) : '');
  const vars = {
    '--v-primary': col(th.primary), '--v-on-primary': col(th.onPrimary), '--v-bg': col(th.background),
    '--v-fg': col(th.text), '--v-surface': col(th.surface), '--v-line': col(th.line),
    '--v-radius': Number.isInteger(th.radius) && th.radius >= 0 && th.radius <= 24 ? `${th.radius}px` : '',
    '--v-font': Object.hasOwn(FONTS, th.font || '') ? FONTS[th.font] : '',
  };
  return Object.entries(vars).filter(([, x]) => x).map(([k, x]) => `${k}: ${x}`).join('; ');
}
