import { expect, request as playwrightRequest, test, type APIRequestContext, type Locator, type Page } from '@playwright/test';
import {
  API_BASE,
  authHeaders,
  injectMiniappToken,
  loginWithPassword,
  probeApi,
  tid,
} from '../helpers';

/**
 * AC-04 / AC-08 / AC-12 / AC-13 H5 顾客端（apps/miniapp，Taro H5 构建）验收脚本。
 *
 * 覆盖：
 *  1. 顾客端首屏展示产品名称占位“夜宵共创”与 6.60 元/有效营业日（660 分）口径，不出现旧口径。
 *  2. 分享卡落地浏览 → 登录 → 进入预约 → 选择时段/菜品 → 规则确认（20% 订金）→ Mock 支付 →
 *     预订成功 → 我的预约列表可见刚创建的订单。
 *  3. 平台紧急关闭 trade.payment 时，顾客提交订单返回 FEATURE_DISABLED，页面展示统一错误提示；
 *     测试后回滚开关恢复默认（已有订单查询/取消不受影响由 Go 验收脚本覆盖）。
 *
 * 数据前置：隔离库已执行 migrate up、seed --prod、seed --test，并导入
 * `apps/miniapp/tests/integration/fixtures/test-customer.sql` 与 `t12-customer-flow.sql`。
 */
const MAIN_SESSION_ID = '01JT12MAINSESS000000000000';
const MAIN_SLOT_ID = '01JT12SLOTMAIN100000000000';
const MAIN_MENU_ITEM_ID = '01JT12MENUMAIN100000000000';

const CUSTOMER_USERNAME = process.env.E2E_CUSTOMER_USERNAME ?? 'TEST_customer';
const CUSTOMER_PASSWORD = process.env.E2E_CUSTOMER_PASSWORD ?? 'TEST_Customer#Passw0rd';
const MERCHANT_USERNAME = process.env.E2E_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.E2E_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';
const ADMIN_USERNAME = process.env.E2E_PLATFORM_ADMIN_USERNAME ?? 'TEST_platform_admin';
const ADMIN_PASSWORD = process.env.E2E_PLATFORM_ADMIN_PASSWORD ?? 'TEST_Platform#Passw0rd';

let apiCtx: APIRequestContext;
let merchantToken = '';
let customerToken = '';
let merchantId = '';
let mainShareToken = '';
let blockedReason = '';

function bookingUrl(params: Record<string, string>): string {
  const query = new URLSearchParams(params).toString();
  return `/pages/customer/booking/index?${query}`;
}

function visibleSlot(page: Page, slotId: string): Locator {
  return page.locator(`[data-testid="slot-option"][data-slot-id="${slotId}"]`).filter({ visible: true }).last();
}

function visibleDish(page: Page, dishId: string): Locator {
  return page.locator(`[data-testid="dish-item"][data-dish-id="${dishId}"]`).filter({ visible: true }).last();
}

async function selectSlotAndDish(page: Page, slotId: string, menuItemId: string): Promise<void> {
  const slot = visibleSlot(page, slotId);
  await expect(slot).toBeVisible();
  await expect(slot).toHaveAttribute('data-disabled', 'false');
  await slot.click();

  const dish = visibleDish(page, menuItemId);
  await expect(dish).toBeVisible();
  await dish.getByTestId('dish-add').click();

  await tid(page, 'contact-name-input').fill('TEST_验收顾客');
  await tid(page, 'contact-phone-input').fill('13800138000');
  await tid(page, 'remark-input').fill('TEST_E2E 顾客端验收');
}

async function openBookingPage(page: Page): Promise<void> {
  await page.goto(
    bookingUrl({
      merchant_id: merchantId,
      session_id: MAIN_SESSION_ID,
      share_token: mainShareToken,
    }),
  );
  await expect(tid(page, 'booking-session-info')).toBeVisible();
}

async function killFlag(request: APIRequestContext, adminToken: string, key: string): Promise<{ id: string; version: number }> {
  const res = await request.post(`${API_BASE}/v1/admin/feature-flags/kill`, {
    headers: authHeaders(adminToken),
    data: { feature_key: key, reason: 'TEST_E2E 顾客端紧急关闭验证' },
  });
  const text = await res.text();
  expect(res.status(), `kill ${key} (${text})`).toBe(200);
  const body = JSON.parse(text) as { id?: string; version?: number };
  expect(body.id, 'kill 响应应返回开关 ID').toBeTruthy();
  expect(typeof body.version, 'kill 响应应返回版本').toBe('number');
  return { id: body.id as string, version: body.version as number };
}

