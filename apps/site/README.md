# Website

The public website (marketing pages, waiting list, log-in), SvelteKit with
every page prerendered to plain HTML. English at `/`, German under `/de` with
German addresses; the page list is `src/lib/site.js`, the words are
`src/lib/copy/{en,de}.js` (same shape, checked by the tests) and the legal
pages `src/lib/legal.js`. The product name comes from `packages/brand`.

The web container serves it next to the admin app (`/app/`), the widget
script and the API (`/v1/`). The build uses `https://site.invalid` as its
own address; nginx replaces it with `SITE_URL`. Only production
(`SITE_INDEX=1`) is open to search engines; elsewhere robots.txt says
`Disallow: /`.

For agents: `/llms.txt`, `/llms-full.txt`, schema.org data on the pages,
`/sitemap.xml`.

```
npm ci
npm run dev      # :5174, /v1 and /widget.js from the API on :8080
npm run check    # tests, build, checks of the built pages (no third-party requests)
```

Design rules: no motion on scroll, no fonts or scripts from other servers,
the brand colour only for actions.
