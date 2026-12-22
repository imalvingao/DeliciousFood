import { expect, request as playwrightRequest, test, type APIRequestContext } from '@playwright/test';
import {
  API_BASE,
  authHeaders,
  injectMiniappToken,
  probeApi,
  tid,
  type LoginPayload,
} from '../helpers';

/**
 * AC-04 / AC-13 / AC-14 / AC-15 H5 商户端（apps/miniapp，Taro H5 构建，商户工作台）验收脚本。
 *
 * 覆盖：
 *  1. 商户密码登录 → 工作台（/v1/merchant/dashboard 501 时展示降级提示，不阻断入口）→
 *     营业日账单展示 6.60 元/有效营业日（660 分）口径且不出现旧口径。
 *  2. 新建草稿 → UI 发布场次（已发布）→ 标记菜品售罄 → 顾客端预约页该菜品不可加购（已售罄、无加购按钮）。
 *  3. 商户确认订单并生成核销凭证 → UI 核销成功 → 重复核销提示 409 ALREADY_REDEEMED。
 *  4. 已发布场次地点变更：UI 提交新地点并提示“已通知顾客”，后端场次地址已更新。
 *
 * 数据前置：隔离库已执行 migrate up、seed --prod、seed --test，并导入
 * `apps/miniapp/tests/integration/fixtures/test-customer.sql` 与 `t12-customer-flow.sql`。
 */
const MAIN_SESSION_ID = '01JT12MAINSESS000000000000';
const MAIN_SLOT_ID = '01JT12SLOTMAIN100000000000';
const MAIN_MENU_ITEM_ID = '01JT12MENUMAIN100000000000';
const CHANGE_SESSION_ID = '01JT12CHGSESS0000000000000';
const FIXTURE_DISH_ID = '01JT12DISHMAIN100000000000';

const MERCHANT_USERNAME = process.env.E2E_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.E2E_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';
const CUSTOMER_USERNAME = process.env.E2E_CUSTOMER_USERNAME ?? 'TEST_customer';
const CUSTOMER_PASSWORD = process.env.E2E_CUSTOMER_PASSWORD ?? 'TEST_Customer#Passw0rd';

let apiCtx: APIRequestContext;
let merchantToken = '';
let customerToken = '';
let merchantId = '';
let blockedReason = '';

function businessDay(date: Date): string {
  const shifted = new Date(date.getTime() + 8 * 3600 * 1000 - 6 * 3600 * 1000);
  return shifted.toISOString().slice(0, 10);
}

async function apiLoginRaw(
  ctx: APIRequestContext,
  username: string,
  password: string,
): Promise<{ status: number; payload: (LoginPayload & { access_token?: string }) | null }> {
  const res = await ctx.post('/v1/auth/login', { data: { provider: 'password', username, password } });
  const text = await res.text();
  if (res.status() !== 200) {
    return { status: res.status(), payload: null };
  }
  return { status: 200, payload: JSON.parse(text) as LoginPayload & { access_token?: string } };
}

