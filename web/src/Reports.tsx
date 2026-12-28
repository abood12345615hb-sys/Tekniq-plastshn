import { useState } from 'react';
import { get } from './api';
import { dayShort, lengthText, n, sessionsText, stamp } from './format';
import { Button, Choice, Problem, useAct, useLoad } from './ui';

interface Named { name: string; income: number; minutes: number; sessions: number }
interface Report {
  days: { date: string; income: number; minutes: number }[]; hours: number[]; dayStartHour: number; consoles: Named[]; staff: Named[]; games: Named[];
  income: number; previousIncome: number; refunds: number; minutes: number; sessions: number; discounts: number; unpaid: number;
}

export function Reports({ currency }: { currency: string }) {
  const [days, setDays] = useState(7);
  const { data: r, error, reload } = useLoad(() => get<Report>(`/manage/report?days=${days}`), [days]);
  return (
    <main className="page">
      <h1>التقارير</h1>
      <Choice label="الفترة" value={days} onChange={setDays} options={[[1, 'اليوم'], [7, 'آخر 7 أيام'], [30, 'آخر 30 يوماً']]} />
      {error ? <Problem text={error} retry={reload} /> : !r ? <p className="loading">جاري التحميل</p> : <>
        <section className="headline">
          <p className="big-sum"><b>{n(r.income)}</b> {currency}</p>
          <p>{sessionsText(r.sessions)}، {lengthText(r.minutes)} لعب{compare(r)}</p>
          {(r.unpaid > 0 || r.discounts > 0 || r.refunds > 0) && <p className="aside">{[r.unpaid > 0 && `لم يُستلم بعد ${n(r.unpaid)}`, r.discounts > 0 && `خصومات ${n(r.discounts)}`, r.refunds > 0 && `مبالغ مُرجعة ${n(r.refunds)}`].filter(Boolean).join('، ')}</p>}
        </section>
        {r.days.length > 1 && <section><h2>الدخل حسب اليوم</h2><Bars rows={r.days.map((d) => ({ key: d.date, label: dayShort(d.date), value: d.income, text: `${n(d.income)} ${currency}` }))} every={r.days.length > 10 ? 5 : 1} /></section>}
        <section><h2>ساعات الازدحام</h2>
          <Bars rows={r.hours.map((_, i) => { const h = (i + r.dayStartHour) % 24; return { key: String(h), label: hour(h), value: r.hours[h], text: `${hour(h)}: ${lengthText(r.hours[h])}` }; })} every={3} /></section>
        <div className="split">
          <Table title="الأجهزة" rows={r.consoles} currency={currency} cols="full" />
          <div>
            <section><h2>أكثر الألعاب لعباً</h2>{r.games.length ? <ol className="rank">{r.games.map((g) => <li key={g.name}><bdi>{g.name}</bdi><i style={{ width: `${(g.minutes / r.games[0].minutes) * 100}%` }} /><span>{lengthText(g.minutes)}</span></li>)}</ol> : <p>لا توجد ألعاب في هذه الفترة.</p>}</section>
            <Table title="من استلم المبالغ" rows={r.staff} currency={currency} />
          </div>
        </div>
      </>}
      <Events />
    </main>
  );
}

const hour = (h: number) => `${h % 12 || 12} ${h < 12 ? 'ص' : 'م'}`;
function compare(r: Report) {
  if (!r.previousIncome) return '';
  const p = Math.round(((r.income - r.previousIncome) / r.previousIncome) * 100);
  return p === 0 ? '، مثل الفترة السابقة' : `، ${p > 0 ? 'أكثر' : 'أقل'} بـ${Math.abs(p)}% من الفترة السابقة`;
}