async function restoreFlag(
  request: APIRequestContext,
  adminToken: string,
  id: string,
  version: number,
): Promise<{ enabled?: boolean; version?: number }> {
  const res = await request.post(`${API_BASE}/v1/admin/feature-flags/${id}/rollback`, {
    headers: authHeaders(adminToken),
    data: { version, reason: 'TEST_E2E 清理恢复 trade.payment' },
  });
  const text = await res.text();
  expect(res.status(), `rollback ${id} (${text})`).toBe(200);
  return JSON.parse(text) as { enabled?: boolean; version?: number };
}

async function fetchFlagHistory(request: APIRequestContext, adminToken: string, featureKey: string): Promise<Array<{
  action: string;
  new_value?: { killed?: boolean };
}>> {
  const res = await request.get(
    `${API_BASE}/v1/admin/feature-flags/history?scope_type=global&feature_key=${encodeURIComponent(featureKey)}&page=1&page_size=20`,
    { headers: authHeaders(adminToken) },
  );
  const text = await res.text();
  expect(res.status(), `GET feature flag history (${text})`).toBe(200);
  const body = JSON.parse(text) as { items?: Array<{ action: string; new_value?: { killed?: boolean } }> };
  return body.items ?? [];
}

test.beforeAll(async () => {
  apiCtx = await playwrightRequest.newContext({ baseURL: API_BASE });
  let healthOk = false;
  try {
    const health = await apiCtx.get('/healthz');
    healthOk = health.ok();
  } catch {
    healthOk = false;
  }
  if (!healthOk) {
    blockedReason = `BLOCKED: 后端未就绪（${API_BASE} 不可达）`;
    return;
  }

  const merchantLoginRes = await apiCtx.post('/v1/auth/login', {
    data: { provider: 'password', username: MERCHANT_USERNAME, password: MERCHANT_PASSWORD },
  });
  const customerLoginRes = await apiCtx.post('/v1/auth/login', {
    data: { provider: 'password', username: CUSTOMER_USERNAME, password: CUSTOMER_PASSWORD },
  });
  if (merchantLoginRes.status() !== 200 || customerLoginRes.status() !== 200) {
    blockedReason = `BLOCKED: 测试账号未就绪（merchant=${merchantLoginRes.status()}, customer=${customerLoginRes.status()}；请确认 seed --test 与 test-customer.sql 已导入）`;
    return;
  }
  const merchantLogin = (await merchantLoginRes.json()) as { access_token: string; merchant_context?: { merchant_id?: string } };
  const customerLogin = (await customerLoginRes.json()) as { access_token: string };
  merchantToken = merchantLogin.access_token;
  customerToken = customerLogin.access_token;
  merchantId = merchantLogin.merchant_context?.merchant_id ?? '';
  expect(merchantId, '商户账号应带 merchant_context.merchant_id').toBeTruthy();

  // 创建主流程分享卡并由顾客登录态解析（后端自动将顾客加入分享入口白名单）。
  const cardRes = await apiCtx.post('/v1/merchant/share-cards', {
    headers: authHeaders(merchantToken),
    data: { merchant_id: merchantId, session_id: MAIN_SESSION_ID, channel: 'miniapp' },
  });
  const cardText = await cardRes.text();
  expect([200, 201], `创建分享卡失败：${cardText}`).toContain(cardRes.status());
  const card = JSON.parse(cardText) as { token?: string };
  expect(card.token, '分享卡应返回 token').toBeTruthy();
  mainShareToken = card.token as string;

  const resolveRes = await apiCtx.post(`/v1/share-cards/${mainShareToken}/resolve`, {
    headers: authHeaders(customerToken),
    data: {},
  });
  const resolveText = await resolveRes.text();
  expect(resolveRes.status(), `解析分享卡失败：${resolveText}`).toBe(200);
  const resolved = JSON.parse(resolveText) as { valid?: boolean; merchant_id?: string };
  expect(resolved.valid, '分享卡应有效').toBe(true);
  expect(resolved.merchant_id).toBe(merchantId);
});

test.afterAll(async () => {
  await apiCtx?.dispose();
});

