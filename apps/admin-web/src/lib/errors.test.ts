import { describe, expect, it } from 'vitest';
import { ApiError } from 'api-client';
import { UNIFIED_ERROR_HINTS, describeApiError, isApiErrorCode } from './errors';

describe('admin-web 统一 API 错误展示', () => {
  it('FEATURE_DISABLED / WHITELIST_REQUIRED / FORBIDDEN 均映射中文提示', () => {
    expect(UNIFIED_ERROR_HINTS.FEATURE_DISABLED).toBe('该功能暂未开放');
    expect(UNIFIED_ERROR_HINTS.WHITELIST_REQUIRED).toBe('当前为邀请制阶段，暂未对你开放');
    expect(UNIFIED_ERROR_HINTS.FORBIDDEN).toBe('没有操作权限');
  });

  it('ApiError 转为统一展示：code / 中文提示 / requestId / details / 字段错误', () => {
    const error = new ApiError({
      code: 'VALIDATION_FAILED',
      message: 'invalid request',
      status: 422,
      requestId: 'req-042',
      details: {
        feature_key: 'city_agent.enabled',
        fields: [
          { field: 'reason', message: '原因不能为空' },
          { field: 'scope_id', message: '作用域 ID 非法' },
          { bad: 'ignored' },
        ],
      },
    });
    const info = describeApiError(error);
    expect(info.code).toBe('VALIDATION_FAILED');
    expect(info.message).toBe('填写内容有误，请检查后重试');
    expect(info.status).toBe(422);
    expect(info.requestId).toBe('req-042');
    expect(info.details?.feature_key).toBe('city_agent.enabled');
    expect(info.fieldErrors).toEqual([
      { field: 'reason', message: '原因不能为空' },
      { field: 'scope_id', message: '作用域 ID 非法' },
    ]);
  });

  it('FEATURE_DISABLED 与 WHITELIST_REQUIRED 展示稳定 code 与中文提示', () => {
    const disabled = describeApiError(new ApiError({ code: 'FEATURE_DISABLED', status: 403 }));
    expect(disabled.code).toBe('FEATURE_DISABLED');
    expect(disabled.message).toBe('该功能暂未开放');

    const whitelist = describeApiError(
      new ApiError({ code: 'WHITELIST_REQUIRED', status: 403, requestId: 'req-wl' }),
    );
    expect(whitelist.code).toBe('WHITELIST_REQUIRED');
    expect(whitelist.message).toBe('当前为邀请制阶段，暂未对你开放');
    expect(whitelist.requestId).toBe('req-wl');
  });

  it('FORBIDDEN 展示「没有操作权限」且可判定错误码', () => {
    const error = new ApiError({ code: 'FORBIDDEN', status: 403 });
    expect(describeApiError(error).message).toBe('没有操作权限');
    expect(isApiErrorCode(error, 'FORBIDDEN')).toBe(true);
    expect(isApiErrorCode(error, 'FEATURE_DISABLED')).toBe(false);
    expect(isApiErrorCode(new Error('x'), 'FORBIDDEN')).toBe(false);
  });

  it('非 ApiError 异常兜底为 UNKNOWN_ERROR', () => {
    expect(describeApiError(new Error('网络中断'))).toEqual({
      code: 'UNKNOWN_ERROR',
      message: '网络中断',
      fieldErrors: [],
    });
    const unknown = describeApiError({ weird: true });
    expect(unknown.code).toBe('UNKNOWN_ERROR');
    expect(unknown.message).toBe('请求失败，请稍后重试');
    expect(unknown.fieldErrors).toEqual([]);
  });
});
