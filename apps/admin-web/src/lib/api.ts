// 运营后台统一 API 客户端出口（架构 §8.2：createClient({baseUrl, getToken})）。
// 所有请求均经 packages/api-client 发出；禁止在页面/组件内直接调用 fetch 或硬编码接口路径。
// 本文件集中封装后台使用的类型化调用（路径与类型均来自 openapi.yaml 生成的 schema）。

import {
  createApiClient,
  executeApiCall,
  type ApiCallResult,
  type ApiClient,
  type components,
  type HealthResponse,
  type ReadyResponse,
} from 'api-client';
import { getAdminToken } from './auth';

type Schemas = components['schemas'];

export type AuthMe = Schemas['AuthMeResponse'];
export type LoginResult = Schemas['LoginResponse'];
export type AdminUserSummary = Schemas['UserSummary'];
export type AdminCity = Schemas['City'];
export type CityUpsertInput = Schemas['CityUpsertRequest'];
export type AdminPageOfCity = Schemas['PageOfCity'];

export type AdminMerchant = Schemas['Merchant'];
export type AdminPageOfMerchant = Schemas['PageOfMerchant'];

export type AdminAgent = Schemas['Agent'];
export type AdminPageOfAgent = Schemas['PageOfAgent'];

export type AdminRoleGrant = Schemas['RoleGrant'];
export type AdminPageOfRoleGrant = Schemas['PageOfRoleGrant'];
export type RoleGrantInput = Schemas['RoleGrantRequest'];

export type AdminPageOfUser = Schemas['PageOfUserSummary'];

export type AdminFeatureFlag = Schemas['FeatureFlag'];
export type FeatureFlagUpdate = Schemas['FeatureFlagUpdateRequest'];
export type FeatureFlagHistory = Schemas['FeatureFlagHistory'];
export type AdminPageOfFeatureFlagHistory = Schemas['PageOfFeatureFlagHistory'];

export type AdminPilotWhitelistEntry = Schemas['PilotWhitelistEntry'];
export type PilotWhitelistInput = Schemas['PilotWhitelistRequest'];
export type AdminPageOfPilotWhitelist = Schemas['PageOfPilotWhitelistEntry'];

export type AdminAuditLog = Schemas['AuditLog'];
export type AdminPageOfAuditLog = Schemas['PageOfAuditLog'];

// ---- T17：审核 / 对账 / 看板 / AI / 分发复核 ----

/** 通用分页响应（与 OpenAPI PageOf* 结构一致）。 */
export interface AdminPage<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
}

/**
 * 审核工单：在契约 ModerationCase 基础上兼容服务端已落库但 DTO 暂未返回的
 * appeal_of / source / appellant_id 等关联字段（见 T11 moderation_case 表）。
 */
export type AdminModerationCase = Omit<Schemas['ModerationCase'], 'status'> & {
  status: string;
  appeal_of?: string | null;
  source?: string;
  appellant_id?: string | null;
  evidence_urls?: string[];
};
export type AdminPageOfModerationCase = AdminPage<AdminModerationCase>;

export type AdminContentPost = Schemas['ContentPost'];
export type AdminPageOfContentPost = Schemas['PageOfContentPost'];
export type ModerationResolveInput = Schemas['ModerationResolveRequest'];
export type AdminModerationResolution = ModerationResolveInput['resolution'];

/**
 * 对账异常：服务端实际返回 late_callback / amount_mismatch / orphan_callback / refund_failed，
 * 契约枚举暂未覆盖这些值，因此按 string 处理并保留未知类型展示。
 */
export type AdminReconcileCase = Omit<Schemas['ReconcileCase'], 'type'> & {
  type: string;
  external_ref?: string;
  payload_json?: unknown;
};
export type AdminPageOfReconcileCase = AdminPage<AdminReconcileCase>;

/**
 * 指标卡：架构约定“分母为 0 返回 null + note”，Value 运行时可空。
 * 页面统一经 formatMetric 展示为“—”并说明原因，禁止出现 NaN。
 */
export type AdminMetricCard = Omit<Schemas['MetricCard'], 'value'> & {
  value: number | null;
  note?: string | null;
};
export type AdminDashboardResponse = Omit<Schemas['DashboardResponse'], 'metrics'> & {
  metrics: AdminMetricCard[];
};
export type AdminAnalyticsOverview = Omit<Schemas['AnalyticsOverviewResponse'], 'metrics'> & {
  metrics: AdminMetricCard[];
};
export type AdminMerchantDashboard = Omit<Schemas['MerchantDashboardResponse'], 'metrics'> & {
  metrics: AdminMetricCard[];
};
export type AdminAgentDashboard = Schemas['AgentDashboardResponse'] & {
  leads_by_stage?: Record<string, number>;
  training_by_status?: Record<string, number>;
};

export type AdminDistributionTask = Schemas['DistributionTask'];
export type AdminPageOfDistributionTask = Schemas['PageOfDistributionTask'];
export type AdminChannelCapability = Schemas['ChannelCapability'];
export type AdminChannelAccount = Schemas['ChannelAccount'];
export type AdminPageOfChannelAccount = Schemas['PageOfChannelAccount'];
export type ChannelAccountCreateInput = Schemas['ChannelAccountUpsertRequest'];
export type AdminContentLicense = Schemas['ContentLicense'];
export type AdminPageOfContentLicense = Schemas['PageOfContentLicense'];
export type ContentLicenseInput = Schemas['ContentLicenseRequest'];
export type AdminDistributionTaskCreateInput = Schemas['DistributionTaskRequest'];
export type ManualPublishInput = Schemas['ManualPublishRequest'];
export type AdminDistributionAttribution = Schemas['DistributionAttribution'];

export type AdminAiAdvice = Schemas['AiAdvice'] & {
  degraded?: boolean;
  degraded_reason?: string;
  notice?: string;
  model_ref?: string;
  uncertainty_note?: string;
};
export type AdminPageOfAiAdvice = AdminPage<AdminAiAdvice>;
export type AdminAiStatus = Schemas['AiStatusResponse'];
export type AiAdviceCreateInput = Schemas['AiAdviceRequest'];
export type AiAdviceAccepted = Schemas['AcceptedResponse'];
export type AiFeedbackInput = Schemas['AiFeedbackRequest'];
export type AdminKnowledgeEntry = Schemas['KnowledgeEntry'];
export type AdminPageOfKnowledgeEntry = AdminPage<AdminKnowledgeEntry>;
export type KnowledgeEntryInput = Schemas['KnowledgeEntryRequest'];
export type KnowledgeReviewInput = Schemas['ModerationResolveRequest'];

