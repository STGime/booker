import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// Builds a single script that registers the widget custom element. The tag
// name comes from packages/brand/brand.json (never hard-code the product name).
export default defineConfig({
  plugins: [svelte({ compilerOptions: { css: 'injected' } })],
  build: {
    lib: { entry: 'src/main.js', formats: ['es', 'iife'], name: 'BookingWidget', fileName: (f) => `widget.${f}.js` },
    target: 'es2020',
  },
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  // tests run with French built in; test/lib.test.js also checks it off
  test: { environment: 'jsdom', env: { VITE_LANG_FR: '1' } },
});
