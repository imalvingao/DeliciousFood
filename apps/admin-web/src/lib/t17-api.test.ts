import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_TOKEN_STORAGE_KEY } from './auth';

const NativeRequest = globalThis.Request;
class RelativeUrlRequest extends NativeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    if (typeof input === 'string' && input.startsWith('/')) {
      super(new URL(input, 'http://localhost').toString(), init);
    } else {
      super(input, init);
    }
  }
}

interface Captured {
  url: string;
  method: string;
  headers: Headers;
  body: unknown;
}

let captured: Captured[] = [];
let fetchMock: ReturnType<typeof vi.fn>;
let nextResponse: Response;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

async function loadApi() {
  vi.resetModules();
  const apiModule = await import('./api');
  return { apiModule };
}

describe('T17 管理端 API 封装（审核 / 对账 / 看板 / AI / 分发）', () => {
  const originalLocalStorageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  const storageData = new Map<string, string>();

  beforeEach(() => {
    captured = [];
    storageData.clear();
    storageData.set(ADMIN_TOKEN_STORAGE_KEY, 'platform-token');
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: (key: string) => storageData.get(key) ?? null,
        setItem: (key: string, value: string) => {
          storageData.set(key, value);
        },
        removeItem: (key: string) => {
          storageData.delete(key);
        },
      },
      configurable: true,
      writable: true,
    });
    nextResponse = jsonResponse({});
    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof NativeRequest ? input : new NativeRequest(input, init);
      const text = request.body ? await request.clone().text() : '';
      captured.push({
        url: request.url,
        method: request.method,
        headers: new Headers(request.headers),
        body: text ? JSON.parse(text) : undefined,
      });
      return nextResponse.clone();
    });
    vi.stubGlobal('fetch', fetchMock);
    vi.stubGlobal('Request', RelativeUrlRequest);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    if (originalLocalStorageDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', originalLocalStorageDescriptor);
    } else {
      delete (globalThis as { localStorage?: unknown }).localStorage;
    }
  });

  it('内容审核队列与审核动作：路径 / 方法 / 查询参数 / 请求体正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listAdminContents({ page: 1, pageSize: 20, reviewStatus: 'pending' });
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/contents?page=1&page_size=20&review_status=pending',
    );

    await apiModule.reviewAdminContent('post-1', { resolution: 'reject_content', note: '含违规信息' });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/contents/post-1/review');
    expect(captured[1]?.body).toEqual({ resolution: 'reject_content', note: '含违规信息' });
    expect(captured[1]?.headers.get('Authorization')).toBe('Bearer platform-token');
  });

  it('审核工单与申诉裁决：查询参数与请求体正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listModerationCases({ page: 2, pageSize: 10, status: 'appealed', targetType: 'content' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/moderation-cases?page=2&page_size=10&status=appealed&target_type=content',
    );

    await apiModule.resolveModerationCase('case-1', { resolution: 'reject', note: '举报不成立' });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/moderation-cases/case-1/resolve');
    expect(captured[1]?.body).toEqual({ resolution: 'reject', note: '举报不成立' });

    await apiModule.decideModerationAppeal('case-2', { resolution: 'restore', note: '申诉成立' });
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe(
      'http://localhost/api/v1/admin/moderation-cases/case-2/appeals/decide',
    );
    expect(captured[2]?.body).toEqual({ resolution: 'restore', note: '申诉成立' });
  });

  it('对账异常列表与处理：状态筛选与处理请求体正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listReconcileCases({ page: 1, pageSize: 10, status: 'open' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/reconcile-cases?page=1&page_size=10&status=open',
    );

    await apiModule.resolveReconcileCase('rc-1', { status: 'resolved', resolution: '已联系渠道核实' });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/reconcile-cases/rc-1/resolve');
    expect(captured[1]?.body).toEqual({ status: 'resolved', resolution: '已联系渠道核实' });
  });

  it('看板与数据分析：平台 / 城市 / 代理 / 商户接口查询参数正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.fetchAdminDashboard({
      from: '2026-12-01T00:00:00Z',
      to: '2026-12-07T23:59:59Z',
      cityId: 'city-1',
    });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/dashboard?from=2026-12-01T00%3A00%3A00Z&to=2026-12-07T23%3A59%3A59Z&city_id=city-1',
    );

    await apiModule.fetchAdminAnalyticsOverview();
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/analytics/overview');

    await apiModule.fetchAgentDashboard();
    expect(captured[2]?.url).toBe('http://localhost/api/v1/agent/dashboard');

    await apiModule.fetchMerchantDashboard({ from: '2026-12-01T00:00:00Z' });
    expect(captured[3]?.url).toBe(
      'http://localhost/api/v1/merchant/dashboard?from=2026-12-01T00%3A00%3A00Z',
    );
  });

  it('AI 建议：列表筛选 / 详情 / 状态 / 审批 / 驳回 / 反馈请求正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listAiAdvice({
      page: 1,
      pageSize: 10,
      scopeType: 'merchant',
      scopeId: 'm-1',
      assistantType: 'business',
      status: 'succeeded',
    });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/ai/advice?page=1&page_size=10&scope_type=merchant&scope_id=m-1&assistant_type=business&status=succeeded',
    );

    await apiModule.getAiAdvice('ai-1');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/ai/advice/ai-1');

    await apiModule.fetchAiStatus();
    expect(captured[2]?.url).toBe('http://localhost/api/v1/ai/status');

    await apiModule.approveAiAdvice('ai-1', '  同意建议  ');
    expect(captured[3]?.method).toBe('POST');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/ai/advice/ai-1/approve');
    expect(captured[3]?.body).toEqual({ note: '同意建议' });

    await apiModule.approveAiAdvice('ai-1');
    expect(captured[4]?.body).toEqual({});

    await apiModule.rejectAiAdvice('ai-1', '证据不足');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/ai/advice/ai-1/reject');
    expect(captured[5]?.body).toEqual({ reason: '证据不足' });

    await apiModule.feedbackAiAdvice('ai-1', { adopted: true, rating: 4, effect_note: '有效' });
    expect(captured[6]?.url).toBe('http://localhost/api/v1/ai/advice/ai-1/feedback');
    expect(captured[6]?.body).toEqual({ adopted: true, rating: 4, effect_note: '有效' });
  });

  it('AI 建议创建（T21）：POST /v1/ai/advice 请求体正确并返回 202 受理结果', async () => {
    const { apiModule } = await loadApi();
    nextResponse = jsonResponse({ job_id: 'job-1', status: 'queued' }, 202);
    const accepted = await apiModule.createAiAdvice({
      assistant_type: 'city',
      task_type: 'city.content_plan',
      scope_type: 'city',
      scope_id: 'city-1',
      constraints: { topic: '夜宵活动' },
    });
    expect(accepted).toEqual({ job_id: 'job-1', status: 'queued' });
    expect(captured[0]?.method).toBe('POST');
    expect(captured[0]?.url).toBe('http://localhost/api/v1/ai/advice');
    expect(captured[0]?.body).toEqual({
      assistant_type: 'city',
      task_type: 'city.content_plan',
      scope_type: 'city',
      scope_id: 'city-1',
      constraints: { topic: '夜宵活动' },
    });
    expect(captured[0]?.headers.get('Authorization')).toBe('Bearer platform-token');
  });

  it('知识条目管理（T21）：列表/新建/审核/发布/归档路径与请求体正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listAdminKnowledgeEntries({ page: 2, pageSize: 20, status: 'in_review' });
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/knowledge/entries?page=2&page_size=20&status=in_review',
    );

    await apiModule.createKnowledgeEntry({
      category: '经营技巧',
      title: '备货指南',
      content: '正文内容',
      tags: ['备货', '夜宵'],
    });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/knowledge/entries');
    expect(captured[1]?.body).toEqual({
      category: '经营技巧',
      title: '备货指南',
      content: '正文内容',
      tags: ['备货', '夜宵'],
    });

    await apiModule.reviewKnowledgeEntry('k-1', { resolution: 'approve', note: ' 内容合规 ' });
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/knowledge/entries/k-1/review');
    expect(captured[2]?.body).toEqual({ resolution: 'approve', note: '内容合规' });

    await apiModule.reviewKnowledgeEntry('k-1', { resolution: 'reject', note: '   ' });
    expect(captured[3]?.body).toEqual({ resolution: 'reject' });

    await apiModule.publishKnowledgeEntry('k-1');
    expect(captured[4]?.method).toBe('POST');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/admin/knowledge/entries/k-1/publish');

    await apiModule.archiveKnowledgeEntry('k-1');
    expect(captured[5]?.method).toBe('POST');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/admin/knowledge/entries/k-1/archive');
  });

  it('分发任务复核：列表筛选 / 通过 / 驳回请求正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listAdminDistributionTasks({ page: 1, pageSize: 10, status: 'pending_review' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/distribution-tasks?page=1&page_size=10&status=pending_review',
    );

    await apiModule.approveAdminDistributionTask('dt-1', '内容合规');
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/distribution-tasks/dt-1/approve');
    expect(captured[1]?.body).toEqual({ resolution: 'approve', note: '内容合规' });

    await apiModule.rejectAdminDistributionTask('dt-2', '含联系方式');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/distribution-tasks/dt-2/reject');
    expect(captured[2]?.body).toEqual({ resolution: 'reject_content', note: '含联系方式' });
  });
});