/** API 基础地址：VITE_API_BASE_URL 优先，默认同源 /api（由 Vite dev server 代理到后端）。 */
export const API_BASE_URL: string = (
  (import.meta.env.VITE_API_BASE_URL ?? '').trim() || '/api'
).replace(/\/+$/, '');

/** 全后台唯一 API 客户端实例（Authorization 由 api-client 中间件按令牌自动附加）。 */
export const api: ApiClient = createApiClient({
  baseUrl: API_BASE_URL,
  getToken: () => getAdminToken(),
});

/** GET /healthz：进程存活探针（工作台连通性验证）。 */
export function fetchHealth(): Promise<HealthResponse> {
  return api.health.getHealthz();
}

/** GET /readyz：就绪探针（依赖不可用时抛出 ApiError，code=DEPENDENCY_UNAVAILABLE）。 */
export function fetchReadyz(): Promise<ReadyResponse> {
  return api.health.getReadyz();
}

// ---- 认证会话 ----

export interface PasswordLoginInput {
  username: string;
  password: string;
}

/** POST /v1/auth/login（provider=password）：平台/商户账号密码登录。 */
export function loginWithPassword(input: PasswordLoginInput): Promise<LoginResult> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/auth/login', {
        body: { provider: 'password', username: input.username, password: input.password },
      })) as ApiCallResult<LoginResult>,
  );
}

/** GET /v1/auth/me：当前用户、角色与可用入口（会话保持/刷新后恢复身份）。 */
export function fetchAuthMe(): Promise<AuthMe> {
  return executeApiCall(async () => (await api.GET('/v1/auth/me')) as ApiCallResult<AuthMe>);
}

/** POST /v1/auth/logout：吊销当前会话。 */
export function logoutSession(): Promise<void> {
  return executeApiCall(
    async () => (await api.POST('/v1/auth/logout')) as ApiCallResult<void>,
  );
}

// ---- 城市 ----

export interface PageQuery {
  page?: number;
  pageSize?: number;
}

export function listCities(params: PageQuery = {}): Promise<AdminPageOfCity> {
  const query: { page?: number; page_size?: number } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/cities', { params: { query } })) as ApiCallResult<AdminPageOfCity>,
  );
}

export function createCity(input: CityUpsertInput): Promise<AdminCity> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/cities', { body: input })) as ApiCallResult<AdminCity>,
  );
}

export function updateCity(id: string, input: CityUpsertInput): Promise<AdminCity> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/admin/cities/{id}', {
        params: { path: { id } },
        body: input,
      })) as ApiCallResult<AdminCity>,
  );
}

// ---- 商户 ----

export interface MerchantListQuery extends PageQuery {
  cityId?: string;
  status?: string;
}

export interface CreateMerchantInput {
  name: string;
  city_id: string;
  owner_user_id?: string;
  category?: string;
  description?: string;
  address?: string;
  phone?: string;
  lat?: number;
  lng?: number;
  status?: string;
}

export type UpdateMerchantInput = Partial<Omit<CreateMerchantInput, 'city_id'>>;

export function listMerchants(params: MerchantListQuery = {}): Promise<AdminPageOfMerchant> {
  const query: { page?: number; page_size?: number; city_id?: string; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.cityId) query.city_id = params.cityId;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/merchants', { params: { query } })) as ApiCallResult<AdminPageOfMerchant>,
  );
}

export function createMerchant(input: CreateMerchantInput): Promise<AdminMerchant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/merchants', { body: { ...input } })) as ApiCallResult<AdminMerchant>,
  );
}

export function updateMerchant(id: string, input: UpdateMerchantInput): Promise<AdminMerchant> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/admin/merchants/{id}', {
        params: { path: { id } },
        body: { ...input },
      })) as ApiCallResult<AdminMerchant>,
  );
}

export function bindMerchantAgent(id: string, agentId: string, reason: string): Promise<AdminMerchant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/merchants/{id}/bind-agent', {
        params: { path: { id } },
        body: { agent_id: agentId, reason },
      })) as ApiCallResult<AdminMerchant>,
  );
}

export function transferMerchantCity(id: string, cityId: string, reason: string): Promise<AdminMerchant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/merchants/{id}/transfer-city', {
        params: { path: { id } },
        body: { city_id: cityId, reason },
      })) as ApiCallResult<AdminMerchant>,
  );
}

// ---- 代理 ----

export interface CreateAgentInput {
  name: string;
  user_id?: string;
  contact_name?: string;
  contact_phone?: string;
  status?: string;
}

export type UpdateAgentInput = Partial<CreateAgentInput>;

export function listAgents(params: PageQuery = {}): Promise<AdminPageOfAgent> {
  const query: { page?: number; page_size?: number } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/agents', { params: { query } })) as ApiCallResult<AdminPageOfAgent>,
  );
}

export function createAgent(input: CreateAgentInput): Promise<AdminAgent> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/agents', { body: { ...input } })) as ApiCallResult<AdminAgent>,
  );
}

export function updateAgent(id: string, input: UpdateAgentInput): Promise<AdminAgent> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/admin/agents/{id}', {
        params: { path: { id } },
        body: { ...input },
      })) as ApiCallResult<AdminAgent>,
  );
}

export function grantAgentCity(id: string, cityId: string, validFrom?: string, validTo?: string): Promise<AdminAgent> {
  const body: { city_id: string; valid_from?: string; valid_to?: string } = { city_id: cityId };
  if (validFrom) body.valid_from = validFrom;
  if (validTo) body.valid_to = validTo;
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/agents/{id}/cities', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<AdminAgent>,
  );
}

export function revokeAgentCity(id: string, cityId: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/admin/agents/{id}/cities/{cityId}', {
        params: { path: { id, cityId } },
      })) as ApiCallResult<void>,
  );
}

// ---- 角色授权 ----

export interface RoleGrantListQuery extends PageQuery {
  userId?: string;
  scopeType?: string;
}

