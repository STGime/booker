// New online bookings while the day plan is open: which bookings are new
// since the last refresh, a short chime, and the per-device switch.

// freshOnline: online bookings in next that weren't in seen (a Set of
// booking ids from the previous refresh of the same venue and day).
// Without seen (first load, other day or venue) nothing is new.
export function freshOnline(seen, bookings) {
  if (!seen) return [];
  return (bookings || []).filter((b) => !seen.has(b.id) && b.channel === 'online' && b.status !== 'cancelled');
}

const KEY = 'admin.sound';

// soundOn: the chime is on unless switched off on this device.
export function soundOn(storage = globalThis.localStorage) {
  try {
    return storage?.getItem(KEY) !== 'off';
  } catch {
    return true;
  }
}

export function setSound(on, storage = globalThis.localStorage) {
  try {
    storage?.setItem(KEY, on ? 'on' : 'off');
  } catch {}
}

// chime: two short soft tones (Web Audio, no file). Browsers allow sound
// only after the page was used once; before that it stays silent.
let ctx;
export function chime() {
  try {
    ctx ||= new (globalThis.AudioContext || globalThis.webkitAudioContext)();
    if (ctx.state === 'suspended') ctx.resume();
    const t0 = ctx.currentTime;
    for (const [i, f] of [[0, 880], [1, 1320]]) {
      const o = ctx.createOscillator();
      const g = ctx.createGain();
      o.type = 'sine';
      o.frequency.value = f;
      const s = t0 + i * 0.18;
      g.gain.setValueAtTime(0.0001, s);
      g.gain.exponentialRampToValueAtTime(0.25, s + 0.02);
      g.gain.exponentialRampToValueAtTime(0.0001, s + 0.35);
      o.connect(g).connect(ctx.destination);
      o.start(s);
      o.stop(s + 0.4);
    }
  } catch {}
}
