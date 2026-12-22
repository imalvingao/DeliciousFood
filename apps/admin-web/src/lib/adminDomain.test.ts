import { describe, expect, it } from 'vitest';
import type { AdminAiAdvice, AdminAuditLog, AdminChannelCapability } from './api';
import {
  AI_DEGRADED_NOTICE,
  CHANNEL_ACCOUNT_STATUS_LABELS,
  CHANNEL_CAPABILITY_LABELS,
  CHANNEL_CAPABILITY_STATUS_LABELS,
  CHANNEL_NAME_LABELS,
  CHANNEL_OWNER_TYPE_LABELS,
  DISTRIBUTION_STATUS_LABELS,
  LICENSE_SCOPE_LABELS,
  LICENSE_STATUS_LABELS,
  LICENSEE_TYPE_LABELS,
  RECONCILE_TYPE_LABELS,
  buildAppealLinkIndex,
  channelSupportsAutoPublish,
  cityAdviceLines,
  evidenceWindowForDisplay,
  externalChannelsDisabled,
  parseKnowledgeTags,
  readAiEvidence,
  validateKnowledgeTags,
} from './adminDomain';

function advice(overrides: Partial<AdminAiAdvice> = {}): AdminAiAdvice {
  return {
    id: 'ai-1',
    assistant_type: 'business',
    task_type: 'weekly_review',
    scope_type: 'merchant',
    scope_id: 'm-1',
    status: 'succeeded',
    title: '本周经营建议',
    summary: '建议优化晚市套餐结构',
    content_json: {},
    evidence_window: undefined,
    sample_size: undefined,
    uncertainty_note: undefined,
    provider: 'template',
    model: '',
    prompt_version: 'v1',
    confidence: 'medium',
    approval_status: 'pending',
    approved_by: '',
    approved_at: null,
    feedback: undefined,
    degraded: false,
    degraded_reason: '',
    created_at: '2026-12-20T10:00:00Z',
    updated_at: '2026-12-20T10:00:00Z',
    ...overrides,
  } as AdminAiAdvice;
}

function log(partial: Partial<AdminAuditLog>): AdminAuditLog {
  return {
    id: 'log-1',
    action: 'moderation.case.appeal',
    actor_id: 'u-1',
    actor_role: 'platform_admin',
    scope_type: 'platform',
    scope_id: '',
    target_type: 'moderation_case',
    target_id: 'case-1',
    request_id: 'req-1',
    ip: '127.0.0.1',
    before_json: null,
    after_json: null,
    created_at: '2026-12-20T10:00:00Z',
    ...partial,
  } as AdminAuditLog;
}

