// Pages of a long list (the guests): which rows a page shows and whether
// there is one before or after. page counts from 0.
export function pageInfo(page, size, total) {
  const pages = Math.max(1, Math.ceil(total / size));
  const p = Math.min(Math.max(0, page), pages - 1);
  return {
    page: p,
    pages,
    from: total ? p * size + 1 : 0,
    to: Math.min(total, (p + 1) * size),
    hasPrev: p > 0,
    hasNext: p < pages - 1,
  };
}
