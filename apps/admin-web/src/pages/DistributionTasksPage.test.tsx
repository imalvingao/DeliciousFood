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
  listChannels: vi.fn(),
  listChannelAccounts: vi.fn(),
  createChannelAccount: vi.fn(),
  updateChannelAccount: vi.fn(),
  revokeChannelAccount: vi.fn(),
  listContentLicenses: vi.fn(),
  createContentLicense: vi.fn(),
  revokeContentLicense: vi.fn(),
  listContentPool: vi.fn(),
  createDistributionTask: vi.fn(),
  getDistributionTask: vi.fn(),
  updateDistributionTask: vi.fn(),
  submitDistributionTask: vi.fn(),
  withdrawDistributionTask: vi.fn(),
  manualPublishDistributionTask: vi.fn(),
  getDistributionTaskAttribution: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CHANNELS = [
  {
    code: 'mock',
    provider: 'mock',
    name: '模拟渠道',
    capabilities: {
      login: true,
      bind: true,
      payment: true,
      booking: true,
      content_publish: true,
      distribution: true,
    },
    capability_details: {
      login: { status: 'sandbox', notes: '沙盒登录' },
      share: { status: 'sandbox', notes: '沙盒分享' },
      payment: { status: 'sandbox', notes: '沙盒支付' },
      refund: { status: 'sandbox', notes: '沙盒退款' },
      publish: { status: 'sandbox', notes: '沙盒发布，模拟结果不代表真实发布' },
      analytics: { status: 'sandbox', notes: '沙盒归因' },
    },
    is_external: false,
    enabled: true,
    status: 'active',
    note: '模拟渠道仅用于沙盒联调',
  },
  {
    code: 'wechat',
    provider: 'wechat',
    name: '微信',
    capabilities: {
      login: true,
      bind: true,
      payment: false,
      booking: false,
      content_publish: false,
      distribution: true,
    },
    capability_details: {
      login: { status: 'sandbox', notes: '微信登录沙盒' },
      share: { status: 'sandbox', notes: '分享卡片' },
      payment: { status: 'unauthorized', notes: '未授权支付' },
      refund: { status: 'unsupported', notes: '不支持退款' },
      publish: { status: 'unsupported', notes: '微信小程序无官方内容发布 API，走人工发布' },
      analytics: { status: 'unauthorized', notes: '未授权数据分析' },
    },
    is_external: false,
    enabled: true,
    status: 'active',
    note: '',
  },
  {
    code: 'douyin',
    provider: 'douyin',
    name: '抖音',
    capabilities: {
      login: false,
      bind: false,
      payment: false,
      booking: false,
      content_publish: false,
      distribution: true,
    },
    capability_details: {
      login: { status: 'unauthorized', notes: '未接入开放平台' },
      publish: { status: 'unauthorized', notes: '需申请开放平台内容发布权限' },
    },
    is_external: true,
    enabled: true,
    status: 'active',
    note: '',
  },
];

const DISABLED_CHANNELS = CHANNELS.map((channel) =>
  channel.code === 'douyin'
    ? {
        ...channel,
        enabled: false,
        status: 'disabled',
        note: '外部渠道受功能开关 channel.external 控制，当前未开放',
      }
    : channel,
);

const ACCOUNTS = [
  {
    id: 'acc-active',
    channel_code: 'wechat',
    owner_type: 'merchant',
    owner_id: 'm-1',
    display_name: '夜宵共创微信账号',
    external_account_id: 'wx-001',
    status: 'active',
    auth_status: 'authorized',
    authorized_at: '2026-12-20T10:00:00Z',
    created_at: '2026-12-20T10:00:00Z',
    updated_at: '2026-12-20T10:00:00Z',
    // 即使响应意外携带引用字段，界面也绝不渲染其值
    credential_ref: 'vault://secret/do-not-show',
  },
  {
    id: 'acc-revoked',
    channel_code: 'wechat',
    owner_type: 'platform',
    owner_id: 'platform-1',
    display_name: '已撤回账号',
    status: 'revoked',
    auth_status: 'revoked',
    revoked_at: '2026-12-21T10:00:00Z',
    created_at: '2026-12-19T10:00:00Z',
    updated_at: '2026-12-21T10:00:00Z',
  },
];

