import { robots } from '#lib/site.js';

export const prerender = true;
export const GET = () => new Response(robots(false), { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
