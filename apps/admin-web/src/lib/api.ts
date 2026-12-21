// 运营后台统一 API 客户端出口（架构 §8.2：createClient({baseUrl, getToken})）。
// 所有请求均经 packages/api-client 发出；禁止在页面/组件内直接调用 fetch 或硬编码接口路径。
// 类型化业务模块方法后续在 api-client 中补齐后，在此扩展导出即可。

import {
  createApiClient,
  type ApiClient,
  type HealthResponse,
  type ReadyResponse,
} from 'api-client';
import { getAdminToken } from './auth';

/** API 基础地址：VITE_API_BASE_URL 优先，默认同源 /api（由 Vite dev server 代理到后端）。 */
export const API_BASE_URL: string = (
  (import.meta.env.VITE_API_BASE_URL ?? '').trim() || '/api'
).replace(/\/+$/, '');

/** 全后台唯一 API 客户端实例（Authorization 由 api-client 中间件按令牌自动附加）。 */
export const api: ApiClient = createApiClient({
  baseUrl: API_BASE_URL,
  getToken: () => getAdminToken(),
});

/** GET /healthz：进程存活探针（工作台连通性验证）。 */
export function fetchHealth(): Promise<HealthResponse> {
  return api.health.getHealthz();
}

/** GET /readyz：就绪探针（依赖不可用时抛出 ApiError，code=DEPENDENCY_UNAVAILABLE）。 */
export function fetchReadyz(): Promise<ReadyResponse> {
  return api.health.getReadyz();
}
