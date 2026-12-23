/**
 * 登录/绑定/回跳等纯前端流程规则（T08）。
 *
 * 纯函数，不依赖 Taro 运行时；字段名与 T06 契约（details.fields[].field）保持一致，
 * 便于本地校验结果与服务端字段错误合并展示。
 */

import type { components } from 'api-client';
import {
  findRoute,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_REDEEM_CONFIRM_ROUTE_PATH,
  sectionOf,
  type MiniappSection,
} from './routes.ts';

type Schemas = components['schemas'];

export type LoginRequestPayload = Schemas['LoginRequest'];
export type BindIdentityPayload = Schemas['BindIdentityRequest'];
export type BindProvider = Schemas['BindIdentityRequest']['provider'];

export type FieldErrors = Record<string, string>;

export function hasFieldErrors(errors: FieldErrors): boolean {
  return Object.keys(errors).length > 0;
}

/** 合并本地校验与服务端字段错误（本地优先）。 */
export function mergeFieldErrors(server: FieldErrors, local: FieldErrors): FieldErrors {
  return { ...server, ...local };
}

// ---- 登录方式与表单校验 ----

export type LoginMode = 'password' | 'mock' | 'wechat';

export const LOGIN_MODES: readonly LoginMode[] = ['password', 'mock', 'wechat'];

/** 登录方式切换标签（避免与提交按钮的可访问名称「登录」重叠）。 */
export const LOGIN_MODE_LABELS: Record<LoginMode, string> = {
  password: '账号密码',
  mock: 'Mock 授权',
  wechat: '微信授权',
};

export interface PasswordLoginValues {
  username: string;
  password: string;
}

export interface MockLoginValues {
  code: string;
  appId?: string;
}

export interface WechatLoginValues {
  appId: string;
  code: string;
}

export function validatePasswordLogin(values: PasswordLoginValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.username.trim()) {
    errors.username = '请输入账号';
  }
  if (!values.password) {
    errors.password = '请输入密码';
  }
  return errors;
}

export function validateMockLogin(values: MockLoginValues): FieldErrors {
  const errors: FieldErrors = {};
  if (!values.code.trim()) {
    errors.code = '请输入 Mock 授权码';
  }
  if ((values.appId ?? '').trim().length > 64) {
    errors.app_id = 'AppID 不能超过 64 个字符';
  }
  return errors;
}

export function validateWechatLogin(values: WechatLoginValues): FieldErrors {
  const errors: FieldErrors = {};
  const appId = values.appId.trim();
  if (!appId) {
    errors.app_id = '请输入 AppID';
  } else if (appId.length > 64) {
    errors.app_id = 'AppID 不能超过 64 个字符';
  }
  if (!values.code.trim()) {
    errors.code = '请输入授权码';
  }
  return errors;
}

export interface LoginFormValues {
  username: string;
  password: string;
  appId: string;
  code: string;
}

export function validateLoginForm(mode: LoginMode, values: LoginFormValues): FieldErrors {
  if (mode === 'password') {
    return validatePasswordLogin({ username: values.username, password: values.password });
  }
  if (mode === 'mock') {
    return validateMockLogin({ code: values.code, appId: values.appId });
  }
  return validateWechatLogin({ appId: values.appId, code: values.code });
}

/** 构造 POST /v1/auth/login 请求体（仅输出契约允许的字段）。 */
export function buildLoginRequest(mode: LoginMode, values: LoginFormValues): LoginRequestPayload {
  if (mode === 'password') {
    return {
      provider: 'password',
      username: values.username.trim(),
      password: values.password,
    };
  }
  if (mode === 'mock') {
    const payload: LoginRequestPayload = { provider: 'mock', code: values.code.trim() };
    const appId = values.appId.trim();
    if (appId) {
      payload.app_id = appId;
    }
    return payload;
  }
  return {
    provider: 'wechat_miniapp',
    app_id: values.appId.trim(),
    code: values.code.trim(),
  };
}

// ---- 显式绑定（confirm_merge 必须由用户显式确认） ----

export const BIND_PROVIDERS: readonly BindProvider[] = ['phone', 'wechat_miniapp', 'wechat_oa'];

export const BIND_PROVIDER_LABELS: Record<BindProvider, string> = {
  phone: '手机号',
  wechat_miniapp: '微信小程序',
  wechat_oa: '微信公众号',
};

export interface BindFormValues {
  provider: BindProvider;
  phone: string;
  appId: string;
  code: string;
  confirmMerge: boolean;
}

export const BIND_CONFIRM_TEXT =
  '我已知晓：绑定会把该登录方式关联到当前账号；若该身份已绑定其他账号，不会自动合并，需由本人显式操作。';

