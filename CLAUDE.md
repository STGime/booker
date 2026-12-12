# booker — agent rules

Codename repo for a reservation SaaS: reservation book + embeddable booking widget for
leisure venues (bowling lanes, minigolf, party tables), later restaurants and POS.
Plan and use cases live in Notion ("… — Reservation SaaS (CentralPlanner rebuild) — Plan & Use Cases"). The product name is in `packages/brand/brand.json` only.
Pilot venue fixture: Schwarzlicht-Insel (Berlin).

## Non-negotiables

1. **Never hard-code the product name.** Read it from `packages/brand/brand.json`
   (Go: `packages/brand`, web: import the JSON). `scripts/check-brand.sh` runs in CI.
2. **No hard-coded UI text.** All user-facing strings go through translation files.
   English (`en`) is the default language; German (`de`) and French (`fr`, formal *vous*)
   must always be complete (tests enforce it). Venues choose their default language.
   French is behind the feature flag `LANG_FR=1` (off by default, off on staging and prod):
   API `engine.SetFrench`/`engine.Langs` (texts of all `engine.AllLangs` stay loaded and
   valid), web builds `VITE_LANG_FR=1` (admin/widget `lib`, site `LANGS`). Offer languages
   from `Langs`/`LANGS`, never a hard-coded list. Tests run with the flag on.
3. **24-hour time everywhere (Europe).** Show and accept times as `16:30` by default; 12-hour
   (AM/PM) only when the venue sets `timeFormat: "12h"`. Never use `<input type="time">` or
   locale-default time formatting (they follow the browser and show AM/PM in en-US): use
   `TimeInput.svelte` / `lib/time.js` in admin and `format.time()` in the widget.
   Dates likewise: never `<input type="date">` (mm/dd/yyyy in en-US); use
   `packages/dateinput/DateInput.svelte` (dd.mm.yyyy de, dd/mm/yyyy en and fr). `scripts/check-inputs.sh` runs in CI.
4. **TDD.** Write the test from the use case's acceptance criteria first. Every PR keeps
   `make check` green. The availability engine needs exhaustive table tests.
5. **One booking = one guest intent.** A package may need several resources (table +
   lanes) for several hours; it is booked all-or-nothing with one confirmation.
6. **Only show what is bookable.** Start times come from each resource type's slot grid
   (lanes: full hours; minigolf: 15 min). Never offer a time that would fail.
7. **EU-only data.** Backend data lives on Eurobase. LLM: Mistral via fal.ai (also in production,
   decided 2026-12-10) or Scaleway. Only the guest's wish (contact details removed by
   `assistant.Redact`), offers and free slots go to the model — never guest records or bookings. Payments: Mollie Connect,
   deposits go directly to the venue's own Mollie account.
8. Small PRs, few dependencies between tasks. Conventional commit messages.

## Layout

- `packages/brand` — brand.json + Go accessor (single source of truth for naming)
- `internal/engine` — pure availability engine (no I/O)
- `internal/booking` — booking service (holds, atomic multi-allocation)
- `internal/store` — storage interface, in-memory and Eurobase implementations
- `services/api` — Go HTTP API
- `apps/widget` — Svelte booking widget (custom element)
- `apps/admin` — admin UI

## Eurobase notes

- Shared-plan REST API: `https://<project>.eurobase.app/v1/...`, header `apikey: eb_sk_…`.
- Raw SQL endpoint is SELECT-only; DDL via `/v1/db/schema/tables/`.
- Tables need an RLS preset; we use `owner_access` with a nullable `user_id` column so only
  the service (secret key) can read/write.
- Primary keys and `unique` columns are enforced (fixed in Eurobase Dec 2026): a duplicate
  insert returns **409**. Tables created before the fix had no constraints and were
  recreated in newtek on 2026-12-06. If an older project still has such tables, recreate them.
- Keys do not prevent *time overlaps* and there are no transactions, so double booking is
  still guarded by the service: per-venue lock in-process and **verify after write — a
  writer that sees any conflicting active allocation rolls back** (safe across instances;
  two writers that see each other both back off). A Postgres store with exclusion
  constraints can replace this on a dedicated instance.
- List queries always order by `…,id.asc` and page until `count` rows are read.
- Never touch any Eurobase project other than the one configured in `EUROBASE_PROJECT`.

## Commands

- `make check` — vet, tests, brand check

## Running locally

```
STORE=memory SEED_FIXTURE=1 ADMIN_TOKEN=dev SIMULATE_PAYMENTS=1 go run ./services/api/cmd/api
# with French: LANG_FR=1 for the API and VITE_LANG_FR=1 for npm run dev/build
# against Eurobase (test project only):
STORE=eurobase EUROBASE_PROJECT=newtek EUROBASE_API_KEY=eb_sk_… SEED_FIXTURE=1 ADMIN_TOKEN=dev go run ./services/api/cmd/api
# store contract tests against Eurobase (throwaway tables, dropped after):
EUROBASE_TEST_PROJECT=newtek EUROBASE_API_KEY=eb_sk_… go test ./internal/store/
```
