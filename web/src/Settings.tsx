import qrcode from 'qrcode-generator';
import { useMemo, useState } from 'react';
import { api, get, post, type Boot, type Console, type Snapshot, type User } from './api';
import { n } from './format';
import { AppMode } from './AppMode';
import { Button, Check, Choice, Field, Form, NumField, Problem, Sheet, digits, useAct, useLoad, useToast } from './ui';

const TABS = [['consoles', 'الأجهزة'], ['rates', 'الأسعار'], ['users', 'المستخدمون'], ['titles', 'الألعاب والتطبيقات'], ['general', 'عام'], ['phone', 'فتح من الهاتف'], ['backup', 'النسخ الاحتياطي']] as const;
type Tab = (typeof TABS)[number][0];

export function Settings({ snap, boot }: { snap: Snapshot; boot: Boot }) {
  const [tab, setTab] = useState<Tab>('consoles');
  return (
    <main className="page settings">
      <h1>الإعدادات</h1>
      <nav aria-label="أقسام الإعدادات">{TABS.map(([k, v]) => <button key={k} type="button" aria-current={k === tab ? 'page' : undefined} onClick={() => setTab(k)}>{v}</button>)}</nav>
      <div>
        {tab === 'consoles' && <Consoles snap={snap} />}
        {tab === 'rates' && <Rates currency={snap.settings.currency} />}
        {tab === 'users' && <Users me={snap.user} />}
        {tab === 'titles' && <Titles />}
        {tab === 'general' && <General boot={boot} />}
        {tab === 'phone' && <Phone />}
        {tab === 'backup' && <Backup boot={boot} />}
      </div>
    </main>
  );
}

interface Rate { id: number; name: string; pricePerHour: number; includedControllers: number; extraPerHour: number; minCharge: number; roundTo: number; consoles: number }
const loadRates = () => get<{ rates: Rate[] }>('/manage/rates');

// ---- consoles

function Consoles({ snap }: { snap: Snapshot }) {
  const [open, setOpen] = useState<{ kind: 'find' } | { kind: 'edit'; c?: Console; ip?: string; hostId?: string } | { kind: 'pair'; id: number } | null>(null);
  const close = () => setOpen(null);
  const pairing = open?.kind === 'pair' ? snap.consoles.find((c) => c.id === open.id) : undefined;
  return (
    <section>
      <h2>أجهزة PS4</h2>
      <p>العداد يعمل بمجرد إضافة الجهاز. الربط مطلوب فقط للتشغيل والسكون من اللوحة.</p>
      {snap.consoles.length > 0 && <ul className="items">{snap.consoles.map((c) => (
        <li key={c.id}><div><strong>{c.name}</strong><span><bdi dir="ltr">{c.ip}</bdi>، سعر {c.rateName}، {c.paired ? 'مربوط' : 'غير مربوط'}</span></div>
          <div className="row"><Button kind={c.paired ? 'plain' : 'main'} onClick={() => setOpen({ kind: 'pair', id: c.id })}>{c.paired ? 'إعادة الربط' : 'ربط'}</Button><Button onClick={() => setOpen({ kind: 'edit', c })}>تعديل</Button></div></li>
      ))}</ul>}
      <div className="row"><Button kind="main" onClick={() => setOpen({ kind: 'find' })}>بحث عن أجهزة</Button><Button onClick={() => setOpen({ kind: 'edit' })}>إضافة بعنوان IP</Button></div>
      {open?.kind === 'find' && <Find onClose={close} onPick={(f) => setOpen({ kind: 'edit', ip: f.ip, hostId: f.hostId })} />}
      {open?.kind === 'edit' && <EditConsole {...open} count={snap.consoles.length} onClose={close} onAdded={(id) => setOpen({ kind: 'pair', id })} />}
      {pairing && <Pair c={pairing} onClose={close} />}
    </section>
  );
}

