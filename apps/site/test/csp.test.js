import { describe, it, expect } from 'vitest';
import fs from 'fs';

describe('content security policy', () => {
  it('allows frames only from the YouTube no-cookie domain', () => {
    const cfg = fs.readFileSync(new URL('../vite.config.js', import.meta.url), 'utf8');
    expect(cfg).toMatch(/'frame-src':\s*\['https:\/\/www\.youtube-nocookie\.com'\]/);
    expect(cfg).not.toMatch(/https:\/\/www\.youtube\.com/);
  });
});
