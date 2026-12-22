/**
 * 小程序端 API 客户端工厂（纯逻辑，不依赖 Taro 运行时，可在 node:test 中直接验证）。
 *
 * - 所有请求统一经 @deliciousfood/api-client（packages/api-client）的 createApiClient 发出；
 * - h5 使用浏览器原生 fetch/Request（baseUrl 默认 /api，由 devServer 代理到 Go API）；
 * - weapp 等小程序环境使用 http-polyfill 提供的 Request/Response/Headers/FormData，
 *   并通过 createTaroFetch 把 fetch 适配到 Taro.request（不直接手写请求）。
 */

import {
  ApiError,
  createApiClient,
  type ApiClient,
  type ApiClientOptions,
  type HealthResponse,
  type ReadyResponse,
} from 'api-client';
import {
  MiniRequest,
  createTaroFetch,
  type TaroRequestFn,
} from './http-polyfill.ts';
import { createTokenStore, type TokenStorage, type TokenStore } from './token.ts';
import { resolveApiBaseUrl } from './url.ts';

export interface CreateMiniappApiOptions {
  /** Taro 构建目标（process.env.TARO_ENV），'h5' 走浏览器原生 fetch */
  platform: string | undefined;
  /** 环境变量 TARO_APP_API_BASE_URL（可为空串） */
  configuredBaseUrl: string | undefined;
  /** 登录态令牌存储（小程序端为 Taro Storage 适配，测试可注入替身） */
  storage: TokenStorage;
  /** 非 h5 环境的底层请求函数（Taro.request）；h5 不需要 */
  requestFn?: TaroRequestFn;
  /** 测试注入：自定义 fetch（默认按 platform 选择） */
  fetch?: typeof globalThis.fetch;
  /** 测试注入：自定义 Request 构造器 */
  Request?: typeof Request;
}

export interface MiniappApiBundle {
  api: ApiClient;
  tokenStore: TokenStore;
  baseUrl: string;
}

/** 创建小程序端 API 客户端实例（单例在 api.ts 中组装导出）。 */
export function createMiniappApi(options: CreateMiniappApiOptions): MiniappApiBundle {
  const baseUrl = resolveApiBaseUrl({
    platform: options.platform,
    configuredBaseUrl: options.configuredBaseUrl,
  });
  const tokenStore = createTokenStore(options.storage);

  const clientOptions: ApiClientOptions = {
    baseUrl,
    getToken: tokenStore.getToken,
  };

  if (options.platform !== 'h5') {
    const requestFn = options.requestFn;
    if (!requestFn && !options.fetch) {
      throw new Error('非 H5 环境创建 API 客户端需要提供 requestFn（Taro.request）');
    }
    clientOptions.fetch =
      options.fetch ?? (createTaroFetch(requestFn as TaroRequestFn) as unknown as typeof globalThis.fetch);
    clientOptions.Request = options.Request ?? (MiniRequest as unknown as typeof Request);
  } else if (options.fetch || options.Request) {
    // h5 默认使用浏览器原生 fetch/Request；此处仅支持测试注入。
    if (options.fetch) clientOptions.fetch = options.fetch;
    if (options.Request) clientOptions.Request = options.Request;
  }

  return {
    api: createApiClient(clientOptions),
    tokenStore,
    baseUrl,
  };
}

export type { HealthResponse, ReadyResponse };

/** 字节传输适配（所有底层 fetch / Taro.request 调用集中在此，业务页不得直接调用）。 */

export async function fetchLocalBytes(url: string): Promise<Uint8Array> {
  if (typeof globalThis.fetch === 'function') {
    let response: Response;
    try {
      response = await globalThis.fetch(url);
    } catch (error) {
      throw new ApiError({
        code: 'UPLOAD_FAILED',
        status: 0,
        message: error instanceof Error ? error.message : '读取本地文件失败',
      });
    }
    if (!response.ok) {
      throw new ApiError({ code: 'UPLOAD_FAILED', status: response.status, message: '读取本地文件失败' });
    }
    return new Uint8Array(await response.arrayBuffer());
  }
  const Taro = (await import('@tarojs/taro')).default;
  const fsManager = (Taro as unknown as {
    getFileSystemManager?: () => {
      readFileSync?: (path: string, encoding?: string) => string | ArrayBuffer;
    };
  }).getFileSystemManager?.();
  if (!fsManager || typeof fsManager.readFileSync !== 'function') {
    throw new ApiError({ code: 'UPLOAD_FAILED', status: 0, message: '当前环境不支持读取本地文件' });
  }
  try {
    const data = fsManager.readFileSync(url, 'base64');
    if (typeof data !== 'string') {
      return new Uint8Array(data);
    }
    const binary = atob(data);
    const out = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i += 1) {
      out[i] = binary.charCodeAt(i);
    }
    return out;
  } catch (error) {
    throw new ApiError({
      code: 'UPLOAD_FAILED',
      status: 0,
      message: error instanceof Error ? error.message : '读取本地文件失败',
    });
  }
}

export async function putPresignedBytes(
  url: string,
  method: string,
  headers: Record<string, string>,
  bytes: Uint8Array,
): Promise<void> {
  if (typeof globalThis.fetch === 'function') {
    let response: Response;
    try {
      response = await globalThis.fetch(url, {
        method,
        headers,
        body: bytes as unknown as BodyInit,
      });
    } catch (error) {
      throw new ApiError({
        code: 'NETWORK_ERROR',
        status: 0,
        message: error instanceof Error ? error.message : '素材上传失败',
      });
    }
    if (!response.ok) {
      throw new ApiError({ code: 'UPLOAD_FAILED', status: response.status, message: '素材上传失败' });
    }
    return;
  }
  const Taro = (await import('@tarojs/taro')).default;
  const res = await Taro.request({
    url,
    method: method as never,
    header: headers,
    data: bytes.buffer as never,
  });
  if (res.statusCode < 200 || res.statusCode >= 300) {
    throw new ApiError({ code: 'UPLOAD_FAILED', status: res.statusCode, message: '素材上传失败' });
  }
}
