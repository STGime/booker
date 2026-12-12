import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// Builds a single script that registers the widget custom element. The tag
// name comes from packages/brand/brand.json (never hard-code the product name).
// The script runs on venue sites of every kind, some without a UTF-8 charset:
// only ASCII in the bundle (ä, €, … as \u escapes, valid in every JS string,
// template and regex) reads right anywhere.
const asciiOnly = {
  name: 'ascii-only',
  enforce: 'post',
  generateBundle(_, bundle) {
    for (const f of Object.values(bundle)) {
      if (f.type === 'chunk') f.code = f.code.replace(/[\u0080-\uffff]/g, (c) => `\\u${c.charCodeAt(0).toString(16).padStart(4, '0')}`);
    }
  },
};

export default defineConfig({
  plugins: [svelte({ compilerOptions: { css: 'injected' } }), asciiOnly],
  build: {
    lib: { entry: 'src/main.js', formats: ['es', 'iife'], name: 'BookingWidget', fileName: (f) => `widget.${f}.js` },
    target: 'es2020',
  },

  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  // tests run with French built in; test/lib.test.js also checks it off
  test: { environment: 'jsdom', env: { VITE_LANG_FR: '1' } },
});
