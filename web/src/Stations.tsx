import { GameController } from '@phosphor-icons/react/GameController';
import { Moon } from '@phosphor-icons/react/Moon';
import { Power } from '@phosphor-icons/react/Power';
import { Timer } from '@phosphor-icons/react/Timer';
import { SlidersHorizontal } from '@phosphor-icons/react/SlidersHorizontal';
import { CheckFat } from '@phosphor-icons/react/CheckFat';
import { WifiSlash } from '@phosphor-icons/react/WifiSlash';
import { WarningCircle } from '@phosphor-icons/react/WarningCircle';
import { useEffect, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode } from 'react';
import { api, post, useSecond, type Console, type Live, type Session, type Snapshot } from './api';
import { playedMs, quote } from './billing';
import { clock, lengthText, minutesText, n, short, time } from './format';
import { cover } from './art';
import { Dial, Roll } from './Dial';
import { cue } from './look';
import { Button, Check, Choice, Form, NumField, Sheet, useAct, useToast } from './ui';

const WARN = 5 * 60_000;

export function figures(s: Session, now: number) {
  const at = s.frozen ? s.countedTo : now;
  const played = playedMs(s.segments, at);
  const total = quote(s.segments, s.rate, at);
  const left = s.limitMinutes ? s.limitMinutes * 60_000 - played : null;
  return { played, total, left, due: total - s.paid };
}

type Look = { bar: 'rest' | 'on' | 'play' | 'alert' | 'off'; fill: number; text: string; alert?: boolean };
function look(c: Console, now: number): Look {
  const s = c.session;
  if (c.command?.state === 'running') return { bar: c.command.kind === 'wake' ? 'play' : 'rest', fill: 1, text: c.command.kind === 'wake' ? 'جاري التشغيل' : 'جاري إدخاله في السكون' };
  if (s) {
    const { left } = figures(s, now);
    if (s.frozen) return { bar: 'off', fill: 1, text: `لا يرد على الشبكة. العداد واقف عند ${time(s.countedTo)}`, alert: true };
    if (s.state === 'paused') return { bar: 'on', fill: 1, text: 'موقوف مؤقتاً' };
    if (s.state === 'waiting') return { bar: 'on', fill: 1, text: 'ينتظر فتح اللعبة' };
    if (s.state === 'grace') return { bar: 'on', fill: 1, text: `خرج من اللعبة. تُقفل الجلسة بعد ${short((s.graceUntil ?? now) - now)}` };
    const game = s.segments[s.segments.length - 1]?.titleName || (s.mode === 'manual' ? 'حساب يدوي' : 'يلعب');
    if (left !== null && left <= 0) return { bar: 'alert', fill: 1, text: 'انتهى الوقت المحدد', alert: true };
    if (left !== null) return { bar: left <= WARN ? 'alert' : 'play', fill: left / (s.limitMinutes! * 60_000), text: game };
    return { bar: 'play', fill: (figures(s, now).played % 3_600_000) / 3_600_000, text: game };
  }
  if (c.unbilled) return { bar: 'alert', fill: 1, text: `${c.titleName} شغالة بدون حساب`, alert: true };
  switch (c.power) {
    case 'rest': return { bar: 'rest', fill: 1, text: 'في السكون' };
    case 'awake': return { bar: 'on', fill: 1, text: c.titleName || 'شغال بدون لعبة' };
    case 'offline': return { bar: 'off', fill: 1, text: 'مطفأ أو لا يرد على الشبكة' };
  }
  return { bar: 'off', fill: 1, text: 'جاري الاتصال' };
}

type Open = { kind: 'start' | 'options' | 'end'; id: number } | { kind: 'pay'; session: Session } | null;

