// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import AiAdvicePage from './AiAdvicePage';

const apiMocks = vi.hoisted(() => ({
  fetchAiStatus: vi.fn(),
  listAiAdvice: vi.fn(),
  getAiAdvice: vi.fn(),
  approveAiAdvice: vi.fn(),
  rejectAiAdvice: vi.fn(),
  feedbackAiAdvice: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const NORMAL_ADVICE = {
  id: 'ai-normal',
  assistant_type: 'business',
  task_type: 'weekly_review',
  scope_type: 'merchant',
  scope_id: 'm-1',
  status: 'succeeded',
  title: '晚市套餐建议',
  summary: '建议优化晚市套餐结构',
  content_json: { suggestions: ['增加双人套餐'] },
  evidence_window: { window_start: '2026-12-01', window_end: '2026-12-07' },
  sample_size: 30,
  provider: 'openai',
  model: 'test-model',
  prompt_version: 'v1',
  confidence: 'medium',
  approval_status: 'pending',
  approved_by: '',
  approved_at: null,
  degraded: false,
  degraded_reason: '',
  created_at: '2026-12-20T10:00:00Z',
  updated_at: '2026-12-20T10:00:00Z',
  feedback: undefined,
  uncertainty_note: undefined,
  note: undefined,
  content: undefined,
  merchant_id: undefined,
  city_id: undefined,
};

const DEGRADED_ADVICE = {
  ...NORMAL_ADVICE,
  id: 'ai-degraded',
  title: '降级模板建议',
  summary: '模型不可用时的降级输出',
  evidence_window: undefined,
  sample_size: undefined,
  provider: 'degraded',
  degraded: true,
  content_json: { degraded_reason: '未配置模型服务商', uncertainty_note: '降级模板未使用真实数据' },
};

function pageOf<T>(items: T[]) {
  return { items, page: 1, page_size: 10, total: items.length };
}

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <AiAdvicePage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('AiAdvicePage AI 建议复核（证据窗口 / 降级 / 审批 / 驳回 / 反馈 / 未接入降级）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.fetchAiStatus.mockResolvedValue({
      status: 'ok',
      provider: 'openai',
      message: '',
      assistants: { material: true, business: true, city: false },
    });
    apiMocks.listAiAdvice.mockResolvedValue(pageOf([NORMAL_ADVICE, DEGRADED_ADVICE]));
    apiMocks.getAiAdvice.mockImplementation(async (id: string) =>
      id === 'ai-degraded' ? DEGRADED_ADVICE : NORMAL_ADVICE,
    );
    apiMocks.approveAiAdvice.mockResolvedValue({ ...NORMAL_ADVICE, approval_status: 'approved' });
    apiMocks.rejectAiAdvice.mockResolvedValue({ ...NORMAL_ADVICE, approval_status: 'rejected' });
    apiMocks.feedbackAiAdvice.mockResolvedValue({
      ...NORMAL_ADVICE,
      feedback: { adopted: false, effect_note: '活动后销量无明显变化' },
    });
  });

  afterEach(() => {
    cleanup();
  });

  it('展示 AI 服务状态、助手可用性与建议列表的证据窗口/样本量/不确定性/降级标记', async () => {
    renderPage();
    expect(await screen.findByTestId('ai-advice-page')).toBeTruthy();
    expect(await screen.findByText('晚市套餐建议')).toBeTruthy();
    expect(await screen.findByTestId('ai-status-card')).toBeTruthy();
    expect(screen.getByText('提供方：openai')).toBeTruthy();
    expect(screen.getByText('素材助手：可用')).toBeTruthy();
    expect(screen.getByText('城市助手：不可用')).toBeTruthy();

    expect(screen.getByTestId('ai-advice-evidence-ai-normal').textContent).toContain(
      '2026-12-01 ~ 2026-12-07',
    );
    expect(screen.getByText('样本量：30 条')).toBeTruthy();
    expect(screen.getByText('不确定性：未提供不确定性说明')).toBeTruthy();

    // 降级建议有降级标签；正常建议无降级标签
    expect(screen.getByTestId('ai-degraded-tag-ai-degraded')).toBeTruthy();
    expect(screen.queryByTestId('ai-degraded-tag-ai-normal')).toBeNull();
    expect(screen.getByText('降级模板建议')).toBeTruthy();

    expect(apiMocks.listAiAdvice).toHaveBeenCalledWith({
      page: 1,
      pageSize: 10,
      assistantType: undefined,
      status: undefined,
      scopeType: undefined,
      scopeId: undefined,
    });
  });

  it('详情弹窗展示降级提示、证据窗口原始数据与 content_json', async () => {
    renderPage();
    await screen.findByText('晚市套餐建议');
    const detailButtons = screen.getAllByRole('button', { name: '详情' });
    expect(detailButtons.length).toBe(2);
    fireEvent.click(detailButtons[1] as HTMLElement);

    await waitFor(() => expect(apiMocks.getAiAdvice).toHaveBeenCalledWith('ai-degraded'));
    expect(await screen.findByTestId('ai-detail-degraded-banner')).toBeTruthy();
    expect(screen.getByText('未配置模型服务商')).toBeTruthy();
    expect(screen.getByText('降级模板未使用真实数据')).toBeTruthy();
    expect(screen.getByText('证据窗口原始数据')).toBeTruthy();
    expect(screen.getByText('结构化建议内容（content_json）')).toBeTruthy();
    expect(screen.getByText('未提供证据窗口')).toBeTruthy();
  });

  it('审批通过：可选说明填写后调用 approveAiAdvice', async () => {
    renderPage();
    await screen.findByText('晚市套餐建议');
    fireEvent.click(screen.getByTestId('ai-advice-approve-ai-normal'));
    expect(await screen.findByText('审批通过 AI 建议 · ai-normal')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('审批说明（可选）'), {
      target: { value: '同意按建议优化套餐' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认通过' }));
    await waitFor(() =>
      expect(apiMocks.approveAiAdvice).toHaveBeenCalledWith('ai-normal', '同意按建议优化套餐'),
    );
  });

  it('驳回：理由必填校验，填写后调用 rejectAiAdvice', async () => {
    renderPage();
    await screen.findByText('晚市套餐建议');
    fireEvent.click(screen.getByTestId('ai-advice-reject-ai-normal'));
    expect(await screen.findByText('驳回 AI 建议 · ai-normal')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    expect(await screen.findByText('请填写驳回理由')).toBeTruthy();
    expect(apiMocks.rejectAiAdvice).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('驳回理由'), {
      target: { value: '证据不足，暂不采纳' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await waitFor(() =>
      expect(apiMocks.rejectAiAdvice).toHaveBeenCalledWith('ai-normal', '证据不足，暂不采纳'),
    );
  });

  it('反馈：可选择未采纳并填写实际效果，调用 feedbackAiAdvice', async () => {
    renderPage();
    await screen.findByText('晚市套餐建议');
    fireEvent.click(screen.getByTestId('ai-advice-feedback-ai-normal'));
    expect(await screen.findByText('反馈 AI 建议 · ai-normal')).toBeTruthy();

    fireEvent.click(screen.getByText('未采纳'));
    fireEvent.change(screen.getByLabelText('实际效果说明（可选）'), {
      target: { value: '活动后销量无明显变化' },
    });
    fireEvent.click(screen.getByRole('button', { name: '提交反馈' }));
    await waitFor(() =>
      expect(apiMocks.feedbackAiAdvice).toHaveBeenCalledWith('ai-normal', {
        adopted: false,
        effect_note: '活动后销量无明显变化',
      }),
    );
  });

  it('AI 服务降级时展示降级横幅', async () => {
    apiMocks.fetchAiStatus.mockResolvedValue({
      status: 'degraded',
      provider: '',
      message: '未配置模型服务商，使用降级模板',
      assistants: { material: false, business: false, city: false },
    });
    apiMocks.listAiAdvice.mockResolvedValue(pageOf([]));
    renderPage();
    expect(await screen.findByTestId('ai-degraded-banner')).toBeTruthy();
    expect(screen.getByText('AI 当前处于降级模式')).toBeTruthy();
    expect(screen.getByText('未配置模型服务商，使用降级模板')).toBeTruthy();
  });

  it('AI 接口未接入（NOT_IMPLEMENTED）时展示信息提示且页面不崩溃', async () => {
    apiMocks.fetchAiStatus.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }),
    );
    apiMocks.listAiAdvice.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }),
    );
    renderPage();
    expect(await screen.findByText('AI 服务状态接口尚未接入')).toBeTruthy();
    expect(await screen.findByText('AI 建议接口尚未接入')).toBeTruthy();
    expect(screen.queryByTestId('api-error-alert')).toBeNull();
    expect(screen.getByRole('button', { name: '查询' })).toBeTruthy();
  });

  it('AI 建议列表 FEATURE_DISABLED 时展示功能开关关闭提示', async () => {
    apiMocks.listAiAdvice.mockRejectedValue(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        details: { feature_key: 'ai.advice' },
      }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-feature-disabled')).toBeTruthy();
    expect(screen.getByText('功能开关：ai.advice')).toBeTruthy();
  });
});
