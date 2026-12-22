// @vitest-environment jsdom
// 真实后端集成测试（T07）：使用真实 Go API + MySQL 隔离库 + packages/api-client 前端封装，
// 验证登录会话、组织/角色/功能开关/白名单/审计契约与商户管理员权限边界。
// 运行前需提供 VITE_API_BASE_URL 与 E2E_* 账号环境变量，禁止在仓库内保存任何真实密码。

import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { MemoryRouter } from 'react-router-dom';
import { ApiError } from 'api-client';
import { AuthProvider } from '@/lib/auth-context';
import AppRoutes from '@/router';
import {
  addPilotWhitelist,
  createAgent,
  createCity,
  createMerchant,
  createRoleGrant,
  fetchAuthMe,
  fetchHealth,
  fetchReadyz,
  grantAgentCity,
  killFeatureFlag,
  listAgents,
  listAuditLogs,
  listCities,
  listFeatureFlagHistory,
  listFeatureFlags,
  listMerchants,
  listPilotWhitelist,
  listRoleGrants,
  listUsers,
  loginWithPassword,
  logoutSession,
  putFeatureFlag,
  removePilotWhitelist,
  revokeAgentCity,
  revokeRoleGrant,
  rollbackFeatureFlag,
  updateCity,
  updateMerchant,
  API_BASE_URL,
} from '@/lib/api';
import { clearAdminToken, getAdminToken, setAdminToken } from '@/lib/auth';

function requiredEnv(name: string): string {
  const value = (process.env[name] ?? '').trim();
  if (!value) {
    throw new Error(`缺少集成测试环境变量 ${name}（运行方式见 apps/admin-web/README.md 的“真实后端集成测试”）`);
  }
  return value;
}

async function expectApiError(
  promise: Promise<unknown>,
  expected: { code: string; status: number },
): Promise<ApiError> {
  try {
    await promise;
  } catch (error) {
    expect(error).toBeInstanceOf(ApiError);
    const apiError = error as ApiError;
    expect(apiError.code).toBe(expected.code);
    expect(apiError.status).toBe(expected.status);
    return apiError;
  }
  throw new Error(`期望请求失败（${expected.code}/${expected.status}），但实际成功`);
}

const platformUsername = () => requiredEnv('E2E_PLATFORM_USERNAME');
const platformPassword = () => requiredEnv('E2E_PLATFORM_PASSWORD');
const merchantUsername = () => requiredEnv('E2E_MERCHANT_USERNAME');
const merchantPassword = () => requiredEnv('E2E_MERCHANT_PASSWORD');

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