export function validateBindForm(values: BindFormValues): FieldErrors {
  const errors: FieldErrors = {};
  if (values.confirmMerge !== true) {
    errors.confirm_merge = '绑定身份需用户显式确认';
  }
  if (values.provider === 'phone') {
    if (!values.phone.trim()) {
      errors.phone = '手机号不能为空';
    }
  } else {
    const appId = values.appId.trim();
    if (!appId) {
      errors.app_id = '绑定参数不完整：缺少 AppID';
    } else if (appId.length > 64) {
      errors.app_id = 'AppID 不能超过 64 个字符';
    }
    if (!values.code.trim()) {
      errors.code = '绑定参数不完整：缺少授权码';
    }
  }
  return errors;
}

/** 构造 POST /v1/auth/bind 请求体；confirm_merge 严格取自显式勾选状态。 */
export function buildBindRequest(values: BindFormValues): BindIdentityPayload {
  const confirmMerge = values.confirmMerge === true;
  if (values.provider === 'phone') {
    return { provider: 'phone', phone: values.phone.trim(), confirm_merge: confirmMerge };
  }
  return {
    provider: values.provider,
    app_id: values.appId.trim(),
    code: values.code.trim(),
    confirm_merge: confirmMerge,
  };
}

// ---- 身份列表展示与解绑限制 ----

export const IDENTITY_PROVIDER_LABELS: Record<string, string> = {
  password: '账号密码',
  phone: '手机号',
  wechat_miniapp: '微信小程序',
  wechat_oa: '微信公众号',
  mock: 'Mock 授权',
};

export function identityProviderLabel(provider: string): string {
  return IDENTITY_PROVIDER_LABELS[provider] ?? provider;
}

/** 身份标识脱敏展示（手机号保留前 3 后 4；其他外部标识仅保留首尾）。 */
export function maskIdentityUid(provider: string, uid: string): string {
  const value = (uid ?? '').trim();
  if (!value) {
    return '—';
  }
  if (provider === 'phone') {
    if (value.length >= 7) {
      return `${value.slice(0, 3)}****${value.slice(-4)}`;
    }
    return '****';
  }
  if (value.length <= 10) {
    return value;
  }
  return `${value.slice(0, 8)}…${value.slice(-4)}`;
}

/** 绑定/解绑提示文案（与 T06 409 文案一致）。 */
export const LAST_IDENTITY_NOTICE = '至少需要保留一种登录方式';

/** 是否允许解绑：至少保留一种登录方式。 */
export function canUnbindIdentity(identityCount: number): boolean {
  return identityCount > 1;
}

// ---- redirect 回跳白名单与登录后落点 ----

const SAFE_PAGE_PATTERN = /^pages\/(customer|merchant)\/[a-z-]+\/index$/;

/**
 * 回跳白名单：仅允许已登记的小程序页面路径（去掉前导 /、query、hash）。
 * 拒绝外链、协议相对 URL、路径穿越与未登记路径。
 */
export function sanitizeRedirectPath(raw?: string | null): string | undefined {
  let value = (raw ?? '').trim();
  if (!value) {
    return undefined;
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(value) || value.startsWith('//')) {
    return undefined;
  }
  if (/%2f/i.test(value) || /%3f/i.test(value) || /%23/i.test(value)) {
    try {
      value = decodeURIComponent(value);
    } catch {
      return undefined;
    }
  }
  value = value.split('#')[0].split('?')[0].replace(/^\/+/, '');
  if (!SAFE_PAGE_PATTERN.test(value)) {
    return undefined;
  }
  if (!findRoute(value)) {
    return undefined;
  }
  return value;
}

/** 核销凭证允许字符（base64url + '.' 签名，或订单号）；限制长度防止超长回跳参数。 */
const SAFE_REDEEM_CODE_PATTERN = /^[A-Za-z0-9._~-]{1,2048}$/;

function readQueryParam(query: string, key: string): string | undefined {
  for (const part of query.split('&')) {
    if (!part) continue;
    const eq = part.indexOf('=');
    const name = eq >= 0 ? part.slice(0, eq) : part;
    if (name !== key) continue;
    const rawValue = eq >= 0 ? part.slice(eq + 1) : '';
    try {
      return decodeURIComponent(rawValue.replace(/\+/g, ' '));
    } catch {
      return undefined;
    }
  }
  return undefined;
}

/**
 * 回跳目标白名单（保留核销确认页的 code 参数，其余页面照旧剥离 query/hash）：
 * - 微信扫码落地页 pages/merchant/redeem-confirm/index 需要跨登录保留 ?code=核销凭证；
 * - 仅保留经过字符校验的 code 参数，拒绝其他参数和外链；
 * - 其他页面继续使用 sanitizeRedirectPath，保持原有行为不变。
 */
