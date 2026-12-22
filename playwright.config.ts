import { defineConfig, devices } from '@playwright/test';

/**
 * T12 小程序 H5 Playwright E2E 配置。
 * 运行 `pnpm exec playwright test` 时由 globalSetup 自动导入 T12 夹具、解析 TEST_MERCHANT 商户 ID、
 * 启动 Go API，并托管 dist/h5 静态服务（http://127.0.0.1:4173，/api 代理到 Go API）。
 */
export default defineConfig({
  testDir: './apps/miniapp/e2e',
  testIgnore: ['**/probe.spec.ts', '**/*.probe.ts', '**/serve-h5.mjs', '**/global-setup.mjs'],
  globalSetup: './apps/miniapp/e2e/global-setup.mjs',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  reporter: [['list']],
  use: {
    baseURL: process.env.T12_E2E_BASE_URL ?? 'http://127.0.0.1:4173',
    // 使用完整 Chromium（新 headless 模式），无需额外下载 chromium-headless-shell。
    channel: 'chromium',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    ...devices['Desktop Chrome'],
  },
});
