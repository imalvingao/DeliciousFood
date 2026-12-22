import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createApiClient, executeApiCall } from './client.ts';
import { ApiError } from './errors.ts';

interface CapturedRequest {
  url: string;
  method: string;
  headers: Headers;
}

function mockFetch(
  handler: (req: CapturedRequest) => Response | Promise<Response>,
): { fetch: typeof globalThis.fetch; calls: CapturedRequest[] } {
  const calls: CapturedRequest[] = [];
  const fetchImpl = (async (input: RequestInfo | URL) => {
    const request = input as Request;
    const captured: CapturedRequest = {
      url: request.url,
      method: request.method,
      headers: request.headers,
    };
    calls.push(captured);
    return handler(captured);
  }) as typeof globalThis.fetch;
  return { fetch: fetchImpl, calls };
}

test('createApiClient.getHealthz：GET {baseUrl}/healthz 并返回数据（去除 baseUrl 末尾斜杠）', async () => {
  const { fetch, calls } = mockFetch(
    () => new Response(JSON.stringify({ status: 'ok' }), { status: 200, headers: { 'Content-Type': 'application/json' } }),
  );
  const client = createApiClient({ baseUrl: 'http://localhost:8080///', fetch });
  const data = await client.health.getHealthz();
  assert.deepEqual(data, { status: 'ok' });
  assert.equal(calls.length, 1);
  assert.equal(calls[0]?.url, 'http://localhost:8080/healthz');
  assert.equal(calls[0]?.method, 'GET');
  assert.equal(calls[0]?.headers.get('Authorization'), null);
});

test('鉴权中间件：同步 getToken 附加 Authorization: Bearer <token>', async () => {
  const { fetch, calls } = mockFetch(
    () => new Response(JSON.stringify({ status: 'ok' }), { status: 200 }),
  );
  const client = createApiClient({ baseUrl: 'http://localhost/api', getToken: () => 'tok-sync', fetch });
  await client.health.getHealthz();
  assert.equal(calls[0]?.url, 'http://localhost/api/healthz');
  assert.equal(calls[0]?.headers.get('Authorization'), 'Bearer tok-sync');
});

test('鉴权中间件：异步 getToken 与未登录（undefined/null/空串）不附加头', async () => {
  const { fetch, calls } = mockFetch(
    () => new Response(JSON.stringify({ status: 'ok' }), { status: 200 }),
  );
  const withToken = createApiClient({
    baseUrl: 'http://localhost/api',
    getToken: async () => 'tok-async',
    fetch,
  });
  await withToken.health.getHealthz();
  assert.equal(calls[0]?.headers.get('Authorization'), 'Bearer tok-async');

  for (const empty of [undefined, null, '']) {
    const client = createApiClient({ baseUrl: 'http://localhost/api', getToken: () => empty, fetch });
    await client.health.getHealthz();
    const last = calls[calls.length - 1];
    assert.equal(last?.headers.get('Authorization'), null);
  }
});

test('额外 headers 合并进请求', async () => {
  const { fetch, calls } = mockFetch(
    () => new Response(JSON.stringify({ status: 'ok' }), { status: 200 }),
  );
  const client = createApiClient({
    baseUrl: 'http://localhost/api',
    headers: { 'X-Client': 'miniapp' },
    getToken: () => 't',
    fetch,
  });
  await client.health.getHealthz();
  assert.equal(calls[0]?.headers.get('X-Client'), 'miniapp');
  assert.equal(calls[0]?.headers.get('Authorization'), 'Bearer t');
});

test('服务端统一错误体 → ApiError（code/status/details/requestId/userMessage）', async () => {
  const { fetch } = mockFetch(
    () =>
      new Response(
        JSON.stringify({
          error: {
            code: 'DEPENDENCY_UNAVAILABLE',
            message: '依赖服务不可用',
            details: { checks: { db: 'unavailable' } },
            request_id: 'req-503',
          },
        }),
        { status: 503, headers: { 'Content-Type': 'application/json', 'X-Request-Id': 'req-503' } },
      ),
  );
  const client = createApiClient({ baseUrl: 'http://localhost/api', fetch });
  await assert.rejects(
    () => client.health.getReadyz(),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'DEPENDENCY_UNAVAILABLE');
      assert.equal(err.status, 503);
      assert.equal(err.message, '依赖服务不可用');
      assert.deepEqual(err.details, { checks: { db: 'unavailable' } });
      assert.equal(err.requestId, 'req-503');
      assert.equal(err.userMessage, '服务暂不可用，请稍后再试');
      return true;
    },
  );
});

test('非 JSON 错误体：5xx → INTERNAL_ERROR，4xx → NETWORK_ERROR，并读取 X-Request-Id 响应头', async () => {
  const { fetch } = mockFetch((req) => {
    if (req.url.endsWith('/healthz')) {
      return new Response('<html>bad gateway</html>', { status: 502, headers: { 'X-Request-Id': 'gw-1' } });
    }
    return new Response('teapot', { status: 418 });
  });
  const client = createApiClient({ baseUrl: 'http://localhost/api', fetch });
  await assert.rejects(
    () => client.health.getHealthz(),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'INTERNAL_ERROR');
      assert.equal(err.status, 502);
      assert.equal(err.requestId, 'gw-1');
      return true;
    },
  );
  await assert.rejects(
    () => client.health.getReadyz(),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'NETWORK_ERROR');
      assert.equal(err.status, 418);
      return true;
    },
  );
});

test('业务错误码如 FEATURE_DISABLED / STOCK_INSUFFICIENT 映射中文 userMessage', async () => {
  const { fetch } = mockFetch(
    () =>
      new Response(
        JSON.stringify({ error: { code: 'FEATURE_DISABLED', message: 'disabled', request_id: 'r-403' } }),
        { status: 403, headers: { 'Content-Type': 'application/json' } },
      ),
  );
  const client = createApiClient({ baseUrl: 'http://localhost/api', fetch });
  await assert.rejects(
    () => client.health.getHealthz(),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'FEATURE_DISABLED');
      assert.equal(err.userMessage, '该功能暂未开放');
      return true;
    },
  );
});

test('fetch 网络异常（reject）统一映射为 NETWORK_ERROR，status=0', async () => {
  const failingFetch = (async () => {
    throw new TypeError('Failed to fetch');
  }) as typeof globalThis.fetch;
  const client = createApiClient({ baseUrl: 'http://localhost/api', fetch: failingFetch });
  await assert.rejects(
    () => client.health.getHealthz(),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'NETWORK_ERROR');
      assert.equal(err.status, 0);
      assert.equal(err.userMessage, '网络异常，请检查网络后重试');
      return true;
    },
  );
});

test('executeApiCall 直接解包 200 响应 / 映射错误', async () => {
  const ok = await executeApiCall(async () => ({
    data: { status: 'ok' as const },
    response: new Response(JSON.stringify({ status: 'ok' }), { status: 200 }),
  }));
  assert.deepEqual(ok, { status: 'ok' });

  await assert.rejects(
    () =>
      executeApiCall(async () => ({
        error: { error: { code: 'NOT_FOUND', message: 'missing', request_id: 'r-404' } },
        response: new Response('', { status: 404 }),
      })),
    (err: unknown) => {
      assert.ok(err instanceof ApiError);
      assert.equal(err.code, 'NOT_FOUND');
      assert.equal(err.status, 404);
      assert.equal(err.requestId, 'r-404');
      return true;
    },
  );
});
