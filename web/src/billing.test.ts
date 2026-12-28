import { expect, test } from 'vitest';
import { minutes, playedMs, quote, type Rate } from './billing';

const rate = (o: Partial<Rate> = {}): Rate => ({ pricePerHour: 600, includedControllers: 2, extraPerHour: 0, minCharge: 0, roundTo: 1, ...o });
const seg = (seconds: number, controllers = 2) => ({ startedAt: 0, endedAt: seconds * 1000, controllers });

// The same cases as internal/billing/billing_test.go: the panel must show what the server charges.
test.each([
  ['45 minutes at 600/hour', [seg(2700)], rate(), 450],
  ['80 minutes at 900/hour', [seg(4800)], rate({ pricePerHour: 900 }), 1200],
  ['a started minute is a whole minute', [seg(61)], rate(), 20],
  ['seconds add up before rounding', [seg(30), seg(30)], rate(), 10],
  ['no play costs nothing', [], rate({ minCharge: 100 }), 0],
  ['minimum charge', [seg(120)], rate({ minCharge: 100 }), 100],
  ['money step', [seg(2820)], rate({ roundTo: 50 }), 500],
  ['extra controllers', [seg(1800, 2), seg(1800, 4)], rate({ extraPerHour: 120 }), 720],
  ['price not divisible by 60', [seg(3600)], rate({ pricePerHour: 700 }), 700],
])('%s', (_n, segs, r, want) => expect(quote(segs, r, 0)).toBe(want));

test('open segment runs until now and never backwards', () => {
  const open = [{ startedAt: 1000, endedAt: null, controllers: 2 }];
  expect(playedMs(open, 11_000)).toBe(10_000);
  expect(playedMs(open, 0)).toBe(0);
  expect(minutes(open, 62_000)).toBe(2);
});
