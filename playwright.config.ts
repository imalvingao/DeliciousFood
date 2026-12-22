import { defineConfig, devices } from '@playwright/test';

/**
 * T12 小程序 H5 Playwright E2E 配置。
 * 默认连接已启动的 H5 静态服务（http://127.0.0.1:4173，/api 代理到 Go API）。
 * 运行 `node apps/miniapp/e2e/start-stack.mjs` 可一并启动 Go API、重置 T12 夹具并托管 H5。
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
