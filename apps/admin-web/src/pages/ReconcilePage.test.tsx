// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import ReconcilePage from './ReconcilePage';
import { expectValidationText } from '@/test/expectValidationText';

const apiMocks = vi.hoisted(() => ({
  listReconcileCases: vi.fn(),
  resolveReconcileCase: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CASES = [
  {
    id: 'rc-late',
    type: 'late_callback',
    status: 'open',
    provider: 'wechat',
    payment_id: 'pay-1',
    booking_id: 'bk-1',
    expected_amount_fen: 660,
    actual_amount_fen: 600,
    resolution: '',
    resolved_by: '',
    resolved_at: null,
    created_at: '2026-12-20T10:00:00Z',
  },
  {
    id: 'rc-amount',
    type: 'amount_mismatch',
    status: 'open',
    provider: 'alipay',
    payment_id: 'pay-2',
    booking_id: 'bk-2',
    expected_amount_fen: 1000,
    actual_amount_fen: 900,
    resolution: '',
    resolved_by: '',
    resolved_at: null,
    created_at: '2026-12-20T11:00:00Z',
  },
  {
    id: 'rc-orphan',
    type: 'orphan_callback',
    status: 'open',
    provider: 'wechat',
    payment_id: null,
    booking_id: null,
    expected_amount_fen: null,
    actual_amount_fen: 500,
    resolution: '',
    resolved_by: '',
    resolved_at: null,
    created_at: '2026-12-20T12:00:00Z',
  },
  {
    id: 'rc-refund',
    type: 'refund_failed',
    status: 'open',
    provider: 'wechat',
    payment_id: 'pay-4',
    booking_id: 'bk-4',
    expected_amount_fen: 300,
    actual_amount_fen: null,
    resolution: '',
    resolved_by: '',
    resolved_at: null,
    created_at: '2026-12-20T13:00:00Z',
  },
  {
    id: 'rc-resolved',
    type: 'late_callback',
    status: 'resolved',
    provider: 'wechat',
    payment_id: 'pay-5',
    booking_id: 'bk-5',
    expected_amount_fen: 700,
    actual_amount_fen: 700,
    resolution: '已核实入账',
    resolved_by: 'u-admin',
    resolved_at: '2026-12-21T10:00:00Z',
    created_at: '2026-12-20T14:00:00Z',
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
          <ReconcilePage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('ReconcilePage 异常对账（类型 / 金额 / 处理 / 筛选）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listReconcileCases.mockResolvedValue(pageOf(CASES));
    apiMocks.resolveReconcileCase.mockResolvedValue({ ...CASES[0], status: 'resolved' });
  });

  afterEach(() => {
    cleanup();
  });

  it('默认按 open 查询并展示四类规范异常、金额换算与差额', async () => {
    renderPage();
    expect(await screen.findByTestId('reconcile-page')).toBeTruthy();
    expect(await screen.findByText('rc-late')).toBeTruthy();

    expect(apiMocks.listReconcileCases).toHaveBeenCalledWith({
      page: 1,
      pageSize: 10,
      status: 'open',
    });

    // 四类异常标签均在页面出现
    expect(screen.getAllByText('迟到回调').length).toBeGreaterThan(0);
    expect(screen.getAllByText('金额不符').length).toBeGreaterThan(0);
    expect(screen.getAllByText('无主回调').length).toBeGreaterThan(0);
    expect(screen.getAllByText('退款失败').length).toBeGreaterThan(0);
    expect(screen.getAllByText('late_callback').length).toBeGreaterThan(0);
    expect(screen.getAllByText('amount_mismatch').length).toBeGreaterThan(0);
    expect(screen.getAllByText('orphan_callback').length).toBeGreaterThan(0);
    expect(screen.getAllByText('refund_failed').length).toBeGreaterThan(0);

    // 金额分→元与差额
    expect(screen.getByText('期望：6.60 元')).toBeTruthy();
    expect(screen.getByText('实际：6.00 元')).toBeTruthy();
    expect(screen.getByText('差额：-0.60 元')).toBeTruthy();
    // 缺失金额显示“—”
    expect(screen.getAllByText('期望：—').length).toBeGreaterThan(0);
    expect(screen.getAllByText('实际：—').length).toBeGreaterThan(0);
    // 已处理工单不显示处理按钮
    expect(screen.queryByTestId('reconcile-resolve-btn-rc-resolved')).toBeNull();
    expect(screen.getByTestId('reconcile-resolve-btn-rc-late')).toBeTruthy();
  });

  it('异常类型筛选作用于当前页数据', async () => {
    renderPage();
    await screen.findByText('rc-late');
    const typeSelect = screen.getByRole('combobox', { name: '异常类型筛选' });
    fireEvent.mouseDown(typeSelect);
    fireEvent.click(await screen.findByText('金额不符（amount_mismatch）'));

    await waitFor(() => expect(screen.queryByText('rc-late')).toBeNull());
    expect(screen.getByText('rc-amount')).toBeTruthy();
    expect(screen.queryByText('rc-orphan')).toBeNull();
  });

  it('处理异常工单：处理说明必填校验；选择已忽略并提交调用 resolveReconcileCase', async () => {
    renderPage();
    fireEvent.click(await screen.findByTestId('reconcile-resolve-btn-rc-late'));
    expect(await screen.findByText('处理异常对账 · rc-late')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));
    await expectValidationText('请填写处理说明（写入审计留痕）');
    expect(apiMocks.resolveReconcileCase).not.toHaveBeenCalled();

    fireEvent.click(screen.getByLabelText('已忽略（ignored）'));
    fireEvent.change(screen.getByLabelText('处理说明'), {
      target: { value: '与支付渠道核对后确认重复通知，忽略' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));

    await waitFor(() =>
      expect(apiMocks.resolveReconcileCase).toHaveBeenCalledWith('rc-late', {
        status: 'ignored',
        resolution: '与支付渠道核对后确认重复通知，忽略',
      }),
    );
  });

  it('列表请求失败时展示错误与重试', async () => {
    apiMocks.listReconcileCases.mockRejectedValueOnce(new Error('网络异常'));
    renderPage();
    expect(await screen.findByText(/网络异常/)).toBeTruthy();
    expect(screen.getByRole('button', { name: '重试' })).toBeTruthy();
  });
});
