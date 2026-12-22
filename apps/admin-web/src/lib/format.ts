// 后台展示格式化工具（日期/状态/JSON/角色）。

import { ROLE_LABELS } from './permissions';
import { formatFenAsYuan } from './product';

export function formatDateTime(value?: string | null): string {
  if (!value) return '-';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return String(value);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

export function formatJson(value: unknown): string {
  if (value === undefined || value === null) return '-';
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

export function roleLabel(role?: string | null): string {
  if (!role) return '-';
  return ROLE_LABELS[role] ?? role;
}

export const MERCHANT_STATUS_LABELS: Record<string, string> = {
  onboarding: '入驻中',
  active: '营业中',
  suspended: '已暂停',
  closed: '已关闭',
};

export const MERCHANT_STATUS_COLORS: Record<string, string> = {
  onboarding: 'blue',
  active: 'green',
  suspended: 'orange',
  closed: 'default',
};

export const AGENT_STATUS_LABELS: Record<string, string> = {
  active: '生效中',
  suspended: '已暂停',
  terminated: '已终止',
};

export const AGENT_STATUS_COLORS: Record<string, string> = {
  active: 'green',
  suspended: 'orange',
  terminated: 'default',
};

export const FLAG_ACTION_LABELS: Record<string, string> = {
  update: '更新',
  rollback: '回滚',
  kill: '紧急关闭',
};

export const FLAG_ACTION_COLORS: Record<string, string> = {
  update: 'blue',
  rollback: 'purple',
  kill: 'red',
};

export const FLAG_SCOPE_LABELS: Record<string, string> = {
  global: '全局（平台）',
  platform: '全局（平台）',
  city: '城市',
  merchant: '商户',
};

export function flagScopeText(scopeType?: string | null, scopeId?: string | null): string {
  const label = FLAG_SCOPE_LABELS[scopeType ?? ''] ?? scopeType ?? '-';
  if (!scopeId) return label;
  return `${label} · ${scopeId}`;
}

export function formatDateTimeLocalInputToIso(value?: string | null): string | undefined {
  if (!value) return undefined;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return undefined;
  return date.toISOString();
}

// ---- 金额（分 → 元展示与表单换算） ----

/** 分 → “6.60 元”；空值显示 '-'。所有金额只读展示统一使用本函数。 */
export function formatFenYuan(fen?: number | null): string {
  if (fen === undefined || fen === null || !Number.isFinite(fen)) return '-';
  return `${formatFenAsYuan(fen)} 元`;
}

/** 元（可为负数）→ 分（四舍五入到整数分）；非法值返回 undefined。 */
export function yuanToFen(yuan: number | string | null | undefined): number | undefined {
  if (yuan === null || yuan === undefined || yuan === '') return undefined;
  const value = typeof yuan === 'number' ? yuan : Number(yuan);
  if (!Number.isFinite(value)) return undefined;
  return Math.round(value * 100);
}

// ---- 城市运营/代理业务（T14） ----

export const LEAD_STAGE_LABELS: Record<string, string> = {
  lead: '新线索',
  contacted: '已联系',
  visited: '已拜访',
  onboarding: '入驻中',
  contract_signed: '已签约',
  active: '已激活',
  lost: '已流失',
};

export const LEAD_STAGE_COLORS: Record<string, string> = {
  lead: 'default',
  contacted: 'blue',
  visited: 'cyan',
  onboarding: 'orange',
  contract_signed: 'purple',
  active: 'green',
  lost: 'red',
};

/** 线索阶段顺序（看板列顺序）。 */
export const LEAD_STAGE_ORDER: readonly string[] = [
  'lead',
  'contacted',
  'visited',
  'onboarding',
  'contract_signed',
  'active',
  'lost',
];

/** 线索允许推进到的下一阶段（与后端 CanTransitionLeadStage 一致）。 */
export const LEAD_STAGE_NEXT: Record<string, readonly string[]> = {
  lead: ['contacted', 'lost'],
  contacted: ['visited', 'lost'],
  visited: ['onboarding', 'lost'],
  onboarding: ['contract_signed', 'lost'],
  contract_signed: ['active', 'lost'],
  active: [],
  lost: [],
};

/** 允许发起入驻转化的线索阶段（与后端 CanConvertLeadStage 一致）。 */
export const LEAD_CONVERTIBLE_STAGES: readonly string[] = ['onboarding', 'contract_signed', 'active'];

export const TEMPLATE_CATEGORY_LABELS: Record<string, string> = {
  menu_publish: '菜单发布',
  prep: '备菜',
  pricing: '定价',
  deposit: '订金规则',
  co_creation: '顾客共创',
  retention: '复购留存',
};

export const TEMPLATE_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  pending_review: '待审核',
  published: '已发布',
  archived: '已归档',
};

export const TEMPLATE_STATUS_COLORS: Record<string, string> = {
  draft: 'default',
  pending_review: 'orange',
  published: 'green',
  archived: 'default',
};

export const TEMPLATE_SCOPE_LABELS: Record<string, string> = {
  platform: '平台通用',
  city: '城市',
  merchant: '商户',
};

export const TRAINING_STATUS_LABELS: Record<string, string> = {
  pending: '待开始',
  in_progress: '进行中',
  completed: '已完成',
  overdue: '已逾期',
  cancelled: '已取消',
};

export const TRAINING_STATUS_COLORS: Record<string, string> = {
  pending: 'default',
  in_progress: 'blue',
  completed: 'green',
  overdue: 'red',
  cancelled: 'default',
};

export const INSPECTION_RESULT_LABELS: Record<string, string> = {
  pass: '通过',
  rectify: '待整改',
  fail: '不通过',
};

export const INSPECTION_RESULT_COLORS: Record<string, string> = {
  pass: 'green',
  rectify: 'orange',
  fail: 'red',
};

export const INSPECTION_STATUS_LABELS: Record<string, string> = {
  submitted: '已提交',
  rectifying: '整改中',
  closed: '已关闭',
};

export const INSPECTION_STATUS_COLORS: Record<string, string> = {
  submitted: 'blue',
  rectifying: 'orange',
  closed: 'default',
};

export const TICKET_TYPE_LABELS: Record<string, string> = {
  complaint: '投诉',
  support: '支持',
  exception_order: '异常订单',
  inspection_followup: '巡检跟进',
};

export const TICKET_PRIORITY_LABELS: Record<string, string> = {
  low: '低',
  normal: '普通',
  high: '高',
  urgent: '紧急',
};

export const TICKET_PRIORITY_COLORS: Record<string, string> = {
  low: 'default',
  normal: 'blue',
  high: 'orange',
  urgent: 'red',
};

export const TICKET_STATUS_LABELS: Record<string, string> = {
  open: '待受理',
  assigned: '已指派',
  in_progress: '处理中',
  resolved: '已解决',
  closed: '已关闭',
};

export const TICKET_STATUS_COLORS: Record<string, string> = {
  open: 'orange',
  assigned: 'blue',
  in_progress: 'processing',
  resolved: 'cyan',
  closed: 'default',
};

/** 工单允许流转到的下一状态（与后端 CanTransitionServiceTicket 一致）。 */
export const TICKET_STATUS_NEXT: Record<string, readonly string[]> = {
  open: ['assigned', 'in_progress', 'closed'],
  assigned: ['in_progress', 'closed'],
  in_progress: ['resolved', 'closed'],
  resolved: ['closed'],
  closed: [],
};

// ---- 计费与账本（T15） ----

export const FEE_TYPE_LABELS: Record<string, string> = {
  saas_day_fee: 'SaaS 营业日服务费',
};

export const BILL_STATUS_LABELS: Record<string, string> = {
  pending: '待确认',
  confirmed: '已确认',
  paid: '已支付',
  waived: '已豁免',
  disputed: '争议中',
};

export const BILL_STATUS_COLORS: Record<string, string> = {
  pending: 'orange',
  confirmed: 'blue',
  paid: 'green',
  waived: 'default',
  disputed: 'red',
};

export const TARIFF_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  active: '生效中',
  retired: '已退役',
};

export const TARIFF_STATUS_COLORS: Record<string, string> = {
  draft: 'default',
  active: 'green',
  retired: 'default',
};

export const LEDGER_SOURCE_TYPE_LABELS: Record<string, string> = {
  saas_fee_share: 'SaaS 日费分成',
  manual_adjustment: '人工调整',
  settlement: '结算申请',
};

export const LEDGER_STATUS_LABELS: Record<string, string> = {
  pending: '待确认',
  confirmed: '已确认',
  settled: '已结算',
  void: '已作废',
};

export const LEDGER_STATUS_COLORS: Record<string, string> = {
  pending: 'orange',
  confirmed: 'blue',
  settled: 'green',
  void: 'default',
};

/** 培训任务允许流转到的下一状态（与后端 CanTransitionTrainingTask 一致）。 */
export const TRAINING_STATUS_NEXT: Record<string, readonly string[]> = {
  pending: ['in_progress', 'completed', 'cancelled'],
  in_progress: ['completed', 'cancelled'],
  overdue: ['completed', 'cancelled'],
  completed: [],
  cancelled: [],
};
