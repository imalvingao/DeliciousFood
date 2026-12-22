import { vi } from 'vitest';
import { ApiError } from 'api-client';
import { AI_DEGRADED_NOTICE } from '../../src/config/ai-assistant';
import type {
  AcceptedResponse,
  AiAdvice,
  AiAdviceRequest,
  AiFeedbackRequest,
  AiStatusResponse,
  PageOfAiAdvice,
} from '../../src/services/ai-assistant';

function defaultStatus(): AiStatusResponse {
  return {
    status: 'ok',
    provider: 'mock',
    configured: true,
    degraded: false,
    assistants: { material: true, business: true, city: true },
  };
}

export const aiAssistantState = {
  status: defaultStatus(),
  advices: [] as AiAdvice[],
  jobs: new Map<string, string>(),
  counters: { job: 0, advice: 0 },
};

function nextId(prefix: 'job' | 'advice'): string {
  const next = aiAssistantState.counters[prefix] + 1;
  aiAssistantState.counters[prefix] = next;
  return `ai-${prefix}-${next}`;
}

function constraintString(body: AiAdviceRequest, key: string, fallback: string): string {
  const value = body.constraints?.[key];
  return typeof value === 'string' && value.trim().length > 0 ? value.trim() : fallback;
}

function buildMockContent(body: AiAdviceRequest, degraded: boolean): Record<string, unknown> {
  const topic = constraintString(body, 'topic', '夜宵时光');
  const tone = constraintString(body, 'tone', '亲切自然');
  const evidence = { window_start: '2026-12-01', window_end: '2026-12-15', sample_size: 12 };
  const base: Record<string, unknown> = {
    task_type: body.task_type,
    evidence,
    uncertainty_note: '本建议基于证据窗口内的有限历史样本生成，请结合现场情况判断。',
  };
  if (degraded) {
    base.degraded = true;
    base.notice = AI_DEGRADED_NOTICE;
    base.degraded_reason = 'provider_not_configured';
  }
  switch (body.task_type) {
    case 'material.copywriting':
      return {
        ...base,
        text: `夜深了，来一份热乎的夜宵犒劳自己。（风格：${tone}）`,
        variants: ['备选群文案一', '备选群文案二'],
      };
    case 'material.poster_copy':
      return {
        ...base,
        headline: `${topic} · 今日场次上线`,
        subhead: '夜宵时段限定 · 以门店实际供应为准',
        bullets: ['当日新鲜备料', '线上下单到店核销'],
        cta: '立即查看今日场次',
      };
    case 'material.short_video_script':
      return {
        ...base,
        title: `${topic}：今晚吃什么`,
        scenes: [
          { seq: 1, duration_s: 5, visual: '门店夜间招牌全景', narration: `欢迎来到${topic}` },
          { seq: 2, duration_s: 12, visual: '招牌菜品特写', narration: '具体供应以当日场次菜单为准。' },
        ],
      };
    case 'material.live_outline':
      return {
        ...base,
        title: '夜宵档口直播提纲',
        sections: [
          { heading: '开场暖场', points: ['门店位置与营业时段说明'], duration_min: 5 },
          { heading: '菜品展示与搭配建议', points: ['招牌菜品制作过程'], duration_min: 15 },
        ],
      };
    case 'business.prep_forecast':
      return {
        ...base,
        items: [
          {
            dish_id: 'dish-1',
            name: '测试烤串',
            suggested_qty: 8,
            range_low: 5,
            range_high: 10,
            confidence: 'medium',
            rationale: '近窗口销量 5 份，按保守区间估算。',
          },
        ],
        assumptions: ['预测基于证据窗口内历史销量。', '请结合当日预订进度调整备货。'],
      };
    case 'business.publish_timing':
      return {
        ...base,
        suggested_times: [
          { time: '16:00', rationale: '提前预热发布。', confidence: 'medium' },
          { time: '18:00', rationale: '结合历史下单高峰时段发布。', confidence: 'medium' },
        ],
      };
    case 'business.trial_suggestion':
      return {
        ...base,
        ideas: [
          {
            title: `${topic}小份试吃组合`,
            rationale: '降低首次尝试门槛。',
            evidence_refs: ['证据窗口 2026-12-01 ~ 2026-12-15', '样本量 N=12'],
          },
        ],
      };
    default:
      return { ...base, summary: '模板化建议输出' };
  }
}

async function defaultGetAiStatus(): Promise<AiStatusResponse> {
  return aiAssistantState.status;
}

