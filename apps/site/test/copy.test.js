import { describe, it, expect, vi } from 'vitest';
import en from '../src/lib/copy/en.js';
import de from '../src/lib/copy/de.js';
import fr from '../src/lib/copy/fr.js';
import { legal } from '../src/lib/legal.js';
import { copy } from '../src/lib/copy/index.js';
import { help, labelKeys, ADMIN_LABELS, parts } from '../src/lib/help.js';
import { HELP_GUIDES } from '../src/lib/site.js';
import { PAGES, LANGS, pageOf, sitemap, robots, path, FOR_PAGES } from '../src/lib/site.js';
import brandJson from '../../../packages/brand/brand.json' with { type: 'json' };
const BRAND_NAME = brandJson.name;
import { llmsTxt, llmsFull } from '../src/lib/llms.js';

// The shape of a value: objects by key, arrays by length and item shape.
function shape(v) {
  if (Array.isArray(v)) return v.map(shape);
  if (v && typeof v === 'object') return Object.fromEntries(Object.keys(v).sort().map((k) => [k, shape(v[k])]));
  return typeof v;
}

describe('copy', () => {
  it('German and French have exactly the English shape', () => {
    expect(shape(de)).toEqual(shape(en));
    expect(shape(fr)).toEqual(shape(en));
    expect(shape(legal.de)).toEqual(shape(legal.en));
    expect(shape(legal.fr)).toEqual(shape(legal.en));
  });
  it('has no empty texts', () => {
    const walk = (v, at) => {
      if (typeof v === 'string' && !at.endsWith('tableHead.0')) expect(v.trim(), at).not.toBe('');
      else if (v && typeof v === 'object') for (const [k, x] of Object.entries(v)) walk(x, `${at}.${k}`);
    };
    walk(en, 'en');
    walk(de, 'de');
    walk(fr, 'fr');
  });
  it('every page has words, a title of at most 72 and a description of 70 to 160 characters', () => {
    for (const lang of LANGS) {
      const c = copy[lang];
      for (const p of PAGES) {
        const m = p.key === 'confirm' ? c.confirm : c.pages[p.key];
        expect(m, `${lang} ${p.key}`).toBeTruthy();
        if (p.noindex) continue;
        expect(m.title.length, `${lang} ${p.key} title: ${m.title}`).toBeLessThanOrEqual(72);
        expect(m.description.length, `${lang} ${p.key} description`).toBeLessThanOrEqual(160);
        expect(m.description.length, `${lang} ${p.key} description`).toBeGreaterThan(70);
      }
    }
  });
});

describe('help', () => {
  it('German and French have the English shape, and every guide is listed once', () => {
    expect(shape(help.de)).toEqual(shape(help.en));
    expect(shape(help.fr)).toEqual(shape(help.en));
    const ids = HELP_GUIDES.map((g) => g.id);
    expect(Object.keys(help.en.guides).sort()).toEqual([...ids].sort());
    expect(help.en.index.groups.flatMap((g) => g.ids).sort()).toEqual([...ids].sort());
  });
  it('names only buttons and tabs the app has, in every language', () => {
    const texts = (h) => JSON.stringify(h).match(/\[\[[^\]]*\]\]/g) || [];
    for (const lang of ['en', 'de', 'fr']) {
      for (const m of texts(help[lang])) {
        for (const k of labelKeys(m)) expect(ADMIN_LABELS[lang][k], `${lang}: ${k}`).toBeTruthy();
      }
    }
    expect(parts('Click [[saveSettings]] now.', 'de')).toEqual([{ text: 'Click ' }, { label: 'Einstellungen speichern' }, { text: ' now.' }]);
    expect(parts('[[addResource|type=Bahn]]', 'de')).toEqual([{ label: 'Bahn hinzufügen' }]);
  });
  it('every listed screenshot exists', async () => {
    const { existsSync } = await import('node:fs');
    const shots = (await import('../src/lib/help-shots.json')).default;
    for (const [lang, guides] of Object.entries(shots)) {
      for (const [id, steps] of Object.entries(guides)) {
        expect(help.en.guides[id], id).toBeTruthy();
        for (const n of steps) {
          expect(n).toBeLessThanOrEqual(help.en.guides[id].steps.length);
          expect(existsSync(new URL(`../static/help/${lang}/${id}-${n}.webp`, import.meta.url)), `${lang}/${id}-${n}`).toBe(true);
        }
      }
    }
  });
  it('has no leftover placeholders', () => {
    expect(JSON.stringify(help)).not.toMatch(/\$\{|\{N\}/);
  });
});

