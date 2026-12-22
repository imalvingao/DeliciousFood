import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_TOKEN_STORAGE_KEY } from './auth';

// Node 原生 Request 不接受相对 URL（/api/...）；测试中将其解析到 http://localhost 以模拟浏览器同源请求。
const NativeRequest = globalThis.Request;
class RelativeUrlRequest extends NativeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    if (typeof input === 'string' && input.startsWith('/')) {
      super(new URL(input, 'http://localhost').toString(), init);
    } else {
      super(input, init);
    }
  }
}

type ApiModule = typeof import('./api');
type AuthModule = typeof import('./auth');
type ApiClientModule = typeof import('api-client');

interface CapturedRequest {
  url: string;
  method: string;
  headers: Headers;
}

let captured: CapturedRequest[] = [];
let fetchMock: ReturnType<typeof vi.fn>;

async function loadModules(): Promise<{
  apiModule: ApiModule;
  authModule: AuthModule;
  ApiErrorClass: ApiClientModule['ApiError'];
}> {
  vi.resetModules();
  const [apiModule, authModule, apiClientModule] = await Promise.all([
    import('./api'),
    import('./auth'),
    import('api-client'),
  ]);
  return { apiModule, authModule, ApiErrorClass: apiClientModule.ApiError };
}

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

describe('admin-web api 客户端出口', () => {
  const originalLocalStorageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  let storageData: Map<string, string>;

  beforeEach(() => {
    captured = [];
    storageData = new Map<string, string>();
    const fakeStorage = {
      getItem: (key: string) => storageData.get(key) ?? null,
      setItem: (key: string, value: string) => {
        storageData.set(key, value);
      },
      removeItem: (key: string) => {
        storageData.delete(key);
      },
    };
    Object.defineProperty(globalThis, 'localStorage', {
      value: fakeStorage,
      configurable: true,
      writable: true,
    });

    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof NativeRequest ? input : new NativeRequest(input, init);
      captured.push({
        url: request.url,
        method: request.method,
        headers: new Headers(request.headers),
      });
      return jsonResponse({ status: 'ok' });
    });

    vi.stubGlobal('fetch', fetchMock);
    vi.stubGlobal('Request', RelativeUrlRequest);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    if (originalLocalStorageDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', originalLocalStorageDescriptor);
    } else {
      delete (globalThis as { localStorage?: unknown }).localStorage;
    }
  });

  it('默认 API_BASE_URL 为 /api（由 Vite 代理转发）', async () => {
    const { apiModule } = await loadModules();
    expect(apiModule.API_BASE_URL).toBe('/api');
  });

  it('fetchHealth 经 api-client 调用 /healthz 并返回响应数据', async () => {
    const { apiModule } = await loadModules();
    const data = await apiModule.fetchHealth();
    expect(data.status).toBe('ok');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(captured[0]?.url).toBe('http://localhost/api/healthz');
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.headers.get('Authorization')).toBeNull();
  });

  it('存在登录令牌时自动附加 Authorization: Bearer <token>', async () => {
    const { apiModule, authModule } = await loadModules();
    authModule.setAdminToken('admin-token-xyz');
    await apiModule.fetchHealth();
    expect(captured[0]?.headers.get('Authorization')).toBe('Bearer admin-token-xyz');
  });

  it('令牌被清除后不再附加 Authorization', async () => {
    const { apiModule, authModule } = await loadModules();
    storageData.set(ADMIN_TOKEN_STORAGE_KEY, 'temporary-token');
    expect(authModule.isAdminAuthenticated()).toBe(true);
    authModule.clearAdminToken();
    await apiModule.fetchHealth();
    expect(captured[0]?.headers.get('Authorization')).toBeNull();
  });

  it('服务端错误体映射为 ApiError（code/status/details/requestId/userMessage）', async () => {
    const response = jsonResponse(
      {
        error: {
          code: 'DEPENDENCY_UNAVAILABLE',
          message: 'database unavailable',
          details: { check: 'database' },
          request_id: 'req-admin-1',
        },
      },
      503,
      { 'X-Request-Id': 'hdr-req-1' },
    );
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof NativeRequest ? input : new NativeRequest(input, init);
      captured.push({
        url: request.url,
        method: request.method,
        headers: new Headers(request.headers),
      });
      return response;
    });
    const { apiModule, ApiErrorClass } = await loadModules();
    const error = await apiModule.fetchReadyz().catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiErrorClass);
    const apiError = error as InstanceType<ApiClientModule['ApiError']>;
    expect(apiError.code).toBe('DEPENDENCY_UNAVAILABLE');
    expect(apiError.status).toBe(503);
    expect(apiError.requestId).toBe('req-admin-1');
    expect(apiError.details).toEqual({ check: 'database' });
    expect(apiError.userMessage).toBe('服务暂不可用，请稍后再试');
    expect(captured[0]?.url).toBe('http://localhost/api/readyz');
  });

  it('非 JSON 错误响应按状态码兜底并读取响应头 request id', async () => {
    fetchMock.mockResolvedValue(
      new Response('upstream gateway error', {
        status: 500,
        headers: { 'Content-Type': 'text/plain', 'X-Request-Id': 'hdr-fallback' },
      }),
    );
    const { apiModule, ApiErrorClass } = await loadModules();
    const error = await apiModule.fetchHealth().catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiErrorClass);
    const apiError = error as InstanceType<ApiClientModule['ApiError']>;
    expect(apiError.code).toBe('INTERNAL_ERROR');
    expect(apiError.status).toBe(500);
    expect(apiError.requestId).toBe('hdr-fallback');
  });

  it('网络异常（fetch reject）映射为 NETWORK_ERROR（status=0）', async () => {
    fetchMock.mockRejectedValue(new TypeError('fetch failed'));
    const { apiModule, ApiErrorClass } = await loadModules();
    const error = await apiModule.fetchHealth().catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiErrorClass);
    const apiError = error as InstanceType<ApiClientModule['ApiError']>;
    expect(apiError.code).toBe('NETWORK_ERROR');
    expect(apiError.status).toBe(0);
    expect(apiError.userMessage).toBe('网络异常，请检查网络后重试');
  });
});
