<script>
  import { copy } from '#lib/copy/index.js';
  import { legal, COMPANY } from '#lib/legal.js';
  import { SITE_URL, BRAND, LANGS, pageURL, path, POSTS } from '#lib/site.js';
  import Seo from '#lib/components/Seo.svelte';
  import Shell from '#lib/components/Shell.svelte';
  import Home from '#lib/pages/Home.svelte';
  import Groups from '#lib/pages/Groups.svelte';
  import Pricing from '#lib/pages/Pricing.svelte';
  import Eu from '#lib/pages/Eu.svelte';
  import Compare from '#lib/pages/Compare.svelte';
  import Versus from '#lib/pages/Versus.svelte';
  import For from '#lib/pages/For.svelte';
  import Contact from '#lib/pages/Contact.svelte';
  import Legal from '#lib/pages/Legal.svelte';
  import Confirm from '#lib/pages/Confirm.svelte';
  import Blog from '#lib/pages/Blog.svelte';
  import Post from '#lib/pages/Post.svelte';
  import Help from '#lib/pages/Help.svelte';
  import { parts } from '#lib/help.js';
  import Guide from '#lib/pages/Guide.svelte';
  import Switch from '#lib/pages/Switch.svelte';

  let { data } = $props();
  const key = $derived(data.key);
  const lang = $derived(data.lang);
  const c = $derived(copy[lang]);
  const meta = $derived(key === 'confirm' ? c.confirm : c.pages[key]);
  // the provider column's name from the comparison table (Anbieter A …)
  const rivals = $derived({ 'vs-a': c.pages.compare.tableHead[2], 'vs-b': c.pages.compare.tableHead[3], 'vs-c': c.pages.compare.tableHead[4] });

  // structured data (schema.org) for search engines and agents
  const ld = $derived.by(() => {
    const org = {
      '@type': 'Organization',
      '@id': `${SITE_URL}/#organization`,
      name: COMPANY.name,
      url: SITE_URL,
      email: COMPANY.email,
      address: { '@type': 'PostalAddress', streetAddress: COMPANY.street, postalCode: '15551', addressLocality: 'Tallinn', addressCountry: 'EE' },
    };
    const plans = c.pages.pricing.plans;
    const app = {
      '@type': 'SoftwareApplication',
      '@id': `${SITE_URL}/#software`,
      name: BRAND.name,
      url: pageURL('home', lang),
      applicationCategory: 'BusinessApplication',
      applicationSubCategory: 'Booking and reservation software',
      operatingSystem: 'Web browser',
      inLanguage: LANGS,
      description: c.pages.home.description,
      publisher: { '@id': org['@id'] },
      offers: plans.map((p) => ({ '@type': 'Offer', name: p.name, price: p.price.replace(/[^0-9]/g, ''), priceCurrency: 'EUR', url: pageURL('pricing', lang) })),
      featureList: c.pages.home.features.map((f) => f.h),
    };
    const faq = (items) => ({ '@type': 'FAQPage', mainEntity: items.map((i) => ({ '@type': 'Question', name: i.q, acceptedAnswer: { '@type': 'Answer', text: i.a } })) });
    const crumbs = (trail) => ({
      '@type': 'BreadcrumbList',
      itemListElement: trail.map((k, i) => ({ '@type': 'ListItem', position: i + 1, name: k === 'home' ? c.common.breadcrumbHome : (c.pages[k].h1 || c.pages[k].title.split(' | ')[0]), item: pageURL(k, lang) })),
    });
    if (key === 'home') return [org, { '@type': 'WebSite', '@id': `${SITE_URL}/#website`, name: BRAND.name, url: SITE_URL, inLanguage: lang, publisher: { '@id': org['@id'] } }, app, faq(c.pages.home.faq)];
    if (key === 'pricing') return [org, app, faq(c.pages.pricing.faq), crumbs(['home', 'pricing'])];
    if (key === 'features') return [org, app, crumbs(['home', 'features'])];
    if (key.startsWith('vs-')) return [org, crumbs(['home', 'compare', key])];
    if (key.startsWith('for-')) return [org, app, faq(c.pages[key].faq), crumbs(['home', key])];
    if (key === 'switch') return [org, app, faq(c.pages.switch.faq), crumbs(['home', 'switch'])];
    if (key === 'confirm') return [];
    if (key === 'blog') return [org, crumbs(['home', 'blog'])];
    if (key === 'help') return [org, crumbs(['home', 'help'])];
    if (key.startsWith('help-')) {
      const g = c.pages[key];
      return [org, { '@type': 'HowTo', name: g.h1, description: g.description, inLanguage: lang,
        step: g.steps.map((st, i) => ({ '@type': 'HowToStep', position: i + 1, name: st.h, text: parts(st.p, lang).map((x) => x.label ?? x.text).join('') })) }, crumbs(['home', 'help', key])];
    }
    const post = POSTS.find((x) => x.key === key);
    if (post) {
      const a = c.pages[key];
      return [org, {
        '@type': 'BlogPosting', headline: a.h1, description: a.description, inLanguage: lang, datePublished: post.date,
        author: { '@type': 'Person', name: a.author.split(',')[0] }, publisher: { '@id': org['@id'] },
        mainEntityOfPage: pageURL(key, lang), url: pageURL(key, lang),
      }, crumbs(['home', 'blog', key])];
    }
    return [org, crumbs(['home', key])];
  });
</script>

<Seo {key} {lang} title={meta.title} description={meta.description} noindex={key === 'confirm'} {ld} />
<Shell {key} {lang} {c}>
  {#if key === 'home'}
    <Home {lang} {c} />
  {:else if key === 'features' || key === 'why'}
    <Groups {lang} {c} page={c.pages[key]} />
  {:else if key === 'pricing'}
    <Pricing {lang} {c} />
  {:else if key === 'eu'}
    <Eu {lang} {c} />
  {:else if key === 'compare'}
    <Compare {lang} {c} />
  {:else if key.startsWith('vs-')}
    <Versus {lang} {c} page={c.pages[key]} them={rivals[key]} />
  {:else if key.startsWith('for-')}
    <For {lang} {c} page={c.pages[key]} />
  {:else if key === 'switch'}
    <Switch {lang} {c} />
  {:else if key === 'contact'}
    <Contact {c} />
  {:else if key === 'confirm'}
    <Confirm {lang} {c} />
  {:else if key === 'blog'}
    <Blog {lang} {c} />
  {:else if key === 'help'}
    <Help {lang} {c} />
  {:else if key.startsWith('help-')}
    <Guide {lang} {c} id={key.slice(5)} />
  {:else if POSTS.some((x) => x.key === key)}
    <Post {lang} {c} {key} />
  {:else}
    <Legal doc={legal[lang][key]} />
  {/if}
</Shell>
