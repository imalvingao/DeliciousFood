// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { ApiError } from 'api-client';
import FeatureFlagsPage from './FeatureFlagsPage';
import { expectValidationText } from '@/test/expectValidationText';

const apiMocks = vi.hoisted(() => ({
  listCities: vi.fn(),
  listMerchants: vi.fn(),
  listFeatureFlags: vi.fn(),
  putFeatureFlag: vi.fn(),
  killFeatureFlag: vi.fn(),
  listFeatureFlagHistory: vi.fn(),
  rollbackFeatureFlag: vi.fn(),
  listPilotWhitelist: vi.fn(),
  addPilotWhitelist: vi.fn(),
  removePilotWhitelist: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const GLOBAL_FLAG = {
  id: 'ff-pilot',
  feature_key: 'pilot.whitelist_only',
  scope_type: 'global',
  scope_id: '',
  enabled: true,
  value_json: null,
  version: 3,
  updated_at: '2026-12-20T10:00:00Z',
};
const CITY_AGENT_FLAG = {
  id: 'ff-agent',
  feature_key: 'city_agent.enabled',
  scope_type: 'global',
  scope_id: '',
  enabled: false,
  value_json: null,
  version: 1,
  updated_at: '2026-12-20T10:00:00Z',
};
const HISTORY_ENTRY = {
  id: 'hist-1',
  feature_flag_id: 'ff-agent',
  feature_key: 'city_agent.enabled',
  scope_type: 'global',
  scope_id: '',
  action: 'update',
  version: 2,
  old_value: { enabled: false, value_json: null },
  new_value: { enabled: true, value_json: null },
  changed_by: 'u-platform',
  reason: '灰度开启',
  created_at: '2026-12-20T10:05:00Z',
};
const WHITELIST_ENTRY = {
  id: 'wl-1',
  scope_type: 'merchant',
  scope_id: 'm-1',
  note: '试点商户',
  enabled: true,
  added_by: 'u-platform',
  expires_at: null,
  created_at: '2026-12-20T10:00:00Z',
};

function renderPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <ConfigProvider locale={zhCN} button={{ autoInsertSpace: false }}>
      <AntdApp>
        <QueryClientProvider client={queryClient}>
          <FeatureFlagsPage />
        </QueryClientProvider>
      </AntdApp>
    </ConfigProvider>,
  );
}

async function openReasonModal(triggerTestId: string, confirmText: string) {
  fireEvent.click(await screen.findByTestId(triggerTestId));
  const reasonInput = await screen.findByLabelText('原因');
  const confirmButton = screen.getByRole('button', { name: confirmText });
  return { reasonInput, confirmButton };
}

describe('FeatureFlagsPage 功能开关交互（确认 / 原因校验 / 历史回滚 / 错误提示 / 白名单）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listCities.mockResolvedValue({ items: [{ id: 'c-1', name: '测试城市', code: 'TEST_CITY' }], page: 1, page_size: 100, total: 1 });
    apiMocks.listMerchants.mockResolvedValue({ items: [{ id: 'm-1', name: '测试商户' }], page: 1, page_size: 100, total: 1 });
    apiMocks.listFeatureFlags.mockResolvedValue([GLOBAL_FLAG, CITY_AGENT_FLAG]);
    apiMocks.listFeatureFlagHistory.mockResolvedValue({ items: [HISTORY_ENTRY], page: 1, page_size: 10, total: 1 });
    apiMocks.listPilotWhitelist.mockResolvedValue({ items: [WHITELIST_ENTRY], page: 1, page_size: 10, total: 1 });
    apiMocks.putFeatureFlag.mockImplementation(async (input: Record<string, unknown>) => ({
      ...CITY_AGENT_FLAG,
      enabled: Boolean(input.enabled),
      version: 2,
    }));
    apiMocks.killFeatureFlag.mockResolvedValue({ ...CITY_AGENT_FLAG, version: 2 });
    apiMocks.rollbackFeatureFlag.mockResolvedValue({ ...CITY_AGENT_FLAG, version: 3 });
    apiMocks.addPilotWhitelist.mockResolvedValue(WHITELIST_ENTRY);
    apiMocks.removePilotWhitelist.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
  });

  it('渲染平台级开关行、版本历史与白名单区块（含 T23 约定的 data-testid）', async () => {
    renderPage();
    expect(await screen.findByTestId('flag-row-pilot.whitelist_only')).toBeTruthy();
    expect(screen.getByTestId('flag-row-city_agent.enabled')).toBeTruthy();
    expect(screen.getByTestId('flag-version-history')).toBeTruthy();
    expect(screen.getByText('版本历史与回滚')).toBeTruthy();
    expect(screen.getAllByText(/试点白名单/).length).toBeGreaterThan(0);
    await waitFor(() => expect(apiMocks.listFeatureFlagHistory).toHaveBeenCalled());
    await waitFor(() => expect(apiMocks.listPilotWhitelist).toHaveBeenCalled());
  });

  it('切换开关：二次确认弹窗、原因必填校验，提交后调用 PUT 并提示成功', async () => {
    renderPage();
    const { reasonInput, confirmButton } = await openReasonModal('flag-toggle-city_agent.enabled', '确认');

    fireEvent.click(confirmButton);
    await expectValidationText('请输入变更原因');
    expect(apiMocks.putFeatureFlag).not.toHaveBeenCalled();

    fireEvent.change(reasonInput, { target: { value: '灰度高开启' } });
    fireEvent.click(confirmButton);
    await waitFor(() =>
      expect(apiMocks.putFeatureFlag).toHaveBeenCalledWith({
        feature_key: 'city_agent.enabled',
        scope_type: 'global',
        enabled: true,
        reason: '灰度高开启',
      }),
    );
    await waitFor(() => expect(apiMocks.listFeatureFlags).toHaveBeenCalledTimes(2));
  });

  it('紧急关闭（killed）：确认文案为确认关闭，提交后展示「已紧急关闭」结果反馈', async () => {
    renderPage();
    const { reasonInput, confirmButton } = await openReasonModal('flag-kill-city_agent.enabled', '确认关闭');
    fireEvent.change(reasonInput, { target: { value: '紧急止损' } });
    fireEvent.click(confirmButton);

    await waitFor(() => expect(apiMocks.killFeatureFlag).toHaveBeenCalledWith('city_agent.enabled', '紧急止损'));
    const killResult = await screen.findByTestId('flag-kill-result');
    expect(killResult.textContent).toContain('已紧急关闭');
    expect(killResult.textContent).toContain('city_agent.enabled');
  });

  it('版本历史回滚：需确认并填写原因，调用 rollbackFeatureFlag(feature_flag_id, version, reason)', async () => {
    renderPage();
    await screen.findByTestId('flag-row-city_agent.enabled');
    const rollbackButton = screen.getByRole('button', { name: '回滚' });
    fireEvent.click(rollbackButton);
    const reasonInput = await screen.findByLabelText('原因');
    fireEvent.change(reasonInput, { target: { value: '恢复原配置' } });
    fireEvent.click(screen.getByRole('button', { name: '确认回滚' }));

    await waitFor(() =>
      expect(apiMocks.rollbackFeatureFlag).toHaveBeenCalledWith('ff-agent', 2, '恢复原配置'),
    );
  });

  it('写操作失败时展示统一错误码与中文提示（FEATURE_DISABLED）', async () => {
    apiMocks.putFeatureFlag.mockRejectedValue(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, requestId: 'req-ff-disabled' }),
    );
    renderPage();
    const { reasonInput, confirmButton } = await openReasonModal('flag-toggle-city_agent.enabled', '确认');
    fireEvent.change(reasonInput, { target: { value: '尝试开启' } });
    fireEvent.click(confirmButton);

    expect(await screen.findByText('该功能暂未开放')).toBeTruthy();
    expect(screen.getByTestId('api-error-code').textContent).toBe('FEATURE_DISABLED');
    expect(screen.getByText(/req-ff-disabled/)).toBeTruthy();
  });

  it('白名单移除需二次确认并调用 DELETE', async () => {
    renderPage();
    await waitFor(() => expect(screen.getByText('m-1')).toBeTruthy());
    fireEvent.click(screen.getByRole('button', { name: '移除' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认移除' }));
    await waitFor(() => expect(apiMocks.removePilotWhitelist).toHaveBeenCalledWith('merchant', 'm-1'));
  });

  it('新增用户白名单：选择范围类型后使用输入框填写用户 ID 并提交', async () => {
    renderPage();
    await screen.findByTestId('flag-row-city_agent.enabled');
    fireEvent.click(screen.getByRole('button', { name: '添加白名单' }));
    expect(await screen.findByText('添加试点白名单')).toBeTruthy();
    const scopeSelect = screen.getByLabelText('范围类型');
    fireEvent.mouseDown(scopeSelect);
    fireEvent.click(await screen.findByText('用户（user）'));
    fireEvent.change(screen.getByLabelText('范围 ID'), { target: { value: 'u-9' } });
    fireEvent.click(screen.getByRole('button', { name: '确认添加' }));
    await waitFor(() =>
      expect(apiMocks.addPilotWhitelist).toHaveBeenCalledWith({ scope_type: 'user', scope_id: 'u-9' }),
    );
  });
});
