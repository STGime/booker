import { llmsFull } from '#lib/llms.js';

// The whole site in English as one Markdown file, for agents.
export const prerender = true;
export const GET = () => new Response(llmsFull(), { headers: { 'Content-Type': 'text/markdown; charset=utf-8' } });
