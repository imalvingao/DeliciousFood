// T17 管理后台业务展示元数据：审核/举报申诉/对账/AI/分发状态与证据窗口解析。
// 状态值与 OpenAPI 枚举、T10/T11 后端实现以及 T18/T20 预留契约保持一致。

import type { AdminAiAdvice, AdminAuditLog, AdminChannelCapability } from './api';

function asRecord(value: unknown): Record<string, unknown> | undefined {
  if (typeof value === 'object' && value !== null && !Array.isArray(value)) {
    return value as Record<string, unknown>;
  }
  return undefined;
}

function pickString(...values: unknown[]): string | undefined {
  for (const value of values) {
    if (typeof value === 'string' && value.trim().length > 0) return value.trim();
  }
  return undefined;
}

function pickNumber(...values: unknown[]): number | undefined {
  for (const value of values) {
    if (typeof value === 'number' && Number.isFinite(value)) return value;
  }
  return undefined;
}

export const MODERATION_STATUS_LABELS: Record<string, string> = {
  open: '待处理',
  appealed: '申诉中',
  resolved: '已处理',
  closed: '已关闭',
};

export const MODERATION_STATUS_COLORS: Record<string, string> = {
  open: 'orange',
  appealed: 'purple',
  resolved: 'green',
  closed: 'default',
};

export const MODERATION_TARGET_LABELS: Record<string, string> = {
  content: '内容',
  content_post: '内容',
  review: '评价',
  comment: '评论',
  idea: '共创提议',
  media: '媒体',
  distribution_task: '分发任务',
  user: '用户',
  user_report: '用户举报',
  merchant: '商户',
};

export const MODERATION_RESOLUTION_LABELS: Record<string, string> = {
  uphold: '维持原处置',
  reject: '驳回举报',
  hide: '隐藏/下架',
  restore: '恢复展示',
  approve: '通过',
  reject_content: '驳回内容',
};

export const MODERATION_RESOLVE_OPTIONS = [
  { value: 'uphold', label: '维持原处置（隐藏/下架目标）' },
  { value: 'reject', label: '驳回举报（恢复目标展示）' },
  { value: 'hide', label: '下架/隐藏' },
  { value: 'restore', label: '恢复展示' },
] as const;

export const APPEAL_DECISION_OPTIONS = [
  { value: 'restore', label: '申诉成立（恢复目标）' },
  { value: 'uphold', label: '维持原处置' },
  { value: 'reject', label: '驳回申诉（维持原处置）' },
  { value: 'hide', label: '下架/隐藏' },
  { value: 'reject_content', label: '驳回内容' },
] as const;

export const CONTENT_REVIEW_STATUS_LABELS: Record<string, string> = {
  pending: '待审核',
  approved: '已通过',
  rejected: '已驳回',
};

export const CONTENT_REVIEW_STATUS_COLORS: Record<string, string> = {
  pending: 'orange',
  approved: 'green',
  rejected: 'red',
};

export const CONTENT_TYPE_LABELS: Record<string, string> = {
  note: '图文',
  video: '视频',
  dish_story: '菜品故事',
  event: '活动',
  announcement: '公告',
};

export const RECONCILE_TYPE_LABELS: Record<string, string> = {
  late_callback: '迟到回调',
  amount_mismatch: '金额不符',
  orphan_callback: '无主回调',
  refund_failed: '退款失败',
  payment_mismatch: '支付不符',
  refund_mismatch: '退款不符',
  duplicate_callback: '重复回调',
  other: '其他',
};

export const RECONCILE_TYPE_COLORS: Record<string, string> = {
  late_callback: 'purple',
  amount_mismatch: 'orange',
  orphan_callback: 'magenta',
  refund_failed: 'red',
  payment_mismatch: 'orange',
  refund_mismatch: 'red',
  duplicate_callback: 'blue',
  other: 'default',
};

export const RECONCILE_STATUS_LABELS: Record<string, string> = {
  open: '待处理',
  resolved: '已处理',
  ignored: '已忽略',
};

export const RECONCILE_STATUS_COLORS: Record<string, string> = {
  open: 'orange',
  resolved: 'green',
  ignored: 'default',
};

