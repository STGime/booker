import { robots } from '#lib/site.js';

// production; the web server serves robots-closed.txt instead on staging
export const prerender = true;
export const GET = () => new Response(robots(true), { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