export function listRoleGrants(params: RoleGrantListQuery = {}): Promise<AdminPageOfRoleGrant> {
  const query: { page?: number; page_size?: number; user_id?: string; scope_type?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.userId) query.user_id = params.userId;
  if (params.scopeType) query.scope_type = params.scopeType;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/role-grants', { params: { query } })) as ApiCallResult<AdminPageOfRoleGrant>,
  );
}

export function createRoleGrant(input: RoleGrantInput): Promise<AdminRoleGrant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/role-grants', { body: input })) as ApiCallResult<AdminRoleGrant>,
  );
}

export function revokeRoleGrant(id: string, reason: string): Promise<AdminRoleGrant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/role-grants/{id}/revoke', {
        params: { path: { id } },
        body: { reason },
      })) as ApiCallResult<AdminRoleGrant>,
  );
}

// ---- 用户管理 ----

export interface UserListQuery extends PageQuery {
  q?: string;
}

export function listUsers(params: UserListQuery = {}): Promise<AdminPageOfUser> {
  const query: { page?: number; page_size?: number; q?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.q) query.q = params.q;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/users', { params: { query } })) as ApiCallResult<AdminPageOfUser>,
  );
}

export function freezeUser(id: string, reason: string): Promise<AdminUserSummary> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/users/{id}/freeze', {
        params: { path: { id } },
        body: { reason },
      })) as ApiCallResult<AdminUserSummary>,
  );
}

export function unfreezeUser(id: string): Promise<AdminUserSummary> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/users/{id}/unfreeze', {
        params: { path: { id } },
      })) as ApiCallResult<AdminUserSummary>,
  );
}

export function grantUserRole(userId: string, input: Omit<RoleGrantInput, 'user_id'>): Promise<AdminRoleGrant> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/users/{id}/grant', {
        params: { path: { id: userId } },
        body: { ...input, user_id: userId },
      })) as ApiCallResult<AdminRoleGrant>,
  );
}

// ---- 功能开关 ----

export interface FeatureFlagListQuery {
  scopeType?: string;
  scopeId?: string;
}

export function listFeatureFlags(params: FeatureFlagListQuery = {}): Promise<AdminFeatureFlag[]> {
  const query: { scope_type?: string; scope_id?: string } = {};
  if (params.scopeType) query.scope_type = params.scopeType;
  if (params.scopeId) query.scope_id = params.scopeId;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/feature-flags', { params: { query } })) as ApiCallResult<AdminFeatureFlag[]>,
  );
}

export function putFeatureFlag(input: FeatureFlagUpdate): Promise<AdminFeatureFlag> {
  return executeApiCall(
    async () =>
      (await api.PUT('/v1/admin/feature-flags', { body: input })) as ApiCallResult<AdminFeatureFlag>,
  );
}

export function killFeatureFlag(featureKey: string, reason: string): Promise<AdminFeatureFlag> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/feature-flags/kill', {
        body: { feature_key: featureKey as FeatureFlagUpdate['feature_key'], reason },
      })) as ApiCallResult<AdminFeatureFlag>,
  );
}

export interface FlagHistoryQuery extends PageQuery {
  scopeType?: string;
  scopeId?: string;
  featureKey?: string;
}

export function listFeatureFlagHistory(params: FlagHistoryQuery = {}): Promise<AdminPageOfFeatureFlagHistory> {
  const query: { page?: number; page_size?: number; scope_type?: string; scope_id?: string; feature_key?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.scopeType) query.scope_type = params.scopeType;
  if (params.scopeId) query.scope_id = params.scopeId;
  if (params.featureKey) query.feature_key = params.featureKey;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/feature-flags/history', { params: { query } })) as ApiCallResult<AdminPageOfFeatureFlagHistory>,
  );
}

export function rollbackFeatureFlag(id: string, version: number, reason: string): Promise<AdminFeatureFlag> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/feature-flags/{id}/rollback', {
        params: { path: { id } },
        body: { version, reason },
      })) as ApiCallResult<AdminFeatureFlag>,
  );
}

// ---- 试点白名单 ----

export interface PilotWhitelistListQuery extends PageQuery {
  scopeType?: string;
}

export function listPilotWhitelist(params: PilotWhitelistListQuery = {}): Promise<AdminPageOfPilotWhitelist> {
  const query: { page?: number; page_size?: number; scope_type?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.scopeType) query.scope_type = params.scopeType;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/pilot-whitelist', { params: { query } })) as ApiCallResult<AdminPageOfPilotWhitelist>,
  );
}

export function addPilotWhitelist(input: PilotWhitelistInput): Promise<AdminPilotWhitelistEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/pilot-whitelist', { body: input })) as ApiCallResult<AdminPilotWhitelistEntry>,
  );
}

export function removePilotWhitelist(scopeType: string, scopeId: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/admin/pilot-whitelist', {
        params: { query: { scope_type: scopeType, scope_id: scopeId } },
      })) as ApiCallResult<void>,
  );
}

// ---- 审计日志 ----

export interface AuditLogQuery extends PageQuery {
  scopeType?: string;
  scopeId?: string;
  action?: string;
  from?: string;
  to?: string;
}

export function listAuditLogs(params: AuditLogQuery = {}): Promise<AdminPageOfAuditLog> {
  const query: {
    page?: number;
    page_size?: number;
    scope_type?: string;
    scope_id?: string;
    action?: string;
    from?: string;
    to?: string;
  } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.scopeType) query.scope_type = params.scopeType;
  if (params.scopeId) query.scope_id = params.scopeId;
  if (params.action) query.action = params.action;
  if (params.from) query.from = params.from;
  if (params.to) query.to = params.to;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/audit-logs', { params: { query } })) as ApiCallResult<AdminPageOfAuditLog>,
  );
}

// ---- 内容审核与审核工单（T17：T11 已提供后端接口） ----

export interface AdminContentListQuery extends PageQuery {
  reviewStatus?: string;
}

/** GET /v1/admin/contents：内容审核队列（可按 review_status 筛选）。 */
export function listAdminContents(params: AdminContentListQuery = {}): Promise<AdminPageOfContentPost> {
  const query: { page?: number; page_size?: number; review_status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.reviewStatus) query.review_status = params.reviewStatus;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/contents', { params: { query } })) as ApiCallResult<AdminPageOfContentPost>,
  );
}

