import { readFileSync } from 'node:fs';
import path from 'node:path';
import type { Page } from '@playwright/test';

/**
 * I74-186 D4：复用 globalSetup 预登录生成的测试会话令牌，避免每个用例重复调用
 * /v1/auth/login 触发生产级 IP 限流（10 次/分钟）。令牌只保存在本地临时文件，不输出到日志。
 */
export interface E2eAuthTokens {
  merchant_owner: string;
  customer: string;
  other_merchant_owner: string;
}

export function loadE2eAuthTokens(): E2eAuthTokens {
  const candidates = [
    path.resolve(process.cwd(), 'apps/miniapp/e2e/.e2e-auth.json'),
    path.resolve(process.cwd(), '.e2e-auth.json'),
  ];
  for (const file of candidates) {
    try {
      const parsed = JSON.parse(readFileSync(file, 'utf8')) as Partial<E2eAuthTokens>;
      if (parsed.merchant_owner && parsed.customer && parsed.other_merchant_owner) {
        return {
          merchant_owner: parsed.merchant_owner,
          customer: parsed.customer,
          other_merchant_owner: parsed.other_merchant_owner,
        };
      }
    } catch {
      // 尝试下一个候选路径
    }
  }
  throw new Error(
    '未找到 E2E 登录态缓存：请通过 Playwright globalSetup 运行（自动写入 apps/miniapp/e2e/.e2e-auth.json）',
  );
}

/**
 * 将令牌按 Taro H5 Storage 格式写入 localStorage（键 df_auth_token，值 {"data":"<token>"}）。
 * 需在首次 page.goto 前调用，使页面启动时恢复登录态。
 */
export async function applyAuthSession(page: Page, token: string): Promise<void> {
  await page.addInitScript(
    ({ key, value }) => {
      window.localStorage.setItem(key, JSON.stringify({ data: value }));
    },
    { key: 'df_auth_token', value: token },
  );
}
