// 功能开关 canonical keys（与 OpenAPI FeatureKey / 服务端 featureflag.keys 一致，共 17 个）。

export const FEATURE_FLAGS: readonly { key: string; label: string }[] = [
  { key: 'trade.payment', label: '交易 · 支付' },
  { key: 'trade.booking', label: '交易 · 预订' },
  { key: 'content.publish', label: '内容 · 发布' },
  { key: 'content.creation', label: '内容 · 创建' },
  { key: 'co_creation.enabled', label: '顾客共创' },
  { key: 'channel.external', label: '外部渠道分发' },
  { key: 'city_agent.enabled', label: '城市代理' },
  { key: 'city_official_account.enabled', label: '城市官方账号' },
  { key: 'billing.saas_fee', label: '营业日 SaaS 服务费' },
  { key: 'agent_revenue.enabled', label: '代理收益账本' },
  { key: 'ai.material', label: 'AI 素材助手' },
  { key: 'ai.business', label: 'AI 经营助手' },
  { key: 'ai.city', label: 'AI 城市助手' },
  { key: 'pilot.whitelist_only', label: '试点白名单模式' },
  { key: 'review.enabled', label: '评价功能' },
  { key: 'moderation.auto_approve', label: '内容自动通过审核' },
  { key: 'booking.trial_no_payment', label: '预订免支付试点' },
];

export const FEATURE_KEYS: readonly string[] = FEATURE_FLAGS.map((item) => item.key);

const FLAG_LABELS: Record<string, string> = Object.fromEntries(
  FEATURE_FLAGS.map((item) => [item.key, item.label]),
);

export function featureFlagLabel(key: string): string {
  return FLAG_LABELS[key] ?? key;
}

export const FLAG_SCOPE_OPTIONS = [
  { value: 'global', label: '全局（global / 平台）' },
  { value: 'city', label: '城市（city）' },
  { value: 'merchant', label: '商户（merchant）' },
];

export const PILOT_SCOPE_OPTIONS = [
  { value: 'city', label: '城市（city）' },
  { value: 'merchant', label: '商户（merchant）' },
  { value: 'user', label: '用户（user）' },
];
