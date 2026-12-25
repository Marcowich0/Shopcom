import { defineConfig, devices } from '@playwright/test'

// Run with `scripts/check.sh e2e`, which builds the server first. Every test has a server
// of its own (see tests/shopcom.ts), so they run side by side and in any order.
export default defineConfig({
  testDir: 'tests',
  fullyParallel: true,
  // A test that only passes the second time is a broken test.
  retries: 0,
  workers: process.env['CI'] ? 4 : undefined,
  forbidOnly: !!process.env['CI'],
  timeout: 45_000,
  expect: { timeout: 10_000 },
  reporter: process.env['CI'] ? [['github'], ['list'], ['html', { open: 'never' }]] : [['list']],
  use: {
    locale: 'en-GB',
    timezoneId: 'Europe/Copenhagen',
    // Colours are measured, so nothing may be halfway through a fade.
    contextOptions: { reducedMotion: 'reduce' },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'computer', use: devices['Desktop Chrome'] },
    { name: 'phone', use: devices['Pixel 7'] },
  ],
})
