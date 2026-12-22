// @vitest-environment jsdom
// 真实后端集成测试（T07）：使用真实 Go API + MySQL 隔离库 + packages/api-client 前端封装，
// 验证登录会话、组织/角色/功能开关/白名单/审计契约与商户管理员权限边界。
// 运行前需提供 VITE_API_BASE_URL 与 E2E_* 账号环境变量，禁止在仓库内保存任何真实密码。

import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { App as AntdApp, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import { MemoryRouter } from 'react-router-dom';
import { ApiError } from 'api-client';
import { AuthProvider } from '@/lib/auth-context';
import AppRoutes from '@/router';
import {
  addPilotWhitelist,
  adjustAdminBill,
  advanceAgentLeadStage,
  archiveOperatingTemplate,
  bindMerchantAgent,
  confirmAdminAgentLedgerEntry,
  confirmAdminBill,
  convertAgentLead,
  createAdminTariff,
  createAgent,
  createAgentInspection,
  createAgentLead,
  createAgentServiceTicket,
  createAgentTrainingTask,
  createCity,
  createMerchant,
  createOperatingTemplate,
  createRoleGrant,
  fetchAgentDashboard,
  fetchAuthMe,
  fetchHealth,
  fetchReadyz,
  grantAgentCity,
  killFeatureFlag,
  listAdminAgentLedger,
  listAdminBills,
  listAdminTariffs,
  listAgentCities,
  listAgentInspections,
  listAgentLeads,
  listAgentServiceTickets,
  listAgentTrainingTasks,
  listAgents,
  listAuditLogs,
  listCities,
  listFeatureFlagHistory,
  listFeatureFlags,
  listMerchants,
  listOperatingTemplates,
  listPilotWhitelist,
  listRoleGrants,
  listUsers,
  loginWithPassword,
  logoutSession,
  markAdminBillPaid,
  patchAgentServiceTicket,
  patchAgentTrainingTask,
  publishOperatingTemplate,
  putFeatureFlag,
  removePilotWhitelist,
  revokeAgentCity,
  revokeRoleGrant,
  rollbackFeatureFlag,
  settleAdminAgentLedgerEntry,
  updateAgentLead,
  updateCity,
  updateMerchant,
  waiveAdminBill,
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


describe('admin-web 真实后端 T16 城市运营与计费账本集成（隔离 MySQL 库）', () => {
  let adminToken = '';
  let adminUserId = '';
  let testCityId = '';
  let seededMerchantId = '';
  let createdLead: Awaited<ReturnType<typeof createAgentLead>>;
  let createdMerchantId = '';
  let createdMerchantName = '';
  let trainingFeedbackNote = '';
  let createdTemplate: Awaited<ReturnType<typeof createOperatingTemplate>>;
  let createdTraining: Awaited<ReturnType<typeof createAgentTrainingTask>>;
  let createdTicket: Awaited<ReturnType<typeof createAgentServiceTicket>>;
  let createdTariff: Awaited<ReturnType<typeof createAdminTariff>>;
  let createdLedger: Awaited<ReturnType<typeof settleAdminAgentLedgerEntry>>;
  const originalFlags: Record<string, boolean> = {};
  const FLAG_KEYS = ['city_agent.enabled', 'billing.saas_fee', 'agent_revenue.enabled'] as const;

  beforeAll(async () => {
    expect(requiredEnv('VITE_API_BASE_URL')).toBeTruthy();
    expect(API_BASE_URL.startsWith('http://127.0.0.1')).toBe(true);
    clearAdminToken();
    const login = await loginWithPassword({ username: platformUsername(), password: platformPassword() });
    adminToken = login.access_token;
    setAdminToken(adminToken);
    const me = await fetchAuthMe();
    adminUserId = me.user.id;

    const flags = await listFeatureFlags({ scopeType: 'global' });
    for (const key of FLAG_KEYS) {
      originalFlags[key] = flags.find((flag) => flag.feature_key === key)?.enabled ?? false;
    }
    for (const key of FLAG_KEYS) {
      const flag = flags.find((item) => item.feature_key === key);
      if (flag) {
        // 平台级紧急关闭（killed=true）优先级最高，普通 PUT 不会清除；先回滚到未被 kill 的历史快照。
        const history = await listFeatureFlagHistory({ featureKey: key, page: 1, pageSize: 100 });
        const sorted = [...history.items].sort((a, b) => b.version - a.version);
        const latest = sorted[0];
        const latestKilled = (latest?.new_value as { killed?: boolean } | undefined)?.killed === true;
        if (latestKilled) {
          const target = sorted.find(
            (entry) => (entry.old_value as { killed?: boolean } | undefined)?.killed === false,
          );
          if (target) {
            await rollbackFeatureFlag(flag.id, target.version, 'T16 集成测试解除紧急关闭');
          }
        }
      }
      await putFeatureFlag({
        feature_key: key,
        scope_type: 'global',
        enabled: true,
        reason: 'T16 集成测试开启',
      });
    }

    const cities = await listAgentCities();
    const testCity = cities.find((city) => city.code === 'TEST_CITY');
    if (!testCity) {
      throw new Error('缺少 TEST_CITY（请先执行 cmd/seed --test）');
    }
    testCityId = testCity.id;
    const merchants = await listMerchants({ page: 1, pageSize: 100 });
    const seededMerchant = merchants.items.find((merchant) => merchant.name === 'TEST_MERCHANT');
    if (!seededMerchant) {
      throw new Error('缺少 TEST_MERCHANT（请先执行 cmd/seed --test）');
    }
    seededMerchantId = seededMerchant.id;
  });

  afterAll(async () => {
    try {
      setAdminToken(adminToken);
      const current = await listFeatureFlags({ scopeType: 'global' });
      for (const key of FLAG_KEYS) {
        const nowEnabled = current.find((flag) => flag.feature_key === key)?.enabled ?? false;
        if (nowEnabled !== originalFlags[key]) {
          await putFeatureFlag({
            feature_key: key,
            scope_type: 'global',
            enabled: originalFlags[key] ?? false,
            reason: 'T16 集成测试恢复',
          });
        }
      }
      await logoutSession();
    } finally {
      clearAdminToken();
    }
  });

  afterEach(() => {
    cleanup();
  });

  it('T14 城市运营真实接口：看板、线索全阶段→转化商户、模板发布归档、培训反馈、巡检与工单流转', async () => {
    setAdminToken(adminToken);
    const dashboard = await fetchAgentDashboard();
    expect(dashboard.agent.name).toBe('平台运营');
    expect(dashboard.cities.some((city) => city.id === testCityId)).toBe(true);
    expect(dashboard.merchant_count).toBeGreaterThanOrEqual(1);

    const suffix = `${Date.now().toString(36).toUpperCase()}`;
    const lead = await createAgentLead({
      city_id: testCityId,
      merchant_name: `T16线索商户${suffix}`,
      contact_name: 'T16联系人',
      address: 'T16 测试路 1 号',
      source: 'T16 集成',
      notes: 'T16 初始备注',
    });
    createdLead = lead;
    expect(lead.stage).toBe('lead');

    const leadList = await listAgentLeads({ page: 1, pageSize: 100, stage: 'lead' });
    expect(leadList.items.some((item) => item.id === lead.id)).toBe(true);
    const updatedLead = await updateAgentLead(lead.id, {
      notes: 'T16 更新备注',
      source: 'T16 更新来源',
    });
    expect(updatedLead.notes).toBe('T16 更新备注');
    expect(updatedLead.source).toBe('T16 更新来源');

    for (const stage of ['contacted', 'visited', 'onboarding']) {
      const advanced = await advanceAgentLeadStage(lead.id, { stage, note: `T16 推进 ${stage}` });
      expect(advanced.stage).toBe(stage);
    }
    await expectApiError(advanceAgentLeadStage(lead.id, { stage: 'active' }), {
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
    });

    const merchantName = `T16转化商户${suffix}`;
    const converted = await convertAgentLead(lead.id, {
      merchant_name: merchantName,
      category: '烧烤',
      description: 'T16 线索转化商户',
      address: 'T16 测试路 1 号',
    });
    expect(converted.converted_merchant_id).toBeTruthy();
    createdMerchantId = converted.converted_merchant_id ?? '';
    createdMerchantName = merchantName;
    const merchantList = await listMerchants({ page: 1, pageSize: 100 });
    const convertedMerchant = merchantList.items.find((item) => item.id === createdMerchantId);
    expect(convertedMerchant?.name).toBe(merchantName);
    expect(convertedMerchant?.status).toBe('active');

    const template = await createOperatingTemplate({
      title: `T16运营模板${suffix}`,
      category: 'menu_publish',
      content: '# T16 模板内容\n按步骤执行',
      scope_type: 'platform',
      status: 'draft',
    });
    createdTemplate = template;
    expect(template.status).toBe('draft');
    const draftTemplates = await listOperatingTemplates({
      page: 1,
      pageSize: 100,
      status: 'draft',
      scopeType: 'platform',
    });
    expect(draftTemplates.items.some((item) => item.id === template.id)).toBe(true);
    const publishedTemplate = await publishOperatingTemplate(template.id);
    expect(publishedTemplate.status).toBe('published');
    expect(publishedTemplate.published_at).toBeTruthy();
    const archivedTemplate = await archiveOperatingTemplate(template.id);
    expect(archivedTemplate.status).toBe('archived');

    const task = await createAgentTrainingTask({
      title: `T16培训任务${suffix}`,
      description: 'T16 培训说明',
      owner_type: 'merchant',
      owner_id: createdMerchantId,
    });
    expect(task.status).toBe('pending');
    expect(task.owner_type).toBe('merchant');
    const pendingTasks = await listAgentTrainingTasks({ page: 1, pageSize: 100, status: 'pending' });
    expect(pendingTasks.items.some((item) => item.id === task.id)).toBe(true);
    const inProgressTask = await patchAgentTrainingTask(task.id, { status: 'in_progress' });
    expect(inProgressTask.status).toBe('in_progress');
    const feedbackNote = `T16 完成反馈 ${suffix}`;
    trainingFeedbackNote = feedbackNote;
    const completedTask = await patchAgentTrainingTask(task.id, {
      feedback: { note: feedbackNote },
    });
    expect(completedTask.status).toBe('completed');
    expect(completedTask.completed_at).toBeTruthy();
    expect(completedTask.feedback).toMatchObject({ note: feedbackNote });
    createdTraining = completedTask;

    const inspection = await createAgentInspection({
      merchant_id: createdMerchantId,
      score: 88,
      note: 'T16 巡检备注',
      findings: [
        { item: '证照公示', passed: true },
        { item: '明码标价', passed: false, note: '待更换价签' },
      ],
      media_urls: ['https://example.com/t16-inspection.jpg'],
      status: 'submitted',
    });
    expect(inspection.result).toBe('rectify');
    expect(inspection.score).toBe(88);
    expect(inspection.status).toBe('submitted');
    expect(inspection.findings?.length).toBe(2);
    const inspections = await listAgentInspections({ page: 1, pageSize: 100 });
    expect(inspections.items.some((item) => item.id === inspection.id && item.result === 'rectify')).toBe(true);

    const ticket = await createAgentServiceTicket({
      merchant_id: createdMerchantId,
      type: 'complaint',
      priority: 'high',
      title: `T16工单${suffix}`,
      description: 'T16 工单描述',
    });
    expect(ticket.ticket_no.startsWith('ST-')).toBe(true);
    expect(ticket.status).toBe('open');
    const openTickets = await listAgentServiceTickets({ page: 1, pageSize: 100, status: 'open' });
    expect(openTickets.items.some((item) => item.id === ticket.id)).toBe(true);
    const workingTicket = await patchAgentServiceTicket(ticket.id, {
      status: 'in_progress',
      priority: 'urgent',
      assignee_user_id: adminUserId,
    });
    expect(workingTicket.status).toBe('in_progress');
    expect(workingTicket.priority).toBe('urgent');
    expect(workingTicket.assignee_user_id).toBe(adminUserId);
    const resolvedTicket = await patchAgentServiceTicket(ticket.id, {
      status: 'resolved',
      resolution: 'T16 已处理完成',
    });
    expect(resolvedTicket.status).toBe('resolved');
    expect(resolvedTicket.resolution).toBe('T16 已处理完成');
    expect(resolvedTicket.resolved_at).toBeTruthy();
    createdTicket = resolvedTicket;
  });

  it('T15 计费与账本真实接口：费率版本、账单调整/确认/标记支付/豁免、支付后收益入账与确认结算', async () => {
    setAdminToken(adminToken);
    const tariff = await createAdminTariff({
      fee_type: 'saas_day_fee',
      amount_fen: 660,
      ratio_bp: 2000,
      status: 'active',
    });
    createdTariff = tariff;
    expect(tariff.amount_fen).toBe(660);
    expect(tariff.version).toBeGreaterThanOrEqual(1);
    expect(tariff.status).toBe('active');
    const tariffs = await listAdminTariffs();
    const activeTariffs = tariffs.filter((item) => item.status === 'active');
    expect(activeTariffs).toHaveLength(1);
    expect(activeTariffs[0]?.id).toBe(tariff.id);

    const billsForDay = async (day: string) =>
      (await listAdminBills({ businessDay: day, page: 1, pageSize: 100 })).items;

    const adjustBill = (await billsForDay('2025-01-01')).find(
      (bill) => bill.bill_no === 'T16-INT-BILL-ADJ',
    );
    const payBill = (await billsForDay('2025-01-02')).find(
      (bill) => bill.bill_no === 'T16-INT-BILL-PAY',
    );
    const waiveBill = (await billsForDay('2025-01-03')).find(
      (bill) => bill.bill_no === 'T16-INT-BILL-WAIVE',
    );
    if (!adjustBill || !payBill || !waiveBill) {
      throw new Error(
        '缺少 T16 账单夹具，请先将 apps/admin-web/src/integration/fixtures/t16-billing.sql 导入隔离测试库',
      );
    }
    expect(adjustBill.amount_fen).toBe(660);
    expect(adjustBill.payable_fen).toBe(660);
    expect(adjustBill.status).toBe('pending');
    expect(adjustBill.fee_type).toBe('saas_day_fee');

    const adjusted = await adjustAdminBill(adjustBill.id, -50, 'T16 集成调整');
    expect(adjusted.adjustment_fen).toBe(-50);
    expect(adjusted.payable_fen).toBe(610);
    expect(adjusted.status).toBe('pending');
    await expectApiError(adjustAdminBill(adjustBill.id, -1000, 'T16 过度调整'), {
      code: 'VALIDATION_FAILED',
      status: 400,
    });

    const agentList = await listAgents({ page: 1, pageSize: 100 });
    const agent = agentList.items.find((item) => item.name === 'T16-INT-AGENT');
    if (!agent) {
      throw new Error(
        '缺少 T16-INT-AGENT（请先将 apps/admin-web/src/integration/fixtures/t16-billing.sql 导入隔离测试库）',
      );
    }
    const granted = await grantAgentCity(agent.id, testCityId);
    expect(granted.city_ids ?? []).toContain(testCityId);
    const bound = await bindMerchantAgent(seededMerchantId, agent.id, 'T16 集成测试绑定');
    expect(bound.agent_id).toBe(agent.id);

    const confirmed = await confirmAdminBill(payBill.id);
    expect(confirmed.status).toBe('confirmed');
    expect(confirmed.confirmed_at).toBeTruthy();
    const paid = await markAdminBillPaid(payBill.id);
    expect(paid.status).toBe('paid');
    expect(paid.paid_at).toBeTruthy();

    const ledgerPage = await listAdminAgentLedger({ agentId: agent.id, page: 1, pageSize: 100 });
    const accrual = ledgerPage.items.find((entry) => entry.source_id === payBill.id);
    if (!accrual) {
      throw new Error('账单标记已支付后未生成代理收益账本条目');
    }
    expect(accrual.source_type).toBe('saas_fee_share');
    expect(accrual.amount_fen).toBe(132);
    expect(accrual.status).toBe('pending');
    expect(accrual.business_day ?? '').toContain('2025-01-02');
    const confirmedLedger = await confirmAdminAgentLedgerEntry(accrual.id);
    expect(confirmedLedger.status).toBe('confirmed');
    expect(confirmedLedger.confirmed_at).toBeTruthy();
    const settledLedger = await settleAdminAgentLedgerEntry(accrual.id);
    expect(settledLedger.status).toBe('settled');
    expect(settledLedger.settled_at).toBeTruthy();
    createdLedger = settledLedger;

    const waived = await waiveAdminBill(waiveBill.id, 'T16 集成豁免');
    expect(waived.status).toBe('waived');
    expect(waived.payable_fen).toBe(0);
    expect(waived.waive_reason).toBe('T16 集成豁免');
  });

  it('T16 权限边界：商户管理员访问城市运营与计费账本接口返回 FORBIDDEN', async () => {
    clearAdminToken();
    const login = await loginWithPassword({ username: merchantUsername(), password: merchantPassword() });
    setAdminToken(login.access_token);
    await expectApiError(listAgentLeads(), { code: 'FORBIDDEN', status: 403 });
    await expectApiError(listAdminBills(), { code: 'FORBIDDEN', status: 403 });
    await expectApiError(listAdminTariffs(), { code: 'FORBIDDEN', status: 403 });
    await expectApiError(listAdminAgentLedger(), { code: 'FORBIDDEN', status: 403 });
    await logoutSession();
    clearAdminToken();
  });

  it('T16 界面端到端：线索看板/模板/培训/巡检/工单展示真实后端数据', async () => {
    setAdminToken(adminToken);

    renderApp('/leads');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByTestId('leads-kanban', {}, { timeout: 8000 })).toBeTruthy();
    expect(await screen.findByTestId(`lead-card-${createdLead.id}`)).toBeTruthy();
    expect(screen.getByTestId(`lead-converted-${createdLead.id}`)).toBeTruthy();
    cleanup();

    renderApp('/templates');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(createdTemplate.title, {}, { timeout: 8000 })).toBeTruthy();
    expect(screen.getAllByText('已归档').length).toBeGreaterThan(0);
    cleanup();

    renderApp('/training');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(createdTraining.title, {}, { timeout: 8000 })).toBeTruthy();
    const trainingRow = screen.getByText(createdTraining.title).closest('tr');
    expect(trainingRow).toBeTruthy();
    expect(within(trainingRow as HTMLElement).getByText('已完成')).toBeTruthy();
    expect(within(trainingRow as HTMLElement).getByText(trainingFeedbackNote)).toBeTruthy();
    cleanup();

    renderApp('/inspections');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(createdMerchantName, {}, { timeout: 8000 })).toBeTruthy();
    const inspectionRow = screen.getByText(createdMerchantName).closest('tr');
    expect(inspectionRow).toBeTruthy();
    expect(within(inspectionRow as HTMLElement).getByText('88')).toBeTruthy();
    expect(within(inspectionRow as HTMLElement).getByText('待整改')).toBeTruthy();
    expect(within(inspectionRow as HTMLElement).getByText('2 项（1 项未通过）')).toBeTruthy();
    cleanup();

    renderApp('/tickets');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(createdTicket.ticket_no, {}, { timeout: 8000 })).toBeTruthy();
    expect(screen.getByText(createdTicket.title)).toBeTruthy();
    expect(screen.getAllByText('已解决').length).toBeGreaterThan(0);
  });

  it('T16 界面端到端：账单（660 分=6.60 元）、费率版本与代理收益账本展示真实后端数据', async () => {
    setAdminToken(adminToken);

    renderApp('/bills');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText('T16-INT-BILL-PAY', {}, { timeout: 8000 })).toBeTruthy();
    expect(screen.getAllByText('6.60 元').length).toBeGreaterThan(0);
    expect(screen.getAllByText('660 分').length).toBeGreaterThan(0);
    const billRow = screen.getByText('T16-INT-BILL-PAY').closest('tr');
    expect(billRow).toBeTruthy();
    fireEvent.click(within(billRow as HTMLElement).getByRole('button', { name: '查看' }));
    expect(await screen.findByText('账单详情 · T16-INT-BILL-PAY')).toBeTruthy();
    expect(screen.getAllByText('6.60 元（660 分）').length).toBeGreaterThan(0);
    cleanup();

    renderApp('/tariffs');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(`v${createdTariff.version}`, {}, { timeout: 8000 })).toBeTruthy();
    const tariffRow = screen.getByText(`v${createdTariff.version}`).closest('tr');
    expect(tariffRow).toBeTruthy();
    expect(within(tariffRow as HTMLElement).getByText('6.60 元')).toBeTruthy();
    expect(within(tariffRow as HTMLElement).getByText('660 分')).toBeTruthy();
    expect(within(tariffRow as HTMLElement).getByText('2000 bp（20.00%）')).toBeTruthy();
    cleanup();

    renderApp('/agent-ledger');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByText(createdLedger.source_id ?? '', {}, { timeout: 8000 })).toBeTruthy();
    const ledgerRow = screen.getByText(createdLedger.source_id ?? '').closest('tr');
    expect(ledgerRow).toBeTruthy();
    expect(within(ledgerRow as HTMLElement).getByText('已结算')).toBeTruthy();
    expect(within(ledgerRow as HTMLElement).getByText('1.32 元')).toBeTruthy();
    expect(within(ledgerRow as HTMLElement).getByText('132 分')).toBeTruthy();
  });

  it('T16 功能开关关闭：平台管理员菜单按开关隐藏且 /v1/agent 接口返回 FEATURE_DISABLED', async () => {
    setAdminToken(adminToken);
    await putFeatureFlag({
      feature_key: 'city_agent.enabled',
      scope_type: 'global',
      enabled: false,
      reason: 'T16 集成测试关闭代理菜单',
    });
    await putFeatureFlag({
      feature_key: 'agent_revenue.enabled',
      scope_type: 'global',
      enabled: false,
      reason: 'T16 集成测试关闭账本菜单',
    });

    renderApp('/dashboard');
    await screen.findByTestId('admin-layout', {}, { timeout: 8000 });
    expect(await screen.findByTestId('agent-dashboard-disabled', {}, { timeout: 8000 })).toBeTruthy();
    expect(screen.queryByTestId('nav-leads')).toBeNull();
    expect(screen.queryByTestId('nav-training')).toBeNull();
    expect(screen.queryByTestId('nav-inspections')).toBeNull();
    expect(screen.queryByTestId('nav-tickets')).toBeNull();
    expect(screen.queryByTestId('nav-agent-ledger')).toBeNull();
    expect(screen.getByTestId('nav-bills')).toBeTruthy();
    expect(screen.getByTestId('nav-templates')).toBeTruthy();
    await expectApiError(listAgentLeads(), { code: 'FEATURE_DISABLED', status: 403 });
  });
});
