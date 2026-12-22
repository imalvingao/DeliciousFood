// @vitest-environment jsdom
// 真实后端集成测试（T07）：使用真实 Go API + MySQL 隔离库 + packages/api-client 前端封装，
// 验证登录会话、组织/角色/功能开关/白名单/审计契约与商户管理员权限边界。
// 运行前需提供 VITE_API_BASE_URL 与 E2E_* 账号环境变量，禁止在仓库内保存任何真实密码。

import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { createHmac } from 'node:crypto';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { MemoryRouter } from 'react-router-dom';
import { ApiError, unwrapApiResult } from 'api-client';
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
  api,
  decideModerationAppeal,
  fetchAdminAnalyticsOverview,
  fetchAdminDashboard,
  fetchAiStatus,
  fetchMerchantDashboard,
  listAdminContents,
  listAdminDistributionTasks,
  listChannels,
  listChannelAccounts,
  createChannelAccount,
  createContentLicense,
  revokeContentLicense,
  listContentPool,
  createDistributionTask,
  listDistributionTasks,
  getDistributionTask,
  getDistributionTaskAttribution,
  listModerationCases,
  listReconcileCases,
  resolveModerationCase,
  resolveReconcileCase,
  reviewAdminContent,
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


// ---- T17：审核 / 申诉 / 对账 / 看板与 AI / 分发降级（真实 Go API + 隔离 MySQL 库） ----

function t17Suffix(): string {
  return `${Date.now().toString(36).toUpperCase()}${Math.random().toString(36).slice(2, 6).toUpperCase()}`;
}

type T17FeatureKey = Parameters<typeof putFeatureFlag>[0]['feature_key'];

function t17Defined<T>(value: T | undefined, label: string): NonNullable<T> {
  if (value === undefined || value === null) {
    throw new Error(`${label} 响应为空`);
  }
  return value as NonNullable<T>;
}

async function t17SetFlag(key: T17FeatureKey, enabled: boolean, reason: string): Promise<void> {
  const flags = await listFeatureFlags();
  const current = flags.find((flag) => flag.feature_key === key && flag.scope_type === 'global');
  if (current && current.enabled === enabled) return;
  await putFeatureFlag({ feature_key: key, scope_type: 'global', enabled, reason });
}

async function t17RestoreFlags(original: Array<{ key: T17FeatureKey; enabled: boolean }>): Promise<void> {
  for (const item of original) {
    try {
      await t17SetFlag(item.key, item.enabled, 'T17 集成测试恢复开关');
    } catch {
      // 恢复失败不掩盖用例原始断言结果。
    }
  }
}

const t17TokenCache = new Map<string, string>();

async function t17LoginToken(username: string, password: string): Promise<string> {
  const cached = t17TokenCache.get(username);
  if (cached) return cached;
  const login = await loginWithPassword({ username, password });
  t17TokenCache.set(username, login.access_token);
  return login.access_token;
}

function signMockCallback(raw: string, secret: string): string {
  return createHmac('sha256', secret).update(raw).digest('hex');
}

