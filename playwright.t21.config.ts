import { defineConfig, devices } from '@playwright/test';

/**
 * T21 Playwright 真实浏览器冒烟配置（admin-web + miniapp H5）。
 * 运行：pnpm exec playwright test -c playwright.t21.config.ts
 * 前置：隔离 MySQL 已迁移/seed、已构建 admin-web 与 miniapp H5、已准备可用的 API/worker 二进制或 Go 工具链。
 * 通过 T21_E2E_AI_PROVIDER=mock|degraded 切换正常/降级模式（每次运行重启 API 与 worker）。
 */
const adminPort = process.env.T21_E2E_ADMIN_WEB_PORT ?? '4183';
const miniappPort = process.env.T21_E2E_MINIAPP_WEB_PORT ?? '4184';

export default defineConfig({
  testDir: './apps',
  testMatch: ['admin-web/e2e/t21-*.spec.ts', 'miniapp/e2e/t21-*.spec.ts'],
  globalSetup: './e2e/t21/global-setup.mjs',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 15_000 },
  reporter: [['list']],
  use: {
    channel: 'chromium',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    permissions: ['clipboard-read', 'clipboard-write'],
    ...devices['Desktop Chrome'],
  },
  projects: [
    {
      name: 'admin-web-t21',
      testMatch: 'admin-web/e2e/t21-*.spec.ts',
      use: {
        baseURL: process.env.T21_E2E_ADMIN_BASE_URL ?? `http://127.0.0.1:${adminPort}`,
      },
    },
    {
      name: 'miniapp-t21',
      testMatch: 'miniapp/e2e/t21-*.spec.ts',
      use: {
        baseURL: process.env.T21_E2E_MINIAPP_BASE_URL ?? `http://127.0.0.1:${miniappPort}`,
      },
    },
  ],
});