/** POST /v1/admin/contents/{id}/review：审核内容（approve/reject_content/hide/restore）。 */
export function reviewAdminContent(id: string, input: ModerationResolveInput): Promise<AdminContentPost> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/contents/{id}/review', {
        params: { path: { id } },
        body: input,
      })) as ApiCallResult<AdminContentPost>,
  );
}

export interface ModerationCaseListQuery extends PageQuery {
  status?: string;
  targetType?: string;
}

/** GET /v1/admin/moderation-cases：举报/申诉审核工单列表。 */
export function listModerationCases(
  params: ModerationCaseListQuery = {},
): Promise<AdminPageOfModerationCase> {
  const query: { page?: number; page_size?: number; status?: string; target_type?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  if (params.targetType) query.target_type = params.targetType;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/moderation-cases', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPageOfModerationCase>,
  );
}

export interface ModerationResolveActionInput {
  resolution: AdminModerationResolution;
  note: string;
}

/** POST /v1/admin/moderation-cases/{id}/resolve：处理举报工单（uphold/reject/hide/restore）。 */
export function resolveModerationCase(
  id: string,
  input: ModerationResolveActionInput,
): Promise<AdminModerationCase> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/moderation-cases/{id}/resolve', {
        params: { path: { id } },
        body: { resolution: input.resolution, note: input.note },
      })) as unknown as ApiCallResult<AdminModerationCase>,
  );
}

export interface AppealDecisionInput {
  resolution: string;
  note: string;
}

/** POST /v1/admin/moderation-cases/{id}/appeals/decide：裁决申诉（restore/hide/reject_content/uphold/reject）。 */
export function decideModerationAppeal(id: string, input: AppealDecisionInput): Promise<AdminModerationCase> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/moderation-cases/{id}/appeals/decide', {
        params: { path: { id } },
        body: { resolution: input.resolution, note: input.note },
      })) as unknown as ApiCallResult<AdminModerationCase>,
  );
}

// ---- 异常对账（T17：T10 已提供后端接口） ----

export interface ReconcileCaseListQuery extends PageQuery {
  status?: string;
}

/** GET /v1/admin/reconcile-cases：对账异常工单列表（open/resolved/ignored）。 */
export function listReconcileCases(params: ReconcileCaseListQuery = {}): Promise<AdminPageOfReconcileCase> {
  const query: { page?: number; page_size?: number; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/reconcile-cases', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPageOfReconcileCase>,
  );
}

export interface ReconcileResolveInput {
  status: 'resolved' | 'ignored';
  resolution: string;
}

/** POST /v1/admin/reconcile-cases/{id}/resolve：处理对账异常工单。 */
export function resolveReconcileCase(id: string, input: ReconcileResolveInput): Promise<AdminReconcileCase> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/reconcile-cases/{id}/resolve', {
        params: { path: { id } },
        body: { status: input.status, resolution: input.resolution },
      })) as unknown as ApiCallResult<AdminReconcileCase>,
  );
}

// ---- 看板与数据分析 ----

export interface DashboardRangeQuery {
  from?: string;
  to?: string;
}

export interface AdminDashboardQuery extends DashboardRangeQuery {
  cityId?: string;
}

/** GET /v1/admin/dashboard：平台/城市看板（from/to/city_id）。 */
export function fetchAdminDashboard(params: AdminDashboardQuery = {}): Promise<AdminDashboardResponse> {
  const query: { from?: string; to?: string; city_id?: string } = {};
  if (params.from) query.from = params.from;
  if (params.to) query.to = params.to;
  if (params.cityId) query.city_id = params.cityId;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/dashboard', {
        params: { query },
      })) as unknown as ApiCallResult<AdminDashboardResponse>,
  );
}

/** GET /v1/admin/analytics/overview：平台数据分析总览。 */
export function fetchAdminAnalyticsOverview(): Promise<AdminAnalyticsOverview> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/analytics/overview')) as unknown as ApiCallResult<AdminAnalyticsOverview>,
  );
}

/** GET /v1/agent/dashboard：城市运营/代理看板。 */
export function fetchAgentDashboard(): Promise<AdminAgentDashboard> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/dashboard')) as unknown as ApiCallResult<AdminAgentDashboard>,
  );
}

/** GET /v1/merchant/dashboard：商户经营看板（from/to）。 */
export function fetchMerchantDashboard(params: DashboardRangeQuery = {}): Promise<AdminMerchantDashboard> {
  const query: { from?: string; to?: string } = {};
  if (params.from) query.from = params.from;
  if (params.to) query.to = params.to;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/dashboard', {
        params: { query },
      })) as unknown as ApiCallResult<AdminMerchantDashboard>,
  );
}

// ---- AI 建议复核（数据接口由 T20 提供；未就绪/关闭时页面需优雅降级） ----

export interface AiAdviceListQuery extends PageQuery {
  scopeType?: string;
  scopeId?: string;
  assistantType?: string;
  status?: string;
}

/** GET /v1/ai/advice：AI 建议列表。 */
export function listAiAdvice(params: AiAdviceListQuery = {}): Promise<AdminPageOfAiAdvice> {
  const query: {
    page?: number;
    page_size?: number;
    scope_type?: string;
    scope_id?: string;
    assistant_type?: string;
    status?: string;
  } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.scopeType) query.scope_type = params.scopeType;
  if (params.scopeId) query.scope_id = params.scopeId;
  if (params.assistantType) query.assistant_type = params.assistantType;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ai/advice', { params: { query } })) as unknown as ApiCallResult<AdminPageOfAiAdvice>,
  );
}

/** POST /v1/ai/advice：创建 AI 建议生成任务（202 受理，返回 job_id）。 */
export function createAiAdvice(input: AiAdviceCreateInput): Promise<AiAdviceAccepted> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ai/advice', {
        body: input,
      })) as unknown as ApiCallResult<AiAdviceAccepted>,
  );
}

/** GET /v1/ai/advice/{id}：AI 建议详情（含证据窗口/样本量/不确定性）。 */
export function getAiAdvice(id: string): Promise<AdminAiAdvice> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ai/advice/{id}', {
        params: { path: { id } },
      })) as unknown as ApiCallResult<AdminAiAdvice>,
  );
}

