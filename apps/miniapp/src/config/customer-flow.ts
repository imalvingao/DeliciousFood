/**
 * 顾客端全流程（T12）纯逻辑与展示口径。
 *
 * 不依赖 Taro 运行时，可在 node:test 中直接校验：
 * - 订金/尾款计算：deposit = ceil(total × deposit_ratio_bp / 10000)，payable = total - deposit（与 T10 一致）；
 * - 规则快照字段展示文案（抵扣/退款/爽约/截止线/版本）；
 * - 预约、评价表单校验；
 * - 错误码提示（STOCK_INSUFFICIENT / SLOT_FULL / BOOKING_EXPIRED / FEATURE_DISABLED / WHITELIST_REQUIRED 等）。
 */

import { ApiError } from 'api-client';
import { describeApiError, type ApiErrorDisplay } from '../services/errors.ts';

export interface RuleSnapshotLike {
  deposit_ratio_bp: number;
  cancel_cutoff_hours: number;
  refund_policy_text: string;
  missed_policy_text: string;
  rule_version: string;
}

export interface PricedItem {
  price_fen: number;
  qty: number;
}

export interface BookingTotals {
  items_amount_fen: number;
  deposit_amount_fen: number;
  payable_amount_fen: number;
}

/** 订金计算：ceil(total × ratioBp / 10000)；ratioBp 超过 10000 时按 100% 处理。 */
export function computeDepositFen(totalFen: number, ratioBp: number): number {
  if (!Number.isFinite(totalFen) || totalFen <= 0 || !Number.isFinite(ratioBp) || ratioBp <= 0) {
    return 0;
  }
  const capped = Math.min(Math.floor(ratioBp), 10000);
  return Math.ceil((totalFen * capped) / 10000);
}

/** 订单金额试算：菜品总额、本次支付订金、到店尾款（总额 - 订金）。 */
export function calculateBookingTotals(items: readonly PricedItem[], ratioBp: number): BookingTotals {
  const itemsAmount = items.reduce((sum, item) => {
    const qty = Number.isFinite(item.qty) && item.qty > 0 ? Math.floor(item.qty) : 0;
    const price = Number.isFinite(item.price_fen) && item.price_fen > 0 ? Math.floor(item.price_fen) : 0;
    return sum + price * qty;
  }, 0);
  const deposit = computeDepositFen(itemsAmount, ratioBp);
  return {
    items_amount_fen: itemsAmount,
    deposit_amount_fen: deposit,
    payable_amount_fen: Math.max(itemsAmount - deposit, 0),
  };
}

/** 分转元展示（两位小数，不带货币符号）。 */
export function formatFenAsYuanText(fen: number): string {
  const safe = Number.isFinite(fen) ? fen : 0;
  return (safe / 100).toFixed(2);
}

/** 分转“x.xx 元”展示。 */
export function formatYuan(fen: number): string {
  return `${formatFenAsYuanText(fen)} 元`;
}

/** 订金比例（基点）→ 百分比文案（如 2000 → 20%，2050 → 20.5%）。 */
export function formatDepositRatio(bp: number): string {
  const safe = Number.isFinite(bp) && bp > 0 ? Math.min(Math.floor(bp), 10000) : 0;
  const percent = safe / 100;
  const text = Number.isInteger(percent) ? String(percent) : percent.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
  return `${text}%（${safe} bp）`;
}

/** 取消截止小时数文案：0 表示不设截止线。 */
export function formatCancelCutoffHours(hours: number): string {
  if (!Number.isFinite(hours) || hours <= 0) {
    return '不设开席前取消截止时间（开席前通知商户取消均可全额退还订金）';
  }
  return `开席前 ${Math.floor(hours)} 小时截止取消（超过截止时间取消不予退还订金）`;
}

