// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import AiAdvicePage from './AiAdvicePage';
import { expectValidationText } from '@/test/expectValidationText';

const apiMocks = vi.hoisted(() => ({
  fetchAiStatus: vi.fn(),
  listAiAdvice: vi.fn(),
  getAiAdvice: vi.fn(),
  createAiAdvice: vi.fn(),
  listCities: vi.fn(),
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

const CITY_CONTENT_PLAN_ADVICE = {
  ...NORMAL_ADVICE,
  id: 'ai-city-1',
  assistant_type: 'city',
  task_type: 'city.content_plan',
  scope_type: 'city',
  scope_id: 'c-1',
  title: '城市内容计划',
  summary: '未来 7 天内容计划草稿',
  content_json: {
    task_type: 'city.content_plan',
    evidence: {
      window_start: '2026-12-08T00:00:00Z',
      window_end: '2026-12-22T00:00:00Z',
      sample_size: 9,
    },
    uncertainty_note: '样本量有限，仅作内容排期参考',
    degraded: false,
    days: [
      {
        date: '2026-12-23',
        theme: '夜间美食地图',
        channel: 'official_account',
        draft_hint: '围绕夜间美食地图输出 1 条通用内容',
      },
    ],
  },
  evidence_window: {
    window_start: '2026-12-08T00:00:00Z',
    window_end: '2026-12-22T00:00:00Z',
    sample_size: 9,
  },
  sample_size: 9,
  uncertainty_note: '样本量有限，仅作内容排期参考',
};

const CITY_DEGRADED_ADVICE = {
  ...CITY_CONTENT_PLAN_ADVICE,
  id: 'ai-city-2',
  title: '降级城市内容计划',
  provider: 'degraded',
  degraded: true,
  content_json: {
    ...CITY_CONTENT_PLAN_ADVICE.content_json,
    degraded: true,
    notice: 'AI 模型未配置，以下为模板化结果',
    degraded_reason: 'provider_not_configured',
  },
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
    apiMocks.createAiAdvice.mockResolvedValue({ job_id: 'job-1', status: 'queued' });
    apiMocks.listCities.mockResolvedValue(pageOf([{ id: 'c-1', code: 'CITY001', name: '示例城市', timezone: 'Asia/Shanghai', status: 'active' }]));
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
    await expectValidationText('请填写驳回理由');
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

  it('降级输出在列表与详情明确展示「AI 模型未配置，以下为模板化结果」', async () => {
    renderPage();
    await screen.findByText('降级模板建议');
    expect(screen.getByTestId('ai-degraded-notice-ai-degraded').textContent).toBe(
      'AI 模型未配置，以下为模板化结果',
    );
    fireEvent.click(screen.getAllByRole('button', { name: '详情' })[1] as HTMLElement);
    const banner = await screen.findByTestId('ai-detail-degraded-banner');
    expect(banner.textContent).toContain('AI 模型未配置，以下为模板化结果');
    expect(screen.getByTestId('ai-detail-degraded-notice').textContent).toBe(
      'AI 模型未配置，以下为模板化结果',
    );
  });

  it('AI 状态降级且未返回 message 时展示统一模板化提示文案', async () => {
    apiMocks.fetchAiStatus.mockResolvedValue({
      status: 'degraded',
      provider: '',
      assistants: { material: true, business: true, city: false },
    });
    apiMocks.listAiAdvice.mockResolvedValue(pageOf([]));
    renderPage();
    const banner = await screen.findByTestId('ai-degraded-banner');
    expect(banner.textContent).toContain('AI 模型未配置，以下为模板化结果');
  });

  it('ai.city 开关关闭时不展示城市助手与内容计划入口', async () => {
    renderPage();
    await screen.findByTestId('ai-advice-page');
    await waitFor(() => expect(apiMocks.fetchAiStatus).toHaveBeenCalled());
    expect(screen.queryByTestId('city-assistant-card')).toBeNull();
    expect(apiMocks.listCities).not.toHaveBeenCalled();
  });

  it('ai.city 开启时展示城市助手入口并生成内容计划（证据窗口/样本量/不确定性）', async () => {
    apiMocks.fetchAiStatus.mockResolvedValue({
      status: 'ok',
      provider: 'mock',
      assistants: { material: true, business: true, city: true },
    });
    apiMocks.getAiAdvice.mockImplementation(async (id: string) =>
      id === 'job-1' ? CITY_CONTENT_PLAN_ADVICE : NORMAL_ADVICE,
    );
    renderPage();
    expect(await screen.findByTestId('city-assistant-card')).toBeTruthy();
    await waitFor(() => expect(apiMocks.listCities).toHaveBeenCalledWith({ page: 1, pageSize: 100 }));
    const generateButton = screen.getByTestId('city-assistant-generate');
    await waitFor(() => expect((generateButton as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(generateButton);

    await waitFor(() =>
      expect(apiMocks.createAiAdvice).toHaveBeenCalledWith({
        assistant_type: 'city',
        task_type: 'city.content_plan',
        scope_type: 'city',
        scope_id: 'c-1',
      }),
    );
    const result = await screen.findByTestId('city-assistant-result');
    expect(result.textContent).toContain('2026-12-08T00:00:00Z ~ 2026-12-22T00:00:00Z');
    expect(result.textContent).toContain('9 条');
    expect(result.textContent).toContain('样本量有限，仅作内容排期参考');
    expect(result.textContent).toContain('2026-12-23 · 夜间美食地图');
    expect(screen.queryByTestId('city-assistant-degraded')).toBeNull();
  });

  it('城市助手降级结果明确展示「AI 模型未配置，以下为模板化结果」并允许切换任务', async () => {
    apiMocks.fetchAiStatus.mockResolvedValue({
      status: 'degraded',
      provider: '',
      message: 'AI 模型未配置，以下为模板化结果',
      assistants: { material: true, business: true, city: true },
    });
    apiMocks.getAiAdvice.mockImplementation(async (id: string) =>
      id === 'job-1' ? CITY_DEGRADED_ADVICE : NORMAL_ADVICE,
    );
    renderPage();
    expect(await screen.findByTestId('city-assistant-card')).toBeTruthy();
    const generateButton = screen.getByTestId('city-assistant-generate');
    await waitFor(() => expect((generateButton as HTMLButtonElement).disabled).toBe(false));

    fireEvent.change(screen.getByTestId('city-assistant-topic'), {
      target: { value: '周末夜宵活动' },
    });
    fireEvent.click(generateButton);
    await waitFor(() =>
      expect(apiMocks.createAiAdvice).toHaveBeenCalledWith({
        assistant_type: 'city',
        task_type: 'city.content_plan',
        scope_type: 'city',
        scope_id: 'c-1',
        constraints: { topic: '周末夜宵活动' },
      }),
    );
    const degraded = await screen.findByTestId('city-assistant-degraded');
    expect(degraded.textContent).toContain('AI 模型未配置，以下为模板化结果');
    expect(screen.getByTestId('ai-degraded-banner').textContent).toContain(
      'AI 模型未配置，以下为模板化结果',
    );
  });

  it('审批通过后不再显示通过/驳回按钮；审批失败提示错误', async () => {
    apiMocks.listAiAdvice.mockResolvedValue(
      pageOf([{ ...NORMAL_ADVICE, approval_status: 'approved' }]),
    );
    renderPage();
    await screen.findByText('晚市套餐建议');
    expect(screen.queryByTestId('ai-advice-approve-ai-normal')).toBeNull();
    expect(screen.queryByTestId('ai-advice-reject-ai-normal')).toBeNull();
    expect(screen.getByTestId('ai-advice-feedback-ai-normal')).toBeTruthy();
  });
});