interface Found { ip: string; hostId: string; name: string; knownAs: string }
function Find({ onClose, onPick }: { onClose: () => void; onPick: (f: Found) => void }) {
  const { data, error, reload } = useLoad(() => post<{ found: Found[] }>('/manage/discover'), []);
  const [again, setAgain] = useState(0);
  return (
    <Sheet title="أجهزة PS4 على الشبكة" onClose={onClose} key={again}>
      <div className="form">
        {error ? <Problem text={error} retry={reload} /> : !data ? <p className="loading">جاري البحث، ثوانٍ قليلة</p> : data.found.length === 0
          ? <div className="empty"><p>لم يظهر أي جهاز. تأكد أن PS4 شغال وعلى نفس شبكة هذا الجهاز، ثم ابحث مرة ثانية.</p></div>
          : <ul className="items">{data.found.map((f) => <li key={f.hostId}><div><strong><bdi>{f.name}</bdi></strong><span><bdi dir="ltr">{f.ip}</bdi>{f.knownAs && `، مضاف باسم ${f.knownAs}`}</span></div>{!f.knownAs && <Button kind="main" onClick={() => onPick(f)}>إضافة</Button>}</li>)}</ul>}
        {data && <Button onClick={() => { reload(); setAgain(again + 1); }}>بحث مرة ثانية</Button>}
      </div>
    </Sheet>
  );
}

function EditConsole({ c, ip: ip0, hostId, count, onClose, onAdded }: { c?: Console; ip?: string; hostId?: string; count: number; onClose: () => void; onAdded: (id: number) => void }) {
  const { data } = useLoad(loadRates, []);
  const [name, setName] = useState(c?.name ?? `طاولة ${count + 1}`);
  const [ip, setIp] = useState(c?.ip ?? ip0 ?? '');
  const [rate, setRate] = useState(c?.rateId ?? 0);
  const [position, setPosition] = useState(String(c?.position ?? ''));
  const [sure, setSure] = useState(false);
  const [run, busy] = useAct();
  const rateId = rate || data?.rates[0]?.id || 0;
  const save = () => run(async () => {
    const r = await api<{ id: number }>(c ? 'PUT' : 'POST', '/manage/consoles' + (c ? `/${c.id}` : ''), { name, ip, hostId: hostId ?? '', rateId, position: Number(position) });
    if (c) onClose(); else onAdded(r.id);
  }, c ? 'تم الحفظ' : 'أُضيف الجهاز');
  return (
    <Sheet title={c ? `تعديل ${c.name}` : 'إضافة جهاز'} onClose={onClose}>
      <Form onSubmit={save}>
        <Field label="الاسم" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
        <Field label="عنوان IP" dir="ltr" inputMode="decimal" placeholder="192.168.1.20" value={ip} onChange={(e) => setIp(e.target.value)} hint="تجده في PS4 من Settings ثم Network ثم View Connection Status" />
        <label className="field">السعر<select value={rateId} onChange={(e) => setRate(Number(e.target.value))}>{data?.rates.map((r) => <option key={r.id} value={r.id}>{r.name}، {n(r.pricePerHour)} في الساعة</option>)}</select></label>
        {c && <NumField label="ترتيبه في الشاشة" value={position} onValue={setPosition} />}
        <Button type="submit" kind="main" className="big" disabled={busy || !data}>{c ? 'حفظ' : 'إضافة'}</Button>
        {c && (sure ? <div className="ask"><p>يختفي الجهاز من الشاشة وتبقى حساباته في السجل.</p><Button kind="danger" disabled={busy} onClick={async () => { if (await run(() => api('DELETE', `/manage/consoles/${c.id}`), 'حُذف الجهاز')) onClose(); }}>حذف الجهاز</Button><Button onClick={() => setSure(false)}>رجوع</Button></div>
          : <Button className="quiet" onClick={() => setSure(true)}>حذف الجهاز</Button>)}
      </Form>
    </Sheet>
  );
}

