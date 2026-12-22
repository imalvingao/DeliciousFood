// 统一错误码与中文提示映射（架构 §5.2 / §8.2）。
// 前端统一使用 ApiError.code 做分支处理，禁止页面内散落字符串判断。

export type ApiErrorCode =
  | 'VALIDATION_FAILED'
  | 'UNAUTHENTICATED'
  | 'FORBIDDEN'
  | 'FEATURE_DISABLED'
  | 'WHITELIST_REQUIRED'
  | 'NOT_FOUND'
  | 'CONFLICT'
  | 'INVALID_STATE_TRANSITION'
  | 'STOCK_INSUFFICIENT'
  | 'SLOT_FULL'
  | 'ALREADY_REDEEMED'
  | 'IDEMPOTENCY_CONFLICT'
  | 'BOOKING_EXPIRED'
  | 'SESSION_NOT_OPEN'
  | 'DUPLICATE_REVIEW'
  | 'GONE'
  | 'RULE_VIOLATION'
  | 'RATE_LIMITED'
  | 'INTERNAL_ERROR'
  | 'DEPENDENCY_UNAVAILABLE'
  | 'CHANNEL_UNAUTHORIZED'
  | 'NOT_IMPLEMENTED'
  | 'NETWORK_ERROR';

/** 服务端统一错误体（§5.2）：{"error":{"code","message","details","request_id"}} */
export interface ApiErrorBody {
  error: {
    code: string;
    message: string;
    details?: Record<string, unknown>;
    request_id: string;
  };
}

/** 错误码 → 界面中文提示（可按业务场景覆写）。 */
export const ERROR_MESSAGES: Record<string, string> = {
  VALIDATION_FAILED: '填写内容有误，请检查后重试',
  UNAUTHENTICATED: '登录已失效，请重新登录',
  FORBIDDEN: '没有操作权限',
  FEATURE_DISABLED: '该功能暂未开放',
  WHITELIST_REQUIRED: '当前为邀请制阶段，暂未对你开放',
  NOT_FOUND: '内容不存在或已下架',
  CONFLICT: '操作冲突，请刷新后重试',
  INVALID_STATE_TRANSITION: '当前状态不支持该操作',
  STOCK_INSUFFICIENT: '库存不足，请刷新后重试',
  SLOT_FULL: '该时段已约满，请选择其他时段',
  ALREADY_REDEEMED: '该订单已核销，请勿重复操作',
  IDEMPOTENCY_CONFLICT: '重复提交，请勿多次操作',
  BOOKING_EXPIRED: '订单已超时关闭',
  SESSION_NOT_OPEN: '该场次尚未开放',
  DUPLICATE_REVIEW: '你已评价过该订单',
  GONE: '内容已失效',
  RULE_VIOLATION: '不满足活动规则',
  RATE_LIMITED: '操作过于频繁，请稍后再试',
  INTERNAL_ERROR: '服务繁忙，请稍后再试',
  DEPENDENCY_UNAVAILABLE: '服务暂不可用，请稍后再试',
  CHANNEL_UNAUTHORIZED: '渠道暂未授权或配置缺失，请稍后再试',
  NOT_IMPLEMENTED: '功能开发中，敬请期待',
  NETWORK_ERROR: '网络异常，请检查网络后重试',
};

/** 解析服务端统一错误体；解析失败返回 null。 */
export function parseApiErrorBody(body: unknown): ApiErrorBody | null {
  if (typeof body !== 'object' || body === null) return null;
  const err = (body as { error?: unknown }).error;
  if (typeof err !== 'object' || err === null) return null;
  const code = (err as { code?: unknown }).code;
  const message = (err as { message?: unknown }).message;
  if (typeof code !== 'string') return null;
  return {
    error: {
      code,
      message: typeof message === 'string' ? message : '',
      details: (err as { details?: Record<string, unknown> }).details,
      request_id: typeof (err as { request_id?: unknown }).request_id === 'string'
        ? ((err as { request_id: string }).request_id)
        : '',
    },
  };
}

/** 前端统一异常类型：携带稳定 code、服务端 message、details 与 request_id。 */
export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  readonly details?: Record<string, unknown>;
  readonly requestId: string;

  constructor(init: {
    code: string;
    message?: string;
    status: number;
    details?: Record<string, unknown>;
    requestId?: string;
  }) {
    super(init.message || ERROR_MESSAGES[init.code] || '请求失败');
    this.name = 'ApiError';
    this.code = init.code;
    this.status = init.status;
    this.details = init.details;
    this.requestId = init.requestId ?? '';
  }

  /** 面向用户的中文提示（优先映射表，其次服务端 message）。 */
  get userMessage(): string {
    return ERROR_MESSAGES[this.code] ?? this.message;
  }
}

/**
 * 由已解析的响应体（或 openapi-fetch 返回的 error 原始值）构造 ApiError。
 * 用于响应体已被 openapi-fetch 读取（response.text()）后无法再 clone/json 的场景。
 */
export function apiErrorFromBody(body: unknown, status: number, headerRequestId?: string | null): ApiError {
  const requestId = headerRequestId || '';
  // openapi-fetch 对非 JSON 文本响应会原样返回字符串；这里尝试再解析一次。
  let candidate: unknown = body;
  if (typeof candidate === 'string') {
    try {
      candidate = candidate.length > 0 ? JSON.parse(candidate) : undefined;
    } catch {
      candidate = undefined;
    }
  }
  const parsed = parseApiErrorBody(candidate);
  if (parsed) {
    return new ApiError({
      code: parsed.error.code,
      message: parsed.error.message,
      status,
      details: parsed.error.details,
      requestId: parsed.error.request_id || requestId,
    });
  }
  return new ApiError({
    code: status >= 500 ? 'INTERNAL_ERROR' : 'NETWORK_ERROR',
    status,
    requestId,
  });
}

/** 将 fetch/openapi-fetch 响应转为 ApiError。 */
export async function toApiError(response: Response): Promise<ApiError> {
  let body: unknown = undefined;
  try {
    body = await response.clone().json();
  } catch {
    body = undefined;
  }
  return apiErrorFromBody(body, response.status, response.headers.get('X-Request-Id'));
}
