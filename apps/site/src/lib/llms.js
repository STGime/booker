// llms.txt and llms-full.txt: the site as plain Markdown for AI assistants
// and agents, built from the same words as the pages.
import en from './copy/en.js';
import { legal, COMPANY } from './legal.js';
import { BRAND, pageURL, PAGES, HELP_GUIDES, FOR_PAGES } from './site.js';
import { help, parts } from './help.js';

// a help text without its [[label]] markers: labels in quotes
const plain = (s) => parts(s, 'en').map((x) => (x.label ? `“${x.label}”` : x.text)).join('');

const link = (key, name, about) => `- [${name}](${pageURL(key, 'en')})${about ? `: ${about}` : ''}`;

export function llmsTxt() {
  const p = en.pages;
  return [
    `# ${BRAND.name}`,
    '',
    `> ${p.home.description}`,
    '',
    `${BRAND.name} is a web-based booking system for leisure venues (bowling centres, minigolf and blacklight minigolf, laser tag, escape rooms, party venues; also restaurant tables): an embeddable online booking widget for the venue's website and a day plan for staff. It is run by ${COMPANY.name} (Tallinn, Estonia); data is stored in the EU (France). Status: early access with a waiting list. Pages are in English and German (German under /de).`,
    '',
    '## Product',
    '',
    link('home', 'Home', 'what it is, live demo, questions and answers, waiting list'),
    link('features', 'Features', p.features.description),
    link('why', 'Benefits', p.why.description),
    link('pricing', 'Pricing', p.pricing.description),
    link('eu', 'Data in the EU', p.eu.description),
    '',
    '## Comparisons',
    '',
    link('compare', 'Overview', p.compare.description),
    link('vs-a', p['vs-a'].h1, p['vs-a'].description),
    link('vs-b', p['vs-b'].h1, p['vs-b'].description),
    link('vs-c', p['vs-c'].h1, p['vs-c'].description),
    link('switch', p.switch.h1, p.switch.description),
    '',
    '## For kinds of venue',
    '',
    ...FOR_PAGES.map((k) => link(k, p[k].h1, p[k].description)),
    '',
    '## Blog',
    '',
    link('blog', 'Blog', p.blog.description),
    link('blog-party', p['blog-party'].h1, p['blog-party'].description),
    '',
    '## Help (step-by-step guides)',
    '',
    link('help', 'Help', help.en.index.description),
    ...HELP_GUIDES.map((g) => link(`help-${g.id}`, help.en.guides[g.id].h1, help.en.guides[g.id].description)),
    '',
    '## Developers',
    '',
    `- [API documentation](${pageURL('home', 'en').replace(/\/$/, '')}/v1/docs): REST API, OpenAPI 3.1 at /v1/openapi.json`,
    '',
    '## Company and legal',
    '',
    link('contact', 'Contact'),
    link('legal-notice', 'Legal notice'),
    link('privacy', 'Privacy policy'),
    link('terms', 'Terms of use'),
    link('dpa', 'Data processing agreement'),
    '',
    '## Optional',
    '',
    `- [Everything on one page](${pageURL('home', 'en').replace(/\/$/, '')}/llms-full.txt)`,
    '',
  ].join('\n');
}

const items = (list) => list.map((i) => `- **${i.h}**: ${i.p}`);

