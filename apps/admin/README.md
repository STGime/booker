# Admin — day plan

Staff view of one day: every resource (lanes, tables, minigolf, laser) as a row on one
timeline with bookings, unpaid holds and blocks.

- Click a free spot → new staff booking prefilled with that resource type and time
  (phone / walk-in; same engine and rules as online, no deposit).
- **Block** → block one or many resources for a time range; overlapping bookings are shown
  before saving ("Block anyway" to override).
- Click a booking → details, confirm requests, cancel. Click a block → remove it.
- **Settings** tab — set up the venue without JSON:
  - general: name, time zone, default guest language
  - opening hours per weekday (several windows; closing before opening = next day), special
    days (closed / other hours), online booking pauses
  - resource types (start grid, unit, shared pool vs. exclusive) and resources (lanes,
    tables, minigolf capacity…)
  - offers/packages: names EN/DE, guests, durations, lead time, prices, deposit, request-only,
    and the parts each offer uses (fixed count or one per N guests, start offset, duration)
  - live validation through the API with translated explanations; Save is disabled while
    invalid; removing a resource with future bookings/blocks asks for confirmation
- English default, German complete (`src/i18n`). Installable as a PWA (manifest).
- Auto-refreshes every 30 s.

```
npm ci && npm run dev   # :5173, connect to the API URL with the ADMIN_TOKEN
npm run check           # i18n, tests, build
```

Auth is a single admin bearer token for the pilot; per-venue staff accounts and roles are
a follow-up (use case "Staff accounts, roles").
