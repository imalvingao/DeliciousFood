import { afterEach, beforeEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { resetAiAssistantMock } from './mocks/ai-assistant-service';
import { resetBackend } from './mocks/backend';
import { clearCustomerMockCalls, resetCustomerMock } from './mocks/customer-service';
import { resetMerchantContentMock } from './mocks/merchant-content-service';
import { resetMerchantTradeMock } from './mocks/merchant-trade-service';
import { resetTaroMock } from './mocks/taro';

// Taro 运行时替身：组件、路由、Storage、导航与请求均不依赖真实小程序/H5 环境。
vi.mock('@tarojs/taro', () => import('./mocks/taro'));
vi.mock('@tarojs/components', () => import('./mocks/components'));

// 组件测试隔离业务服务层（真实请求链路由 tests/integration 覆盖）。
vi.mock('../src/services/api', () => import('./mocks/api-service'));
vi.mock('../src/services/auth', () => import('./mocks/auth-service'));
vi.mock('../src/services/billing', () => import('./mocks/billing-service'));
vi.mock('../src/services/merchant-trade', () => import('./mocks/merchant-trade-service'));
vi.mock('../src/services/merchant-content', () => import('./mocks/merchant-content-service'));
vi.mock('../src/services/ai-assistant', () => import('./mocks/ai-assistant-service'));
vi.mock('../src/services/customer', () => import('./mocks/customer-service'));

if (typeof window !== 'undefined' && !window.matchMedia) {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: (query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => undefined,
      removeListener: () => undefined,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      dispatchEvent: () => false,
    }),
  });
}

beforeEach(() => {
  resetBackend();
  resetTaroMock();
  resetMerchantTradeMock();
  resetMerchantContentMock();
  resetAiAssistantMock();
  resetCustomerMock();
  clearCustomerMockCalls();
});

afterEach(() => {
  cleanup();
});
