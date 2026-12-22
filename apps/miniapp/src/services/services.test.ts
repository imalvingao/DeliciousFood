import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  DEFAULT_H5_API_BASE_URL,
  DEFAULT_WEAPP_API_BASE_URL,
  resolveApiBaseUrl,
} from './url.ts';
import {
  AUTH_TOKEN_STORAGE_KEY,
  createTokenStore,
  type TokenStorage,
} from './token.ts';
import {
  MiniHeaders,
  MiniRequest,
  MiniResponse,
  createTaroFetch,
  type TaroRequestOptions,
  type TaroRequestResult,
} from './http-polyfill.ts';

test('resolveApiBaseUrl: 环境变量优先并去除末尾斜杠', () => {
  assert.equal(
    resolveApiBaseUrl({ platform: 'weapp', configuredBaseUrl: 'https://api.example.com/' }),
    'https://api.example.com',
  );
  assert.equal(
    resolveApiBaseUrl({ platform: 'h5', configuredBaseUrl: '  https://api.example.com/// ' }),
    'https://api.example.com',
  );
});

test('resolveApiBaseUrl: 未配置时 h5 → /api，weapp → localhost:8080', () => {
  assert.equal(resolveApiBaseUrl({ platform: 'h5', configuredBaseUrl: '' }), DEFAULT_H5_API_BASE_URL);
  assert.equal(resolveApiBaseUrl({ platform: 'h5', configuredBaseUrl: '   ' }), '/api');
  assert.equal(resolveApiBaseUrl({ platform: 'weapp', configuredBaseUrl: undefined }), DEFAULT_WEAPP_API_BASE_URL);
  assert.equal(resolveApiBaseUrl({}), 'http://localhost:8080');
});

