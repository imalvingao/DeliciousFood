/**
 * 商户工作台纯逻辑（T13）：状态标签、格式化与表单默认值。
 * 不依赖 Taro 运行时，可在 node:test 中直接校验。
 */

import { formatFenAsYuan } from './product.ts';

export const BOOKING_STATUS_LABELS: Record<string, string> = {
  pending_payment: '待支付',
  paid: '已支付',
  confirmed: '已确认',
  redeemed: '已核销',
  cancelled: '已取消',
  expired: '已过期',
  refund_pending: '退款中',
  refunded: '已退款',
  closed_no_show: '爽约关闭',
};

export const SESSION_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  published: '已发布',
  cancelled: '已取消',
  ended: '已结束',
};

export const IDEA_STATUS_LABELS: Record<string, string> = {
  submitted: '待处理',
  under_review: '评审中',
  voting: '评审中',
  accepted: '已采纳',
  rejected: '未采纳',
  trial: '试做中',
  launched: '已上架',
  archived: '已归档',
};

export const SLOT_STATUS_LABELS: Record<string, string> = {
  active: '可预订',
  full: '已满',
  closed: '已关闭',
};

export const REVIEW_STATUS_LABELS: Record<string, string> = {
  pending: '待审核',
  approved: '已发布',
  published: '已发布',
  rejected: '已隐藏',
  hidden: '已隐藏',
};

export const REFUND_STATUS_LABELS: Record<string, string> = {
  pending: '待处理',
  processing: '处理中',
  succeeded: '已退款',
  success: '已退款',
  failed: '退款失败',
  cancelled: '已取消',
};

export function statusLabel(map: Record<string, string>, status?: string): string {
  if (!status) {
    return '—';
  }
  return map[status] ?? status;
}

/** 分 → “x.xx 元”（无值显示 —）。 */
export function formatYuan(fen?: number | null): string {
  if (typeof fen !== 'number' || Number.isNaN(fen)) {
    return '—';
  }
  return `${formatFenAsYuan(fen)} 元`;
}

/** RFC3339 时间展示为 YYYY-MM-DD HH:mm（UTC），空值显示 —。 */
export function formatDateTime(value?: string | null): string {
  if (!value) {
    return '—';
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())} ${pad(
    date.getUTCHours(),
  )}:${pad(date.getUTCMinutes())}`;
}

/** 日期时间输入展示为 YYYY-MM-DDTHH:mm（UTC，用于编辑向表单回填）。 */
export function toDateTimeInput(value?: string | null): string {
  if (!value) {
    return '';
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}T${pad(
    date.getUTCHours(),
  )}:${pad(date.getUTCMinutes())}`;
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

/** 营业日 YYYY-MM-DD（UTC）。 */
export function toDayString(date: Date): string {
  return `${date.getUTCFullYear()}-${pad2(date.getUTCMonth() + 1)}-${pad2(date.getUTCDate())}`;
}

/**
 * 默认新建场次草稿：次日 18:00-22:00（UTC）。
 * 表单输入接受 `YYYY-MM-DDTHH:mm`（UTC）与 RFC3339；统一转换为 RFC3339 UTC。
 */
export function buildDefaultSessionDraft(now: Date = new Date()): {
  day: string;
  start_at: string;
  end_at: string;
  address: string;
} {
  const day = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() + 1, 0, 0, 0));
  const start = new Date(day.getTime() + 18 * 60 * 60 * 1000);
  const end = new Date(day.getTime() + 22 * 60 * 60 * 1000);
  return {
    day: toDayString(day),
    start_at: start.toISOString().replace(/\.000Z$/, 'Z'),
    end_at: end.toISOString().replace(/\.000Z$/, 'Z'),
    address: '',
  };
}

/** 将 YYYY-MM-DDTHH:mm（UTC）或 RFC3339 归一化为 RFC3339 UTC；非法返回 null。 */
export function normalizeDateTimeInput(input: string): string | null {
  const value = input.trim();
  if (!value) {
    return null;
  }
  const localMatch = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(value);
  if (localMatch) {
    const [, y, mo, d, h, mi] = localMatch;
    const year = Number(y);
    const month = Number(mo);
    const day = Number(d);
    const hour = Number(h);
    const minute = Number(mi);
    if (month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59) {
      return null;
    }
    const date = new Date(Date.UTC(year, month - 1, day, hour, minute, 0));
    if (
      date.getUTCFullYear() !== year ||
      date.getUTCMonth() !== month - 1 ||
      date.getUTCDate() !== day ||
      date.getUTCHours() !== hour ||
      date.getUTCMinutes() !== minute
    ) {
      return null;
    }
    return date.toISOString().replace(/\.000Z$/, 'Z');
  }
  const rfcMatch =
    /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.\d+)?)?(Z|[+-]\d{2}:\d{2})$/.exec(value);
  if (!rfcMatch) {
    return null;
  }
  const [, , mo, d, h, mi, s] = rfcMatch;
  const month = Number(mo);
  const day = Number(d);
  const hour = Number(h);
  const minute = Number(mi);
  const second = s ? Number(s) : 0;
  if (month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 59) {
    return null;
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return null;
  }
  return date.toISOString().replace(/\.000Z$/, 'Z');
}

/** 表单时间片段（用于 <input type="time">）：HH:mm。 */
export function toTimeInput(value?: string | null): string {
  if (!value) {
    return '';
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return '';
  }
  return `${pad2(date.getUTCHours())}:${pad2(date.getUTCMinutes())}`;
}

