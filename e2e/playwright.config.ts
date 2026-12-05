import { existsSync } from 'node:fs'
import { defineConfig } from '@playwright/test'

const baseURL = process.env.E2E_BASE_URL || 'http://127.0.0.1:38123'
// Use the distro Chromium locally; CI runs the browser bundled by Playwright.
const systemChromium = process.env.CHROMIUM_PATH || (process.env.CI ? '' : '/usr/bin/chromium')

export default defineConfig({
  testDir: './tests',
  timeout: 45_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  outputDir: './qa-output',
  use: {
    baseURL,
    colorScheme: 'dark',
    viewport: { width: 1280, height: 900 },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    launchOptions: {
      // Use the distro Chromium when present (local dev), otherwise the
      // Playwright-managed browser installed in CI.
      ...(existsSync(systemChromium) ? { executablePath: systemChromium } : {}),
      args: ['--no-sandbox', '--disable-dev-shm-usage'],
    },
  },
})
