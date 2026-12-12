import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { readFileSync } from 'node:fs';

const brand = JSON.parse(readFileSync(new URL('../../packages/brand/brand.json', import.meta.url), 'utf8'));

// The installable app's manifest, from the brand (name and colours are
// never written anywhere else).
const manifest = JSON.stringify({
  name: brand.name,
  short_name: brand.name,
  id: '/app/',
  start_url: '/app/',
  scope: '/app/',
  display: 'standalone',
  background_color: '#f8f7f4',
  theme_color: brand.colors.primary,
  icons: [
    { src: '/app/icons/icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
    { src: '/app/icons/icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
    { src: '/app/icons/maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
  ],
});

function appManifest() {
  return {
    name: 'app-manifest',
    configureServer(server) {
      server.middlewares.use('/app/manifest.webmanifest', (_req, res) => {
        res.setHeader('Content-Type', 'application/manifest+json');
        res.end(manifest);
      });
    },
    generateBundle() {
      this.emitFile({ type: 'asset', fileName: 'manifest.webmanifest', source: manifest });
    },
    transformIndexHtml(html) {
      return html
        .replace('<title>Admin</title>', `<title>${brand.name}</title>`)
        .replace('</head>', `    <meta name="theme-color" content="${brand.colors.primary}" />\n    <meta name="apple-mobile-web-app-title" content="${brand.name}" />\n  </head>`);
    },
  };
}

// The admin app lives under /app/ (the website is at /).
export default defineConfig({
  base: '/app/',
  plugins: [svelte(), appManifest()],
  resolve: process.env.VITEST ? { conditions: ['browser'] } : undefined,
  // tests run with French built in; test/lang.test.js also checks it off
  test: { environment: 'jsdom', env: { VITE_LANG_FR: '1' } },
});
