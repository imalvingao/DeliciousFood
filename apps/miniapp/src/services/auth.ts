/**
 * 登录 / 会话 / 身份绑定接口（T06 契约，对应 docs/api.md 3.0）。
 * 全部经 api-client 的 executeApiCall 统一解包与错误归一化。
 */

import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';

type Schemas = components['schemas'];

export type UserSummary = Schemas['UserSummary'];
export type UserRole = Schemas['LoginResponse']['roles'][number];
export type MerchantContext = Schemas['MerchantContext'];
export type LoginRequest = Schemas['LoginRequest'];
export type LoginResponse = Schemas['LoginResponse'];
export type AuthMe = Schemas['AuthMeResponse'];
export type UserIdentity = Schemas['UserIdentity'];
export type BindIdentityRequest = Schemas['BindIdentityRequest'];
export type ChannelCapability = Schemas['ChannelCapability'];

/** POST /v1/auth/login */
export function loginWithRequest(body: LoginRequest): Promise<LoginResponse> {
  return executeApiCall(
    async () => (await api.POST('/v1/auth/login', { body })) as ApiCallResult<LoginResponse>,
  );
}

export function loginWithPassword(username: string, password: string): Promise<LoginResponse> {
  return loginWithRequest({ provider: 'password', username, password });
}

export function loginWithMock(code: string, appId?: string): Promise<LoginResponse> {
  const body: LoginRequest = { provider: 'mock', code };
  if (appId && appId.trim()) {
    body.app_id = appId.trim();
  }
  return loginWithRequest(body);
}

export function loginWithWechat(appId: string, code: string): Promise<LoginResponse> {
  return loginWithRequest({
    provider: 'wechat_miniapp',
    app_id: appId.trim(),
    code: code.trim(),
  });
}

/** GET /v1/auth/me */
export function fetchAuthMe(): Promise<AuthMe> {
  return executeApiCall(async () => (await api.GET('/v1/auth/me')) as ApiCallResult<AuthMe>);
}

/** POST /v1/auth/logout（幂等，仅吊销当前会话） */
export function logoutSession(): Promise<void> {
  return executeApiCall(
    async () => (await api.POST('/v1/auth/logout')) as ApiCallResult<void>,
  );
}

/** GET /v1/auth/identities（裸数组，created_at ASC, id ASC） */
export function listIdentities(): Promise<UserIdentity[]> {
  return executeApiCall(
    async () => (await api.GET('/v1/auth/identities')) as ApiCallResult<UserIdentity[]>,
  );
}

/** POST /v1/auth/bind（需显式 confirm_merge: true） */
export function bindIdentity(body: BindIdentityRequest): Promise<UserIdentity> {
  return executeApiCall(
    async () => (await api.POST('/v1/auth/bind', { body })) as ApiCallResult<UserIdentity>,
  );
}

/** DELETE /v1/auth/identities/{id} */
export function unbindIdentity(id: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/auth/identities/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<void>,
  );
}

/** GET /v1/channels（公开；当前后端可能返回 501 NOT_IMPLEMENTED，调用方需优雅降级） */
export function fetchChannels(): Promise<ChannelCapability[]> {
  return executeApiCall(
    async () => (await api.GET('/v1/channels')) as ApiCallResult<ChannelCapability[]>,
  );
}
