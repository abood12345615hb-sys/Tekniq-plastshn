import { useEffect, useState } from 'react';
import { get, post, type Session, type Snapshot } from './api';
import { day, lengthText, n, stamp, time } from './format';
import { PaySheet } from './Stations';
import { Button, Problem, Sheet, useAct } from './ui';

const STATE: Record<string, string> = { open: 'مفتوحة', ended: 'بانتظار الدفع', paid: 'مدفوعة', refunded: 'مُرجعة', cancelled: 'ملغاة' };

export function History({ snap }: { snap: Snapshot }) {
  const [consoleId, setConsole] = useState(0);
  const [status, setStatus] = useState('');
  const [list, setList] = useState<Session[] | null>(null);
  const [more, setMore] = useState(false);
  const [error, setError] = useState('');
  const [open, setOpen] = useState<Session | null>(null);
  const [turn, setTurn] = useState(0);
  const load = (offset: number) => get<{ sessions: Session[]; more: boolean }>(`/sessions?consoleId=${consoleId}&status=${status}&offset=${offset}`);
  useEffect(() => {
    let on = true;
    setError('');
    load(0).then((r) => { if (on) { setList(r.sessions); setMore(r.more); } }, (e) => on && setError(e.message));
    return () => { on = false; };
  }, [consoleId, status, turn]);
  const [run, busy] = useAct();
  const next = () => run(async () => { const r = await load(list!.length); setList([...list!, ...r.sessions]); setMore(r.more); });

  let last = '';
  return (
    <main className="page">
      <h1>السجل</h1>
      <div className="filters">
        <label>الجهاز<select value={consoleId} onChange={(e) => setConsole(Number(e.target.value))}><option value={0}>كل الأجهزة</option>{snap.consoles.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}</select></label>
        <label>الحالة<select value={status} onChange={(e) => setStatus(e.target.value)}><option value="">الكل</option>{Object.entries(STATE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></label>
      </div>
      {error ? <Problem text={error} retry={() => setTurn(turn + 1)} /> : !list ? <p className="loading">جاري التحميل</p> : list.length === 0 ? <div className="empty"><p>لا توجد جلسات هنا.</p></div> : (
        <ul className="log">{list.map((s) => {
          const d = day(s.openedAt), head = d !== last; last = d;
          return (
            <li key={s.id}>{head && <h2>{d}</h2>}
              <button type="button" onClick={() => setOpen(s)}>
                <span className="who"><strong>{s.consoleName}</strong><small><bdi>{games(s)}</bdi></small></span>
                <span className="when">{time(s.openedAt)}<small>{lengthText(s.minutes)}</small></span>
                <span className="amount">{n(s.total - s.discount)}<small className={s.status}>{STATE[s.status]}</small></span>
              </button>
            </li>
          );
        })}</ul>
      )}
      {more && <Button className="big" disabled={busy} onClick={next}>عرض المزيد</Button>}
      {open && <Detail s={open} snap={snap} onClose={(changed) => { setOpen(null); if (changed) setTurn(turn + 1); }} />}
    </main>
  );
}

const games = (s: Session) => [...new Set(s.segments.map((g) => g.titleName).filter(Boolean))].join('، ') || (s.mode === 'manual' ? 'حساب يدوي' : 'لم تُفتح لعبة');

function Detail({ s, snap, onClose }: { s: Session; snap: Snapshot; onClose: (changed: boolean) => void }) {
  const [run, busy] = useAct();
  const [sure, setSure] = useState(false);
  const [pay, setPay] = useState(false);
  const manager = snap.user.role === 'manager';
  const act = async (name: string, done: string) => { if (await run(() => post(`/sessions/${s.id}/${name}`), done)) onClose(true); };
  if (pay) return <PaySheet s={s} snap={snap} onClose={() => onClose(true)} />;
  return (
    <Sheet title={s.consoleName} onClose={() => onClose(false)}>
      <div className="form">
        <dl className="bill lines">
          <div><dt>البداية</dt><dd>{stamp(s.openedAt)}</dd></div>
          {s.endedAt && <div><dt>النهاية</dt><dd>{stamp(s.endedAt)}</dd></div>}
          <div><dt>المدة</dt><dd>{lengthText(s.minutes)}</dd></div>
          <div><dt>سعر الساعة</dt><dd>{n(s.rate.pricePerHour)}</dd></div>
          {s.discount > 0 && <div><dt>خصم</dt><dd>{n(-s.discount)}</dd></div>}
          <div className="sum"><dt>{STATE[s.status]}</dt><dd><b>{n(s.total - s.discount)}</b> {snap.settings.currency}</dd></div>
        </dl>
        {s.segments.length > 0 && <section><h3>فترات اللعب</h3><ul className="parts">{s.segments.filter((g) => g.endedAt !== g.startedAt).map((g) => <li key={g.id}><bdi>{g.titleName || 'حساب يدوي'}</bdi><span>من {time(g.startedAt)} {g.endedAt ? `إلى ${time(g.endedAt)}` : 'حتى الآن'}{g.controllers !== 2 && `، ${g.controllers} أيدي`}</span></li>)}</ul></section>}
        {s.status === 'ended' && <Button kind="money" className="big" onClick={() => setPay(true)}>استلام المبلغ</Button>}
        {manager && (s.status === 'paid' || s.status === 'ended') && (sure
          ? <div className="ask"><p>{s.status === 'paid' ? `يُخصم ${n(s.paid)} من دخل اليوم، وتبقى العملية في السجل.` : 'تُلغى الجلسة ولا يُستلم مبلغها.'}</p>
              <Button kind="danger" disabled={busy} onClick={() => (s.status === 'paid' ? act('refund', 'أُرجع المبلغ') : act('cancel', 'أُلغيت الجلسة'))}>{s.status === 'paid' ? 'إرجاع المبلغ' : 'إلغاء الجلسة'}</Button><Button onClick={() => setSure(false)}>رجوع</Button></div>
          : <Button className="quiet" onClick={() => setSure(true)}>{s.status === 'paid' ? 'إرجاع المبلغ للزبون' : 'إلغاء بدون استلام'}</Button>)}
      </div>
    </Sheet>
  );
}