/** 将日期与 HH:mm 组合为 RFC3339 UTC；非法返回 null。 */
export function combineDayTime(day: string, time: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day.trim()) || !/^\d{2}:\d{2}$/.test(time.trim())) {
    return null;
  }
  return normalizeDateTimeInput(`${day.trim()}T${time.trim()}`);
}

/** 校验场次草稿的必填与时间顺序，返回字段级错误映射。 */
export function validateSessionDraft(input: {
  day: string;
  start_at: string;
  end_at: string;
  address?: string;
}): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!/^\d{4}-\d{2}-\d{2}$/.test(input.day.trim())) {
    errors.day = '营业日格式需为 YYYY-MM-DD';
  }
  const start = normalizeDateTimeInput(input.start_at);
  const end = normalizeDateTimeInput(input.end_at);
  if (!start) {
    errors.start_at = '开始时间格式需为 RFC3339 或 YYYY-MM-DDTHH:mm';
  }
  if (!end) {
    errors.end_at = '结束时间格式需为 RFC3339 或 YYYY-MM-DDTHH:mm';
  }
  if (start && end && new Date(start).getTime() >= new Date(end).getTime()) {
    errors.end_at = '结束时间必须晚于开始时间';
  }
  if (input.address && input.address.trim().length > 255) {
    errors.address = '地址长度不能超过 255 个字符';
  }
  return errors;
}

/** 核销凭证 redeem_token 实际长度约 145 字符（base64url 负载 + . + 64 位签名），输入框需放宽 Taro 默认 140 字符上限。 */
export const REDEEM_CODE_MAX_LENGTH = 2048;

/** 核销输入识别：含单个点号且非空视为核销凭证（redeem_token），否则按订单号提交。 */
export function buildRedeemRequest(
  input: string,
  options?: { confirmOrder?: boolean },
): { booking_no?: string; redeem_token?: string; confirm_order?: boolean } {
  const value = input.trim();
  const dotCount = value.split('.').length - 1;
  const base = dotCount === 1 ? { redeem_token: value } : { booking_no: value };
  if (options?.confirmOrder === true) {
    return { ...base, confirm_order: true };
  }
  return base;
}

/**
 * 解析扫码结果中的核销凭证/订单号：
 * - 支持服务端 HTTPS 落地页 `.../pages/merchant/redeem-confirm/index?code=xxx`；
 * - 支持历史占位协议 `dfredeem://xxx`；
 * - 支持直接扫描到裸核销码或订单号（扫码枪/手工贴码场景）。
 * 不合法或空内容返回空字符串，由页面给出明确错误提示。
 */
export function extractRedeemCodeFromScan(raw: string): string {
  const value = (raw ?? '').trim();
  if (!value) {
    return '';
  }
  if (value.startsWith('dfredeem://')) {
    return value.slice('dfredeem://'.length).trim();
  }
  if (/^https?:\/\//i.test(value) || value.startsWith('/pages/')) {
    const queryIndex = value.indexOf('?');
    if (queryIndex < 0) {
      return '';
    }
    const pathAndQuery = value.slice(queryIndex);
    const pathPart = /^https?:\/\//i.test(value)
      ? value.replace(/^https?:\/\//i, '').split('?')[0].split('#')[0].replace(/^[^/]*/, '')
      : value.split('?')[0].split('#')[0];
    if (!pathPart.startsWith('/pages/merchant/redeem-confirm/index')) {
      return '';
    }
    const query = pathAndQuery.slice(1).split('#')[0];
    for (const part of query.split('&')) {
      const eq = part.indexOf('=');
      const key = eq >= 0 ? part.slice(0, eq) : part;
      if (key !== 'code') continue;
      const rawVal = eq >= 0 ? part.slice(eq + 1) : '';
      try {
        return decodeURIComponent(rawVal).trim();
      } catch {
        return '';
      }
    }
    return '';
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(value)) {
    return '';
  }
  return value;
}

/** 待接单订单的扫码确认页动作提示（探索阶段不自动接单）。 */
export function isPaidAwaitingConfirm(lookup: {
  booking?: { status?: string | null } | null;
  can_redeem?: boolean | null;
  requires_order_confirm?: boolean | null;
}): boolean {
  const status = lookup.booking?.status;
  return Boolean(lookup.requires_order_confirm) || (status === 'paid' && !lookup.can_redeem);
}

/** 商户订单状态补充标签：paid 明确展示为待接单，其余沿用状态中文。 */
export function merchantBookingStatusLabel(status?: string | null): string {
  if (status === 'paid') {
    return '已支付·待接单';
  }
  return statusLabel(BOOKING_STATUS_LABELS, status ?? undefined);
}

/** 看板指标展示：unit=fen 转元；unit=ratio 转百分比；空值/NaN 统一显示 —。 */
export function formatMetricValue(metric: { value?: number; unit?: string }): string {
  const { value, unit } = metric;
  if (typeof value !== 'number' || Number.isNaN(value)) {
    return '—';
  }
  if (unit === 'fen') {
    return formatYuan(value);
  }
  if (unit === 'ratio') {
    return `${(value * 100).toFixed(1)}%`;
  }
  if (unit === 'count') {
    return `${value}`;
  }
  return unit ? `${value} ${unit}` : `${value}`;
}

/** 时间容量汇总（备菜汇总时段行）；无行时显示 0。 */
export function sumSlotPartyCount(rows: readonly { party_count?: number }[]): number {
  return rows.reduce((sum, row) => sum + (typeof row.party_count === 'number' ? row.party_count : 0), 0);
}
