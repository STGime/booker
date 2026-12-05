# Admin — day plan

Staff view of one day: every resource (lanes, tables, minigolf, laser) as a row on one
timeline with bookings, unpaid holds and blocks.

- Click a free spot → new staff booking prefilled with that resource type and time
  (phone / walk-in; same engine and rules as online, no deposit).
- **Block** → block one or many resources for a time range; overlapping bookings are shown
  before saving ("Block anyway" to override).
- Click a booking → details, confirm requests, cancel. Click a block → remove it.
- English default, German complete (`src/i18n`). Installable as a PWA (manifest).
- Auto-refreshes every 30 s.

```
npm ci && npm run dev   # :5173, connect to the API URL with the ADMIN_TOKEN
npm run check           # i18n, tests, build
```

Auth is a single admin bearer token for the pilot; per-venue staff accounts and roles are
a follow-up (use case "Staff accounts, roles").
