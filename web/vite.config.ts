import vue from '@vitejs/plugin-vue'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [vue()],
  // The licences of what is bundled, linked from the page « À propos ».
  build: { target: 'es2020', license: { fileName: 'licences.txt' } },
  server: {
    // Any host name is fine: the server is reached by IP address from a phone.
    allowedHosts: true,
    fs: { allow: ['..'] }, // CHANGELOG.md
    // The Host header is kept, the backend compares it with Origin.
    proxy: { '/api': { target: 'http://127.0.0.1:8081', changeOrigin: false } },
  },
  test: { environment: 'happy-dom', include: ['src/**/*.test.ts'] },
})
