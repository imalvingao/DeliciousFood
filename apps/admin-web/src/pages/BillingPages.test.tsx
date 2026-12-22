// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import BillsPage from './BillsPage';
import TariffsPage from './TariffsPage';
import AgentLedgerPage from './AgentLedgerPage';
import { expectValidationText } from '@/test/expectValidationText';

const apiMocks = vi.hoisted(() => ({
  listCities: vi.fn(),
  listMerchants: vi.fn(),
  listAgents: vi.fn(),
  listAdminBills: vi.fn(),
  confirmAdminBill: vi.fn(),
  markAdminBillPaid: vi.fn(),
  waiveAdminBill: vi.fn(),
  adjustAdminBill: vi.fn(),
  listAdminTariffs: vi.fn(),
  createAdminTariff: vi.fn(),
  listAdminAgentLedger: vi.fn(),
  confirmAdminAgentLedgerEntry: vi.fn(),
  settleAdminAgentLedgerEntry: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CITY = { id: 'city-1', code: 'C001', name: '示例城市', timezone: 'Asia/Shanghai', status: 'active' };
const MERCHANT = { id: 'merchant-1', city_id: 'city-1', name: '示例商户', status: 'active' };
const AGENT = { id: 'agent-1', name: '示例代理', status: 'active', city_ids: ['city-1'] };
const BILL = {
  id: 'bill-1',
  bill_no: 'BILL-001',
  merchant_id: 'merchant-1',
  city_id: 'city-1',
  business_day: '2026-12-20',
  fee_type: 'saas_day_fee' as const,
  tariff_version: 1,
  amount_fen: 660,
  adjustment_fen: 0,
  payable_fen: 660,
  status: 'pending' as const,
  created_at: '2026-12-20T04:00:00Z',
};
const TARIFF = {
  id: 'tariff-1',
  fee_type: 'saas_day_fee' as const,
  version: 1,
  amount_fen: 660,
  ratio_bp: 2000,
  effective_from: '2026-12-01T00:00:00Z',
  status: 'active' as const,
  created_at: '2026-12-01T00:00:00Z',
};
const LEDGER_PENDING = {
  id: 'ledger-1',
  agent_id: 'agent-1',
  city_id: 'city-1',
  merchant_id: 'merchant-1',
  source_type: 'saas_fee_share' as const,
  source_id: 'bill-src-1',
  amount_fen: 66,
  status: 'pending' as const,
  business_day: '2026-12-20',
  note: '日费分成',
  created_at: '2026-12-20T05:00:00Z',
};
const LEDGER_CONFIRMED = {
  id: 'ledger-2',
  agent_id: 'agent-1',
  source_type: 'manual_adjustment' as const,
  source_id: 'adjust-src-1',
  amount_fen: -100,
  status: 'confirmed' as const,
  note: '退款冲正',
  created_at: '2026-12-20T06:00:00Z',
};

function pageOf<T>(items: T[]) {
  return { items, page: 1, page_size: 10, total: items.length };
}

function renderWithProviders(node: JSX.Element) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>{node}</QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

describe('计费与账本页面交互（T16）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listCities.mockResolvedValue(pageOf([CITY]));
    apiMocks.listMerchants.mockResolvedValue(pageOf([MERCHANT]));
    apiMocks.listAgents.mockResolvedValue(pageOf([AGENT]));
    apiMocks.listAdminBills.mockResolvedValue(pageOf([BILL]));
    apiMocks.confirmAdminBill.mockResolvedValue({ ...BILL, status: 'confirmed' });
    apiMocks.markAdminBillPaid.mockResolvedValue({ ...BILL, status: 'paid', payable_fen: 660 });
    apiMocks.waiveAdminBill.mockResolvedValue({ ...BILL, status: 'waived', waive_reason: '政策减免' });
    apiMocks.adjustAdminBill.mockResolvedValue({
      ...BILL,
      adjustment_fen: -50,
      payable_fen: 610,
    });
    apiMocks.listAdminTariffs.mockResolvedValue([TARIFF]);
    apiMocks.createAdminTariff.mockResolvedValue({ ...TARIFF, id: 'tariff-2', version: 2 });
    apiMocks.listAdminAgentLedger.mockResolvedValue(pageOf([LEDGER_PENDING, LEDGER_CONFIRMED]));
    apiMocks.confirmAdminAgentLedgerEntry.mockResolvedValue({ ...LEDGER_PENDING, status: 'confirmed' });
    apiMocks.settleAdminAgentLedgerEntry.mockResolvedValue({ ...LEDGER_CONFIRMED, status: 'settled' });
  });

  afterEach(() => {
    cleanup();
  });

  it('账单列表与详情：660 分展示为 6.60 元，人工调整按元输入换算为分并立即生效', async () => {
    renderWithProviders(<BillsPage />);
    expect(await screen.findByText('BILL-001')).toBeTruthy();
    expect(screen.getAllByText('6.60 元').length).toBeGreaterThanOrEqual(2);
    expect(screen.getAllByText('660 分').length).toBeGreaterThanOrEqual(2);
    expect(screen.getAllByText('SaaS 营业日服务费').length).toBeGreaterThan(0);
    expect(screen.getAllByText('示例商户').length).toBeGreaterThan(0);
    expect(screen.getAllByText('示例城市').length).toBeGreaterThan(0);
    expect(screen.getAllByText('待确认').length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole('button', { name: '查看' }));
    expect(await screen.findByText('账单详情 · BILL-001')).toBeTruthy();
    expect(screen.getAllByText('6.60 元（660 分）').length).toBeGreaterThanOrEqual(2);
    fireEvent.click(screen.getByRole('button', { name: '调整账单' }));
    expect(await screen.findByText('账单调整 · BILL-001')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('调整金额（元，可为负）'), { target: { value: '-0.5' } });
    fireEvent.change(screen.getByLabelText('调整原因'), { target: { value: '协商减免' } });
    fireEvent.click(screen.getByRole('button', { name: '提交调整' }));
    await waitFor(() => expect(apiMocks.adjustAdminBill).toHaveBeenCalledWith('bill-1', -50, '协商减免'));
    expect(await screen.findByText('6.10 元（610 分）')).toBeTruthy();
  });

  it('账单确认与豁免：待确认账单确认；豁免原因必填', async () => {
    renderWithProviders(<BillsPage />);
    expect(await screen.findByText('BILL-001')).toBeTruthy();
    const row = screen.getByText('BILL-001').closest('tr')!;
    fireEvent.click(within(row).getByRole('button', { name: '确认' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认账单' }));
    await waitFor(() => expect(apiMocks.confirmAdminBill).toHaveBeenCalledWith('bill-1'));

    fireEvent.click(within(row).getByRole('button', { name: '豁免' }));
    expect(await screen.findByText('豁免账单 · BILL-001')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认豁免' }));
    await expectValidationText('请输入豁免原因');
    expect(apiMocks.waiveAdminBill).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('豁免原因'), { target: { value: '政策减免' } });
    fireEvent.click(screen.getByRole('button', { name: '确认豁免' }));
    await waitFor(() => expect(apiMocks.waiveAdminBill).toHaveBeenCalledWith('bill-1', '政策减免'));
  });

  it('账单标记已支付：仅已确认账单展示操作并调用 mark-paid', async () => {
    apiMocks.listAdminBills.mockResolvedValue(
      pageOf([{ ...BILL, id: 'bill-confirmed', bill_no: 'BILL-002', status: 'confirmed' }]),
    );
    renderWithProviders(<BillsPage />);
    expect(await screen.findByText('BILL-002')).toBeTruthy();
    expect(screen.getAllByText('已确认').length).toBeGreaterThan(0);
    const row = screen.getByText('BILL-002').closest('tr')!;
    fireEvent.click(within(row).getByRole('button', { name: '标记已支付' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认已支付' }));
    await waitFor(() => expect(apiMocks.markAdminBillPaid).toHaveBeenCalledWith('bill-confirmed'));
  });

  it('账单空态与 FEATURE_DISABLED 错误态', async () => {
    apiMocks.listAdminBills.mockResolvedValueOnce(pageOf([]));
    renderWithProviders(<BillsPage />);
    expect(await screen.findByText('暂无账单')).toBeTruthy();
    cleanup();

    apiMocks.listAdminBills.mockRejectedValueOnce(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'billing disabled' }),
    );
    renderWithProviders(<BillsPage />);
    expect(await screen.findByText('该功能暂未开放')).toBeTruthy();
    expect(screen.getByTestId('api-error-code').textContent).toBe('FEATURE_DISABLED');
  });

  it('费率版本：列表展示 660 分=6.60 元，新建默认 6.60 元换算为 660 分', async () => {
    renderWithProviders(<TariffsPage />);
    expect(await screen.findByText('v1')).toBeTruthy();
    expect(screen.getByText('6.60 元')).toBeTruthy();
    expect(screen.getByText('660 分')).toBeTruthy();
    expect(screen.getByText('2000 bp（20.00%）')).toBeTruthy();
    expect(screen.getByText('生效中')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '新建费率版本' }));
    const amountInput = (await screen.findByLabelText('日费金额（元）')) as HTMLInputElement;
    await waitFor(() =>
      expect(Number(amountInput.value)).toBe(6.6),
    );
    fireEvent.change(screen.getByLabelText('代理分成比例（基点，可选）'), { target: { value: '1500' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() =>
      expect(apiMocks.createAdminTariff).toHaveBeenCalledWith({
        fee_type: 'saas_day_fee',
        amount_fen: 660,
        ratio_bp: 1500,
        status: 'active',
      }),
    );
  });

  it('代理收益账本：展示正负金额（元/分），支持确认与结算', async () => {
    renderWithProviders(<AgentLedgerPage />);
    expect(await screen.findByText('bill-src-1')).toBeTruthy();
    expect(screen.getAllByText('示例代理').length).toBeGreaterThan(0);
    expect(screen.getByText('SaaS 日费分成')).toBeTruthy();
    expect(screen.getByText('人工调整')).toBeTruthy();
    expect(screen.getByText('0.66 元')).toBeTruthy();
    expect(screen.getByText('66 分')).toBeTruthy();
    expect(screen.getByText('-1.00 元')).toBeTruthy();
    expect(screen.getByText('-100 分')).toBeTruthy();
    expect(screen.getAllByText('待确认').length).toBeGreaterThan(0);
    expect(screen.getAllByText('已确认').length).toBeGreaterThan(0);

    const pendingRow = screen.getByText('bill-src-1').closest('tr')!;
    fireEvent.click(within(pendingRow).getByRole('button', { name: '确认' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认收益' }));
    await waitFor(() => expect(apiMocks.confirmAdminAgentLedgerEntry).toHaveBeenCalledWith('ledger-1'));

    const confirmedRow = screen.getByText('adjust-src-1').closest('tr')!;
    fireEvent.click(within(confirmedRow).getByRole('button', { name: '结算' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认结算' }));
    await waitFor(() => expect(apiMocks.settleAdminAgentLedgerEntry).toHaveBeenCalledWith('ledger-2'));
  });

  it('代理收益账本：空态与错误态展示', async () => {
    apiMocks.listAdminAgentLedger.mockResolvedValueOnce(pageOf([]));
    renderWithProviders(<AgentLedgerPage />);
    expect(await screen.findByText('暂无代理收益账本记录')).toBeTruthy();
    cleanup();

    apiMocks.listAdminAgentLedger.mockRejectedValueOnce(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'agent revenue disabled' }),
    );
    renderWithProviders(<AgentLedgerPage />);
    expect(await screen.findByText('该功能暂未开放')).toBeTruthy();
    expect(screen.getByTestId('api-error-code').textContent).toBe('FEATURE_DISABLED');
  });
});
