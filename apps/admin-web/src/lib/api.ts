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
