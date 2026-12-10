// The browser tab's icon and title, from the brand (packages/brand):
// two overlapping rounded squares in the brand's colours, like the logo.
export function brandIcon(colors) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32">` +
    `<rect x="9" y="9" width="23" height="23" rx="4" fill="${colors.accent}"/>` +
    `<rect x="0" y="0" width="23" height="23" rx="4" fill="${colors.primary}"/></svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

export function applyBrand(doc, brand) {
  let link = doc.querySelector('link[rel="icon"]');
  if (!link) {
    link = doc.createElement('link');
    link.rel = 'icon';
    doc.head.appendChild(link);
  }
  link.type = 'image/svg+xml';
  link.href = brandIcon(brand.colors);
  doc.title = brand.name;
}
