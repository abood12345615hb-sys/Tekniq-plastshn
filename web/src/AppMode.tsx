import { Button } from './ui';

declare global { interface Window { PSShopApp?: { changeMode(): void } } }

/** Inside the Android app only: go back to choosing between main device and second screen. */
export const AppMode = () => window.PSShopApp ? <Button onClick={() => window.PSShopApp!.changeMode()}>هذا الهاتف: جهاز رئيسي أم شاشة ثانية؟</Button> : null;
