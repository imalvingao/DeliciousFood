import { defineConfig, devices } from '@playwright/test';

/**
 * 端到端验收（AC-04 / AC-13 / AC-14 / AC-15）Playwright 配置。
 *
 * 覆盖三端：
 *   - h5-customer：小程序 H5 顾客端（apps/miniapp，Taro build --type h5，默认 http://127.0.0.1:10086）
 *   - h5-merchant：小程序 H5 商户工作台（同一 H5 构建，路由 /pages/merchant/...）
 *   - admin-web：运营管理后台（apps/admin-web Vite dev，默认 http://127.0.0.1:5173）
 *
 * 运行方式（需先安装依赖，见 e2e/README.md）：
 *   pnpm --filter admin-web dev &            # admin-web（/api 代理到 :8080）
 *   pnpm --filter miniapp dev:h5 &           # H5
 *   E2E_API_BASE=http://127.0.0.1:8080 \
 *   E2E_ADMIN_BASE=http://127.0.0.1:5173 \
 *   E2E_H5_BASE=http://127.0.0.1:10086 \
 *   pnpm exec playwright test -c e2e/playwright.config.ts
 *
 * 测试数据：仅使用 TEST_ 前缀账号/城市/商户，不依赖生产种子数据。
 * 未启动后端/前端时用例会在 beforeAll 的 API 探测处显式 skip，不会产生虚假通过。
 */
export default defineConfig({
  testDir: './specs',
  timeout: 60_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  // 串行执行：E2E 会临时切换平台开关（测试结束恢复）并受登录限流 10 次/分钟/IP 约束。
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: [['list'], ['html', { outputFolder: './playwright-report', open: 'never' }]],
  outputDir: './test-results',
  use: {
    // 使用完整 Chromium（新 headless 模式），不依赖单独的 chromium-headless-shell 包。
    channel: 'chromium',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
    extraHTTPHeaders: { 'X-E2E-Suite': 'acceptance' },
  },
  projects: [
    {
      name: 'admin-web',
      testMatch: /admin-web\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], baseURL: process.env.E2E_ADMIN_BASE ?? 'http://127.0.0.1:5173' },
    },
    {
      name: 'h5-customer',
      testMatch: /customer-h5\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], baseURL: process.env.E2E_H5_BASE ?? 'http://127.0.0.1:10086' },
    },
    {
      name: 'h5-merchant',
      testMatch: /merchant-h5\.spec\.ts/,
      use: { ...devices['Desktop Chrome'], baseURL: process.env.E2E_H5_BASE ?? 'http://127.0.0.1:10086' },
    },
  ],
});
