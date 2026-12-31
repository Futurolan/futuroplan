import { defineConfig } from '@playwright/test'
import { networkInterfaces } from 'node:os'

// The tests use an IP address over plain HTTP, like a phone on site. Browsers
// treat localhost as secure, which would hide what does not work there.
const address =
  process.env['FUTUROPLAN_E2E_ADDRESS'] ??
  Object.values(networkInterfaces())
    .flat()
    .find((i) => i && i.family === 'IPv4' && !i.internal)?.address ??
  '127.0.0.1'
const external = process.env['FUTUROPLAN_E2E_URL']
const baseURL = external ?? `http://${address}:8099`

const phone = { viewport: { width: 375, height: 720 }, isMobile: true, hasTouch: true }

export default defineConfig({
  testDir: 'e2e',
  workers: 1, // the development computer has 8 GB of memory
  forbidOnly: !!process.env['CI'],
  reporter: 'list',
  timeout: 30_000,
  use: { baseURL, trace: 'off', screenshot: 'only-on-failure', locale: 'en-US', timezoneId: 'America/New_York' },
  projects: [
    { name: 'install', testMatch: 'install.setup.ts', use: { browserName: 'chromium', ...phone } },
    { name: 'chromium', dependencies: ['install'], use: { browserName: 'chromium', ...phone } },
    { name: 'webkit', dependencies: ['install'], use: { browserName: 'webkit', ...phone } },
  ],
  ...(external
    ? {}
    : {
        webServer: [
          {
            command: 'rm -rf test-results/data && mkdir -p test-results/data && exec ../.tools/futuroplan-e2e',
            url: baseURL + '/api/health',
            env: { FUTUROPLAN_ADDR: '0.0.0.0:8099', FUTUROPLAN_DATA: 'test-results/data' },
            reuseExistingServer: false,
          },
          {
            // The online instance. Browsers treat localhost like an HTTPS site.
            command: 'rm -rf test-results/data-online && mkdir -p test-results/data-online && exec ../.tools/futuroplan-e2e',
            url: 'http://localhost:8098/api/health',
            env: { FUTUROPLAN_ADDR: '127.0.0.1:8098', FUTUROPLAN_DATA: 'test-results/data-online', FUTUROPLAN_ONLINE_URL: 'http://localhost:8098' },
            reuseExistingServer: false,
          },
        ],
      }),
})
