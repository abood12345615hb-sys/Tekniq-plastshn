const num = new Intl.NumberFormat('en-US');
export const n = (v: number) => num.format(v);

const pad = (v: number) => String(v).padStart(2, '0');
export function clock(ms: number) {
  const s = Math.max(0, Math.floor(ms / 1000));
  return `${pad(Math.floor(s / 3600))}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}`;
}
export function short(ms: number) {
  const s = Math.max(0, Math.ceil(ms / 1000));
  const h = Math.floor(s / 3600);
  return h ? `${h}:${pad(Math.floor(s / 60) % 60)}:${pad(s % 60)}` : `${Math.floor(s / 60)}:${pad(s % 60)}`;
}

const rules = new Intl.PluralRules('ar');
type Forms = [one: string, two: string, few: string, many: string];
function count(v: number, [one, two, few, many]: Forms) {
  if (v === 1) return one;
  if (v === 2) return two;
  return `${n(v)} ${rules.select(v) === 'few' ? few : many}`;
}
export const minutesText = (v: number) => count(v, ['دقيقة واحدة', 'دقيقتان', 'دقائق', 'دقيقة']);
export const hoursText = (v: number) => count(v, ['ساعة', 'ساعتان', 'ساعات', 'ساعة']);
export const sessionsText = (v: number) => count(v, ['جلسة واحدة', 'جلستان', 'جلسات', 'جلسة']);
export function lengthText(min: number) {
  const h = Math.floor(min / 60), m = min % 60;
  if (!h) return minutesText(m);
  return m ? `${hoursText(h)} و${minutesText(m)}` : hoursText(h);
}

const df = (o: Intl.DateTimeFormatOptions) => new Intl.DateTimeFormat('ar-u-nu-latn-ca-gregory', o);
const fTime = df({ hour: 'numeric', minute: '2-digit' });
const fDay = df({ weekday: 'long', day: 'numeric', month: 'long' });
const fWeekday = df({ weekday: 'long' });
const fFull = df({ day: 'numeric', month: 'numeric', hour: 'numeric', minute: '2-digit' });
export const time = (t: number) => fTime.format(t);
export const day = (t: number) => fDay.format(t);
export const dayShort = (iso: string) => { const d = new Date(iso + 'T12:00:00'); return `${fWeekday.format(d)} ${d.getDate()}`; };
export const stamp = (t: number) => fFull.format(t);
