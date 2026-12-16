// Where a booking's deposit stands, for the pill next to its status:
// paid (green), open (yellow; due: by when), late (red: the transfer is
// overdue), refund (a cancelled booking's deposit still to pay back).
// Without a deposit (none, or collected on site): null.
export function depositState(b, now = new Date()) {
  if (!b) return null;
  if (b.status === 'cancelled') return b.refund_due > 0 ? { state: 'refund', amount: b.refund_due } : null;
  if (!(b.deposit > 0)) return null;
  if (b.status === 'pending_payment') {
    if (b.pay_method === 'transfer') {
      const due = b.transfer_due_at || null;
      return { state: due && new Date(due) < now ? 'late' : 'open', due, how: 'transfer' };
    }
    return { state: 'open', due: b.hold_expires_at || null };
  }
  // confirmed or requested with a deposit: paid (online, or the transfer arrived)
  return { state: 'paid', how: b.payment_id === 'transfer' ? 'transfer' : 'online' };
}
