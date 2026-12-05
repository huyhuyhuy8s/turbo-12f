import { defineConfig } from '@playwright/test';
import { defineBddConfig } from 'playwright-bdd';

const testDir = defineBddConfig({
  features: 'e2e/features/**/*.feature',
  steps: ['e2e/steps/**/*.ts', 'e2e/t12/**/*.ts'],
  missingSteps: 'fail-on-run',
});

export default defineConfig({
  testDir,
  reporter: [['json', { outputFile: 'reports/e2e/results.json' }], ['line']],
  workers: 1,
  use: {
    baseURL: 'http://127.0.0.1:8787',
    reducedMotion: 'reduce',
    actionTimeout: Number(process.env.T12_E2E_ACTION_TIMEOUT_MS) || undefined,
    navigationTimeout: 30_000,
  },
  webServer: { command: 'npm run e2e:serve', url: 'http://127.0.0.1:8787/healthz', reuseExistingServer: false, timeout: 120_000 },
  projects: [{ name: 'chromium', use: { browserName: 'chromium' } }],
});
