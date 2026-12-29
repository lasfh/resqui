import path from 'node:path'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// O build vai direto para o pacote Go que embute o frontend no binário.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: { '@': path.resolve(import.meta.dirname, './src') },
  },
  build: {
    outDir: path.resolve(import.meta.dirname, '../internal/infrastructure/assets/dist'),
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    proxy: {
      // Em desenvolvimento a API roda separada, via `go run ./cmd/resqui`.
      // `ws` liga o repasse do aperto de mão de /api/ws, o socket de controle
      // das sessões de WebSocket.
      '/api': { target: 'http://127.0.0.1:7378', changeOrigin: true, ws: true },
    },
  },
})
