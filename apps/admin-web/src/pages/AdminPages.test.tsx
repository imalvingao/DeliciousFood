// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import CitiesPage from './CitiesPage';
import MerchantsPage from './MerchantsPage';
import AgentsPage from './AgentsPage';
import RoleGrantsPage from './RoleGrantsPage';
import UsersPage from './UsersPage';
import AuditLogsPage from './AuditLogsPage';

const apiMocks = vi.hoisted(() => ({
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
  listAuditLogs: vi.fn(),
}));

vi.mock('@/lib/api', () => apiMocks);

const CITY = {
  id: 'c-1',
  code: 'CITY001',
  name: '示例城市',
  timezone: 'Asia/Shanghai',
  status: 'active',
  created_at: '2026-12-20T10:00:00Z',
};
const MERCHANT = {
  id: 'm-1',
  city_id: 'c-1',
  name: '示例商户',
  category: '烧烤',
  status: 'active',
  created_at: '2026-12-20T10:00:00Z',
};
const AGENT = {
  id: 'a-1',
  name: '示例代理',
  contact_name: '张三',
  contact_phone: '13800000000',
  status: 'active',
  city_ids: ['c-2'],
  created_at: '2026-12-20T10:00:00Z',
};
const GRANT = {
  id: 'g-1',
  user_id: 'u-1',
  role: 'city_operator',
  scope_type: 'city',
  scope_id: 'c-1',
  status: 'active',
  reason: '测试授权',
  created_at: '2026-12-20T10:00:00Z',
};
const USER = {
  id: 'u-1',
  nickname: '测试用户',
  phone_masked: '138****0000',
  status: 'active',
  created_at: '2026-12-20T10:00:00Z',
};
const LOG = {
  id: 'log-1',
  action: 'city.create',
  actor_id: 'u-admin',
  actor_role: 'platform_admin',
  scope_type: 'platform',
  scope_id: '',
  target_type: 'city',
  target_id: 'c-1',
  request_id: 'req-1',
  ip: '127.0.0.1',
  before_json: null,
  after_json: { code: 'CITY001' },
  created_at: '2026-12-20T10:00:00Z',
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

describe('管理后台组织/授权/审计页面交互', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    apiMocks.listCities.mockResolvedValue(pageOf([CITY]));
    apiMocks.createCity.mockResolvedValue({ ...CITY, id: 'c-2', code: 'CITY002', name: '测试新城' });
    apiMocks.updateCity.mockResolvedValue({ ...CITY, name: '改名城市' });
    apiMocks.listMerchants.mockResolvedValue(pageOf([MERCHANT]));
    apiMocks.createMerchant.mockResolvedValue({ ...MERCHANT, id: 'm-2' });
    apiMocks.updateMerchant.mockResolvedValue({ ...MERCHANT, name: '改名商户' });
    apiMocks.bindMerchantAgent.mockResolvedValue({ ...MERCHANT, agent_id: 'a-1' });
    apiMocks.transferMerchantCity.mockResolvedValue({ ...MERCHANT, city_id: 'c-2' });
    apiMocks.listAgents.mockResolvedValue(pageOf([AGENT]));
    apiMocks.createAgent.mockResolvedValue({ ...AGENT, id: 'a-2' });
    apiMocks.updateAgent.mockResolvedValue({ ...AGENT, name: '改名代理' });
    apiMocks.grantAgentCity.mockResolvedValue({ ...AGENT, city_ids: ['c-2', 'c-1'] });
    apiMocks.revokeAgentCity.mockResolvedValue(undefined);
    apiMocks.listRoleGrants.mockResolvedValue(pageOf([GRANT]));
    apiMocks.createRoleGrant.mockResolvedValue({ ...GRANT, id: 'g-2' });
    apiMocks.revokeRoleGrant.mockResolvedValue({ ...GRANT, status: 'revoked' });
    apiMocks.listUsers.mockResolvedValue(pageOf([USER]));
    apiMocks.freezeUser.mockResolvedValue({ ...USER, status: 'frozen' });
    apiMocks.unfreezeUser.mockResolvedValue({ ...USER, status: 'active' });
    apiMocks.grantUserRole.mockResolvedValue({ ...GRANT, id: 'g-3' });
    apiMocks.listAuditLogs.mockResolvedValue(pageOf([LOG]));
  });

  afterEach(() => {
    cleanup();
  });

  it('城市：新建弹窗默认时区/状态、必填校验通过后调用 createCity', async () => {
    renderWithProviders(<CitiesPage />);
    expect(await screen.findByText('CITY001')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '新建城市' }));
    const codeInput = await screen.findByLabelText('城市编码');
    const timezoneInput = screen.getByLabelText('时区');
    await waitFor(() => expect((timezoneInput as HTMLInputElement).value).toBe('Asia/Shanghai'));

    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    expect(await screen.findByText('请输入城市编码')).toBeTruthy();
    expect(await screen.findByText('请输入城市名称')).toBeTruthy();
    expect(apiMocks.createCity).not.toHaveBeenCalled();

    fireEvent.change(codeInput, { target: { value: 'CITY002' } });
    fireEvent.change(screen.getByLabelText('城市名称'), { target: { value: '测试新城' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() =>
      expect(apiMocks.createCity).toHaveBeenCalledWith({
        code: 'CITY002',
        name: '测试新城',
        timezone: 'Asia/Shanghai',
        status: 'active',
      }),
    );
  }, 15000);

  it('商户：列表渲染与绑定代理弹窗必填原因校验', async () => {
    renderWithProviders(<MerchantsPage />);
    expect(await screen.findByText('示例商户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '绑定代理' }));
    expect(await screen.findByText('绑定代理 · 示例商户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认绑定' }));
    expect(await screen.findByText('请选择代理')).toBeTruthy();
    expect(await screen.findByText('请输入绑定原因')).toBeTruthy();
    expect(apiMocks.bindMerchantAgent).not.toHaveBeenCalled();
  }, 15000);

  it('代理：列表渲染与授权城市弹窗必填校验', async () => {
    renderWithProviders(<AgentsPage />);
    expect(await screen.findByText('示例代理')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '授权城市' }));
    expect(await screen.findByText('授权城市 · 示例代理')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认授权' }));
    expect(await screen.findByText('请选择城市')).toBeTruthy();
    expect(apiMocks.grantAgentCity).not.toHaveBeenCalled();
  }, 15000);

  it('角色授权：撤销需填写原因并调用 revokeRoleGrant', async () => {
    renderWithProviders(<RoleGrantsPage />);
    expect(await screen.findByText('城市运营')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '撤销授权' }));
    expect(await screen.findByText('确认撤销角色授权')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认撤销' }));
    expect(await screen.findByText('请输入撤销原因')).toBeTruthy();
    expect(apiMocks.revokeRoleGrant).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('撤销原因'), { target: { value: '岗位调整' } });
    fireEvent.click(screen.getByRole('button', { name: '确认撤销' }));
    await waitFor(() => expect(apiMocks.revokeRoleGrant).toHaveBeenCalledWith('g-1', '岗位调整'));
  }, 15000);

  it('用户管理：冻结需填写原因并调用 freezeUser；授予角色经确认后调用 grantUserRole', async () => {
    renderWithProviders(<UsersPage />);
    expect(await screen.findByText('测试用户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '冻结' }));
    expect(await screen.findByText('确认冻结用户')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认冻结' }));
    expect(await screen.findByText('请输入冻结原因')).toBeTruthy();
    expect(apiMocks.freezeUser).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('冻结原因'), { target: { value: '违规操作' } });
    fireEvent.click(screen.getByRole('button', { name: '确认冻结' }));
    await waitFor(() => expect(apiMocks.freezeUser).toHaveBeenCalledWith('u-1', '违规操作'));

    fireEvent.click(await screen.findByRole('button', { name: '授予角色' }));
    expect(await screen.findByText('确认授予')).toBeTruthy();
    fireEvent.change(screen.getByLabelText('原因'), { target: { value: '测试授予' } });
    fireEvent.click(screen.getByRole('button', { name: '确认授予' }));
    await waitFor(() =>
      expect(apiMocks.grantUserRole).toHaveBeenCalledWith('u-1', {
        role: 'platform_admin',
        scope_type: 'platform',
        reason: '测试授予',
      }),
    );
  }, 15000);

  it('审计日志：列表与详情弹窗展示请求 ID 及 before/after JSON', async () => {
    renderWithProviders(<AuditLogsPage />);
    expect(await screen.findByText('city.create')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '详情' }));
    expect(await screen.findByText('审计日志详情')).toBeTruthy();
    expect(screen.getAllByText('req-1').length).toBeGreaterThan(1);
    expect(screen.getAllByText(/"code": "CITY001"/).length).toBeGreaterThan(0);
  }, 15000);
});
