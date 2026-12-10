import { describe, it, expect } from 'vitest';
import { brandIcon, applyBrand } from './favicon.js';
import brand from '../../../../packages/brand/brand.json';

describe('favicon', () => {
  it('draws the logo in the brand colours', () => {
    const svg = decodeURIComponent(brandIcon(brand.colors).replace('data:image/svg+xml,', ''));
    expect(svg).toContain(brand.colors.primary);
    expect(svg).toContain(brand.colors.accent);
  });
  it('sets the tab icon and title from the brand', () => {
    const doc = document.implementation.createHTMLDocument('x');
    const old = doc.createElement('link');
    old.rel = 'icon';
    old.href = 'data:,';
    doc.head.appendChild(old);
    applyBrand(doc, brand);
    const links = doc.querySelectorAll('link[rel="icon"]');
    expect(links.length).toBe(1);
    expect(links[0].getAttribute('href')).toMatch(/^data:image\/svg\+xml,/);
    expect(doc.title).toBe(brand.name);
  });
});
