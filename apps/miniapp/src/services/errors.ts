/**
 * 接口错误归一化与展示辅助（T08；沿用 admin-web 的统一错误展示口径）。
 *
 * 说明：登录/绑定场景优先展示服务端 message（例如 401「账号或密码错误」、
 * 409「该身份已绑定到其他账号，不会自动合并；请由用户显式操作」），
 * 避免被错误码映射表覆盖为通用提示；网络错误等无服务端 message 时回退映射表。
 */

import { ApiError } from 'api-client';

export interface FieldError {
  field: string;
  message: string;
}

export interface ApiErrorDisplay {
  code: string;
  message: string;
  status?: number;
  requestId?: string;
  details?: Record<string, unknown>;
  fieldErrors: FieldError[];
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** 从 details.fields（数组或对象形式）提取字段级错误。 */
export function extractFieldErrors(details?: Record<string, unknown>): FieldError[] {
  const raw = details?.fields;
  if (Array.isArray(raw)) {
    return raw
      .filter(isRecord)
      .map((item) => ({
        field: typeof item.field === 'string' ? item.field : '',
        message:
          typeof item.message === 'string' && item.message.trim().length > 0
            ? item.message
            : '填写有误',
      }))
      .filter((item) => item.field.length > 0);
  }
  if (isRecord(raw)) {
    return Object.entries(raw).map(([field, message]) => ({
      field,
      message: typeof message === 'string' && message.trim().length > 0 ? message : '填写有误',
    }));
  }
  return [];
}

/** 字段错误列表转为 field → message 映射（同字段取首条）。 */
export function fieldErrorMap(fieldErrors: readonly FieldError[]): Record<string, string> {
  const map: Record<string, string> = {};
  for (const item of fieldErrors) {
    if (!(item.field in map)) {
      map[item.field] = item.message;
    }
  }
  return map;
}

/** 将任意异常归一化为可展示结构。 */
export function describeApiError(error: unknown): ApiErrorDisplay {
  if (error instanceof ApiError) {
    const message = error.message?.trim() || error.userMessage || '请求失败';
    return {
      code: error.code,
      message,
      status: error.status || undefined,
      requestId: error.requestId || undefined,
      details: error.details,
      fieldErrors: extractFieldErrors(error.details),
    };
  }
  if (error instanceof Error) {
    return {
      code: 'UNKNOWN_ERROR',
      message: error.message || '请求失败，请稍后重试',
      fieldErrors: [],
    };
  }
  return {
    code: 'UNKNOWN_ERROR',
    message: '请求失败，请稍后重试',
    fieldErrors: [],
  };
}

export function isApiErrorCode(error: unknown, code: string): boolean {
  return error instanceof ApiError && error.code === code;
}

/** 会话失效（/v1/auth/me 等返回 401 UNAUTHENTICATED）：需要清理本地令牌并回到未登录态。 */
export function isSessionExpiredError(error: unknown): boolean {
  return error instanceof ApiError && (error.code === 'UNAUTHENTICATED' || error.status === 401);
}

/** 渠道能力列表尚未实现（501 NOT_IMPLEMENTED）。 */
export function isNotImplementedError(error: unknown): boolean {
  return isApiErrorCode(error, 'NOT_IMPLEMENTED');
}

/** 功能开关关闭 / 接口未实现（账单明细占位降级用）。 */
export function isFeatureUnavailableError(error: unknown): boolean {
  return (
    isApiErrorCode(error, 'NOT_IMPLEMENTED') ||
    isApiErrorCode(error, 'FEATURE_DISABLED') ||
    isApiErrorCode(error, 'NOT_FOUND')
  );
}

/** 解析 429 RATE_LIMITED 的 retry_after_seconds（支持 details 中的驼峰/下划线写法）。 */
export function parseRetryAfterSeconds(error: unknown): number | undefined {
  let details: Record<string, unknown> | undefined;
  if (error instanceof ApiError) {
    details = error.details;
  } else if (isRecord(error)) {
    if (isRecord(error.details)) {
      details = error.details;
    } else {
      details = error;
    }
  }
  if (!details) {
    return undefined;
  }
  const raw = details.retry_after_seconds ?? details.retryAfterSeconds ?? details.retry_after;
  const seconds = typeof raw === 'number' ? raw : typeof raw === 'string' ? Number(raw) : Number.NaN;
  if (!Number.isFinite(seconds) || seconds <= 0) {
    return undefined;
  }
  return Math.ceil(seconds);
}

/** 429 限流提示（附加等待秒数）。 */
export function formatRateLimitedMessage(display: ApiErrorDisplay): string {
  if (display.code !== 'RATE_LIMITED') {
    return display.message;
  }
  const seconds = parseRetryAfterSeconds(display);
  return seconds ? `${display.message}（约 ${seconds} 秒后可重试）` : display.message;
}
