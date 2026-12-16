import { describe, it, expect } from 'vitest';
import { depositState } from '../src/lib/deposit.js';

const now = new Date('2026-12-16T10:00:00Z');
const b = (x) => ({ status: 'confirmed', deposit: 2000, refund_due: 0, payment_id: 'tr_1', ...x });

describe('deposit state', () => {
  it('no deposit, nothing to show', () => {
    expect(depositState(b({ deposit: 0 }), now)).toBeNull();
    expect(depositState(b({ status: 'cancelled', deposit: 0 }), now)).toBeNull();
  });
  it('paid: green, online or by transfer', () => {
    expect(depositState(b({}), now)).toEqual({ state: 'paid', how: 'online' });
    expect(depositState(b({ payment_id: 'transfer' }), now)).toEqual({ state: 'paid', how: 'transfer' });
    expect(depositState(b({ status: 'requested' }), now)).toEqual({ state: 'paid', how: 'online' });
  });
  it('waiting: yellow, with the due date of a transfer', () => {
    expect(depositState(b({ status: 'pending_payment', payment_id: '', hold_expires_at: '2026-12-16T10:15:00Z' }), now)).toEqual({ state: 'open', due: '2026-12-16T10:15:00Z' });
    expect(depositState(b({ status: 'pending_payment', payment_id: '', pay_method: 'transfer', transfer_due_at: '2026-12-20T23:00:00Z' }), now)).toEqual({ state: 'open', due: '2026-12-20T23:00:00Z', how: 'transfer' });
  });
  it('late: red once the transfer is due', () => {
    expect(depositState(b({ status: 'pending_payment', payment_id: '', pay_method: 'transfer', transfer_due_at: '2026-12-15T23:00:00Z' }), now)).toEqual({ state: 'late', due: '2026-12-15T23:00:00Z', how: 'transfer' });
  });
  it('cancelled: a refund still to pay out', () => {
    expect(depositState(b({ status: 'cancelled', refund_due: 2000 }), now)).toEqual({ state: 'refund', amount: 2000 });
    expect(depositState(b({ status: 'cancelled' }), now)).toBeNull();
  });
});
