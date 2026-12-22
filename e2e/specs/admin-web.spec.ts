import { test, expect, type APIRequestContext } from '@playwright/test';
import {
  API_BASE,
  apiLogin,
  authHeaders,
  injectAdminToken,
  loginWithPassword,
  probeApi,
  type ChannelCapability,
} from '../helpers';

/**
 * AC-04 / AC-06 / AC-08 / AC-11 运营后台（admin-web）Playwright 验收脚本。
 *
 * 覆盖：
 *  1. 登录页与运营总览展示产品占位名“夜宵共创”、6.60 元/有效营业日（660 分）口径、健康/就绪探针。
 *  2. 渠道能力矩阵（只读）与 GET /v1/channels 一致：每行展示启用状态与六类能力状态，
 *     unsupported/unauthorized 明确标注为“不支持/未授权”；channel.external=false 时提示外部渠道未开放。
 *  3. 功能开关：UI 切换（原因必填）→ 版本历史可见 → UI 紧急关闭 → API killed=true；测试结束恢复初始状态。
 *  4. 权限路由：无平台管理员权限的账号不显示管理菜单，直访受限路由显示 403 FORBIDDEN，后端返回 403。
 */
const ADMIN_USERNAME = process.env.E2E_PLATFORM_ADMIN_USERNAME ?? 'TEST_platform_admin';
const ADMIN_PASSWORD = process.env.E2E_PLATFORM_ADMIN_PASSWORD ?? 'TEST_Platform#Passw0rd';
const MERCHANT_USERNAME = process.env.E2E_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.E2E_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';

let adminToken = '';

async function ensureAdminToken(request: APIRequestContext): Promise<string> {
  if (!adminToken) {
    adminToken = await loginWithPassword(request, ADMIN_USERNAME, ADMIN_PASSWORD);
  }
  return adminToken;
}

interface FeatureFlagRow {
  id: string;
  feature_key: string;
  scope_type: string;
  enabled: boolean;
  version: number;
}

interface FlagHistoryItem {
  action: string;
  feature_key: string;
  version: number;
  old_value?: { enabled?: boolean; killed?: boolean };
  new_value?: { enabled?: boolean; killed?: boolean };
}

async function fetchFlagHistory(
  request: APIRequestContext,
  token: string,
  featureKey: string,
): Promise<FlagHistoryItem[]> {
  const res = await request.get(
    `${API_BASE}/v1/admin/feature-flags/history?scope_type=global&feature_key=${encodeURIComponent(featureKey)}&page=1&page_size=20`,
    { headers: authHeaders(token) },
  );
  const text = await res.text();
  expect(res.status(), `GET feature flag history (${text})`).toBe(200);
  const body = JSON.parse(text) as { items?: FlagHistoryItem[] };
  return body.items ?? [];
}

async function fetchGlobalFlag(request: APIRequestContext, token: string, key: string): Promise<FeatureFlagRow> {
  const res = await request.get(`${API_BASE}/v1/admin/feature-flags?scope_type=global`, {
    headers: authHeaders(token),
  });
  const text = await res.text();
  expect(res.status(), `GET feature flags (${text})`).toBe(200);
  const rows = JSON.parse(text) as FeatureFlagRow[];
  const flag = rows.find((row) => row.feature_key === key);
  expect(flag, `seed 应初始化平台开关 ${key}`).toBeTruthy();
  return flag as FeatureFlagRow;
}

