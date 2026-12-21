// 运营后台统一 API 客户端出口（架构 §8.2：createClient({baseUrl, getToken})）。
// T01 仅提供客户端实例与登录态占位；T02 起在 api-client 中补全类型化模块方法。

import { createApiClient } from 'api-client';

export const API_BASE_URL: string = import.meta.env.VITE_API_BASE_URL ?? '/api';

/** 登录态占位：后续由管理后台认证模块（T05+）实现 token 存取。 */
export function getAdminToken(): string | undefined {
  return undefined;
}

export const api = createApiClient({
  baseUrl: API_BASE_URL,
  getToken: getAdminToken,
});
