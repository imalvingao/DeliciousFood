// @vitest-environment jsdom
// 真实后端集成测试（T07）：使用真实 Go API + MySQL 隔离库 + packages/api-client 前端封装，
// 验证登录会话、组织/角色/功能开关/白名单/审计契约与商户管理员权限边界。
// 运行前需提供 VITE_API_BASE_URL 与 E2E_* 账号环境变量，禁止在仓库内保存任何真实密码。

import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { createHmac } from 'node:crypto';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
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
  listAiAdvice,
  listModerationCases,
  listReconcileCases,
  resolveModerationCase,
  resolveReconcileCase,
  reviewAdminContent,
  createAiAdvice,
  getAiAdvice,
  approveAiAdvice,
  rejectAiAdvice,
  feedbackAiAdvice,
  listAdminKnowledgeEntries,
  createKnowledgeEntry,
  reviewKnowledgeEntry,
  publishKnowledgeEntry,
  archiveKnowledgeEntry,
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

  it('T18/T19 未实现与看板/分析接口：接口返回 501 时页面展示能力未接入提示且不崩溃', async () => {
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
    await allowNotImplementedOrSuccess(listAdminDistributionTasks({ page: 1, pageSize: 10 }));

    const pages: Array<{ path: string; testId: string }> = [
      { path: '/dashboard', testId: 'platform-dashboard' },
      { path: '/analytics', testId: 'analytics-page' },
      { path: '/distribution-tasks', testId: 'distribution-tasks-page' },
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


// ---- T21：AI 助手界面（AI 建议复核 / 城市助手与内容计划 / 知识条目生命周期） ----

async function t21PollAdvice(jobId: string): Promise<Awaited<ReturnType<typeof getAiAdvice>>> {
  let latest = await getAiAdvice(jobId);
  for (let attempt = 0; attempt < 60; attempt += 1) {
    if (latest.status === 'succeeded' || latest.status === 'failed') return latest;
    await new Promise((resolve) => setTimeout(resolve, 250));
    latest = await getAiAdvice(jobId);
  }
  return latest;
}

describe('admin-web 真实后端 T21 集成（AI 建议 / 城市助手 / 知识条目，真实 Go API + MySQL + worker）', () => {
  afterEach(() => {
    cleanup();
    clearAdminToken();
  });

  it('AI 建议接口全链路：生成（异步任务轮询）→ 证据窗口/样本量/不确定性/降级标记 → 审批/驳回/反馈', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);

    const status = await fetchAiStatus();
    expect(['ok', 'degraded', 'disabled']).toContain(status.status);
    expect(status.assistants?.city).toBe(true);
    const providerDegraded = status.status === 'degraded' || status.status === 'disabled';

    const cities = await listCities({ page: 1, pageSize: 100 });
    const city = cities.items[0];
    expect(city?.id).toBeTruthy();
    const suffix = t17Suffix();

    // 生成城市助手内容计划：POST 202 → 轮询 GET /v1/ai/advice/{job_id}
    const accepted = await createAiAdvice({
      assistant_type: 'city',
      task_type: 'city.content_plan',
      scope_type: 'city',
      scope_id: city?.id as string,
      constraints: { topic: `T21集成测试主题-${suffix}` },
    });
    expect(accepted.job_id).toBeTruthy();
    expect(['queued', 'running']).toContain(accepted.status);
    const advice = await t21PollAdvice(accepted.job_id);
    expect(advice.status).toBe('succeeded');
    expect(advice.id).not.toBe(accepted.job_id);
    expect(advice.task_type).toBe('city.content_plan');
    expect(advice.scope_type).toBe('city');
    expect(advice.scope_id).toBe(city?.id);

    const content = advice.content_json as Record<string, unknown>;
    expect(Array.isArray(content.days)).toBe(true);
    expect((content.days as unknown[]).length).toBe(7);
    const evidence = content.evidence as { window_start?: string; window_end?: string; sample_size?: number } | undefined;
    expect(evidence?.window_start).toBeTruthy();
    expect(evidence?.window_end).toBeTruthy();
    expect(typeof evidence?.sample_size).toBe('number');
    expect(advice.evidence_window).toBeTruthy();
    expect(typeof advice.sample_size).toBe('number');
    expect(advice.uncertainty_note).toBeTruthy();
    if (providerDegraded) {
      expect(advice.degraded).toBe(true);
      expect(content.notice).toBe('AI 模型未配置，以下为模板化结果');
    } else {
      expect(advice.degraded).toBe(false);
      expect(content.notice ?? '').toBe('');
    }

    // 列表筛选（assistant_type=city + scope_id）可查到刚生成的建议
    const list = await listAiAdvice({
      page: 1,
      pageSize: 50,
      assistantType: 'city',
      scopeType: 'city',
      scopeId: city?.id,
    });
    expect(list.items.some((item) => item.id === advice.id)).toBe(true);

    // 审批通过（仅 generated → approved）
    const approved = await approveAiAdvice(advice.id, 'T21 集成测试审批通过');
    expect(approved.approval_status).toBe('approved');
    expect(approved.approved_by).toBeTruthy();

    // 重复审批返回 409
    await expectApiError(approveAiAdvice(advice.id, '重复审批'), {
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
    });

    // 反馈：记录 adopted / effect_note，不改变审批状态
    const feedback = await feedbackAiAdvice(advice.id, {
      adopted: true,
      effect_note: 'T21 集成测试：按建议排期后内容互动提升',
      rating: 4,
    });
    expect(feedback.feedback).toMatchObject({
      adopted: true,
      effect_note: 'T21 集成测试：按建议排期后内容互动提升',
      rating: 4,
    });
    expect(feedback.approval_status).toBe('approved');
    const reRead = await getAiAdvice(advice.id);
    expect(reRead.feedback).toMatchObject({ adopted: true, rating: 4 });

    // 驳回：理由必填，成功写入 rejected
    const acceptedReject = await createAiAdvice({
      assistant_type: 'city',
      task_type: 'city.training_task',
      scope_type: 'city',
      scope_id: city?.id as string,
    });
    const rejectTarget = await t21PollAdvice(acceptedReject.job_id);
    expect(rejectTarget.status).toBe('succeeded');
    await expectApiError(rejectAiAdvice(rejectTarget.id, '   '), {
      code: 'VALIDATION_FAILED',
      status: 400,
    });
    const rejected = await rejectAiAdvice(rejectTarget.id, `T21 集成测试驳回-${suffix}`);
    expect(rejected.approval_status).toBe('rejected');
  });

  it('知识条目接口全链路：新建草稿 → 提交审核 → 发布 → 归档，及驳回退回草稿与状态冲突', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const suffix = t17Suffix();

    const draft = await createKnowledgeEntry({
      category: 'T21运营规范',
      title: `T21集成测试知识-${suffix}`,
      content: 'T21 集成测试知识正文：证据窗口与不确定性必须随建议展示。',
      tags: ['T21', 'AI'],
    });
    expect(draft.status).toBe('draft');
    expect(draft.version).toBe(1);
    expect(draft.title).toBe(`T21集成测试知识-${suffix}`);

    const listDraft = await listAdminKnowledgeEntries({ status: 'draft', page: 1, pageSize: 100 });
    expect(listDraft.items.some((item) => item.id === draft.id)).toBe(true);

    // 草稿 → 提交审核（approve resolution → in_review）
    const inReview = await reviewKnowledgeEntry(draft.id, {
      resolution: 'approve',
      note: 'T21 集成测试提交审核',
    });
    expect(inReview.status).toBe('in_review');

    // 待审核 → 发布会递增版本并写入 published_at
    const published = await publishKnowledgeEntry(draft.id);
    expect(published.status).toBe('published');
    expect(published.version).toBe(2);
    expect(published.published_at).toBeTruthy();

    // 已发布 → 归档
    const archived = await archiveKnowledgeEntry(draft.id);
    expect(archived.status).toBe('archived');

    // 归档状态再次发布/归档 → 409
    await expectApiError(publishKnowledgeEntry(draft.id), {
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
    });
    await expectApiError(archiveKnowledgeEntry(draft.id), {
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
    });

    // 驳回流程：新建 → 提交审核 → 驳回退回草稿
    const draft2 = await createKnowledgeEntry({
      category: 'T21运营规范',
      title: `T21集成测试驳回知识-${suffix}`,
      content: 'T21 驳回流程测试正文。',
    });
    const inReview2 = await reviewKnowledgeEntry(draft2.id, { resolution: 'approve' });
    expect(inReview2.status).toBe('in_review');
    const rejected = await reviewKnowledgeEntry(draft2.id, {
      resolution: 'reject',
      note: `T21 集成测试驳回原因-${suffix}`,
    });
    expect(rejected.status).toBe('draft');
  });

  it('界面端到端：/ai-advice 城市助手生成内容计划（证据窗口/样本量/不确定性/降级提示），ai.city 关闭时入口隐藏', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const status = await fetchAiStatus();
    const degraded = status.status === 'degraded' || status.status === 'disabled';

    const flagsBefore = await listFeatureFlags();
    const cityFlagBefore =
      flagsBefore.find((flag) => flag.feature_key === 'ai.city' && flag.scope_type === 'global')?.enabled ??
      true;

    try {
      await t17SetFlag('ai.city', true, 'T21 集成测试开启城市助手');
      renderApp('/ai-advice');
      await screen.findByTestId('ai-advice-page', {}, { timeout: 8000 });
      expect(await screen.findByTestId('city-assistant-card', {}, { timeout: 8000 })).toBeTruthy();
      const generateButton = await screen.findByTestId('city-assistant-generate');
      await waitFor(
        () => {
          expect((generateButton as HTMLButtonElement).disabled).toBe(false);
        },
        { timeout: 8000 },
      );
      fireEvent.change(screen.getByTestId('city-assistant-topic'), {
        target: { value: `T21界面测试主题-${t17Suffix()}` },
      });
      fireEvent.click(generateButton);
      const result = await screen.findByTestId('city-assistant-result', {}, { timeout: 15000 });
      expect(result.textContent ?? '').toContain('证据窗口');
      expect(result.textContent ?? '').toContain('样本量');
      expect(result.textContent ?? '').toContain('不确定性');
      if (degraded) {
        expect(screen.getByTestId('city-assistant-degraded-notice').textContent).toBe(
          'AI 模型未配置，以下为模板化结果',
        );
        expect(screen.getByTestId('ai-degraded-banner').textContent ?? '').toContain(
          'AI 模型未配置，以下为模板化结果',
        );
      } else {
        expect(screen.queryByTestId('city-assistant-degraded')).toBeNull();
      }
      expect((result.textContent ?? '').length).toBeGreaterThan(30);
    } finally {
      cleanup();
      await t17RestoreFlags([{ key: 'ai.city', enabled: cityFlagBefore }]);
    }

    // ai.city 关闭：城市助手入口隐藏
    try {
      await t17SetFlag('ai.city', false, 'T21 集成测试关闭城市助手');
      cleanup();
      renderApp('/ai-advice');
      await screen.findByTestId('ai-advice-page', {}, { timeout: 8000 });
      await waitFor(async () => {
        const s = await fetchAiStatus();
        expect(s.assistants?.city).toBe(false);
      });
      await waitFor(() => expect(screen.queryByTestId('city-assistant-card')).toBeNull());
    } finally {
      cleanup();
      await t17RestoreFlags([{ key: 'ai.city', enabled: cityFlagBefore }]);
    }
  });

  it('界面端到端：/ai-advice 列表展示证据/降级并完成通过、驳回、反馈操作（真实 API）', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const status = await fetchAiStatus();
    const degraded = status.status === 'degraded' || status.status === 'disabled';

    const merchants = await listMerchants({ page: 1, pageSize: 100 });
    const merchant = merchants.items[0];
    expect(merchant?.id).toBeTruthy();

    const makeAdvice = async (taskType: 'business.prep_forecast' | 'business.publish_timing' | 'business.trial_suggestion') => {
      const accepted = await createAiAdvice({
        assistant_type: 'business',
        task_type: taskType,
        scope_type: 'merchant',
        scope_id: merchant?.id as string,
        constraints: { topic: `T21界面-${t17Suffix()}` },
      });
      const advice = await t21PollAdvice(accepted.job_id);
      expect(advice.status).toBe('succeeded');
      return advice;
    };
    const approveTarget = await makeAdvice('business.prep_forecast');
    const rejectTarget = await makeAdvice('business.publish_timing');
    const feedbackTarget = await makeAdvice('business.trial_suggestion');

    renderApp('/ai-advice');
    await screen.findByTestId('ai-advice-page', {}, { timeout: 8000 });
    const approveBtn = await screen.findByTestId(
      `ai-advice-approve-${approveTarget.id}`,
      {},
      { timeout: 8000 },
    );
    expect(
      screen.getByTestId(`ai-advice-evidence-${approveTarget.id}`).textContent ?? '',
    ).toContain('证据窗口');
    expect(
      screen.getByTestId(`ai-advice-evidence-${approveTarget.id}`).textContent ?? '',
    ).not.toContain('未提供证据窗口');
    if (degraded) {
      expect(screen.getByTestId(`ai-degraded-notice-${approveTarget.id}`).textContent).toBe(
        'AI 模型未配置，以下为模板化结果',
      );
    }

    // 审批通过
    fireEvent.click(approveBtn);
    await screen.findByText(`审批通过 AI 建议 · ${approveTarget.id}`);
    fireEvent.change(screen.getByLabelText('审批说明（可选）'), {
      target: { value: 'T21 UI 集成测试通过' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认通过' }));
    await waitFor(
      async () => {
        const detail = await getAiAdvice(approveTarget.id);
        expect(detail.approval_status).toBe('approved');
      },
      { timeout: 10000 },
    );

    // 驳回
    const rejectBtn = await screen.findByTestId(`ai-advice-reject-${rejectTarget.id}`, {}, { timeout: 8000 });
    fireEvent.click(rejectBtn);
    await screen.findByText(`驳回 AI 建议 · ${rejectTarget.id}`);
    fireEvent.change(screen.getByLabelText('驳回理由'), {
      target: { value: 'T21 UI 集成测试证据不足' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认驳回' }));
    await waitFor(
      async () => {
        const detail = await getAiAdvice(rejectTarget.id);
        expect(detail.approval_status).toBe('rejected');
      },
      { timeout: 10000 },
    );

    // 反馈
    const feedbackBtn = await screen.findByTestId(
      `ai-advice-feedback-${feedbackTarget.id}`,
      {},
      { timeout: 8000 },
    );
    fireEvent.click(feedbackBtn);
    await screen.findByText(`反馈 AI 建议 · ${feedbackTarget.id}`);
    fireEvent.click(screen.getByText('未采纳'));
    fireEvent.change(screen.getByLabelText('实际效果说明（可选）'), {
      target: { value: 'T21 UI 集成测试活动效果不明显' },
    });
    fireEvent.click(screen.getByRole('button', { name: '提交反馈' }));
    await waitFor(
      async () => {
        const detail = await getAiAdvice(feedbackTarget.id);
        expect(detail.feedback).toMatchObject({
          adopted: false,
          effect_note: 'T21 UI 集成测试活动效果不明显',
        });
      },
      { timeout: 10000 },
    );
  });

  it('界面端到端：/knowledge 新建知识条目并完成 提交审核 → 发布 → 归档 生命周期（真实 API）', async () => {
    clearAdminToken();
    const adminToken = await t17LoginToken(platformUsername(), platformPassword());
    setAdminToken(adminToken);
    const suffix = t17Suffix();
    const title = `T21界面知识条目-${suffix}`;

    renderApp('/knowledge');
    await screen.findByTestId('knowledge-page', {}, { timeout: 8000 });
    fireEvent.click(screen.getByTestId('knowledge-create-open'));
    await screen.findByLabelText('标题');
    fireEvent.change(screen.getByLabelText('分类'), { target: { value: 'T21界面测试' } });
    fireEvent.change(screen.getByLabelText('标题'), { target: { value: title } });
    fireEvent.change(screen.getByLabelText('内容'), {
      target: { value: 'T21 界面端到端知识条目正文：AI 建议需人工审核后使用。' },
    });
    fireEvent.change(screen.getByLabelText('标签（可选，逗号分隔）'), {
      target: { value: `T21, 界面-${suffix}` },
    });
    fireEvent.click(screen.getByRole('button', { name: '创建条目' }));

    let entryId = '';
    await waitFor(
      async () => {
        const list = await listAdminKnowledgeEntries({ status: 'draft', page: 1, pageSize: 100 });
        const matched = list.items.find((item) => item.title === title);
        expect(matched).toBeTruthy();
        entryId = matched?.id ?? '';
      },
      { timeout: 10000 },
    );
    expect(entryId).toBeTruthy();

    // 提交审核
    fireEvent.click(await screen.findByTestId(`knowledge-submit-${entryId}`, {}, { timeout: 8000 }));
    await screen.findByText(`提交审核 · ${title}`);
    fireEvent.change(screen.getByLabelText('审核说明（可选）'), {
      target: { value: 'T21 UI 集成测试提交审核' },
    });
    fireEvent.click(screen.getByRole('button', { name: '确认提交审核' }));
    await waitFor(
      async () => {
        const list = await listAdminKnowledgeEntries({ status: 'in_review', page: 1, pageSize: 100 });
        expect(list.items.some((item) => item.id === entryId)).toBe(true);
      },
      { timeout: 10000 },
    );

    // 发布
    fireEvent.click(await screen.findByTestId(`knowledge-publish-${entryId}`, {}, { timeout: 8000 }));
    await screen.findByText(`发布知识条目 · ${title}`);
    fireEvent.click(screen.getByRole('button', { name: '确认发布' }));
    await waitFor(
      async () => {
        const list = await listAdminKnowledgeEntries({ status: 'published', page: 1, pageSize: 100 });
        const matched = list.items.find((item) => item.id === entryId);
        expect(matched?.status).toBe('published');
        expect(matched?.version).toBe(2);
      },
      { timeout: 10000 },
    );

    // 归档
    fireEvent.click(await screen.findByTestId(`knowledge-archive-${entryId}`, {}, { timeout: 8000 }));
    await screen.findByText(`归档知识条目 · ${title}`);
    fireEvent.click(screen.getByRole('button', { name: '确认归档' }));
    await waitFor(
      async () => {
        const list = await listAdminKnowledgeEntries({ status: 'archived', page: 1, pageSize: 100 });
        expect(list.items.some((item) => item.id === entryId)).toBe(true);
      },
      { timeout: 10000 },
    );
  });
});
