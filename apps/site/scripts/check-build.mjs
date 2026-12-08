// Checks the built site: every page has one h1, a title, a description, a
// canonical link and the CSP, and nothing loads from another server (fonts,
// scripts, styles, images: all ours).
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';

const root = new URL('../build/', import.meta.url).pathname;
const files = [];
(function walk(d) {
  for (const f of readdirSync(d)) {
    const p = join(d, f);
    if (statSync(p).isDirectory()) walk(p);
    else files.push(p);
  }
})(root);

const bad = [];
for (const f of files) {
  if (/\.(js|css)$/.test(f)) {
    const s = readFileSync(f, 'utf8');
    for (const m of s.matchAll(/(?:url\(|import\(|from\s*)["']?(https?:)?\/\/[^"')\s]+/g)) bad.push(`${f}: ${m[0]}`);
  }
  if (!f.endsWith('.html')) continue;
  const s = readFileSync(f, 'utf8');
  const rel = f.slice(root.length);
  for (const m of s.matchAll(/<(script|link|img|iframe|source)\b[^>]*\b(src|href)="(https?:)?\/\/[^"]*"[^>]*>/g)) {
    if (/rel="(canonical|alternate)"/.test(m[0])) continue;
    bad.push(`${rel}: loads ${m[0].slice(0, 120)}`);
  }
  if (rel === '404.html') continue;
  if ((s.match(/<h1[\s>]/g) || []).length !== 1) bad.push(`${rel}: needs exactly one <h1>`);
  if (!/<title>[^<]{10,}<\/title>/.test(s)) bad.push(`${rel}: title`);
  if (!/<meta name="description" content="[^"]{40,}"/.test(s)) bad.push(`${rel}: description`);
  if (!/<link rel="canonical" href="https:\/\/site\.invalid[^"]*"/.test(s)) bad.push(`${rel}: canonical`);
  if (!/http-equiv="content-security-policy"/.test(s)) bad.push(`${rel}: CSP`);
}
if (bad.length) {
  console.error(bad.join('\n'));
  process.exit(1);
}
console.log(`site ok: ${files.filter((f) => f.endsWith('.html')).length} pages`);
