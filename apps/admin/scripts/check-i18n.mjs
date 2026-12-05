// Fails if a language file misses keys of English (the default) or has extras,
// or if a placeholder like {email} differs between languages.
import { readFileSync, readdirSync } from 'node:fs';
const dir = new URL('../src/i18n/', import.meta.url);
const en = JSON.parse(readFileSync(new URL('en.json', dir)));
const ph = (s) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort().join(',');
let ok = true;
for (const f of readdirSync(dir).filter((f) => f.endsWith('.json') && f !== 'en.json')) {
  const t = JSON.parse(readFileSync(new URL(f, dir)));
  for (const k of Object.keys(en)) {
    if (!(k in t)) { console.error(`${f}: missing key ${k}`); ok = false; }
    else if (ph(en[k]) !== ph(t[k])) { console.error(`${f}: placeholders differ for ${k}`); ok = false; }
  }
  for (const k of Object.keys(t)) if (!(k in en)) { console.error(`${f}: extra key ${k}`); ok = false; }
}
if (!ok) process.exit(1);
console.log('i18n ok');