describe('adminDomain 业务展示辅助', () => {
  it('readAiEvidence 读取 evidence_window / sample_size / content_json 中的证据与不确定性', () => {
    const result = readAiEvidence(
      advice({
        evidence_window: { window_start: '2026-12-01T00:00:00Z', window_end: '2026-12-07T00:00:00Z', sample_size: 28 },
        sample_size: 30,
        content_json: { uncertainty_note: '样本量偏小，仅供参考' },
      }),
    );
    expect(result).toMatchObject({
      windowText: '2026-12-01T00:00:00Z ~ 2026-12-07T00:00:00Z',
      sampleSizeText: '30 条',
      uncertaintyText: '样本量偏小，仅供参考',
      degraded: false,
    });
  });

  it('readAiEvidence 兼容 content_json.evidence 嵌套结构与缺省值', () => {
    const nested = readAiEvidence(
      advice({
        content_json: {
          evidence: {
            start: '2026-11-01',
            end: '2026-11-30',
            sampleSize: 12,
            uncertainty: '样本覆盖不全',
          },
        },
      }),
    );
    expect(nested).toMatchObject({
      windowText: '2026-11-01 ~ 2026-11-30',
      sampleSizeText: '12 条',
      uncertaintyText: '样本覆盖不全',
    });

    const empty = readAiEvidence(advice());
    expect(empty).toMatchObject({
      windowText: '未提供证据窗口',
      sampleSizeText: '未提供',
      uncertaintyText: '未提供不确定性说明',
      degraded: false,
    });
  });

  it('readAiEvidence 识别降级来源：degraded / provider=degraded / degraded_reason', () => {
    expect(readAiEvidence(advice({ degraded: true })).degraded).toBe(true);
    expect(readAiEvidence(advice({ provider: 'degraded' })).degraded).toBe(true);
    const withReason = readAiEvidence(advice({ content_json: { degraded_reason: '未配置模型服务商' } }));
    expect(withReason.degraded).toBe(true);
    expect(withReason.degradedReason).toBe('未配置模型服务商');
  });

  it('readAiEvidence 降级时返回统一 notice，优先使用 content_json.notice', () => {
    expect(readAiEvidence(advice()).notice).toBeUndefined();
    expect(readAiEvidence(advice({ degraded: true })).notice).toBe(AI_DEGRADED_NOTICE);
    const custom = readAiEvidence(
      advice({ degraded: true, content_json: { notice: 'AI 模型未配置，以下为模板化结果' } }),
    );
    expect(custom.notice).toBe('AI 模型未配置，以下为模板化结果');
    expect(AI_DEGRADED_NOTICE).toBe('AI 模型未配置，以下为模板化结果');
  });

  it('parseKnowledgeTags / validateKnowledgeTags 解析并校验标签', () => {
    expect(parseKnowledgeTags(' 备货, 发布时机，备货\n运营 ')).toEqual(['备货', '发布时机', '运营']);
    expect(parseKnowledgeTags(undefined)).toEqual([]);
    expect(validateKnowledgeTags('备货,发布时机')).toBeUndefined();
    expect(validateKnowledgeTags(Array.from({ length: 21 }, (_, i) => `t${i}`).join(','))).toBe(
      '最多 20 个标签',
    );
    expect(validateKnowledgeTags('a'.repeat(33))).toBe('单个标签长度不能超过 32');
  });

  it('cityAdviceLines 将内容计划/推荐草稿/培训任务转为可读文本行', () => {
    const plan = cityAdviceLines(
      advice({
        assistant_type: 'city',
        task_type: 'city.content_plan',
        content_json: {
          days: [
            { date: '2026-12-23', theme: '夜间美食地图', channel: 'official_account', draft_hint: '输出通用内容' },
          ],
        },
      }),
    );
    expect(plan).toEqual(['2026-12-23 · 夜间美食地图（official_account）：输出通用内容']);

    const drafts = cityAdviceLines(
      advice({
        assistant_type: 'city',
        task_type: 'city.recommendation',
        content_json: { drafts: [{ title: '选题一', body: '正文', reason: '理由' }] },
      }),
    );
    expect(drafts).toEqual(['选题一：正文（理由：理由）']);

    const tasks = cityAdviceLines(
      advice({
        assistant_type: 'city',
        task_type: 'city.training_task',
        content_json: { tasks: [{ title: '培训任务', description: '任务说明' }] },
      }),
    );
    expect(tasks).toEqual(['培训任务：任务说明']);
    expect(cityAdviceLines(advice())).toEqual([]);
  });

  it('evidenceWindowForDisplay 优先返回 evidence_window，其次 content_json.evidence', () => {
    const window = { window_start: 'a', window_end: 'b' };
    expect(evidenceWindowForDisplay(advice({ evidence_window: window }))).toEqual(window);
    expect(
      evidenceWindowForDisplay(advice({ content_json: { evidence: window } })),
    ).toEqual(window);
    expect(
      evidenceWindowForDisplay(advice({ sample_size: 5 })),
    ).toEqual({ sample_size: 5 });
  });

  it('buildAppealLinkIndex 从 moderation.case.appeal 审计日志建立双向关联', () => {
    const index = buildAppealLinkIndex([
      log({
        action: 'moderation.case.appeal',
        target_id: 'original-1',
        after_json: { appeal_case_id: 'appeal-1' },
      }),
    ]);
    expect(index.appealOfByCaseId['appeal-1']).toBe('original-1');
    expect(index.appealCaseIdByOriginalId['original-1']).toBe('appeal-1');
  });

  it('buildAppealLinkIndex 从 moderation.case.create 的 appeal_of 建立关联', () => {
    const index = buildAppealLinkIndex([
      log({
        action: 'moderation.case.create',
        target_id: 'appeal-2',
        after_json: { appeal_of: 'original-2' },
      }),
    ]);
    expect(index.appealOfByCaseId['appeal-2']).toBe('original-2');
    expect(index.appealCaseIdByOriginalId['original-2']).toBe('appeal-2');
  });

  it('buildAppealLinkIndex 忽略无关事件与缺失字段/非法数据', () => {
    expect(buildAppealLinkIndex(undefined)).toEqual({
      appealOfByCaseId: {},
      appealCaseIdByOriginalId: {},
    });
    const index = buildAppealLinkIndex([
      log({ action: 'moderation.case.resolve', target_id: 'c-1', after_json: { appeal_case_id: 'x' } }),
      log({ action: 'moderation.case.appeal', target_id: '', after_json: { appeal_case_id: 'x' } }),
      log({ action: 'moderation.case.create', target_id: 'c-2', after_json: undefined }),
      log({ action: 'moderation.case.create', target_id: 'c-3', after_json: { appeal_of: '  ' } }),
    ]);
    expect(index.appealOfByCaseId).toEqual({});
    expect(index.appealCaseIdByOriginalId).toEqual({});
  });

  it('对账异常类型标签覆盖 T10 后端四个规范值', () => {
    expect(RECONCILE_TYPE_LABELS.late_callback).toBe('迟到回调');
    expect(RECONCILE_TYPE_LABELS.amount_mismatch).toBe('金额不符');
    expect(RECONCILE_TYPE_LABELS.orphan_callback).toBe('无主回调');
    expect(RECONCILE_TYPE_LABELS.refund_failed).toBe('退款失败');
  });

  it('T19 渠道 / 账号 / 授权 / 分发状态标签覆盖后端规范值', () => {
    expect(DISTRIBUTION_STATUS_LABELS.ready).toBe('待发布');
    expect(DISTRIBUTION_STATUS_LABELS.pending_review).toBe('待审核');
    expect(DISTRIBUTION_STATUS_LABELS.failed).toBe('失败');
    expect(CHANNEL_CAPABILITY_LABELS.publish).toBe('内容发布');
    expect(CHANNEL_CAPABILITY_LABELS.analytics).toBe('数据分析');
    expect(CHANNEL_CAPABILITY_STATUS_LABELS).toEqual({
      unsupported: '不支持',
      unauthorized: '未授权',
      sandbox: '沙盒可用',
      production: '正式可用',
    });
    expect(CHANNEL_ACCOUNT_STATUS_LABELS.active).toBe('生效中');
    expect(CHANNEL_ACCOUNT_STATUS_LABELS.revoked).toBe('已撤回');
    expect(CHANNEL_OWNER_TYPE_LABELS.city_agent).toBe('城市代理');
    expect(CHANNEL_NAME_LABELS.wechat).toBe('微信');
    expect(LICENSE_SCOPE_LABELS.city_pool).toBe('城市内容池');
    expect(LICENSE_SCOPE_LABELS.channel_distribution).toBe('渠道分发');
    expect(LICENSE_STATUS_LABELS.revoked).toBe('已撤回');
    expect(LICENSEE_TYPE_LABELS.merchant).toBe('商户');
  });

  it('externalChannelsDisabled 仅在外部渠道因 channel.external 开关被禁用时返回 true', () => {
    const channel = (overrides: Partial<AdminChannelCapability>): AdminChannelCapability =>
      ({
        code: 'douyin',
        provider: 'douyin',
        name: '抖音',
        capabilities: {},
        capability_details: {},
        is_external: true,
        enabled: false,
        status: 'disabled',
        note: '外部渠道受功能开关 channel.external 控制，当前未开放',
        ...overrides,
      }) as AdminChannelCapability;

    expect(externalChannelsDisabled([])).toBe(false);
    expect(externalChannelsDisabled([channel({})])).toBe(true);
    expect(
      externalChannelsDisabled([
        channel({ is_external: false, enabled: false, status: 'inactive', note: '内部渠道停用' }),
      ]),
    ).toBe(false);
    expect(
      externalChannelsDisabled([
        channel({ enabled: true, status: 'active', note: '外部渠道已开放' }),
      ]),
    ).toBe(false);
    expect(
      externalChannelsDisabled([
        channel({ enabled: false, status: 'disabled', note: '其他原因未开放' }),
      ]),
    ).toBe(false);
  });

  it('channelSupportsAutoPublish 仅 publish 能力为 sandbox / production 时返回 true', () => {
    const withPublish = (status?: string): AdminChannelCapability =>
      ({
        code: 'mock',
        provider: 'mock',
        name: '模拟渠道',
        capabilities: {},
        capability_details: status
          ? { publish: { status: status as 'unsupported' | 'unauthorized' | 'sandbox' | 'production' } }
          : {},
        is_external: false,
        enabled: true,
        status: 'active',
      }) as AdminChannelCapability;

    expect(channelSupportsAutoPublish(undefined)).toBe(false);
    expect(channelSupportsAutoPublish(withPublish())).toBe(false);
    expect(channelSupportsAutoPublish(withPublish('unsupported'))).toBe(false);
    expect(channelSupportsAutoPublish(withPublish('unauthorized'))).toBe(false);
    expect(channelSupportsAutoPublish(withPublish('sandbox'))).toBe(true);
    expect(channelSupportsAutoPublish(withPublish('production'))).toBe(true);
  });
});
