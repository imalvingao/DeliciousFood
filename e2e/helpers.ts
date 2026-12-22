/**
 * 共享 E2E 辅助：API 可用性探测、统一密码登录、Taro H5 定位与令牌注入。
 *
 * 说明：T23 验收脚本面向真实 Go API + MySQL + 已构建的 admin-web / miniapp H5；
 * 所有测试数据使用 TEST_ 前缀（独立测试种子与夹具），不依赖生产数据。
 */
import { expect, type APIRequestContext, type Locator, type Page } from '@playwright/test';

export const API_BASE = process.env.E2E_API_BASE ?? 'http://127.0.0.1:8080';

export interface LoginPayload {
  access_token?: string;
  expires_at?: string;
  roles?: string[];
  merchant_context?: { merchant_id?: string; merchant_name?: string; role?: string } | null;
}

export interface ChannelCapability {
  code: string;
  name: string;
  status: string;
  enabled: boolean;
  is_external?: boolean;
  note?: string;
  capability_details?: Record<string, { status?: string; notes?: string }>;
}

/** 返回 {reachable, status}（/healthz 探活）。 */
export async function probeApi(request: APIRequestContext): Promise<{ reachable: boolean; status: number }> {
  try {
    const res = await request.get(`${API_BASE}/healthz`);
    return { reachable: true, status: res.status() };
  } catch {
    return { reachable: false, status: 0 };
  }
}

/** 校验并返回 API 登录响应；统一使用 access_token 字段（旧 token/session.token 仅作兼容兜底）。 */
export async function apiLogin(
  request: APIRequestContext,
  username: string,
  password: string,
): Promise<LoginPayload & { token: string }> {
  const res = await request.post(`${API_BASE}/v1/auth/login`, {
    data: { provider: 'password', username, password },
  });
  const text = await res.text();
  expect(res.status(), `password login ${username} (body=${text})`).toBe(200);
  const body = JSON.parse(text) as LoginPayload & { token?: string; session?: { token?: string } };
  const token = body.access_token ?? body.token ?? body.session?.token;
  expect(token, 'login response must carry access_token').toBeTruthy();
  return { ...body, token: token as string };
}

/** 以 TEST_ 账号密码登录，返回会话令牌（失败抛错）。 */
export async function loginWithPassword(
  request: APIRequestContext,
  username: string,
  password: string,
): Promise<string> {
  return (await apiLogin(request, username, password)).token;
}

export function authHeaders(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

/** 从页面读取统一错误提示文本（code + message）。 */
export async function expectErrorNotice(page: Page, code: string): Promise<void> {
  await expect(page.getByText(code, { exact: false }).first()).toBeVisible();
}

/**
 * Taro H5 路由切换后旧页面仍保留在 DOM（display:none），按可见元素定位并取最新页面。
 */
export function tidAll(page: Page, testId: string): Locator {
  return page.getByTestId(testId).filter({ visible: true });
}

export function tid(page: Page, testId: string): Locator {
  return tidAll(page, testId).last();
}

/**
 * 向 admin-web 注入平台/商户令牌，跳过重复登录（登录限流 10 次/分钟/IP）。
 * admin-web 的令牌键为 localStorage['df_admin_token']（原始字符串）。
 */
export async function injectAdminToken(page: Page, token: string): Promise<void> {
  await page.addInitScript((value) => {
    try {
      window.localStorage.setItem('df_admin_token', value);
    } catch {
      // 忽略存储不可用
    }
  }, token);
}

/**
 * 向小程序 H5 注入 Taro 登录态（Taro.setStorageSync 将值包装为 {"data": ...}）。
 */
export async function injectMiniappToken(page: Page, token: string): Promise<void> {
  await page.addInitScript((value) => {
    try {
      window.localStorage.setItem('df_auth_token', JSON.stringify({ data: value }));
    } catch {
      // 忽略存储不可用
    }
  }, token);
}

/**
 * 记录 BLOCKED 并跳过当前用例（用于依赖未交付模块的前端链路）。
 * 调用前请在 test.info().annotations 中标注依赖任务。
 */
export function blocked(reason: string): never {
  // 显式抛出带 BLOCKED 前缀的错误信息，避免被误读为通过；由 CI/报告人工确认跳过原因。
  throw new Error(`BLOCKED: ${reason}`);
}