describe('site', () => {
  it('maps every path back to its page', () => {
    for (const p of PAGES) for (const l of LANGS) expect(pageOf(p[l])).toEqual({ page: p, lang: l });
    expect(pageOf('/de/preise/')?.page.key).toBe('pricing');
    expect(pageOf('/nope')).toBeNull();
    const all = PAGES.flatMap((p) => LANGS.map((l) => p[l]));
    expect(new Set(all).size).toBe(all.length);
    for (const p of PAGES) expect(p.de === '/de' || p.de.startsWith('/de/')).toBe(true);
    for (const p of PAGES) expect(p.fr === '/fr' || p.fr.startsWith('/fr/')).toBe(true);
    expect(pageOf('/fr/tarifs')).toEqual({ page: PAGES.find((p) => p.key === 'pricing'), lang: 'fr' });
  });
  it('builds the sitemap without noindex pages', () => {
    const xml = sitemap();
    expect(xml).toContain('<loc>https://site.invalid/de/preise</loc>');
    expect(xml).toContain('hreflang="x-default" href="https://site.invalid/pricing"');
    expect(xml).not.toContain('warteliste');
    expect((xml.match(/<url>/g) || []).length).toBe(PAGES.filter((p) => !p.noindex).length * LANGS.length);
  });
  it('closes staging to crawlers', () => {
    expect(robots(false)).toBe('User-agent: *\nDisallow: /\n');
    expect(robots(true)).toContain('Sitemap: https://site.invalid/sitemap.xml');
    expect(robots(true)).toContain('Disallow: /v1/');
  });
  it('opens the public API docs (linked in the footer) and the spec they load', () => {
    const txt = robots(true);
    expect(txt).toContain('Allow: /v1/docs');
    expect(txt).toContain('Allow: /v1/openapi.json');
  });
  it('lets crawlers reach noindex pages so Google sees the noindex', () => {
    // A Disallow hides the noindex header/meta: Google then reports "Blocked by robots.txt"
    // and may still index the bare URL. The app and the waitlist pages carry noindex.
    const txt = robots(true);
    for (const p of ['/app/', '/waitlist/', '/de/warteliste/', '/fr/liste-attente/']) expect(txt).not.toContain(`Disallow: ${p}`);
    for (const p of PAGES.filter((x) => x.noindex)) for (const l of LANGS) expect(txt).not.toContain(`Disallow: ${path(p.key, l)}`);
  });
  it('tells agents about every indexable page', () => {
    const txt = llmsTxt();
    for (const p of PAGES.filter((x) => !x.noindex && x.key !== 'home')) expect(txt).toContain(`https://site.invalid${path(p.key, 'en')}`);
    expect(llmsFull()).toContain('| Fee per booking | none | none | none |');
  });
});

describe('French switched off (VITE_LANG_FR unset)', () => {
  it('has no French pages, switch entry, sitemap entries or robots line', async () => {
    vi.resetModules();
    vi.stubEnv('VITE_LANG_FR', '');
    try {
      const site = await import('../src/lib/site.js');
      expect(site.LANGS).toEqual(['en', 'de']);
      expect(site.pageOf('/fr/tarifs')).toBeNull();
      expect(site.langOf('/fr/tarifs')).toBe('en');
      expect(site.langOf('/de/preise')).toBe('de');
      expect(site.sitemap()).not.toContain('/fr');
      expect(site.robots(true)).not.toContain('/fr/');
    } finally {
      vi.unstubAllEnvs();
      vi.resetModules();
    }
  });
});

describe('widget looks carousel', () => {
  it('has a picture in every language for every look', async () => {
    const { existsSync } = await import('node:fs');
    for (const c of [en, de, fr]) {
      expect(c.pages.home.looks.items.length).toBeGreaterThanOrEqual(4);
      for (const it of c.pages.home.looks.items) {
        for (const l of ['en', 'de', 'fr']) expect(existsSync(`static/shots/widget-${it.id}-${l}.webp`), `${it.id}-${l}`).toBe(true);
      }
    }
  });
});

