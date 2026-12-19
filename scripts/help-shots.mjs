// Screenshots for the help guides (apps/site/src/lib/help.js), one per step
// where the app shows something, in English and German, from a local run
// with the pilot fixture. The yellow outline marks what the step talks about.
//
// Needs Playwright, a local API, the admin app and the widget script:
//   STORE=memory SEED_FIXTURE=1 ADMIN_TOKEN=dev PORT=8090 WIDGET_SCRIPT=http://localhost:5174/widget.js go run ./services/api/cmd/api
//   (cd apps/admin && npx vite --port 5173)
//   (cd apps/widget && npm run build && cd dist && cp widget.iife.js widget.js && python3 -m http.server 5174)
//   node scripts/help-shots.mjs <repo>      (from a folder where playwright is installed)
// Writes apps/site/static/help/<lang>/<guide>-<step>.webp and
// apps/site/src/lib/help-shots.json (which steps have a picture).
import { chromium } from 'playwright';
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';

const repo = process.argv[2] || process.cwd();
const API = 'http://localhost:8090';
const APP = 'http://localhost:5173';
const VENUE = 'schwarzlicht-insel';
const DAY = '2027-01-09';
const LANGS = (process.env.LANGS || 'en,de').split(',');
const labels = Object.fromEntries(LANGS.map((l) => [l, JSON.parse(readFileSync(join(repo, 'apps/admin/src/i18n', `${l}.json`), 'utf8'))]));
const out = join(repo, 'apps/site/static/help');

