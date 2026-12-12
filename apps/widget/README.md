# Booking widget

Embeddable booking widget (Svelte 5, built as a custom element). The tag name comes
from `packages/brand/brand.json` (`widgetTag`), so it follows the product name.

## Embed

```html
<script src="https://<cdn>/widget.iife.js" defer></script>
<WIDGET_TAG api="https://api.<domain>" venue="schwarzlicht-insel" lang="de" theme="dark"></WIDGET_TAG>
```

(`WIDGET_TAG` is the value of `widgetTag` in `packages/brand/brand.json`.)

Attributes: `api`, `venue`, `lang` (`en` default, `de`; otherwise the venue default),
`offer` (preselect; ignored if it isn't among `offers`), `offers` (comma-separated
offer ids: only these are offered; unknown ids are ignored, none matching = all),
`theme` (`light` | `dark`; overrides the venue's mode), `booking` + `token` (open the
guest's manage view; normally the link `#booking=…&token=…&venue=…` does that),
`mode` (`button`: a "Book now" button in its place; `floating`: a button fixed at the
bottom right; either opens the widget in a popup), `label` (the button text; default:
the venue's own heading from Settings → Widget → Own texts, else "Book now").

The bundle is ASCII only (non-ASCII as `\u` escapes), so it also works on pages
without a UTF-8 charset.

## Theming

The venue sets its look in the admin (Settings → Widget look): mode, colours, corner
radius and font. The widget uses that as its default. The venue's colours apply only in
the venue's own mode: if a page forces the other mode with `theme`, that mode's defaults
are used.

A page can still override any value with CSS custom properties on the element or a
parent. These win over the venue's settings:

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
