import { test, expect } from '@playwright/test';
import { API_BASE, probeApi } from '../helpers';

/**
 * AC-04 / AC-08 / AC-05 / AC-06 admin-web 验收脚本。
 *
 * 覆盖：
 *  1. 首页占位：产品名称“夜宵共创”、6.60 元/有效营业日、健康检查标签。
 *  2. 渠道能力矩阵驱动 UI：GET /v1/channels 返回的 unsupported/unauthorized 渠道，
 *     对应登录/发布按钮禁用并展示说明；不虚假展示可用。
 *  3. 功能开关：登录 → 开关列表 → 切换 → 版本历史 → 回滚 → 紧急关闭；FEATURE_DISABLED 提示。
 *  4. 权限路由：无平台管理员权限的账号登录后不显示管理菜单；越权 403 有提示（AC-06 越权矩阵）。
 *
 * 依赖未交付时显式 skip（记录 BLOCKED 原因），不产生虚假通过。
 */
test.describe('AC-04 admin-web 运营后台', () => {
  test('首页展示产品占位名、6.60 元口径与健康状态', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    await page.goto('/');
    await expect(page.getByText('夜宵共创')).toBeVisible();
    await expect(page.getByText(/6\.60\s*元/)).toBeVisible();
    const text = await page.locator('body').innerText();
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(text, `后台首页不得展示旧口径 ${stale}`).not.toContain(stale);
    }
  });

  test('渠道能力矩阵驱动 UI：不支持渠道按钮禁用并说明（AC-04）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const channelsRes = await request.get(`${API_BASE}/v1/channels`);
    test.skip(channelsRes.status() === 501, 'BLOCKED: 渠道能力矩阵（T18）未交付，/v1/channels 返回 501');

    // 用能力矩阵响应驱动页面断言：unsupported/unauthorized 不得展示为可用。
    const channels = (await channelsRes.json()) as Array<{
      code: string;
      status: string;
      enabled: boolean;
      note?: string;
    }>;
    test.skip(channels.length === 0, 'BLOCKED: 能力矩阵为空（T18 未交付）');
    await page.goto('/channels');
    for (const ch of channels) {
      const row = page.getByTestId(`channel-row-${ch.code}`);
      await expect(row).toBeVisible();
      if (ch.status === 'unsupported' || ch.status === 'unauthorized') {
        await expect(row.getByRole('button', { name: /发布|登录授权/ })).toBeDisabled();
        await expect(row.getByTestId('channel-capability-note')).toBeVisible();
      }
      // 兼容旧 status 展示：不再使用 enabled 独立判断可用。
      expect(['active', 'inactive', 'disabled', 'unsupported', 'unauthorized']).toContain(ch.status);
    }
  });

  test('功能开关切换、历史与紧急关闭；FEATURE_DISABLED 有提示（AC-08）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const loginRes = await request.post(`${API_BASE}/v1/auth/login`, {
      data: { provider: 'password', username: 'TEST_platform_admin', password: 'TEST_Platform#Passw0rd' },
    });
    test.skip(loginRes.status() === 501, 'BLOCKED: 登录能力（T06）未交付，返回 501');
    test.skip(loginRes.status() !== 200, `BLOCKED: 平台管理员测试账号未就绪（${loginRes.status()}）`);

    await page.goto('/login');
    await page.getByLabel('账号').fill('TEST_platform_admin');
    await page.getByLabel('密码').fill('TEST_Platform#Passw0rd');
    await page.getByRole('button', { name: '登录' }).click();
    await expect(page.getByTestId('admin-layout')).toBeVisible();

    // 开关列表与切换（T07 页面交付后启用）。
    await page.goto('/feature-flags');
    await expect(page.getByTestId('flag-row-pilot.whitelist_only')).toBeVisible();
    await page.getByTestId('flag-toggle-city_agent.enabled').click();
    await page.getByLabel('原因').fill('TEST_E2E 开关切换');
    await page.getByRole('button', { name: '确认' }).click();
    await expect(page.getByTestId('flag-version-history')).toBeVisible();
    await page.getByTestId('flag-kill-city_agent.enabled').click();
    await page.getByLabel('原因').fill('TEST_E2E 紧急关闭');
    await page.getByRole('button', { name: '确认关闭' }).click();
    await expect(page.getByText('已紧急关闭')).toBeVisible();

    // 直达无权限接口应展示 FEATURE_DISABLED 统一提示（前端统一错误处理）。
    const disabledRes = await request.get(`${API_BASE}/v1/agent/dashboard`);
    if (disabledRes.status() === 403) {
      const body = (await disabledRes.json()) as { error?: { code?: string; details?: { feature_key?: string } } };
      expect(body.error?.code).toBe('FEATURE_DISABLED');
      await expect(page.getByText('FEATURE_DISABLED')).toBeVisible();
    }
  });

  test('无平台管理员权限的账号不显示管理菜单且越权 403 有提示（AC-06）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const loginRes = await request.post(`${API_BASE}/v1/auth/login`, {
      data: { provider: 'password', username: 'TEST_merchant_owner', password: 'TEST_Merchant#Passw0rd' },
    });
    test.skip(loginRes.status() === 501, 'BLOCKED: 登录能力（T06）未交付，返回 501');
    test.skip(loginRes.status() !== 200, `BLOCKED: 商户测试账号未就绪（${loginRes.status()}）`);

    await page.goto('/login');
    await page.getByLabel('账号').fill('TEST_merchant_owner');
    await page.getByLabel('密码').fill('TEST_Merchant#Passw0rd');
    await page.getByRole('button', { name: '登录' }).click();
    await expect(page.getByTestId('admin-layout')).toBeVisible();
    // 无平台管理员角色：功能开关/审计日志菜单不可见。
    await expect(page.getByTestId('nav-feature-flags')).toHaveCount(0);
    await expect(page.getByTestId('nav-audit-logs')).toHaveCount(0);
    // 直接访问受限路由展示 403 FORBIDDEN 提示。
    await page.goto('/feature-flags');
    await expect(page.getByText('FORBIDDEN', { exact: false })).toBeVisible();
  });
});
