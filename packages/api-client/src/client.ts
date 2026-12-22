// packages/api-client：统一 API 客户端（架构 §5.2 / §8.2）。
// 所有前端请求均经 createApiClient({baseUrl, getToken})，禁止页面内手写 fetch 或散落路径字符串。
// 类型来源：services/api/openapi/openapi.yaml → make gen → src/generated/schema.d.ts（禁止手改生成文件）。

import createClient, { type Client, type Middleware } from 'openapi-fetch';
import type { paths, components } from './generated/schema';
import { ApiError, apiErrorFromBody } from './errors.ts';

export type ApiPaths = paths;
export type ApiComponents = components;

/** 健康检查响应（来自生成的 OpenAPI schema）。 */
export type HealthResponse = components['schemas']['HealthResponse'];
/** 就绪检查响应（来自生成的 OpenAPI schema）。 */
export type ReadyResponse = components['schemas']['ReadyResponse'];

/** 客户端配置：baseUrl 一般指向服务端根（含协议与主机），getToken 返回登录态令牌（无则 undefined）。 */
export interface ApiClientOptions {
  baseUrl: string;
  getToken?: () => string | undefined | null | Promise<string | undefined | null>;
  /** 自定义 fetch（测试 / 小程序适配用）。 */
  fetch?: typeof globalThis.fetch;
  /** 额外请求头（如小程序端需要的标识）。 */
  headers?: Record<string, string>;
  /** 自定义 Request 构造器（小程序等无原生 Request/Response/Headers 的环境注入 polyfill）。 */
  Request?: typeof Request;
}

/** openapi-fetch 单次调用返回值的最小结构（成功带 data，失败带 error）。 */
export type ApiCallResult<T> =
  | { data: T; error?: never; response: Response }
  | { data?: never; error: unknown; response: Response };

/** 底层 openapi-fetch 客户端（类型化路径方法，供后续模块与高级场景使用）。 */
export type RawApiClient = Client<paths>;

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

/** 将任意异常（fetch 网络失败等）归一化为 ApiError。 */
function toNetworkError(error: unknown): ApiError {
  if (error instanceof ApiError) return error;
  const message = error instanceof Error && error.message ? error.message : undefined;
  return new ApiError({ code: 'NETWORK_ERROR', status: 0, message });
}

/**
 * 解包 openapi-fetch 调用结果：2xx 返回 data；其余抛出带 code/status/details/requestId 的 ApiError。
 * 网络层异常（fetch reject）同样映射为 NETWORK_ERROR（status=0）。
 */
export async function executeApiCall<T>(call: () => Promise<ApiCallResult<T>>): Promise<T> {
  let result: ApiCallResult<T>;
  try {
    result = await call();
  } catch (error) {
    throw toNetworkError(error);
  }
  if (result.response.ok && result.error === undefined) {
    return result.data as T;
  }
  throw apiErrorFromBody(result.error, result.response.status, result.response.headers.get('X-Request-Id'));
}

/** 对已取得的 openapi-fetch 结果做同步解包（等价于 executeApiCall 的后半段）。 */
export function unwrapApiResult<T>(result: ApiCallResult<T>): T {
  if (result.response.ok && result.error === undefined) {
    return result.data as T;
  }
  throw apiErrorFromBody(result.error, result.response.status, result.response.headers.get('X-Request-Id'));
}

/** 系统模块（健康检查）类型化方法。 */
export interface SystemApi {
  /** GET /healthz：进程存活探针（不检查外部依赖）。 */
  getHealthz(): Promise<HealthResponse>;
  /** GET /readyz：就绪探针（依赖不可用时抛出 DEPENDENCY_UNAVAILABLE）。 */
  getReadyz(): Promise<ReadyResponse>;
}

export interface ApiClient extends RawApiClient {
  /** 系统模块方法。 */
  health: SystemApi;
}

/**
 * 创建类型安全的 API 客户端。
 * - 鉴权中间件统一附加 Authorization: Bearer <token>；
 * - 统一错误映射见 errors.ts（ApiError.code → 中文提示映射）。
 */
export function createApiClient(options: ApiClientOptions): ApiClient {
  const raw = createClient<paths>({
    baseUrl: options.baseUrl.replace(/\/+$/, ''),
    fetch: options.fetch,
    Request: options.Request,
    headers: options.headers,
  });
  raw.use(authMiddleware(options.getToken));

  const health: SystemApi = {
    getHealthz: () =>
      executeApiCall(async () => (await raw.GET('/healthz')) as ApiCallResult<HealthResponse>),
    getReadyz: () =>
      executeApiCall(async () => (await raw.GET('/readyz')) as ApiCallResult<ReadyResponse>),
  };

  return {
    ...raw,
    health,
  };
}
