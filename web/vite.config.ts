import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

// Old Android WebViews are common on shop phones, so the output stays conservative.
export default defineConfig({
  plugins: [react()],
  build: { target: ['chrome80', 'safari14'], assetsInlineLimit: 0, emptyOutDir: true },
  server: { proxy: { '/api': 'http://localhost:8790' } },
});
