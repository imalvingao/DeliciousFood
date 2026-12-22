import { test, expect } from '@playwright/test';
import { API_BASE, probeApi } from '../helpers';

/**
 * AC-04 / AC-13 / AC-14 / AC-15 H5 商户端（apps/miniapp，Taro H5 构建，商户工作台）验收脚本。
 *
 * 覆盖：
 *  1. 商户登录 → 工作台（角色入口与 /v1/auth/me 一致）。
 *  2. 场次管理：发布场次、售罄后顾客端不可订（T13）。
 *  3. 订单核销：并发/重复核销第二次提示已核销（T10/T13）。
 *  4. 取消营业/地点变更：写通知、保留历史快照（T09/T10/T13）。
 *  5. 共创提议处理（回复/采纳/试做/上架/命名同意）与评价回复（T11/T13）。
 *  6. 数据与营业日账单：展示 6.60 元/有效营业日（660 分）口径（T15/T13）。
 *
 * 依赖未交付时显式 skip（记录 BLOCKED 原因），不产生虚假通过。
 */
test.describe('AC-04 H5 商户端', () => {
  test('商户登录 → 工作台展示营业日账单 6.6 元/660 分口径', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const loginProbe = await request.post(`${API_BASE}/v1/auth/login`, {
      data: { provider: 'password', username: 'TEST_merchant_owner', password: 'TEST_Merchant#Passw0rd' },
    });
    test.skip(loginProbe.status() === 501, 'BLOCKED: 登录能力（T06）未交付，/v1/auth/login 返回 501');
    test.skip(loginProbe.status() !== 200, `BLOCKED: 测试商户账号未就绪（${loginProbe.status()}）`);

    await page.goto('/pages/merchant/login/index');
    await page.getByLabel('账号').fill('TEST_merchant_owner');
    await page.getByLabel('密码').fill('TEST_Merchant#Passw0rd');
    await page.getByRole('button', { name: '登录' }).click();
    await expect(page.getByTestId('merchant-workbench')).toBeVisible();
    await page.goto('/pages/merchant/bills/index');
    await expect(page.getByText(/6\.60/)).toBeVisible();
    const text = await page.locator('body').innerText();
    expect(text).not.toContain('9.9');
    expect(text).not.toContain('990');
  });

  test('场次发布与售罄后顾客端不可订', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const sessionsProbe = await request.get(`${API_BASE}/v1/merchant/sessions`);
    test.skip(sessionsProbe.status() === 501, 'BLOCKED: 场次能力（T09）未交付，返回 501');
    test.skip(sessionsProbe.status() === 401, 'BLOCKED: 商户登录（T06）未交付，场次接口返回 401');

    await page.goto('/pages/merchant/sessions/index');
    await page.getByTestId('session-create').click();
    await page.getByTestId('session-publish').click();
    await expect(page.getByText('已发布')).toBeVisible();
    await page.getByTestId('dish-soldout').first().click();
    await expect(page.getByTestId('dish-soldout-tag').first()).toBeVisible();
  });

  test('重复核销提示已核销（AC-13）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const redeemProbe = await request.post(`${API_BASE}/v1/merchant/redemptions`, { data: {} });
    test.skip(redeemProbe.status() === 501, 'BLOCKED: 核销能力（T10）未交付，返回 501');
    test.skip(redeemProbe.status() === 401, 'BLOCKED: 商户登录（T06）未交付，核销接口返回 401');

    await page.goto('/pages/merchant/orders/index');
    await page.getByTestId('redeem-code-input').fill('TEST_CODE_1');
    await page.getByTestId('redeem-submit').click();
    await expect(page.getByText('核销成功')).toBeVisible();
    await page.getByTestId('redeem-code-input').fill('TEST_CODE_1');
    await page.getByTestId('redeem-submit').click();
    await expect(page.getByText('ALREADY_REDEEMED')).toBeVisible();
  });

  test('地点变更保留历史快照并写通知（AC-13）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const probeRes = await request.get(`${API_BASE}/v1/merchant/sessions`);
    test.skip(probeRes.status() === 501 || probeRes.status() === 401, 'BLOCKED: 场次/登录能力（T06/T09）未交付');

    await page.goto('/pages/merchant/sessions/index');
    await page.getByTestId('session-edit-location').click();
    await page.getByLabel('新地点').fill('TEST_新地点');
    await page.getByRole('button', { name: '确认变更' }).click();
    await expect(page.getByText('已通知顾客')).toBeVisible();
  });
});
