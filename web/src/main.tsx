import '@fontsource-variable/alexandria/wght.css';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import './styles.css';
import { ToastHost } from './ui';

createRoot(document.getElementById('root')!).render(<ToastHost><App /></ToastHost>);
