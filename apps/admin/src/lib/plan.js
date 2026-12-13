// What the venue's plan includes (MyVenue.features from /me), for the
// notes and disabled buttons; the server checks every use itself.
// Without features (older server, loading) nothing is locked.

export function locked(features, feature) {
  return !!features && !features[feature];
}

// The team is full when people plus open invites reach the plan's limit
// (0: no limit).
export function teamFull(features, people) {
  const n = features?.members || 0;
  return n > 0 && people >= n;
}
