import { vi } from 'vitest';
import { ApiError } from 'api-client';

/**
 * 组件测试用内存业务后端（mock 业务服务层）。
 * 行为对齐 T06 /v1/auth/* 契约与 T08 页面预期；真实 HTTP 契约由 tests/integration 覆盖。
 */

export interface MockUser {
  id: string;
  nickname: string;
  phone_masked?: string;
  status: 'active' | 'frozen';
}

export interface MockMerchantContext {
  merchant_id: string;
  merchant_name?: string;
  role: 'merchant_owner' | 'merchant_staff';
  permissions?: string[];
}

export interface MockIdentity {
  id: string;
  user_id: string;
  provider: string;
  provider_uid: string;
  app_id?: string;
  bound_at?: string;
  created_at?: string;
}

export interface MockAccount {
  user: MockUser;
  roles: string[];
  merchant_context?: MockMerchantContext | null;
  permissions?: string[];
  identities: MockIdentity[];
}

export interface PasswordCredential {
  username: string;
  password: string;
  account: MockAccount;
}

export interface SeedIdentityInput {
  id?: string;
  provider: string;
  provider_uid: string;
  app_id?: string;
  bound_at?: string;
}

export interface SeedAccountInput {
  id?: string;
  nickname?: string;
  phone_masked?: string;
  roles?: string[];
  merchant_context?: MockMerchantContext | null;
  permissions?: string[];
  identities?: SeedIdentityInput[];
}

export interface CallRecord {
  name: string;
  payload?: unknown;
}

export const state = {
  token: undefined as string | undefined,
  sessions: new Map<string, string>(),
  accounts: [] as MockAccount[],
  credentials: [] as PasswordCredential[],
  nextId: 1,
  channels: null as Array<Record<string, unknown>> | null,
  channelsError: null as ApiError | null,
  meError: null as ApiError | null,
  identitiesError: null as ApiError | null,
  bills: null as unknown,
  calls: [] as CallRecord[],
};

function nextId(prefix: string): string {
  return `${prefix}-${state.nextId++}`;
}

export function seedAccount(input: SeedAccountInput = {}): MockAccount {
  const user: MockUser = {
    id: input.id ?? nextId('user'),
    nickname: input.nickname ?? '测试用户',
    phone_masked: input.phone_masked,
    status: 'active',
  };
  const account: MockAccount = {
    user,
    roles: input.roles ?? ['customer'],
    merchant_context: input.merchant_context ?? null,
    permissions: input.permissions,
    identities: (input.identities ?? []).map((identity) => ({
      id: identity.id ?? nextId('identity'),
      user_id: user.id,
      provider: identity.provider,
      provider_uid: identity.provider_uid,
      app_id: identity.app_id,
      bound_at: identity.bound_at ?? '2026-12-21T00:00:00Z',
      created_at: identity.bound_at ?? '2026-12-21T00:00:00Z',
    })),
  };
  state.accounts.push(account);
  return account;
}

export function seedPasswordAccount(
  username: string,
  password: string,
  input: SeedAccountInput = {},
): MockAccount {
  const account = seedAccount({
    ...input,
    identities: [{ provider: 'password', provider_uid: username }, ...(input.identities ?? [])],
  });
  state.credentials.push({ username, password, account });
  return account;
}

export function seedSession(account: MockAccount): string {
  const token = nextId(`token-${account.user.id}`);
  state.sessions.set(token, account.user.id);
  state.token = token;
  return token;
}

function requireSession(): MockAccount {
  const token = state.token;
  const accountId = token ? state.sessions.get(token) : undefined;
  const account = state.accounts.find((item) => item.user.id === accountId);
  if (!account) {
    throw new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' });
  }
  return account;
}

function createSession(account: MockAccount): string {
  const token = nextId(`token-${account.user.id}`);
  state.sessions.set(token, account.user.id);
  return token;
}

function buildLoginResponse(account: MockAccount, token: string) {
  return {
    access_token: token,
    expires_at: '2099-01-01T00:00:00Z',
    user: { ...account.user },
    roles: [...account.roles],
    merchant_context: account.merchant_context ?? null,
  };
}

function buildMeResponse(account: MockAccount) {
  return {
    user: { ...account.user },
    roles: [...account.roles],
    merchant_context: account.merchant_context ?? null,
    permissions: account.permissions,
  };
}

// -------------------- 默认服务实现 --------------------

