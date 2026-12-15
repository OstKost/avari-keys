import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  timeout: 30 * 1000,
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0,
  workers: 2,
  reporter: 'list',
  use: {
    baseURL: 'http://localhost:5173',
    trace: 'on-first-retry',
  },
  projects: [
    {
      name: 'Mobile (iPhone 13)',
      use: {
        ...devices['iPhone 13'],
        browserName: 'chromium',
        channel: 'chrome',
      },
    },
    {
      name: 'Mobile (Pixel 5)',
      use: {
        ...devices['Pixel 5'],
        browserName: 'chromium',
        channel: 'chrome',
      },
    },
    {
      name: 'Desktop Chrome',
      use: {
        ...devices['Desktop Chrome'],
        browserName: 'chromium',
        channel: 'chrome',
      },
    },
    ...(process.env.PLAYWRIGHT_WEBKIT === '1' ? [{
      name: 'Mobile Safari (iPhone 13)',
      use: {
        ...devices['iPhone 13'],
        browserName: 'webkit' as const,
      },
    }] : []),
  ],
  webServer: {
    command: 'npm run dev:mock -- --port 5173 --strictPort',
    url: 'http://localhost:5173',
    reuseExistingServer: !process.env.CI,
    timeout: 30 * 1000,
  },
});
