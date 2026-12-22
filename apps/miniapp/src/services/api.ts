/**
 * 小程序端 API 访问层（T03 运行骨架）。
 *
 * 统一经 packages/api-client 的 createApiClient 访问服务端，禁止在页面内手写 fetch 或散落路径字符串。
 * - weapp：openapi-fetch 依赖的 Headers/Request/Response/FormData 由构建期 ProvidePlugin 映射到
 *   src/services/http-polyfill.ts，实际网络请求经 Taro.request 发出；
 * - h5：使用浏览器原生 fetch/Request，baseUrl 默认 /api（devServer 代理到 Go API）。
 * - 登录态令牌持久化在 Taro Storage（键 df_auth_token），Authorization 头由 api-client 中间件附加。
 */

import Taro from '@tarojs/taro';
import type { ApiClient, HealthResponse, ReadyResponse } from 'api-client';
import { createMiniappApi } from './miniapp-api';
import type { TaroRequestFn } from './http-polyfill';
import type { TokenStorage, TokenStore } from './token';

const taroStorage: TokenStorage = {
  get(key: string): string | undefined {
    const value: unknown = Taro.getStorageSync(key);
    return typeof value === 'string' ? value : undefined;
  },
  set(key: string, value: string): void {
    Taro.setStorageSync(key, value);
  },
  remove(key: string): void {
    Taro.removeStorageSync(key);
  },
};

const taroRequestFn: TaroRequestFn = (options) =>
  Taro.request(
    options as unknown as Parameters<typeof Taro.request>[0],
  ) as unknown as Promise<{ statusCode: number; data: unknown; header?: Record<string, string> | null }>;

const bundle = createMiniappApi({
  platform: process.env.TARO_ENV,
  configuredBaseUrl: process.env.TARO_APP_API_BASE_URL,
  storage: taroStorage,
  requestFn: taroRequestFn,
});

/** 当前构建目标的 API baseUrl（环境变量 TARO_APP_API_BASE_URL 优先）。 */
export const API_BASE_URL: string = bundle.baseUrl;

/** 全端唯一 API 客户端实例（架构 §8.2：api-client 单例）。 */
export const api: ApiClient = bundle.api;

/** 登录态令牌存储（后续任务实现登录流程时写入/清除）。 */
export const tokenStore: TokenStore = bundle.tokenStore;

/** GET /healthz：进程存活探针（首页连通性验证）。 */
export function fetchHealth(): Promise<HealthResponse> {
  return api.health.getHealthz();
}

/** GET /readyz：就绪探针（依赖不可用时 ApiError.code = DEPENDENCY_UNAVAILABLE）。 */
export function fetchReadyz(): Promise<ReadyResponse> {
  return api.health.getReadyz();
}

export function getToken(): string | undefined {
  return tokenStore.getToken();
}

export function setToken(token: string): void {
  tokenStore.setToken(token);
}

export function clearToken(): void {
  tokenStore.clearToken();
}

export function isAuthenticated(): boolean {
  return tokenStore.isAuthenticated();
}

export type { HealthResponse, ReadyResponse };
