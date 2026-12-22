import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

// 小程序端单元/组件测试（Vitest + jsdom）：
// - 纯逻辑单测保留在 src/**/*.test.ts（node:test 执行）；
// - 组件/页面交互测试位于 tests/components/*.test.tsx，Taro 运行时与业务服务层通过 tests/mocks 隔离；
// - 真实后端集成测试使用 vitest.integration.config.mts（不 mock 服务层）。
export default defineConfig({
  plugins: [react()],
  test: {
    environment: 'jsdom',
    include: ['tests/components/**/*.test.{ts,tsx}'],
    setupFiles: ['./tests/setup.ts'],
    css: false,
    testTimeout: 20000,
    hookTimeout: 20000,
  },
});
