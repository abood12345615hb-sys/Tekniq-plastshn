// Mirror of internal/billing, so the counter on screen shows exactly what will be charged.
export interface Rate { pricePerHour: number; includedControllers: number; extraPerHour: number; minCharge: number; roundTo: number }
export interface Seg { startedAt: number; endedAt: number | null; controllers: number }

const ms = (s: Seg, now: number) => Math.max(0, (s.endedAt ?? now) - s.startedAt);
const ceilDiv = (a: bigint, b: bigint) => (a + b - 1n) / b;

export const playedMs = (segs: Seg[], now: number) => segs.reduce((n, s) => n + ms(s, now), 0);
export const minutes = (segs: Seg[], now: number) => Math.ceil(playedMs(segs, now) / 60_000);

export function quote(segs: Seg[], r: Rate, now: number): number {
  let weighted = 0n, total = 0n;
  for (const s of segs) {
    const t = BigInt(Math.round(ms(s, now)));
    total += t;
    weighted += t * BigInt(r.pricePerHour + Math.max(0, s.controllers - r.includedControllers) * r.extraPerHour);
  }
  if (total === 0n) return 0;
  let amount = ceilDiv(weighted * ceilDiv(total, 60_000n), total * 60n);
  const step = BigInt(r.roundTo);
  if (step > 1n) amount = ceilDiv(amount, step) * step;
  return Math.max(Number(amount), r.minCharge);
}