function Pair({ c, onClose }: { c: Console; onClose: () => void }) {
  const { data, error, reload } = useLoad(() => get<{ accounts: { id: number; label: string }[]; loginUrl: string }>('/manage/psn'), []);
  const [account, setAccount] = useState(0);
  const [adding, setAdding] = useState(false);
  const [link, setLink] = useState('');
  const [pin, setPin] = useState('');
  const [run, busy] = useAct();
  const toast = useToast();
  if (error) return <Sheet title={`ربط ${c.name}`} onClose={onClose}><Problem text={error} retry={reload} /></Sheet>;
  const id = account || data?.accounts[0]?.id || 0;
  const needAccount = data && (adding || !data.accounts.length);
  const addAccount = () => run(async () => { const r = await post<{ id: number }>('/manage/psn', { link }); setAccount(r.id); setAdding(false); setLink(''); reload(); }, 'حُفظ الحساب');
  const pair = async () => {
    if (pin.length !== 8) return toast('رقم الربط من 8 أرقام', true);
    if (await run(() => post(`/manage/consoles/${c.id}/pair`, { accountId: id, pin }), 'تم الربط')) onClose();
  };
  return (
    <Sheet title={`ربط ${c.name}`} onClose={onClose} wide>
      <ol className="steps">
        <li><h3>فعّل هذه الخيارات على PS4</h3>
          <ul dir="ltr"><li>Settings › Power Save Settings › Set Features Available in Rest Mode › <b>Stay Connected to the Internet</b></li><li>Settings › Power Save Settings › Set Features Available in Rest Mode › <b>Enable Turning On PS4 from Network</b></li><li>Settings › Remote Play Connection Settings › <b>Enable Remote Play</b></li></ul></li>
        <li><h3>حساب PSN المستخدم على الجهاز</h3>
          {!data ? <p className="loading">جاري التحميل</p> : needAccount ? (
            <Form onSubmit={addAccount}>
              <p>هذه الخطوة وحدها تحتاج إنترنت، ومرة واحدة لكل حساب. كلمة المرور تكتبها في صفحة سوني فقط.</p>
              <a className="btn" href={data.loginUrl} target="_blank" rel="noreferrer">افتح صفحة دخول سوني</a>
              <Field label="بعد الدخول تظهر صفحة فيها كلمة redirect. انسخ عنوانها كاملاً والصقه هنا" dir="ltr" value={link} onChange={(e) => setLink(e.target.value)} placeholder="https://remoteplay.dl.playstation.net/..." autoComplete="off" />
              <div className="row"><Button type="submit" kind="main" disabled={busy}>حفظ الحساب</Button>{data.accounts.length > 0 && <Button onClick={() => setAdding(false)}>رجوع</Button>}</div>
            </Form>
          ) : <div className="row"><label className="field">الحساب<select value={id} onChange={(e) => setAccount(Number(e.target.value))}>{data.accounts.map((a) => <option key={a.id} value={a.id}>{a.label}</option>)}</select></label><Button onClick={() => setAdding(true)}>حساب آخر</Button></div>}
        </li>
        <li><h3>رقم الربط</h3>
          <p>على PS4 افتح <bdi dir="ltr">Settings › Remote Play Connection Settings › Add Device</bdi> واكتب الرقم الظاهر.</p>
          <Form className="inline" onSubmit={pair}><NumField label="الرقم من 8 خانات" value={pin} maxLength={9} onValue={(v) => setPin(v.slice(0, 8))} /><Button type="submit" kind="main" disabled={busy || !id || !!needAccount}>{busy ? 'جاري الربط' : 'ربط'}</Button></Form></li>
      </ol>
    </Sheet>
  );
}

// ---- prices

function Rates({ currency }: { currency: string }) {
  const { data, error, reload } = useLoad(loadRates, []);
  const [edit, setEdit] = useState<Rate | 'new' | null>(null);
  if (error) return <Problem text={error} retry={reload} />;
  return (
    <section><h2>الأسعار</h2><p>السعر الجديد يسري على الجلسات القادمة. من يلعب الآن يكمل بسعره.</p>
      <ul className="items">{data?.rates.map((r) => <li key={r.id}><div><strong>{r.name}</strong><span>{n(r.pricePerHour)} {currency} في الساعة، عدد الأجهزة {r.consoles}</span></div><Button onClick={() => setEdit(r)}>تعديل</Button></li>)}</ul>
      <Button kind="main" onClick={() => setEdit('new')}>إضافة سعر</Button>
      {edit && <EditRate r={edit === 'new' ? undefined : edit} currency={currency} onClose={() => { setEdit(null); reload(); }} />}
    </section>
  );
}

