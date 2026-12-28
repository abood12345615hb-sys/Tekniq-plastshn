import { ChartBar } from '@phosphor-icons/react/ChartBar';
import { ClockCounterClockwise } from '@phosphor-icons/react/ClockCounterClockwise';
import { GameController } from '@phosphor-icons/react/GameController';
import { GearSix } from '@phosphor-icons/react/GearSix';
import { SignOut } from '@phosphor-icons/react/SignOut';
import { Sparkle } from '@phosphor-icons/react/Sparkle';
import { useEffect, useState, type CSSProperties } from 'react';
import { AppMode } from './AppMode';
import { Lockup, Logo } from './Brand';
import { LookSheet } from './LookSheet';
import { Sky } from './Sky';
import { get, post, useLive, type Boot, type User } from './api';
import { time } from './format';
import { History } from './History';
import { Reports } from './Reports';
import { Settings } from './Settings';
import { Stations } from './Stations';
import { Button, Field, Form, NumField, Problem, useAct } from './ui';

export const App = () => <><Sky /><Root /></>;

function Root() {
  const [boot, setBoot] = useState<Boot | null>(null);
  const [error, setError] = useState('');
  const load = () => { setError(''); get<Boot>('/boot').then(setBoot, (e) => setError(e.message)); };
  useEffect(() => {
    load();
    const out = () => { try { localStorage.removeItem('psshop.last'); } catch { /* fine */ } load(); };
    window.addEventListener('signed-out', out);
    return () => window.removeEventListener('signed-out', out);
  }, []);
  useEffect(() => { document.title = boot?.shopName ? `${boot.shopName}، تكنيك برو` : 'تكنيك برو'; }, [boot?.shopName]);
  if (!boot) return error ? <div className="gate"><Problem text={`${error}. تأكد أن النظام شغال وأنك على نفس الشبكة.`} retry={load} /></div> : <div className="gate" aria-busy="true" />;
  if (boot.setup) return boot.local ? <Setup onDone={load} /> : <div className="gate"><div className="card"><Logo /><h1>النظام غير جاهز بعد</h1><p>أكمل الإعداد الأول من الجهاز الرئيسي، ثم حدّث هذه الصفحة.</p></div></div>;
  if (!boot.user) return <Login boot={boot} onDone={load} />;
  return <Shell boot={boot} user={boot.user} />;
}

const PAGES = [['stations', 'الأجهزة', GameController], ['history', 'السجل', ClockCounterClockwise], ['reports', 'التقارير', ChartBar], ['settings', 'الإعدادات', GearSix]] as const;

function Shell({ boot, user }: { boot: Boot; user: User }) {
  const live = useLive();
  const [page, setPage] = useState(() => location.hash.slice(1));
  useEffect(() => { const f = () => { setPage(location.hash.slice(1)); scrollTo(0, 0); }; addEventListener('hashchange', f); return () => removeEventListener('hashchange', f); }, []);
  const pages = PAGES.filter(([k]) => user.role === 'manager' || k === 'stations' || k === 'history');
  const at = pages.some(([k]) => k === page) ? page : 'stations';
  const [run] = useAct();
  const [look, setLook] = useState(false);
  const { snap } = live;
  return (
    <div className="shell">
      <header className="top">
        <Lockup />
        <nav aria-label="الصفحات" style={{ '--n': pages.length, '--i': pages.findIndex(([k]) => k === at) } as CSSProperties}><i className="pill" aria-hidden="true" />{pages.map(([k, name, Icon]) => <a key={k} href={'#' + k} aria-current={k === at ? 'page' : undefined}><Icon size={22} weight={k === at ? 'fill' : 'regular'} />{name}</a>)}</nav>
        <button type="button" className="me" onClick={() => setLook(true)}><Sparkle size={20} weight="fill" /><span className="hidden">المظهر والتأثيرات</span></button>
        <button type="button" className="me" onClick={() => run(async () => { await post('/logout'); dispatchEvent(new Event('signed-out')); })}><span>{user.name}</span><SignOut size={20} /><span className="hidden">خروج</span></button>
      </header>
      {boot.demo && <p className="ribbon">وضع التجربة. الأجهزة والأرقام هنا غير حقيقية.</p>}
      {snap && !live.online && <p className="ribbon bad" role="alert">لا يوجد اتصال بالجهاز الرئيسي. المعروض آخر حالة وصلت، {time(snap.now)}.</p>}
      <div className="stage" key={at}>
      {!snap ? <p className="loading">جاري الاتصال</p>
        : at === 'history' ? <History snap={snap} />
        : at === 'reports' ? <Reports currency={snap.settings.currency} />
        : at === 'settings' ? <Settings snap={snap} boot={boot} />
        : <Stations live={live} demo={boot.demo} />}
      </div>
      {look && <LookSheet onClose={() => setLook(false)} />}
    </div>
  );
}