const LICENSES = [
  {
    id: 'lic-1',
    content_id: 'content-1',
    licensor_merchant_id: 'm-1',
    licensee_type: 'city_operator',
    licensee_id: 'city-1',
    scope: 'city_pool',
    status: 'active',
    expires_at: '2026-12-31T00:00:00Z',
  },
  {
    id: 'lic-expired',
    content_id: 'content-2',
    licensee_type: 'merchant',
    licensee_id: 'm-1',
    scope: 'internal',
    status: 'expired',
  },
];

const POOL = [
  {
    id: 'content-1',
    merchant_id: 'm-1',
    author_user_id: 'u-1',
    type: 'note',
    title: '夜宵地图',
    review_status: 'approved',
    published_at: '2026-12-20T10:00:00Z',
  },
];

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
    publish_ref: 'note-1',
    publish_url: 'https://example.com/posts/1',
    created_at: '2026-12-19T10:00:00Z',
  },
];

interface TaskRecord {
  id: string;
  content_id: string;
  channel_account_id: string;
  channel_code: string;
  status: string;
  title?: string;
  body?: string;
  scheduled_at?: string | null;
  submitted_by?: string;
  reviewed_by?: string;
  reviewed_at?: string | null;
  reject_reason?: string;
  publish_ref?: string;
  publish_url?: string;
  error_message?: string;
  created_at: string;
  [key: string]: unknown;
}

function task(overrides: Partial<TaskRecord> = {}): TaskRecord {
  return {
    id: 'dt-task',
    content_id: 'content-1',
    channel_account_id: 'acc-active',
    channel_code: 'wechat',
    status: 'draft',
    title: '草稿标题',
    body: '草稿正文',
    scheduled_at: null,
    submitted_by: '',
    reviewed_by: '',
    reviewed_at: null,
    reject_reason: '',
    created_at: '2026-12-20T10:00:00Z',
    ...overrides,
  };
}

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

async function openTab(name: string) {
  fireEvent.click(screen.getByRole('tab', { name }));
}