async function defaultCreateAiAdvice(body: AiAdviceRequest): Promise<AcceptedResponse> {
  const jobId = nextId('job');
  const adviceId = nextId('advice');
  const degraded = aiAssistantState.status.degraded === true || aiAssistantState.status.status === 'degraded';
  const now = new Date().toISOString();
  const content = buildMockContent(body, degraded);
  const advice: AiAdvice = {
    id: adviceId,
    created_at: now,
    updated_at: now,
    assistant_type: body.assistant_type,
    task_type: body.task_type,
    scope_type: body.scope_type,
    scope_id: body.scope_id,
    status: 'succeeded',
    title: 'AI 建议',
    summary: 'AI 建议已生成',
    content_json: content,
    evidence_window: { window_start: '2026-12-01', window_end: '2026-12-15', sample_size: 12 },
    sample_size: 12,
    uncertainty_note: '本建议基于证据窗口内的有限历史样本生成，请结合现场情况判断。',
    degraded,
    confidence: 'medium',
    provider: degraded ? 'degraded' : 'mock',
    approval_status: 'pending',
  };
  aiAssistantState.advices = [advice, ...aiAssistantState.advices];
  aiAssistantState.jobs.set(jobId, adviceId);
  return { job_id: jobId, status: 'queued' };
}

async function defaultGetAiAdvice(id: string): Promise<AiAdvice> {
  const adviceId = aiAssistantState.jobs.get(id) ?? id;
  const found = aiAssistantState.advices.find((item) => item.id === adviceId);
  if (!found) {
    throw new ApiError({ code: 'NOT_FOUND', status: 404, message: 'AI 建议不存在' });
  }
  return found;
}

async function defaultListAiAdvice(query: {
  scope_type: string;
  scope_id: string;
  assistant_type: string;
  page?: number;
  page_size?: number;
  status?: string;
}): Promise<PageOfAiAdvice> {
  const page = query.page ?? 1;
  const pageSize = query.page_size ?? 20;
  const filtered = aiAssistantState.advices.filter(
    (item) =>
      item.scope_type === query.scope_type &&
      item.scope_id === query.scope_id &&
      item.assistant_type === query.assistant_type &&
      (!query.status || item.status === query.status),
  );
  const start = (page - 1) * pageSize;
  return {
    items: filtered.slice(start, start + pageSize),
    page,
    page_size: pageSize,
    total: filtered.length,
  };
}

async function defaultFeedbackAiAdvice(id: string, body: AiFeedbackRequest): Promise<AiAdvice> {
  const index = aiAssistantState.advices.findIndex((item) => item.id === id);
  if (index < 0) {
    throw new ApiError({ code: 'NOT_FOUND', status: 404, message: 'AI 建议不存在' });
  }
  const target = aiAssistantState.advices[index]!;
  const feedback: Record<string, unknown> = { adopted: body.adopted };
  if (body.effect_note && body.effect_note.trim()) {
    feedback.effect_note = body.effect_note.trim();
  }
  if (typeof body.rating === 'number') {
    feedback.rating = body.rating;
  }
  const updated: AiAdvice = { ...target, feedback, updated_at: new Date().toISOString() };
  aiAssistantState.advices = [
    ...aiAssistantState.advices.slice(0, index),
    updated,
    ...aiAssistantState.advices.slice(index + 1),
  ];
  return updated;
}

export const getAiStatus = vi.fn(defaultGetAiStatus);
export const createAiAdvice = vi.fn(defaultCreateAiAdvice);
export const getAiAdvice = vi.fn(defaultGetAiAdvice);
export const listAiAdvice = vi.fn(defaultListAiAdvice);
export const feedbackAiAdvice = vi.fn(defaultFeedbackAiAdvice);

export function resetAiAssistantMock(): void {
  aiAssistantState.status = defaultStatus();
  aiAssistantState.advices = [];
  aiAssistantState.jobs = new Map();
  aiAssistantState.counters = { job: 0, advice: 0 };
  getAiStatus.mockReset().mockImplementation(defaultGetAiStatus);
  createAiAdvice.mockReset().mockImplementation(defaultCreateAiAdvice);
  getAiAdvice.mockReset().mockImplementation(defaultGetAiAdvice);
  listAiAdvice.mockReset().mockImplementation(defaultListAiAdvice);
  feedbackAiAdvice.mockReset().mockImplementation(defaultFeedbackAiAdvice);
}
