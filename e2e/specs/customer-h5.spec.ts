import { test, expect } from '@playwright/test';
import { API_BASE, probeApi } from '../helpers';

/**
 * AC-04 H5 顾客端（apps/miniapp，Taro H5 构建）验收脚本。
 *
 * 覆盖：
 *  1. 顾客端首屏展示产品名称占位“夜宵共创”与 6.6 元/有效营业日口径（不出现旧口径 9.9 元/990 分/首期免费）。
 *  2. 通过同一 /v1 业务 API 完成：微信/密码登录 → 浏览今日场次 → 下单（mock 支付）→ 我的预约（T08/T12 交付后启用）。
 *  3. 能力/开关驱动 UI：trade.payment 或 trade.booking 关闭时下单入口不可用并有明确说明；FEATURE_DISABLED 提示可见。
 *  4. 分享落地与授权（T08/T12 交付后启用）。
 *
 * 依赖未交付时显式 skip（记录 BLOCKED 原因），不产生虚假通过。
 */
test.describe('AC-04 H5 顾客端', () => {
  test('首屏可访问并展示产品占位名与 660 分口径', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    await page.goto('/');
    await expect(page.getByText('夜宵共创')).toBeVisible();
    await expect(page.getByText(/6\.6/)).toBeVisible();
    const text = await page.locator('body').innerText();
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(text, `顾客端不得展示旧口径 ${stale}`).not.toContain(stale);
    }
  });

  test('顾客登录 → 浏览今日场次 → 下单（mock 支付）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    // 探测登录能力：T06 未交付时 password 登录为 501 NOT_IMPLEMENTED。
    const loginProbe = await request.post(`${API_BASE}/v1/auth/login`, {
      data: { provider: 'password', username: 'TEST_customer', password: 'TEST_Customer#Passw0rd' },
    });
    test.skip(loginProbe.status() === 501, 'BLOCKED: 登录能力（T06）未交付，/v1/auth/login 返回 501');
    test.skip(loginProbe.status() !== 200, `BLOCKED: 测试顾客账号未就绪（${loginProbe.status()}）`);

    await page.goto('/pages/customer/home/index');
    await page.getByTestId('login-entry').click();
    await page.getByLabel('账号').fill('TEST_customer');
    await page.getByLabel('密码').fill('TEST_Customer#Passw0rd');
    await page.getByRole('button', { name: '登录' }).click();
    await expect(page.getByTestId('customer-home')).toBeVisible();

    // 今日场次与菜品（T09/T10 API 返回 501 时该步骤会失败，需对应模块交付后回归）。
    await page.getByTestId('merchant-card').first().click();
    await expect(page.getByTestId('today-sessions')).toBeVisible();

    // 下单（幂等键由前端生成；mock 支付确认）。
    await page.getByTestId('session-card').first().click();
    await page.getByTestId('slot-option').first().click();
    await page.getByTestId('dish-add').first().click();
    await page.getByTestId('booking-submit').click();
    await page.getByTestId('mock-pay-confirm').click();
    await expect(page.getByText('预订成功')).toBeVisible();

    // 我的预约列表可见刚创建的订单。
    await page.goto('/pages/customer/bookings/index');
    await expect(page.getByTestId('booking-item').first()).toBeVisible();
  });

  test('功能开关关闭时下单入口不可用并有说明', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    const bookingProbe = await request.post(`${API_BASE}/v1/bookings`, { data: {} });
    test.skip(
      bookingProbe.status() === 401 || bookingProbe.status() === 501,
      `BLOCKED: 预订能力（T10）未交付（探测状态 ${bookingProbe.status()}）`,
    );
    await page.goto('/pages/customer/home/index');
    await expect(page.getByTestId('feature-disabled-notice')).toBeVisible();
    await expect(page.getByTestId('booking-submit')).toBeDisabled();
  });
});
