// 后台展示格式化工具（日期/状态/JSON/角色）。

import { ROLE_LABELS } from './permissions';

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
