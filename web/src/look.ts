import { useSyncExternalStore } from 'react';

export interface Look { theme: 'auto' | 'dark' | 'light'; fx: boolean; sound: boolean }
const KEY = 'tekniq.look';
const read = (): Look => {
  let saved: Partial<Look> = {};
  try { saved = JSON.parse(localStorage.getItem(KEY) ?? '{}'); } catch { /* defaults */ }
  return { theme: 'auto', fx: true, sound: true, ...saved };
};
let look = read();
const subs = new Set<() => void>();
const light = matchMedia('(prefers-color-scheme: light)');

export const isDark = () => look.theme === 'dark' || (look.theme === 'auto' && !light.matches);
function apply() {
  const d = document.documentElement;
  d.dataset.theme = isDark() ? 'dark' : 'light';
  d.dataset.fx = look.fx ? 'on' : 'off';
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', isDark() ? '#050a1c' : '#eef2f9');
}
apply();
light.addEventListener?.('change', () => { apply(); subs.forEach((f) => f()); });

export function setLook(change: Partial<Look>) {
  look = { ...look, ...change };
  try { localStorage.setItem(KEY, JSON.stringify(look)); } catch { /* lasts until reload */ }
  apply();
  subs.forEach((f) => f());
}
export const useLook = () => useSyncExternalStore((f) => { subs.add(f); return () => { subs.delete(f); }; }, () => look);

// ---- sound: short synthesised cues, no files
let audio: AudioContext | null = null;
type Note = [freq: number, at: number, length: number, volume?: number, kind?: OscillatorType];
function play(notes: Note[]) {
  try {
    audio ??= new AudioContext();
    void audio.resume();
    for (const [f, at, len, vol = 0.12, kind = 'triangle'] of notes) {
      const o = audio.createOscillator(), g = audio.createGain(), t = audio.currentTime + at;
      o.type = kind; o.frequency.value = f; o.connect(g).connect(audio.destination);
      g.gain.setValueAtTime(0.0001, t); g.gain.exponentialRampToValueAtTime(vol, t + 0.015); g.gain.exponentialRampToValueAtTime(0.0001, t + len);
      o.start(t); o.stop(t + len + 0.02);
    }
  } catch { /* sound is a bonus */ }
}
export const cue = {
  start: () => look.sound && play([[392, 0, 0.5, 0.06, 'sine'], [587, 0.1, 0.6, 0.06, 'sine'], [784, 0.2, 0.9, 0.05, 'sine']]),
  pay: () => look.sound && play([[1047, 0, 0.5, 0.07, 'sine'], [1568, 0.09, 0.9, 0.06, 'sine']]),
  /** The time alarm is part of the job, so it ignores the sound switch. */
  alarm: (times: number) => play(Array.from({ length: times }, (_, i): Note => [880, i * 0.35, 0.3, 0.25, 'sine'])),
};