// ---- data: the venue as the guides describe it ----
async function api(method, path, body) {
  const r = await fetch(API + path, { method, headers: { Authorization: 'Bearer dev', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined });
  const t = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${t}`);
  return t ? JSON.parse(t) : null;
}
async function setup() {
  const c = await api('GET', `/v1/admin/venues/${VENUE}/config`);
  c.transfer = { holder: 'Schwarzlicht-Insel GmbH', iban: 'DE89370400440532013000', payWithinDays: 7 };
  c.contact = { street: 'Bowlingweg 2', zip: '10115', city: 'Berlin', phone: '+49 30 1234567', email: 'hallo@insel.example', website: 'https://insel.example' };
  c.description = { de: 'Schwarzlicht-Bowling, Minigolf und Kindergeburtstage in Berlin.', en: 'Blacklight bowling, minigolf and kids’ parties in Berlin.' };
  c.emails = { ...(c.emails || {}), staffTo: ['team@insel.example'], reminderHours: 24 };
  c.newsletter = { on: true };
  c.bookingPage = { on: true, imprint: 'Schwarzlicht-Insel GmbH\nBowlingweg 2, 10115 Berlin', privacy: 'Wir nutzen Ihre Daten nur für Ihre Buchung.' };
  for (const o of c.offers) {
    if (o.id === 'kids-party') o.price.transfer = true;
    if (o.id === 'bowling-table') o.requestOnly = true;
  }
  await api('PUT', `/v1/admin/venues/${VENUE}/config`, c);
  const book = (b) => api('POST', `/v1/venues/${VENUE}/bookings`, { date: DAY, lang: 'de', ...b });
  const at = (h) => `${DAY}T${String(h).padStart(2, '0')}:00:00+01:00`;
  const made = {};
  made.lena = await book({ offer: 'bowling', guests: 4, duration: 120, start: at(16), name: 'Lena Wagner', email: 'lena@example.com', phone: '+49 151 2345678' });
  made.max = await book({ offer: 'bowling', guests: 6, duration: 60, start: at(19), name: 'Max Schulz', email: 'max@example.com' });
  made.kids = await book({ offer: 'kids-party', guests: 9, duration: 120, start: at(14), name: 'Familie Krüger', email: 'krueger@example.com', selection: { categories: { kids: 8, adults: 1 } } });
  made.paid = await book({ offer: 'kids-party', guests: 7, duration: 120, start: at(16), name: 'Sofia Becker', email: 'sofia@example.com', selection: { categories: { kids: 6, adults: 1 } } });
  await api('POST', `/v1/admin/bookings/${made.paid.id}/transfer-received`);
  made.req = await book({ offer: 'bowling-table', guests: 8, duration: 120, start: at(20), name: 'Verein Kegelfreunde', email: 'verein@example.com' });
  return made;
}

// ---- shooting ----
const HL = `
  .__hl { outline: 3px solid #ffd23f !important; outline-offset: 3px; border-radius: 6px; box-shadow: 0 0 0 7px rgba(255, 210, 63, 0.35) !important; }
  button[data-label="Platform"], button[data-label="Plattform"], .who { visibility: hidden !important; }
  .askus, .ask-us { display: none !important; }
`;
const manifest = {};

async function main() {
  const made = await setup();
  const ref = made.lena.id.slice(0, 8).toUpperCase();
  const browser = await chromium.launch();
  for (const lang of LANGS) {
    const T = (k, vars = {}) => Object.entries(vars).reduce((s, [a, b]) => s.replaceAll(`{${a}}`, b), labels[lang][k] ?? k);
    const ctx = await browser.newContext({ viewport: { width: 960, height: 1000 }, deviceScaleFactor: 1.5, locale: lang === 'de' ? 'de-DE' : 'en-GB', timezoneId: 'Europe/Berlin' });
    const p = await ctx.newPage();
    p.setDefaultTimeout(6000);
    mkdirSync(join(out, lang), { recursive: true });
    manifest[lang] = {};

    const app = async (hash, signedIn = true) => {
      await p.goto(`${APP}/app/`);
      await p.evaluate(({ signedIn, lang, VENUE, DAY }) => {
        sessionStorage.clear();
        if (signedIn) {
          sessionStorage.setItem('admin.dev', 'dev');
          sessionStorage.setItem('admin.venue', VENUE);
          sessionStorage.setItem('admin.openDate', DAY);
        }
        sessionStorage.setItem('admin.lang', lang);
        sessionStorage.setItem('admin.api', 'http://localhost:8090');
        localStorage.setItem('admin.toured', '1');
      }, { signedIn, lang, VENUE, DAY });
      for (let i = 0; i < 3; i++) {
        await p.goto(`${APP}/app/#${hash}`);
        if (signedIn) await p.evaluate((DAY) => sessionStorage.setItem('admin.openDate', DAY), DAY);
        await p.reload();
        await p.waitForTimeout(1500);
        if (!signedIn || (await p.evaluate(() => location.hash)).startsWith(`#${hash}`)) break;
      }
      await p.addStyleTag({ content: HL });
      await p.addStyleTag({ content: HL });
    };
    const settings = (sub) => app(`settings/${sub}`);
    const text = (s, scope = p) => scope.getByText(s, { exact: false }).first();
    const btn = (s, scope = p) => scope.locator('button', { hasText: s }).first();
    const lbl = (s, scope = p) => scope.locator('label', { hasText: s.slice(0, 24) }).first();
    const card = (name) => p.locator('.card', { has: p.locator('h3.cardtitle', { hasText: name }) }).first();
    const up = (loc, sel) => loc.locator(`xpath=ancestor-or-self::${sel}[1]`);

    // shot: outline `hl`, picture the box around `area` (default: around hl)
    async function shot(guide, step, { hl = [], area, pad = 24, maxH = 760, top }) {
      if (process.env.ONLY && !process.env.ONLY.split(',').includes(guide)) return;
      const hls = [hl].flat().filter(Boolean);
      const areas = [area ?? hls].flat().filter(Boolean);
      try {
        await (top || hls[0] || areas[0]).scrollIntoViewIfNeeded();
        await p.evaluate(() => window.scrollBy(0, -120));
        for (const h of hls) await h.evaluate((e) => e.classList.add('__hl'));
        // the save bar only where the step is about saving
        const aboutSave = (await Promise.all(hls.map((h) => h.evaluate((e) => !!e.closest('.savebar'))))).some(Boolean);
        await p.evaluate((show) => document.querySelectorAll('.savebar').forEach((e) => (e.style.visibility = show ? '' : 'hidden')), aboutSave);
        await p.waitForTimeout(250);
        const boxes = [];
        for (const a of areas) { if (!(await a.count())) continue; const b = await a.boundingBox(); if (b) boxes.push(b); }
        for (const h of hls) { const b = await h.boundingBox(); if (b) boxes.push({ x: b.x - 8, y: b.y - 8, width: b.width + 16, height: b.height + 16 }); }
        const vp = p.viewportSize();
        let x = Math.max(0, Math.min(...boxes.map((b) => b.x)) - pad);
        let y = Math.max(0, Math.min(...boxes.map((b) => b.y)) - pad);
        if (top) { const t = await top.boundingBox(); if (t) y = Math.max(0, t.y - pad); }
        let x2 = Math.min(vp.width, Math.max(...boxes.map((b) => b.x + b.width)) + pad);
        let y2 = Math.min(vp.height, Math.max(...boxes.map((b) => b.y + b.height)) + pad);
        if (y2 - y > maxH) y2 = y + maxH;
        const file = join(out, lang, `${guide}-${step}`);
        await p.screenshot({ path: `${file}.png`, clip: { x, y, width: x2 - x, height: y2 - y } });
        execFileSync('python3', ['-c', `from PIL import Image; im=Image.open('${file}.png'); im.save('${file}.webp', 'WEBP', quality=80, method=6)`]);
        execFileSync('rm', [`${file}.png`]);
        (manifest[lang][guide] ||= []).push(step);
        for (const h of hls) await h.evaluate((e) => e.classList.remove('__hl'));
        console.log(lang, guide, step);
      } catch (e) {
        const counts = await Promise.all([...[hl].flat(), ...[area ?? []].flat()].filter(Boolean).map((l) => l.count().catch(() => -1)));
        console.log('SKIP', lang, guide, step, String(e).split('\n')[0], 'counts', counts.join(','), p.url());
      }
    }

    // first steps
    // (no picture of the sign-in: a local run has no sign-in set up)
    await app('day');
    await shot('first-steps', 2, { hl: p.locator('header nav').first() });
    await settings('privacy');
    await shot('first-steps', 3, { hl: btn(T('dpaAccept')), area: up(btn(T('dpaAccept')), 'section') });

    // general
    await settings('general');
    await shot('general', 1, { hl: p.locator('[role=tab]', { hasText: T('general') }), area: p.locator('[role=tablist]').first() });
    await shot('general', 2, { hl: [lbl(T('venueName')), lbl(T('defaultLang'))], area: up(lbl(T('venueName')), 'section') });
    await shot('general', 3, { hl: text(T('openingHours')), area: up(p.locator('h3', { hasText: T('openingHours') }), 'section') });
    await shot('general', 4, { hl: btn(T('addSpecialDay')), area: up(btn(T('addSpecialDay')), 'section') });
    await shot('general', 5, { area: up(p.locator('h3', { hasText: T('venueContact') }), 'section') });
    await lbl(T('venueName')).locator('input').fill('Schwarzlicht-Insel Berlin');
    await shot('general', 6, { hl: btn(T('saveSettings')), pad: 40 });

    // resources
    await settings('resources');
    await shot('resources', 1, { hl: p.locator('[role=tab]', { hasText: T('resources') }), area: [p.locator('[role=tablist]').first(), card(T('resources') && 'Bowling')] , maxH: 520 });
    await shot('resources', 2, { hl: btn(T('addType')), pad: 60 });
    const lanes = card(lang === 'de' ? 'Bowlingbahn' : 'Bowling lane');
    await shot('resources', 3, { hl: [lbl(T('startEvery'), lanes), lbl(T('unit'), lanes)], area: lanes.locator('.grid3') });
    const golf = card(lang === 'de' ? 'Schwarzlicht-Minigolf' : 'Blacklight minigolf');
    await shot('resources', 4, { hl: lbl(T('pool'), golf), area: golf });
    await shot('resources', 5, { hl: btn('+ ' + T('addResource', { type: lang === 'de' ? 'Bowlingbahn' : 'Bowling lane' }), lanes), area: lanes.locator('.chips').first() });
    await shot('resources', 6, { hl: lanes.locator('.colors'), area: lanes.locator('.colors') });

    // offers
    await settings('offers');
    const bowl = card('Bowling');
    await shot('offers', 1, { hl: btn('+ ' + T('addOffer')), pad: 60 });
    await shot('offers', 2, { hl: [lbl(T('nameEn'), bowl), lbl(T('nameDe'), bowl)], area: bowl.locator('.grid3') });
    await shot('offers', 3, { hl: bowl.locator('.field', { hasText: T('parts') }), area: bowl.locator('.field', { hasText: T('parts') }) });
    await shot('offers', 4, { hl: [bowl.locator('.field', { hasText: T('durations') }), lbl(T('minGuests'), bowl), lbl(T('maxGuests'), bowl)], area: [bowl.locator('.grid3'), bowl.locator('.field', { hasText: T('durations') })] });
    await shot('offers', 5, { hl: [lbl(T('pricePerPerson'), bowl), lbl(T('pricePerBooking'), bowl)], area: bowl.locator('.grid3') });
    await shot('offers', 6, { hl: bowl.locator('.field', { hasText: T('policy') }) });
    await shot('offers', 7, { hl: bowl.locator('.picture, .pic, label', { hasText: T('offerPhoto') }).first(), area: bowl.locator('h3.cardtitle') , pad: 30, maxH: 300 });

    // packages: the kids' party
    const party = card(lang === 'de' ? 'Kindergeburtstag' : 'Kids');
    await shot('packages', 1, { hl: btn('+ ' + T('addOffer')), pad: 60 });
    const parts = party.locator('.field', { hasText: T('parts') });
    await shot('packages', 2, { hl: parts.locator('.part').first(), area: parts });
    await shot('packages', 3, { hl: btn('+ ' + T('addPart'), party), area: parts });
    await shot('packages', 4, { hl: [lbl(T('offset'), parts), lbl(T('partDuration'), parts)], area: parts });
    await shot('packages', 5, { hl: [party.locator('.field', { hasText: T('durations') }), lbl(T('minGuests'), party), lbl(T('maxGuests'), party)], area: [party.locator('.grid3'), party.locator('.field', { hasText: T('durations') })] });

    // prices
    await shot('prices', 1, { hl: party.locator('.field', { hasText: T('guestCategories') }) });
    await shot('prices', 2, { hl: party.locator('.field', { hasText: T('addOns') }) });
    await shot('prices', 3, { hl: lbl(T('depositEur'), party), area: party.locator('.grid3') });

    // widget
    await settings('widget');
    const guide = p.locator('section.guide');
    await shot('widget', 1, { hl: guide.locator('h3').first(), area: guide.locator('h3').first(), pad: 40, maxH: 200 });
    await shot('widget', 2, { hl: guide.locator('.offers'), area: guide.locator('li').nth(0) });
    await shot('widget', 3, { hl: guide.locator('.showas'), area: guide.locator('li').nth(1) });
    await shot('widget', 4, { hl: btn(T('copyCode'), guide), area: guide.locator('li').nth(2) });
    await shot('widget', 5, { hl: guide.locator('details').first(), area: guide.locator('li').nth(3) });

    // widget look
    const look = up(p.locator('h3', { hasText: T('widgetLook') }), 'section');
    await shot('widget-look', 1, { hl: look.locator('.presets'), area: look.locator('.presets') });
    await shot('widget-look', 2, { hl: lbl(T('themeMode'), look) });
    await shot('widget-look', 3, { hl: lbl(T('themeColor_primary'), look), area: lbl(T('themeColor_primary'), look), pad: 60 });
    await shot('widget-look', 4, { hl: text(T('widgetLogo'), look), pad: 50 });
    await shot('widget-look', 5, { hl: text(T('ownTexts'), look), pad: 50 });
    await shot('widget-look', 6, { hl: p.locator('.look-preview'), maxH: 900 });
    // packages 6 / prices 4: the package in the preview
    await p.locator('.look-preview button.offer', { hasText: lang === 'de' ? 'Kindergeburtstag' : 'Kids' }).first().click().catch(() => {});
    await p.waitForTimeout(800);
    await shot('packages', 6, { hl: p.locator('.look-preview'), maxH: 900 });
    await shot('prices', 4, { hl: p.locator('.look-preview'), maxH: 900 });

    // booking page
    const bp = p.locator('section.bp');
    await shot('booking-page', 1, { hl: lbl(T('bookingPageOn'), bp), area: bp, maxH: 360 });
    await shot('booking-page', 2, { hl: [lbl(T('bookingPageImprint'), bp), lbl(T('bookingPagePrivacy'), bp)], area: bp });
    await lbl(T('bookingPageImprint'), bp).locator('textarea').fill('Schwarzlicht-Insel GmbH\nBowlingweg 2, 10115 Berlin\nHRB 12345 B');
    await shot('booking-page', 3, { hl: btn(T('saveSettings')), pad: 40 });
    await shot('booking-page', 5, { hl: btn(T('bookingPageCopy'), bp), area: bp.locator('.link').first(), pad: 30 });
    await p.goto(`${API}/book/${VENUE}?lang=${lang}`);
    await p.waitForTimeout(2000);
    await shot('booking-page', 4, { area: p.locator('main'), maxH: 900, pad: 0 });

    // free text
    await settings('widget');
    const ai = up(p.locator('h3', { hasText: T('assistantTitle') }), 'section');
    await shot('free-text', 1, { hl: lbl(T('assistantOn'), ai), area: ai });
    await shot('free-text', 2, { hl: lbl(T('assistantMax'), ai), area: ai });

    // guests' newsletter
    const nl = up(p.locator('h3', { hasText: T('newsletterTitle') }), 'section');

    // deposits
    await settings('offers');
    await shot('deposits', 1, { hl: lbl(T('depositEur'), card(lang === 'de' ? 'Kindergeburtstag' : 'Kids')), area: card(lang === 'de' ? 'Kindergeburtstag' : 'Kids').locator('.grid3') });
    await settings('general');
    const tr = up(p.locator('h3', { hasText: T('transferTitle') }), 'section');
    await shot('deposits', 2, { hl: [lbl(T('transferHolder'), tr), lbl(T('transferIban'), tr)], area: tr });

    // day plan
    await app('day');
    const bar = (name) => p.locator('button.bar', { hasText: name }).first();
    await shot('day-plan', 1, { hl: p.locator('.pagebar .nav').first(), area: p.locator('.pagebar').first(), pad: 10 });
    await bar('Krüger').click();
    await p.waitForTimeout(800);
    await shot('deposits', 3, { hl: btn(T('transferReceived')), area: p.locator('aside.panel'), maxH: 900 });
    await p.keyboard.press('Escape');
    await app('day');
    await bar('Becker').click();
    await p.waitForTimeout(800);
    await shot('deposits', 6, { hl: p.locator('aside.panel .pill.dep'), area: p.locator('aside.panel h2, aside.panel .pill').first(), pad: 40, maxH: 260 });
    await app('day');
    await shot('day-plan', 2, { hl: btn(T('newBooking')), area: [btn(T('newBooking')), p.locator('.timeline').first()], maxH: 560 });
    await btn(T('newBooking')).click();
    await p.waitForTimeout(700);
    const rep = lbl(T('repeat'), p.locator('aside.panel'));
    await rep.locator('select').selectOption({ index: 2 }).catch(() => {});
    await p.waitForTimeout(500);
    // the repeat settings: from "Repeat" down, whatever is above is cut
    const repBox = rep.locator('xpath=..');
    const endsBox = repBox.locator('xpath=following-sibling::div[1]');
    await btn(T('checkDates'), p.locator('aside.panel')).click().catch(() => {});
    await p.waitForTimeout(800);
    await shot('day-plan', 7, { hl: [repBox, endsBox], area: [repBox, endsBox, p.locator('aside.panel ul.occ')], top: rep, pad: 30, maxH: 560 });
    await app('day');
    await bar('Wagner').click();
    await p.waitForTimeout(800);
    await shot('day-plan', 3, { hl: p.locator('aside.panel dl'), area: p.locator('aside.panel'), maxH: 900 });
    await shot('day-plan', 4, { hl: btn(T('changeBooking')), area: p.locator('aside.panel .buttons').last(), pad: 30 });
    await app('day');
    await bar('Kegelfreunde').click();
    await p.waitForTimeout(800);
    await shot('day-plan', 5, { hl: btn(T('confirmRequest')), area: p.locator('aside.panel'), maxH: 900 });
    await app('day');
    await btn(T('block')).click();
    await p.waitForTimeout(700);
    await shot('day-plan', 6, { area: p.locator('aside.panel'), maxH: 900 });

    // phone: quick check and booking number
    await app('day');
    const qc = p.locator('section.qc');
    await shot('phone', 1, { hl: qc.locator('select.offer'), area: qc });
    await qc.locator('input[type=number]').first().fill('6');
    const startIn = qc.locator('label', { hasText: T('start') }).locator('input').first();
    await startIn.fill('16:00');
    await startIn.press('Tab');
    await p.waitForTimeout(300);
    await shot('phone', 2, { hl: qc.locator('form.fields'), area: qc });
    await p.waitForTimeout(1200);
    await shot('phone', 3, { hl: qc.locator('.answer'), area: qc });
    await shot('phone', 4, { hl: btn(T('qcBook'), qc), area: qc });
    await qc.locator('form.ref input').fill(ref);
    await qc.locator('form.ref button').click();
    await p.waitForTimeout(1000);
    await shot('phone', 5, { hl: [qc.locator('form.ref'), p.locator('aside.panel dd.ref')], area: [qc, p.locator('aside.panel dl')], maxH: 900 });

    // guests
    await p.setViewportSize({ width: 1280, height: 1000 });
    await app('day');
    await p.locator('[data-tour="guests"]').click();
    await p.waitForTimeout(1200);
    const search = p.getByPlaceholder(T('searchGuests')).first();
    await shot('guests', 1, { hl: search, area: [search, p.locator('table').first()], maxH: 520 });
    await search.fill('Wagner');
    await p.waitForTimeout(800);
    await p.getByText('Lena Wagner').first().click().catch(() => {});
    await p.waitForTimeout(800);
    await shot('guests', 2, { area: p.locator('.guest, .detail, aside').last(), maxH: 800 });
    await shot('guests', 3, { hl: lbl(T('guestNote')).or(text(T('guestNote'))).first(), pad: 60 });
    await p.setViewportSize({ width: 960, height: 1000 });
    await settings('widget');
    await shot('guests', 4, { hl: lbl(T('newsletterOn'), nl), area: nl });

    // emails
    await settings('emails');
    await shot('emails', 1, { hl: lbl(T('staffTo')), area: up(lbl(T('staffTo')), 'section') });
    await shot('emails', 2, { hl: lbl(T('reminderHours')), area: up(lbl(T('reminderHours')), 'section') });
    const kind = p.locator('button.kind').first();
    await kind.click().catch(() => {});
    await p.waitForTimeout(800);
    await shot('emails', 3, { hl: lbl(T('emailBody')), area: up(lbl(T('emailBody')), 'section'), maxH: 900 });
    await lbl(T('reminderHours')).locator('input').fill('48');
    await shot('emails', 4, { hl: btn(T('saveSettings')), pad: 40 });

    // team
    await app('team');
    await shot('team', 1, { hl: p.locator('header nav button', { hasText: T('team') }), area: p.locator('header nav').first() });
    const inv = up(text(T('inviteTitle')), 'section');
    await shot('team', 2, { hl: btn(T('addMember'), inv), area: inv });
    await shot('team', 3, { hl: inv.locator('select, [role=radiogroup], fieldset').first(), area: inv });

    // import
    // with the example exports from the switch page (scripts/cp-demo-data.py).
    // Run one language at a time, on a fresh API: a second run finds
    // everything already imported.
    if (!process.env.ONLY || process.env.ONLY.split(',').includes('import')) {
      const sample = (f) => join(repo, 'apps/site/static/switch', f);
      await p.setViewportSize({ width: 960, height: 1400 });
      await app('guests');
      await shot('import', 3, { hl: btn(T('importGuests')), area: [btn(T('importGuests')), p.locator('table').first()], maxH: 360 });
      await btn(T('importGuests')).click();
      const side = p.locator('aside.detail');
      await side.locator('input[type=file]').setInputFiles(sample('centralplanner-kontakte-beispiel.xlsx'));
      await side.locator('button.primary:not([disabled])').waitFor();
      await shot('import', 4, { hl: side.locator('ul').first(), area: side, maxH: 1300 });
      await side.locator('button.primary').click();
      await side.locator('.msg').waitFor();
      await shot('import', 5, { hl: side.locator('.msg'), area: side, maxH: 400 });
      await side.locator('button.primary').click();
      await p.waitForTimeout(800);
      await shot('import', 6, { area: p.locator('table').first(), maxH: 900 });

      await settings('import');
      const sec = up(p.locator('h3', { hasText: T('bookImportTitle') }), 'section');
      await sec.locator('input[type=file]').setInputFiles(sample('centralplanner-buchungen-beispiel.xlsx'));
      await sec.locator('table.map').first().waitFor();
      await shot('import', 7, { hl: sec.locator('input[type=file]'), area: [sec.locator('h3'), sec.locator('table.map').first()], maxH: 600 });
      const party = p.getByLabel(T('offerFor', { name: 'Partyraum' }));
      await party.selectOption('kids-party');
      await sec.locator('table.map').first().evaluate((e) => e.scrollIntoView({ block: 'start' }));
      await shot('import', 8, { hl: [party, sec.locator('table.map').nth(1)], area: [sec.locator('table.map').first(), sec.locator('table.map').nth(1)], maxH: 1300 });
      await btn(T('bookImportCheck'), sec).click();
      await sec.locator('ul.sum').waitFor();
      await sec.locator('ul.sum').evaluate((e) => e.scrollIntoView({ block: 'start' }));
      await shot('import', 9, { hl: sec.locator('ul.sum'), area: [sec.locator('ul.sum'), sec.locator('.buttons').last()], top: sec.locator('ul.sum'), maxH: 1300 });
      await sec.locator('button.primary').click();
      await sec.locator('.msg').waitFor();
      await shot('import', 10, { hl: sec.locator('.msg'), area: sec.locator('.msg'), pad: 40, maxH: 300 });
      await app('day');
      await shot('import', 11, { area: p.locator('.timeline').first(), pad: 10, maxH: 1300 });
      await p.setViewportSize({ width: 960, height: 1000 });
    }

    await ctx.close();
  }
  await browser.close();
  for (const l of LANGS) for (const g of Object.keys(manifest[l])) manifest[l][g].sort((a, b) => a - b);
  // ONLY=a,b redoes some guides: keep the others' pictures in the list
  const mf = join(repo, 'apps/site/src/lib/help-shots.json');
  if (process.env.ONLY) {
    const old = JSON.parse(readFileSync(mf, 'utf8'));
    const only = process.env.ONLY.split(',');
    for (const l of Object.keys(old)) {
      for (const g of Object.keys(old[l])) if (!only.includes(g) || !LANGS.includes(l)) (manifest[l] ||= {})[g] = old[l][g];
    }
  }
  writeFileSync(mf, JSON.stringify(manifest, null, 1) + '\n');
}

main().catch((e) => { console.error(e); process.exit(1); });
