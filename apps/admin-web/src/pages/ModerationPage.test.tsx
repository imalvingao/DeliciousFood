// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import ModerationPage from './ModerationPage';

// AntD Form 校验在点击后异步执行；慢速 CI runner 下默认 1s findByText 超时不稳定，显式放宽并轮询。
async function expectValidationText(text: string) {
  await waitFor(() => expect(screen.getByText(text)).toBeTruthy(), {
    timeout: 10_000,
    interval: 50,
  });
}

const apiMocks = vi.hoisted(() => ({
  listModerationCases: vi.fn(),
  resolveModerationCase: vi.fn(),
  decideModerationAppeal: vi.fn(),
  listAdminContents: vi.fn(),
  reviewAdminContent: vi.fn(),
  listAuditLogs: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CASE_OPEN = {
  id: 'case-open',
  target_type: 'content',
  target_id: 'post-1',
  reporter_id: 'u-reporter',
  status: 'open',
  reason: '广告引流',
  created_at: '2026-12-20T10:00:00Z',
};

const CASE_APPEALED = {
  id: 'case-appealed',
  target_type: 'content',
  target_id: 'post-2',
  appellant_id: 'u-appellant',
  status: 'appealed',
  reason: '用户申诉：误判',
  created_at: '2026-12-20T11:00:00Z',
};

const CASE_APPEAL_OPEN = {
  id: 'case-appeal-open',
  target_type: 'content',
  target_id: 'post-3',
  status: 'open',
  reason: '对处理结果申诉',
  created_at: '2026-12-20T12:00:00Z',
};

const CASE_ORIGINAL = {
  id: 'case-original',
  target_type: 'content',
  target_id: 'post-4',
  status: 'open',
  reason: '原举报',
  created_at: '2026-12-20T09:00:00Z',
};

const CONTENT = {
  id: 'con-1',
  merchant_id: 'm-1',
  type: 'note',
  title: '测试内容标题',
  body: '这是一条用于审核的内容正文',
  review_status: 'pending',
  stats: { views: 10, likes: 2, shares: 1 },
  published_at: '2026-12-20T08:00:00Z',
};

const APPEAL_LOG = {
  id: 'log-1',
  action: 'moderation.case.appeal',
  actor_id: 'u-app',
  actor_role: 'merchant_owner',
  scope_type: 'platform',
  scope_id: '',
  target_type: 'moderation_case',
  target_id: 'case-original',
  request_id: 'req-1',
  ip: '127.0.0.1',
  before_json: null,
  after_json: { appeal_case_id: 'case-appeal-open' },
  created_at: '2026-12-20T12:00:00Z',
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
          <ModerationPage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('ModerationPage 内容审核与举报申诉', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listModerationCases.mockResolvedValue(
      pageOf([CASE_OPEN, CASE_APPEALED, CASE_APPEAL_OPEN, CASE_ORIGINAL]),
    );
    apiMocks.listAuditLogs.mockResolvedValue(pageOf([APPEAL_LOG]));
    apiMocks.listAdminContents.mockResolvedValue(pageOf([CONTENT]));
    apiMocks.resolveModerationCase.mockResolvedValue({ ...CASE_OPEN, status: 'resolved' });
    apiMocks.decideModerationAppeal.mockResolvedValue({ ...CASE_APPEALED, status: 'resolved' });
    apiMocks.reviewAdminContent.mockResolvedValue({ ...CONTENT, review_status: 'rejected' });
  });

  afterEach(() => {
    cleanup();
  });

  it('渲染举报/申诉工单、处理人字段与 appeal_of 申诉关联（含审计日志补全）', async () => {
    renderPage();
    expect(await screen.findByTestId('moderation-page')).toBeTruthy();
    expect(await screen.findByText('case-open')).toBeTruthy();
    expect(screen.getByText('广告引流')).toBeTruthy();
    expect(screen.getByText('举报人：u-reporter')).toBeTruthy();
    expect(screen.getByText('申诉人：u-appellant')).toBeTruthy();

    // 审计日志：申诉单 → 原工单；原工单 → 申诉单
    await waitFor(() =>
      expect(screen.getByTestId('appeal-link-case-appeal-open').textContent).toContain(
        'case-original',
      ),
    );
    expect(screen.getByTestId('appeal-link-case-original').textContent).toContain(
      'case-appeal-open',
    );

    // 申诉工单（appealed 或关联原工单的 open 申诉单）展示“裁决申诉”
    expect(screen.getByTestId('moderation-appeal-btn-case-appealed')).toBeTruthy();
    expect(screen.getByTestId('moderation-appeal-btn-case-appeal-open')).toBeTruthy();
    // 普通 open 工单展示“处理”
    expect(screen.getByTestId('moderation-resolve-btn-case-open')).toBeTruthy();
    expect(screen.getByTestId('moderation-resolve-btn-case-original')).toBeTruthy();

    expect(apiMocks.listModerationCases).toHaveBeenCalledWith({
      page: 1,
      pageSize: 10,
      status: undefined,
      targetType: undefined,
    });
    expect(apiMocks.listAuditLogs).toHaveBeenCalledWith({
      page: 1,
      pageSize: 100,
      action: 'moderation.case.appeal',
    });
  });

  it('处理举报工单：处理说明必填校验，提交后调用 resolveModerationCase 并留痕提示', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('moderation-resolve-btn-case-open'));
    expect(await screen.findByText('处理审核工单 · case-open')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));
    await expectValidationText('请填写处理理由（写入审计留痕）');
    expect(apiMocks.resolveModerationCase).not.toHaveBeenCalled();

    fireEvent.click(screen.getByLabelText('驳回举报（恢复目标展示）'));
    fireEvent.change(screen.getByLabelText('处理说明'), {
      target: { value: '核实为正常内容，驳回举报' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));

    await waitFor(() =>
      expect(apiMocks.resolveModerationCase).toHaveBeenCalledWith('case-open', {
        resolution: 'reject',
        note: '核实为正常内容，驳回举报',
      }),
    );
  });

  it('裁决申诉：默认恢复目标，可切换维持原处置并调用 decideModerationAppeal', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('moderation-appeal-btn-case-appealed'));
    expect(await screen.findByText('裁决申诉 · case-appealed')).toBeTruthy();

    fireEvent.click(screen.getByLabelText('维持原处置'));
    fireEvent.change(screen.getByLabelText('处理说明'), {
      target: { value: '申诉理由不成立，维持原处置' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认裁决' }));

    await waitFor(() =>
      expect(apiMocks.decideModerationAppeal).toHaveBeenCalledWith('case-appealed', {
        resolution: 'uphold',
        note: '申诉理由不成立，维持原处置',
      }),
    );
  });

  it('处理动作失败时在弹窗内展示错误且保留弹窗', async () => {
    apiMocks.resolveModerationCase.mockRejectedValue(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, details: { feature_key: 'moderation.handle' } }),
    );
    renderPage();
    fireEvent.click(await screen.findByTestId('moderation-resolve-btn-case-open'));
    fireEvent.change(await screen.findByLabelText('处理说明'), {
      target: { value: '维持隐藏' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));
    await waitFor(() =>
      expect(screen.getByText('处理审核工单 · case-open')).toBeTruthy(),
    );
    expect(await screen.findByText('FEATURE_DISABLED')).toBeTruthy();
  });

  it('内容审核队列：切换标签加载内容，驳回需填写理由并调用 reviewAdminContent', async () => {
    renderPage();
    await screen.findByText('case-open');
    fireEvent.click(screen.getByTestId('moderation-contents-tab'));

    expect(await screen.findByText('测试内容标题')).toBeTruthy();
    await waitFor(() =>
      expect(apiMocks.listAdminContents).toHaveBeenCalledWith({
        page: 1,
        pageSize: 10,
        reviewStatus: undefined,
      }),
    );

    fireEvent.click(await screen.findByTestId('content-reject-btn-con-1'));
    expect(await screen.findByText('审核内容 · 驳回 · con-1')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await expectValidationText('请填写审核理由（写入审计留痕）');
    expect(apiMocks.reviewAdminContent).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('审核理由'), {
      target: { value: '正文含站外引流信息' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await waitFor(() =>
      expect(apiMocks.reviewAdminContent).toHaveBeenCalledWith('con-1', {
        resolution: 'reject_content',
        note: '正文含站外引流信息',
      }),
    );
  });

  it('内容审核队列可通过审核动作调用 approve', async () => {
    renderPage();
    await screen.findByText('case-open');
    fireEvent.click(screen.getByTestId('moderation-contents-tab'));
    fireEvent.click(await screen.findByTestId('content-approve-btn-con-1'));
    expect(await screen.findByText('审核内容 · 通过 · con-1')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('审核理由'), {
      target: { value: '内容合规' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认通过' }));
    await waitFor(() =>
      expect(apiMocks.reviewAdminContent).toHaveBeenCalledWith('con-1', {
        resolution: 'approve',
        note: '内容合规',
      }),
    );
  });
});
