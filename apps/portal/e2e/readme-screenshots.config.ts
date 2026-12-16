import { fileURLToPath } from 'node:url';
import { defineConfig } from '@playwright/test';

// Captures the screenshots in docs/screenshots from the portal's mock mode. It is
// separate from the live e2e suite in playwright.config.ts and runs with
//   npx playwright test -c e2e/readme-screenshots.config.ts
// Set PORTAL_SCREENSHOT_DIR to write the PNGs somewhere other than docs/screenshots.
const port = '5174';
const portalDir = fileURLToPath(new URL('..', import.meta.url));

export default defineConfig({
  testDir: '.',
  testMatch: '**/readme-screenshots.capture.ts',
  timeout: 60_000,
  expect: {
    timeout: 15_000,
  },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: 'list',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    headless: true,
    viewport: { width: 1440, height: 960 },
    locale: 'zh-TW',
    timezoneId: 'Asia/Taipei',
    colorScheme: 'light',
  },
  webServer: {
    command: `npx vite --host 127.0.0.1 --port ${port} --strictPort`,
    cwd: portalDir,
    env: { VITE_API_MOCK: '1' },
    url: `http://127.0.0.1:${port}/`,
    stdout: 'pipe',
    timeout: 120_000,
    reuseExistingServer: false,
  },
});
