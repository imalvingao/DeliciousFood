// 由 packages/api-client/src/client.ts 统一封装：所有前端请求经 createClient({baseUrl, getToken})。
// T02 将基于 OpenAPI 生成产物补全全部模块的类型化路径；T01 只提供基础骨架与占位导出。

import createClient, { type Middleware } from 'openapi-fetch';
import type { paths, components } from './generated/schema';

export type ApiPaths = paths;
export type ApiComponents = components;

/** 客户端配置：baseUrl 一般指向服务端根（含协议与主机），getToken 返回登录态令牌（无则 undefined）。 */
export interface ApiClientOptions {
  baseUrl: string;
  getToken?: () => string | undefined | null | Promise<string | undefined | null>;
  /** 自定义 fetch（测试/小程序适配用）。 */
  fetch?: typeof globalThis.fetch;
  /** 额外请求头（如小程序端需要的标识）。 */
  headers?: Record<string, string>;
}

const authMiddleware = (getToken: ApiClientOptions['getToken']): Middleware => ({
  async onRequest({ request }) {
    if (!getToken) return request;
    const token = await getToken();
    if (token) {
      request.headers.set('Authorization', `Bearer ${token}`);
    }
    return request;
  },
});

/**
 * 创建类型安全的 API 客户端。
 * 统一错误处理见 errors.ts（ApiError.code → 中文提示映射）。
 */
export function createApiClient(options: ApiClientOptions) {
  const client = createClient<paths>({
    baseUrl: options.baseUrl.replace(/\/+$/, ''),
    fetch: options.fetch,
    headers: options.headers,
  });
  client.use(authMiddleware(options.getToken));
  return client;
}

export type ApiClient = ReturnType<typeof createApiClient>;

/** T02 补全：类型化 API 方法集合。T01 仅导出原始 openapi-fetch 客户端。 */
export const API_CLIENT_SKELETON = true;