function EditRate({ r, currency, onClose }: { r?: Rate; currency: string; onClose: () => void }) {
  const [name, setName] = useState(r?.name ?? '');
  const [per, setPer] = useState<60 | 1>(r && r.pricePerHour % 60 === 0 ? 1 : 60);
  const [price, setPrice] = useState(r ? String(r.pricePerHour % 60 === 0 ? r.pricePerHour / 60 : r.pricePerHour) : '');
  const [extra, setExtra] = useState(String(r?.extraPerHour || ''));
  const [included, setIncluded] = useState(r?.includedControllers ?? 2);
  const [min, setMin] = useState(String(r?.minCharge || ''));
  const [round, setRound] = useState(String(r?.roundTo ?? 1));
  const [run, busy] = useAct();
  const hourly = per === 1 ? Number(price) * 60 : Number(price);
  const switchPer = (v: 60 | 1) => { if (price && v !== per) setPrice(String(v === 1 ? Math.round(Number(price) / 60) : Number(price) * 60)); setPer(v); };
  const save = async () => { if (await run(() => api(r ? 'PUT' : 'POST', '/manage/rates' + (r ? `/${r.id}` : ''), { name, pricePerHour: hourly, includedControllers: included, extraPerHour: Number(extra), minCharge: Number(min), roundTo: Number(round) || 1 }), 'حُفظ السعر')) onClose(); };
  return (
    <Sheet title={r ? `تعديل ${r.name}` : 'سعر جديد'} onClose={onClose}>
      <Form onSubmit={save}>
        <Field label="الاسم" value={name} placeholder="عادي، غرفة خاصة" onChange={(e) => setName(e.target.value)} />
        <Choice label="طريقة كتابة السعر" value={per} onChange={(v) => switchPer(v as 60 | 1)} options={[[1, 'بالدقيقة'], [60, 'بالساعة']]} />
        <NumField label={per === 1 ? 'سعر الدقيقة' : 'سعر الساعة'} unit={currency} value={price} onValue={setPrice} hint={hourly ? (per === 1 ? `الساعة ${n(hourly)}` : `نصف الساعة ${n(Math.ceil(hourly / 2))}`) : undefined} />
        <Choice label="السعر يشمل حتى" value={included} onChange={setIncluded} options={[[1, 'يد واحدة'], [2, 'يدين'], [4, '4 أيدي']]} />
        <NumField label="زيادة لكل يد إضافية في الساعة" unit={currency} value={extra} onValue={setExtra} />
        <NumField label="أقل مبلغ للجلسة" unit={currency} value={min} onValue={setMin} />
        <NumField label="تقريب المبلغ للأعلى إلى أقرب" unit={currency} value={round} onValue={setRound} hint="مثلاً 50 تجعل 470 تصبح 500. اكتب 1 لعدم التقريب." />
        <Button type="submit" kind="main" className="big" disabled={busy}>حفظ</Button>
        {r && <Button className="quiet" disabled={busy} onClick={async () => { if (await run(() => api('DELETE', `/manage/rates/${r.id}`), 'حُذف السعر')) onClose(); }}>حذف السعر</Button>}
      </Form>
    </Sheet>
  );
}

// ---- users

type Row = User & { active: boolean };
const ROLE = { manager: 'مدير', staff: 'موظف' };
function Users({ me }: { me: User }) {
  const { data, error, reload } = useLoad(() => get<{ users: Row[] }>('/manage/users'), []);
  const [edit, setEdit] = useState<Row | 'new' | null>(null);
  if (error) return <Problem text={error} retry={reload} />;
  return (
    <section><h2>المستخدمون</h2><p>الموظف يشغّل الأجهزة ويستلم المبالغ. الخصم والإلغاء والتقارير والإعدادات للمدير.</p>
      <ul className="items">{data?.users.map((u) => <li key={u.id}><div><strong>{u.name}</strong><span>{ROLE[u.role]}{!u.active && '، موقوف'}{u.id === me.id && '، أنت'}</span></div><Button onClick={() => setEdit(u)}>تعديل</Button></li>)}</ul>
      <Button kind="main" onClick={() => setEdit('new')}>إضافة مستخدم</Button>
      {edit && <EditUser u={edit === 'new' ? undefined : edit} onClose={() => { setEdit(null); reload(); }} />}
    </section>
  );
}
function EditUser({ u, onClose }: { u?: Row; onClose: () => void }) {
  const [name, setName] = useState(u?.name ?? '');
  const [role, setRole] = useState<User['role']>(u?.role ?? 'staff');
  const [pin, setPin] = useState('');
  const [active, setActive] = useState(u?.active ?? true);
  const [run, busy] = useAct();
  const save = async () => { if (await run(() => api(u ? 'PUT' : 'POST', '/manage/users' + (u ? `/${u.id}` : ''), { name, role, pin, active }), 'تم الحفظ')) onClose(); };
  return (
    <Sheet title={u ? `تعديل ${u.name}` : 'مستخدم جديد'} onClose={onClose}>
      <Form onSubmit={save}>
        <Field label="الاسم" value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
        <Choice label="الصلاحية" value={role} onChange={setRole} options={[['staff', 'موظف'], ['manager', 'مدير']]} />
        <NumField label={u ? 'رمز جديد (اتركه فارغاً ليبقى كما هو)' : 'رمز الدخول'} type="password" autoComplete="new-password" value={pin} onValue={(v) => setPin(v.slice(0, 8))} hint="من 4 إلى 8 أرقام" />
        {u && <Check label="يستطيع الدخول" checked={active} onChange={setActive} />}
        <Button type="submit" kind="main" className="big" disabled={busy}>حفظ</Button>
      </Form>
    </Sheet>
  );
}