function Login({ boot, onDone }: { boot: Boot; onDone: () => void }) {
  const [id, setId] = useState(() => { const last = Number(localStorage.getItem('psshop.user')); return boot.users.some((u) => u.id === last) ? last : boot.users[0]?.id; });
  const [pin, setPin] = useState('');
  const [run, busy] = useAct();
  const go = async () => { if (await run(() => post('/login', { userId: id, pin }))) { try { localStorage.setItem('psshop.user', String(id)); } catch { /* fine */ } onDone(); } else setPin(''); };
  return (
    <div className="gate"><div className="card">
      <Logo />
      <h1>{boot.shopName || 'أهلاً بك'}</h1>
      <Form onSubmit={go}>
        <fieldset className="choice"><legend>من أنت؟</legend><div>{boot.users.map((u) => <label key={u.id}><input type="radio" name="who" checked={u.id === id} onChange={() => setId(u.id)} /><span>{u.name}</span></label>)}</div></fieldset>
        <NumField label="الرمز" type="password" autoComplete="current-password" autoFocus value={pin} onValue={(v) => setPin(v.slice(0, 8))} hint={boot.demo ? 'في التجربة: المدير 1234، الموظف 1111' : undefined} />
        <Button type="submit" kind="main" className="big" disabled={busy || pin.length < 4}>دخول</Button>
      </Form>
      <AppMode />
    </div></div>
  );
}

function Setup({ onDone }: { onDone: () => void }) {
  const [v, setV] = useState({ shopName: '', currency: 'ريال', price: '', name: 'المدير', pin: '', again: '' });
  const [problem, setProblem] = useState('');
  const [run, busy] = useAct();
  const set = (k: keyof typeof v) => (x: string) => { setProblem(''); setV({ ...v, [k]: x }); };
  const go = async () => {
    if (!Number(v.price)) return setProblem('اكتب سعر الساعة');
    if (v.pin.length < 4) return setProblem('الرمز 4 أرقام على الأقل');
    if (v.pin !== v.again) return setProblem('الرمزان غير متطابقين');
    if (await run(() => post('/setup', { shopName: v.shopName, currency: v.currency, pricePerHour: Number(v.price), name: v.name, pin: v.pin }))) { location.hash = 'settings'; onDone(); }
  };
  return (
    <div className="gate"><div className="card">
      <Logo /><h1>إعداد المحل</h1><p>دقيقة واحدة، وتستطيع تغيير كل شيء لاحقاً.</p>
      <Form onSubmit={go}>
        <Field label="اسم المحل" value={v.shopName} maxLength={60} onChange={(e) => set('shopName')(e.target.value)} />
        <div className="pair"><NumField label="سعر الساعة" value={v.price} onValue={set('price')} hint={Number(v.price) ? `الدقيقة ${(Number(v.price) / 60).toFixed(1).replace('.0', '')}` : undefined} /><Field label="العملة" value={v.currency} maxLength={12} onChange={(e) => set('currency')(e.target.value)} /></div>
        <Field label="اسمك" value={v.name} maxLength={40} onChange={(e) => set('name')(e.target.value)} />
        <div className="pair"><NumField label="رمز المدير" type="password" autoComplete="new-password" value={v.pin} onValue={(x) => set('pin')(x.slice(0, 8))} hint="من 4 إلى 8 أرقام" /><NumField label="أعد كتابة الرمز" type="password" autoComplete="new-password" value={v.again} onValue={(x) => set('again')(x.slice(0, 8))} /></div>
        {problem && <p className="problem" role="alert">{problem}</p>}
        <Button type="submit" kind="main" className="big" disabled={busy}>ابدأ</Button>
      </Form>
    </div></div>
  );
}