export function Stations({ live, demo }: { live: Live; demo: boolean }) {
  useSecond();
  const [open, setOpen] = useState<Open>(null);
  const snap = live.snap!;
  const now = live.now();
  const close = () => setOpen(null);
  const target = open && open.kind !== 'pay' ? snap.consoles.find((c) => c.id === open.id) : undefined;
  useBell(snap, now, live.online);
  const playing = snap.consoles.filter((c) => c.session?.state === 'playing').length;

  return (
    <main className="stations">
      <h1 className="hidden">الأجهزة</h1>
      <section className="overview" aria-label="ملخص">
        <div className="welcome"><p>{snap.settings.shop_name || 'صالتك الآن'}</p>
          <div className="seats" role="img" aria-label={`${playing} يلعب الآن من ${snap.consoles.length}`}>{snap.consoles.map((c) => <i key={c.id} className={c.session?.state === 'playing' ? 'on' : c.power === 'rest' ? 'rest' : ''} />)}</div>
          <span><b>{playing}</b> يلعب الآن من {snap.consoles.length}</span></div>
        {snap.today && <div className="income"><span>دخل اليوم</span><p><Roll text={n(snap.today.income)} /> <small>{snap.settings.currency}</small></p></div>}
      </section>
      {snap.unpaid.length > 0 && (
        <section aria-labelledby="unpaid" className="slips">
          <h2 id="unpaid">بانتظار الدفع</h2>
          <ul>{snap.unpaid.map((s) => (
            <li key={s.id}>
              <div><strong>{s.consoleName}</strong><span>{minutesText(s.minutes)}، {time(s.endedAt!)}</span></div>
              <b>{n(Math.abs(s.due))}</b>
              <Button kind="money" disabled={!live.online} onClick={() => setOpen({ kind: 'pay', session: s })}>{s.due < 0 ? 'إرجاع' : 'استلام'}</Button>
            </li>
          ))}</ul>
        </section>
      )}
      {snap.consoles.length === 0
        ? <div className="empty"><GameController size={40} /><p>لا توجد أجهزة بعد.{snap.user.role === 'manager' ? ' أضف أول جهاز PS4 من الإعدادات.' : ' اطلب من المدير إضافتها.'}</p>{snap.user.role === 'manager' && <a className="btn main" href="#settings">إضافة جهاز</a>}</div>
        : <ul className="slabs">{snap.consoles.map((c, i) => <Slab key={c.id} i={i} c={c} now={now} currency={snap.settings.currency} online={live.online} demo={demo} open={setOpen} />)}</ul>}
      {open?.kind === 'start' && target && <StartSheet c={target} currency={snap.settings.currency} onClose={close} />}
      {open?.kind === 'options' && target?.session && <OptionsSheet s={target.session} now={now} manager={snap.user.role === 'manager'} onClose={close} />}
      {open?.kind === 'end' && target?.session && <EndSheet c={target} s={target.session} now={now} snap={snap} onClose={close} onEnded={(s) => setOpen(s ? { kind: 'pay', session: s } : null)} />}
      {open?.kind === 'pay' && <PaySheet s={open.session} snap={snap} onClose={close} />}
    </main>
  );
}

/** Light and tilt follow a mouse; touch screens skip it. */
function follow(e: PointerEvent<HTMLElement>) {
  if (e.pointerType !== 'mouse' || document.documentElement.dataset.fx === 'off') return;
  const el = e.currentTarget, b = el.getBoundingClientRect(), x = (e.clientX - b.left) / b.width, y = (e.clientY - b.top) / b.height;
  el.style.setProperty('--mx', `${x * 100}%`); el.style.setProperty('--my', `${y * 100}%`);
  el.style.setProperty('--rx', `${(0.5 - y) * 5}deg`); el.style.setProperty('--ry', `${(x - 0.5) * 5}deg`);
}
const settle = (e: PointerEvent<HTMLElement>) => { e.currentTarget.style.setProperty('--rx', '0deg'); e.currentTarget.style.setProperty('--ry', '0deg'); };