describe('admin-web 真实后端集成（隔离 MySQL 库）', () => {
  beforeAll(() => {
    expect(requiredEnv('VITE_API_BASE_URL')).toBeTruthy();
    expect(API_BASE_URL.startsWith('http://127.0.0.1')).toBe(true);
    clearAdminToken();
  });

  afterEach(() => {
    cleanup();
  });

  afterAll(() => {
    clearAdminToken();
  });

  it('平台管理员：登录会话、城市/商户/代理、角色授权、开关切换/历史/回滚/紧急关闭、白名单与审计', async () => {
    // 健康检查与登录
    const health = await fetchHealth();
    expect(health.status).toBe('ok');
    const ready = await fetchReadyz();
    expect(ready.status).toBe('ok');
    expect(ready.checks.db).toBe('ok');

    const login = await loginWithPassword({ username: platformUsername(), password: platformPassword() });
    expect(login.access_token.length).toBeGreaterThan(10);
    expect(login.roles).toContain('platform_admin');
    clearAdminToken();
    // loginWithPassword 本身不写 localStorage（AuthProvider 负责持久化）；此处手动写入以验证后续鉴权链路。
    const token = login.access_token;
    setAdminToken(token);
    const me0 = await fetchAuthMe();
    expect(getAdminToken()).toBe(token);
    expect(me0.roles).toContain('platform_admin');
    const adminUserId = me0.user.id;

    // 城市：创建 → 列表 → 更新
    const suffix = `${Date.now().toString(36).toUpperCase()}`;
    const cityCode = `T07C${suffix}`;
    const city = await createCity({
      code: cityCode,
      name: 'T07集成测试城市',
      timezone: 'Asia/Shanghai',
      status: 'active',
    });
    expect(city.id).toBeTruthy();
    expect(city.code).toBe(cityCode);
    expect(city.status).toBe('active');

    const cityList = await listCities({ page: 1, pageSize: 100 });
    expect(cityList.items.some((item) => item.id === city.id)).toBe(true);
    expect(cityList.page).toBe(1);

    const updatedCity = await updateCity(city.id, {
      code: cityCode,
      name: 'T07集成测试城市（改名）',
      timezone: 'Asia/Shanghai',
      status: 'active',
    });
    expect(updatedCity.name).toBe('T07集成测试城市（改名）');

    // 商户：创建 → 列表 → 更新
    const merchant = await createMerchant({
      name: 'T07集成测试商户',
      city_id: city.id,
      category: '烧烤',
      status: 'active',
    });
    expect(merchant.id).toBeTruthy();
    expect(merchant.city_id).toBe(city.id);
    const merchantList = await listMerchants({ cityId: city.id, page: 1, pageSize: 100 });
    expect(merchantList.items.some((item) => item.id === merchant.id)).toBe(true);
    const updatedMerchant = await updateMerchant(merchant.id, {
      name: 'T07集成测试商户（改名）',
      status: 'active',
    });
    expect(updatedMerchant.name).toBe('T07集成测试商户（改名）');

    // 代理：创建 → 城市授权/撤销
    const agent = await createAgent({ name: 'T07集成测试代理', status: 'active' });
    expect(agent.id).toBeTruthy();
    const agentList = await listAgents({ page: 1, pageSize: 100 });
    expect(agentList.items.some((item) => item.id === agent.id)).toBe(true);
    const grantedAgent = await grantAgentCity(agent.id, city.id);
    expect(grantedAgent.city_ids ?? []).toContain(city.id);
    await revokeAgentCity(agent.id, city.id);
    const afterRevoke = await listAgents({ page: 1, pageSize: 100 });
    const refreshedAgent = afterRevoke.items.find((item) => item.id === agent.id);
    expect(refreshedAgent?.city_ids ?? []).not.toContain(city.id);

    // 用户与角色授权：查询用户 → 授予城市运营角色 → 列表确认 → 撤销
    const users = await listUsers({ page: 1, pageSize: 100 });
    expect(users.items.some((item) => item.id === adminUserId)).toBe(true);

    const grant = await createRoleGrant({
      user_id: adminUserId,
      role: 'city_operator',
      scope_type: 'city',
      scope_id: city.id,
      reason: 'T07 集成测试授权',
    });
    expect(grant.id).toBeTruthy();
    expect(grant.status).toBe('active');
    const grantList = await listRoleGrants({ userId: adminUserId, page: 1, pageSize: 100 });
    expect(grantList.items.some((item) => item.id === grant.id && item.status === 'active')).toBe(true);

    const revokedGrant = await revokeRoleGrant(grant.id, 'T07 集成测试撤销');
    expect(revokedGrant.status).toBe('revoked');

    // 功能开关：平台级列表 → 切换（生成历史）→ 回滚 → 紧急关闭
    const flags = await listFeatureFlags();
    const cityAgentFlag = flags.find((flag) => flag.feature_key === 'city_agent.enabled' && flag.scope_type === 'global');
    expect(cityAgentFlag).toBeTruthy();
    const startVersion = cityAgentFlag?.version ?? 1;

    const toggled = await putFeatureFlag({
      feature_key: 'city_agent.enabled',
      scope_type: 'global',
      enabled: true,
      reason: 'T07 集成测试开启',
    });
    expect(toggled.enabled).toBe(true);
    expect(toggled.version).toBe(startVersion + 1);

    const historyAfterToggle = await listFeatureFlagHistory({
      featureKey: 'city_agent.enabled',
      page: 1,
      pageSize: 20,
    });
    const toggleHistory = historyAfterToggle.items.find(
      (entry) => entry.feature_flag_id === toggled.id && entry.version === toggled.version,
    );
    expect(toggleHistory).toBeTruthy();
    expect(toggleHistory?.reason).toBe('T07 集成测试开启');
    expect(toggleHistory?.old_value).toMatchObject({ enabled: cityAgentFlag?.enabled ?? false });

    const rolledBack = await rollbackFeatureFlag(
      toggled.id,
      toggleHistory?.version ?? toggled.version,
      'T07 集成测试回滚',
    );
    expect(rolledBack.version).toBe(toggled.version + 1);
    expect(rolledBack.enabled).toBe(cityAgentFlag?.enabled ?? false);

    const killed = await killFeatureFlag('city_agent.enabled', 'T07 集成测试紧急关闭');
    expect(killed.feature_key).toBe('city_agent.enabled');
    expect(killed.version).toBe(rolledBack.version + 1);

    const historyAfterKill = await listFeatureFlagHistory({
      featureKey: 'city_agent.enabled',
      page: 1,
      pageSize: 20,
    });
    expect(historyAfterKill.items.some((entry) => entry.action === 'kill' && entry.reason === 'T07 集成测试紧急关闭')).toBe(true);
    expect(historyAfterKill.items.some((entry) => entry.action === 'rollback')).toBe(true);

    // 试点白名单：新增 → 列表 → 移除
    const entry = await addPilotWhitelist({
      scope_type: 'merchant',
      scope_id: merchant.id,
      note: 'T07 集成测试试点商户',
      expires_at: new Date(Date.now() + 24 * 3600 * 1000).toISOString(),
    });
    expect(entry.scope_type).toBe('merchant');
    expect(entry.scope_id).toBe(merchant.id);
    const whitelist = await listPilotWhitelist({ scopeType: 'merchant', page: 1, pageSize: 100 });
    expect(whitelist.items.some((item) => item.scope_type === 'merchant' && item.scope_id === merchant.id)).toBe(true);
    await removePilotWhitelist('merchant', merchant.id);
    const whitelistAfterRemove = await listPilotWhitelist({ scopeType: 'merchant', page: 1, pageSize: 100 });
    expect(whitelistAfterRemove.items.some((item) => item.scope_type === 'merchant' && item.scope_id === merchant.id)).toBe(false);

    // 审计日志：按动作查询到本次操作
    const audit = await listAuditLogs({ action: 'feature_flag.kill', page: 1, pageSize: 20 });
    expect(audit.items.some((item) => item.action === 'feature_flag.kill' && item.target_id === killed.id)).toBe(true);
    const cityAudit = await listAuditLogs({ action: 'city.create', page: 1, pageSize: 50 });
    expect(cityAudit.items.some((item) => item.target_id === city.id)).toBe(true);

    // 退出登录后令牌失效
    await logoutSession();
    clearAdminToken();
    await expectApiError(fetchAuthMe(), { code: 'UNAUTHENTICATED', status: 401 });
  });

  it('商户管理员：登录成功但后台管理接口返回 FORBIDDEN（菜单/路由隐藏的服务端兜底）', async () => {
    clearAdminToken();
    const login = await loginWithPassword({ username: merchantUsername(), password: merchantPassword() });
    expect(login.roles).toContain('merchant_owner');
    expect(login.merchant_context?.merchant_id).toBeTruthy();

    setAdminToken(login.access_token);
    const me = await fetchAuthMe();
    expect(me.roles).toContain('merchant_owner');
    expect(me.merchant_context?.role).toBe('merchant_owner');

    await expectApiError(listFeatureFlags(), { code: 'FORBIDDEN', status: 403 });
    await expectApiError(listAuditLogs(), { code: 'FORBIDDEN', status: 403 });
    await expectApiError(listCities(), { code: 'FORBIDDEN', status: 403 });

    await logoutSession();
    clearAdminToken();
  });

  it('未登录访问受保护接口返回 UNAUTHENTICATED', async () => {
    clearAdminToken();
    await expectApiError(fetchAuthMe(), { code: 'UNAUTHENTICATED', status: 401 });
    await expectApiError(listFeatureFlags(), { code: 'UNAUTHENTICATED', status: 401 });
  });
});