// ---- titles

function Titles() {
  const { data, error, reload } = useLoad(() => get<{ titles: { id: string; name: string; billable: boolean }[] }>('/manage/titles'), []);
  const [run, busy] = useAct();
  if (error) return <Problem text={error} retry={reload} />;
  return (
    <section><h2>الألعاب والتطبيقات</h2><p>كل ما فُتح على الأجهزة يظهر هنا. المفعّل يبدأ معه العداد، والباقي مجاني مثل يوتيوب.</p>
      {data?.titles.length === 0 && <div className="empty"><p>لم تُفتح أي لعبة بعد.</p></div>}
      <div className="checks">{data?.titles.map((t) => <Check key={t.id} label={t.name} checked={t.billable} onChange={(v) => { if (!busy) void run(() => api('PUT', `/manage/titles/${encodeURIComponent(t.id)}`, { billable: v })).then(reload); }} />)}</div>
    </section>
  );
}

// ---- general, phone, backup

interface Info { settings: Record<string, string>; addresses: string[]; port: number; canQuit: boolean; autostart?: boolean }
const loadInfo = () => get<Info>('/manage/settings');

function General({ boot }: { boot: Boot }) {
  const { data, error, reload } = useLoad(loadInfo, []);
  if (error) return <Problem text={error} retry={reload} />;
  return data && <GeneralForm info={data} boot={boot} />;
}
function GeneralForm({ info, boot }: { info: Info; boot: Boot }) {
  const [v, setV] = useState(info.settings);
  const [auto, setAuto] = useState(info.autostart);
  const [sure, setSure] = useState(false);
  const [run, busy] = useAct();
  const set = (k: string) => (x: string) => setV({ ...v, [k]: x });
  const save = () => {
    const { backup_dir: _, ...rest } = v;
    run(() => api('PUT', '/manage/settings', auto === undefined ? rest : { ...rest, autostart: String(auto) }), 'تم الحفظ');
  };
  return (
    <section><h2>عام</h2>
      <Form onSubmit={save}>
        <Field label="اسم المحل" value={v.shop_name} maxLength={60} onChange={(e) => set('shop_name')(e.target.value)} />
        <Field label="العملة" value={v.currency} maxLength={12} onChange={(e) => set('currency')(e.target.value)} />
        <NumField label="مهلة تبديل اللعبة" unit="دقيقة" value={v.grace_minutes} onValue={set('grace_minutes')} hint="بعد الخروج من اللعبة يقف العداد. إذا فُتحت لعبة ثانية خلال هذه المدة تكمل نفس الجلسة." />
        <Choice label="عند انتهاء الوقت المحدد" value={v.limit_action} onChange={set('limit_action')} options={[['rest', 'أنهِ الجلسة وأدخله في السكون'], ['alert', 'نبّه فقط']]} />
        <NumField label="سكون تلقائي إذا بقي الجهاز بدون لعبة" unit="دقيقة" value={v.idle_rest_minutes} onValue={set('idle_rest_minutes')} hint="اكتب 0 لإيقافه" />
        <label className="field">بداية يوم العمل<select value={v.day_start_hour} onChange={(e) => set('day_start_hour')(e.target.value)}>{Array.from({ length: 13 }, (_, h) => <option key={h} value={h}>{h === 0 ? '12 منتصف الليل' : h === 12 ? '12 ظهراً' : `${h} صباحاً`}</option>)}</select><small>ما قبل هذه الساعة يُحسب على اليوم السابق في التقارير.</small></label>
        {auto !== undefined && <Check label="تشغيل النظام مع بداية ويندوز" checked={auto} onChange={setAuto} />}
        <Button type="submit" kind="main" className="big" disabled={busy}>حفظ</Button>
      </Form>
      {info.canQuit && boot.local && (sure
        ? <div className="ask"><p>يتوقف العداد على كل الأجهزة حتى تشغّل البرنامج مرة ثانية.</p><Button kind="danger" disabled={busy} onClick={() => run(() => post('/manage/quit'), 'توقف النظام. يمكنك إغلاق النافذة')}>إيقاف النظام</Button><Button onClick={() => setSure(false)}>رجوع</Button></div>
        : <Button className="quiet" onClick={() => setSure(true)}>إيقاف النظام</Button>)}
      <AppMode />
      <p className="aside">تكنيك برو، الإصدار <bdi dir="ltr">{boot.version}</bdi></p>
    </section>
  );
}

