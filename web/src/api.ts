import { useEffect, useRef, useState } from 'react';
import type { Rate, Seg } from './billing';

export interface User { id: number; name: string; role: 'manager' | 'staff' }
export interface Segment extends Seg { id: number; titleName: string }
export type State = 'waiting' | 'playing' | 'grace' | 'paused' | 'ended' | 'paid' | 'refunded' | 'cancelled';
export interface Session {
  id: number; consoleId: number; consoleName: string; mode: 'auto' | 'manual'; status: string; state: State;
  openedAt: number; endedAt: number | null; limitMinutes: number | null; controllers: number; rate: Rate; segments: Segment[];
  minutes: number; total: number; discount: number; paid: number; due: number; graceUntil?: number;
  frozen: boolean; countedTo: number; userName: string;
}
export interface Console {
  id: number; name: string; type: string; ip: string; hostId: string; rateId: number; rateName: string; position: number; paired: boolean;
  power: 'awake' | 'rest' | 'offline' | 'unknown'; titleName: string; titleId: string; playing: boolean; unbilled: boolean; lastSeen: number;
  command: { kind: 'wake' | 'rest'; state: 'running' | 'failed'; error?: string } | null; session: Session | null;
}
export interface Snapshot {
  now: number; consoles: Console[]; unpaid: Session[]; today?: { income: number; sessions: number };
  settings: { shop_name: string; currency: string; grace_minutes: string; limit_action: string }; user: User;
}
export interface Boot { setup: boolean; user: User | null; users: User[]; shopName: string; demo: boolean; version: string; platform: string; local: boolean }

export class ApiError extends Error { constructor(message: string, readonly status: number) { super(message); } }

export async function api<T = Record<string, never>>(method: string, path: string, body?: unknown): Promise<T> {
  let r: Response;
  try {
    r = await fetch('/api' + path, { method, headers: { 'Content-Type': 'application/json' }, body: body === undefined ? (method === 'GET' ? undefined : '{}') : JSON.stringify(body) });
  } catch {
    throw new ApiError('لا يوجد اتصال بالجهاز الرئيسي', 0);
  }
  const data = await r.json().catch(() => ({}));
  if (!r.ok) {
    if (r.status === 401 && path !== '/login') window.dispatchEvent(new Event('signed-out'));
    throw new ApiError(data.error ?? 'حدث خطأ', r.status);
  }
  return data as T;
}
export const get = <T,>(path: string) => api<T>('GET', path);
export const post = <T = Record<string, never>,>(path: string, body?: unknown) => api<T>('POST', path, body);

const CACHE = 'psshop.last';
const load = (): Snapshot | null => { try { return JSON.parse(localStorage.getItem(CACHE) ?? 'null'); } catch { return null; } };

export interface Live { snap: Snapshot | null; online: boolean; now: () => number }

/** Follows the main device. While it is unreachable, the last known picture stays on screen, frozen. */
export function useLive(): Live {
  const [snap, setSnap] = useState<Snapshot | null>(load);
  const [online, setOnline] = useState(false);
  const skew = useRef(0);
  const last = useRef(0);
  useEffect(() => {
    let es: EventSource | null = null;
    const open = () => {
      es?.close();
      es = new EventSource('/api/stream');
      es.onmessage = (e) => {
        const s: Snapshot = JSON.parse(e.data);
        skew.current = s.now - Date.now();
        last.current = Date.now();
        setSnap(s); setOnline(true);
        try { localStorage.setItem(CACHE, e.data); } catch { /* storage may be full or blocked */ }
      };
      es.onerror = () => {
        setOnline(false);
        // EventSource gives up on an HTTP error; find out whether the login ended.
        if (es?.readyState === EventSource.CLOSED) get('/state').catch(() => {});
      };
    };
    open();
    // The server speaks at least every 10 s. Silence means a dead link the browser has not noticed.
    const watch = setInterval(() => { if (Date.now() - last.current > 25_000) { setOnline(false); last.current = Date.now(); open(); } }, 5000);
    const wake = () => { if (document.visibilityState === 'visible' && Date.now() - last.current > 12_000) open(); };
    document.addEventListener('visibilitychange', wake);
    return () => { es?.close(); clearInterval(watch); document.removeEventListener('visibilitychange', wake); };
  }, []);
  const now = () => (online || !snap ? Date.now() + skew.current : snap.now);
  return { snap, online, now };
}

/** Re-renders every second, for clocks. */
export function useSecond() {
  const [, set] = useState(0);
  useEffect(() => { const t = setInterval(() => set((n) => n + 1), 1000); return () => clearInterval(t); }, []);
}