test.describe('AC-04 admin-web 运营后台', () => {
  test('登录页与运营总览展示产品占位名、6.60 元口径与健康状态', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);

    await page.goto('/login');
    await expect(page.getByText('夜宵共创').first()).toBeVisible();
    await expect(page.getByText(/6\.60\s*元/).first()).toBeVisible();
    const loginText = await page.locator('body').innerText();
    expect(loginText).toContain('fee_type=saas_day_fee');
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(loginText, `后台登录页不得展示旧口径 ${stale}`).not.toContain(stale);
    }

    await page.getByPlaceholder('请输入账号').fill(ADMIN_USERNAME);
    await page.getByPlaceholder('请输入密码').fill(ADMIN_PASSWORD);
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await expect(page.getByTestId('admin-layout')).toBeVisible({ timeout: 20_000 });
    await expect(page.getByTestId('dashboard-page')).toBeVisible();

    const token = await page.evaluate(() => window.localStorage.getItem('df_admin_token'));
    expect(token, '登录后 localStorage 应写入 df_admin_token').toBeTruthy();
    adminToken = token as string;

    const dashboardText = await page.locator('body').innerText();
    expect(dashboardText).toContain('夜宵共创');
    expect(dashboardText).toContain('6.60');
    expect(dashboardText).toContain('660 分');
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(dashboardText, `运营总览不得展示旧口径 ${stale}`).not.toContain(stale);
    }
    await expect(page.getByTestId('healthz-card')).toContainText('服务正常', { timeout: 15_000 });
    await expect(page.getByTestId('readyz-card')).toContainText('依赖就绪', { timeout: 15_000 });
  });

  test('渠道能力矩阵驱动 UI：不支持/未授权能力明确标注且外部渠道关闭有提示（AC-04）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const token = await ensureAdminToken(request);

    const channelsRes = await request.get(`${API_BASE}/v1/channels`, { headers: authHeaders(token) });
    test.skip(channelsRes.status() === 501, 'BLOCKED: 渠道能力矩阵（T18）未交付，/v1/channels 返回 501');
    expect(channelsRes.status(), 'GET /v1/channels 应返回 200').toBe(200);
    const channels = (await channelsRes.json()) as ChannelCapability[];
    expect(channels.length, '渠道能力矩阵不应为空').toBeGreaterThan(0);

    await injectAdminToken(page, token);
    await page.goto('/distribution-tasks');
    await expect(page.getByTestId('distribution-tasks-page')).toBeVisible();
    await page.getByRole('tab', { name: '渠道能力矩阵' }).click();
    await expect(page.getByTestId('channel-matrix-panel')).toBeVisible();
    await expect(page.getByTestId('channel-matrix-table')).toBeVisible();

    const statusLabels: Record<string, string> = { active: '启用', inactive: '停用', disabled: '未开放' };
    const capabilityLabels: Record<string, string> = {
      login: '登录',
      share: '分享',
      payment: '支付',
      refund: '退款',
      publish: '内容发布',
      analytics: '数据分析',
    };
    const capabilityStatusLabels: Record<string, string> = {
      unsupported: '不支持',
      unauthorized: '未授权',
      sandbox: '沙盒可用',
      production: '正式可用',
    };
    const externalDisabled = channels.some(
      (ch) =>
        ch.is_external === true &&
        (ch.enabled === false || ch.status === 'disabled') &&
        (ch.note ?? '').includes('channel.external'),
    );

    for (const ch of channels) {
      const row = page.getByTestId(`channel-row-${ch.code}`);
      await expect(row, `渠道行 ${ch.code} 应可见`).toBeVisible();
      const text = (await row.innerText()).replace(/\s+/g, ' ');
      expect(text, `渠道行 ${ch.code} 应展示名称`).toContain(ch.name);
      expect(text, `渠道行 ${ch.code} 应展示 code`).toContain(ch.code);
      const statusLabel = statusLabels[ch.status] ?? ch.status;
      expect(text, `渠道行 ${ch.code} 启用状态应与 API 一致`).toContain(statusLabel);
      for (const [capKey, capLabel] of Object.entries(capabilityLabels)) {
        const capStatus = ch.capability_details?.[capKey]?.status ?? 'unsupported';
        const expectedCapLabel = capabilityStatusLabels[capStatus] ?? capStatus;
        expect(
          text,
          `渠道行 ${ch.code} 的 ${capKey} 能力状态应展示为 ${expectedCapLabel}（不可虚假展示可用）`,
        ).toMatch(new RegExp(`${capLabel}[\\s\\S]{0,80}${expectedCapLabel}`));
      }
    }

    if (externalDisabled) {
      await expect(page.getByTestId('channel-external-disabled-notice')).toBeVisible();
      await expect(page.getByTestId('channel-external-disabled-notice')).toContainText('channel.external=false');
    }
  });

  test('功能开关切换、历史与紧急关闭；FEATURE_DISABLED 门禁有效且测试后恢复（AC-08）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const token = await ensureAdminToken(request);
    const featureKey = 'city_agent.enabled';
    const initial = await fetchGlobalFlag(request, token, featureKey);
    let killedFlag: { id: string; version: number } | undefined;
    let rolledBack = false;

    await injectAdminToken(page, token);
    await page.goto('/feature-flags');
    await expect(page.getByTestId(`flag-row-${featureKey}`)).toBeVisible();
    const rowLocator = page.locator('tr', { has: page.getByTestId(`flag-row-${featureKey}`) });

    try {
      // 1) UI 切换：初始关闭 -> 开启，验证版本、历史与行为一致（city_agent 接口不再被开关拒绝）。
      await page.getByTestId(`flag-toggle-${featureKey}`).click();
      const toggleDialog = page.getByRole('dialog');
      await toggleDialog.getByPlaceholder('变更原因（必填，写入历史与审计）').fill('TEST_E2E 开关切换');
      const [putResp] = await Promise.all([
        page.waitForResponse(
          (resp) => resp.url().includes('/v1/admin/feature-flags') && resp.request().method() === 'PUT',
        ),
        toggleDialog.getByRole('button', { name: '确认', exact: true }).click(),
      ]);
      expect(putResp.status(), 'PUT /v1/admin/feature-flags 应成功').toBe(200);
      const toggled = await fetchGlobalFlag(request, token, featureKey);
      expect(toggled.enabled, '切换后开关应开启').toBe(true);
      expect(toggled.version).toBeGreaterThan(initial.version);
      await expect(rowLocator).toContainText('已开启');
      await expect(page.getByTestId('flag-version-history')).toBeVisible();

      const enabledRes = await request.get(`${API_BASE}/v1/agent/dashboard`, { headers: authHeaders(token) });
      expect(enabledRes.status(), '开启 city_agent.enabled 后 /v1/agent/dashboard 应可访问').toBe(200);

      // 2) UI 紧急关闭 -> 平台级 killed=true（优先级高于 enabled=true）；受控接口返回 403 FEATURE_DISABLED。
      await page.getByTestId(`flag-kill-${featureKey}`).click();
      const killDialog = page.getByRole('dialog');
      await killDialog.getByPlaceholder('紧急关闭原因（必填，写入历史与审计）').fill('TEST_E2E 紧急关闭');
      const [killResp] = await Promise.all([
        page.waitForResponse(
          (resp) => resp.url().includes('/v1/admin/feature-flags/kill') && resp.request().method() === 'POST',
        ),
        killDialog.getByRole('button', { name: '确认关闭', exact: true }).click(),
      ]);
      expect(killResp.status(), 'POST /v1/admin/feature-flags/kill 应成功').toBe(200);
      const killedBody = (await killResp.json()) as { id: string; version: number };
      expect(killedBody.id, 'kill 响应应返回开关 ID').toBeTruthy();
      expect(killedBody.version, 'kill 响应版本应递增').toBeGreaterThan(toggled.version);
      killedFlag = { id: killedBody.id, version: killedBody.version };
      await expect(page.getByTestId('flag-kill-result')).toContainText('已紧急关闭');
      await expect(page.getByTestId('flag-kill-result')).toContainText(featureKey);

      const disabledRes = await request.get(`${API_BASE}/v1/agent/dashboard`, { headers: authHeaders(token) });
      expect(disabledRes.status(), 'city_agent.enabled 紧急关闭后 /v1/agent/dashboard 应拒绝').toBe(403);
      const disabledBody = (await disabledRes.json()) as { error?: { code?: string } };
      expect(disabledBody.error?.code).toBe('FEATURE_DISABLED');
      const killHistory = await fetchFlagHistory(request, token, featureKey);
      expect(killHistory[0]?.action, '历史最新动作应为 kill').toBe('kill');
      expect(killHistory[0]?.new_value?.killed, 'kill 历史新值 killed 应为 true').toBe(true);

      // 3) 回滚 kill（恢复 kill 前 enabled=true/killed=false），行为恢复正常。
      const rollbackRes = await request.post(`${API_BASE}/v1/admin/feature-flags/${killedFlag.id}/rollback`, {
        headers: authHeaders(token),
        data: { version: killedFlag.version, reason: 'TEST_E2E 恢复紧急关闭' },
      });
      const rollbackText = await rollbackRes.text();
      expect(rollbackRes.status(), `rollback 应成功 (${rollbackText})`).toBe(200);
      const rolled = JSON.parse(rollbackText) as FeatureFlagRow;
      rolledBack = true;
      expect(rolled.enabled, '回滚后应恢复为 kill 前的 enabled=true').toBe(true);
      expect(rolled.version).toBeGreaterThan(killedFlag.version);
      const restoredRes = await request.get(`${API_BASE}/v1/agent/dashboard`, { headers: authHeaders(token) });
      expect(restoredRes.status(), '回滚后 /v1/agent/dashboard 应恢复可访问').toBe(200);
      const rollbackHistory = await fetchFlagHistory(request, token, featureKey);
      expect(rollbackHistory[0]?.action, '历史最新动作应为 rollback').toBe('rollback');
      expect(rollbackHistory[0]?.new_value?.killed, 'rollback 历史新值 killed 应为 false').toBe(false);
    } finally {
      // 清理：若 kill 未回滚先回滚；再把开关恢复到测试前状态（首期为关闭）。
      if (killedFlag && !rolledBack) {
        await request
          .post(`${API_BASE}/v1/admin/feature-flags/${killedFlag.id}/rollback`, {
            headers: authHeaders(token),
            data: { version: killedFlag.version, reason: 'TEST_E2E 清理恢复' },
          })
          .catch(() => undefined);
      }
      const afterCleanup = await fetchGlobalFlag(request, token, featureKey).catch(() => undefined);
      if (afterCleanup && afterCleanup.enabled !== initial.enabled) {
        const cleanupRes = await request.put(`${API_BASE}/v1/admin/feature-flags`, {
          headers: authHeaders(token),
          data: {
            feature_key: featureKey,
            scope_type: 'global',
            enabled: initial.enabled,
            reason: 'TEST_E2E 清理恢复',
          },
        });
        expect(cleanupRes.status(), '清理：恢复初始开关状态应成功').toBe(200);
      }
    }
  });

  test('无平台管理员权限的账号不显示管理菜单且越权 403 有提示（AC-06）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const merchantLogin = await apiLogin(request, MERCHANT_USERNAME, MERCHANT_PASSWORD);
    await injectAdminToken(page, merchantLogin.token);

    await page.goto('/dashboard');
    await expect(page.getByTestId('admin-layout')).toBeVisible();
    await expect(page.getByTestId('nav-dashboard')).toBeVisible();
    await expect(page.getByTestId('nav-feature-flags')).toHaveCount(0);
    await expect(page.getByTestId('nav-audit-logs')).toHaveCount(0);

    await page.goto('/feature-flags');
    await expect(page.getByTestId('forbidden-page')).toBeVisible();
    await expect(page.getByTestId('forbidden-code')).toContainText('FORBIDDEN');

    const apiRes = await request.get(`${API_BASE}/v1/admin/feature-flags?scope_type=global`, {
      headers: authHeaders(merchantLogin.token),
    });
    expect(apiRes.status(), '商户角色直访平台管理接口应 403').toBe(403);
    const body = (await apiRes.json()) as { error?: { code?: string }; code?: string };
    expect(body.error?.code ?? body.code).toBe('FORBIDDEN');
  });
});
