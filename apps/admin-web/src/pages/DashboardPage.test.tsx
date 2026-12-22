// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import DashboardPage from './Dashboard';

const apiMocks = vi.hoisted(() => ({
  API_BASE_URL: '/api',
  fetchAdminDashboard: vi.fn(),
  fetchAgentDashboard: vi.fn(),
  fetchMerchantDashboard: vi.fn(),
  fetchHealth: vi.fn(),
  fetchReadyz: vi.fn(),
  listCities: vi.fn(),
  listFeatureFlags: vi.fn(),
}));

const authMock = vi.hoisted(() => ({
  roles: ['platform_admin'] as string[],
}));

vi.mock('@/lib/api', () => apiMocks);
vi.mock('@/lib/auth-context', () => ({
  useAuth: () => ({ roles: authMock.roles }),
}));

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <DashboardPage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('Dashboard 运营总览（按角色看板 / 指标口径 / 未接入降级）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    authMock.roles = ['platform_admin'];
    apiMocks.fetchHealth.mockResolvedValue({ status: 'ok' });
    apiMocks.fetchReadyz.mockResolvedValue({ status: 'ok' });
    apiMocks.listFeatureFlags.mockResolvedValue([]);
    apiMocks.listCities.mockResolvedValue({
      items: [{ id: 'c-1', name: '测试城市', code: 'CITY001' }],
      page: 1,
      page_size: 100,
      total: 1,
    });
    apiMocks.fetchAdminDashboard.mockResolvedValue({
      metrics: [
        { key: 'gmv', label: '成交额', value: 123400, unit: 'fen', delta_bp: 120 },
        {
          key: 'conversion_rate',
          label: '核销率',
          value: null,
          unit: 'ratio',
          note: '当日无有效订单，分母为 0',
        },
      ],
      series: [{ date: '2026-12-01', gmv_fen: 660 }],
      generated_at: '2026-12-22T10:00:00Z',
    });
    apiMocks.fetchAgentDashboard.mockResolvedValue({
      agent: { id: 'a-1', name: '示例代理', status: 'active' },
      cities: [{ id: 'c-1', name: '测试城市', code: 'CITY001' }],
      merchant_count: 3,
      active_merchant_count: 2,
      pending_leads: 1,
      open_tickets: 0,
      revenue_summary: { pending_fen: 1234, confirmed_fen: 5678, settled_fen: 100 },
    });
    apiMocks.fetchMerchantDashboard.mockResolvedValue({
      metrics: [],
      session_trend: [{ date: '2026-12-01', sessions: 5 }],
      generated_at: '2026-12-22T10:00:00Z',
    });
  });

  afterEach(() => {
    cleanup();
  });

  it('平台管理员：展示平台看板指标、分母为 0 显示“—”且无 NaN、日期筛选触发查询', async () => {
    renderPage();
    expect(await screen.findByTestId('platform-dashboard')).toBeTruthy();
    expect(await screen.findByTestId('metric-gmv')).toBeTruthy();
    expect(screen.getByTestId('metric-gmv').textContent).toContain('1,234.00');
    expect(screen.getByTestId('metric-gmv').textContent).toContain('元');
    expect(screen.getByTestId('metric-gmv').textContent).toContain('环比 +1.2%');

    const missingCard = screen.getByTestId('metric-conversion_rate');
    const missingText = missingCard.textContent ?? '';
    expect(missingText).toContain('—');
    expect(missingText).toContain('当日无有效订单，分母为 0');
    expect(missingText).toContain('分母为 0 的指标显示“—”，不展示 NaN');
    expect(missingText.replace('分母为 0 的指标显示“—”，不展示 NaN', '')).not.toMatch(
      /NaN|Infinity/,
    );

    expect(screen.getByText('2026-12-01')).toBeTruthy();
    expect(await screen.findByTestId('healthz-card')).toBeTruthy();
    expect(await screen.findByTestId('readyz-card')).toBeTruthy();
    expect(screen.getAllByText('服务正常').length).toBeGreaterThan(0);

    fireEvent.change(screen.getByLabelText('开始日期'), { target: { value: '2026-12-01' } });
    fireEvent.change(screen.getByLabelText('结束日期'), { target: { value: '2026-12-07' } });
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() =>
      expect(apiMocks.fetchAdminDashboard).toHaveBeenLastCalledWith({
        from: new Date('2026-12-01T00:00:00').toISOString(),
        to: new Date('2026-12-07T23:59:59').toISOString(),
        cityId: undefined,
      }),
    );
  });

  it('平台看板接口 NOT_IMPLEMENTED 时展示信息提示且不编造指标', async () => {
    apiMocks.fetchAdminDashboard.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', message: 'not implemented', status: 501 }),
    );
    renderPage();
    expect(await screen.findByTestId('platform-dashboard')).toBeTruthy();
    expect(await screen.findByTestId('capability-not-implemented')).toBeTruthy();
    expect(screen.getByText('看板聚合接口尚未接入')).toBeTruthy();
    expect(screen.queryByTestId('metric-gmv')).toBeNull();
    expect(screen.queryByTestId('api-error-alert')).toBeNull();
    // 探针卡片仍正常展示
    expect(await screen.findByTestId('healthz-card')).toBeTruthy();
  });

  it('城市运营/代理：调用 /v1/agent/dashboard 展示代理概览与收益', async () => {
    authMock.roles = ['city_operator'];
    renderPage();
    expect(await screen.findByTestId('agent-dashboard')).toBeTruthy();
    expect(await screen.findByText(/示例代理/)).toBeTruthy();
    expect(screen.getByText(/测试城市/)).toBeTruthy();
    const agentPanel = screen.getByTestId('agent-dashboard');
    expect(agentPanel.textContent).toContain('12.34');
    expect(agentPanel.textContent).toContain('56.78');
    expect(apiMocks.fetchAgentDashboard).toHaveBeenCalledTimes(1);
    expect(apiMocks.fetchAdminDashboard).not.toHaveBeenCalled();
  });

  it('商户角色：调用 /v1/merchant/dashboard 展示空指标说明与场次趋势', async () => {
    authMock.roles = ['merchant_owner'];
    renderPage();
    expect(await screen.findByTestId('merchant-dashboard')).toBeTruthy();
    expect(await screen.findByText('暂无指标数据')).toBeTruthy();
    expect(screen.getByText('场次趋势')).toBeTruthy();
    expect(screen.getByText('2026-12-01')).toBeTruthy();
    expect(apiMocks.fetchMerchantDashboard).toHaveBeenCalledWith({ from: undefined, to: undefined });
    expect(apiMocks.fetchAdminDashboard).not.toHaveBeenCalled();
  });

  it('无后台看板角色时展示提示', async () => {
    authMock.roles = [];
    renderPage();
    expect(await screen.findByText('当前角色暂无可用看板')).toBeTruthy();
    expect(screen.queryByTestId('platform-dashboard')).toBeNull();
    expect(screen.queryByTestId('agent-dashboard')).toBeNull();
    expect(screen.queryByTestId('merchant-dashboard')).toBeNull();
  });
});
