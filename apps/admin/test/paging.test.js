import { describe, it, expect } from 'vitest';
import { pageInfo } from '../src/lib/paging.js';

describe('pageInfo', () => {
  it('says which rows a page shows', () => {
    expect(pageInfo(0, 50, 312)).toEqual({ page: 0, pages: 7, from: 1, to: 50, hasPrev: false, hasNext: true });
    expect(pageInfo(6, 50, 312)).toEqual({ page: 6, pages: 7, from: 301, to: 312, hasPrev: true, hasNext: false });
  });
  it('keeps the page inside the list (after deleting the last guests of the last page)', () => {
    expect(pageInfo(9, 50, 120).page).toBe(2);
    expect(pageInfo(-1, 50, 120).page).toBe(0);
  });
  it('handles an empty list', () => {
    expect(pageInfo(0, 50, 0)).toEqual({ page: 0, pages: 1, from: 0, to: 0, hasPrev: false, hasNext: false });
  });
});