/** GET /v1/ai/status：AI 提供方状态（未配置→degraded）。 */
export function fetchAiStatus(): Promise<AdminAiStatus> {
  return executeApiCall(
    async () => (await api.GET('/v1/ai/status')) as unknown as ApiCallResult<AdminAiStatus>,
  );
}

/** POST /v1/ai/advice/{id}/approve：人工审批通过 AI 建议。 */
export function approveAiAdvice(id: string, note?: string): Promise<AdminAiAdvice> {
  const body: { note?: string } = {};
  if (note && note.trim()) body.note = note.trim();
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ai/advice/{id}/approve', {
        params: { path: { id } },
        body,
      })) as unknown as ApiCallResult<AdminAiAdvice>,
  );
}

/** POST /v1/ai/advice/{id}/reject：人工驳回 AI 建议（reason 必填）。 */
export function rejectAiAdvice(id: string, reason: string): Promise<AdminAiAdvice> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ai/advice/{id}/reject', {
        params: { path: { id } },
        body: { reason },
      })) as unknown as ApiCallResult<AdminAiAdvice>,
  );
}

/** POST /v1/ai/advice/{id}/feedback：反馈 AI 建议采纳与实际效果。 */
export function feedbackAiAdvice(id: string, input: AiFeedbackInput): Promise<AdminAiAdvice> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ai/advice/{id}/feedback', {
        params: { path: { id } },
        body: input,
      })) as unknown as ApiCallResult<AdminAiAdvice>,
  );
}

// ---- 知识条目管理（T21，管理端 /v1/admin/knowledge/entries*） ----

export interface KnowledgeEntryListQuery extends PageQuery {
  status?: string;
}

/** GET /v1/admin/knowledge/entries：管理端知识条目列表（可按状态筛选）。 */
export function listAdminKnowledgeEntries(
  params: KnowledgeEntryListQuery = {},
): Promise<AdminPageOfKnowledgeEntry> {
  const query: { page?: number; page_size?: number; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/knowledge/entries', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPageOfKnowledgeEntry>,
  );
}

/** POST /v1/admin/knowledge/entries：新建知识条目（草稿，version=1）。 */
export function createKnowledgeEntry(input: KnowledgeEntryInput): Promise<AdminKnowledgeEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/knowledge/entries', {
        body: input,
      })) as unknown as ApiCallResult<AdminKnowledgeEntry>,
  );
}

/** POST /v1/admin/knowledge/entries/{id}/review：审核知识条目（approve→待审核；reject→草稿；hide→归档）。 */
export function reviewKnowledgeEntry(
  id: string,
  input: KnowledgeReviewInput,
): Promise<AdminKnowledgeEntry> {
  const body: KnowledgeReviewInput = { resolution: input.resolution };
  if (input.note?.trim()) body.note = input.note.trim();
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/knowledge/entries/{id}/review', {
        params: { path: { id } },
        body,
      })) as unknown as ApiCallResult<AdminKnowledgeEntry>,
  );
}

/** POST /v1/admin/knowledge/entries/{id}/publish：发布待审核知识条目。 */
export function publishKnowledgeEntry(id: string): Promise<AdminKnowledgeEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/knowledge/entries/{id}/publish', {
        params: { path: { id } },
      })) as unknown as ApiCallResult<AdminKnowledgeEntry>,
  );
}

/** POST /v1/admin/knowledge/entries/{id}/archive：归档知识条目。 */
export function archiveKnowledgeEntry(id: string): Promise<AdminKnowledgeEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/knowledge/entries/{id}/archive', {
        params: { path: { id } },
      })) as unknown as ApiCallResult<AdminKnowledgeEntry>,
  );
}

// ---- 分发任务复核（数据接口由 T18 提供；未就绪/关闭时页面需优雅降级） ----

export interface DistributionTaskListQuery extends PageQuery {
  status?: string;
}

/** GET /v1/admin/distribution-tasks：分发任务复核列表。 */
export function listAdminDistributionTasks(
  params: DistributionTaskListQuery = {},
): Promise<AdminPageOfDistributionTask> {
  const query: { page?: number; page_size?: number; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/distribution-tasks', {
        params: { query },
      })) as ApiCallResult<AdminPageOfDistributionTask>,
  );
}

/** POST /v1/admin/distribution-tasks/{id}/approve：审核通过分发任务（留痕写入理由）。 */
export function approveAdminDistributionTask(id: string, note: string): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/distribution-tasks/{id}/approve', {
        params: { path: { id } },
        body: { resolution: 'approve', note },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** POST /v1/admin/distribution-tasks/{id}/reject：驳回分发任务（理由必填）。 */
export function rejectAdminDistributionTask(id: string, note: string): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/distribution-tasks/{id}/reject', {
        params: { path: { id } },
        body: { resolution: 'reject_content', note },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

// ---- 城市运营/代理：通用分页与看板（T14，响应在 OpenAPI 字段基础上补充架构字段） ----

export interface AdminLead {
  id: string;
  platform_id?: string;
  city_id?: string;
  agent_id: string;
  merchant_name: string;
  contact_name?: string;
  contact_phone?: string;
  address?: string;
  source?: string;
  stage: string;
  next_follow_up_at?: string;
  next_action_at?: string;
  note?: string;
  notes?: string;
  owner_user_id?: string;
  converted_merchant_id?: string;
  created_at?: string;
  updated_at?: string;
}

export interface LeadListQuery extends PageQuery {
  stage?: string;
}

export interface CreateLeadInput {
  city_id: string;
  merchant_name: string;
  contact_name?: string;
  contact_phone?: string;
  address?: string;
  source?: string;
  notes?: string;
  agent_id?: string;
  owner_user_id?: string;
  next_action_at?: string;
}

export type UpdateLeadInput = Partial<CreateLeadInput>;

export interface AdvanceLeadStageInput {
  stage: string;
  note?: string;
}

export interface ConvertLeadInput {
  owner_user_id?: string;
  owner_phone?: string;
  merchant_name?: string;
  category?: string;
  description?: string;
  address?: string;
  phone?: string;
}

export interface AdminOperatingTemplate {
  id: string;
  platform_id?: string;
  city_id?: string;
  merchant_id?: string;
  scope_type: string;
  scope_id?: string;
  title: string;
  category: string;
  content: string;
  body_md: string;
  status: string;
  version: number;
  reviewed_by?: string;
  reviewed_at?: string;
  published_at?: string;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
}

