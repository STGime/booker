import { llmsTxt } from '#lib/llms.js';

// llms.txt (llmstxt.org): what the product is and where its pages are, for
// AI assistants and agents.
export const prerender = true;
export const GET = () => new Response(llmsTxt(), { headers: { 'Content-Type': 'text/markdown; charset=utf-8' } });