async function defaultLoginWithRequest(body: Record<string, unknown>) {
  state.calls.push({ name: 'login', payload: body });
  const provider = body?.provider;
  if (provider === 'password') {
    const username = typeof body.username === 'string' ? body.username : '';
    const password = typeof body.password === 'string' ? body.password : '';
    if (!username || !password) {
      throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '账号和密码不能为空' });
    }
    const credential = state.credentials.find((item) => item.username === username);
    if (!credential || credential.password !== password) {
      throw new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '账号或密码错误' });
    }
    return buildLoginResponse(credential.account, createSession(credential.account));
  }
  if (provider === 'mock') {
    const code = typeof body.code === 'string' ? body.code.trim() : '';
    if (!code) {
      throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '授权码不能为空' });
    }
    const providerUid = `mock_${code}`;
    let account = state.accounts.find((item) =>
      item.identities.some((identity) => identity.provider === 'mock' && identity.provider_uid === providerUid),
    );
    if (!account) {
      account = seedAccount({
        nickname: 'Mock 用户',
        roles: ['customer'],
        identities: [{ provider: 'mock', provider_uid: providerUid }],
      });
    }
    return buildLoginResponse(account, createSession(account));
  }
  if (provider === 'wechat_miniapp') {
    const appId = typeof body.app_id === 'string' ? body.app_id.trim() : '';
    const code = typeof body.code === 'string' ? body.code.trim() : '';
    if (!appId || !code) {
      throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '微信登录参数不完整' });
    }
    throw new ApiError({ code: 'CHANNEL_UNAUTHORIZED', status: 503, message: '渠道暂未授权或配置缺失' });
  }
  throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '不支持的登录方式' });
}

async function defaultFetchAuthMe() {
  state.calls.push({ name: 'me' });
  if (state.meError) {
    throw state.meError;
  }
  return buildMeResponse(requireSession());
}

async function defaultLogoutSession(): Promise<void> {
  state.calls.push({ name: 'logout' });
  if (state.token) {
    state.sessions.delete(state.token);
  }
}

async function defaultListIdentities() {
  state.calls.push({ name: 'identities' });
  if (state.identitiesError) {
    throw state.identitiesError;
  }
  const account = requireSession();
  return account.identities.map((identity) => ({ ...identity }));
}

const BIND_CONFIRM_ERROR = '绑定身份需用户显式确认';

async function defaultBindIdentity(body: Record<string, unknown>) {
  state.calls.push({ name: 'bind', payload: body });
  const account = requireSession();
  const provider = typeof body.provider === 'string' ? body.provider : '';
  if (body.confirm_merge !== true) {
    throw new ApiError({
      code: 'VALIDATION_FAILED',
      status: 400,
      message: BIND_CONFIRM_ERROR,
      details: { fields: { confirm_merge: '必须为 true' } },
    });
  }
  if (provider === 'phone') {
    const phone = typeof body.phone === 'string' ? body.phone.trim() : '';
    if (!phone) {
      throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '手机号不能为空' });
    }
    return addIdentity(account, { provider: 'phone', provider_uid: phone });
  }
  if (provider === 'wechat_miniapp' || provider === 'wechat_oa') {
    const appId = typeof body.app_id === 'string' ? body.app_id.trim() : '';
    const code = typeof body.code === 'string' ? body.code.trim() : '';
    if (!appId || !code) {
      throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '绑定参数不完整' });
    }
    return addIdentity(account, {
      provider,
      provider_uid: `${provider}:${appId}:${code}`,
      app_id: appId,
    });
  }
  throw new ApiError({ code: 'VALIDATION_FAILED', status: 400, message: '不支持的身份提供方' });
}

function addIdentity(
  account: MockAccount,
  input: { provider: string; provider_uid: string; app_id?: string },
): MockIdentity {
  const existing = state.accounts
    .flatMap((item) => item.identities)
    .find((identity) => identity.provider === input.provider && identity.provider_uid === input.provider_uid);
  if (existing) {
    if (existing.user_id === account.user.id) {
      throw new ApiError({ code: 'CONFLICT', status: 409, message: '该登录方式已绑定到当前账号' });
    }
    throw new ApiError({
      code: 'CONFLICT',
      status: 409,
      message: '该身份已绑定到其他账号，不会自动合并；请由用户显式操作',
    });
  }
  const identity: MockIdentity = {
    id: nextId('identity'),
    user_id: account.user.id,
    provider: input.provider,
    provider_uid: input.provider_uid,
    app_id: input.app_id,
    bound_at: '2026-12-21T00:00:00Z',
    created_at: '2026-12-21T00:00:00Z',
  };
  account.identities.push(identity);
  return { ...identity };
}

