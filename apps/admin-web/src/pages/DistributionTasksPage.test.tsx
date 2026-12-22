// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import DistributionTasksPage from './DistributionTasksPage';

const apiMocks = vi.hoisted(() => ({
  listAdminDistributionTasks: vi.fn(),
  approveAdminDistributionTask: vi.fn(),
  rejectAdminDistributionTask: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const TASKS = [
  {
    id: 'dt-pending',
    content_id: 'content-1',
    channel_account_id: 'account-1',
    channel_code: 'douyin',
    status: 'pending_review',
    title: '周末活动分发',
    body: '本周六晚市活动',
    scheduled_at: '2026-12-26T12:00:00Z',
    submitted_by: 'u-merchant',
    reviewed_by: '',
    reviewed_at: null,
    reject_reason: '',
    created_at: '2026-12-20T10:00:00Z',
  },
  {
    id: 'dt-published',
    content_id: 'content-2',
    channel_account_id: 'account-2',
    channel_code: 'douyin',
    status: 'published',
    title: '已发布内容',
    body: '历史内容',
    scheduled_at: null,
    submitted_by: 'u-merchant',
    reviewed_by: 'u-admin',
    reviewed_at: '2026-12-21T10:00:00Z',
    reject_reason: '',
    created_at: '2026-12-19T10:00:00Z',
  },
];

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
          <DistributionTasksPage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('DistributionTasksPage 分发任务复核入口', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listAdminDistributionTasks.mockResolvedValue(pageOf(TASKS));
    apiMocks.approveAdminDistributionTask.mockResolvedValue({
      ...TASKS[0],
      status: 'approved',
    });
    apiMocks.rejectAdminDistributionTask.mockResolvedValue({
      ...TASKS[0],
      status: 'rejected',
      reject_reason: '含外部联系方式',
    });
  });

  afterEach(() => {
    cleanup();
  });

  it('默认查询 pending_review 并展示任务、状态机说明与人工发布提示', async () => {
    renderPage();
    expect(await screen.findByTestId('distribution-tasks-page')).toBeTruthy();
    expect(await screen.findByText('周末活动分发')).toBeTruthy();
    expect(screen.getByText('分发任务复核视图（T17 入口）')).toBeTruthy();
    expect(screen.getByText(/状态流转：草稿 → 审核（pending_review）/)).toBeTruthy();
    expect(screen.getByText(/模拟\/沙盒结果不代表真实发布/)).toBeTruthy();
    expect(apiMocks.listAdminDistributionTasks).toHaveBeenCalledWith({
      page: 1,
      pageSize: 10,
      status: 'pending_review',
    });
    expect(screen.getByTestId('distribution-approve-dt-pending')).toBeTruthy();
    expect(screen.getByTestId('distribution-reject-dt-pending')).toBeTruthy();
    expect(screen.queryByTestId('distribution-approve-dt-published')).toBeNull();
  });

  it('审核通过：说明可选，留空时使用默认说明并调用 approveAdminDistributionTask', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-approve-dt-pending'));
    expect(await screen.findByText('审核通过分发任务 · dt-pending')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认通过' }));
    await waitFor(() =>
      expect(apiMocks.approveAdminDistributionTask).toHaveBeenCalledWith('dt-pending', '审核通过'),
    );
  });

  it('驳回：理由必填校验，填写后调用 rejectAdminDistributionTask', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-reject-dt-pending'));
    expect(await screen.findByText('驳回分发任务 · dt-pending')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    expect(await screen.findByText('请填写驳回理由')).toBeTruthy();
    expect(apiMocks.rejectAdminDistributionTask).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('驳回理由'), {
      target: { value: '含外部联系方式' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await waitFor(() =>
      expect(apiMocks.rejectAdminDistributionTask).toHaveBeenCalledWith(
        'dt-pending',
        '含外部联系方式',
      ),
    );
  });

  it('分发任务接口 NOT_IMPLEMENTED 时展示信息提示与空表，不编造任务', async () => {
    apiMocks.listAdminDistributionTasks.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-not-implemented')).toBeTruthy();
    expect(screen.getByText('分发任务接口尚未接入')).toBeTruthy();
    expect(screen.queryByTestId('api-error-alert')).toBeNull();
    expect(screen.getByText('分发任务复核视图（T17 入口）')).toBeTruthy();
    expect(screen.queryByTestId('distribution-approve-dt-pending')).toBeNull();
  });

  it('分发任务接口 FEATURE_DISABLED 时展示功能开关关闭说明', async () => {
    apiMocks.listAdminDistributionTasks.mockRejectedValue(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        details: { feature_key: 'content.publish' },
      }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-feature-disabled')).toBeTruthy();
    expect(screen.getByText('功能开关：content.publish')).toBeTruthy();
  });
});