function createMemoryStorage(): TokenStorage & { values: Map<string, string> } {
  const values = new Map<string, string>();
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

test('tokenStore: 读写/去空白/清空/isAuthenticated', () => {
  const storage = createMemoryStorage();
  const store = createTokenStore(storage);
  assert.equal(store.getToken(), undefined);
  assert.equal(store.isAuthenticated(), false);

  store.setToken('  token-123  ');
  assert.equal(storage.values.get(AUTH_TOKEN_STORAGE_KEY), 'token-123');
  assert.equal(store.getToken(), 'token-123');
  assert.equal(store.isAuthenticated(), true);

  store.setToken('   ');
  assert.equal(store.getToken(), undefined);
  assert.equal(storage.values.has(AUTH_TOKEN_STORAGE_KEY), false);

  store.setToken('t2');
  store.clearToken();
  assert.equal(store.isAuthenticated(), false);
});

test('tokenStore: 非字符串存储值视为未登录', () => {
  const storage = createMemoryStorage();
  storage.set(AUTH_TOKEN_STORAGE_KEY, '');
  assert.equal(createTokenStore(storage).getToken(), undefined);
});

test('MiniHeaders: 大小写不敏感 get/set/delete/append/toObject', () => {
  const headers = new MiniHeaders({ 'Content-Type': 'application/json', 'X-Test': ['a', 'b'] });
  assert.equal(headers.get('content-type'), 'application/json');
  assert.equal(headers.get('X-TEST'), 'a, b');
  headers.append('X-Test', 'c');
  assert.equal(headers.get('x-test'), 'a, b, c');
  headers.set('x-test', 'z');
  assert.equal(headers.get('X-Test'), 'z');
  assert.equal(headers.has('CONTENT-TYPE'), true);
  headers.delete('content-type');
  assert.equal(headers.get('Content-Type'), null);
  assert.deepEqual(headers.toObject(), { 'x-test': 'z' });
  const cloned = headers.clone();
  cloned.set('x-test', 'other');
  assert.equal(headers.get('x-test'), 'z');
});

test('MiniHeaders: 支持数组与 entries 初始化', () => {
  const fromArray = new MiniHeaders([
    ['Authorization', 'Bearer t'],
    ['Accept', 'application/json'],
  ]);
  assert.equal(fromArray.get('authorization'), 'Bearer t');
  const fromEntries = new MiniHeaders(new Map([['X-From', 'map']]));
  assert.equal(fromEntries.get('x-from'), 'map');
});

test('MiniRequest: 方法大写化与 body 序列化', () => {
  const req = new MiniRequest('http://localhost:8080/healthz');
  assert.equal(req.method, 'GET');
  assert.equal(req.body, undefined);

  const post = new MiniRequest('http://localhost:8080/v1/orders', {
    method: 'post',
    headers: { 'Content-Type': 'application/json' },
    body: { amount_fen: 100 },
    redirect: 'follow',
  });
  assert.equal(post.method, 'POST');
  assert.equal(post.body, '{"amount_fen":100}');
  assert.equal(post.headers.get('content-type'), 'application/json');
  assert.equal(post.redirect, 'follow');
});

test('MiniResponse: 状态码/ok/text/json/clone', async () => {
  const ok = new MiniResponse('{"status":"ok"}', { status: 200, headers: { 'X-Request-Id': 'req-1' } });
  assert.equal(ok.ok, true);
  assert.equal(await ok.text(), '{"status":"ok"}');
  assert.deepEqual(await ok.json(), { status: 'ok' });
  assert.equal(ok.headers.get('x-request-id'), 'req-1');

  const err = new MiniResponse('{"error":{"code":"DEPENDENCY_UNAVAILABLE"}}', { status: 503 });
  assert.equal(err.ok, false);
  assert.equal(err.status, 503);
  const cloned = err.clone();
  assert.equal(cloned.status, 503);
  assert.equal(await cloned.text(), '{"error":{"code":"DEPENDENCY_UNAVAILABLE"}}');
});

test('createTaroFetch: GET 不带 data，透传状态码/响应头/文本', async () => {
  const calls: TaroRequestOptions[] = [];
  const requestFn = async (options: TaroRequestOptions): Promise<TaroRequestResult> => {
    calls.push(options);
    return { statusCode: 200, data: '{"status":"ok"}', header: { 'Content-Type': 'application/json' } };
  };
  const fetchFn = createTaroFetch(requestFn);
  const request = new MiniRequest('http://localhost:8080/healthz', {
    method: 'GET',
    headers: { Accept: 'application/json' },
  });
  const response = await fetchFn(request as unknown as Parameters<typeof fetchFn>[0]);
  assert.equal(calls.length, 1);
  const sent = calls[0];
  assert.ok(sent);
  assert.equal(sent.url, 'http://localhost:8080/healthz');
  assert.equal(sent.method, 'GET');
  assert.equal(sent.data, undefined);
  assert.equal(sent.dataType, 'text');
  assert.equal(sent.header.Accept, 'application/json');
  assert.equal(response.status, 200);
  assert.equal(await response.text(), '{"status":"ok"}');
  assert.equal(response.headers.get('content-type'), 'application/json');
});

test('createTaroFetch: POST 发送 JSON body，非 2xx 保留错误体', async () => {
  const calls: TaroRequestOptions[] = [];
  const requestFn = async (options: TaroRequestOptions): Promise<TaroRequestResult> => {
    calls.push(options);
    return {
      statusCode: 400,
      data: '{"error":{"code":"VALIDATION_FAILED","message":"bad"}}',
      header: { 'X-Request-Id': 'req-err' },
    };
  };
  const fetchFn = createTaroFetch(requestFn);
  const request = new MiniRequest('http://localhost:8080/v1/orders', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: { party_size: 4 },
  });
  const response = await fetchFn(request as unknown as Parameters<typeof fetchFn>[0]);
  assert.equal(calls[0]?.method, 'POST');
  assert.equal(calls[0]?.data, '{"party_size":4}');
  assert.equal(response.ok, false);
  assert.equal(response.status, 400);
  assert.equal(response.headers.get('x-request-id'), 'req-err');
  assert.equal(await response.text(), '{"error":{"code":"VALIDATION_FAILED","message":"bad"}}');
});

test('createTaroFetch: Taro.request 失败转为 Error（保留 errMsg）', async () => {
  const fetchFn = createTaroFetch(async () => {
    throw { errMsg: 'request:fail timeout' };
  });
  const request = new MiniRequest('http://localhost:8080/healthz');
  await assert.rejects(
    () => fetchFn(request as unknown as Parameters<typeof fetchFn>[0]),
    /request:fail timeout/,
  );
});