export function sanitizeRedirectTarget(raw?: string | null): string | undefined {
  let value = (raw ?? '').trim();
  if (!value) {
    return undefined;
  }
  if (/^[a-z][a-z0-9+.-]*:/i.test(value) || value.startsWith('//')) {
    return undefined;
  }
  if (/%2f|%3f|%23|%3d/i.test(value)) {
    try {
      value = decodeURIComponent(value);
    } catch {
      return undefined;
    }
  }
  value = value.split('#')[0];
  const queryIndex = value.indexOf('?');
  const pathPart = queryIndex >= 0 ? value.slice(0, queryIndex) : value;
  const queryPart = queryIndex >= 0 ? value.slice(queryIndex + 1) : '';
  const safePath = sanitizeRedirectPath(pathPart);
  if (!safePath) {
    return undefined;
  }
  if (safePath !== MERCHANT_REDEEM_CONFIRM_ROUTE_PATH) {
    return safePath;
  }
  const code = readQueryParam(queryPart, 'code')?.trim();
  if (code && SAFE_REDEEM_CODE_PATTERN.test(code)) {
    return `${safePath}?code=${encodeURIComponent(code)}`;
  }
  return safePath;
}

/** 回跳目标是否为核销确认页（用于登录页展示扫码上下文提示）。 */
export function isRedeemConfirmRedirect(raw?: string | null): boolean {
  const target = sanitizeRedirectTarget(raw);
  return target === MERCHANT_REDEEM_CONFIRM_ROUTE_PATH || Boolean(target?.startsWith(`${MERCHANT_REDEEM_CONFIRM_ROUTE_PATH}?`));
}

export interface PostLoginDestinationInput {
  /** 发起登录的入口端：顾客端首页登录面板 / 商户登录页 */
  section: MiniappSection;
  /** 受保护页面回跳参数（route.params.redirect） */
  redirect?: string | null;
  /** 登录结果是否具备商户工作台权限 */
  hasMerchantAccess: boolean;
}

/**
 * 登录成功后的落点：
 * - 顾客端登录：有合法 redirect 则回跳，否则留在首页（返回 undefined，由页面切换到已登录视图）；
 * - 商户端登录：有合法商户页面 redirect 且具备商户权限则回跳；否则具备商户权限时进入工作台；
 *   无商户权限返回 undefined（停留在登录页并展示「申请入驻」提示）。
 */
export function resolvePostLoginDestination(input: PostLoginDestinationInput): string | undefined {
  const redirect = sanitizeRedirectTarget(input.redirect);
  if (input.section === 'merchant') {
    if (redirect) {
      const redirectPath = redirect.split('?')[0] ?? redirect;
      if (sectionOf(redirectPath) === 'merchant') {
        return input.hasMerchantAccess ? `/${redirect}` : undefined;
      }
      return `/${redirect}`;
    }
    return input.hasMerchantAccess ? `/${MERCHANT_DASHBOARD_ROUTE_PATH}` : undefined;
  }
  return redirect ? `/${redirect}` : undefined;
}

// ---- 渠道能力（GET /v1/channels，当前后端 501 时优雅降级） ----

export interface ChannelCapabilityLike {
  code: string;
  name?: string;
  enabled?: boolean;
  status?: string;
  note?: string;
  capabilities?: {
    login?: boolean;
    bind?: boolean;
  };
}

export const CHANNELS_UNAVAILABLE_NOTICE = '渠道能力列表暂不可用，仍可尝试授权登录。';
export const CHANNEL_DISABLED_NOTICE = '该渠道当前已停用，暂不可用于登录。';

/** 按登录方式匹配渠道能力（wechat → wechat_miniapp/wechat_oa/wechat 等）。 */
export function findLoginChannel(
  channels: readonly ChannelCapabilityLike[] | null | undefined,
  mode: LoginMode,
): ChannelCapabilityLike | undefined {
  if (!channels || channels.length === 0) {
    return undefined;
  }
  const candidates =
    mode === 'wechat'
      ? ['wechat_miniapp', 'wechat_mini', 'wechat_oa', 'wechat']
      : mode === 'mock'
        ? ['mock']
        : [];
  if (candidates.length === 0) {
    return undefined;
  }
  return channels.find((channel) => candidates.includes(channel.code));
}

/** 渠道是否被显式停用（未找到能力项时不阻断尝试）。 */
export function isChannelLoginDisabled(channel: ChannelCapabilityLike | undefined): boolean {
  if (!channel) {
    return false;
  }
  if (channel.enabled === false) {
    return true;
  }
  if (channel.status === 'disabled' || channel.status === 'inactive') {
    return true;
  }
  if (channel.capabilities && channel.capabilities.login === false) {
    return true;
  }
  return false;
}