describe('admin-web 真实后端端到端界面集成（登录 → 总览 → 功能开关；商户管理员菜单隐藏/直访拒绝）', () => {
  afterEach(() => {
    cleanup();
    clearAdminToken();
  });

  it('平台运营通过真实登录页登录，看到总览与探针，进入功能开关并完成一次带原因确认的切换', async () => {
    clearAdminToken();
    renderApp('/login');

    fireEvent.change(await screen.findByLabelText('账号'), { target: { value: platformUsername() } });
    fireEvent.change(screen.getByLabelText('密码'), { target: { value: platformPassword() } });
    fireEvent.click(screen.getByRole('button', { name: '登录' }));

    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(getAdminToken()).toBeTruthy();
    await screen.findByText('服务正常', {}, { timeout: 8000 });
    await screen.findByText('依赖就绪', {}, { timeout: 8000 });
    expect(screen.getByTestId('nav-feature-flags')).toBeTruthy();

    const beforeFlags = await listFeatureFlags();
    const beforePilot = beforeFlags.find((flag) => flag.feature_key === 'pilot.whitelist_only');
    expect(beforePilot).toBeTruthy();

    fireEvent.click(screen.getByTestId('nav-feature-flags'));
    await screen.findByTestId('flag-row-pilot.whitelist_only', {}, { timeout: 8000 });
    fireEvent.click(screen.getByTestId('flag-toggle-pilot.whitelist_only'));
    const reasonInput = await screen.findByLabelText('原因');
    fireEvent.change(reasonInput, { target: { value: 'UI 集成测试切换' } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));

    await waitFor(
      async () => {
        const afterFlags = await listFeatureFlags();
        const afterPilot = afterFlags.find((flag) => flag.feature_key === 'pilot.whitelist_only');
        expect(afterPilot?.enabled).toBe(!beforePilot?.enabled);
        expect(afterPilot?.version).toBe((beforePilot?.version ?? 0) + 1);
      },
      { timeout: 10000 },
    );
  });

  it('商户管理员登录后仅可见总览菜单；直接访问 /feature-flags 显示 FORBIDDEN 且不渲染开关列表', async () => {
    clearAdminToken();
    const login = await loginWithPassword({ username: merchantUsername(), password: merchantPassword() });
    setAdminToken(login.access_token);
    renderApp('/feature-flags');

    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(screen.getByTestId('nav-dashboard')).toBeTruthy();
    expect(screen.queryByTestId('nav-feature-flags')).toBeNull();
    expect(screen.queryByTestId('nav-audit-logs')).toBeNull();

    await screen.findByTestId('forbidden-page', {}, { timeout: 8000 });
    expect(screen.getByText('FORBIDDEN')).toBeTruthy();
    expect(screen.getByText(/当前账号角色无权访问\s*\/feature-flags/)).toBeTruthy();
    expect(screen.queryByTestId('flag-row-pilot.whitelist_only')).toBeNull();
  });
});
