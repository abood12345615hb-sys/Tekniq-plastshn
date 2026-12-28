import { X } from '@phosphor-icons/react/X';
import { createContext, useCallback, useContext, useEffect, useId, useRef, useState, type ButtonHTMLAttributes, type FormEvent, type InputHTMLAttributes, type ReactNode } from 'react';
import { ApiError } from './api';

/** A dialog: centred on a computer, rising from the bottom edge on a phone. */
export function Sheet({ title, onClose, children, wide }: { title: ReactNode; onClose: () => void; children: ReactNode; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => { const d = ref.current; if (d && !d.open) d.showModal(); return () => d?.close(); }, []);
  return (
    <dialog ref={ref} className={wide ? 'sheet wide' : 'sheet'} aria-labelledby={id} onCancel={(e) => { e.preventDefault(); onClose(); }}
      onMouseDown={(e) => { if (e.target === ref.current) onClose(); }}>
      <div className="sheet-in">
        <header><h2 id={id}>{title}</h2><button type="button" className="icon" onClick={onClose} aria-label="إغلاق"><X size={20} weight="bold" /></button></header>
        {children}
      </div>
    </dialog>
  );
}

const Toasts = createContext<(text: string, bad?: boolean) => void>(() => {});
export const useToast = () => useContext(Toasts);
export function ToastHost({ children }: { children: ReactNode }) {
  const [t, setT] = useState<{ text: string; bad?: boolean; k: number } | null>(null);
  const show = useCallback((text: string, bad?: boolean) => setT({ text, bad, k: Date.now() }), []);
  useEffect(() => { if (!t) return; const h = setTimeout(() => setT(null), t.bad ? 6000 : 3000); return () => clearTimeout(h); }, [t]);
  return <Toasts.Provider value={show}>{children}<div className="toasts" role="status">{t && <p key={t.k} className={t.bad ? 'bad' : ''}>{t.text}</p>}</div></Toasts.Provider>;
}

/** Runs a request once at a time; failures appear as a notice. */
export function useAct() {
  const toast = useToast();
  const [busy, setBusy] = useState(false);
  const lock = useRef(false);
  const run = useCallback(async (f: () => Promise<unknown>, done?: string) => {
    if (lock.current) return false;
    lock.current = true; setBusy(true);
    try { await f(); if (done) toast(done); return true; }
    catch (e) { toast(e instanceof ApiError ? e.message : 'حدث خطأ غير متوقع', true); return false; }
    finally { lock.current = false; setBusy(false); }
  }, [toast]);
  return [run, busy] as const;
}

type B = ButtonHTMLAttributes<HTMLButtonElement> & { kind?: 'main' | 'money' | 'danger' | 'plain' };
export const Button = ({ kind = 'plain', className = '', type = 'button', ...p }: B) => <button type={type} className={`btn ${kind} ${className}`} {...p} />;

type F = InputHTMLAttributes<HTMLInputElement> & { label: string; hint?: ReactNode; unit?: string };
export function Field({ label, hint, unit, ...p }: F) {
  const id = useId();
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <div className="input"><input id={id} aria-describedby={hint ? id + 'h' : undefined} {...p} />{unit && <span>{unit}</span>}</div>
      {hint && <small id={id + 'h'}>{hint}</small>}
    </div>
  );
}

/** Whole numbers only. Arabic digits typed on a phone keyboard are understood. */
export function NumField({ value, onValue, ...p }: Omit<F, 'value' | 'onChange'> & { value: string; onValue: (v: string) => void }) {
  return <Field {...p} inputMode="numeric" autoComplete="off" dir="ltr" value={value} onChange={(e) => onValue(digits(e.target.value))} />;
}
export const digits = (s: string) => s.replace(/[٠-٩]/g, (d) => String(d.charCodeAt(0) - 0x660)).replace(/\D/g, '');

export function Choice<T extends string | number>({ label, value, options, onChange }: { label: string; value: T; options: [T, string][]; onChange: (v: T) => void }) {
  const name = useId();
  return (
    <fieldset className="choice"><legend>{label}</legend><div>
      {options.map(([v, text]) => <label key={v}><input type="radio" name={name} checked={v === value} onChange={() => onChange(v)} /><span>{text}</span></label>)}
    </div></fieldset>
  );
}

export function Check({ label, hint, checked, onChange }: { label: string; hint?: string; checked: boolean; onChange: (v: boolean) => void }) {
  return <label className="check"><input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} /><span>{label}{hint && <small>{hint}</small>}</span></label>;
}

export function Form({ onSubmit, children, className = 'form' }: { onSubmit: () => void; children: ReactNode; className?: string }) {
  return <form className={className} noValidate onSubmit={(e: FormEvent) => { e.preventDefault(); onSubmit(); }}>{children}</form>;
}

export function useLoad<T>(f: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const [turn, setTurn] = useState(0);
  useEffect(() => {
    let on = true;
    setError('');
    f().then((d) => on && setData(d), (e) => on && setError(e instanceof Error ? e.message : 'حدث خطأ'));
    return () => { on = false; };
    // The caller lists what the request depends on.
  }, [...deps, turn]);
  return { data, error, reload: () => setTurn((n) => n + 1) };
}

export function Problem({ text, retry }: { text: string; retry: () => void }) {
  return <div className="empty"><p>{text}</p><Button onClick={retry}>حاول مرة ثانية</Button></div>;
}
