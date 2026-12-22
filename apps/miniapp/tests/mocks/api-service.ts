import { vi } from 'vitest';
import { state } from './backend';

// tests/mocks/api-service.ts：组件测试替身（仅实现页面与 auth-context 使用的 api.ts 导出）。
export const API_BASE_URL = '/api';

export const fetchHealth = vi.fn(async () => {
  state.calls.push({ name: 'health' });
  return { status: 'ok' };
});

export const fetchReadyz = vi.fn(async () => ({ status: 'ok', checks: { db: 'ok' } }));

export function getToken(): string | undefined {
  return state.token;
}

export function setToken(token: string): void {
  state.token = token;
}

export function clearToken(): void {
  state.token = undefined;
}

export function isAuthenticated(): boolean {
  return Boolean(state.token);
}

export const tokenStore = {
  getToken,
  setToken,
  clearToken,
  isAuthenticated,
};

export const api = {};
