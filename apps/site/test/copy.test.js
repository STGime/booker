import { describe, it, expect, vi } from 'vitest';
import en from '../src/lib/copy/en.js';
import de from '../src/lib/copy/de.js';
import fr from '../src/lib/copy/fr.js';
import { legal } from '../src/lib/legal.js';
import { PAGES, LANGS, pageOf, sitemap, robots, path } from '../src/lib/site.js';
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
      const c = { en, de, fr }[lang];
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
    expect(robots(true)).toContain('Disallow: /app/');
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
