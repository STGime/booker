# Booking widget

Embeddable booking widget (Svelte 5, built as a custom element). The tag name comes
from `packages/brand/brand.json` (`widgetTag`), so it follows the product name.

## Embed

```html
<script src="https://<cdn>/widget.iife.js" defer></script>
<booker-booking api="https://api.<domain>" venue="schwarzlicht-insel" lang="de" theme="dark"></booker-booking>
```

(`booker-booking` is the current placeholder tag — use the value of `widgetTag`.)

Attributes: `api`, `venue`, `lang` (`en` default, `de`; otherwise the venue default),
`offer` (preselect), `theme` (`light` | `dark`).

## Theming

Set CSS custom properties on the element or a parent:

| Variable | Meaning |
|---|---|
| `--w-primary` / `--w-on-primary` | accent colour and text on it |
| `--w-bg`, `--w-fg`, `--w-muted`, `--w-line`, `--w-surface` | surfaces and text |
| `--w-radius` | corner radius |
| `--w-font` | font family |

## Develop

```
npm ci
npm run dev        # demo page at :5173, expects the API on :8080 (or ?api=…)
npm run check      # i18n completeness, tests, build
```

All UI text lives in `src/i18n/en.json` (default) and `src/i18n/de.json`; the check fails
on missing keys or mismatched placeholders.