export const DISTRIBUTION_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  pending_review: '待审核',
  approved: '已通过',
  ready: '待发布',
  rejected: '已驳回',
  published: '已发布',
  withdrawn: '已撤回',
  failed: '失败',
};

export const DISTRIBUTION_STATUS_COLORS: Record<string, string> = {
  draft: 'default',
  pending_review: 'orange',
  approved: 'blue',
  ready: 'cyan',
  rejected: 'red',
  published: 'green',
  withdrawn: 'default',
  failed: 'red',
};

export const CHANNEL_CAPABILITY_KEYS = [
  'login',
  'share',
  'payment',
  'refund',
  'publish',
  'analytics',
] as const;

export const CHANNEL_CAPABILITY_LABELS: Record<string, string> = {
  login: '登录',
  share: '分享',
  payment: '支付',
  refund: '退款',
  publish: '内容发布',
  analytics: '数据分析',
};

export const CHANNEL_CAPABILITY_STATUS_LABELS: Record<string, string> = {
  unsupported: '不支持',
  unauthorized: '未授权',
  sandbox: '沙盒可用',
  production: '正式可用',
};

export const CHANNEL_CAPABILITY_STATUS_COLORS: Record<string, string> = {
  unsupported: 'default',
  unauthorized: 'orange',
  sandbox: 'blue',
  production: 'green',
};

export const CHANNEL_ACCOUNT_STATUS_LABELS: Record<string, string> = {
  pending_auth: '待授权',
  active: '生效中',
  revoked: '已撤回',
  expired: '已过期',
};

export const CHANNEL_ACCOUNT_STATUS_COLORS: Record<string, string> = {
  pending_auth: 'orange',
  active: 'green',
  revoked: 'default',
  expired: 'red',
};

export const CHANNEL_ACCOUNT_AUTH_LABELS: Record<string, string> = {
  authorized: '已授权',
  revoked: '已撤回',
  unauthorized: '未授权',
  pending: '待授权',
  expired: '已过期',
};

export const CHANNEL_OWNER_TYPE_LABELS: Record<string, string> = {
  platform: '平台',
  merchant: '商户',
  city_operator: '城市运营',
  city_agent: '城市代理',
};

export const CHANNEL_NAME_LABELS: Record<string, string> = {
  mock: '模拟渠道',
  wechat: '微信',
  douyin: '抖音',
  kuaishou: '快手',
  meituan: '美团',
};

export const LICENSE_SCOPE_LABELS: Record<string, string> = {
  city_pool: '城市内容池',
  channel_distribution: '渠道分发',
  internal: '内部使用',
};

export const LICENSE_STATUS_LABELS: Record<string, string> = {
  active: '生效中',
  revoked: '已撤回',
  expired: '已过期',
};

export const LICENSE_STATUS_COLORS: Record<string, string> = {
  active: 'green',
  revoked: 'default',
  expired: 'red',
};

export const LICENSEE_TYPE_LABELS: Record<string, string> = {
  city_agent: '城市代理',
  city_operator: '城市运营',
  merchant: '商户',
};

/** 判断外部渠道路由是否处于关闭状态（后端在 note 中明示 channel.external）。 */
export function externalChannelsDisabled(channels: readonly AdminChannelCapability[]): boolean {
  return channels.some(
    (channel) =>
      channel.is_external === true &&
      (channel.enabled === false || channel.status === 'disabled') &&
      (channel.note ?? '').includes('channel.external'),
  );
}

/** 渠道是否支持自动发布（能力详情 publish 为 sandbox/production），否则需要人工发布回填。 */
export function channelSupportsAutoPublish(channel: AdminChannelCapability | undefined): boolean {
  if (!channel) return false;
  const status = channel.capability_details?.publish?.status;
  return status === 'sandbox' || status === 'production';
}

export const AI_ASSISTANT_LABELS: Record<string, string> = {
  material: '素材助手',
  business: '经营助手',
  city: '城市助手',
  knowledge: '知识助手',
};

