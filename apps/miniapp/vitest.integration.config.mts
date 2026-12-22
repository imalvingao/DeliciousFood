import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

// 真实后端集成测试：使用真实 Go API + MySQL 隔离库 + 真实 api-client 请求链路。
// 运行前设置 MINIAPP_API_BASE_URL（默认 http://127.0.0.1:8080）与测试凭据环境变量，详见 README。
export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    include: ['tests/integration/**/*.integration.{ts,tsx}'],
    setupFiles: ['./tests/integration/setup.ts'],
    css: false,
    testTimeout: 60000,
    hookTimeout: 60000,
  },
});