export interface OperatingTemplateListQuery extends PageQuery {
  status?: string;
  scopeType?: string;
}

export interface CreateOperatingTemplateInput {
  title: string;
  category: string;
  content: string;
  scope_type: 'platform' | 'city' | 'merchant';
  scope_id?: string;
  status?: 'draft' | 'pending_review';
}

export interface AdminTrainingTask {
  id: string;
  platform_id?: string;
  city_id?: string;
  merchant_id?: string;
  agent_id?: string;
  owner_type: string;
  owner_id: string;
  template_id?: string;
  title: string;
  description?: string;
  assignee_id?: string;
  assignee_user_id?: string;
  due_at?: string;
  status: string;
  result?: Record<string, unknown>;
  feedback?: Record<string, unknown>;
  completed_at?: string;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
}

export interface TrainingTaskListQuery extends PageQuery {
  status?: string;
}

export interface CreateTrainingTaskInput {
  title: string;
  description?: string;
  owner_type: 'agent' | 'merchant';
  owner_id: string;
  city_id?: string;
  template_id?: string;
  assignee_user_id?: string;
  due_at?: string;
}

export interface PatchTrainingTaskInput {
  title?: string;
  description?: string;
  assignee_user_id?: string;
  due_at?: string;
  status?: string;
  feedback?: Record<string, unknown>;
}

export interface AdminInspectionFinding {
  item: string;
  passed: boolean;
  note?: string;
}

export interface AdminInspection {
  id: string;
  city_id: string;
  merchant_id: string;
  agent_id: string;
  inspector_user_id?: string;
  inspected_at: string;
  findings?: AdminInspectionFinding[];
  media_urls?: string[];
  note?: string;
  score?: number;
  checklist?: unknown;
  result: string;
  rectification_note?: string;
  status: string;
  attachments?: unknown;
  created_at?: string;
  updated_at?: string;
}

export interface CreateInspectionInput {
  merchant_id: string;
  inspected_at?: string;
  score?: number;
  findings?: AdminInspectionFinding[];
  media_urls?: string[];
  note?: string;
  result?: string;
  rectification_note?: string;
  status?: string;
}

export interface AdminServiceTicket {
  id: string;
  platform_id?: string;
  city_id: string;
  merchant_id?: string;
  agent_id?: string;
  ticket_no: string;
  type: string;
  priority: string;
  title: string;
  description?: string;
  status: string;
  assignee_id?: string;
  assignee_user_id?: string;
  resolution?: string;
  related_booking_id?: string;
  created_by?: string;
  resolved_at?: string;
  closed_at?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ServiceTicketListQuery extends PageQuery {
  status?: string;
}

export interface CreateServiceTicketInput {
  merchant_id: string;
  type: string;
  priority?: string;
  title: string;
  description?: string;
  assignee_user_id?: string;
  related_booking_id?: string;
}

export interface PatchServiceTicketInput {
  title?: string;
  description?: string;
  priority?: string;
  assignee_user_id?: string;
  status?: string;
  resolution?: string;
}

/** GET /v1/agent/cities：当前运营/代理主体的授权城市（全角色可用）。 */
export function listAgentCities(): Promise<AdminCity[]> {
  return executeApiCall(
    async () => (await api.GET('/v1/agent/cities')) as unknown as ApiCallResult<AdminCity[]>,
  );
}

/** GET /v1/agent/merchants：授权范围内商户（全角色可用，作为下拉数据源）。 */
export function listAgentMerchants(params: PageQuery = {}): Promise<AdminPage<AdminMerchant>> {
  const query: { page?: number; page_size?: number } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/merchants', { params: { query } })) as unknown as ApiCallResult<AdminPage<AdminMerchant>>,
  );
}

// ---- 招募线索（T14） ----

export function listAgentLeads(params: LeadListQuery = {}): Promise<AdminPage<AdminLead>> {
  const query: { page?: number; page_size?: number; stage?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.stage) query.stage = params.stage;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/leads', { params: { query } })) as unknown as ApiCallResult<AdminPage<AdminLead>>,
  );
}

export function createAgentLead(input: CreateLeadInput): Promise<AdminLead> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/leads', {
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminLead>,
  );
}

export function updateAgentLead(id: string, input: UpdateLeadInput): Promise<AdminLead> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/agent/leads/{id}', {
        params: { path: { id } },
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminLead>,
  );
}

export function advanceAgentLeadStage(id: string, input: AdvanceLeadStageInput): Promise<AdminLead> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/leads/{id}/stage', {
        params: { path: { id } },
        body: {
          stage: input.stage,
          ...(input.note !== undefined ? { note: input.note } : {}),
        },
      })) as unknown as ApiCallResult<AdminLead>,
  );
}

export function convertAgentLead(id: string, input: ConvertLeadInput = {}): Promise<AdminLead> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/leads/{id}/convert', {
        params: { path: { id } },
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminLead>,
  );
}

// ---- 运营模板（平台管理端，T14） ----

export function listOperatingTemplates(
  params: OperatingTemplateListQuery = {},
): Promise<AdminPage<AdminOperatingTemplate>> {
  const query: { page?: number; page_size?: number; status?: string; scope_type?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  if (params.scopeType) query.scope_type = params.scopeType;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/operating-templates', {
        params: { query: query as unknown as { page?: number; page_size?: number } },
      })) as unknown as ApiCallResult<AdminPage<AdminOperatingTemplate>>,
  );
}

export function createOperatingTemplate(
  input: CreateOperatingTemplateInput,
): Promise<AdminOperatingTemplate> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/operating-templates', {
        body: { ...input } as unknown as Schemas['OperatingTemplateRequest'],
      })) as unknown as ApiCallResult<AdminOperatingTemplate>,
  );
}

export function publishOperatingTemplate(id: string): Promise<AdminOperatingTemplate> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/operating-templates/{id}/publish', {
        params: { path: { id } },
      })) as unknown as ApiCallResult<AdminOperatingTemplate>,
  );
}

export function archiveOperatingTemplate(id: string): Promise<AdminOperatingTemplate> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/operating-templates/{id}/archive', {
        params: { path: { id } },
      })) as unknown as ApiCallResult<AdminOperatingTemplate>,
  );
}

// ---- 培训任务（T14） ----

