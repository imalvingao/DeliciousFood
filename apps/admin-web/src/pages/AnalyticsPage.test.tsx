// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import AnalyticsPage from './AnalyticsPage';

const apiMocks = vi.hoisted(() => ({
  fetchAdminAnalyticsOverview: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <AnalyticsPage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('AnalyticsPage 数据统计总览', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    cleanup();
  });

  it('展示指标与维度拆解；分母为 0 的指标显示“—”并附说明，不出现 NaN', async () => {
    apiMocks.fetchAdminAnalyticsOverview.mockResolvedValue({
      metrics: [
        { key: 'orders', label: '订单数', value: 12, unit: 'count' },
        { key: 'cancel_rate', label: '取消率', value: null, unit: 'ratio', note: '当日无订单' },
      ],
      dimensions: {
        city: [{ city_id: 'c-1', gmv_fen: 660 }],
        merchant: [],
      },
      generated_at: '2026-12-22T10:00:00Z',
    });
    renderPage();
    expect(await screen.findByTestId('analytics-page')).toBeTruthy();
    expect(await screen.findByTestId('metric-orders')).toBeTruthy();
    expect(screen.getByTestId('metric-orders').textContent).toContain('12');

    const missing = screen.getByTestId('metric-cancel_rate');
    const missingText = missing.textContent ?? '';
    expect(missingText).toContain('—');
    expect(missingText).toContain('当日无订单');
    expect(missingText).toContain('分母为 0 的指标显示“—”，不展示 NaN');
    expect(missingText.replace('分母为 0 的指标显示“—”，不展示 NaN', '')).not.toMatch(
      /NaN|Infinity/,
    );

    expect(screen.getByTestId('analytics-dimension-city')).toBeTruthy();
    expect(screen.getByTestId('analytics-dimension-merchant')).toBeTruthy();
    expect(screen.getByTestId('analytics-dimension-city').textContent).toContain('c-1');
    expect(screen.getByText(/数据生成时间/)).toBeTruthy();
  });

  it('维度为空时展示空数据说明', async () => {
    apiMocks.fetchAdminAnalyticsOverview.mockResolvedValue({
      metrics: [],
      dimensions: {},
      generated_at: '2026-12-22T10:00:00Z',
    });
    renderPage();
    expect(await screen.findByTestId('analytics-dimensions-empty')).toBeTruthy();
    expect(screen.getByTestId('metric-empty')).toBeTruthy();
  });

  it('数据分析接口 NOT_IMPLEMENTED 时展示信息提示', async () => {
    apiMocks.fetchAdminAnalyticsOverview.mockRejectedValue(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501 }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-not-implemented')).toBeTruthy();
    expect(screen.getByText('数据分析接口尚未接入')).toBeTruthy();
    expect(screen.queryByTestId('api-error-alert')).toBeNull();
    expect(screen.queryByTestId('metric-empty')).toBeNull();
  });

  it('数据分析接口 FEATURE_DISABLED 时展示功能开关关闭说明', async () => {
    apiMocks.fetchAdminAnalyticsOverview.mockRejectedValue(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        details: { feature_key: 'analytics.overview' },
      }),
    );
    renderPage();
    expect(await screen.findByTestId('capability-feature-disabled')).toBeTruthy();
    expect(screen.getByText('功能开关：analytics.overview')).toBeTruthy();
  });
});