function Slab({ c, i, now, currency, online, demo, open }: { c: Console; i: number; now: number; currency: string; online: boolean; demo: boolean; open: (o: Open) => void }) {
  const [run, busy] = useAct();
  const toast = useToast();
  const s = c.session;
  const v = look(c, now);
  const f = s && figures(s, now);
  const off = busy || !online;
  const waiting = c.command?.state === 'running';
  const fresh = useStarted(s);
  const command = (kind: 'wake' | 'rest') => run(() => post(`/consoles/${c.id}/command`, { kind }));
  const act = (name: string) => run(() => post(`/sessions/${s!.id}/${name}`));
  const start = () => open({ kind: 'start', id: c.id });
  const bill = () => run(async () => {
    const r = await post<{ warning?: string }>('/sessions', { consoleId: c.id, mode: 'auto', controllers: 2 });
    if (r.warning) toast(r.warning, true);
  });
  const title = s?.segments[s.segments.length - 1]?.titleName || (c.playing ? c.titleName : '');
  const lit = !!s || c.unbilled;

  let dial: ReactNode, foot: ReactNode;
  if (s && f) {
    dial = (
      <Dial value={s.state === 'waiting' ? undefined : v.fill} busy={waiting}>
        <Roll className="clock" text={clock(f.played)} />
        <small>{f.left === null ? 'وقت مفتوح' : s.state === 'waiting' ? lengthText(s.limitMinutes!) : f.left > 0 ? `باقي ${short(f.left)}` : `زاد ${short(-f.left)}`}</small>
      </Dial>
    );
    foot = <>
      {s.state === 'paused' ? <Button kind="main" disabled={off} onClick={() => act('resume')}>استئناف</Button> : <Button kind="main" disabled={off} onClick={() => open({ kind: 'end', id: c.id })}>إنهاء وحساب</Button>}
      <Button className="round" disabled={off} onClick={() => open({ kind: 'options', id: c.id })} aria-label={`خيارات ${c.name}`} title="خيارات"><SlidersHorizontal size={22} /></Button>
    </>;
  } else if (c.unbilled) {
    dial = <Dial busy={waiting}><WarningCircle size={44} weight="light" /></Dial>;
    foot = <><Button kind="main" disabled={off} onClick={bill}>ابدأ الحساب</Button><Button disabled={off || waiting || !c.paired} onClick={() => command('rest')}><Moon size={18} />سكون</Button></>;
  } else if (c.power === 'rest') {
    dial = c.paired
      ? <Dial busy={waiting} onPress={() => command('wake')} disabled={off || waiting} label={`تشغيل ${c.name}`}><Power size={40} /><small>{waiting ? 'لحظات' : 'تشغيل'}</small></Dial>
      : <Dial><Moon size={40} weight="light" /></Dial>;
    foot = <Button disabled={off || waiting} onClick={start}><Timer size={19} />تشغيل بوقت محدد</Button>;
  } else if (c.power === 'awake') {
    dial = <Dial busy={waiting}><GameController size={44} weight="light" /></Dial>;
    foot = <><Button disabled={off || waiting} onClick={start}><Timer size={19} />بوقت محدد</Button><Button disabled={off || waiting || !c.paired} onClick={() => command('rest')}><Moon size={18} />سكون</Button></>;
  } else {
    dial = <Dial busy={c.power === 'unknown'}><WifiSlash size={40} weight="light" /></Dial>;
    foot = <Button disabled={off} onClick={start}>بدء يدوي</Button>;
  }

  return (
    <li className={`slab ${v.bar} ${lit ? 'lit' : ''} ${v.alert ? 'loud' : ''} ${fresh ? 'fresh' : ''}`} style={{ ...(lit ? cover(title || c.name) : {}), '--d': i } as CSSProperties} onPointerMove={follow} onPointerLeave={settle}>
      <div className="face">
        <header>
          <h2>{c.name}</h2>
          {s && s.controllers !== 2 && <span className="pads"><GameController size={16} weight="fill" />{s.controllers}</span>}
        </header>
        {dial}
        <p className="what">{v.alert && <WarningCircle size={18} weight="fill" />}<bdi>{v.text}</bdi></p>
        <p className="money">{s && f ? <><b>{n(f.total)}</b> {currency}{s.paid > 0 && <small>، مدفوع {n(s.paid)}</small>}</> : <span>{c.paired || c.power === 'offline' || c.power === 'unknown' ? c.rateName : 'العداد يعمل، والتشغيل يحتاج ربط الجهاز'}</span>}</p>
        <div className="actions">{foot}</div>
        {c.command?.state === 'failed' && (
          <div className="failed" role="alert"><p>{c.command.kind === 'wake' ? 'تعذر التشغيل.' : 'تعذر إدخاله في السكون.'} {c.command.error}</p>
            <div className="actions"><Button kind="main" disabled={off} onClick={() => command(c.command!.kind)}>إعادة المحاولة</Button>
            <Button disabled={off} onClick={() => run(() => post(`/consoles/${c.id}/dismiss`))}>إخفاء</Button></div></div>
        )}
        {demo && <DemoStrip c={c} />}
      </div>
    </li>
  );
}

