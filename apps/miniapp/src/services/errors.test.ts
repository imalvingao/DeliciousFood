import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from 'api-client';
import {
  describeApiError,
  extractFieldErrors,
  fieldErrorMap,
  formatRateLimitedMessage,
  isApiErrorCode,
  isFeatureUnavailableError,
  isNotImplementedError,
  isSessionExpiredError,
  parseRetryAfterSeconds,
} from './errors.ts';

test('describeApiError：优先展示服务端 message，缺失时回退错误码映射', () => {
  const withMessage = describeApiError(
    new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '账号或密码错误' }),
  );
  assert.equal(withMessage.code, 'UNAUTHENTICATED');
  assert.equal(withMessage.message, '账号或密码错误');
  assert.equal(withMessage.status, 401);
  assert.deepEqual(withMessage.fieldErrors, []);

  const withoutMessage = describeApiError(new ApiError({ code: 'FORBIDDEN', status: 403 }));
  assert.equal(withoutMessage.message, '没有操作权限');
});

test('describeApiError：非 ApiError 归一化为 UNKNOWN_ERROR', () => {
  const error = describeApiError(new Error('boom'));
  assert.equal(error.code, 'UNKNOWN_ERROR');
  assert.equal(error.message, 'boom');
  const unknown = describeApiError('oops');
  assert.equal(unknown.code, 'UNKNOWN_ERROR');
  assert.equal(unknown.message, '请求失败，请稍后重试');
});

test('extractFieldErrors / fieldErrorMap：支持数组与对象两种 details.fields 形式', () => {
  const fromArray = extractFieldErrors({
    fields: [
      { field: 'confirm_merge', message: '必须为 true' },
      { field: '', message: '忽略' },
      { field: 'phone' },
      'bad',
    ],
  });
  assert.deepEqual(fromArray, [
    { field: 'confirm_merge', message: '必须为 true' },
    { field: 'phone', message: '填写有误' },
  ]);
  assert.deepEqual(fieldErrorMap(fromArray), {
    confirm_merge: '必须为 true',
    phone: '填写有误',
  });

  const fromObject = extractFieldErrors({ fields: { username: '必填', password: '  ' } });
  assert.deepEqual(fromObject, [
    { field: 'username', message: '必填' },
    { field: 'password', message: '填写有误' },
  ]);
  assert.deepEqual(extractFieldErrors(undefined), []);
  assert.deepEqual(extractFieldErrors({}), []);

  const duplicated = fieldErrorMap([
    { field: 'username', message: '第一条' },
    { field: 'username', message: '第二条' },
  ]);
  assert.deepEqual(duplicated, { username: '第一条' });
});

test('错误码判定：会话失效、未实现、功能不可用', () => {
  assert.equal(
    isSessionExpiredError(new ApiError({ code: 'UNAUTHENTICATED', status: 401 })),
    true,
  );
  assert.equal(isSessionExpiredError(new ApiError({ code: 'FORBIDDEN', status: 401 })), true);
  assert.equal(isSessionExpiredError(new ApiError({ code: 'FORBIDDEN', status: 403 })), false);
  assert.equal(isSessionExpiredError(new Error('x')), false);

  assert.equal(isApiErrorCode(new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }), 'NOT_IMPLEMENTED'), true);
  assert.equal(isNotImplementedError(new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 })), true);
  assert.equal(isNotImplementedError(new ApiError({ code: 'INTERNAL_ERROR', status: 500 })), false);

  assert.equal(isFeatureUnavailableError(new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 })), true);
  assert.equal(isFeatureUnavailableError(new ApiError({ code: 'FEATURE_DISABLED', status: 403 })), true);
  assert.equal(isFeatureUnavailableError(new ApiError({ code: 'NOT_FOUND', status: 404 })), true);
  assert.equal(isFeatureUnavailableError(new ApiError({ code: 'FORBIDDEN', status: 403 })), false);
});

test('parseRetryAfterSeconds / formatRateLimitedMessage：解析 429 重试等待并展示', () => {
  assert.equal(
    parseRetryAfterSeconds(
      new ApiError({ code: 'RATE_LIMITED', status: 429, details: { retry_after_seconds: 300 } }),
    ),
    300,
  );
  assert.equal(
    parseRetryAfterSeconds(new ApiError({ code: 'RATE_LIMITED', status: 429, details: { retryAfterSeconds: 12.2 } })),
    13,
  );
  assert.equal(
    parseRetryAfterSeconds(new ApiError({ code: 'RATE_LIMITED', status: 429, details: { retry_after: '60' } })),
    60,
  );
  assert.equal(
    parseRetryAfterSeconds(new ApiError({ code: 'RATE_LIMITED', status: 429, details: { retry_after: 0 } })),
    undefined,
  );
  assert.equal(parseRetryAfterSeconds(new Error('x')), undefined);
  assert.equal(parseRetryAfterSeconds({ retry_after_seconds: 5 } as unknown), 5);

  const display = describeApiError(
    new ApiError({
      code: 'RATE_LIMITED',
      status: 429,
      message: '操作过于频繁，请稍后再试',
      details: { retry_after_seconds: 300 },
    }),
  );
  assert.equal(formatRateLimitedMessage(display), '操作过于频繁，请稍后再试（约 300 秒后可重试）');

  const forbidden = describeApiError(new ApiError({ code: 'FORBIDDEN', status: 403, message: '没有权限' }));
  assert.equal(formatRateLimitedMessage(forbidden), '没有权限');

  const rateLimitedNoDetails = describeApiError(
    new ApiError({ code: 'RATE_LIMITED', status: 429, message: '操作过于频繁' }),
  );
  assert.equal(formatRateLimitedMessage(rateLimitedNoDetails), '操作过于频繁');
});
