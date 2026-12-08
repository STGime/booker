import { langOf } from '#lib/site.js';

// <html lang> per page: German under /de, else English.
export const handle = ({ event, resolve }) =>
  resolve(event, { transformPageChunk: ({ html }) => html.replace('%lang%', langOf(event.url.pathname)) });