/** True for a moment after play begins, so the card can light up. */
function useStarted(s: Session | null) {
  const was = useRef(s?.state === 'playing');
  const [on, setOn] = useState(false);
  const playing = s?.state === 'playing';
  useEffect(() => {
    if (playing && !was.current) { cue.start(); setOn(true); const t = setTimeout(() => setOn(false), 1400); was.current = true; return () => clearTimeout(t); }
    was.current = playing;
  }, [playing]);
  return on;
}

const GAMES = ['EA SPORTS FC 25', 'Grand Theft Auto V', 'Tekken 7', 'YouTube'];
function DemoStrip({ c }: { c: Console }) {
  const [run] = useAct();
  const send = (v: string) => v && run(() => post(`/demo/${c.id}`, v.startsWith('g:') ? { action: 'game', title: v.slice(2) } : { action: v }));
  return (
    <label className="demo">الزبون في التجربة
      <select value="" onChange={(e) => send(e.target.value)}>
        <option value="">اختر ما يفعله</option>
        {GAMES.map((g) => <option key={g} value={'g:' + g}>يفتح {g}</option>)}
        <option value="home">يخرج من اللعبة</option>
        <option value="rest">يطفئ الجهاز</option>
        <option value="cable">{c.power === 'offline' ? 'تعود الشبكة' : 'تنقطع الشبكة'}</option>
      </select>
    </label>
  );
}

/** Rings once when a limited session nears its end, and again when time is up. */
function useBell(snap: Snapshot, now: number, online: boolean) {
  const rung = useRef<Record<number, number>>({});
  const first = useRef(true);
  useEffect(() => {
    if (!online) return;
    let ring = 0;
    const live = new Set<number>();
    for (const c of snap.consoles) {
      const s = c.session;
      if (!s || s.state !== 'playing' || !s.limitMinutes) continue;
      live.add(s.id);
      const left = figures(s, now).left!;
      const stage = left <= 0 ? 2 : left <= WARN && s.limitMinutes > 5 ? 1 : 0;
      if (stage > (rung.current[s.id] ?? 0)) ring = Math.max(ring, stage);
      rung.current[s.id] = stage;
    }
    // With automatic rest the server closes the bill at zero, so the session vanishes instead of turning red.
    for (const id of Object.keys(rung.current).map(Number)) if (!live.has(id)) { if (rung.current[id] === 1 && snap.unpaid.some((u) => u.id === id)) ring = 2; delete rung.current[id]; }
    if (ring && !first.current) cue.alarm(ring * 2);
    first.current = false;
  });
}
const Pads = ({ value, onChange }: { value: number; onChange: (v: number) => void }) =>
  <Choice label="أيدي التحكم" value={value} onChange={onChange} options={[[1, '1'], [2, '2'], [3, '3'], [4, '4']]} />;