describe('admin-web 真实后端 T17 集成（审核 / 申诉 / 对账 / 降级）', () => {
  afterEach(() => {
    cleanup();
    clearAdminToken();
  });

  it('审核队列、内容审核、举报处理与申诉裁决全链路（真实 API + 审计留痕）', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    const merchantToken = await t17LoginToken(merchantUsername(), merchantPassword());
    setAdminToken(adminToken);

    const flagsBefore = await listFeatureFlags();
    const pilotBefore = flagsBefore.find(
      (flag) => flag.feature_key === 'pilot.whitelist_only' && flag.scope_type === 'global',
    )?.enabled ?? false;
    const autoApproveBefore = flagsBefore.find(
      (flag) => flag.feature_key === 'moderation.auto_approve' && flag.scope_type === 'global',
    )?.enabled ?? true;
    const suffix = t17Suffix();
    const title = `T17集成测试待审内容-${suffix}`;

    try {
      await t17SetFlag('pilot.whitelist_only', false, 'T17 集成测试临时关闭白名单');
      await t17SetFlag('moderation.auto_approve', false, 'T17 集成测试关闭内容自动通过');

      // 商户发布内容 → 因关闭自动通过进入 pending（不伪造数据，走真实内容接口）
      setAdminToken(merchantToken);
      const pending = t17Defined(
        unwrapApiResult(
          await api.POST('/v1/merchant/contents', {
            body: { type: 'announcement', title, body: 'T17 集成测试内容' },
          }),
        ),
        '创建待审内容',
      );
      expect(pending.review_status).toBe('pending');
      expect(pending.published_at ?? null).toBeNull();

      // 平台管理员：内容审核列表 → 审核通过
      setAdminToken(adminToken);
      const pendingList = await listAdminContents({ page: 1, pageSize: 100, reviewStatus: 'pending' });
      expect(pendingList.items.some((item) => item.id === pending.id)).toBe(true);
      const approved = await reviewAdminContent(pending.id, {
        resolution: 'approve',
        note: 'T17 集成测试审核通过',
      });
      expect(approved.review_status).toBe('approved');
      expect(approved.published_at).toBeTruthy();

      // 商户举报内容 → open 工单 → 平台 uphold 处理
      setAdminToken(merchantToken);
      const report = t17Defined(
        unwrapApiResult(
          await api.POST('/v1/moderation/reports', {
            body: {
              target_type: 'content',
              target_id: pending.id,
              reason: `T17集成测试举报-${suffix}`,
            },
          }),
        ),
        '创建举报工单',
      );
      expect(report.id).toBeTruthy();
      expect(report.status).toBe('open');

      setAdminToken(adminToken);
      const openCases = await listModerationCases({
        status: 'open',
        targetType: 'content_post',
        page: 1,
        pageSize: 100,
      });
      expect(openCases.items.some((item) => item.id === report.id)).toBe(true);
      const resolved = await resolveModerationCase(report.id, {
        resolution: 'uphold',
        note: 'T17 集成测试维持举报',
      });
      expect(resolved.status).toBe('resolved');
      expect(resolved.resolution).toBe('uphold');

      // 商户作为举报人/内容作者提交申诉 → 新工单通过审计日志建立 appeal_of 关联
      setAdminToken(merchantToken);
      const appeal = t17Defined(
        unwrapApiResult(
          await api.POST('/v1/moderation/cases/{id}/appeal', {
            params: { path: { id: report.id } },
            body: { reason: `T17集成测试申诉-${suffix}` },
          }),
        ),
        '创建申诉工单',
      );
      expect(appeal.id).toBeTruthy();
      expect(appeal.id).not.toBe(report.id);
      expect(appeal.status).toBe('open');

      setAdminToken(adminToken);
      const appealLogs = await listAuditLogs({ action: 'moderation.case.appeal', page: 1, pageSize: 100 });
      const appealLog = appealLogs.items.find((item) => item.target_id === report.id);
      expect(appealLog).toBeTruthy();
      expect((appealLog?.after_json as Record<string, unknown> | undefined)?.appeal_case_id).toBe(appeal.id);

      const appealDecision = await decideModerationAppeal(appeal.id, {
        resolution: 'restore',
        note: 'T17 集成测试申诉通过',
      });
      expect(appealDecision.status).toBe('resolved');
      expect(appealDecision.resolution).toBe('restore');

      const resolveLogs = await listAuditLogs({ action: 'moderation.case.resolve', page: 1, pageSize: 100 });
      expect(resolveLogs.items.some((item) => item.target_id === report.id)).toBe(true);
      const decideLogs = await listAuditLogs({
        action: 'moderation.case.appeal_decide',
        page: 1,
        pageSize: 100,
      });
      expect(decideLogs.items.some((item) => item.target_id === appeal.id)).toBe(true);
    } finally {
      setAdminToken(adminToken);
      await t17RestoreFlags([
        { key: 'moderation.auto_approve', enabled: autoApproveBefore },
        { key: 'pilot.whitelist_only', enabled: pilotBefore },
      ]);
    }
  });

  it('异常对账：孤儿回调生成 open 工单 → 列表筛选 → 处理为 ignored → 审计留痕与重复处理冲突', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const mockSecret = requiredEnv('E2E_MOCK_PAYMENT_SECRET');
    const suffix = t17Suffix();

    const before = await listReconcileCases({ status: 'open', page: 1, pageSize: 100 });
    const beforeIds = new Set(before.items.map((item) => item.id));

    // 真实 mock 支付回调（HMAC 验签）：未知外部单号 → orphan_callback 对账工单
    const payload = {
      external_ref: `MOCK-PAY-T17-${suffix}`,
      amount_fen: 500,
      status: 'success',
    };
    const raw = JSON.stringify(payload);
    const callback = t17Defined(
      unwrapApiResult(
        await api.POST('/v1/payments/callback/{provider}', {
          params: { path: { provider: 'mock' } },
          body: payload,
          headers: { 'X-Mock-Signature': signMockCallback(raw, mockSecret) },
        }),
      ),
      '支付回调响应',
    );
    expect(callback.code).toBe('SUCCESS');

    const after = await listReconcileCases({ status: 'open', page: 1, pageSize: 100 });
    const created = after.items.find((item) => !beforeIds.has(item.id));
    expect(created).toBeTruthy();
    expect(created?.type).toBe('orphan_callback');
    expect(created?.status).toBe('open');
    expect(created?.actual_amount_fen).toBe(500);
    expect(created?.provider).toBe('mock');

    const ignored = await resolveReconcileCase(created?.id as string, {
      status: 'ignored',
      resolution: `T17 集成测试忽略孤儿回调-${suffix}`,
    });
    expect(ignored.status).toBe('ignored');
    expect(ignored.resolution).toBe(`T17 集成测试忽略孤儿回调-${suffix}`);

    const openAfter = await listReconcileCases({ status: 'open', page: 1, pageSize: 100 });
    expect(openAfter.items.some((item) => item.id === created?.id)).toBe(false);
    const resolvedList = await listReconcileCases({ status: 'ignored', page: 1, pageSize: 100 });
    expect(resolvedList.items.some((item) => item.id === created?.id)).toBe(true);

    const audit = await listAuditLogs({ action: 'reconcile_case.resolve', page: 1, pageSize: 100 });
    expect(audit.items.some((item) => item.target_id === created?.id)).toBe(true);

    await expectApiError(
      resolveReconcileCase(created?.id as string, {
        status: 'resolved',
        resolution: 'T17 重复处理应冲突',
      }),
      { code: 'INVALID_STATE_TRANSITION', status: 409 },
    );
  });

  it('界面端到端：/moderation 内容审核队列通过内容（真实 API）', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    const merchantToken = await t17LoginToken(merchantUsername(), merchantPassword());
    setAdminToken(adminToken);
    const flagsBefore = await listFeatureFlags();
    const pilotBefore = flagsBefore.find(
      (flag) => flag.feature_key === 'pilot.whitelist_only' && flag.scope_type === 'global',
    )?.enabled ?? false;
    const autoApproveBefore = flagsBefore.find(
      (flag) => flag.feature_key === 'moderation.auto_approve' && flag.scope_type === 'global',
    )?.enabled ?? true;
    const suffix = t17Suffix();
    const title = `T17界面审核内容-${suffix}`;

    try {
      await t17SetFlag('pilot.whitelist_only', false, 'T17 UI 集成测试关闭白名单');
      await t17SetFlag('moderation.auto_approve', false, 'T17 UI 集成测试关闭自动通过');
      setAdminToken(merchantToken);
      const created = t17Defined(
        unwrapApiResult(
          await api.POST('/v1/merchant/contents', {
            body: { type: 'note', title, body: 'T17 UI 集成测试正文' },
          }),
        ),
        '创建待审内容',
      );
      expect(created.review_status).toBe('pending');

      setAdminToken(adminToken);
      renderApp('/moderation');
      await screen.findByTestId('moderation-page', {}, { timeout: 8000 });
      fireEvent.click(screen.getByTestId('moderation-contents-tab'));
      const approveButton = await screen.findByTestId(
        `content-approve-btn-${created.id}`,
        {},
        { timeout: 8000 },
      );
      fireEvent.click(approveButton);
      fireEvent.change(await screen.findByLabelText('审核理由'), {
        target: { value: 'T17 UI 集成测试审核通过' },
      });
      fireEvent.click(screen.getByRole('button', { name: '确认通过' }));

      await waitFor(
        async () => {
          const approvedList = await listAdminContents({
            page: 1,
            pageSize: 100,
            reviewStatus: 'approved',
          });
          expect(approvedList.items.some((item) => item.id === created.id)).toBe(true);
        },
        { timeout: 10000 },
      );
    } finally {
      cleanup();
      setAdminToken(adminToken);
      await t17RestoreFlags([
        { key: 'moderation.auto_approve', enabled: autoApproveBefore },
        { key: 'pilot.whitelist_only', enabled: pilotBefore },
      ]);
    }
  });

  it('界面端到端：/reconcile 处理真实孤儿回调对账工单（真实 API）', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const mockSecret = requiredEnv('E2E_MOCK_PAYMENT_SECRET');
    const suffix = t17Suffix();

    const before = await listReconcileCases({ status: 'open', page: 1, pageSize: 100 });
    const beforeIds = new Set(before.items.map((item) => item.id));
    const payload = {
      external_ref: `MOCK-PAY-T17-UI-${suffix}`,
      amount_fen: 700,
      status: 'success',
    };
    t17Defined(
      unwrapApiResult(
        await api.POST('/v1/payments/callback/{provider}', {
          params: { path: { provider: 'mock' } },
          body: payload,
          headers: { 'X-Mock-Signature': signMockCallback(JSON.stringify(payload), mockSecret) },
        }),
      ),
      '支付回调响应',
    );
    const after = await listReconcileCases({ status: 'open', page: 1, pageSize: 100 });
    const created = after.items.find((item) => !beforeIds.has(item.id));
    expect(created).toBeTruthy();

    renderApp('/reconcile');
    await screen.findByTestId('reconcile-page', {}, { timeout: 8000 });
    const resolveButton = await screen.findByTestId(
      `reconcile-resolve-btn-${created?.id}`,
      {},
      { timeout: 8000 },
    );
    fireEvent.click(resolveButton);
    fireEvent.change(await screen.findByLabelText('处理说明'), {
      target: { value: 'T17 UI 集成测试已人工核对' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认处理' }));

    await waitFor(
      async () => {
        const resolvedList = await listReconcileCases({ status: 'resolved', page: 1, pageSize: 100 });
        const matched = resolvedList.items.find((item) => item.id === created?.id);
        expect(matched).toBeTruthy();
        expect(matched?.resolution).toBe('T17 UI 集成测试已人工核对');
      },
      { timeout: 10000 },
    );
  });

  it('看板/分析接口未实现（待 T20 交付）：返回 501 时页面展示能力未接入提示且不崩溃；已交付的 AI/渠道/分发接口真实可达', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);

    const allowNotImplementedOrSuccess = async (promise: Promise<unknown>) => {
      try {
        const value = await promise;
        expect(value).toBeTruthy();
      } catch (error) {
        expect(error).toBeInstanceOf(ApiError);
        const apiError = error as ApiError;
        expect(apiError.status).toBe(501);
        expect(apiError.code).toBe('NOT_IMPLEMENTED');
      }
    };

    await allowNotImplementedOrSuccess(fetchAdminDashboard());
    await allowNotImplementedOrSuccess(fetchAdminAnalyticsOverview());

    // T18/T19/T20 已交付接口不再返回 501：真实请求应正常返回（不冒充未接入）
    expect(await fetchAiStatus()).toBeTruthy();
    const adminTasks = await listAdminDistributionTasks({ page: 1, pageSize: 10 });
    expect(Array.isArray(adminTasks.items)).toBe(true);
    const distributionTasks = await listDistributionTasks({ page: 1, pageSize: 10 });
    expect(Array.isArray(distributionTasks.items)).toBe(true);
    const channels = await listChannels();
    expect(channels.map((item) => item.code)).toEqual(
      expect.arrayContaining(['mock', 'wechat', 'douyin']),
    );

    const pages: Array<{ path: string; testId: string }> = [
      { path: '/dashboard', testId: 'platform-dashboard' },
      { path: '/analytics', testId: 'analytics-page' },
    ];
    for (const page of pages) {
      cleanup();
      renderApp(page.path);
      await screen.findByTestId(page.testId, {}, { timeout: 8000 });
      const notices = await screen.findAllByTestId('capability-not-implemented', {}, { timeout: 8000 });
      expect(notices.length).toBeGreaterThan(0);
      expect(notices[0]?.textContent ?? '').toMatch(/尚未接入/);
    }

    // 商户视角看板：/v1/merchant/dashboard 未实现时同样展示降级提示
    cleanup();
    const merchantToken = await t17LoginToken(merchantUsername(), merchantPassword());
    setAdminToken(merchantToken);
    await allowNotImplementedOrSuccess(fetchMerchantDashboard());
    renderApp('/dashboard');
    await screen.findByTestId('merchant-dashboard', {}, { timeout: 8000 });
    const merchantNotices = await screen.findAllByTestId('capability-not-implemented', {}, {
      timeout: 8000,
    });
    expect(merchantNotices.length).toBeGreaterThan(0);
    await screen.findByText('服务正常', {}, { timeout: 8000 });
  });
});