describe('DistributionTasksPage 渠道与分发运营（T17 复核 + T19 全流程）', () => {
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
    apiMocks.listChannels.mockResolvedValue(CHANNELS);
    apiMocks.listChannelAccounts.mockResolvedValue(pageOf(ACCOUNTS));
    apiMocks.createChannelAccount.mockResolvedValue(ACCOUNTS[0]);
    apiMocks.updateChannelAccount.mockResolvedValue({
      ...ACCOUNTS[0],
      display_name: '更新后的账号',
    });
    apiMocks.revokeChannelAccount.mockResolvedValue({
      ...ACCOUNTS[0],
      status: 'revoked',
      auth_status: 'revoked',
    });
    apiMocks.listContentLicenses.mockResolvedValue(pageOf(LICENSES));
    apiMocks.createContentLicense.mockResolvedValue(LICENSES[0]);
    apiMocks.revokeContentLicense.mockResolvedValue({ ...LICENSES[0], status: 'revoked' });
    apiMocks.listContentPool.mockResolvedValue(pageOf(POOL));
    apiMocks.createDistributionTask.mockResolvedValue(task({ id: 'dt-created' }));
    apiMocks.getDistributionTask.mockImplementation(async (id: string) => {
      const found = TASKS.find((item) => item.id === id);
      return found ?? task({ id });
    });
    apiMocks.updateDistributionTask.mockResolvedValue(task({ id: 'dt-draft', title: '修改后的标题' }));
    apiMocks.submitDistributionTask.mockResolvedValue(
      task({ status: 'pending_review' }),
    );
    apiMocks.withdrawDistributionTask.mockResolvedValue(task({ status: 'withdrawn' }));
    apiMocks.manualPublishDistributionTask.mockResolvedValue(
      task({ status: 'published', publish_ref: 'note-1', publish_url: 'https://example.com/p/1' }),
    );
    apiMocks.getDistributionTaskAttribution.mockResolvedValue({
      task_id: 'dt-published',
      available: false,
      note: '暂无可用归因事件数据',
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

  it('渠道能力矩阵：展示六类能力状态、备注与是否可用', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道能力矩阵');
    expect(await screen.findByTestId('channel-matrix-table')).toBeTruthy();
    expect(await screen.findByText('微信小程序无官方内容发布 API，走人工发布')).toBeTruthy();
    expect(screen.getAllByText('沙盒可用').length).toBeGreaterThan(0);
    expect(screen.getAllByText('未授权').length).toBeGreaterThan(0);
    expect(screen.getAllByText('不支持').length).toBeGreaterThan(0);
    expect(screen.getByText('沙盒发布，模拟结果不代表真实发布')).toBeTruthy();
    expect(screen.getByTestId('channel-row-mock')).toBeTruthy();
    expect(screen.getByTestId('channel-row-wechat')).toBeTruthy();
    expect(screen.getByTestId('channel-row-douyin')).toBeTruthy();
    expect(screen.queryByTestId('channel-external-disabled-notice')).toBeNull();
  });

  it('channel.external=false 时渠道矩阵提示开关关闭并展示外部渠道只读状态', async () => {
    apiMocks.listChannels.mockResolvedValue(DISABLED_CHANNELS);
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道能力矩阵');
    expect(await screen.findByTestId('channel-external-disabled-notice')).toBeTruthy();
    expect(screen.getByTestId('channel-external-disabled-notice').textContent).toContain(
      'channel.external=false',
    );
    expect(
      screen.getAllByText('外部渠道受功能开关 channel.external 控制，当前未开放').length,
    ).toBeGreaterThan(0);
  });

  it('渠道账号矩阵：仅展示脱敏凭据占位，不渲染 credential_ref 或任何明文令牌', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道账号矩阵');
    expect(await screen.findByText('夜宵共创微信账号')).toBeTruthy();
    expect(screen.getByTestId('account-credential-masked-acc-active').textContent).toContain(
      '••••••（已脱敏）',
    );
    expect(screen.queryByText(/vault:\/\/secret\/do-not-show/)).toBeNull();
    expect(screen.queryByText(/vault:\/\//)).toBeNull();
    expect(screen.getByText('已撤回账号')).toBeTruthy();
    expect((screen.getByTestId('account-revoke-acc-revoked') as HTMLButtonElement).disabled).toBe(
      true,
    );
    expect(apiMocks.listChannelAccounts).toHaveBeenCalledWith(
      expect.objectContaining({ page: 1, pageSize: 10 }),
    );
  });

  it('渠道账号：登记成功仅提交令牌引用字段且不包含任何明文凭证字段', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道账号矩阵');
    await screen.findByText('夜宵共创微信账号');

    fireEvent.click(screen.getByTestId('account-create-button'));
    expect(await screen.findByText('登记渠道账号', { selector: '.ant-modal-title' })).toBeTruthy();

    fireEvent.mouseDown(screen.getByLabelText('渠道'));
    fireEvent.click(await screen.findByText('微信（wechat） · 内部渠道'));
    fireEvent.change(screen.getByLabelText('账号显示名'), {
      target: { value: '新微信账号' },
    });
    fireEvent.change(screen.getByLabelText('访问令牌引用（access_token_ref，仅引用）'), {
      target: { value: 'vault://channel/wechat/platform/access' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认登记' }));

    await waitFor(() =>
      expect(apiMocks.createChannelAccount).toHaveBeenCalledWith(
        expect.objectContaining({
          channel_code: 'wechat',
          owner_type: 'platform',
          owner_id: '',
          display_name: '新微信账号',
          access_token_ref: 'vault://channel/wechat/platform/access',
        }),
      ),
    );
    const payload = apiMocks.createChannelAccount.mock.calls[0]?.[0] as Record<string, unknown>;
    for (const forbidden of [
      'access_token',
      'refresh_token',
      'secret',
      'app_secret',
      'client_secret',
      'password',
      'credential',
      'openid',
      'open_id',
      'session_key',
      'private_key',
    ]) {
      expect(payload).not.toHaveProperty(forbidden);
    }
  });

  it('渠道账号：编辑绑定信息与撤回授权调用对应接口', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道账号矩阵');
    await screen.findByText('夜宵共创微信账号');

    fireEvent.click(screen.getByTestId('account-edit-acc-active'));
    expect(await screen.findByText('编辑渠道账号 · acc-active')).toBeTruthy();
    expect((screen.getByLabelText('账号显示名') as HTMLInputElement).value).toBe(
      '夜宵共创微信账号',
    );
    fireEvent.change(screen.getByLabelText('账号显示名'), {
      target: { value: '更新后的账号' },
    });
    fireEvent.change(screen.getByLabelText('访问令牌引用（access_token_ref，仅引用）'), {
      target: { value: 'vault://channel/wechat/m-1/access-v2' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存修改' }));
    await waitFor(() =>
      expect(apiMocks.updateChannelAccount).toHaveBeenCalledWith('acc-active', {
        display_name: '更新后的账号',
        access_token_ref: 'vault://channel/wechat/m-1/access-v2',
      }),
    );
  });

  it('渠道账号：撤回授权确认后调用 revokeChannelAccount', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道账号矩阵');
    await screen.findByText('夜宵共创微信账号');

    fireEvent.click(screen.getByTestId('account-revoke-acc-active'));
    expect(await screen.findByText('撤回渠道账号授权 · acc-active')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认撤回' }));
    await waitFor(() => expect(apiMocks.revokeChannelAccount).toHaveBeenCalledWith('acc-active'));
  });

  it('channel.external=false 时渠道账号矩阵提示只读并禁用登记/编辑/撤回', async () => {
    apiMocks.listChannels.mockResolvedValue(DISABLED_CHANNELS);
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('渠道账号矩阵');
    expect(await screen.findByTestId('channel-accounts-readonly-notice')).toBeTruthy();
    await screen.findByText('夜宵共创微信账号');
    expect((screen.getByTestId('account-create-button') as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByTestId('account-edit-acc-active') as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByTestId('account-revoke-acc-active') as HTMLButtonElement).disabled).toBe(
      true,
    );
  });

  it('内容池与授权：展示授权范围、内容池并按城市过滤，非生效授权禁止撤回', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('内容池与授权');
    expect(await screen.findByText('夜宵地图')).toBeTruthy();
    expect(await screen.findByTestId('license-id-lic-1')).toBeTruthy();
    expect(screen.getAllByText('城市内容池').length).toBeGreaterThan(0);
    expect(screen.getAllByText('内部使用').length).toBeGreaterThan(0);
    expect(screen.getAllByText('已过期').length).toBeGreaterThan(0);
    expect((screen.getByTestId('license-revoke-lic-expired') as HTMLButtonElement).disabled).toBe(
      true,
    );
    expect(apiMocks.listContentLicenses).toHaveBeenCalledWith({ page: 1, pageSize: 10 });
    expect(apiMocks.listContentPool).toHaveBeenCalledWith(
      expect.objectContaining({ page: 1, pageSize: 10 }),
    );

    fireEvent.change(screen.getByLabelText('城市 ID 筛选'), { target: { value: 'city-9' } });
    await waitFor(() =>
      expect(apiMocks.listContentPool).toHaveBeenCalledWith(
        expect.objectContaining({ cityId: 'city-9' }),
      ),
    );
  });

  it('内容授权：从内容池新增授权并提交正确范围与被授权方', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('内容池与授权');
    await screen.findByText('夜宵地图');
    fireEvent.click(screen.getByTestId('pool-license-content-1'));
    expect(await screen.findByText('新增内容授权', { selector: '.ant-modal-title' })).toBeTruthy();
    expect((screen.getByLabelText('内容 ID') as HTMLInputElement).value).toBe('content-1');
    fireEvent.change(screen.getByLabelText('被授权方 ID'), {
      target: { value: 'city-1' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认授权' }));
    await waitFor(() =>
      expect(apiMocks.createContentLicense).toHaveBeenCalledWith(
        'content-1',
        expect.objectContaining({
          licensee_type: 'city_operator',
          licensee_id: 'city-1',
          scope: 'city_pool',
        }),
      ),
    );
  });

  it('内容授权：撤回授权确认后调用 revokeContentLicense', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('内容池与授权');
    await screen.findByTestId('license-revoke-lic-1');
    fireEvent.click(screen.getByTestId('license-revoke-lic-1'));
    expect(await screen.findByText('撤回内容授权 · lic-1')).toBeTruthy();
    expect(screen.getByText(/未发布的分发任务将级联撤回/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认撤回' }));
    await waitFor(() =>
      expect(apiMocks.revokeContentLicense).toHaveBeenCalledWith('lic-1'),
    );
  });

  it('分发任务：新建草稿可选择生效账号并提交内容/媒体/授权信息', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    fireEvent.click(screen.getByTestId('distribution-create-button'));
    expect(await screen.findByText('新建分发任务', { selector: '.ant-modal-title' })).toBeTruthy();

    fireEvent.change(screen.getByLabelText('内容 ID'), { target: { value: 'content-1' } });
    fireEvent.mouseDown(screen.getByLabelText('渠道账号'));
    fireEvent.click(await screen.findByText('夜宵共创微信账号 · wechat · 归属 merchant'));
    expect(screen.queryByText('已撤回账号 · wechat · 归属 platform')).toBeNull();
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: 'T19 新任务' } });
    fireEvent.change(screen.getByLabelText('正文 / 文案'), { target: { value: '晚市文案' } });
    fireEvent.change(screen.getByLabelText('媒体 URL（每行一个或用逗号分隔，可选）'), {
      target: { value: 'https://cdn.example.com/1.jpg\nhttps://cdn.example.com/2.jpg' },
    });
    fireEvent.click(screen.getByRole('button', { name: '创建草稿' }));

    await waitFor(() =>
      expect(apiMocks.createDistributionTask).toHaveBeenCalledWith(
        expect.objectContaining({
          content_id: 'content-1',
          channel_account_id: 'acc-active',
          title: 'T19 新任务',
          body: '晚市文案',
          media_urls: [
            'https://cdn.example.com/1.jpg',
            'https://cdn.example.com/2.jpg',
          ],
        }),
      ),
    );
    await waitFor(() =>
      expect(apiMocks.listAdminDistributionTasks).toHaveBeenCalledWith(
        expect.objectContaining({ page: 1, status: 'draft' }),
      ),
    );
  });

  it('分发任务：草稿编辑提交标题/正文/媒体列表，保存后调用 updateDistributionTask', async () => {
    apiMocks.listAdminDistributionTasks.mockResolvedValue(
      pageOf([task({ id: 'dt-draft', status: 'draft', title: '草稿标题', body: '草稿正文' })]),
    );
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-edit-dt-draft'));
    expect(await screen.findByText('编辑分发任务 · dt-draft')).toBeTruthy();
    expect((screen.getByLabelText('标题') as HTMLInputElement).value).toBe('草稿标题');
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: '修改后的标题' } });
    fireEvent.change(screen.getByLabelText('媒体 URL（每行一个或用逗号分隔，可选）'), {
      target: { value: 'https://cdn.example.com/3.jpg' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存修改' }));
    await waitFor(() =>
      expect(apiMocks.updateDistributionTask).toHaveBeenCalledWith(
        'dt-draft',
        expect.objectContaining({
          title: '修改后的标题',
          body: '草稿正文',
          media_urls: ['https://cdn.example.com/3.jpg'],
        }),
      ),
    );
  });

  it('分发任务：失败任务重试按钮调用 submitDistributionTask 重新进入审核', async () => {
    apiMocks.listAdminDistributionTasks.mockResolvedValue(
      pageOf([
        task({ id: 'dt-failed', status: 'failed', error_message: '渠道接口超时' }),
      ]),
    );
    renderPage();
    const retryButton = await screen.findByTestId('distribution-retry-dt-failed');
    expect(screen.getByText(/失败原因：渠道接口超时/)).toBeTruthy();
    fireEvent.click(retryButton);
    await waitFor(() =>
      expect(apiMocks.submitDistributionTask).toHaveBeenCalledWith('dt-failed'),
    );
    await waitFor(() =>
      expect(apiMocks.listAdminDistributionTasks).toHaveBeenCalledWith(
        expect.objectContaining({ status: 'pending_review', page: 1 }),
      ),
    );
  });

  it('分发任务：撤回确认后调用 withdrawDistributionTask', async () => {
    apiMocks.listAdminDistributionTasks.mockResolvedValue(
      pageOf([task({ id: 'dt-ready', status: 'ready' })]),
    );
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-withdraw-dt-ready'));
    expect(await screen.findByText('撤回分发任务 · dt-ready')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认撤回' }));
    await waitFor(() =>
      expect(apiMocks.withdrawDistributionTask).toHaveBeenCalledWith('dt-ready'),
    );
  });

  it('人工发布回填：校验发布 ID/链接/JSON 后提交 publish_ref、publish_url 与 result', async () => {
    apiMocks.listAdminDistributionTasks.mockResolvedValue(
      pageOf([task({ id: 'dt-ready', status: 'ready' })]),
    );
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-manual-publish-dt-ready'));
    expect(await screen.findByText('人工发布结果回填 · dt-ready')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '确认回填' }));
    await waitFor(() => expect(screen.getByText('请填写渠道侧发布 ID')).toBeTruthy(), {
      timeout: 5000,
      interval: 50,
    });
    await waitFor(() => expect(screen.getByText('请填写发布链接')).toBeTruthy(), {
      timeout: 5000,
      interval: 50,
    });
    expect(apiMocks.manualPublishDistributionTask).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('渠道侧发布 ID（publish_ref）'), {
      target: { value: 'note-1' },
    });
    fireEvent.change(screen.getByLabelText('发布链接（publish_url）'), {
      target: { value: 'not-a-url' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认回填' }));
    await waitFor(
      () => expect(screen.getByText('发布链接须为有效 URL（包含 ://）')).toBeTruthy(),
      { timeout: 5000, interval: 50 },
    );
    await waitFor(() => expect(screen.queryByText('请填写渠道侧发布 ID')).toBeNull(), {
      timeout: 5000,
      interval: 50,
    });

    fireEvent.change(screen.getByLabelText('发布链接（publish_url）'), {
      target: { value: 'https://example.com/p/1' },
    });
    fireEvent.change(screen.getByLabelText('发布结果（result，可选 JSON 对象）'), {
      target: { value: '{bad json' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认回填' }));
    await waitFor(() => expect(screen.getByText('请输入合法的 JSON 对象')).toBeTruthy(), {
      timeout: 5000,
      interval: 50,
    });
    await waitFor(
      () => expect(screen.queryByText('发布链接须为有效 URL（包含 ://）')).toBeNull(),
      { timeout: 5000, interval: 50 },
    );
    expect(apiMocks.manualPublishDistributionTask).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('发布结果（result，可选 JSON 对象）'), {
      target: { value: '{"operator":"ops"}' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认回填' }));
    await waitFor(
      () => expect(screen.queryByText('请输入合法的 JSON 对象')).toBeNull(),
      { timeout: 5000, interval: 50 },
    );
    await waitFor(() =>
      expect(apiMocks.manualPublishDistributionTask).toHaveBeenCalledWith(
        'dt-ready',
        expect.objectContaining({
          publish_ref: 'note-1',
          publish_url: 'https://example.com/p/1',
          result: { operator: 'ops' },
        }),
      ),
    );
  });

  it('AC-03 全流程：审核通过 → 待发布 → 人工发布回填 → 已发布界面操作', async () => {
    let currentTasks: TaskRecord[] = [
      task({
        id: 'dt-flow',
        status: 'pending_review',
        channel_code: 'wechat',
        title: '人工发布流程任务',
      }),
    ];
    apiMocks.listAdminDistributionTasks.mockImplementation(
      async (params?: { status?: string }) =>
        pageOf(
          params?.status
            ? currentTasks.filter((item) => item.status === params.status)
            : currentTasks,
        ),
    );
    apiMocks.approveAdminDistributionTask.mockImplementation(async () => {
      currentTasks = [{ ...currentTasks[0]!, status: 'ready', reviewed_by: 'u-admin' }];
      return currentTasks[0];
    });
    apiMocks.manualPublishDistributionTask.mockImplementation(
      async (_id: string, input: { publish_ref: string; publish_url: string }) => {
        currentTasks = [
          {
            ...currentTasks[0]!,
            status: 'published',
            publish_ref: input.publish_ref,
            publish_url: input.publish_url,
          },
        ];
        return currentTasks[0];
      },
    );

    renderPage();
    expect(await screen.findByText('人工发布流程任务')).toBeTruthy();

    fireEvent.click(screen.getByTestId('distribution-approve-dt-flow'));
    expect(await screen.findByText('审核通过分发任务 · dt-flow')).toBeTruthy();
    expect(screen.getByText(/无官方内容发布 API/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认通过' }));

    const manualButton = await screen.findByTestId('distribution-manual-publish-dt-flow');
    fireEvent.click(manualButton);
    expect(await screen.findByText('人工发布结果回填 · dt-flow')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('渠道侧发布 ID（publish_ref）'), {
      target: { value: 'wx-note-001' },
    });
    fireEvent.change(screen.getByLabelText('发布链接（publish_url）'), {
      target: { value: 'https://example.com/wx/1' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认回填' }));

    await waitFor(() =>
      expect(apiMocks.manualPublishDistributionTask).toHaveBeenCalledWith(
        'dt-flow',
        expect.objectContaining({
          publish_ref: 'wx-note-001',
          publish_url: 'https://example.com/wx/1',
        }),
      ),
    );
    expect(await screen.findByText('已发布')).toBeTruthy();
    await waitFor(() =>
      expect(apiMocks.listAdminDistributionTasks).toHaveBeenLastCalledWith({
        page: 1,
        pageSize: 10,
        status: 'published',
      }),
    );
    await waitFor(() =>
      expect(screen.queryByTestId('distribution-manual-publish-dt-flow')).toBeNull(),
    );
  });

  it('详情与归因：available=false 时展示缺失说明且不编造计数', async () => {
    renderPage();
    await screen.findByText('周末活动分发');
    await openTab('分发任务');
    fireEvent.click(screen.getByTestId('distribution-detail-dt-published'));
    expect(await screen.findByText('分发任务详情 · dt-published')).toBeTruthy();
    expect(await screen.findByTestId('distribution-attribution-unavailable')).toBeTruthy();
    expect(screen.getByText('暂无可用归因事件数据')).toBeTruthy();
    expect(screen.queryByTestId('attribution-views')).toBeNull();
    expect(apiMocks.getDistributionTask).toHaveBeenCalledWith('dt-published');
    expect(apiMocks.getDistributionTaskAttribution).toHaveBeenCalledWith('dt-published');
  });

  it('详情与归因：available=true 时展示曝光/点击/订单/交易额（分转元）', async () => {
    apiMocks.getDistributionTask.mockResolvedValue(
      task({
        id: 'dt-published',
        status: 'published',
        title: '已发布内容',
        publish_ref: 'note-1',
        publish_url: 'https://example.com/posts/1',
      }),
    );
    apiMocks.getDistributionTaskAttribution.mockResolvedValue({
      task_id: 'dt-published',
      publish_url: 'https://example.com/posts/1',
      views: 120,
      clicks: 30,
      bookings: 4,
      gmv_fen: 12345,
      available: true,
      note: '按分享事件汇总',
      updated_at: '2026-12-22T10:00:00Z',
    });
    renderPage();
    await screen.findByText('周末活动分发');
    fireEvent.click(screen.getByTestId('distribution-detail-dt-published'));
    expect(await screen.findByTestId('distribution-attribution-available')).toBeTruthy();
    expect(screen.getByTestId('attribution-views').textContent).toContain('120');
    expect(screen.getByTestId('attribution-clicks').textContent).toContain('30');
    expect(screen.getByTestId('attribution-bookings').textContent).toContain('4');
    expect(screen.getByTestId('attribution-gmv').textContent).toContain('¥123.45');
    expect(screen.getByText(/按分享事件汇总/)).toBeTruthy();
  });

  it('channel.external=false 时外部渠道任务提示只读并禁用写操作，内部渠道不受影响', async () => {
    apiMocks.listChannels.mockResolvedValue(DISABLED_CHANNELS);
    apiMocks.listAdminDistributionTasks.mockResolvedValue(
      pageOf([
        task({ id: 'dt-external', status: 'pending_review', channel_code: 'douyin' }),
        task({ id: 'dt-internal', status: 'pending_review', channel_code: 'mock' }),
      ]),
    );
    renderPage();
    expect(await screen.findByTestId('distribution-external-disabled-notice')).toBeTruthy();
    await screen.findByTestId('distribution-approve-dt-external');
    await waitFor(() =>
      expect((screen.getByTestId('distribution-approve-dt-external') as HTMLButtonElement).disabled).toBe(
        true,
      ),
    );
    expect((screen.getByTestId('distribution-reject-dt-external') as HTMLButtonElement).disabled).toBe(
      true,
    );
    expect((screen.getByTestId('distribution-withdraw-dt-external') as HTMLButtonElement).disabled).toBe(
      true,
    );
    expect((screen.getByTestId('distribution-detail-dt-external') as HTMLButtonElement).disabled).toBe(
      false,
    );
    expect((screen.getByTestId('distribution-approve-dt-internal') as HTMLButtonElement).disabled).toBe(
      false,
    );
  });

  it('任务审核失败时在弹窗内展示 FEATURE_DISABLED 开关说明', async () => {
    apiMocks.approveAdminDistributionTask.mockRejectedValue(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        details: { feature_key: 'channel.external' },
      }),
    );
    renderPage();
    fireEvent.click(await screen.findByTestId('distribution-approve-dt-pending'));
    fireEvent.click(await screen.findByRole('button', { name: '确认通过' }));
    expect(await screen.findByTestId('capability-feature-disabled')).toBeTruthy();
    expect(screen.getByText('功能开关：channel.external')).toBeTruthy();
  });
});
