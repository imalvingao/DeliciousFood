// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import AgentDashboardPanel from './AgentDashboardPanel';

const authState = vi.hoisted(() => ({ roles: ['city_agent'] as string[] }));

vi.mock('@/lib/auth-context', () => ({
  useAuth: () => ({ roles: authState.roles }),
}));

const apiMocks = vi.hoisted(() => ({
  fetchAgentDashboard: vi.fn(),
  listFeatureFlags: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const DASHBOARD = {
  agent: { id: 'agent-1', name: '示例代理', status: 'active' },
  cities: [{ id: 'city-1', code: 'C001', name: '示例城市', timezone: 'Asia/Shanghai', status: 'active' }],
  merchant_count: 3,
  active_merchant_count: 2,
  pending_leads: 1,
  open_tickets: 4,
  revenue_summary: { pending_fen: 660, confirmed_fen: 1320, settled_fen: 0 },
  leads_by_stage: { lead: 2, onboarding: 1 },
  training_by_status: { pending: 1, completed: 2 },
};

function renderPanel() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <AgentDashboardPanel />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('AgentDashboardPanel 代理看板', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authState.roles = ['city_agent'];
    apiMocks.fetchAgentDashboard.mockResolvedValue(DASHBOARD);
    apiMocks.listFeatureFlags.mockResolvedValue([]);
  });

  afterEach(() => {
    cleanup();
  });

  it('城市代理角色直接读取 /agent/dashboard 并展示指标、金额（元）与分布', async () => {
    renderPanel();
    expect(await screen.findByText('代理看板 · 示例代理')).toBeTruthy();
    expect(screen.getByTestId('agent-dashboard-panel')).toBeTruthy();
    expect(screen.getByText('示例城市（C001）')).toBeTruthy();
    expect(screen.getByText('3')).toBeTruthy();
    expect(screen.getByText('2')).toBeTruthy();
    expect(screen.getByText('6.60 元')).toBeTruthy();
    expect(screen.getByText('13.20 元')).toBeTruthy();
    expect(screen.getByText('0.00 元')).toBeTruthy();
    expect(screen.getByTestId('leads-stage-lead').textContent).toContain('2');
    expect(screen.getByTestId('training-status-pending').textContent).toContain('1');
    expect(apiMocks.fetchAgentDashboard).toHaveBeenCalledTimes(1);
    expect(apiMocks.listFeatureFlags).not.toHaveBeenCalled();
  });

  it('平台管理员在 city_agent.enabled=false 时展示关闭提示且不请求看板', async () => {
    authState.roles = ['platform_admin'];
    apiMocks.listFeatureFlags.mockResolvedValue([
      { feature_key: 'city_agent.enabled', scope_type: 'global', enabled: false },
    ]);
    renderPanel();
    expect(await screen.findByTestId('agent-dashboard-disabled')).toBeTruthy();
    expect(screen.getByText('城市代理功能未开启')).toBeTruthy();
    expect(apiMocks.listFeatureFlags).toHaveBeenCalledWith({ scopeType: 'global' });
    expect(apiMocks.fetchAgentDashboard).not.toHaveBeenCalled();
  });

  it('平台管理员在 city_agent.enabled=true 时加载并展示看板', async () => {
    authState.roles = ['platform_admin'];
    apiMocks.listFeatureFlags.mockResolvedValue([
      { feature_key: 'city_agent.enabled', scope_type: 'global', enabled: true },
    ]);
    renderPanel();
    expect(await screen.findByText('代理看板 · 示例代理')).toBeTruthy();
    expect(screen.getByTestId('agent-dashboard-panel')).toBeTruthy();
    expect(apiMocks.fetchAgentDashboard).toHaveBeenCalledTimes(1);
  });

  it('城市代理后端返回 FEATURE_DISABLED 时降级为关闭提示', async () => {
    apiMocks.fetchAgentDashboard.mockRejectedValue(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'city agent disabled' }),
    );
    renderPanel();
    expect(await screen.findByTestId('agent-dashboard-disabled')).toBeTruthy();
    expect(screen.getByText('城市代理功能未开启')).toBeTruthy();
  });

  it('无城市运营/代理角色时不渲染也不发请求', async () => {
    authState.roles = ['merchant_owner'];
    renderPanel();
    await waitFor(() => expect(apiMocks.fetchAgentDashboard).not.toHaveBeenCalled());
    expect(apiMocks.listFeatureFlags).not.toHaveBeenCalled();
    expect(screen.queryByTestId('agent-dashboard-panel')).toBeNull();
    expect(screen.queryByTestId('agent-dashboard-disabled')).toBeNull();
  });
});
