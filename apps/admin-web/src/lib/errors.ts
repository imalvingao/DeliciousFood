// 统一 API 错误展示描述（架构 §8.2：ApiError.code → 中文提示映射表）。
// 重点统一 FEATURE_DISABLED / WHITELIST_REQUIRED / FORBIDDEN 等错误码的界面提示。

import { ApiError, ERROR_MESSAGES } from 'api-client';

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

/** 统一错误码的中文提示（与 packages/api-client ERROR_MESSAGES 保持一致）。 */
export const UNIFIED_ERROR_HINTS: Record<string, string> = {
  FEATURE_DISABLED: ERROR_MESSAGES.FEATURE_DISABLED ?? '该功能暂未开放',
  WHITELIST_REQUIRED: ERROR_MESSAGES.WHITELIST_REQUIRED ?? '当前为邀请制阶段，暂未对你开放',
  FORBIDDEN: ERROR_MESSAGES.FORBIDDEN ?? '没有操作权限',
};

function extractFieldErrors(details?: Record<string, unknown>): FieldError[] {
  const raw = details?.fields;
  if (!Array.isArray(raw)) return [];
  const fields: FieldError[] = [];
  for (const item of raw) {
    if (typeof item !== 'object' || item === null) continue;
    const field = (item as { field?: unknown }).field;
    const message = (item as { message?: unknown }).message;
    if (typeof field === 'string' && typeof message === 'string') {
      fields.push({ field, message });
    }
  }
  return fields;
}

/** 将任意异常转换为界面统一使用的错误描述（code + 中文提示 + 请求 ID + 字段错误）。 */
export function describeApiError(error: unknown): ApiErrorDisplay {
  if (error instanceof ApiError) {
    return {
      code: error.code,
      message: error.userMessage || error.message || '请求失败',
      status: error.status,
      requestId: error.requestId || undefined,
      details: error.details,
      fieldErrors: extractFieldErrors(error.details),
    };
  }
  if (error instanceof Error && error.message.length > 0) {
    return { code: 'UNKNOWN_ERROR', message: error.message, fieldErrors: [] };
  }
  return { code: 'UNKNOWN_ERROR', message: '请求失败，请稍后重试', fieldErrors: [] };
}

export function isApiErrorCode(error: unknown, code: string): boolean {
  return error instanceof ApiError && error.code === code;
}
