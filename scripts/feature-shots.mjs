// Screenshots for the features page (/features, /de/funktionen): one or two
// per group, from a local run with the pilot fixture plus the example
// CentralPlanner exports of the switch page, on Saturday 16 January 2027.
// No outlines: these show the product as a guest or the team sees it.
//
// Needs Playwright, a local API, the admin app and the widget script, as
// scripts/help-shots.mjs describes, and a page that shows the widget:
//   apps/widget/dist/demo.html (made by this script) served on :5174
// The free-text shot asks the staging API (the assistant is off locally);
// it only searches, nothing is booked there. Skipped with NO_STAGING=1.
//
// Run one language per fresh API (the data is created each run):
//   LANGS=en node scripts/feature-shots.mjs <repo>
// Writes apps/site/static/features/<lang>/<id>.webp and
// apps/site/src/lib/feature-shots.json (which ids exist per language).
import { chromium } from 'playwright';
import { readFileSync, writeFileSync, mkdirSync, existsSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { join } from 'node:path';

const repo = process.argv[2] || process.cwd();
const API = 'http://localhost:8090';
const APP = 'http://localhost:5173';
const WIDGET = 'http://localhost:5174';
const VENUE = 'schwarzlicht-insel';
const DAY = '2027-01-16';
const LANGS = (process.env.LANGS || 'en').split(',');
const brand = JSON.parse(readFileSync(join(repo, 'packages/brand/brand.json'), 'utf8'));
const STAGING = process.env.STAGING_API || `https://staging.${brand.domain}`;
const labels = Object.fromEntries(LANGS.map((l) => [l, JSON.parse(readFileSync(join(repo, 'apps/admin/src/i18n', `${l}.json`), 'utf8'))]));
const out = join(repo, 'apps/site/static/features');
const manifestFile = join(repo, 'apps/site/src/lib/feature-shots.json');

async function api(method, path, body, form) {
  const r = await fetch(API + path, { method, headers: { Authorization: 'Bearer dev', ...(form ? {} : { 'Content-Type': 'application/json' }) }, body: form || (body ? JSON.stringify(body) : undefined) });
  const t = await r.text();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${t}`);
  return t ? JSON.parse(t) : null;
}
const file = (name) => new Blob([readFileSync(join(repo, 'apps/site/static/switch', name))]);

// the venue on a busy Saturday
async function setup(lang) {
  const c = await api('GET', `/v1/admin/venues/${VENUE}/config`);
  c.defaultLang = lang; // the email preview is in the venue's language
  await api('PUT', `/v1/admin/venues/${VENUE}/config`, c);
  const g = new FormData();
  g.append('file', file('centralplanner-kontakte-beispiel.xlsx'), 'kontakte.xlsx');
  await api('POST', `/v1/admin/venues/${VENUE}/guests/import`, null, g);
  const tables = Object.fromEntries([1, 2, 3, 4, 5, 6].map((n) => [`Bahn ${n}`, `lane-${n}`]).concat([[`Tisch 1`, 'table-1'], [`Tisch 2`, 'table-2']]));
  const b = new FormData();
  b.append('file', file('centralplanner-buchungen-beispiel.xlsx'), 'buchungen.xlsx');
  b.append('mapping', JSON.stringify({ areas: { Bowling: 'bowling', Minigolf: 'minigolf', Partyraum: 'kids-party' }, tables }));
  await api('POST', `/v1/admin/venues/${VENUE}/bookings/import`, null, b);
  const at = (hm) => `${DAY}T${hm}:00+01:00`;
  const book = (x) => api('POST', `/v1/venues/${VENUE}/bookings`, { date: DAY, lang, ...x }).catch((e) => console.log('book', x.name, String(e).slice(0, 120)));
  await book({ offer: 'kids-party', guests: 10, duration: 120, start: at('12:00'), name: 'Familie Yilmaz', email: 'yilmaz@example.com', selection: { categories: { kids: 8, adults: 2 } } });
  await book({ offer: 'bowling', guests: 5, duration: 120, start: at('13:00'), name: 'Lena Wagner', email: 'lena@example.com' });
  await book({ offer: 'olympic-trio', guests: 6, duration: 120, start: at('15:00'), name: 'Team Nordlicht', email: 'nordlicht@example.com' });
  await book({ offer: 'bowling', guests: 8, duration: 60, start: at('17:00'), name: 'Max Schulz', email: 'max@example.com' });
  await book({ offer: 'bowling', guests: 4, duration: 180, start: at('19:00'), name: 'Paul Neumann', email: 'paul@example.com' });
  for (const [hm, n, name] of [['14:00', 18, 'Klasse 6b'], ['14:30', 20, 'Hortgruppe Sonnenschein'], ['15:30', 14, 'Geburtstag Mila'], ['16:15', 10, 'Familie Arslan']]) {
    await book({ offer: 'minigolf', guests: n, duration: 45, start: at(hm), name, email: `${name.split(' ')[1].toLowerCase()}@example.com` });
  }
  await api('POST', `/v1/admin/venues/${VENUE}/blocks`, { resource_ids: ['lane-6'], start: at('11:00'), end: at('14:00'), reason: lang === 'de' ? 'Wartung Pinsetter' : 'Pinsetter maintenance', force: true });
}

async function main() {
  const tag = brand.widgetTag;
  writeFileSync(join(repo, 'apps/widget/dist/demo.html'), `<!doctype html><html><head><meta charset="utf-8"><style>body{margin:0;padding:20px;background:#fff;font-family:system-ui}</style></head><body><script>
const q=new URLSearchParams(location.search);const w=document.createElement('${tag}');
for (const k of ['api','lang','offers','theme']) if (q.get(k)) w.setAttribute(k,q.get(k));
if (!q.get('api')) w.setAttribute('api','${API}'); w.setAttribute('venue','${VENUE}'); document.body.append(w);
</script><script src="/widget.js"></script></body></html>`);
  const browser = await chromium.launch();
  const manifest = existsSync(manifestFile) ? JSON.parse(readFileSync(manifestFile, 'utf8')) : {};
  for (const lang of LANGS) {
    await setup(lang);
    const T = (k) => labels[lang][k] ?? k;
    const de = lang === 'de';
    mkdirSync(join(out, lang), { recursive: true });
    manifest[lang] = [];
    const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 1.5, locale: de ? 'de-DE' : 'en-GB', timezoneId: 'Europe/Berlin' });
    const p = await ctx.newPage();
    p.setDefaultTimeout(8000);

    async function save(id, clip) {
      const f = join(out, lang, id);
      await p.screenshot({ path: `${f}.png`, clip });
      execFileSync('python3', ['-c', `from PIL import Image; im=Image.open('${f}.png'); im.save('${f}.webp', 'WEBP', quality=82, method=6)`]);
      execFileSync('rm', [`${f}.png`]);
      manifest[lang].push(id);
      console.log(lang, id);
    }
    // the box around the locators, inside the viewport
    async function shot(id, locs, { pad = 0, maxH = 1100 } = {}) {
      try {
        const boxes = [];
        for (const l of [locs].flat()) { const bb = await l.boundingBox(); if (bb) boxes.push(bb); }
        const vp = p.viewportSize();
        const x = Math.max(0, Math.min(...boxes.map((b) => b.x)) - pad);
        const y = Math.max(0, Math.min(...boxes.map((b) => b.y)) - pad);
        const x2 = Math.min(vp.width, Math.max(...boxes.map((b) => b.x + b.width)) + pad);
        const y2 = Math.min(vp.height, Math.max(...boxes.map((b) => b.y + b.height)) + pad, y + maxH);
        await save(id, { x, y, width: x2 - x, height: y2 - y });
      } catch (e) {
        console.log('SKIP', lang, id, String(e).split('\n')[0]);
      }
    }
    const widget = async (q = '') => {
      await p.setViewportSize({ width: 560, height: 1500 });
      await p.goto(`${WIDGET}/demo.html?lang=${lang}${q}`);
      await p.locator(`${tag} h2, ${tag} button`).first().waitFor();
      await p.waitForTimeout(800);
    };
    const setDate = async (d) => {
      const di = p.getByRole('textbox', { name: de ? 'Datum' : 'Date' }).first();
      await di.fill(d);
      await di.press('Enter');
      await p.waitForTimeout(1200);
    };
    // the + button next to a label (Kids, Adults, People, an extra)
    const stepper = (name) => p.getByText(name).first().locator("xpath=ancestor::*[.//button[normalize-space()='+']][1]").locator('button', { hasText: '+' }).first();
    const box = () => p.locator(`${tag} > *`).first();

    // 1 online booking: a kids' party with children, adults and an extra
    try {
      await widget();
      await p.getByText(de ? 'Kindergeburtstag: Tisch' : 'Kids\' party').first().click();
      await p.waitForTimeout(400);
      for (let i = 0; i < 2; i++) await stepper(de ? 'Kinder ·' : 'Kids ·').click();
      for (let i = 0; i < 2; i++) await stepper(de ? 'Erwachsene ·' : 'Adults ·').click();
      await p.locator(`${tag} button`, { hasText: de ? /^2 Std\.$/ : /^2 h$/ }).first().click().catch(() => {});
      await stepper(de ? 'Snackteller' : 'Snack platter').click();
      await setDate(de ? '16.01.2027' : '16/01/2027');
      await p.locator(`${tag} h2, ${tag} h3`).first().click();
      await p.waitForTimeout(400);
      await shot('booking-1', box());
    } catch (e) { console.log('SKIP booking-1', String(e).split('\n')[0]); }

    // 2 only times that work: minigolf every 15 minutes, full ones left out
    try {
      await widget('&theme=dark');
      await p.getByText(de ? 'Schwarzlicht-Minigolf' : 'Blacklight minigolf').first().click();
      await p.waitForTimeout(300);
      for (let i = 0; i < 4; i++) await stepper(de ? 'Personen' : /^(People|Guests)$/).click();
      await setDate(de ? '16.01.2027' : '16/01/2027');
      await p.locator(`${tag} button`, { hasText: de ? 'Weitere Zeiten' : 'More times' }).first().click().catch(() => {});
      await p.locator(`${tag} h2, ${tag} h3`).first().click();
      await p.waitForTimeout(500);
      await shot('booking-2', box(), { maxH: 1400 });
    } catch (e) { console.log('SKIP booking-2', String(e).split('\n')[0]); }

    // admin
    const app = async (hash) => {
      await p.setViewportSize({ width: 1280, height: 900 });
      await p.goto(`${APP}/app/`);
      await p.evaluate(({ lang, VENUE, DAY }) => {
        sessionStorage.clear();
        sessionStorage.setItem('admin.dev', 'dev');
        sessionStorage.setItem('admin.venue', VENUE);
        sessionStorage.setItem('admin.openDate', DAY);
        sessionStorage.setItem('admin.lang', lang);
        sessionStorage.setItem('admin.api', 'http://localhost:8090');
        localStorage.setItem('admin.toured', '1');
      }, { lang, VENUE, DAY });
      for (let i = 0; i < 3; i++) {
        await p.goto(`${APP}/app/#${hash}`);
        await p.evaluate((DAY) => sessionStorage.setItem('admin.openDate', DAY), DAY);
        await p.reload();
        await p.waitForTimeout(1500);
        if ((await p.evaluate(() => location.hash)).startsWith(`#${hash}`)) break;
      }
      await p.addStyleTag({ content: 'button[data-label="Platform"], button[data-label="Plattform"], .who { visibility: hidden !important; } .askus, .ask-us { display: none !important; }' });
    };

    // 3 the day plan of a busy Saturday, with a lane blocked for maintenance
    await app('day');
    await p.setViewportSize({ width: 1440, height: 1000 });
    await p.waitForTimeout(800);
    const dayTitle = p.getByText(de ? 'Samstag, 16. Januar 2027' : 'Saturday, 16 January 2027').first();
    await dayTitle.evaluate((e) => e.scrollIntoView({ block: 'start' }));
    await p.evaluate(() => window.scrollBy(0, -16));
    await shot('team-1', [dayTitle, p.locator('.timeline').first()], { pad: 12, maxH: 980 });

    // 4 a phone booking: the quick check finds other times when it is full
    try {
      const qc = p.locator('section.qc');
      await p.evaluate(() => window.scrollTo(0, 0));
      await qc.locator('input[type=number]').first().fill('18');
      const qd = qc.getByRole('textbox', { name: T('date') }).first();
      await qd.fill(de ? '16.01.2027' : '16/01/2027');
      await qd.press('Tab');
      const start = qc.locator('label', { hasText: T('start') }).locator('input').first();
      await start.fill('19:00');
      await start.press('Tab');
      await p.waitForTimeout(1500);
      await qc.locator('h2, h3, strong').first().click().catch(() => {});
      await p.evaluate(() => document.activeElement?.blur());
      await qc.scrollIntoViewIfNeeded();
      await shot('team-2', qc, { pad: 3 });
    } catch (e) { console.log('SKIP team-2', String(e).split('\n')[0]); }

    // 5 a regular's guest record: visits, tags, note, company
    await app('guests');
    await p.setViewportSize({ width: 1280, height: 1000 });
    const search = p.getByPlaceholder(T('searchGuests')).first();
    await search.fill('Richter');
    await p.waitForTimeout(800);
    await p.getByText('Tobias Richter').first().click().catch(() => {});
    await p.waitForTimeout(1000);
    const det = p.locator('aside.detail').last();
    await shot('guests-1', [det.locator('h2, h3').first(), det.locator('details > summary').first()], { pad: 8 });

    // 6 the emails guests get, in the venue's words
    await app('settings/emails');
    await p.waitForTimeout(800);
    const look = p.locator('section', { has: p.locator('h3', { hasText: T('emailLook') }) }).first();
    await look.scrollIntoViewIfNeeded();
    await p.waitForTimeout(1500);
    await p.evaluate(() => { window.scrollBy(0, -20); document.querySelectorAll('.savebar').forEach((e) => (e.style.visibility = 'hidden')); });
    await shot('guests-2', look, { pad: 12, maxH: 860 });

    // 7 free text, asked on staging (only a search)
    if (!process.env.NO_STAGING) {
      try {
        await widget(`&api=${encodeURIComponent(STAGING)}`);
        const ta = p.locator(`${tag} input[id^="ask-"]`).first();
        await ta.fill(de ? 'Samstag, 16. Januar nachmittags, 8 Leute, Bowling und was zu essen' : 'Saturday 16 January in the afternoon, 8 people, bowling and something to eat');
        await ta.press('Enter');
        // done when the button reads Find again
        await p.waitForTimeout(1500);
        await p.waitForFunction(({ tag, word }) => [...document.querySelectorAll(`${tag} button`)].some((b) => b.textContent.trim() === word), { tag, word: de ? 'Finden' : 'Find' }, { timeout: 60000 });
        await p.waitForTimeout(800);
        await p.evaluate(() => document.activeElement?.blur());
        // the first two packages found are enough
        const links = p.getByText(de ? 'Weitere Zeiten anzeigen' : 'Show more times', { exact: false });
        const more = links.nth(Math.min(1, (await links.count()) - 1));
        const top = await box().boundingBox();
        const end = await more.boundingBox();
        await save('ai-1', { x: top.x, y: top.y, width: top.width, height: end.y + end.height + 28 - top.y });
      } catch (e) { console.log('SKIP ai-1', String(e).split('\n')[0]); }
    }

    // 8 the interactive API documentation
    await p.setViewportSize({ width: 1280, height: 900 });
    await p.goto(`${API}/v1/docs`);
    await p.waitForTimeout(2500);
    const ops = p.locator('.opblock');
    await ops.nth(2).locator('.opblock-summary').first().click().catch(() => {});
    await p.waitForTimeout(800);
    await p.locator('.opblock-tag').first().scrollIntoViewIfNeeded();
    await p.evaluate(() => window.scrollBy(0, -10));
    await shot('ai-2', [p.locator('.opblock-tag').first(), ops.nth(2)], { pad: 10, maxH: 820 });
    await ctx.close();
  }
  await browser.close();
  writeFileSync(manifestFile, JSON.stringify(manifest, null, 2) + '\n');
}

main().catch((e) => { console.error(e); process.exit(1); });
