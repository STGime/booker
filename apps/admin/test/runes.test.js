import { describe, it, expect } from 'vitest';
import { compile } from 'svelte/compiler';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';
// (run from apps/admin, as npx vitest does)

// A component with its own variable called state, derived, effect or props
// turns the rune ($state(…)) into a store read ($state()(…)), which throws
// when the component opens (the Messages tab once showed the day plan
// because of this). Every component of the apps is compiled and checked.
function svelteFiles(dir, out = []) {
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name.startsWith('.')) continue;
    const p = join(dir, name);
    if (statSync(p).isDirectory()) svelteFiles(p, out);
    else if (name.endsWith('.svelte')) out.push(p);
  }
  return out;
}

describe('runes stay runes', () => {
  const root = join(process.cwd(), '..') + '/';
  const files = ['admin/src', 'widget/src', 'site/src', '../packages'].flatMap((d) => svelteFiles(join(root, d)));
  it('finds the components', () => expect(files.length).toBeGreaterThan(30));
  for (const f of files) {
    it(f.slice(root.length), () => {
      const { js } = compile(readFileSync(f, 'utf8'), { generate: 'client', filename: f });
      expect(js.code).not.toMatch(/\$(state|derived|effect|props|inspect)\(\)\(/);
    });
  }
});