/** 将 ISO 时间格式化为 Asia/Shanghai 的 YYYY-MM-DD HH:mm（避免测试环境时区差异）。 */
export function formatDateTime(iso?: string | null): string {
  if (!iso) {
    return '—';
  }
  const time = new Date(iso);
  if (Number.isNaN(time.getTime())) {
    return iso;
  }
  const shanghai = new Date(time.getTime() + 8 * 60 * 60 * 1000);
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${shanghai.getUTCFullYear()}-${pad(shanghai.getUTCMonth() + 1)}-${pad(shanghai.getUTCDate())} ${pad(
    shanghai.getUTCHours(),
  )}:${pad(shanghai.getUTCMinutes())}`;
}

/** 仅时间 HH:mm（Asia/Shanghai）。 */
export function formatTime(iso?: string | null): string {
  const full = formatDateTime(iso);
  return full.includes(' ') ? full.split(' ')[1]! : full;
}

const STATUS_FALLBACK = '未知状态';

export const BOOKING_STATUS_LABELS: Record<string, string> = {
  pending_payment: '待支付',
  paid: '已支付（待接单）',
  confirmed: '已确认',
  redeemed: '已核销',
  cancelled: '已取消',
  expired: '已超时关闭',
  refund_pending: '退款处理中',
  refunded: '已退款',
  closed_no_show: '爽约关闭',
};

export function bookingStatusLabel(status?: string | null): string {
  if (!status) return STATUS_FALLBACK;
  return BOOKING_STATUS_LABELS[status] ?? status;
}

export const PAYMENT_STATUS_LABELS: Record<string, string> = {
  pending: '待支付',
  paid: '已支付',
  failed: '支付失败',
  expired: '支付已超时',
  refunded: '已退款',
  partially_refunded: '部分退款',
};

export function paymentStatusLabel(status?: string | null): string {
  if (!status) return STATUS_FALLBACK;
  return PAYMENT_STATUS_LABELS[status] ?? status;
}

export const REFUND_STATUS_LABELS: Record<string, string> = {
  pending: '退款处理中',
  processing: '退款处理中',
  succeeded: '退款成功',
  failed: '退款失败',
  cancelled: '退款已取消',
};

export function refundStatusLabel(status?: string | null): string {
  if (!status) return STATUS_FALLBACK;
  return REFUND_STATUS_LABELS[status] ?? status;
}

export const IDEA_STATUS_LABELS: Record<string, string> = {
  submitted: '已提交',
  voting: '投票中',
  accepted: '已采纳',
  rejected: '未采纳',
  trial: '试做中',
  launched: '已上架',
  archived: '已归档',
};

export const IDEA_PROGRESS_STEPS = ['submitted', 'accepted', 'trial', 'launched'] as const;

export function ideaStatusLabel(status?: string | null): string {
  if (!status) return STATUS_FALLBACK;
  return IDEA_STATUS_LABELS[status] ?? status;
}

export const PAYMENT_PROVIDER_LABELS: Record<string, string> = {
  mock: 'Mock 支付（联调）',
  wechat: '微信支付',
};

export function paymentProviderLabel(provider?: string | null): string {
  if (!provider) return '支付渠道';
  return PAYMENT_PROVIDER_LABELS[provider] ?? provider;
}

/** 必填错误码的用户提示（覆盖服务端可能返回的通用文案，保证验收口径一致）。 */
export const CUSTOMER_ERROR_MESSAGES: Record<string, string> = {
  STOCK_INSUFFICIENT: '库存不足，请调整菜品数量后重试',
  SLOT_FULL: '该时段已满，请选择其他时段',
  BOOKING_EXPIRED: '订单已超时关闭，请重新下单',
  FEATURE_DISABLED: '当前功能暂未开放',
  WHITELIST_REQUIRED: '当前处于邀请制试点阶段，请通过商户分享卡进入或联系运营开通权限',
  UNAUTHENTICATED: '请先登录后再继续操作',
  SESSION_NOT_OPEN: '场次未开放或已开席，请选择其他场次',
  ALREADY_REDEEMED: '该订单已核销，请勿重复核销',
  DUPLICATE_REVIEW: '该订单已评价，不能重复评价',
  IDEMPOTENCY_CONFLICT: '重复提交内容不一致，请刷新后重试',
};

/** 仅这些错误码以固定提示覆盖服务端 message；其余保留服务端 message（缺失时回退映射）。 */
const FIXED_MESSAGE_CODES = new Set([
  'STOCK_INSUFFICIENT',
  'SLOT_FULL',
  'BOOKING_EXPIRED',
  'FEATURE_DISABLED',
  'WHITELIST_REQUIRED',
  'UNAUTHENTICATED',
  'SESSION_NOT_OPEN',
  'ALREADY_REDEEMED',
  'DUPLICATE_REVIEW',
  'IDEMPOTENCY_CONFLICT',
]);

export interface CustomerErrorDisplay extends ApiErrorDisplay {
  /** 是否属于可重试的临时错误（网络/限流/服务端错误） */
  retryable: boolean;
}

/** 顾客端错误归一化：保留 code/status/details/fieldErrors，并补充统一提示与可重试标记。 */
export function describeCustomerError(error: unknown): CustomerErrorDisplay {
  const display = describeApiError(error);
  const fixed = FIXED_MESSAGE_CODES.has(display.code) ? CUSTOMER_ERROR_MESSAGES[display.code] : undefined;
  const message = fixed ?? (display.message?.trim() || CUSTOMER_ERROR_MESSAGES[display.code] || '请求失败，请稍后重试');
  const retryable =
    display.code === 'NETWORK_ERROR' ||
    display.code === 'RATE_LIMITED' ||
    display.code === 'INTERNAL_ERROR' ||
    display.code === 'DEPENDENCY_UNAVAILABLE' ||
    (typeof display.status === 'number' && display.status >= 500);
  return { ...display, message, retryable };
}

export function isFeatureDisabledError(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'FEATURE_DISABLED';
}

export function isWhitelistRequiredError(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'WHITELIST_REQUIRED';
}

/** 顾客端错误提示的稳定 testid（便于异常态自动化断言）。 */
export function customerErrorTestId(code: string): string {
  switch (code) {
    case 'FEATURE_DISABLED':
      return 'feature-disabled-notice';
    case 'WHITELIST_REQUIRED':
      return 'whitelist-required-notice';
    case 'STOCK_INSUFFICIENT':
      return 'stock-insufficient-notice';
    case 'SLOT_FULL':
      return 'slot-full-notice';
    case 'BOOKING_EXPIRED':
      return 'booking-expired-notice';
    default:
      return 'customer-error-notice';
  }
}

/** 生成幂等键（不适配 crypto.randomUUID 的小程序环境也可用）。 */
export function generateIdempotencyKey(prefix: string): string {
  const random = Math.floor(Math.random() * 0xffffffff)
    .toString(36)
    .padStart(6, '0');
  return `${prefix}-${Date.now().toString(36)}-${random}`.slice(0, 128);
}

export interface BookingFormValues {
  slotId: string;
  partySize: string;
  contactName: string;
  contactPhone: string;
  remark: string;
  quantities: Record<string, number>;
  menuItems: Array<{ id: string; name?: string; remaining_qty?: number; is_sold_out?: boolean; status?: string }>;
}

export type FieldErrors = Record<string, string>;

export function hasFieldErrors(errors: FieldErrors): boolean {
  return Object.keys(errors).length > 0;
}

/** 预约第一步表单校验（进入规则确认页前）。 */
export function validateBookingSelection(values: BookingFormValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.slotId.trim()) {
    errors.slot_id = '请选择时段';
  }
  const party = Number.parseInt(values.partySize, 10);
  if (!Number.isFinite(party) || party < 1) {
    errors.party_size = '用餐人数必须大于等于 1';
  } else if (party > 99) {
    errors.party_size = '用餐人数不能超过 99';
  }
  const contactName = values.contactName.trim();
  if (!contactName) {
    errors.contact_name = '请填写联系人';
  } else if (contactName.length > 64) {
    errors.contact_name = '联系人不能超过 64 个字符';
  }
  const contactPhone = values.contactPhone.trim();
  if (!contactPhone) {
    errors.contact_phone = '请填写联系电话';
  } else if (!/^[0-9+\-\s]{5,32}$/.test(contactPhone)) {
    errors.contact_phone = '联系电话格式不正确';
  }
  if (values.remark.trim().length > 255) {
    errors.remark = '备注不能超过 255 个字符';
  }
  const selected = Object.entries(values.quantities).filter(([, qty]) => qty > 0);
  if (selected.length === 0) {
    errors.items = '请至少选择 1 个菜品';
  }
  for (const [itemId, qty] of selected) {
    const item = values.menuItems.find((entry) => entry.id === itemId);
    if (!item) {
      errors.items = '所选菜品不属于当前场次';
      break;
    }
    if (item.status && item.status !== 'active') {
      errors.items = `菜品「${item.name ?? itemId}」已下架，请移除`;
      break;
    }
    if (item.is_sold_out) {
      errors.items = `菜品「${item.name ?? itemId}」已售罄，请移除`;
      break;
    }
    if (typeof item.remaining_qty === 'number' && qty > item.remaining_qty) {
      errors.items = `菜品「${item.name ?? itemId}」库存不足（剩余 ${item.remaining_qty} 份）`;
      break;
    }
  }
  return errors;
}

/** 根据表单生成创建预订请求体（幂等键同时放入请求体和请求头）。 */
export function buildCreateBookingBody(values: {
  sessionId: string;
  slotId: string;
  partySize: number;
  contactName: string;
  contactPhone: string;
  remark?: string;
  quantities: Record<string, number>;
  idempotencyKey: string;
}) {
  const items = Object.entries(values.quantities)
    .filter(([, qty]) => qty > 0)
    .map(([session_menu_item_id, qty]) => ({ session_menu_item_id, qty }));
  return {
    session_id: values.sessionId,
    slot_id: values.slotId,
    items,
    party_size: values.partySize,
    contact_name: values.contactName.trim(),
    contact_phone: values.contactPhone.trim(),
    ...(values.remark?.trim() ? { remark: values.remark.trim() } : {}),
    idempotency_key: values.idempotencyKey,
  };
}

/** 评价表单校验。 */
export function validateReviewForm(input: { rating: number; content: string; imagesText: string }): FieldErrors {
  const errors: FieldErrors = {};
  if (!Number.isInteger(input.rating) || input.rating < 1 || input.rating > 5) {
    errors.rating = '请选择 1-5 星评分';
  }
  if (input.content.trim().length > 2000) {
    errors.content = '评价内容不能超过 2000 字';
  }
  const images = parseImageUrls(input.imagesText);
  if (images.length > 9) {
    errors.images = '评价图片不能超过 9 张';
  }
  for (const url of images) {
    if (!/^https?:\/\//i.test(url)) {
      errors.images = '图片地址需以 http:// 或 https:// 开头';
      break;
    }
  }
  return errors;
}

/** 解析图片地址（每行一个，去空行，最多保留但这里不截断以便校验超限）。 */
export function parseImageUrls(text: string): string[] {
  return text
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

/** 共创提议表单校验。 */
export function validateIdeaForm(input: { merchantId: string; title: string; description: string }): FieldErrors {
  const errors: FieldErrors = {};
  if (!input.merchantId.trim()) {
    errors.merchant_id = '请填写商户 ID';
  }
  if (!input.title.trim()) {
    errors.title = '请填写提议标题';
  } else if (input.title.trim().length > 200) {
    errors.title = '提议标题不能超过 200 字';
  }
  if (!input.description.trim()) {
    errors.description = '请填写提议说明';
  }
  return errors;
}

/** 是否有待确认的变更通知（地点/时间）。 */
export function hasPendingChangeNotice(detail: { change_acknowledgement_required?: boolean } | null | undefined): boolean {
  return Boolean(detail?.change_acknowledgement_required);
}

/** 顾客端是否可取消订单（与 T10 状态机一致）。 */
export function canCustomerCancel(status?: string | null): boolean {
  return status === 'pending_payment' || status === 'paid' || status === 'confirmed';
}

/**
 * 顾客端是否可生成/出示核销码。
 * I74-185 确认口径：服务端支付成功后立即出码，paid（待接单）与 confirmed 均可出示；已核销不可再出码。
 */
export function canGenerateRedeemCode(status?: string | null, hasRedemption?: boolean): boolean {
  return (status === 'paid' || status === 'confirmed') && !hasRedemption;
}

/** 顾客端是否可评价（仅 redeemed）。 */
export function canReviewBooking(status?: string | null): boolean {
  return status === 'redeemed';
}

/** 规则快照一致性比较（规则确认页与订单详情展示同一组字段）。 */
export function ruleSnapshotsEqual(a: RuleSnapshotLike | null | undefined, b: RuleSnapshotLike | null | undefined): boolean {
  if (!a || !b) return false;
  return (
    a.deposit_ratio_bp === b.deposit_ratio_bp &&
    a.cancel_cutoff_hours === b.cancel_cutoff_hours &&
    a.refund_policy_text === b.refund_policy_text &&
    a.missed_policy_text === b.missed_policy_text &&
    a.rule_version === b.rule_version
  );
}