test.describe('AC-04 H5 顾客端', () => {
  test('首屏可访问并展示产品占位名与 6.60 元/660 分口径', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    await page.goto('/pages/customer/home/index');
    await expect(tid(page, 'customer-home')).toBeVisible();
    await expect(page.getByText('夜宵共创').first()).toBeVisible();
    const text = await page.locator('body').innerText();
    expect(text).toContain('6.60');
    expect(text).toContain('660');
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(text, `顾客端不得展示旧口径 ${stale}`).not.toContain(stale);
    }
  });

  test('分享卡浏览 → 登录 → 选时段/菜品 → 规则确认 → Mock 支付 → 我的预约可见', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    await page.goto(`/pages/customer/home/index?share_token=${encodeURIComponent(mainShareToken)}`);
    await expect(tid(page, 'merchant-card')).toBeVisible();
    await expect(tid(page, 'merchant-name')).toHaveText('TEST_MERCHANT');
    await expect(tid(page, 'today-sessions')).toBeVisible();
    await expect(tid(page, 'session-card')).toContainText('TEST_主流程夜宵场');
    await expect(tid(page, 'sold-out-notice')).toBeVisible();
    await expect(tid(page, 'merchant-login-guidance')).toContainText('登录');

    await tid(page, 'login-entry').click();
    await expect(tid(page, 'login-panel')).toBeVisible();
    await tid(page, 'login-username').fill(CUSTOMER_USERNAME);
    await tid(page, 'login-password').fill(CUSTOMER_PASSWORD);
    await tid(page, 'login-submit').click();
    await expect(tid(page, 'home-member')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'merchant-card')).toBeVisible();

    await tid(page, 'booking-entry').click();
    await expect(tid(page, 'booking-session-info')).toBeVisible({ timeout: 15_000 });
    expect(page.url()).toContain('/pages/customer/booking/index');
    expect(page.url()).toContain(`session_id=${MAIN_SESSION_ID}`);

    await selectSlotAndDish(page, MAIN_SLOT_ID, MAIN_MENU_ITEM_ID);
    await tid(page, 'booking-next').click();
    await expect(tid(page, 'booking-rules-step')).toBeVisible();
    await expect(tid(page, 'booking-items-amount')).toContainText('88.00 元');
    await expect(tid(page, 'booking-deposit-amount')).toContainText('17.60 元');
    await expect(tid(page, 'booking-balance-amount')).toContainText('70.40 元');
    const ruleCard = tid(page, 'rule-snapshot');
    await expect(ruleCard).toBeVisible();
    await expect(ruleCard.getByTestId('rule-deduction-note')).toContainText('抵扣');

    await tid(page, 'booking-submit').click();
    await expect(tid(page, 'payment-step')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'payment-provider')).toContainText('Mock 支付');
    await tid(page, 'mock-pay-confirm').click();
    await expect(tid(page, 'booking-success')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'booking-paid-hint')).toContainText('等待商户确认');
    const bookingNo = (await tid(page, 'booking-success-no').innerText()).replace('订单号：', '').trim();
    expect(bookingNo.length).toBeGreaterThan(8);

    await page.goto('/pages/customer/bookings/index');
    await expect(tid(page, 'customer-bookings')).toBeVisible();
    const bookingItem = page
      .getByTestId('booking-item')
      .filter({ visible: true })
      .filter({ hasText: bookingNo })
      .first();
    await expect(bookingItem, '我的预约列表应展示刚创建的订单').toBeVisible({ timeout: 15_000 });
    await expect(bookingItem).toContainText('已支付');
  });

  test('紧急关闭 trade.payment 时下单展示 FEATURE_DISABLED 提示，测试后回滚恢复', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    const adminToken = await loginWithPassword(request, ADMIN_USERNAME, ADMIN_PASSWORD);
    let killedFlag: { id: string; version: number } | undefined;
    try {
      killedFlag = await killFlag(request, adminToken, 'trade.payment');

      await injectMiniappToken(page, customerToken);
      await openBookingPage(page);
      await selectSlotAndDish(page, MAIN_SLOT_ID, MAIN_MENU_ITEM_ID);
      await tid(page, 'booking-next').click();
      await expect(tid(page, 'booking-rules-step')).toBeVisible();
      await tid(page, 'booking-submit').click();

      const disabledNotice = tid(page, 'feature-disabled-notice');
      await expect(disabledNotice).toBeVisible({ timeout: 15_000 });
      await expect(disabledNotice).toContainText('FEATURE_DISABLED');
      await expect(disabledNotice).toContainText('当前功能暂未开放');
      await expect(tid(page, 'booking-success')).toHaveCount(0);
    } finally {
      if (killedFlag) {
        const currentRes = await request.get(`${API_BASE}/v1/admin/feature-flags?scope_type=global`, {
          headers: authHeaders(adminToken),
        });
        const rows = currentRes.ok()
          ? ((await currentRes.json()) as Array<{ id: string; feature_key: string; version: number }>)
          : [];
        const current = rows.find((row) => row.feature_key === 'trade.payment');
        const version = current?.version ?? killedFlag.version;
        const rolled = await restoreFlag(request, adminToken, killedFlag.id, version);
        expect(rolled.enabled, '回滚后 trade.payment 应恢复为开启（首期默认 true）').toBe(true);
        const history = await fetchFlagHistory(request, adminToken, 'trade.payment');
        expect(history[0]?.action, '清理后历史最新动作应为 rollback').toBe('rollback');
        expect(history[0]?.new_value?.killed, '清理后 trade.payment 不应保持 killed').toBe(false);
      }
    }
  });
});
