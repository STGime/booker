// Booking references, as guests see them in their emails: the first eight
// characters of the booking id in capitals (booking.Reference in Go).
export const reference = (id) => String(id || '').slice(0, 8).toUpperCase();

// What someone typed, read out or pasted as a reference ("#e6ea-e1e4"),
// normalised; '' if it can't be one (4–24 letters and digits).
export function refQuery(s) {
  const x = String(s || '').trim().replace(/[\s\-#.]/g, '').toLowerCase();
  return /^[a-z0-9]{4,24}$/.test(x) ? x.toUpperCase() : '';
}
