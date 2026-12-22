/**
 * 商户工作台 AI 助手（T21；依据架构 §8.2 路由与 docs/api.md AI 建议契约）。
 *
 * 纯数据与纯函数，不依赖 Taro 运行时，可在 node:test 中直接校验：
 * - 素材助手 / 经营助手任务清单与约束字段映射；
 * - 证据窗口、样本量、不确定性说明与降级提示解析；
 * - 生成结果可编辑文本格式化（可复制、不自动发布）。
 */

export type AiAssistantKey = 'material' | 'business';

export type AiTaskConstraintKey = 'tone' | 'topic';

export interface AiTaskOption {
  /** 与 POST /v1/ai/advice 的 task_type 一致 */
  value: string;
  /** 中文任务名 */
  label: string;
  /** 可选输入框标题 */
  inputLabel: string;
  inputPlaceholder: string;
  /** 可选输入写入 constraints 的键；为空表示该任务不发送输入约束 */
  constraintKey?: AiTaskConstraintKey;
}

export const MATERIAL_TASK_OPTIONS: readonly AiTaskOption[] = [
  {
    value: 'material.copywriting',
    label: '群文案',
    inputLabel: '文案风格（可选）',
    inputPlaceholder: '如：热情、接地气',
    constraintKey: 'tone',
  },
  {
    value: 'material.poster_copy',
    label: '海报文案',
    inputLabel: '主题 / 卖点（可选）',
    inputPlaceholder: '如：周末夜宵套餐',
    constraintKey: 'topic',
  },
  {
    value: 'material.short_video_script',
    label: '短视频脚本',
    inputLabel: '主题 / 素材说明（可选）',
    inputPlaceholder: '如：招牌烤串制作过程',
    constraintKey: 'topic',
  },
  {
    value: 'material.live_outline',
    label: '直播提纲',
    inputLabel: '主题 / 素材说明（可选）',
    inputPlaceholder: '如：周五夜宵档口直播',
    constraintKey: 'topic',
  },
];

export const BUSINESS_TASK_OPTIONS: readonly AiTaskOption[] = [
  {
    value: 'business.prep_forecast',
    label: '备菜预测',
    inputLabel: '补充说明（可选）',
    inputPlaceholder: '如：周末客流预计增加',
    constraintKey: 'topic',
  },
  {
    value: 'business.publish_timing',
    label: '发布时机',
    inputLabel: '补充说明（可选）',
    inputPlaceholder: '如：希望覆盖晚市前预热',
    constraintKey: 'topic',
  },
  {
    value: 'business.trial_suggestion',
    label: '试做建议',
    inputLabel: '试做方向（可选）',
    inputPlaceholder: '如：小份尝鲜组合',
    constraintKey: 'topic',
  },
];

export const AI_TASK_OPTIONS: Record<AiAssistantKey, readonly AiTaskOption[]> = {
  material: MATERIAL_TASK_OPTIONS,
  business: BUSINESS_TASK_OPTIONS,
};

/** 降级模式固定提示（AC-04/AC-05：降级时显式展示）。 */
export const AI_DEGRADED_NOTICE = 'AI 模型未配置，以下为模板化结果';

/** 生成结果仅供编辑复制，不自动发布。 */
export const AI_NO_AUTO_PUBLISH_NOTE = '生成结果可编辑、可复制，不会自动发布到任何渠道，请核对后自行发布。';

export interface AiStatusLike {
  status?: string;
  degraded?: boolean;
  assistants?: {
    material?: boolean;
    business?: boolean;
    city?: boolean;
  } | null;
}

/** 助手入口/页面是否可用：仅当状态接口明确返回对应助手开关为 true。 */
export function isAssistantEnabled(status: AiStatusLike | null | undefined, assistant: AiAssistantKey): boolean {
  if (!status || !status.assistants) {
    return false;
  }
  return status.assistants[assistant] === true;
}

/** 状态接口是否表明处于降级模式（未配置提供方等）。 */
export function isStatusDegraded(status: AiStatusLike | null | undefined): boolean {
  if (!status) {
    return false;
  }
  return status.degraded === true || status.status === 'degraded';
}

export function findTaskOption(assistant: AiAssistantKey, taskType: string): AiTaskOption | undefined {
  return AI_TASK_OPTIONS[assistant].find((item) => item.value === taskType);
}