function Bars({ rows, every }: { rows: { key: string; label: string; value: number; text: string }[]; every: number }) {
  const top = Math.max(1, ...rows.map((r) => r.value));
  const best = rows.findIndex((r) => r.value === top);
  const [at, setAt] = useState<number | null>(null);
  const shown = rows[at ?? (best < 0 ? 0 : best)];
  return (
    <figure className="bars" onMouseLeave={() => setAt(null)}>
      <figcaption>{shown.value ? <>{at === null && 'الأعلى: '}{rows.length === 24 ? shown.text : `${shown.label}، ${shown.text}`}</> : 'لا توجد بيانات في هذه الفترة'}</figcaption>
      <ol className={rows.length <= 10 ? 'few' : ''}>{rows.map((r, i) => (
        <li key={r.key}><button type="button" aria-label={`${r.label}: ${r.text}`} className={i === (at ?? best) ? 'on' : ''} onMouseEnter={() => setAt(i)} onFocus={() => setAt(i)} onClick={() => setAt(i)}><i style={{ height: `${Math.max(r.value ? 2 : 0, (r.value / top) * 100)}%` }} /></button>
          <span>{i % every === 0 ? r.label : ''}</span></li>
      ))}</ol>
    </figure>
  );
}

function Table({ title, rows, currency, cols }: { title: string; rows: Named[]; currency: string; cols?: 'full' }) {
  return (
    <section><h2>{title}</h2>
      {rows.length === 0 ? <p>لا توجد بيانات في هذه الفترة.</p> : (
        <table><thead><tr><th scope="col">الاسم</th>{cols && <><th scope="col">الجلسات</th><th scope="col">الساعات</th></>}<th scope="col">{currency}</th></tr></thead>
          <tbody>{rows.map((r) => <tr key={r.name}><th scope="row">{r.name}</th>{cols && <><td>{n(r.sessions)}</td><td>{n(Math.round(r.minutes / 6) / 10)}</td></>}<td>{n(r.income)}</td></tr>)}</tbody></table>
      )}
    </section>
  );
}

interface Event { id: number; at: number; type: string; console: string; user: string; detail: string }
const EVENTS: Record<string, string> = {
  'session-open': 'فتح جلسة', 'session-auto': 'بدأ العداد مع اللعبة', 'session-end': 'انتهت الجلسة', 'session-paid': 'استلم المبلغ', 'session-refund': 'أرجع المبلغ', 'session-cancel': 'ألغى الجلسة',
  'session-pause': 'أوقف العداد مؤقتاً', 'session-resume': 'استأنف العداد', 'session-controllers': 'غيّر عدد الأيدي', 'session-limit': 'غيّر الوقت المحدد', 'session-dropped': 'لعب أقل من دقيقة، لم يُحسب', 'time-up': 'انتهى الوقت المحدد',
  'gap-not-billed': 'انقطاع طويل لم يُحسب', 'idle-rest': 'سكون تلقائي لعدم اللعب', wake: 'تشغيل', rest: 'سكون', 'wake-failed': 'فشل التشغيل', 'rest-failed': 'فشل السكون', 'console-offline': 'انقطع الجهاز عن الشبكة',
  'console-added': 'أضاف جهازاً', 'console-removed': 'حذف جهازاً', 'console-paired': 'ربط الجهاز', 'rate-saved': 'حفظ سعراً', 'user-added': 'أضاف مستخدماً', 'user-saved': 'عدّل مستخدماً',
};
function Events() {
  const [list, setList] = useState<Event[] | null>(null);
  const [done, setDone] = useState(false);
  const [run, busy] = useAct();
  const load = () => run(async () => { const r = await get<{ events: Event[] }>(`/manage/events?before=${list?.length ? list[list.length - 1].id : 0}`); setList([...(list ?? []), ...r.events]); setDone(r.events.length < 100); });
  return (
    <section><h2>سجل العمليات</h2><p>كل أمر وتغيير، ومن قام به.</p>
      {list && <ul className="events">{list.map((e) => <li key={e.id}><time>{stamp(e.at)}</time><span>{[e.console, EVENTS[e.type] ?? e.type].filter(Boolean).join('، ')}{e.user ? ` (${e.user})` : ''}{(e.type.endsWith('failed') || e.type.startsWith('rate') || e.type.startsWith('user')) && e.detail ? `: ${e.detail}` : ''}</span></li>)}</ul>}
      {!done && <Button disabled={busy} onClick={load}>{list ? 'عرض الأقدم' : 'عرض السجل'}</Button>}
    </section>
  );
}
