import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vite';

// The public website: every page is prerendered to plain HTML (English at
// /, German under /de). The web server swaps the placeholder origin
// https://site.invalid for the real one (SITE_URL), so one build serves
// staging and production.
export default defineConfig({
  plugins: [
    sveltekit({
      adapter: adapter({ fallback: '404.html', strict: true }),
      // absolute asset paths: the 404 page is served for any address
      paths: { relative: false },
      prerender: {
        handleMissingId: 'fail',
        entries: ['*'],
        // the API, the admin app and the widget script are served next to the
        // site, not by it
        handleHttpError: ({ path, message }) => {
          if (/^\/(v1|app)(\/|$)|^\/widget\.js$/.test(path)) return;
          throw new Error(message);
        },
      },
      csp: {
        mode: 'hash',
        directives: {
          'default-src': ['self'],
          'script-src': ['self'],
          'style-src': ['self', 'unsafe-inline'],
          'img-src': ['self', 'data:'],
          'font-src': ['self'],
          // the home page video, loaded only after a click (privacy-enhanced mode)
          'frame-src': ['https://www.youtube-nocookie.com'],
          // sign-in talks to the Eurobase project directly
          'connect-src': ['self', 'https://*.eurobase.app'],
          'base-uri': ['self'],
          'form-action': ['self'],
          'object-src': ['none'],
        },
      },
    }),
  ],
  server: {
    port: 5174,
    proxy: { '/v1': 'http://localhost:8080', '/widget.js': 'http://localhost:8080' },
  },
  // tests run with French built in; copy.test.js also checks it off
  test: { include: ['test/**/*.test.js'], env: { VITE_LANG_FR: '1' } },
});