function StartSheet({ c, currency, onClose }: { c: Console; currency: string; onClose: () => void }) {
  const offline = c.power === 'offline' || c.power === 'unknown';
  const [limit, setLimit] = useState(offline ? 0 : 60);
  const [custom, setCustom] = useState('');
  const [pads, setPads] = useState(2);
  const [prepaid, setPrepaid] = useState('');
  const [manual, setManual] = useState(offline);
  const [run, busy] = useAct();
  const toast = useToast();
  const minutes = limit === -1 ? Number(custom) : limit;
  const wake = c.power === 'rest' && c.paired;
  const go = () => {
    if (limit === -1 && !minutes) return toast('اكتب عدد الدقائق', true);
    run(async () => {
      const r = await post<{ warning?: string }>('/sessions', { consoleId: c.id, mode: manual ? 'manual' : 'auto', limitMinutes: minutes, controllers: pads, prepaid: Number(prepaid), wake });
      if (r.warning) toast(r.warning, true);
      onClose();
    });
  };
  return (
    <Sheet title={c.name} onClose={onClose}>
      <Form onSubmit={go}>
        <Choice label="الوقت" value={limit} onChange={setLimit} options={[[0, 'مفتوح'], [30, 'نصف ساعة'], [60, 'ساعة'], [120, 'ساعتان'], [-1, 'مدة أخرى']]} />
        {limit === -1 && <NumField label="المدة" unit="دقيقة" value={custom} onValue={setCustom} autoFocus />}
        <Pads value={pads} onChange={setPads} />
        <NumField label="مدفوع مقدماً (اختياري)" unit={currency} value={prepaid} onValue={setPrepaid} />
        <Check label="احسب من الآن" hint="استخدمه إذا كان الجهاز لا يرد على الشبكة. بدونه يبدأ العداد مع فتح اللعبة." checked={manual} onChange={setManual} />
        <Button type="submit" kind="main" className="big" disabled={busy}>{wake ? 'تشغيل الجهاز' : manual ? 'ابدأ العداد' : 'جاهز للعب'}</Button>
      </Form>
    </Sheet>
  );
}

function OptionsSheet({ s, now, manager, onClose }: { s: Session; now: number; manager: boolean; onClose: () => void }) {
  const [run, busy] = useAct();
  const [custom, setCustom] = useState('');
  const [sure, setSure] = useState(false);
  const f = figures(s, now);
  const act = async (name: string, body?: unknown, done?: string) => { if (await run(() => post(`/sessions/${s.id}/${name}`, body), done)) onClose(); };
  const base = s.limitMinutes ?? Math.ceil(f.played / 60_000);
  return (
    <Sheet title={`خيارات ${s.consoleName}`} onClose={onClose}>
      <div className="form">
        <section><h3>الوقت</h3><p>{s.limitMinutes ? `المدة ${lengthText(s.limitMinutes)}` : 'مفتوح'}</p>
          <div className="row">
            <Button disabled={busy} onClick={() => act('limit', { value: base + 30 }, 'تم تمديد الوقت')}>زيادة نصف ساعة</Button>
            <Button disabled={busy} onClick={() => act('limit', { value: base + 60 }, 'تم تمديد الوقت')}>زيادة ساعة</Button>
            {s.limitMinutes && <Button disabled={busy} onClick={() => act('limit', { value: 0 }, 'أصبح الوقت مفتوحاً')}>وقت مفتوح</Button>}
          </div>
          <Form className="inline" onSubmit={() => custom && act('limit', { value: Number(custom) }, 'تم تحديد الوقت')}>
            <NumField label="أو حدد المدة كاملة من بداية اللعب" unit="دقيقة" value={custom} onValue={setCustom} /><Button type="submit" disabled={busy || !custom}>تحديد</Button>
          </Form>
        </section>
        <section><Pads value={s.controllers} onChange={(v) => run(() => post(`/sessions/${s.id}/controllers`, { value: v }), 'تم تغيير عدد الأيدي')} /></section>
        {s.state !== 'paused' && s.state !== 'waiting' && <Button disabled={busy} onClick={() => act('pause', {}, 'توقف العداد')}>إيقاف العداد مؤقتاً</Button>}
        {manager && (sure
          ? <div className="ask"><p>تُلغى الجلسة ولا يُحسب عليها مبلغ{s.paid > 0 && `، ويُرجع للزبون ${n(s.paid)}`}.</p><Button kind="danger" disabled={busy} onClick={() => act('cancel', {}, 'أُلغيت الجلسة')}>إلغاء الجلسة</Button><Button onClick={() => setSure(false)}>رجوع</Button></div>
          : <Button className="quiet" onClick={() => setSure(true)}>إلغاء الجلسة بدون حساب</Button>)}
      </div>
    </Sheet>
  );
}