async function createPaidBooking(
  label: string,
): Promise<{ bookingId: string; bookingNo: string; redeemToken: string }> {
  const key = `e2e-merchant-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const createRes = await apiCtx.post('/v1/bookings', {
    headers: { ...authHeaders(customerToken), 'Idempotency-Key': key },
    data: {
      session_id: MAIN_SESSION_ID,
      slot_id: MAIN_SLOT_ID,
      party_size: 2,
      contact_name: 'TEST_验收顾客',
      contact_phone: '13800138000',
      remark: `TEST_E2E ${label}`,
      items: [{ session_menu_item_id: MAIN_MENU_ITEM_ID, qty: 1 }],
      idempotency_key: key,
    },
  });
  const createText = await createRes.text();
  expect(createRes.status(), `创建预订失败：${createText}`).toBe(201);
  const created = JSON.parse(createText) as {
    booking: { id: string; booking_no: string };
    payment?: { payment_id?: string };
  };
  expect(created.booking.id).toBeTruthy();
  expect(created.payment?.payment_id, 'Mock 支付应返回 payment_id').toBeTruthy();

  const payRes = await apiCtx.post(`/v1/payments/${created.payment?.payment_id}/mock-confirm`, {
    headers: authHeaders(customerToken),
  });
  const payText = await payRes.text();
  expect(payRes.status(), `Mock 支付确认失败：${payText}`).toBe(200);
  const paid = JSON.parse(payText) as { status?: string };
  expect(paid.status).toBe('paid');

  const confirmRes = await apiCtx.post(`/v1/merchant/orders/${created.booking.id}/confirm`, {
    headers: authHeaders(merchantToken),
  });
  const confirmText = await confirmRes.text();
  expect(confirmRes.status(), `商户确认订单失败：${confirmText}`).toBe(200);

  const tokenRes = await apiCtx.post(`/v1/bookings/${created.booking.id}/redeem-token`, {
    headers: authHeaders(customerToken),
  });
  const tokenText = await tokenRes.text();
  expect(tokenRes.status(), `生成核销凭证失败：${tokenText}`).toBe(200);
  const tokenBody = JSON.parse(tokenText) as { redeem_token?: string };
  expect(tokenBody.redeem_token, '应返回 redeem_token').toBeTruthy();
  return {
    bookingId: created.booking.id,
    bookingNo: created.booking.booking_no,
    redeemToken: tokenBody.redeem_token as string,
  };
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

  const merchantLogin = await apiLoginRaw(apiCtx, MERCHANT_USERNAME, MERCHANT_PASSWORD);
  const customerLogin = await apiLoginRaw(apiCtx, CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
  if (merchantLogin.status !== 200 || customerLogin.status !== 200 || !merchantLogin.payload || !customerLogin.payload) {
    blockedReason = `BLOCKED: 测试账号未就绪（merchant=${merchantLogin.status}, customer=${customerLogin.status}；请确认 seed --test 与 test-customer.sql 已导入）`;
    return;
  }
  merchantToken = merchantLogin.payload.access_token as string;
  customerToken = customerLogin.payload.access_token as string;
  merchantId = merchantLogin.payload.merchant_context?.merchant_id ?? '';
  expect(merchantId, '商户账号应带 merchant_context.merchant_id').toBeTruthy();

  // 解析分享卡以将顾客加入试点白名单（pilot.whitelist_only=true 时顾客下单需要）。
  const cardRes = await apiCtx.post('/v1/merchant/share-cards', {
    headers: authHeaders(merchantToken),
    data: { merchant_id: merchantId, session_id: MAIN_SESSION_ID, channel: 'miniapp' },
  });
  const cardText = await cardRes.text();
  expect([200, 201], `创建分享卡失败：${cardText}`).toContain(cardRes.status());
  const card = JSON.parse(cardText) as { token?: string };
  expect(card.token).toBeTruthy();
  const resolveRes = await apiCtx.post(`/v1/share-cards/${card.token}/resolve`, {
    headers: authHeaders(customerToken),
    data: {},
  });
  const resolveText = await resolveRes.text();
  expect(resolveRes.status(), `解析分享卡失败：${resolveText}`).toBe(200);
});

test.afterAll(async () => {
  await apiCtx?.dispose();
});

test.describe('AC-04 H5 商户端', () => {
  test('商户登录 → 工作台看板 501 降级提示 → 营业日账单展示 6.60 元/660 分口径', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    await page.goto('/pages/merchant/login/index');
    await expect(tid(page, 'merchant-login-page')).toBeVisible();
    await tid(page, 'login-username').fill(MERCHANT_USERNAME);
    await tid(page, 'login-password').fill(MERCHANT_PASSWORD);
    await tid(page, 'login-submit').click();

    await expect(tid(page, 'merchant-workbench')).toBeVisible({ timeout: 20_000 });
    await expect(tid(page, 'workbench-role')).toContainText('商户老板');
    // GET /v1/merchant/dashboard 当前返回 501 NOT_IMPLEMENTED：工作台展示降级提示，不阻断入口。
    await expect(tid(page, 'dashboard-unavailable-notice')).toBeVisible({ timeout: 15_000 });
    await expect(tid(page, 'dashboard-unavailable-notice')).toContainText('NOT_IMPLEMENTED');

    await page.goto('/pages/merchant/bills/index');
    await expect(tid(page, 'merchant-bills-page')).toBeVisible();
    const feeCard = tid(page, 'saas-day-fee');
    await expect(feeCard).toContainText('6.60');
    await expect(feeCard).toContainText('660');
    await expect(feeCard).toContainText('saas_day_fee');
    const billsLoaded = page.getByTestId('bills-list').or(page.getByTestId('bills-empty')).filter({ visible: true });
    await expect(billsLoaded).toBeVisible({ timeout: 15_000 });
    const text = await page.locator('body').innerText();
    for (const stale of ['9.9', '990', '首期免费']) {
      expect(text, `营业日账单不得展示旧口径 ${stale}`).not.toContain(stale);
    }
  });

  test('草稿场次 UI 发布 → 标记售罄 → 顾客端该菜品不可加购', async ({ page, browser, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    const now = new Date();
    const startAt = new Date(now.getTime() + 3 * 3600 * 1000);
    startAt.setUTCSeconds(0, 0);
    const endAt = new Date(startAt.getTime() + 3 * 3600 * 1000);
    const slotStart = new Date(startAt.getTime() + 15 * 60 * 1000);
    const slotEnd = new Date(slotStart.getTime() + 90 * 60 * 1000);
    const title = `TEST_E2E 发布售罄场 ${Date.now()}`;

    const createRes = await request.post(`${API_BASE}/v1/merchant/sessions`, {
      headers: authHeaders(merchantToken),
      data: {
        day: businessDay(startAt),
        title,
        start_at: startAt.toISOString(),
        end_at: endAt.toISOString(),
        address: 'TEST_E2E 地址 A 座',
        note: 'TEST_E2E 场次发布验收',
        items: [{ dish_id: FIXTURE_DISH_ID, price_fen: 8800, total_qty: 10 }],
        slots: [{ start_at: slotStart.toISOString(), end_at: slotEnd.toISOString(), capacity: 10 }],
      },
    });
    const createText = await createRes.text();
    expect(createRes.status(), `创建草稿场次失败：${createText}`).toBe(201);
    const created = JSON.parse(createText) as {
      id: string;
      status: string;
      items?: Array<{ id: string }>;
      slots?: Array<{ id: string }>;
    };
    expect(created.status).toBe('draft');
    expect(created.items?.[0]?.id, '草稿应包含菜品项').toBeTruthy();
    const menuItemId = created.items?.[0]?.id as string;

    try {
      await injectMiniappToken(page, merchantToken);
      await page.goto('/pages/merchant/session-edit/index');
      await expect(tid(page, 'session-list')).toBeVisible({ timeout: 15_000 });
      await page.getByTestId(`select-session-${created.id}`).click();
      await expect(tid(page, 'session-active')).toContainText(title);
      await expect(tid(page, 'session-active-status')).toContainText('草稿');
      await tid(page, 'session-publish').click();
      await expect(tid(page, 'session-edit-success')).toContainText('发布成功', { timeout: 15_000 });
      await expect(tid(page, 'session-active-status')).toContainText('已发布');

      await page.getByTestId('dish-soldout').first().click();
      await expect(tid(page, 'session-edit-success')).toContainText('已标记售罄', { timeout: 15_000 });
      await expect(page.getByTestId('dish-soldout-tag').first()).toBeVisible();

      // 顾客端打开该场次预约页：售罄菜品展示“已售罄”且无加购按钮。
      const customerContext = await browser.newContext();
      const customerPage = await customerContext.newPage();
      try {
        await injectMiniappToken(customerPage, customerToken);
        const query = new URLSearchParams({
          merchant_id: merchantId,
          session_id: created.id,
        }).toString();
        await customerPage.goto(`/pages/customer/booking/index?${query}`);
        await expect(tid(customerPage, 'booking-session-info')).toBeVisible({ timeout: 15_000 });
        const dishItem = customerPage
          .locator(`[data-testid="dish-item"][data-dish-id="${menuItemId}"]`)
          .filter({ visible: true })
          .last();
        await expect(dishItem).toBeVisible();
        await expect(dishItem.getByTestId('dish-sold-out')).toContainText('已售罄');
        await expect(dishItem.getByTestId('dish-add')).toHaveCount(0);
      } finally {
        await customerContext.close();
      }
    } finally {
      // 清理测试场次：置为取消，避免后续场景统计到该场次（接口允许已发布场次取消）。
      await request.post(`${API_BASE}/v1/merchant/sessions/${created.id}/cancel`, {
        headers: authHeaders(merchantToken),
        data: { reason: 'TEST_E2E 验收清理' },
      });
    }
  });

  test('商户核销成功且重复核销提示 ALREADY_REDEEMED（AC-13）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    const booking = await createPaidBooking('核销验收');
    await injectMiniappToken(page, merchantToken);
    await page.goto('/pages/merchant/redeem/index');
    await expect(tid(page, 'merchant-redeem-page')).toBeVisible();

    await tid(page, 'redeem-code-input').fill(booking.bookingNo);
    await tid(page, 'redeem-submit').click();
    await expect(tid(page, 'redeem-success-notice')).toContainText('核销成功', { timeout: 15_000 });
    await expect(tid(page, 'redeem-success-notice')).toContainText(booking.bookingNo);

    await tid(page, 'redeem-code-input').fill(booking.bookingNo);
    await tid(page, 'redeem-submit').click();
    const duplicate = tid(page, 'redeem-duplicate-notice');
    await expect(duplicate).toBeVisible({ timeout: 15_000 });
    await expect(duplicate).toContainText('ALREADY_REDEEMED');
    await expect(duplicate).toContainText('该订单已核销');
  });

  test('地点变更保留历史并提示已通知顾客（AC-13）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    const newAddress = `TEST_E2E 新地点 ${Date.now()}`;
    await injectMiniappToken(page, merchantToken);
    await page.goto('/pages/merchant/session-edit/index');
    await expect(tid(page, 'session-list')).toBeVisible({ timeout: 15_000 });
    const [detailPromise] = await Promise.all([
      page.waitForResponse(
        (resp) =>
          resp.request().method() === 'GET' &&
          resp.url().includes(`/v1/merchant/sessions/${CHANGE_SESSION_ID}`) &&
          !resp.url().includes('/prep-summary'),
      ),
      page.getByTestId(`select-session-${CHANGE_SESSION_ID}`).click(),
    ]);
    expect(detailPromise.status(), '选择场次后应成功加载场次详情').toBe(200);
    const detailJson = (await detailPromise.json()) as { address?: string; session?: { address?: string } };
    const initialAddress = detailJson.address ?? detailJson.session?.address ?? '';
    expect(initialAddress, '场次应有初始地址').toBeTruthy();
    await expect(tid(page, 'session-active-status')).toContainText('已发布');

    const locationInput = tid(page, 'session-edit-location');
    await expect(locationInput).toHaveValue(initialAddress);
    await locationInput.fill(newAddress);
    await expect(locationInput).toHaveValue(newAddress);
    await tid(page, 'location-confirm').click();
    const notice = tid(page, 'session-location-notice');
    await expect(notice).toBeVisible({ timeout: 15_000 });
    await expect(notice).toContainText('已通知顾客');

    const detailRes = await request.get(`${API_BASE}/v1/merchant/sessions/${CHANGE_SESSION_ID}`, {
      headers: authHeaders(merchantToken),
    });
    const detailText = await detailRes.text();
    expect(detailRes.status(), `查询场次详情失败：${detailText}`).toBe(200);
    const detail = JSON.parse(detailText) as { session?: { address?: string }; address?: string };
    const address = detail.session?.address ?? detail.address;
    expect(address, '场次地址应为变更后的新地点').toBe(newAddress);
  });
  test('商户输入核销凭证 redeem_token 应能完整提交并核销（AC-13）', async ({ page, request }) => {
    const probe = await probeApi(request);
    test.skip(!probe.reachable, `后端未就绪（${API_BASE} 不可达）`);
    test.skip(Boolean(blockedReason), blockedReason);

    const booking = await createPaidBooking('核销凭证验收');
    await injectMiniappToken(page, merchantToken);
    await page.goto('/pages/merchant/redeem/index');
    await expect(tid(page, 'merchant-redeem-page')).toBeVisible();

    const input = tid(page, 'redeem-code-input');
    await input.fill(booking.redeemToken);
    expect(
      await input.inputValue(),
      `核销凭证应完整保留（长度 ${booking.redeemToken.length}），不得被输入框截断`,
    ).toBe(booking.redeemToken);
    await tid(page, 'redeem-submit').click();
    await expect(tid(page, 'redeem-success-notice')).toContainText('核销成功', { timeout: 15_000 });
    await expect(tid(page, 'redeem-success-notice')).toContainText(booking.bookingNo);
  });

});