/** 降级输出统一提示文案（与 T20 服务端 output.notice 一致）。 */
export const AI_DEGRADED_NOTICE = 'AI 模型未配置，以下为模板化结果';

export const AI_RUN_STATUS_LABELS: Record<string, string> = {
  queued: '排队中',
  running: '生成中',
  succeeded: '已生成',
  failed: '失败',
};

export const AI_RUN_STATUS_COLORS: Record<string, string> = {
  queued: 'default',
  running: 'blue',
  succeeded: 'green',
  failed: 'red',
};

export const AI_APPROVAL_LABELS: Record<string, string> = {
  pending: '待审批',
  approved: '已通过',
  rejected: '已驳回',
};

export const AI_APPROVAL_COLORS: Record<string, string> = {
  pending: 'orange',
  approved: 'green',
  rejected: 'red',
};

export const AI_CONFIDENCE_LABELS: Record<string, string> = {
  low: '低',
  medium: '中',
  high: '高',
};

export const AI_STATUS_LABELS: Record<string, string> = {
  ok: '正常运行',
  degraded: '已降级',
  disabled: '未启用',
};

export const AI_STATUS_COLORS: Record<string, string> = {
  ok: 'green',
  degraded: 'orange',
  disabled: 'default',
};

export interface EvidenceSummary {
  /** 证据起止窗口展示文本 */
  windowText: string;
  /** 样本量展示文本 */
  sampleSizeText: string;
  /** 不确定性说明 */
  uncertaintyText: string;
  /** 是否降级输出 */
  degraded: boolean;
  /** 降级原因 */
  degradedReason?: string;
  /** 降级提示文案（降级时固定为“AI 模型未配置，以下为模板化结果”） */
  notice?: string;
}

export const KNOWLEDGE_STATUS_LABELS: Record<string, string> = {
  draft: '草稿',
  in_review: '待审核',
  pending_review: '待审核',
  published: '已发布',
  archived: '已归档',
};

export const KNOWLEDGE_STATUS_COLORS: Record<string, string> = {
  draft: 'default',
  in_review: 'orange',
  pending_review: 'orange',
  published: 'green',
  archived: 'default',
};

/** 解析知识条目标签输入（支持中英文逗号/换行分隔，去空白并去重）。 */
export function parseKnowledgeTags(raw: string | undefined | null): string[] {
  if (!raw) return [];
  const seen = new Set<string>();
  const tags: string[] = [];
  for (const piece of raw.split(/[,，\n]/)) {
    const value = piece.trim();
    if (!value || seen.has(value)) continue;
    seen.add(value);
    tags.push(value);
  }
  return tags;
}

/** 校验知识条目标签（与后端限制一致：最多 20 个，单个不超过 32 字符）。 */
export function validateKnowledgeTags(raw: string | undefined | null): string | undefined {
  const tags = parseKnowledgeTags(raw);
  if (tags.length > 20) return '最多 20 个标签';
  if (tags.some((tag) => Array.from(tag).length > 32)) return '单个标签长度不能超过 32';
  return undefined;
}

/** 将城市助手结构化输出转为可读文本行（界面展示辅助）。 */
export function cityAdviceLines(advice: AdminAiAdvice): string[] {
  const content = asRecord(advice.content_json) ?? {};
  const lines: string[] = [];
  if (advice.task_type === 'city.content_plan' && Array.isArray(content.days)) {
    for (const item of content.days) {
      const day = asRecord(item);
      if (!day) continue;
      const date = pickString(day.date) ?? '—';
      const theme = pickString(day.theme) ?? '—';
      const channel = pickString(day.channel);
      const hint = pickString(day.draft_hint);
      lines.push(`${date} · ${theme}${channel ? `（${channel}）` : ''}${hint ? `：${hint}` : ''}`);
    }
    return lines;
  }
  if (advice.task_type === 'city.recommendation' && Array.isArray(content.drafts)) {
    for (const item of content.drafts) {
      const draft = asRecord(item);
      if (!draft) continue;
      const title = pickString(draft.title) ?? '—';
      const body = pickString(draft.body);
      const reason = pickString(draft.reason);
      lines.push(`${title}${body ? `：${body}` : ''}${reason ? `（理由：${reason}）` : ''}`);
    }
    return lines;
  }
  if (advice.task_type === 'city.training_task' && Array.isArray(content.tasks)) {
    for (const item of content.tasks) {
      const task = asRecord(item);
      if (!task) continue;
      const title = pickString(task.title) ?? '—';
      const description = pickString(task.description);
      lines.push(`${title}${description ? `：${description}` : ''}`);
    }
    return lines;
  }
  return lines;
}

