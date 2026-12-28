import type { CSSProperties } from 'react';

// Every game gets its own cover: one of these palettes, placed by a hash of its name.
const COVERS = [
  ['#3cc4ff', '#1b55e0', '#061a4d'], ['#22d3a6', '#0b6b86', '#04222f'], ['#8f6bff', '#3a22b0', '#0d0a38'], ['#ff7a5c', '#a81c4b', '#2a0720'],
  ['#ffbe6b', '#b85c1f', '#2d1307'], ['#ff74c8', '#6d25bd', '#1c083a'], ['#a5e06a', '#12805a', '#05271f'], ['#a9ecff', '#2f86a6', '#082430'],
];
const hash = (s: string) => { let h = 7; for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0; return h; };

export function cover(title: string): CSSProperties {
  const h = hash(title), [a, b, c] = COVERS[h % COVERS.length];
  return { '--a': a, '--b': b, '--c': c, '--x': `${8 + (h >> 4) % 22}%`, '--y': `${35 + (h >> 9) % 40}%` } as CSSProperties;
}