async function defaultUnbindIdentity(id: string): Promise<void> {
  state.calls.push({ name: 'unbind', payload: id });
  const account = requireSession();
  const index = account.identities.findIndex((identity) => identity.id === id);
  if (index < 0) {
    throw new ApiError({ code: 'NOT_FOUND', status: 404, message: '内容不存在或已下架' });
  }
  if (account.identities.length <= 1) {
    throw new ApiError({ code: 'CONFLICT', status: 409, message: '至少需要保留一种登录方式' });
  }
  account.identities.splice(index, 1);
}

async function defaultFetchChannels() {
  state.calls.push({ name: 'channels' });
  if (state.channelsError) {
    throw state.channelsError;
  }
  if (state.channels === null) {
    throw new ApiError({ code: 'NOT_IMPLEMENTED', status: 501, message: '功能开发中，敬请期待' });
  }
  return state.channels.map((item) => ({ ...item }));
}

async function defaultFetchMerchantBills(query?: Record<string, unknown>) {
  state.calls.push({ name: 'bills', payload: query });
  if (state.bills === null) {
    throw new ApiError({ code: 'NOT_IMPLEMENTED', status: 501, message: '功能开发中，敬请期待' });
  }
  return state.bills;
}

// -------------------- 可断言的服务替身 --------------------

export const loginWithRequest = vi.fn(defaultLoginWithRequest);
export const loginWithPassword = vi.fn(async (username: string, password: string) => {
  state.calls.push({ name: 'login', payload: { provider: 'password', username, password } });
  return defaultLoginWithRequest({ provider: 'password', username, password });
});
export const loginWithMock = vi.fn(async (code: string, appId?: string) => {
  state.calls.push({ name: 'login', payload: { provider: 'mock', code, app_id: appId } });
  return defaultLoginWithRequest({ provider: 'mock', code, app_id: appId });
});
export const loginWithWechat = vi.fn(async (appId: string, code: string) => {
  state.calls.push({ name: 'login', payload: { provider: 'wechat_miniapp', app_id: appId, code } });
  return defaultLoginWithRequest({ provider: 'wechat_miniapp', app_id: appId, code });
});
export const fetchAuthMe = vi.fn(defaultFetchAuthMe);
export const logoutSession = vi.fn(defaultLogoutSession);
export const listIdentities = vi.fn(defaultListIdentities);
export const bindIdentity = vi.fn(defaultBindIdentity);
export const unbindIdentity = vi.fn(defaultUnbindIdentity);
export const fetchChannels = vi.fn(defaultFetchChannels);
export const fetchMerchantBills = vi.fn(defaultFetchMerchantBills);

export function resetBackend(): void {
  state.token = undefined;
  state.sessions = new Map();
  state.accounts = [];
  state.credentials = [];
  state.nextId = 1;
  state.channels = null;
  state.channelsError = null;
  state.meError = null;
  state.identitiesError = null;
  state.bills = null;
  state.calls = [];

  vi.clearAllMocks();
  loginWithRequest.mockImplementation(defaultLoginWithRequest);
  loginWithPassword.mockImplementation(async (username: string, password: string) => {
    state.calls.push({ name: 'login', payload: { provider: 'password', username, password } });
    return defaultLoginWithRequest({ provider: 'password', username, password });
  });
  loginWithMock.mockImplementation(async (code: string, appId?: string) => {
    state.calls.push({ name: 'login', payload: { provider: 'mock', code, app_id: appId } });
    return defaultLoginWithRequest({ provider: 'mock', code, app_id: appId });
  });
  loginWithWechat.mockImplementation(async (appId: string, code: string) => {
    state.calls.push({ name: 'login', payload: { provider: 'wechat_miniapp', app_id: appId, code } });
    return defaultLoginWithRequest({ provider: 'wechat_miniapp', app_id: appId, code });
  });
  fetchAuthMe.mockImplementation(defaultFetchAuthMe);
  logoutSession.mockImplementation(defaultLogoutSession);
  listIdentities.mockImplementation(defaultListIdentities);
  bindIdentity.mockImplementation(defaultBindIdentity);
  unbindIdentity.mockImplementation(defaultUnbindIdentity);
  fetchChannels.mockImplementation(defaultFetchChannels);
  fetchMerchantBills.mockImplementation(defaultFetchMerchantBills);
}
