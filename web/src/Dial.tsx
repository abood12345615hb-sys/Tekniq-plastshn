import type { ReactNode } from 'react';

/** The round heart of a station card. `value` 0..1 draws the arc; no value leaves only the track. */
export function Dial({ value, busy, children, onPress, label, disabled }: { value?: number; busy?: boolean; children: ReactNode; onPress?: () => void; label?: string; disabled?: boolean }) {
  const inside = (
    <>
      <svg viewBox="0 0 120 120" aria-hidden="true">
        <circle className="track" cx="60" cy="60" r="55" />
        {(value !== undefined || busy) && <circle className="arc" cx="60" cy="60" r="55" pathLength="100" strokeDasharray={`${busy ? 26 : Math.max(0.01, Math.min(1, value!)) * 100} 100`} />}
      </svg>
      <span className="core">{children}</span>
    </>
  );
  const cls = `dial ${busy ? 'busy' : ''} ${onPress ? 'press' : ''}`;
  return onPress ? <button type="button" className={cls} onClick={onPress} disabled={disabled} aria-label={label}>{inside}</button> : <div className={cls}>{inside}</div>;
}

/** Digits that roll into place. Screen readers get the plain text. */
export function Roll({ text, className = '' }: { text: string; className?: string }) {
  return (
    <span className={`roll ${className}`} dir="ltr">
      <span className="hidden">{text}</span>
      {[...text].map((ch, i) => {
        const key = text.length - i; // count from the right, so growing numbers keep their columns
        return ch >= '0' && ch <= '9'
          ? <span key={key} className="digit" aria-hidden="true"><span style={{ transform: `translateY(${-Number(ch) * 10}%)` }}>{'0123456789'.split('').map((d) => <i key={d}>{d}</i>)}</span></span>
          : <span key={key} className="mark-" aria-hidden="true">{ch}</span>;
      })}
    </span>
  );
}
