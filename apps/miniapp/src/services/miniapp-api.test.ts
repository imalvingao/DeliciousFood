import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from 'api-client';
import { createMiniappApi } from './miniapp-api.ts';
import {
  MiniHeaders,
  MiniRequest,
  MiniResponse,
  type TaroRequestOptions,
  type TaroRequestResult,
} from './http-polyfill.ts';
import type { TokenStorage } from './token.ts';

function memoryStorage(initial?: Record<string, string>): TokenStorage & { values: Map<string, string> } {
  const values = new Map<string, string>(Object.entries(initial ?? {}));
  return {
    values,
    get: (key) => values.get(key),
    set: (key, value) => {
      values.set(key, value);
    },
    remove: (key) => {
      values.delete(key);
    },
  };
}

/**
 * 在 Node 测试环境中模拟小程序全局：openapi-fetch 内部对 Request/Response/Headers 使用自由变量，
 * weapp 构建期由 ProvidePlugin 注入 http-polyfill；测试中临时替换全局对象以获得同等语义。
 */
async function withMiniGlobals<T>(run: () => Promise<T>): Promise<T> {
  const g = globalThis as Record<string, unknown>;
  const saved = {
    Request: g.Request,
    Response: g.Response,
    Headers: g.Headers,
    FormData: g.FormData,
  };
  g.Request = MiniRequest;
  g.Response = MiniResponse;
  g.Headers = MiniHeaders;
  g.FormData = class MiniFormDataStub {};
  try {
    return await run();
  } finally {
    Object.assign(g, saved);
  }
}

test('createMiniappApi (weapp): 经 Taro.request 调用 /healthz 并附加 Authorization', async () => {
  await withMiniGlobals(async () => {
    const calls: TaroRequestOptions[] = [];
    const storage = memoryStorage({ df_auth_token: 'tok-abc' });
    const { api, baseUrl, tokenStore } = createMiniappApi({
      platform: 'weapp',
      configuredBaseUrl: '',
      storage,
      requestFn: async (options): Promise<TaroRequestResult> => {
        calls.push(options);
        return {
          statusCode: 200,
          data: '{"status":"ok"}',
          header: { 'Content-Type': 'application/json' },
        };
      },
    });

    assert.equal(baseUrl, 'http://localhost:8080');
    assert.equal(tokenStore.getToken(), 'tok-abc');

    const health = await api.health.getHealthz();
    assert.deepEqual(health, { status: 'ok' });
    assert.equal(calls.length, 1);
    const sent = calls[0];
    assert.ok(sent);
    assert.equal(sent.url, 'http://localhost:8080/healthz');
    assert.equal(sent.method, 'GET');
    assert.equal(sent.data, undefined);
    assert.equal(sent.header.Authorization, 'Bearer tok-abc');
  });
});

test('createMiniappApi (weapp): 环境变量 baseUrl 生效且去尾斜杠', async () => {
  await withMiniGlobals(async () => {
    const calls: TaroRequestOptions[] = [];
    const { api, baseUrl } = createMiniappApi({
      platform: 'weapp',
      configuredBaseUrl: 'https://api.example.com/',
      storage: memoryStorage(),
      requestFn: async (options) => {
        calls.push(options);
        return { statusCode: 200, data: '{"status":"ok"}' };
      },
    });
    assert.equal(baseUrl, 'https://api.example.com');
    await api.health.getHealthz();
    assert.equal(calls[0]?.url, 'https://api.example.com/healthz');
    assert.equal(calls[0]?.header.Authorization, undefined);
  });
});

test('createMiniappApi (weapp): 503 错误体映射为 ApiError(DEPENDENCY_UNAVAILABLE)', async () => {
  await withMiniGlobals(async () => {
    const { api } = createMiniappApi({
      platform: 'weapp',
      configuredBaseUrl: '',
      storage: memoryStorage(),
      requestFn: async () => ({
        statusCode: 503,
        data: JSON.stringify({
          error: {
            code: 'DEPENDENCY_UNAVAILABLE',
            message: 'database not ready',
            details: { check: 'database' },
            request_id: 'req-ready-1',
          },
        }),
        header: { 'X-Request-Id': 'req-ready-1' },
      }),
    });

    await assert.rejects(
      () => api.health.getReadyz(),
      (error: unknown) => {
        assert.ok(error instanceof ApiError);
        assert.equal(error.code, 'DEPENDENCY_UNAVAILABLE');
        assert.equal(error.status, 503);
        assert.equal(error.requestId, 'req-ready-1');
        assert.deepEqual(error.details, { check: 'database' });
        assert.ok(error.userMessage.length > 0);
        return true;
      },
    );
  });
});

test('createMiniappApi (weapp): 网络失败映射为 ApiError(NETWORK_ERROR)', async () => {
  await withMiniGlobals(async () => {
    const { api } = createMiniappApi({
      platform: 'weapp',
      configuredBaseUrl: '',
      storage: memoryStorage(),
      requestFn: async () => {
        throw { errMsg: 'request:fail timeout' };
      },
    });
    await assert.rejects(
      () => api.health.getHealthz(),
      (error: unknown) => {
        assert.ok(error instanceof ApiError);
        assert.equal(error.code, 'NETWORK_ERROR');
        assert.equal(error.status, 0);
        return true;
      },
    );
  });
});

test('createMiniappApi (h5): 默认 baseUrl 为 /api，测试注入 fetch', async () => {
  const seen: string[] = [];
  const fakeFetch = (async (input: RequestInfo | URL) => {
    seen.push(typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url);
    return new Response('{"status":"ok"}', { status: 200, headers: { 'Content-Type': 'application/json' } });
  }) as typeof fetch;

  const { api, baseUrl } = createMiniappApi({
    platform: 'h5',
    configuredBaseUrl: '',
    storage: memoryStorage(),
    fetch: fakeFetch,
    Request: class TestRequest extends Request {
      constructor(input: RequestInfo | URL, init?: RequestInit) {
        super(typeof input === 'string' && input.startsWith('/') ? `http://localhost${input}` : input, init);
      }
    },
  });
  assert.equal(baseUrl, '/api');
  const health = await api.health.getHealthz();
  assert.deepEqual(health, { status: 'ok' });
  assert.deepEqual(seen, ['http://localhost/api/healthz']);
});

test('createMiniappApi (weapp): 缺少 requestFn 时抛出明确错误', () => {
  assert.throws(
    () =>
      createMiniappApi({
        platform: 'weapp',
        configuredBaseUrl: '',
        storage: memoryStorage(),
      }),
    /Taro\.request/,
  );
});
