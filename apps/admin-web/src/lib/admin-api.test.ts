import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ADMIN_TOKEN_STORAGE_KEY } from './auth';

const NativeRequest = globalThis.Request;
class RelativeUrlRequest extends NativeRequest {
  constructor(input: RequestInfo | URL, init?: RequestInit) {
    if (typeof input === 'string' && input.startsWith('/')) {
      super(new URL(input, 'http://localhost').toString(), init);
    } else {
      super(input, init);
    }
  }
}

interface Captured {
  url: string;
  method: string;
  headers: Headers;
  body: unknown;
}

let captured: Captured[] = [];
let fetchMock: ReturnType<typeof vi.fn>;
let nextResponse: Response;

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

async function loadApi() {
  vi.resetModules();
  const [apiModule, authModule, clientModule] = await Promise.all([
    import('./api'),
    import('./auth'),
    import('api-client'),
  ]);
  return { apiModule, authModule, ApiErrorClass: clientModule.ApiError };
}

describe('admin-web 管理端 API 封装（路径 / 方法 / 请求体 / 错误映射）', () => {
  const originalLocalStorageDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
  let storageData: Map<string, string>;

  beforeEach(() => {
    captured = [];
    storageData = new Map<string, string>([[ADMIN_TOKEN_STORAGE_KEY, 'platform-token']]);
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: (key: string) => storageData.get(key) ?? null,
        setItem: (key: string, value: string) => {
          storageData.set(key, value);
        },
        removeItem: (key: string) => {
          storageData.delete(key);
        },
      },
      configurable: true,
      writable: true,
    });
    nextResponse = jsonResponse({ status: 'ok' });
    fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const request = input instanceof NativeRequest ? input : new NativeRequest(input, init);
      const text = request.body ? await request.clone().text() : '';
      captured.push({
        url: request.url,
        method: request.method,
        headers: new Headers(request.headers),
        body: text ? JSON.parse(text) : undefined,
      });
      return nextResponse.clone();
    });
    vi.stubGlobal('fetch', fetchMock);
    vi.stubGlobal('Request', RelativeUrlRequest);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    if (originalLocalStorageDescriptor) {
      Object.defineProperty(globalThis, 'localStorage', originalLocalStorageDescriptor);
    } else {
      delete (globalThis as { localStorage?: unknown }).localStorage;
    }
  });

  it('登录/会话：loginWithPassword、fetchAuthMe、logoutSession 使用认证接口并携带令牌', async () => {
    const { apiModule } = await loadApi();
    nextResponse = jsonResponse({
      access_token: 'tok-1',
      expires_at: '2026-12-23T00:00:00Z',
      user: { id: 'u1', nickname: '运营', status: 'active' },
      roles: ['platform_admin'],
      merchant_context: null,
    });
    const login = await apiModule.loginWithPassword({ username: 'TEST_platform_admin', password: 'pw' });
    expect(login.access_token).toBe('tok-1');
    expect(captured[0]?.method).toBe('POST');
    expect(captured[0]?.url).toBe('http://localhost/api/v1/auth/login');
    expect(captured[0]?.body).toEqual({ provider: 'password', username: 'TEST_platform_admin', password: 'pw' });

    nextResponse = jsonResponse({ user: { id: 'u1' }, roles: ['platform_admin'] });
    await apiModule.fetchAuthMe();
    expect(captured[1]?.method).toBe('GET');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/auth/me');
    expect(captured[1]?.headers.get('Authorization')).toBe('Bearer platform-token');

    nextResponse = jsonResponse(undefined, 204);
    await apiModule.logoutSession();
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/auth/logout');
    expect(captured[2]?.headers.get('Authorization')).toBe('Bearer platform-token');
  });

  it('城市：listCities 分页参数、createCity、updateCity（PATCH）请求正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listCities({ page: 2, pageSize: 20 });
    expect(captured[0]?.url).toBe('http://localhost/api/v1/admin/cities?page=2&page_size=20');
    expect(captured[0]?.method).toBe('GET');

    const city = { code: 'TEST_CITY_2', name: '测试新城', timezone: 'Asia/Shanghai', status: 'active' as const };
    await apiModule.createCity(city);
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/cities');
    expect(captured[1]?.body).toEqual(city);

    await apiModule.updateCity('city-1', { ...city, status: 'inactive' });
    expect(captured[2]?.method).toBe('PATCH');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/cities/city-1');
    expect(captured[2]?.body).toEqual({ ...city, status: 'inactive' });
  });

  it('商户：筛选查询、新建、编辑、绑定代理、转移城市', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listMerchants({ page: 1, pageSize: 10, cityId: 'city-1', status: 'active' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/merchants?page=1&page_size=10&city_id=city-1&status=active',
    );

    await apiModule.createMerchant({ name: '测试商户', city_id: 'city-1', status: 'onboarding' });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/merchants');
    expect(captured[1]?.body).toEqual({ name: '测试商户', city_id: 'city-1', status: 'onboarding' });

    await apiModule.updateMerchant('m1', { name: '新名称', status: 'active' });
    expect(captured[2]?.method).toBe('PATCH');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/merchants/m1');
    expect(captured[2]?.body).toEqual({ name: '新名称', status: 'active' });

    await apiModule.bindMerchantAgent('m1', 'a1', '绑定原因');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/admin/merchants/m1/bind-agent');
    expect(captured[3]?.body).toEqual({ agent_id: 'a1', reason: '绑定原因' });

    await apiModule.transferMerchantCity('m1', 'city-2', '转移原因');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/admin/merchants/m1/transfer-city');
    expect(captured[4]?.body).toEqual({ city_id: 'city-2', reason: '转移原因' });
  });

  it('代理：新建/编辑/城市授权与收回', async () => {
    const { apiModule } = await loadApi();
    await apiModule.createAgent({ name: '测试代理', contact_name: '张三' });
    expect(captured[0]?.url).toBe('http://localhost/api/v1/admin/agents');
    expect(captured[0]?.body).toEqual({ name: '测试代理', contact_name: '张三' });

    await apiModule.updateAgent('a1', { status: 'suspended' });
    expect(captured[1]?.method).toBe('PATCH');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/agents/a1');

    await apiModule.grantAgentCity('a1', 'city-1', '2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/agents/a1/cities');
    expect(captured[2]?.body).toEqual({
      city_id: 'city-1',
      valid_from: '2026-12-01T00:00:00Z',
      valid_to: '2027-01-01T00:00:00Z',
    });

    await apiModule.revokeAgentCity('a1', 'city-1');
    expect(captured[3]?.method).toBe('DELETE');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/admin/agents/a1/cities/city-1');
  });

  it('角色授权：筛选、授予、撤销（原因必传）', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listRoleGrants({ page: 1, pageSize: 10, userId: 'u9', scopeType: 'city' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/role-grants?page=1&page_size=10&user_id=u9&scope_type=city',
    );

    await apiModule.createRoleGrant({
      user_id: 'u9',
      role: 'city_operator',
      scope_type: 'city',
      scope_id: 'city-1',
      reason: '城市运营',
    });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/role-grants');
    expect(captured[1]?.body).toEqual({
      user_id: 'u9',
      role: 'city_operator',
      scope_type: 'city',
      scope_id: 'city-1',
      reason: '城市运营',
    });

    await apiModule.revokeRoleGrant('g1', '离职');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/role-grants/g1/revoke');
    expect(captured[2]?.body).toEqual({ reason: '离职' });
  });

  it('用户管理：检索、冻结、解冻、授予角色', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listUsers({ page: 1, pageSize: 10, q: '测试' });
    expect(captured[0]?.url).toBe(
      `http://localhost/api/v1/admin/users?page=1&page_size=10&q=${encodeURIComponent('测试')}`,
    );

    await apiModule.freezeUser('u1', '违规');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/users/u1/freeze');
    expect(captured[1]?.body).toEqual({ reason: '违规' });

    await apiModule.unfreezeUser('u1');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/users/u1/unfreeze');
    expect(captured[2]?.method).toBe('POST');

    await apiModule.grantUserRole('u1', {
      role: 'merchant_owner',
      scope_type: 'merchant',
      scope_id: 'm1',
      reason: '认领',
    });
    expect(captured[3]?.url).toBe('http://localhost/api/v1/admin/users/u1/grant');
    expect(captured[3]?.body).toEqual({
      role: 'merchant_owner',
      scope_type: 'merchant',
      scope_id: 'm1',
      reason: '认领',
      user_id: 'u1',
    });
  });

  it('功能开关：列表、PUT 更新、紧急关闭、历史、回滚', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listFeatureFlags({ scopeType: 'city', scopeId: 'city-1' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/feature-flags?scope_type=city&scope_id=city-1',
    );

    await apiModule.putFeatureFlag({
      feature_key: 'city_agent.enabled',
      scope_type: 'global',
      enabled: true,
      reason: '灰度',
    });
    expect(captured[1]?.method).toBe('PUT');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/feature-flags');
    expect(captured[1]?.body).toEqual({
      feature_key: 'city_agent.enabled',
      scope_type: 'global',
      enabled: true,
      reason: '灰度',
    });

    await apiModule.killFeatureFlag('city_agent.enabled', '紧急止损');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/feature-flags/kill');
    expect(captured[2]?.body).toEqual({ feature_key: 'city_agent.enabled', reason: '紧急止损' });

    await apiModule.listFeatureFlagHistory({ page: 1, pageSize: 5, featureKey: 'city_agent.enabled' });
    expect(captured[3]?.url).toBe(
      'http://localhost/api/v1/admin/feature-flags/history?page=1&page_size=5&feature_key=city_agent.enabled',
    );

    await apiModule.rollbackFeatureFlag('ff-1', 2, '恢复 v2');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/admin/feature-flags/ff-1/rollback');
    expect(captured[4]?.body).toEqual({ version: 2, reason: '恢复 v2' });
  });

  it('试点白名单与审计日志：增删查参数正确', async () => {
    const { apiModule } = await loadApi();
    await apiModule.listPilotWhitelist({ page: 1, pageSize: 10, scopeType: 'merchant' });
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/pilot-whitelist?page=1&page_size=10&scope_type=merchant',
    );

    await apiModule.addPilotWhitelist({
      scope_type: 'user',
      scope_id: 'u1',
      note: '试点',
      expires_at: '2027-01-01T00:00:00Z',
    });
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/pilot-whitelist');
    expect(captured[1]?.body).toEqual({
      scope_type: 'user',
      scope_id: 'u1',
      note: '试点',
      expires_at: '2027-01-01T00:00:00Z',
    });

    await apiModule.removePilotWhitelist('user', 'u1');
    expect(captured[2]?.method).toBe('DELETE');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/pilot-whitelist?scope_type=user&scope_id=u1');

    await apiModule.listAuditLogs({
      page: 1,
      pageSize: 10,
      scopeType: 'platform',
      action: 'feature_flag.update',
      from: '2026-12-01T00:00:00Z',
      to: '2026-12-31T23:59:59Z',
    });
    expect(captured[3]?.url).toBe(
      'http://localhost/api/v1/admin/audit-logs?page=1&page_size=10&scope_type=platform&action=feature_flag.update&from=2026-12-01T00%3A00%3A00Z&to=2026-12-31T23%3A59%3A59Z',
    );
  });

  it('统一错误映射：FEATURE_DISABLED 抛出 ApiError 并保留 code/requestId/userMessage', async () => {
    const { apiModule, ApiErrorClass } = await loadApi();
    nextResponse = jsonResponse(
      {
        error: {
          code: 'FEATURE_DISABLED',
          message: 'city agent is disabled',
          details: { feature_key: 'city_agent.enabled' },
          request_id: 'req-ff-disabled',
        },
      },
      403,
    );
    const error = await apiModule.listFeatureFlags().catch((err: unknown) => err);
    expect(error).toBeInstanceOf(ApiErrorClass);
    const apiError = error as InstanceType<typeof ApiErrorClass>;
    expect(apiError.code).toBe('FEATURE_DISABLED');
    expect(apiError.status).toBe(403);
    expect(apiError.requestId).toBe('req-ff-disabled');
    expect(apiError.userMessage).toBe('该功能暂未开放');
    expect(apiError.details).toEqual({ feature_key: 'city_agent.enabled' });
  });
  it('城市运营（T14）：看板、线索、运营模板、培训任务、巡检记录与服务工单接口正确', async () => {
    const { apiModule } = await loadApi();

    await apiModule.listAgentCities();
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe('http://localhost/api/v1/agent/cities');

    await apiModule.listAgentMerchants({ page: 1, pageSize: 20 });
    expect(captured[1]?.url).toBe('http://localhost/api/v1/agent/merchants?page=1&page_size=20');

    await apiModule.fetchAgentDashboard();
    expect(captured[2]?.url).toBe('http://localhost/api/v1/agent/dashboard');

    await apiModule.listAgentLeads({ page: 2, pageSize: 10, stage: 'onboarding' });
    expect(captured[3]?.url).toBe(
      'http://localhost/api/v1/agent/leads?page=2&page_size=10&stage=onboarding',
    );

    await apiModule.createAgentLead({
      city_id: 'city-1',
      merchant_name: '新线索商户',
      contact_name: '王五',
      contact_phone: '13800000001',
    });
    expect(captured[4]?.method).toBe('POST');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/agent/leads');
    expect(captured[4]?.body).toEqual({
      city_id: 'city-1',
      merchant_name: '新线索商户',
      contact_name: '王五',
      contact_phone: '13800000001',
    });

    await apiModule.updateAgentLead('lead-1', { merchant_name: '改名线索' });
    expect(captured[5]?.method).toBe('PATCH');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/agent/leads/lead-1');
    expect(captured[5]?.body).toEqual({ merchant_name: '改名线索' });

    await apiModule.advanceAgentLeadStage('lead-1', { stage: 'contract_signed', note: '已签约' });
    expect(captured[6]?.method).toBe('POST');
    expect(captured[6]?.url).toBe('http://localhost/api/v1/agent/leads/lead-1/stage');
    expect(captured[6]?.body).toEqual({ stage: 'contract_signed', note: '已签约' });

    await apiModule.convertAgentLead('lead-1', { merchant_name: '转化商户', owner_phone: '13800000001' });
    expect(captured[7]?.method).toBe('POST');
    expect(captured[7]?.url).toBe('http://localhost/api/v1/agent/leads/lead-1/convert');
    expect(captured[7]?.body).toEqual({ merchant_name: '转化商户', owner_phone: '13800000001' });

    await apiModule.listOperatingTemplates({ page: 1, pageSize: 10, status: 'draft', scopeType: 'city' });
    expect(captured[8]?.url).toBe(
      'http://localhost/api/v1/admin/operating-templates?page=1&page_size=10&status=draft&scope_type=city',
    );

    const templateInput = {
      title: '晚市菜单 SOP',
      category: 'menu_publish',
      content: '# 内容',
      scope_type: 'platform' as const,
      status: 'draft' as const,
    };
    await apiModule.createOperatingTemplate(templateInput);
    expect(captured[9]?.method).toBe('POST');
    expect(captured[9]?.url).toBe('http://localhost/api/v1/admin/operating-templates');
    expect(captured[9]?.body).toEqual(templateInput);

    await apiModule.publishOperatingTemplate('tpl-1');
    expect(captured[10]?.method).toBe('POST');
    expect(captured[10]?.url).toBe('http://localhost/api/v1/admin/operating-templates/tpl-1/publish');

    await apiModule.archiveOperatingTemplate('tpl-1');
    expect(captured[11]?.method).toBe('POST');
    expect(captured[11]?.url).toBe('http://localhost/api/v1/admin/operating-templates/tpl-1/archive');

    await apiModule.listAgentTrainingTasks({ page: 1, pageSize: 10, status: 'pending' });
    expect(captured[12]?.url).toBe(
      'http://localhost/api/v1/agent/training-tasks?page=1&page_size=10&status=pending',
    );

    const trainingInput = {
      title: 'SOP 培训',
      owner_type: 'merchant' as const,
      owner_id: 'merchant-1',
    };
    await apiModule.createAgentTrainingTask(trainingInput);
    expect(captured[13]?.method).toBe('POST');
    expect(captured[13]?.url).toBe('http://localhost/api/v1/agent/training-tasks');
    expect(captured[13]?.body).toEqual(trainingInput);

    await apiModule.patchAgentTrainingTask('task-1', { status: 'completed', feedback: { note: '已完成' } });
    expect(captured[14]?.method).toBe('PATCH');
    expect(captured[14]?.url).toBe('http://localhost/api/v1/agent/training-tasks/task-1');
    expect(captured[14]?.body).toEqual({ status: 'completed', feedback: { note: '已完成' } });

    await apiModule.listAgentInspections({ page: 1, pageSize: 10 });
    expect(captured[15]?.url).toBe('http://localhost/api/v1/agent/inspections?page=1&page_size=10');

    const inspectionInput = {
      merchant_id: 'merchant-1',
      score: 95,
      note: '现场整洁',
      status: 'submitted',
    };
    await apiModule.createAgentInspection(inspectionInput);
    expect(captured[16]?.method).toBe('POST');
    expect(captured[16]?.url).toBe('http://localhost/api/v1/agent/inspections');
    expect(captured[16]?.body).toEqual(inspectionInput);

    await apiModule.listAgentServiceTickets({ page: 1, pageSize: 10, status: 'open' });
    expect(captured[17]?.url).toBe(
      'http://localhost/api/v1/agent/service-tickets?page=1&page_size=10&status=open',
    );

    await apiModule.createAgentServiceTicket({
      merchant_id: 'merchant-1',
      type: 'complaint',
      priority: 'high',
      title: '上菜慢',
    });
    expect(captured[18]?.method).toBe('POST');
    expect(captured[18]?.url).toBe('http://localhost/api/v1/agent/service-tickets');
    expect(captured[18]?.body).toEqual({
      merchant_id: 'merchant-1',
      type: 'complaint',
      priority: 'high',
      title: '上菜慢',
    });

    await apiModule.patchAgentServiceTicket('ticket-1', {
      status: 'resolved',
      resolution: '已补偿',
      priority: 'normal',
    });
    expect(captured[19]?.method).toBe('PATCH');
    expect(captured[19]?.url).toBe('http://localhost/api/v1/agent/service-tickets/ticket-1');
    expect(captured[19]?.body).toEqual({ status: 'resolved', resolution: '已补偿', priority: 'normal' });
  });

  it('计费与账本（T15）：账单确认/支付/豁免/调整、费率版本、代理收益账本接口正确', async () => {
    const { apiModule } = await loadApi();

    await apiModule.listAdminBills({
      page: 1,
      pageSize: 10,
      cityId: 'city-1',
      merchantId: 'merchant-1',
      businessDay: '2026-12-20',
    });
    expect(captured[0]?.method).toBe('GET');
    expect(captured[0]?.url).toBe(
      'http://localhost/api/v1/admin/bills?page=1&page_size=10&city_id=city-1&merchant_id=merchant-1&business_day=2026-12-20',
    );

    await apiModule.confirmAdminBill('bill-1');
    expect(captured[1]?.method).toBe('POST');
    expect(captured[1]?.url).toBe('http://localhost/api/v1/admin/bills/bill-1/confirm');

    await apiModule.markAdminBillPaid('bill-1');
    expect(captured[2]?.method).toBe('POST');
    expect(captured[2]?.url).toBe('http://localhost/api/v1/admin/bills/bill-1/mark-paid');
    expect(captured[2]?.body).toEqual({});

    await apiModule.waiveAdminBill('bill-1', '政策豁免');
    expect(captured[3]?.method).toBe('POST');
    expect(captured[3]?.url).toBe('http://localhost/api/v1/admin/bills/bill-1/waive');
    expect(captured[3]?.body).toEqual({ reason: '政策豁免' });

    await apiModule.adjustAdminBill('bill-1', -50, '协商减免');
    expect(captured[4]?.method).toBe('POST');
    expect(captured[4]?.url).toBe('http://localhost/api/v1/admin/bills/bill-1/adjust');
    expect(captured[4]?.body).toEqual({ adjustment_fen: -50, reason: '协商减免' });

    await apiModule.listAdminTariffs();
    expect(captured[5]?.method).toBe('GET');
    expect(captured[5]?.url).toBe('http://localhost/api/v1/admin/tariffs');

    const tariffInput = {
      fee_type: 'saas_day_fee' as const,
      amount_fen: 660,
      ratio_bp: 2000,
      status: 'active' as const,
    };
    await apiModule.createAdminTariff(tariffInput);
    expect(captured[6]?.method).toBe('POST');
    expect(captured[6]?.url).toBe('http://localhost/api/v1/admin/tariffs');
    expect(captured[6]?.body).toEqual(tariffInput);

    await apiModule.listAdminAgentLedger({ page: 2, pageSize: 5, agentId: 'agent-1', status: 'pending' });
    expect(captured[7]?.method).toBe('GET');
    expect(captured[7]?.url).toBe(
      'http://localhost/api/v1/admin/agent-ledger?page=2&page_size=5&agent_id=agent-1&status=pending',
    );

    await apiModule.confirmAdminAgentLedgerEntry('entry-1');
    expect(captured[8]?.method).toBe('POST');
    expect(captured[8]?.url).toBe('http://localhost/api/v1/admin/agent-ledger/entry-1/confirm');

    await apiModule.settleAdminAgentLedgerEntry('entry-1');
    expect(captured[9]?.method).toBe('POST');
    expect(captured[9]?.url).toBe('http://localhost/api/v1/admin/agent-ledger/entry-1/settle');
    expect(captured[9]?.body).toEqual({});
  });

});