// ---- T19：渠道能力矩阵 / 渠道账号 / 内容池与授权 / 分发任务人工发布全流程 ----

describe('admin-web 真实后端 T19 集成（渠道矩阵 / 渠道账号 / 内容池授权 / 分发任务人工发布全流程）', () => {
  afterEach(() => {
    cleanup();
    clearAdminToken();
  });

  it('真实 API + 界面：内容池与授权撤回、账号脱敏、审核→待发布→人工发布回填→已发布、归因缺失提示与授权撤回级联', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    const merchantToken = await t17LoginToken(merchantUsername(), merchantPassword());
    setAdminToken(adminToken);

    const flagsBefore = await listFeatureFlags();
    const flagEnabled = (key: string, fallback: boolean): boolean =>
      flagsBefore.find((flag) => flag.feature_key === key && flag.scope_type === 'global')?.enabled ??
      fallback;
    const originalFlags: Array<{ key: T17FeatureKey; enabled: boolean }> = [
      { key: 'channel.external', enabled: flagEnabled('channel.external', false) },
      { key: 'content.publish', enabled: flagEnabled('content.publish', true) },
      { key: 'pilot.whitelist_only', enabled: flagEnabled('pilot.whitelist_only', true) },
      { key: 'moderation.auto_approve', enabled: flagEnabled('moderation.auto_approve', false) },
    ];
    const suffix = t17Suffix();
    const contentTitle = `TEST_T19内容-${suffix}`;
    const taskTitle = `TEST_T19任务-${suffix}`;
    const accountName = `TEST_T19账号-${suffix}`;
    const tokenRef = `vault://test-t19/${suffix}/access`;

    try {
      await t17SetFlag('channel.external', true, 'T19 集成测试临时开启外部渠道开关');
      await t17SetFlag('content.publish', true, 'T19 集成测试确保内容发布开关开启');
      await t17SetFlag('pilot.whitelist_only', false, 'T19 集成测试临时关闭白名单');
      await t17SetFlag('moderation.auto_approve', false, 'T19 集成测试关闭内容自动通过');

      // 商户创建内容 → 平台管理员审核通过
      setAdminToken(merchantToken);
      const pending = t17Defined(
        unwrapApiResult(
          await api.POST('/v1/merchant/contents', {
            body: { type: 'announcement', title: contentTitle, body: 'T19 集成测试内容正文' },
          }),
        ),
        '创建 T19 内容',
      );
      setAdminToken(adminToken);
      const approved = await reviewAdminContent(pending.id, {
        resolution: 'approve',
        note: 'T19 集成测试审核通过',
      });
      expect(approved.review_status).toBe('approved');
      const merchantId = pending.merchant_id;
      expect(merchantId).toBeTruthy();

      // 城市内容池授权：city_operator 授权到有效城市，内容进入内容池
      const cities = await listCities({ page: 1, pageSize: 100 });
      const city = cities.items.find((item) => item.status === 'active');
      expect(city).toBeTruthy();
      const cityId = city?.id as string;
      const poolLicense = await createContentLicense(pending.id, {
        licensee_type: 'city_operator',
        licensee_id: cityId,
        scope: 'city_pool',
      });
      expect(poolLicense.status).toBe('active');
      const poolBefore = await listContentPool({ page: 1, pageSize: 100, cityId });
      expect(poolBefore.items.some((item) => item.id === pending.id)).toBe(true);

      // 渠道分发授权：与商户账号归属匹配
      const distLicense = await createContentLicense(pending.id, {
        licensee_type: 'merchant',
        licensee_id: merchantId,
        scope: 'channel_distribution',
      });
      expect(distLicense.status).toBe('active');

      // 渠道能力矩阵：真实接口返回固定渠道与能力详情
      const channels = await listChannels();
      expect(channels.map((item) => item.code)).toEqual(
        expect.arrayContaining(['mock', 'wechat', 'douyin']),
      );
      const wechat = channels.find((item) => item.code === 'wechat');
      expect(wechat?.capability_details?.publish?.status).toBe('unsupported');

      // 渠道账号：仅保存令牌引用，响应不泄露引用或明文
      const account = await createChannelAccount({
        channel_code: 'wechat',
        owner_type: 'merchant',
        owner_id: merchantId,
        display_name: accountName,
        external_account_id: `ext-${suffix}`,
        access_token_ref: tokenRef,
      });
      expect(account.status).toBe('active');
      expect(account.auth_status).toBe('authorized');
      expect(JSON.stringify(account)).not.toContain(tokenRef);
      expect(JSON.stringify(account)).not.toContain('credential_ref');
      const accountList = await listChannelAccounts({
        page: 1,
        pageSize: 100,
        ownerType: 'merchant',
        ownerId: merchantId,
      });
      expect(accountList.items.some((item) => item.id === account.id)).toBe(true);
      expect(JSON.stringify(accountList)).not.toContain(tokenRef);

      // 界面：/distribution-tasks 标签页（不新增路由）
      renderApp('/distribution-tasks');
      await screen.findByTestId('distribution-tasks-page', {}, { timeout: 8000 });

      // 内容池与授权：内容池展示已授权内容；界面撤回 city_pool 授权后内容立即移出内容池
      fireEvent.click(screen.getByRole('tab', { name: '内容池与授权' }));
      expect(await screen.findByText(contentTitle, {}, { timeout: 8000 })).toBeTruthy();
      expect(await screen.findByTestId(`license-id-${poolLicense.id}`)).toBeTruthy();
      fireEvent.click(await screen.findByTestId(`license-revoke-${poolLicense.id}`));
      expect(await screen.findByText(`撤回内容授权 · ${poolLicense.id}`)).toBeTruthy();
      fireEvent.click(screen.getByRole('button', { name: '确认撤回' }));
      await waitFor(
        async () => {
          const poolAfter = await listContentPool({ page: 1, pageSize: 100, cityId });
          expect(poolAfter.items.some((item) => item.id === pending.id)).toBe(false);
        },
        { timeout: 10000 },
      );

      // 渠道账号矩阵：展示账号与脱敏占位，不渲染令牌引用值
      fireEvent.click(screen.getByRole('tab', { name: '渠道账号矩阵' }));
      expect(await screen.findByText(accountName, {}, { timeout: 8000 })).toBeTruthy();
      expect(await screen.findByTestId(`account-credential-masked-${account.id}`)).toBeTruthy();
      expect(screen.queryByText(tokenRef)).toBeNull();
      expect(screen.queryByText(/vault:\/\/test-t19/)).toBeNull();

      // 分发任务：界面创建草稿 → 提交审核 → 审核通过 → 待发布 → 人工发布回填 → 已发布
      fireEvent.click(screen.getByRole('tab', { name: '分发任务' }));
      fireEvent.click(await screen.findByTestId('distribution-create-button'));
      expect(
        await screen.findByText('新建分发任务', { selector: '.ant-modal-title' }),
      ).toBeTruthy();
      fireEvent.change(screen.getByLabelText('内容 ID'), { target: { value: pending.id } });
      fireEvent.mouseDown(screen.getByLabelText('渠道账号'));
      fireEvent.click(await screen.findByText(`${accountName} · wechat · 归属 merchant`));
      fireEvent.change(screen.getByLabelText('标题'), { target: { value: taskTitle } });
      fireEvent.click(screen.getByRole('button', { name: '创建草稿' }));

      const rowOfTask = (): HTMLElement => {
        const titleNode = screen.getByText(taskTitle);
        const row = titleNode.closest('tr');
        if (!row) throw new Error('未找到分发任务行');
        return row as HTMLElement;
      };

      expect(await screen.findByText(taskTitle, {}, { timeout: 8000 })).toBeTruthy();
      await waitFor(
        () => {
          expect(within(rowOfTask()).getByRole('button', { name: '提交审核' })).toBeTruthy();
        },
        { timeout: 8000 },
      );
      fireEvent.click(within(rowOfTask()).getByRole('button', { name: '提交审核' }));

      await waitFor(
        async () => {
          const pendingList = await listDistributionTasks({
            status: 'pending_review',
            page: 1,
            pageSize: 100,
          });
          expect(pendingList.items.some((item) => item.title === taskTitle)).toBe(true);
        },
        { timeout: 10000 },
      );
      await waitFor(
        () => {
          expect(within(rowOfTask()).getByRole('button', { name: '通过' })).toBeTruthy();
        },
        { timeout: 10000 },
      );
      fireEvent.click(within(rowOfTask()).getByRole('button', { name: '通过' }));
      expect(await screen.findByText(/审核通过分发任务 ·/)).toBeTruthy();
      fireEvent.click(screen.getByRole('button', { name: '确认通过' }));

      await waitFor(
        () => {
          expect(within(rowOfTask()).getByRole('button', { name: '人工发布回填' })).toBeTruthy();
        },
        { timeout: 10000 },
      );
      fireEvent.click(within(rowOfTask()).getByRole('button', { name: '人工发布回填' }));
      expect(await screen.findByText(/人工发布结果回填 ·/)).toBeTruthy();
      fireEvent.change(screen.getByLabelText('渠道侧发布 ID（publish_ref）'), {
        target: { value: `wx-ref-${suffix}` },
      });
      fireEvent.change(screen.getByLabelText('发布链接（publish_url）'), {
        target: { value: `https://example.com/test-t19/${suffix}` },
      });
      fireEvent.click(screen.getByRole('button', { name: '确认回填' }));

      let publishedTaskId = '';
      await waitFor(
        async () => {
          const publishedList = await listDistributionTasks({
            status: 'published',
            page: 1,
            pageSize: 100,
          });
          const matched = publishedList.items.find((item) => item.title === taskTitle);
          expect(matched).toBeTruthy();
          expect(matched?.publish_ref).toBe(`wx-ref-${suffix}`);
          expect(matched?.publish_url).toBe(`https://example.com/test-t19/${suffix}`);
          publishedTaskId = matched?.id as string;
        },
        { timeout: 15000 },
      );

      await waitFor(
        () => {
          expect(within(rowOfTask()).getByText('已发布')).toBeTruthy();
        },
        { timeout: 10000 },
      );

      // 详情与归因：无归因事件时 available=false，展示说明且不编造计数
      fireEvent.click(within(rowOfTask()).getByRole('button', { name: '详情 / 归因' }));
      expect(await screen.findByText(`分发任务详情 · ${publishedTaskId}`)).toBeTruthy();
      expect(
        await screen.findByTestId('distribution-attribution-unavailable', {}, { timeout: 8000 }),
      ).toBeTruthy();
      expect(screen.queryByTestId('attribution-views')).toBeNull();
      const attribution = await getDistributionTaskAttribution(publishedTaskId);
      expect(attribution.available).toBe(false);
      expect(attribution.note).toBeTruthy();
      fireEvent.click(screen.getByRole('button', { name: '关闭' }));

      // 撤回 channel_distribution 授权：已发布任务保持 published 并记录 license_revoked 通知
      const revokedDist = await revokeContentLicense(distLicense.id);
      expect(revokedDist.status).toBe('revoked');
      const publishedAfterRevoke = await getDistributionTask(publishedTaskId);
      expect(publishedAfterRevoke.status).toBe('published');
      expect(
        (publishedAfterRevoke.publish_result as Record<string, unknown> | undefined)
          ?.license_revoked,
      ).toBe(true);

      // 新建第二个草稿任务（隐式授权），撤回其授权后未发布任务级联 withdrawn
      const draftTask = await createDistributionTask({
        content_id: pending.id,
        channel_account_id: account.id,
        title: `TEST_T19级联任务-${suffix}`,
      });
      expect(draftTask.status).toBe('draft');
      const implicitLicenseId = draftTask.content_license_id;
      expect(implicitLicenseId).toBeTruthy();
      await revokeContentLicense(implicitLicenseId as string);
      const cascadedTask = await getDistributionTask(draftTask.id);
      expect(cascadedTask.status).toBe('withdrawn');

      // 界面撤回已发布任务（published → withdrawn）
      fireEvent.click(within(rowOfTask()).getByRole('button', { name: '撤回' }));
      expect(await screen.findByText(`撤回分发任务 · ${publishedTaskId}`)).toBeTruthy();
      fireEvent.click(screen.getByRole('button', { name: '确认撤回' }));
      await waitFor(
        async () => {
          const taskAfterWithdraw = await getDistributionTask(publishedTaskId);
          expect(taskAfterWithdraw.status).toBe('withdrawn');
        },
        { timeout: 10000 },
      );
    } finally {
      setAdminToken(adminToken);
      await t17RestoreFlags(originalFlags);
    }
  });

  it('channel.external=false 时渠道矩阵/渠道账号矩阵提示只读，登记账号被开关拒绝', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const flagsBefore = await listFeatureFlags();
    const externalBefore =
      flagsBefore.find(
        (flag) => flag.feature_key === 'channel.external' && flag.scope_type === 'global',
      )?.enabled ?? false;
    const suffix = t17Suffix();

    try {
      await t17SetFlag('channel.external', false, 'T19 集成测试关闭外部渠道开关验证只读');

      const channels = await listChannels();
      const externalChannel = channels.find((item) => item.is_external === true);
      expect(externalChannel).toBeTruthy();
      expect(externalChannel?.enabled).toBe(false);
      expect(externalChannel?.note ?? '').toContain('channel.external');

      await expectApiError(
        createChannelAccount({
          channel_code: 'mock',
          owner_type: 'platform',
          owner_id: '',
          display_name: `TEST_T19只读账号-${suffix}`,
          access_token_ref: `vault://test-t19/disabled/${suffix}`,
        }),
        { code: 'FEATURE_DISABLED', status: 403 },
      );

      renderApp('/distribution-tasks');
      await screen.findByTestId('distribution-tasks-page', {}, { timeout: 8000 });

      fireEvent.click(screen.getByRole('tab', { name: '渠道能力矩阵' }));
      expect(
        await screen.findByTestId('channel-external-disabled-notice', {}, { timeout: 8000 }),
      ).toBeTruthy();

      fireEvent.click(screen.getByRole('tab', { name: '渠道账号矩阵' }));
      expect(
        await screen.findByTestId('channel-accounts-readonly-notice', {}, { timeout: 8000 }),
      ).toBeTruthy();
      expect((screen.getByTestId('account-create-button') as HTMLButtonElement).disabled).toBe(
        true,
      );
    } finally {
      setAdminToken(adminToken);
      await t17RestoreFlags([{ key: 'channel.external', enabled: externalBefore }]);
    }
  });
});
