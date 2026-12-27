import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  build: { outDir: '../internal/web/dist', emptyOutDir: true, chunkSizeWarningLimit: 900 },
  // Host and Origin must match: start the server with --allow-host <dev host>:5173.
  server: { proxy: { '/api': { target: 'http://127.0.0.1:9001', changeOrigin: false } } },
});