/** 解析 AI 建议的降级标记、证据窗口、样本量与不确定性说明（兼容多种输出结构）。 */
export function readAiEvidence(advice: AdminAiAdvice): EvidenceSummary {
  const content = asRecord(advice.content_json) ?? {};
  const evidence = asRecord(advice.evidence_window) ?? asRecord(content.evidence) ?? {};

  const start = pickString(
    evidence.window_start,
    evidence.start,
    evidence.from,
    content.window_start,
  );
  const end = pickString(
    evidence.window_end,
    evidence.end,
    evidence.to,
    content.window_end,
  );
  const windowText = start || end ? `${start ?? '—'} ~ ${end ?? '—'}` : '未提供证据窗口';

  const sample = pickNumber(
    advice.sample_size,
    evidence.sample_size,
    evidence.sampleSize,
    content.sample_size,
  );
  const sampleSizeText = sample === undefined ? '未提供' : `${sample} 条`;

  const uncertaintyText =
    pickString(
      content.uncertainty_note,
      content.uncertainty,
      advice.uncertainty_note,
      evidence.uncertainty_note,
      evidence.uncertainty,
    ) ?? '未提供不确定性说明';

  const degradedReason =
    pickString(
      advice.degraded_reason,
      content.degraded_reason,
      content.degrade_reason,
      content.fallback_reason,
    ) ?? undefined;
  const degraded =
    advice.degraded === true ||
    content.degraded === true ||
    advice.provider === 'degraded' ||
    Boolean(degradedReason);
  const notice =
    pickString(content.notice, advice.notice) ?? (degraded ? AI_DEGRADED_NOTICE : undefined);

  return {
    windowText,
    sampleSizeText,
    uncertaintyText,
    degraded,
    degradedReason,
    notice,
  };
}

/** 格式化证据窗口结构化对象（详情展示）。 */
export function evidenceWindowForDisplay(advice: AdminAiAdvice): unknown {
  const content = asRecord(advice.content_json) ?? {};
  return advice.evidence_window ?? content.evidence ?? { sample_size: advice.sample_size ?? null };
}

export interface AppealLinkIndex {
  /** 申诉单 ID → 原工单 ID（appeal_of） */
  appealOfByCaseId: Record<string, string>;
  /** 原工单 ID → 申诉单 ID */
  appealCaseIdByOriginalId: Record<string, string>;
}

/**
 * 由审计日志构造申诉关联索引（兼容服务端 ModerationCase DTO 暂未返回 appeal_of 的情况）。
 * 仅采用 moderation.case.appeal / moderation.case.create 事件中的显式关联字段，不猜测。
 */
export function buildAppealLinkIndex(logs: readonly AdminAuditLog[] | undefined | null): AppealLinkIndex {
  const index: AppealLinkIndex = { appealOfByCaseId: {}, appealCaseIdByOriginalId: {} };
  if (!Array.isArray(logs)) return index;
  for (const log of logs) {
    const after = asRecord(log.after_json);
    if (!after) continue;
    if (log.action === 'moderation.case.appeal') {
      const appealCaseId = pickString(after.appeal_case_id);
      if (appealCaseId && log.target_id) {
        index.appealOfByCaseId[appealCaseId] = log.target_id;
        index.appealCaseIdByOriginalId[log.target_id] = appealCaseId;
      }
    } else if (log.action === 'moderation.case.create') {
      const originalId = pickString(after.appeal_of);
      if (originalId && log.target_id) {
        index.appealOfByCaseId[log.target_id] = originalId;
        index.appealCaseIdByOriginalId[originalId] = log.target_id;
      }
    }
  }
  return index;
}
