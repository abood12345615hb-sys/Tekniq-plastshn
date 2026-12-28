import { cue, setLook, useLook } from './look';
import { Check, Choice, Sheet } from './ui';

export function LookSheet({ onClose }: { onClose: () => void }) {
  const look = useLook();
  return (
    <Sheet title="المظهر" onClose={onClose}>
      <div className="form">
        <Choice label="الوضع" value={look.theme} onChange={(theme) => setLook({ theme })} options={[['dark', 'داكن'], ['light', 'فاتح'], ['auto', 'مثل الجهاز']]} />
        <Check label="التأثيرات المتحركة" hint="أوقفها إذا كان الهاتف بطيئاً أو لتوفير البطارية." checked={look.fx} onChange={(fx) => setLook({ fx })} />
        <Check label="أصوات البدء والدفع" hint="تنبيه انتهاء الوقت يعمل دائماً." checked={look.sound} onChange={(sound) => { setLook({ sound }); cue.pay(); }} />
      </div>
    </Sheet>
  );
}