export function taskLabel(assistant: AiAssistantKey, taskType: string): string {
  return findTaskOption(assistant, taskType)?.label ?? taskType;
}

/** 按任务把可选输入映射为 constraints；空白输入不发送 constraints。 */
export function buildAdviceConstraints(
  option: Pick<AiTaskOption, 'constraintKey'>,
  input: string,
): Record<string, unknown> | undefined {
  const trimmed = input.trim();
  if (!option.constraintKey || !trimmed) {
    return undefined;
  }
  return { [option.constraintKey]: trimmed };
}

type RecordLike = Record<string, unknown>;

function asRecord(value: unknown): RecordLike | undefined {
  if (typeof value === 'object' && value !== null && !Array.isArray(value)) {
    return value as RecordLike;
  }
  return undefined;
}

function pickString(...values: unknown[]): string | undefined {
  for (const value of values) {
    if (typeof value === 'string' && value.trim().length > 0) {
      return value.trim();
    }
  }
  return undefined;
}

function pickNumber(...values: unknown[]): number | undefined {
  for (const value of values) {
    if (typeof value === 'number' && Number.isFinite(value)) {
      return value;
    }
  }
  return undefined;
}

/** 建议 DTO 的最小结构（与 api-client AiAdvice 兼容）。 */
export interface AiAdviceLike {
  id?: string;
  assistant_type?: string;
  task_type?: string;
  status?: string;
  title?: string;
  summary?: string;
  content_json?: RecordLike;
  evidence_window?: RecordLike;
  sample_size?: number;
  uncertainty_note?: string;
  degraded?: boolean;
  degraded_reason?: string;
  notice?: string;
  confidence?: string;
  provider?: string;
  created_at?: string;
  updated_at?: string;
  feedback?: RecordLike;
}

export interface AdviceEvidenceSummary {
  windowText: string;
  sampleSizeText: string;
  uncertaintyText: string;
  degraded: boolean;
  degradedReason?: string;
  notice?: string;
}