export function listAgentTrainingTasks(
  params: TrainingTaskListQuery = {},
): Promise<AdminPage<AdminTrainingTask>> {
  const query: { page?: number; page_size?: number; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/training-tasks', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPage<AdminTrainingTask>>,
  );
}

export function createAgentTrainingTask(input: CreateTrainingTaskInput): Promise<AdminTrainingTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/training-tasks', {
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminTrainingTask>,
  );
}

export function patchAgentTrainingTask(
  id: string,
  input: PatchTrainingTaskInput,
): Promise<AdminTrainingTask> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/agent/training-tasks/{id}', {
        params: { path: { id } },
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminTrainingTask>,
  );
}

// ---- 巡检记录（T14） ----

export function listAgentInspections(params: PageQuery = {}): Promise<AdminPage<AdminInspection>> {
  const query: { page?: number; page_size?: number } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/inspections', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPage<AdminInspection>>,
  );
}

export function createAgentInspection(input: CreateInspectionInput): Promise<AdminInspection> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/inspections', {
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminInspection>,
  );
}

// ---- 服务工单（T14） ----

export function listAgentServiceTickets(
  params: ServiceTicketListQuery = {},
): Promise<AdminPage<AdminServiceTicket>> {
  const query: { page?: number; page_size?: number; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/agent/service-tickets', {
        params: { query },
      })) as unknown as ApiCallResult<AdminPage<AdminServiceTicket>>,
  );
}

export function createAgentServiceTicket(
  input: CreateServiceTicketInput,
): Promise<AdminServiceTicket> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/agent/service-tickets', {
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminServiceTicket>,
  );
}

export function patchAgentServiceTicket(
  id: string,
  input: PatchServiceTicketInput,
): Promise<AdminServiceTicket> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/agent/service-tickets/{id}', {
        params: { path: { id } },
        body: { ...input } as Record<string, unknown>,
      })) as unknown as ApiCallResult<AdminServiceTicket>,
  );
}

// ---- 计费：营业日账单、费率版本、代理收益账本（T15） ----

export type AdminServiceDayBill = Schemas['ServiceDayBill'];
export type AdminPageOfServiceDayBill = Schemas['PageOfServiceDayBill'];
export type AdminTariffVersion = Schemas['TariffVersion'];
export type AdminAgentLedgerEntry = Schemas['AgentRevenueLedgerEntry'];
export type AdminPageOfAgentRevenueLedger = Schemas['PageOfAgentRevenueLedgerEntry'];

export interface AdminBillListQuery extends PageQuery {
  cityId?: string;
  merchantId?: string;
  businessDay?: string;
}

export function listAdminBills(params: AdminBillListQuery = {}): Promise<AdminPageOfServiceDayBill> {
  const query: {
    page?: number;
    page_size?: number;
    city_id?: string;
    merchant_id?: string;
    business_day?: string;
  } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.cityId) query.city_id = params.cityId;
  if (params.merchantId) query.merchant_id = params.merchantId;
  if (params.businessDay) query.business_day = params.businessDay;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/bills', {
        params: { query },
      })) as ApiCallResult<AdminPageOfServiceDayBill>,
  );
}

export function confirmAdminBill(id: string): Promise<AdminServiceDayBill> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/bills/{id}/confirm', {
        params: { path: { id } },
      })) as ApiCallResult<AdminServiceDayBill>,
  );
}

export function markAdminBillPaid(id: string): Promise<AdminServiceDayBill> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/bills/{id}/mark-paid', {
        params: { path: { id } },
        body: {},
      })) as ApiCallResult<AdminServiceDayBill>,
  );
}

export function waiveAdminBill(id: string, reason: string): Promise<AdminServiceDayBill> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/bills/{id}/waive', {
        params: { path: { id } },
        body: { reason },
      })) as ApiCallResult<AdminServiceDayBill>,
  );
}

export function adjustAdminBill(
  id: string,
  adjustmentFen: number,
  reason: string,
): Promise<AdminServiceDayBill> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/bills/{id}/adjust', {
        params: { path: { id } },
        body: { adjustment_fen: adjustmentFen, reason },
      })) as ApiCallResult<AdminServiceDayBill>,
  );
}

export interface CreateTariffInput {
  fee_type: 'saas_day_fee';
  amount_fen: number;
  ratio_bp?: number;
  effective_from?: string;
  status?: 'draft' | 'active';
}

export function listAdminTariffs(): Promise<AdminTariffVersion[]> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/tariffs')) as ApiCallResult<AdminTariffVersion[]>,
  );
}

export function createAdminTariff(input: CreateTariffInput): Promise<AdminTariffVersion> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/tariffs', {
        body: input,
      })) as ApiCallResult<AdminTariffVersion>,
  );
}

export interface AgentLedgerListQuery extends PageQuery {
  agentId?: string;
  status?: string;
}

export function listAdminAgentLedger(
  params: AgentLedgerListQuery = {},
): Promise<AdminPageOfAgentRevenueLedger> {
  const query: { page?: number; page_size?: number; agent_id?: string; status?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.agentId) query.agent_id = params.agentId;
  if (params.status) query.status = params.status;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/admin/agent-ledger', {
        params: { query },
      })) as ApiCallResult<AdminPageOfAgentRevenueLedger>,
  );
}

export function confirmAdminAgentLedgerEntry(id: string): Promise<AdminAgentLedgerEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/agent-ledger/{id}/confirm', {
        params: { path: { id } },
      })) as ApiCallResult<AdminAgentLedgerEntry>,
  );
}

export function settleAdminAgentLedgerEntry(id: string): Promise<AdminAgentLedgerEntry> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/admin/agent-ledger/{id}/settle', {
        params: { path: { id } },
        body: {},
      })) as ApiCallResult<AdminAgentLedgerEntry>,
  );
}

// ---- 渠道能力矩阵 / 渠道账号 / 内容授权与内容池 / 分发任务（T19：基于 T18 契约） ----

export interface ChannelAccountListQuery extends PageQuery {
  ownerType?: string;
  ownerId?: string;
}

/** GET /v1/channels：渠道能力矩阵（含能力详情、是否外部渠道与启用状态）。 */
export function listChannels(): Promise<AdminChannelCapability[]> {
  return executeApiCall(
    async () => (await api.GET('/v1/channels')) as ApiCallResult<AdminChannelCapability[]>,
  );
}