function Phone() {
  const { data, error, reload } = useLoad(loadInfo, []);
  if (error) return <Problem text={error} retry={reload} />;
  return (
    <section><h2>فتح من الهاتف</h2><p>صِل الهاتف بنفس شبكة الواي فاي، ثم امسح الرمز بالكاميرا أو اكتب العنوان في المتصفح. وفي تطبيق الأندرويد اختر «شاشة ثانية» فيجد هذا الجهاز وحده.</p>
      {data?.addresses.length === 0 && <div className="empty"><p>هذا الجهاز غير متصل بشبكة الآن.</p></div>}
      <ul className="qrs">{data?.addresses.map((a) => <li key={a}><Qr text={a} /><bdi dir="ltr">{a}</bdi></li>)}</ul>
    </section>
  );
}
function Qr({ text }: { text: string }) {
  const { size, path } = useMemo(() => {
    const q = qrcode(0, 'M'); q.addData(text); q.make();
    const size = q.getModuleCount(); let path = '';
    for (let y = 0; y < size; y++) for (let x = 0; x < size; x++) if (q.isDark(y, x)) path += `M${x + 4} ${y + 4}h1v1h-1z`;
    return { size: size + 8, path };
  }, [text]);
  return <svg viewBox={`0 0 ${size} ${size}`} role="img" aria-label={`رمز ${text}`} shapeRendering="crispEdges"><rect width={size} height={size} fill="#fff" /><path d={path} fill="#000" /></svg>;
}

function Backup({ boot }: { boot: Boot }) {
  const { data, error, reload } = useLoad(() => get<{ files: string[] }>('/manage/backup'), []);
  const info = useLoad(loadInfo, []);
  const [dir, setDir] = useState<string | null>(null);
  const [file, setFile] = useState<File | null>(null);
  const [run, busy] = useAct();
  const toast = useToast();
  if (error) return <Problem text={error} retry={reload} />;
  const latest = data?.files[0] && digits(data.files[0]).replace(/(\d{4})(\d\d)(\d\d)/, '$1-$2-$3');
  const restore = async () => {
    const ok = await run(async () => {
      const r = await fetch('/api/manage/backup/restore', { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file });
      const j = await r.json().catch(() => ({}));
      if (!r.ok) { toast(j.error ?? 'تعذرت الاستعادة', true); throw null; }
    }).catch(() => false);
    if (ok) { toast('تمت الاستعادة'); setTimeout(() => location.reload(), 800); }
  };
  return (
    <>
      <section><h2>النسخ الاحتياطي</h2><p>يحفظ النظام نسخة كل يوم تلقائياً ويبقي آخر 14 نسخة.{latest && <> آخرها <bdi dir="ltr">{latest}</bdi>.</>}</p>
        <div className="row"><a className="btn main" href="/api/manage/backup/download" download>تنزيل نسخة الآن</a><Button disabled={busy} onClick={() => run(async () => { await post('/manage/backup'); reload(); }, 'حُفظت نسخة')}>حفظ نسخة هنا</Button></div>
        {boot.platform === 'windows' && info.data && <Form className="inline" onSubmit={() => run(() => api('PUT', '/manage/settings', { backup_dir: dir ?? '' }), 'تم الحفظ')}>
          <Field label="مجلد لنسخة ثانية، مثل فلاش USB" dir="ltr" placeholder="E:\Backup" value={dir ?? info.data.settings.backup_dir} onChange={(e) => setDir(e.target.value)} /><Button type="submit" disabled={busy || dir === null}>حفظ</Button></Form>}
      </section>
      <section><h2>استعادة نسخة</h2><p>تحل النسخة محل كل البيانات الحالية. تُحفظ البيانات الحالية جانباً قبل ذلك. إذا كانت النسخة من جهاز آخر فستحتاج إعادة ربط أجهزة PS4.</p>
        <label className="field">ملف النسخة<input type="file" accept=".db,application/octet-stream" onChange={(e) => setFile(e.target.files?.[0] ?? null)} /></label>
        {file && <div className="ask"><p>استعادة <bdi dir="ltr">{file.name}</bdi>؟</p><Button kind="danger" disabled={busy} onClick={restore}>{busy ? 'جاري الاستعادة' : 'استعادة'}</Button></div>}
      </section>
    </>
  );
}