function EndSheet({ c, s, now, snap, onClose, onEnded }: { c: Console; s: Session; now: number; snap: Snapshot; onClose: () => void; onEnded: (s: Session | null) => void }) {
  const canRest = c.paired && c.power === 'awake';
  const [rest, setRest] = useState(canRest);
  const [run, busy] = useAct();
  const toast = useToast();
  const f = figures(s, now);
  const go = () => run(async () => {
    const r = await post<{ session: Session | null; warning?: string }>(`/sessions/${s.id}/end`, { rest: rest && canRest });
    if (r.warning) toast(r.warning, true);
    if (!r.session) toast('اللعب أقل من دقيقة، فلم يُحسب مبلغ');
    onEnded(r.session);
  });
  return (
    <Sheet title={`إنهاء ${s.consoleName}`} onClose={onClose}>
      <div className="form">
        <div className="bill"><p>{lengthText(Math.ceil(f.played / 60_000))}</p><p className="sum"><b>{n(f.total)}</b> {snap.settings.currency}</p></div>
        {canRest && <Check label="إدخال الجهاز في السكون" checked={rest} onChange={setRest} />}
        <Button kind="main" className="big" disabled={busy} onClick={go}>إنهاء الجلسة</Button>
      </div>
    </Sheet>
  );
}

export function PaySheet({ s, snap, onClose }: { s: Session; snap: Snapshot; onClose: () => void }) {
  const [got, setGot] = useState('');
  const [off, setOff] = useState('');
  const [run, busy] = useAct();
  const cur = snap.settings.currency;
  const discount = Math.min(Number(off), s.total);
  const due = s.total - discount - s.paid;
  const change = Number(got) - due;
  const [done, setDone] = useState(false);
  const pay = async () => {
    if (!(await run(() => api('POST', `/sessions/${s.id}/pay`, { discount })))) return;
    cue.pay(); setDone(true); setTimeout(onClose, 1500);
  };
  if (done) return (
    <Sheet title="" onClose={onClose}>
      <div className="paid" role="status"><Dial value={1}><CheckFat size={46} weight="fill" /></Dial><p><b>{n(Math.abs(due))}</b> {cur}</p><span>{due < 0 ? 'أُرجع للزبون' : 'تم الاستلام'}، {s.consoleName}</span></div>
    </Sheet>
  );
  return (
    <Sheet title={`حساب ${s.consoleName}`} onClose={onClose}>
      <Form onSubmit={pay}>
        <dl className="bill lines">
          <div><dt>{lengthText(s.minutes)}</dt><dd>{n(s.total)}</dd></div>
          {discount > 0 && <div><dt>خصم</dt><dd>{n(-discount)}</dd></div>}
          {s.paid > 0 && <div><dt>مدفوع مقدماً</dt><dd>{n(-s.paid)}</dd></div>}
          <div className="sum"><dt>{due < 0 ? 'أرجع للزبون' : 'المطلوب'}</dt><dd><b>{n(Math.abs(due))}</b> {cur}</dd></div>
        </dl>
        {due > 0 && <NumField label="استلمت من الزبون (لحساب الباقي)" unit={cur} value={got} onValue={setGot} hint={got ? (change >= 0 ? `الباقي للزبون ${n(change)}` : `ناقص ${n(-change)}`) : undefined} />}
        {snap.user.role === 'manager' && s.total > 0 && <NumField label="خصم (اختياري)" unit={cur} value={off} onValue={setOff} />}
        <Button type="submit" kind="money" className="big" disabled={busy}>{due < 0 ? `أرجعت ${n(-due)}` : due === 0 ? 'إقفال الحساب' : `استلمت ${n(due)}`}</Button>
        <Button onClick={onClose}>لاحقاً</Button>
      </Form>
    </Sheet>
  );
}
