/**
 * 共享 E2E 辅助：API 可用性探测 + TEST_ 数据登录 + 统一错误提示读取。
 * 说明：后端业务端点当前仅 T04/T05 已交付（其余 501 NOT_IMPLEMENTED），
 * 因此 Playwright 用例在探测不满足时显式 test.skip 并在报告中记录 BLOCKED，不产生虚假通过。
 */
import { expect, type APIRequestContext, type Page } from '@playwright/test';

export const API_BASE = process.env.E2E_API_BASE ?? 'http://127.0.0.1:8080';

/** 返回 {reachable, status}（/healthz 探活）。 */
export async function probeApi(request: APIRequestContext): Promise<{ reachable: boolean; status: number }> {
  try {
    const res = await request.get(`${API_BASE}/healthz`);
    return { reachable: true, status: res.status() };
  } catch {
    return { reachable: false, status: 0 };
  }
}

/** 以 TEST_ 账号密码登录，返回会话令牌（失败抛错）。 */
export async function loginWithPassword(
  request: APIRequestContext,
  username: string,
  password: string,
): Promise<string> {
  const res = await request.post(`${API_BASE}/v1/auth/login`, {
    data: { provider: 'password', username, password },
  });
  expect(res.status(), `password login ${username}`).toBe(200);
  const body = (await res.json()) as { token?: string; session?: { token?: string } };
  const token = body.token ?? body.session?.token;
  expect(token, 'login response must carry token').toBeTruthy();
  return token as string;
}

/** 从页面读取统一错误提示文本（code + message）。 */
export async function expectErrorNotice(page: Page, code: string): Promise<void> {
  await expect(page.getByText(code, { exact: false }).first()).toBeVisible();
}

/**
 * 记录 BLOCKED 并跳过当前用例（用于依赖未交付模块的前端链路）。
 * 调用前请在 test.info().annotations 中标注依赖任务。
 */
export function blocked(reason: string): never {
  // 显式抛出带 BLOCKED 前缀的错误信息，避免被误读为通过；由 CI/报告人工确认跳过原因。
  throw new Error(`BLOCKED: ${reason}`);
}
