import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  server: { port: 5175, proxy: { '/api': { target: 'http://127.0.0.1:10445', ws: true } } },
  build: { outDir: 'dist', emptyOutDir: true, target: 'es2022' },
})
