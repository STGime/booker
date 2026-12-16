import en from './en.js';
import de from './de.js';
import fr from './fr.js';
import { help } from '../help.js';

// The help pages (help.js) join the pages: "help" and "help-<guide>".
function withHelp(c, h) {
  const pages = { ...c.pages, help: h.index };
  for (const [id, g] of Object.entries(h.guides)) pages[`help-${id}`] = g;
  return { ...c, pages };
}

/** The site's words by language. */
export const copy = { en: withHelp(en, help.en), de: withHelp(de, help.de), fr: withHelp(fr, help.fr) };
