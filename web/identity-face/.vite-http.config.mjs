import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath, URL } from 'node:url'

export default defineConfig({
  plugins: [react()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    port: 5173,
    host: '127.0.0.1',
    strictPort: true,
    proxy: { '/api': { target: 'http://localhost:3101', changeOrigin: true, secure: false } },
  },
  build: { outDir: 'dist', sourcemap: true, minify: 'terser' },
  define: { 'process.env': {} },
})