describe('pages for kinds of venue', () => {
  const FOR = FOR_PAGES;
  it('cover every kind of venue a competitor lists, and more', () => {
    for (const k of ['for-bowling', 'for-minigolf', 'for-activities', 'for-party', 'for-escape-rooms', 'for-indoor-playgrounds', 'for-climbing', 'for-courts', 'for-karting', 'for-water-sports', 'for-tours']) {
      expect(FOR).toContain(k);
      expect(PAGES.find((x) => x.key === k)).toBeTruthy();
    }
    for (const c of [en, de, fr]) for (const k of FOR) expect(c.pages[k].short).toBeTruthy();
  });
  it('carry more text, sourced figures and questions in every language', () => {
    for (const c of [en, de, fr]) for (const k of FOR) {
      const p = c.pages[k];
      expect(p.more.h).toBeTruthy();
      expect(p.more.p.length).toBeGreaterThanOrEqual(2);
      expect(p.facts.length).toBeGreaterThanOrEqual(2);
      for (const f of p.facts) {
        expect(f.n && f.p && f.src).toBeTruthy();
        expect(f.url).toMatch(/^https:\/\//);
      }
      expect(p.faq.length).toBeGreaterThanOrEqual(3);
    }
  });
  it('the same figures and sources in every language', () => {
    for (const k of FOR) for (const c of [de, fr]) expect(c.pages[k].facts.map((f) => f.url)).toEqual(en.pages[k].facts.map((f) => f.url));
  });
  it('are linked from the home page and listed with figures and sources for agents', () => {
    expect(en.pages.home.venuesTitle).toBeTruthy();
    const full = llmsFull();
    for (const k of FOR) for (const f of en.pages[k].facts) expect(full).toContain(f.url);
    for (const k of FOR) expect(full).toContain(en.pages[k].faq[0].q);
  });
  it('French questions keep the space before the question mark', () => {
    for (const k of FOR) for (const q of fr.pages[k].faq) expect(q.q).toMatch(/\u00a0\?$/);
  });
});

describe('the switch-from-CentralPlanner page', () => {
  it('exists in every language and is linked from home and the import guide', () => {
    expect(PAGES.find((x) => x.key === 'switch')).toBeTruthy();
    for (const c of [en, de, fr]) {
      const s = c.pages.switch;
      expect(s.h1 && s.lead).toBeTruthy();
      expect(c.pages.home.see.find((x) => x.img === 'import').link.key).toBe('switch');
      expect(s.faq.length).toBeGreaterThanOrEqual(3);
    }
  });
  it('maps CentralPlanner’s own column names, the same in every language', async () => {
    const { readFileSync, existsSync } = await import('node:fs');
    const sample = JSON.parse(readFileSync(new URL('../src/lib/switch-sample.json', import.meta.url), 'utf8'));
    for (const part of ['contacts', 'bookings']) {
      const cols = en.pages.switch.map[part].rows.map((r) => r[0]);
      for (const col of cols) expect(sample[part].head, `${part}: ${col}`).toContain(col);
      for (const c of [de, fr]) expect(c.pages.switch.map[part].rows.map((r) => r[0])).toEqual(cols);
    }
    for (const f of en.pages.switch.files) expect(existsSync(new URL(`../static${f.href}`, import.meta.url)), f.href).toBe(true);
  });
  it('is described for agents, and French questions keep the space before the question mark', () => {
    expect(llmsFull()).toContain(en.pages.switch.h1);
    for (const q of fr.pages.switch.faq) expect(q.q).toMatch(/\u00a0\?$/);
  });
});

describe('home page title', () => {
  it('leads with what the product is, the name last', () => {
    for (const c of [en, de, fr]) {
      const t = c.pages.home.title;
      expect(t.startsWith(BRAND_NAME), t).toBe(false);
      expect(t.endsWith(`| ${BRAND_NAME}`), t).toBe(true);
    }
  });
});

describe('features page pictures', () => {
  it('every group of the features page has one or two screenshots that exist, with a caption in every language', async () => {
    const { readFileSync, existsSync } = await import('node:fs');
    const made = JSON.parse(readFileSync(new URL('../src/lib/feature-shots.json', import.meta.url), 'utf8'));
    for (const g of en.pages.features.groups) {
      expect(g.shots?.length, g.h).toBeGreaterThanOrEqual(1);
      expect(g.shots.length, g.h).toBeLessThanOrEqual(2);
      for (const s of g.shots) {
        for (const l of ['en', 'de']) {
          expect(made[l], `${l} ${s.id}`).toContain(s.id);
          expect(existsSync(new URL(`../static/features/${l}/${s.id}.webp`, import.meta.url)), `${l} ${s.id}`).toBe(true);
        }
      }
    }
    for (const c of [de, fr]) {
      c.pages.features.groups.forEach((g, i) => {
        expect(g.shots.map((s) => s.id)).toEqual(en.pages.features.groups[i].shots.map((s) => s.id));
        for (const s of g.shots) expect(s.cap.length).toBeGreaterThan(20);
      });
    }
  });
});

describe('home video', () => {
  it('has a play label and a privacy note in every language', () => {
    for (const lang of LANGS) {
      const v = copy[lang].pages.home.video;
      expect(v.id).toBe('f7BzhzlUKFI');
      expect(v.play.length, lang).toBeGreaterThan(10);
      expect(v.note, lang).toMatch(/YouTube/);
      expect(v.note, lang).toMatch(/Google/);
    }
  });
  it('the privacy policy explains the YouTube player before it is used', () => {
    for (const lang of ['en', 'de', 'fr']) {
      const visit = legal[lang].privacy.sections[1].blocks.join(' ');
      expect(visit, lang).toMatch(/youtube-nocookie\.com/);
      expect(visit, lang).toMatch(/Google Ireland/);
      const transfers = legal[lang].privacy.sections.find((s) => s.h.startsWith('7.')).blocks.join(' ');
      expect(transfers, lang).toMatch(/Google/);
    }
  });
});
