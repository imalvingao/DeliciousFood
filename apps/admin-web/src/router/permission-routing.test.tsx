// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { MemoryRouter } from 'react-router-dom';
import { ApiError } from 'api-client';
import { AuthProvider } from '@/lib/auth-context';
import { ADMIN_TOKEN_STORAGE_KEY } from '@/lib/auth';
import AppRoutes from '@/router';

const apiMocks = vi.hoisted(() => ({
  API_BASE_URL: '/api',
  fetchHealth: vi.fn(),
  fetchReadyz: vi.fn(),
  loginWithPassword: vi.fn(),
  fetchAuthMe: vi.fn(),
  logoutSession: vi.fn(),
  listCities: vi.fn(),
  createCity: vi.fn(),
  updateCity: vi.fn(),
  listMerchants: vi.fn(),
  createMerchant: vi.fn(),
  updateMerchant: vi.fn(),
  bindMerchantAgent: vi.fn(),
  transferMerchantCity: vi.fn(),
  listAgents: vi.fn(),
  createAgent: vi.fn(),
  updateAgent: vi.fn(),
  grantAgentCity: vi.fn(),
  revokeAgentCity: vi.fn(),
  listRoleGrants: vi.fn(),
  createRoleGrant: vi.fn(),
  revokeRoleGrant: vi.fn(),
  listUsers: vi.fn(),
  freezeUser: vi.fn(),
  unfreezeUser: vi.fn(),
  grantUserRole: vi.fn(),
  listFeatureFlags: vi.fn(),
  putFeatureFlag: vi.fn(),
  killFeatureFlag: vi.fn(),
  listFeatureFlagHistory: vi.fn(),
  rollbackFeatureFlag: vi.fn(),
  listPilotWhitelist: vi.fn(),
  addPilotWhitelist: vi.fn(),
  removePilotWhitelist: vi.fn(),
  listAuditLogs: vi.fn(),
  fetchAdminDashboard: vi.fn(),
  fetchAdminAnalyticsOverview: vi.fn(),
  fetchAgentDashboard: vi.fn(),
  fetchMerchantDashboard: vi.fn(),
  listAdminContents: vi.fn(),
  reviewAdminContent: vi.fn(),
  listModerationCases: vi.fn(),
  resolveModerationCase: vi.fn(),
  decideModerationAppeal: vi.fn(),
  listReconcileCases: vi.fn(),
  resolveReconcileCase: vi.fn(),
  listAiAdvice: vi.fn(),
  getAiAdvice: vi.fn(),
  fetchAiStatus: vi.fn(),
  approveAiAdvice: vi.fn(),
  rejectAiAdvice: vi.fn(),
  feedbackAiAdvice: vi.fn(),
  createAiAdvice: vi.fn(),
  listAdminKnowledgeEntries: vi.fn(),
  createKnowledgeEntry: vi.fn(),
  reviewKnowledgeEntry: vi.fn(),
  publishKnowledgeEntry: vi.fn(),
  archiveKnowledgeEntry: vi.fn(),
  listAdminDistributionTasks: vi.fn(),
  approveAdminDistributionTask: vi.fn(),
  rejectAdminDistributionTask: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const PLATFORM_ADMIN_ME = {
  user: { id: 'u-platform', nickname: '平台运营', status: 'active' },
  roles: ['platform_admin'],
  merchant_context: null,
};
const MERCHANT_OWNER_ME = {
  user: { id: 'u-merchant', nickname: '商户老板', status: 'active' },
  roles: ['merchant_owner'],
  merchant_context: { merchant_id: 'm-1', merchant_name: '示例商户', city_id: 'c-1' },
};

function renderApp(initialPath: string) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <MemoryRouter initialEntries={[initialPath]}>
            <AuthProvider>
              <AppRoutes />
            </AuthProvider>
          </MemoryRouter>
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('admin-web 登录、会话保持与权限路由（组件集成）', () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.clearAllMocks();
    apiMocks.fetchHealth.mockResolvedValue({ status: 'ok' });
    apiMocks.fetchReadyz.mockResolvedValue({ status: 'ok' });
    apiMocks.fetchAuthMe.mockResolvedValue(PLATFORM_ADMIN_ME);
    apiMocks.loginWithPassword.mockResolvedValue({
      access_token: 'admin-token-1',
      expires_at: '2026-12-23T00:00:00Z',
      user: PLATFORM_ADMIN_ME.user,
      roles: PLATFORM_ADMIN_ME.roles,
      merchant_context: null,
    });
    apiMocks.logoutSession.mockResolvedValue(undefined);
    apiMocks.listCities.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
    apiMocks.listFeatureFlags.mockResolvedValue([]);
    apiMocks.listFeatureFlagHistory.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
    apiMocks.listPilotWhitelist.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
    apiMocks.listAuditLogs.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
    apiMocks.fetchAdminDashboard.mockResolvedValue({
      metrics: [],
      series: [],
      generated_at: '2026-12-22T10:00:00Z',
    });
    apiMocks.fetchMerchantDashboard.mockResolvedValue({
      metrics: [],
      session_trend: [],
      generated_at: '2026-12-22T10:00:00Z',
    });
    apiMocks.fetchAgentDashboard.mockResolvedValue({
      agent: { id: 'a-1', name: '示例代理', status: 'active' },
      merchant_count: 0,
    });
    apiMocks.listModerationCases.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
    apiMocks.listAdminContents.mockResolvedValue({ items: [], page: 1, page_size: 10, total: 0 });
  });

  afterEach(() => {
    cleanup();
  });

  it('未登录访问受保护路由被重定向到登录页；空表单触发必填校验', async () => {
    renderApp('/feature-flags');
    expect(await screen.findByLabelText('账号')).toBeTruthy();
    expect(screen.getByLabelText('密码')).toBeTruthy();
    expect(apiMocks.fetchAuthMe).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '登录' }));
    expect(await screen.findByText('请输入账号')).toBeTruthy();
    expect(await screen.findByText('请输入密码')).toBeTruthy();
    expect(apiMocks.loginWithPassword).not.toHaveBeenCalled();
  });

  it('登录成功写入令牌、经 /auth/me 进入布局并跳转原目标；退出登录清理会话', async () => {
    renderApp('/dashboard');
    await screen.findByLabelText('账号');
    fireEvent.change(screen.getByLabelText('账号'), { target: { value: 'TEST_platform_admin' } });
    fireEvent.change(screen.getByLabelText('密码'), { target: { value: 'secret-pass' } });
    fireEvent.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(apiMocks.loginWithPassword).toHaveBeenCalledWith({
        username: 'TEST_platform_admin',
        password: 'secret-pass',
      });
    });
    expect(await screen.findByTestId('admin-layout')).toBeTruthy();
    expect(window.localStorage.getItem(ADMIN_TOKEN_STORAGE_KEY)).toBe('admin-token-1');
    expect(apiMocks.fetchAuthMe).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('nav-dashboard')).toBeTruthy();
    expect(screen.getByTestId('nav-feature-flags')).toBeTruthy();
    expect(screen.getByTestId('nav-audit-logs')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '退出登录' }));
    await waitFor(() => expect(apiMocks.logoutSession).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByTestId('admin-layout')).toBeNull());
    expect(window.localStorage.getItem(ADMIN_TOKEN_STORAGE_KEY)).toBeNull();
    expect(await screen.findByLabelText('账号')).toBeTruthy();
  });

  it('刷新后依据 localStorage 令牌恢复会话（平台管理员可见全部管理菜单）', async () => {
    window.localStorage.setItem(ADMIN_TOKEN_STORAGE_KEY, 'persisted-token');
    renderApp('/cities');

    expect(await screen.findByTestId('admin-layout')).toBeTruthy();
    expect(apiMocks.fetchAuthMe).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(apiMocks.listCities).toHaveBeenCalled());
    expect(screen.getByTestId('nav-cities')).toBeTruthy();
    expect(screen.getByTestId('nav-merchants')).toBeTruthy();
    expect(screen.getByTestId('nav-agents')).toBeTruthy();
    expect(screen.getByTestId('nav-role-grants')).toBeTruthy();
    expect(screen.getByTestId('nav-users')).toBeTruthy();
    expect(screen.getByTestId('nav-feature-flags')).toBeTruthy();
    expect(screen.getByTestId('nav-audit-logs')).toBeTruthy();
  });

  it('商户老板菜单隐藏平台管理项，直接访问 /feature-flags 显示 403 FORBIDDEN 且不发请求', async () => {
    window.localStorage.setItem(ADMIN_TOKEN_STORAGE_KEY, 'merchant-token');
    apiMocks.fetchAuthMe.mockResolvedValue(MERCHANT_OWNER_ME);
    renderApp('/dashboard');

    expect(await screen.findByTestId('admin-layout')).toBeTruthy();
    expect(screen.getByTestId('nav-dashboard')).toBeTruthy();
    expect(screen.queryByTestId('nav-feature-flags')).toBeNull();
    expect(screen.queryByTestId('nav-audit-logs')).toBeNull();
    expect(screen.queryByTestId('nav-cities')).toBeNull();
    expect(screen.queryByTestId('nav-merchants')).toBeNull();
    expect(screen.queryByTestId('nav-role-grants')).toBeNull();

    cleanup();
    renderApp('/feature-flags');
    expect(await screen.findByTestId('forbidden-page')).toBeTruthy();
    expect(screen.getByText('FORBIDDEN')).toBeTruthy();
    expect(screen.getByText(/当前账号角色无权访问\s*\/feature-flags/)).toBeTruthy();
    expect(apiMocks.listFeatureFlags).not.toHaveBeenCalled();
    expect(screen.queryByTestId('nav-feature-flags')).toBeNull();
  });

  it('令牌失效（/auth/me 返回 UNAUTHENTICATED）时清除本地令牌并回到登录页', async () => {
    window.localStorage.setItem(ADMIN_TOKEN_STORAGE_KEY, 'expired-token');
    apiMocks.fetchAuthMe.mockRejectedValue(new ApiError({ code: 'UNAUTHENTICATED', status: 401 }));
    renderApp('/dashboard');

    expect(await screen.findByLabelText('账号')).toBeTruthy();
    await waitFor(() => expect(window.localStorage.getItem(ADMIN_TOKEN_STORAGE_KEY)).toBeNull());
    expect(screen.queryByTestId('admin-layout')).toBeNull();
  });
});