/** GET /v1/channel-accounts：渠道账号列表（平台管理员可按归属筛选）。 */
export function listChannelAccounts(
  params: ChannelAccountListQuery = {},
): Promise<AdminPageOfChannelAccount> {
  const query: { page?: number; page_size?: number; owner_type?: string; owner_id?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.ownerType) query.owner_type = params.ownerType;
  if (params.ownerId) query.owner_id = params.ownerId;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/channel-accounts', {
        params: { query },
      })) as ApiCallResult<AdminPageOfChannelAccount>,
  );
}

/** POST /v1/channel-accounts：登记渠道账号（仅保存令牌引用，禁止明文凭证字段）。 */
export function createChannelAccount(
  input: ChannelAccountCreateInput,
): Promise<AdminChannelAccount> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/channel-accounts', {
        body: { ...input },
      })) as ApiCallResult<AdminChannelAccount>,
  );
}

export interface ChannelAccountPatchInput {
  display_name?: string;
  external_account_id?: string;
  auth_status?: string;
  status?: string;
  access_token_ref?: string;
  refresh_token_ref?: string;
  expires_at?: string;
}

/** PATCH /v1/channel-accounts/{id}：更新账号显示名/绑定引用与状态。 */
export function updateChannelAccount(
  id: string,
  input: ChannelAccountPatchInput,
): Promise<AdminChannelAccount> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/channel-accounts/{id}', {
        params: { path: { id } },
        body: { ...input },
      })) as ApiCallResult<AdminChannelAccount>,
  );
}

/** POST /v1/channel-accounts/{id}/revoke：撤回账号授权（幂等）。 */
export function revokeChannelAccount(id: string): Promise<AdminChannelAccount> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/channel-accounts/{id}/revoke', {
        params: { path: { id } },
      })) as ApiCallResult<AdminChannelAccount>,
  );
}

/** GET /v1/content-licenses：内容授权列表。 */
export function listContentLicenses(params: PageQuery = {}): Promise<AdminPageOfContentLicense> {
  const query: { page?: number; page_size?: number } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/content-licenses', {
        params: { query },
      })) as ApiCallResult<AdminPageOfContentLicense>,
  );
}

/** POST /v1/content/{id}/license：授予内容使用范围（city_pool / channel_distribution / internal）。 */
export function createContentLicense(
  contentId: string,
  input: ContentLicenseInput,
): Promise<AdminContentLicense> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/content/{id}/license', {
        params: { path: { id: contentId } },
        body: { ...input },
      })) as ApiCallResult<AdminContentLicense>,
  );
}

/** POST /v1/content-licenses/{id}/revoke：撤回内容授权（级联撤回未发布任务）。 */
export function revokeContentLicense(id: string): Promise<AdminContentLicense> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/content-licenses/{id}/revoke', {
        params: { path: { id } },
      })) as ApiCallResult<AdminContentLicense>,
  );
}

export interface ContentPoolListQuery extends PageQuery {
  cityId?: string;
}

/** GET /v1/content-pool：城市内容池（已通过审核且具备有效 city_pool 授权的内容）。 */
export function listContentPool(params: ContentPoolListQuery = {}): Promise<AdminPageOfContentPost> {
  const query: { page?: number; page_size?: number; city_id?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.cityId) query.city_id = params.cityId;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/content-pool', {
        params: { query },
      })) as ApiCallResult<AdminPageOfContentPost>,
  );
}

export type DistributionTaskCreateInput = AdminDistributionTaskCreateInput;
export interface DistributionTaskPatchInput {
  title?: string;
  body?: string;
  media_urls?: string[];
  scheduled_at?: string;
}

/** GET /v1/distribution-tasks：分发任务列表（可按状态/账号筛选）。 */
export function listDistributionTasks(
  params: DistributionTaskListQuery & { accountId?: string } = {},
): Promise<AdminPageOfDistributionTask> {
  const query: { page?: number; page_size?: number; status?: string; account_id?: string } = {};
  if (params.page !== undefined) query.page = params.page;
  if (params.pageSize !== undefined) query.page_size = params.pageSize;
  if (params.status) query.status = params.status;
  if (params.accountId) query.account_id = params.accountId;
  return executeApiCall(
    async () =>
      (await api.GET('/v1/distribution-tasks', {
        params: { query },
      })) as ApiCallResult<AdminPageOfDistributionTask>,
  );
}

/** POST /v1/distribution-tasks：创建分发任务（draft）。 */
export function createDistributionTask(
  input: DistributionTaskCreateInput,
): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/distribution-tasks', {
        body: { ...input },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** GET /v1/distribution-tasks/{id}：分发任务详情（含发布结果/归因参数/失败原因）。 */
export function getDistributionTask(id: string): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/distribution-tasks/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** PATCH /v1/distribution-tasks/{id}：更新草稿/驳回/失败任务标题、正文与计划时间。 */
export function updateDistributionTask(
  id: string,
  input: DistributionTaskPatchInput,
): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/distribution-tasks/{id}', {
        params: { path: { id } },
        body: { ...input },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** POST /v1/distribution-tasks/{id}/submit：提交审核（draft/rejected/failed → pending_review）。 */
export function submitDistributionTask(id: string): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/distribution-tasks/{id}/submit', {
        params: { path: { id } },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** POST /v1/distribution-tasks/{id}/withdraw：撤回任务（已发布任务撤回后保留发布结果）。 */
export function withdrawDistributionTask(id: string): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/distribution-tasks/{id}/withdraw', {
        params: { path: { id } },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** POST /v1/distribution-tasks/{id}/manual-publish：人工发布结果回填（ready → published）。 */
export function manualPublishDistributionTask(
  id: string,
  input: ManualPublishInput,
): Promise<AdminDistributionTask> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/distribution-tasks/{id}/manual-publish', {
        params: { path: { id } },
        body: { ...input },
      })) as ApiCallResult<AdminDistributionTask>,
  );
}

/** GET /v1/distribution-tasks/{id}/attribution：分发归因数据（缺失时 available=false，不编造计数）。 */
export function getDistributionTaskAttribution(id: string): Promise<AdminDistributionAttribution> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/distribution-tasks/{id}/attribution', {
        params: { path: { id } },
      })) as ApiCallResult<AdminDistributionAttribution>,
  );
}