export function llmsFull() {
  const p = en.pages;
  const out = [`# ${BRAND.name}`, '', `> ${p.home.description}`, '', p.home.lead, ''];
  out.push(`## ${p.home.jobsTitle}`, '', ...items(p.home.jobs), '');
  for (const k of ['features', 'why']) {
    out.push(`## ${p[k].h1}`, '', p[k].lead, '');
    for (const g of p[k].groups) out.push(`### ${g.h}`, '', ...items(g.items), '');
  }
  out.push(`## ${p.pricing.h1}`, '', p.pricing.lead, '');
  out.push(`| | ${p.pricing.plans.map((x) => x.name).join(' | ')} |`, `|---|${p.pricing.plans.map(() => '---').join('|')}|`);
  out.push(`| Price | ${p.pricing.plans.map((x) => `${x.price} ${x.per}`).join(' | ')} |`);
  for (const r of p.pricing.rows) out.push(r.group ? `| **${r.group}** |${p.pricing.plans.map(() => ' |').join('')}` : `| ${r.label} | ${r.values.map((v) => (v === true ? 'yes' : v === false ? 'no' : v)).join(' | ')} |`);
  out.push('', p.pricing.note, '');
  out.push(`## ${p.eu.h1}`, '', p.eu.lead, '', ...p.eu.table.map((r) => `- ${r[0]}: ${r[1]} (${r[2]})`), '', p.eu.honest, '', ...items(p.eu.points), '');
  out.push(`## ${p.compare.h1}`, '', en.common.asOf, '');
  for (const row of p.compare.rows) out.push(`- ${row[0]}: ${p.compare.tableHead.slice(1).map((h, i) => `${h}: ${row[i + 1]}`).join('; ')}`);
  for (const k of ['vs-a', 'vs-b', 'vs-c']) {
    out.push('', `### ${p[k].h1}`, '', p[k].lead, '', ...p[k].them.map((t) => `- ${t}`), '', `What ${BRAND.name} adds:`, ...p[k].us.map((t) => `- ${t}`));
    if (p[k].example) out.push('', p[k].example);
  }
  for (const k of FOR_PAGES) {
    const f = p[k];
    out.push('', `## ${f.h1}`, '', f.lead, '', ...items(f.points), '', `### ${f.more.h}`, '', ...f.more.p.flatMap((x) => [x, '']));
    out.push(`### ${en.common.factsTitle}`, '', ...f.facts.map((x) => `- **${x.n}** ${x.p} Source: [${x.src}](${x.url})`), '');
    out.push(`### ${en.faqTitle}`, '', ...f.faq.flatMap((x) => [`**${x.q}**`, x.a, '']));
  }
  const sw = p.switch;
  out.push('', `## ${sw.h1}`, '', sw.lead, '', ...items(sw.comes.points), '', `### ${sw.sample.h}`, '', sw.sample.p, '', ...sw.files.map((f) => `- [${f.label}](${pageURL('home', 'en').replace(/\/$/, '')}${f.href})`));
  for (const part of ['contacts', 'bookings', 'status']) {
    const m = sw.map[part];
    out.push('', `### ${sw.map.h}: ${m.h}`, '', `| ${sw.map.head.join(' | ')} |`, '|---|---|', ...m.rows.map((r) => `| ${r.join(' | ')} |`));
    if (m.unused) out.push('', m.unused);
  }
  out.push('', `### ${sw.rules.h}`, '', ...sw.rules.items.map((t) => `- ${t}`), '', `### ${en.faqTitle}`, '', ...sw.faq.flatMap((x) => [`**${x.q}**`, x.a, '']));
  const post = p['blog-party'];
  out.push('', `## ${post.h1}`, '', `*${post.author}*`, '', post.lead);
  for (const sec of post.sections) out.push('', `### ${sec.h}`, '', ...sec.p.flatMap((x) => [x, '']));
  out.push('', `## ${help.en.index.h1}`);
  for (const gd of HELP_GUIDES) {
    const g = help.en.guides[gd.id];
    out.push('', `### ${g.h1}`, '', plain(g.intro), '', `${help.en.index.where}: ${plain(g.where)}`, '', ...g.steps.map((x, i) => `${i + 1}. **${plain(x.h)}**: ${plain(x.p)}`));
    if (g.tips.length) out.push('', ...g.tips.map((t) => `- ${plain(t)}`));
  }
  out.push('', `## ${en.faqTitle}`, '', ...p.home.faq.map((q) => `**${q.q}** ${q.a}`), '');
  out.push(`## ${legal.en['legal-notice'].h1}`, '', `${COMPANY.name}, ${COMPANY.street}, ${COMPANY.city}, Estonia. Registry code ${COMPANY.registry}. ${COMPANY.email}`, '');
  out.push(`Pages: ${PAGES.filter((x) => !x.noindex).map((x) => pageURL(x.key, 'en')).join(' ')}`, '');
  return out.join('\n');
}