/** 解析证据窗口、样本量、不确定性说明与降级提示（兼容多种输出结构）。 */
export function readAdviceEvidence(advice: AiAdviceLike): AdviceEvidenceSummary {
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

function textOf(value: unknown): string {
  if (typeof value === 'string') return value;
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  return '';
}

function joinLines(lines: string[]): string {
  return lines.filter((line) => line.length > 0).join('\n');
}

/**
 * 将 AI 建议输出格式化为可编辑文本（按任务类型还原为易读的多行文案/清单）。
 * 未知结构回退为 JSON，保证结果始终可编辑、可复制。
 */
export function formatAdviceText(advice: AiAdviceLike): string {
  const content = asRecord(advice.content_json) ?? {};
  const taskType = advice.task_type ?? textOf(content.task_type);

  switch (taskType) {
    case 'material.copywriting': {
      const lines: string[] = [];
      const text = textOf(content.text);
      if (text) {
        lines.push(text);
      }
      const variants = Array.isArray(content.variants)
        ? content.variants.map(textOf).filter(Boolean)
        : [];
      if (variants.length > 0) {
        lines.push('', '备选文案：');
        variants.forEach((variant, index) => lines.push(`${index + 1}. ${variant}`));
      }
      return joinLines(lines) || JSON.stringify(content, null, 2);
    }
    case 'material.poster_copy': {
      const lines: string[] = [];
      if (textOf(content.headline)) lines.push(`标题：${textOf(content.headline)}`);
      if (textOf(content.subhead)) lines.push(`副标题：${textOf(content.subhead)}`);
      const bullets = Array.isArray(content.bullets)
        ? content.bullets.map(textOf).filter(Boolean)
        : [];
      if (bullets.length > 0) {
        lines.push('要点：');
        bullets.forEach((bullet) => lines.push(`- ${bullet}`));
      }
      if (textOf(content.cta)) lines.push(`行动号召：${textOf(content.cta)}`);
      return joinLines(lines) || JSON.stringify(content, null, 2);
    }
    case 'material.short_video_script': {
      const lines: string[] = [];
      if (textOf(content.title)) lines.push(`标题：${textOf(content.title)}`);
      const scenes = Array.isArray(content.scenes) ? content.scenes : [];
      if (scenes.length > 0) {
        lines.push('分镜脚本：');
        for (const raw of scenes) {
          const scene = asRecord(raw);
          if (!scene) continue;
          const seq = textOf(scene.seq) || '?';
          const duration = textOf(scene.duration_s);
          const visual = textOf(scene.visual);
          const narration = textOf(scene.narration);
          const parts = [`${seq}.`];
          if (duration) parts.push(`约 ${duration} 秒`);
          if (visual) parts.push(`画面：${visual}`);
          if (narration) parts.push(`口播：${narration}`);
          lines.push(parts.join('｜'));
        }
      }
      return joinLines(lines) || JSON.stringify(content, null, 2);
    }
    case 'material.live_outline': {
      const lines: string[] = [];
      if (textOf(content.title)) lines.push(`直播提纲：${textOf(content.title)}`);
      const sections = Array.isArray(content.sections) ? content.sections : [];
      if (sections.length > 0) {
        lines.push('环节安排：');
        sections.forEach((raw, index) => {
          const section = asRecord(raw);
          if (!section) return;
          const heading = textOf(section.heading);
          const duration = textOf(section.duration_min);
          lines.push(`${index + 1}. ${heading}${duration ? `（${duration} 分钟）` : ''}`);
          const points = Array.isArray(section.points)
            ? section.points.map(textOf).filter(Boolean)
            : [];
          points.forEach((point) => lines.push(`   - ${point}`));
        });
      }
      return joinLines(lines) || JSON.stringify(content, null, 2);
    }
    case 'business.prep_forecast': {
      const lines: string[] = [];
      const items = Array.isArray(content.items) ? content.items : [];
      if (items.length > 0) {
        lines.push('备菜建议：');
        for (const raw of items) {
          const item = asRecord(raw);
          if (!item) continue;
          const name = textOf(item.name) || textOf(item.dish_id) || '未命名菜品';
          const suggested = textOf(item.suggested_qty);
          const low = textOf(item.range_low);
          const high = textOf(item.range_high);
          const confidence = textOf(item.confidence);
          const range = low || high ? `（区间 ${low || '—'}-${high || '—'}）` : '';
          lines.push(`- ${name}：建议 ${suggested || '—'} 份${range}${confidence ? `，置信度 ${confidence}` : ''}`);
          const rationale = textOf(item.rationale);
          if (rationale) lines.push(`  依据：${rationale}`);
        }
      } else {
        lines.push('当前暂无可预测的菜品数据。');
      }
      const assumptions = Array.isArray(content.assumptions)
        ? content.assumptions.map(textOf).filter(Boolean)
        : [];
      if (assumptions.length > 0) {
        lines.push('', '假设与说明：');
        assumptions.forEach((assumption) => lines.push(`- ${assumption}`));
      }
      return joinLines(lines);
    }
    case 'business.publish_timing': {
      const lines: string[] = [];
      const times = Array.isArray(content.suggested_times) ? content.suggested_times : [];
      if (times.length > 0) {
        lines.push('建议发布时机：');
        for (const raw of times) {
          const item = asRecord(raw);
          if (!item) continue;
          const time = textOf(item.time) || '—';
          const rationale = textOf(item.rationale);
          const confidence = textOf(item.confidence);
          lines.push(`- ${time}：${rationale || '—'}${confidence ? `（置信度 ${confidence}）` : ''}`);
        }
      } else {
        lines.push('暂无建议发布时机。');
      }
      return joinLines(lines);
    }
    case 'business.trial_suggestion': {
      const lines: string[] = [];
      const ideas = Array.isArray(content.ideas) ? content.ideas : [];
      if (ideas.length > 0) {
        lines.push('试做建议：');
        ideas.forEach((raw, index) => {
          const idea = asRecord(raw);
          if (!idea) return;
          lines.push(`${index + 1}. ${textOf(idea.title) || '未命名建议'}`);
          const rationale = textOf(idea.rationale);
          if (rationale) lines.push(`   理由：${rationale}`);
          const refs = Array.isArray(idea.evidence_refs)
            ? idea.evidence_refs.map(textOf).filter(Boolean)
            : [];
          if (refs.length > 0) lines.push(`   证据：${refs.join('；')}`);
        });
      } else {
        lines.push('暂无试做建议。');
      }
      return joinLines(lines);
    }
    default: {
      const title = pickString(advice.title, content.title);
      const summary = pickString(advice.summary, content.summary);
      if (title || summary) {
        return joinLines([title ?? '', summary ?? '']);
      }
      return JSON.stringify(content, null, 2);
    }
  }
}
