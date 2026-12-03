import { fileURLToPath, URL } from 'node:url';
import { defineConfig } from 'vite';
import vue from '@vitejs/plugin-vue';

// Self-contained build (no Vben monorepo): the eight Phlogo pages are plain
// Vue3 + Element Plus components and import only '#/' relative files.
// Dev proxy forwards /api to the local API so dev mode needs no CORS config.
export default defineConfig({
  plugins: [vue()],
  resolve: {
    alias: {
      '#': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  server: {
    port: 5173,
    proxy: {
      '/api': {
        changeOrigin: true,
        target: 'http://localhost:8080',
      },
      '/sub': {
        changeOrigin: true,
        target: 'http://localhost:8080',
      },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: false,
    chunkSizeWarningLimit: 1500,
  },
});