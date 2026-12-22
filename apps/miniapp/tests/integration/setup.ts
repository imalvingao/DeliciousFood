import { afterEach, beforeEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { resetTaroMock } from '../mocks/taro';

// 集成测试仅替换 Taro 运行时；services/api、services/auth、services/billing 与 api-client 均为真实实现。
vi.mock('@tarojs/taro', () => import('../mocks/taro'));
vi.mock('@tarojs/components', () => import('../mocks/components'));

// 让 miniapp-api 走 H5 原生 fetch 分支并指向真实 Go API。
process.env.TARO_ENV = 'h5';
process.env.TARO_APP_API_BASE_URL = (process.env.MINIAPP_API_BASE_URL ?? 'http://127.0.0.1:8080').trim();
process.env.TARO_APP_PRODUCT_NAME = process.env.TARO_APP_PRODUCT_NAME ?? '夜宵共创';

beforeEach(() => {
  resetTaroMock();
});

afterEach(() => {
  cleanup();
});
