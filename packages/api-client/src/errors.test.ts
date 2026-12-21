import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError, ERROR_MESSAGES, parseApiErrorBody, toApiError } from './errors.ts';

test('parseApiErrorBody 解析统一错误体', () => {
  const parsed = parseApiErrorBody({
    error: { code: 'FEATURE_DISABLED', message: '功能未开放', request_id: 'req-1' },
  });
  assert.deepEqual(parsed, {
    error: { code: 'FEATURE_DISABLED', message: '功能未开放', details: undefined, request_id: 'req-1' },
  });
});

test('parseApiErrorBody 对非法输入返回 null', () => {
  assert.equal(parseApiErrorBody(null), null);
  assert.equal(parseApiErrorBody({}), null);
  assert.equal(parseApiErrorBody({ error: { message: 'x' } }), null);
});

test('ApiError.userMessage 使用中文映射表', () => {
  const err = new ApiError({ code: 'STOCK_INSUFFICIENT', status: 409, message: 'sold out' });
  assert.equal(err.userMessage, ERROR_MESSAGES.STOCK_INSUFFICIENT);
  assert.equal(err.code, 'STOCK_INSUFFICIENT');
  assert.equal(err.status, 409);
});

test('toApiError 解析服务端 503 统一错误体', async () => {
  const res = new Response(
    JSON.stringify({ error: { code: 'DEPENDENCY_UNAVAILABLE', message: '依赖服务不可用', request_id: 'r-2' } }),
    { status: 503, headers: { 'Content-Type': 'application/json' } },
  );
  const err = await toApiError(res);
  assert.equal(err.code, 'DEPENDENCY_UNAVAILABLE');
  assert.equal(err.status, 503);
  assert.equal(err.requestId, 'r-2');
});

test('toApiError 对非 JSON 响应降级为 NETWORK_ERROR/INTERNAL_ERROR', async () => {
  const e1 = await toApiError(new Response('bad gateway', { status: 502 }));
  assert.equal(e1.code, 'INTERNAL_ERROR');
  const e2 = await toApiError(new Response('oops', { status: 418 }));
  assert.equal(e2.code, 'NETWORK_ERROR');
});

test('NOT_IMPLEMENTED（501 占位）有中文提示且可解析', async () => {
  assert.ok(ERROR_MESSAGES.NOT_IMPLEMENTED);
  const res = new Response(
    JSON.stringify({ error: { code: 'NOT_IMPLEMENTED', message: '接口尚未实现', request_id: 'r-501' } }),
    { status: 501, headers: { 'Content-Type': 'application/json' } },
  );
  const err = await toApiError(res);
  assert.equal(err.code, 'NOT_IMPLEMENTED');
  assert.equal(err.status, 501);
  assert.equal(err.requestId, 'r-501');
  assert.equal(err.userMessage, ERROR_MESSAGES.NOT_IMPLEMENTED);
});
