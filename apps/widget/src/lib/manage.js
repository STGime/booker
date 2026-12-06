// The guest's manage link: #booking=<id>&token=<secret>&venue=<venueId> on
// the venue's page. It lives in the URL fragment, which browsers never send
// to servers (no server/CDN logs, no Referer), and is removed from the
// address bar once read. Only one widget of the link's venue claims it.

let claimed = null; // { id, token, venue } once read

function parse(str) {
  const q = new URLSearchParams(str.replace(/^[#?]/, ''));
  const id = q.get('booking'), token = q.get('token');
  return id && token ? { id, token, venue: q.get('venue') || '' } : null;
}

// readLink returns the link for this venue once per page; later widgets
// (or widgets of other venues) get null.
export function readLink(venue, loc = globalThis.location, hist = globalThis.history) {
  if (claimed !== null) return null;
  let link = null;
  try {
    link = parse(loc?.hash || '');
  } catch {}
  if (!link || (link.venue && link.venue !== venue)) return null;
  claimed = link;
  try {
    hist?.replaceState?.(hist.state, '', loc.pathname + loc.search); // drop the secret
  } catch {}
  return link;
}

export function linkFor(id, token, venue, loc = globalThis.location) {
  try {
    const u = new URL(loc.href);
    u.hash = new URLSearchParams({ booking: id, token, venue }).toString();
    return u.toString();
  } catch {
    return '';
  }
}

// tests only
export function _reset() {
  claimed = null;
}
