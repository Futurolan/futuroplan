import { defineConfig } from '@playwright/test'

// Real outages, caused on the simulated fleet. See `make test-states`.
export default defineConfig({
  testDir: 'e2e-sim',
  outputDir: '../.tools/e2e-sim', // apart from the other browser tests, which can run meanwhile
  workers: 1,
  reporter: 'list',
  timeout: 150_000,
  use: {
    baseURL: process.env['DEMO_URL'] ?? 'http://127.0.0.1:8090',
    trace: 'off',
    actionTimeout: 10_000,
    browserName: 'chromium',
    viewport: { width: 375, height: 720 },
    isMobile: true,
    hasTouch: true,
  },
})
