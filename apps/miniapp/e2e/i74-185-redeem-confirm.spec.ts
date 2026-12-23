import { createHmac } from 'node:crypto';
import { mkdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import {
  expect,
  request as playwrightRequest,
  test,
  type APIRequestContext,
  type APIResponse,
  type Browser,
  type Locator,
  type Page,
} from '@playwright/test';

/**
 * I74-185 支付即出码 → 微信扫码落地 → 登录回跳保留 code → 核对并显式确认核销 闭环 E2E。
 *
 * 前置：由 Playwright globalSetup 导入 T12 夹具并启动 Go API（REDEEM_LANDING_BASE_URL=H5 地址）
 * 与 H5 静态服务；测试只使用隔离测试库中的 TEST_ 数据。
 */

test.describe.configure({ mode: 'serial' });
test.use({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2 });

const API_BASE =
  process.env.T12_E2E_API_TARGET ?? `http://127.0.0.1:${process.env.T12_E2E_API_PORT ?? 18086}`;
const WEB_BASE = process.env.T12_E2E_BASE_URL ?? `http://127.0.0.1:${process.env.T12_E2E_WEB_PORT ?? 4173}`;
const SESSION_SECRET = process.env.T12_E2E_SESSION_SECRET ?? 'test-session-t12';

function resolveMerchantId(): string {
  const override = process.env.T12_E2E_MERCHANT_ID?.trim();
  if (override) {
    return override;
  }
  for (const file of [
    path.resolve(process.cwd(), 'apps/miniapp/e2e/.merchant-id'),
    path.resolve(process.cwd(), '.merchant-id'),
  ]) {
    try {
      const value = readFileSync(file, 'utf8').trim();
      if (value) {
        return value;
      }
    } catch {
      // 尝试下一个候选路径
    }
  }
  throw new Error('未找到 TEST_MERCHANT 商户 ID，请通过 Playwright globalSetup 运行或设置 T12_E2E_MERCHANT_ID');
}

const MERCHANT_ID = resolveMerchantId();
const MAIN_SESSION_ID = '01JT12MAINSESS000000000000';
const MAIN_SLOT_ID = '01JT12SLOTMAIN100000000000';
const MAIN_MENU_ITEM_ID = '01JT12MENUMAIN100000000000';

const MERCHANT_USERNAME = process.env.T12_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.T12_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';
const OTHER_MERCHANT_USERNAME = process.env.I74_OTHER_MERCHANT_USERNAME ?? 'TEST_other_merchant_owner';
const OTHER_MERCHANT_PASSWORD = process.env.I74_OTHER_MERCHANT_PASSWORD ?? 'TEST_Customer#Passw0rd';
const CUSTOMER_USERNAME = process.env.T12_CUSTOMER_USERNAME ?? 'TEST_customer';
const CUSTOMER_PASSWORD = process.env.T12_CUSTOMER_PASSWORD ?? 'TEST_Customer#Passw0rd';

interface LoginPayload {
  access_token: string;
}

interface BookingPayload {
  id: string;
  booking_no: string;
  status: string;
  deposit_amount_fen?: number;
  items_amount_fen?: number;
  payable_amount_fen?: number;
  redeemed_at?: string | null;
}

interface CreateBookingResponse {
  booking: BookingPayload;
  payment: { payment_id?: string; status?: string };
}

interface RedeemTokenPayload {
  redeem_token: string;
  expires_at: string;
  qr_payload?: string;
}

interface BookingDetailPayload {
  booking: BookingPayload;
  redemption?: { id?: string; redeemed_at?: string; redeemed_by?: string } | null;
}

let apiCtx: APIRequestContext;
let merchantToken = '';
let customerToken = '';

function auth(token: string): Record<string, string> {
  return { Authorization: `Bearer ${token}` };
}

async function expectOk<T>(response: APIResponse, label: string): Promise<T> {
  const text = await response.text();
  if (!response.ok()) {
    throw new Error(`${label} 失败（HTTP ${response.status()}）：${text}`);
  }
  return JSON.parse(text) as T;
}

async function apiLogin(username: string, password: string): Promise<string> {
  const response = await apiCtx.post('/v1/auth/login', {
    data: { provider: 'password', username, password },
  });
  const payload = await expectOk<LoginPayload>(response, `登录 ${username}`);
  expect(payload.access_token).toBeTruthy();
  return payload.access_token;
}

async function createBookingApi(
  opts: { remark: string; pay?: boolean },
): Promise<CreateBookingResponse> {
  const runKey = `i74-185-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const response = await apiCtx.post('/v1/bookings', {
    headers: { ...auth(customerToken), 'Idempotency-Key': runKey },
    data: {
      session_id: MAIN_SESSION_ID,
      slot_id: MAIN_SLOT_ID,
      party_size: 2,
      contact_name: 'TEST_I74_185顾客',
      contact_phone: '13800001234',
      remark: opts.remark,
      items: [{ session_menu_item_id: MAIN_MENU_ITEM_ID, qty: 1 }],
      idempotency_key: runKey,
    },
  });
  const created = await expectOk<CreateBookingResponse>(response, 'API 创建预订');
  expect(created.payment.payment_id).toBeTruthy();
  if (opts.pay !== false) {
    const paidResponse = await apiCtx.post(`/v1/payments/${created.payment.payment_id}/mock-confirm`, {
      headers: auth(customerToken),
    });
    const payment = await expectOk<{ status: string }>(paidResponse, 'API Mock 支付确认');
    expect(payment.status).toBe('paid');
    created.booking.status = 'paid';
  }
  return created;
}

async function createPaidBookingApi(remark: string): Promise<BookingPayload> {
  const created = await createBookingApi({ remark });
  return created.booking;
}

async function confirmOrderApi(bookingId: string): Promise<BookingPayload> {
  const response = await apiCtx.post(`/v1/merchant/orders/${bookingId}/confirm`, {
    headers: auth(merchantToken),
  });
  return expectOk<BookingPayload>(response, '商户确认订单');
}

async function fetchRedeemTokenApi(bookingId: string): Promise<RedeemTokenPayload> {
  const response = await apiCtx.post(`/v1/bookings/${bookingId}/redeem-token`, {
    headers: auth(customerToken),
  });
  return expectOk<RedeemTokenPayload>(response, '生成核销凭证');
}

async function fetchCustomerBooking(bookingId: string): Promise<BookingDetailPayload> {
  const response = await apiCtx.get(`/v1/bookings/${bookingId}`, {
    headers: auth(customerToken),
  });
  return expectOk<BookingDetailPayload>(response, '查询顾客订单详情');
}

async function listMerchantOrders(status?: string): Promise<BookingPayload[]> {
  const query = new URLSearchParams({ page: '1', page_size: '100' });
  if (status) {
    query.set('status', status);
  }
  const response = await apiCtx.get(`/v1/merchant/orders?${query.toString()}`, {
    headers: auth(merchantToken),
  });
  const page = await expectOk<{ items?: BookingPayload[] }>(response, '查询商户订单');
  return page.items ?? [];
}

function tidAll(page: Page, testId: string): Locator {
  return page.getByTestId(testId).filter({ visible: true });
}

function tid(page: Page, testId: string): Locator {
  return tidAll(page, testId).last();
}

function landingPath(payload: string): string {
  const url = new URL(payload);
  return `${url.pathname}${url.search}`;
}

function tokenFromPayload(payload: string): string {
  const url = new URL(payload);
  expect(url.pathname).toBe('/pages/merchant/redeem-confirm/index');
  const token = url.searchParams.get('code');
  expect(token).toBeTruthy();
  return token!;
}

function signExpiredRedeemToken(bookingId: string): string {
  const payload = Buffer.from(
    JSON.stringify({ booking_id: bookingId, exp: Math.floor(Date.now() / 1000) - 60 }),
    'utf8',
  ).toString('base64url');
  const sig = createHmac('sha256', SESSION_SECRET).update(payload).digest('hex');
  return `${payload}.${sig}`;
}

async function loginCustomerViaUi(page: Page): Promise<void> {
  await page.goto('/pages/customer/home/index?login=1');
  await expect(tid(page, 'login-panel')).toBeVisible();
  await tid(page, 'login-username').fill(CUSTOMER_USERNAME);
  await tid(page, 'login-password').fill(CUSTOMER_PASSWORD);
  await tid(page, 'login-submit').click();
  await expect(tid(page, 'home-member')).toBeVisible();
}

async function loginMerchantViaUi(page: Page, username = MERCHANT_USERNAME, password = MERCHANT_PASSWORD): Promise<void> {
  await expect(tid(page, 'login-panel')).toBeVisible();
  await tid(page, 'login-username').fill(username);
  await tid(page, 'login-password').fill(password);
  await tid(page, 'login-submit').click();
}

async function capture(page: Page, name: string): Promise<void> {
  const dir = process.env.I74_185_SCREENSHOT_DIR;
  if (!dir) {
    return;
  }
  mkdirSync(dir, { recursive: true });
  const viewport = page.viewportSize() ?? { width: 390, height: 844 };
  // H5 页面在 .taro_page_show 内部滚动；截图时临时拉高视口以展示完整页面，
  // 让固定底栏自然落在页面底部，截图后恢复原视口，避免影响后续交互。
  const contentHeight = await page.evaluate(() => {
    const activePage = document.querySelector<HTMLElement>('.taro_page_show');
    return Math.max(
      844,
      activePage?.scrollHeight ?? 0,
      document.documentElement.scrollHeight,
      document.body.scrollHeight,
    );
  });
  const tallHeight = Math.min(contentHeight, 6000);
  try {
    if (tallHeight > viewport.height) {
      await page.setViewportSize({ width: viewport.width, height: tallHeight });
      await page.waitForTimeout(180);
    }
    await page.screenshot({ path: path.join(dir, `${name}.png`), fullPage: true });
  } finally {
    if (tallHeight > viewport.height) {
      await page.setViewportSize(viewport);
      await page.waitForTimeout(80);
      await page.evaluate(() => {
        const activePage = document.querySelector<HTMLElement>('.taro_page_show');
        if (activePage) {
          activePage.scrollTop = 0;
        }
        window.scrollTo(0, 0);
      });
    }
  }
}

async function newMobileContext(browser: Browser) {
  return browser.newContext({
    baseURL: WEB_BASE,
    viewport: { width: 390, height: 844 },
    deviceScaleFactor: 2,
    isMobile: true,
    hasTouch: true,
  });
}

async function openLandingUnauthenticated(page: Page, payload: string): Promise<void> {
  await page.goto(landingPath(payload));
  await expect(tid(page, 'login-panel')).toBeVisible();
  const loginUrl = new URL(page.url());
  expect(loginUrl.pathname).toBe('/pages/merchant/login/index');
  const redirect = loginUrl.searchParams.get('redirect') ?? '';
  const savedPath = landingPath(payload);
  expect(redirect).toContain('/pages/merchant/redeem-confirm/index?code=');
  expect(redirect).toContain(savedPath.split('?code=')[1] ?? '');
  await expect(tid(page, 'merchant-login-redeem-context')).toContainText('订单核销确认');
  await expect(tid(page, 'merchant-login-redeem-context')).toContainText('登录后会自动回到刚才的订单');
}

test.beforeAll(async () => {
  apiCtx = await playwrightRequest.newContext({ baseURL: API_BASE });
  merchantToken = await apiLogin(MERCHANT_USERNAME, MERCHANT_PASSWORD);
  customerToken = await apiLogin(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);

  // 试点白名单：创建分享卡并由顾客解析，将该顾客加入分享卡入口白名单，确保可正常下单。
  const cardResponse = await apiCtx.post('/v1/merchant/share-cards', {
    headers: auth(merchantToken),
    data: { merchant_id: MERCHANT_ID, session_id: MAIN_SESSION_ID, channel: 'miniapp' },
  });
  const card = await expectOk<{ token: string }>(cardResponse, '创建分享卡');
  const resolveResponse = await apiCtx.post(`/v1/share-cards/${card.token}/resolve`, {
    headers: auth(customerToken),
    data: {},
  });
  const resolved = await expectOk<{ valid?: boolean }>(resolveResponse, '解析分享卡');
  expect(resolved.valid).toBe(true);
});

test.afterAll(async () => {
  await apiCtx?.dispose();
});

test('paid 待接单：支付成功立即出码 → 扫码落地未登录 → 登录保留 code 回跳 → 核对并显式确认接单核销 → 双方同步且重复扫码提示已核销', async ({
  page,
  browser,
}) => {
  await loginCustomerViaUi(page);
  // 首页设计对比：进入已登录顾客视角的商户专属主页（真实 TEST_MERCHANT 数据）
  await page.goto(`/pages/customer/home/index?merchant_id=${encodeURIComponent(MERCHANT_ID)}`);
  await expect(tid(page, 'merchant-home')).toBeVisible();
  await expect(tid(page, 'merchant-card')).toBeVisible();
  await capture(page, 'c-home');

  await page.goto(
    `/pages/customer/booking/index?${new URLSearchParams({
      merchant_id: MERCHANT_ID,
      session_id: MAIN_SESSION_ID,
    }).toString()}`,
  );
  await expect(tid(page, 'booking-session-info')).toBeVisible();
  const slot = page.locator(`[data-testid="slot-option"][data-slot-id="${MAIN_SLOT_ID}"]`);
  await expect(slot).toHaveAttribute('data-disabled', 'false');
  await slot.click();
  const dish = page.locator(`[data-testid="dish-item"][data-dish-id="${MAIN_MENU_ITEM_ID}"]`);
  await dish.getByTestId('dish-add').click();
  await tid(page, 'contact-name-input').fill('I74测试顾客');
  await tid(page, 'contact-phone-input').fill('13800001234');
  await tid(page, 'remark-input').fill('TEST_I74_185_支付即出码');
  await capture(page, 'c-booking');
  await tid(page, 'booking-next').click();
  await expect(tid(page, 'booking-rules-step')).toBeVisible();
  await tid(page, 'booking-submit').click();
  await expect(tid(page, 'payment-step')).toBeVisible();
  await expect(tid(page, 'payment-amount')).toContainText('17.60 元');
  await tid(page, 'mock-pay-confirm').click();

  // 服务端确认支付成功即出码：paid 待接单页面立即展示真实二维码（非占位、非假码）
  await expect(tid(page, 'booking-success')).toBeVisible();
  await expect(tid(page, 'booking-paid-hint')).toContainText('待商户接单');
  await expect(tid(page, 'booking-paid-hint')).toContainText('核销码已可出示');
  const successCard = tid(page, 'booking-redeem-code');
  await expect(successCard).toBeVisible();
  await expect(successCard.getByTestId('booking-redeem-qr-image')).toBeVisible();
  const qrValue = await successCard.getByTestId('booking-redeem-qr').getAttribute('data-qr-value');
  expect(qrValue).toBeTruthy();
  expect(qrValue).toContain('/pages/merchant/redeem-confirm/index?code=');
  const token = tokenFromPayload(qrValue!);
  expect(token).toMatch(/^[A-Za-z0-9_-]+\.[0-9a-f]{64}$/);
  expect(token.length).toBeGreaterThan(80);
  await expect(successCard.getByTestId('redeem-qr-payload')).toContainText(qrValue!);
  await expect(tid(page, 'booking-success')).toContainText('订金已支付');
  await expect(tid(page, 'booking-page')).toContainText('已付预订订金');
  await expect(tid(page, 'booking-page')).toContainText('17.60 元');
  await expect(tid(page, 'booking-page')).toContainText('到店另付余款');
  await expect(tid(page, 'booking-page')).toContainText('70.40 元');
  await capture(page, 'c-success-qr');

  const bookingNo = (await tid(page, 'booking-success-no').innerText()).replace('订单号：', '').trim();
  const bookings = await (async () => {
    const response = await apiCtx.get('/v1/bookings?page=1&page_size=100', { headers: auth(customerToken) });
    const data = await expectOk<{ items?: BookingPayload[] }>(response, '查询顾客订单');
    return data.items ?? [];
  })();
  const booking = bookings.find((item) => item.booking_no === bookingNo);
  expect(booking).toBeTruthy();
  expect(booking!.status).toBe('paid');

  // 顾客端详情：待接单也可出示核销码
  await tid(page, 'view-order-detail').click();
  await expect(tid(page, 'booking-detail')).toBeVisible();
  await expect(tid(page, 'booking-status')).toContainText('已支付');
  await expect(tid(page, 'paid-wait-confirm-hint')).toContainText('待商户接单');
  await expect(tid(page, 'redeem-code-button')).toBeVisible();

  // 模拟微信扫码：打开服务端 qr_payload 指向的 H5 落地页（新会话，未登录商户）
  const scanContext = await newMobileContext(browser);
  const scanPage = await scanContext.newPage();
  try {
    await openLandingUnauthenticated(scanPage, qrValue!);
    await loginMerchantViaUi(scanPage);

    // 登录成功回跳到原核销确认页，并完整保留 code
    await expect(tid(scanPage, 'redeem-confirm-page')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-result')).toBeVisible();
    const confirmUrl = new URL(scanPage.url());
    expect(confirmUrl.pathname).toBe('/pages/merchant/redeem-confirm/index');
    expect(confirmUrl.searchParams.get('code')).toBe(token);

    // 查询只核对，不自动接单/核销
    await expect(tid(scanPage, 'redeem-confirm-requires-order')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-check-status')).toContainText('需先确认接单');
    await expect(tid(scanPage, 'redeem-confirm-submit')).toContainText('确认接单并核销');
    await expect(tid(scanPage, 'redeem-confirm-success')).toHaveCount(0);
    expect((await fetchCustomerBooking(booking!.id)).booking.status).toBe('paid');
    await capture(scanPage, 'm-scan-confirm-paid');

    await tid(scanPage, 'redeem-confirm-submit').click();
    await expect(tid(scanPage, 'redeem-confirm-success')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-success-notice')).toContainText(bookingNo);
    await expect(tid(scanPage, 'redeem-confirm-success-method')).toContainText('确认接单并核销');

    const redeemed = await fetchCustomerBooking(booking!.id);
    expect(redeemed.booking.status).toBe('redeemed');
    expect(redeemed.redemption?.id).toBeTruthy();
    const merchantOrders = await listMerchantOrders('redeemed');
    expect(merchantOrders.find((item) => item.id === booking!.id)?.status).toBe('redeemed');
    await capture(scanPage, 'm-scan-success');

    // 商户订单列表同步展示已核销
    await scanPage.goto('/pages/merchant/orders/index');
    await expect(tid(scanPage, 'merchant-orders-page')).toBeVisible();
    await expect(scanPage.locator(`[data-testid="order-${booking!.id}"]`).filter({ visible: true }).last()).toContainText(
      '已核销',
    );

    // 顾客端订单详情同步展示已核销，且不再提供出示核销码
    await page.goto(`/pages/customer/bookings/index?booking_id=${booking!.id}`);
    await expect(tid(page, 'booking-detail')).toBeVisible();
    await expect(tid(page, 'booking-status')).toContainText('已核销');
    await expect(tid(page, 'redeem-code-button')).toHaveCount(0);

    // 重复扫码：打开同一落地页应提示已核销，不出现确认核销入口
    await scanPage.goto(landingPath(qrValue!));
    await expect(tid(scanPage, 'redeem-confirm-redeemed')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-redeemed-notice')).toContainText('不可重复核销');
    await expect(tid(scanPage, 'redeem-confirm-submit')).toHaveCount(0);
  } finally {
    await scanContext.close();
  }
});

test('confirmed 已确认：扫码落地 → 登录回跳 → 核对后点击确认核销（不重复接单）', async ({
  browser,
}) => {
  const booking = await createPaidBookingApi('TEST_I74_185_已确认订单');
  await confirmOrderApi(booking.id);
  const tokenPayload = await fetchRedeemTokenApi(booking.id);
  const payload = tokenPayload.qr_payload ?? '';
  expect(payload).toContain('/pages/merchant/redeem-confirm/index?code=');
  const token = tokenFromPayload(payload);
  expect(token).toBe(tokenPayload.redeem_token);

  const scanContext = await newMobileContext(browser);
  const scanPage = await scanContext.newPage();
  try {
    await openLandingUnauthenticated(scanPage, payload);
    await loginMerchantViaUi(scanPage);
    await expect(tid(scanPage, 'redeem-confirm-result')).toBeVisible();
    expect(new URL(scanPage.url()).searchParams.get('code')).toBe(token);

    await expect(tid(scanPage, 'redeem-confirm-status')).toContainText('已确认');
    await expect(tid(scanPage, 'redeem-confirm-requires-order')).toHaveCount(0);
    await expect(tid(scanPage, 'redeem-confirm-submit')).toContainText('确认核销');
    await expect(tid(scanPage, 'redeem-confirm-deposit')).toContainText('17.60 元');
    await expect(tid(scanPage, 'redeem-confirm-balance')).toContainText('70.40 元');
    await expect(tid(scanPage, 'redeem-confirm-total')).toContainText('88.00 元');
    await expect(tid(scanPage, 'redeem-confirm-check-status')).toContainText('订单已接单，可确认核销');
    expect((await fetchCustomerBooking(booking.id)).booking.status).toBe('confirmed');

    await tid(scanPage, 'redeem-confirm-submit').click();
    await expect(tid(scanPage, 'redeem-confirm-success')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-success-method')).toContainText('扫码确认核销');
    const detail = await fetchCustomerBooking(booking.id);
    expect(detail.booking.status).toBe('redeemed');
    expect(detail.redemption?.id).toBeTruthy();

    await scanPage.goto(landingPath(payload));
    await expect(tid(scanPage, 'redeem-confirm-redeemed')).toBeVisible();
    await expect(tid(scanPage, 'redeem-confirm-submit')).toHaveCount(0);
  } finally {
    await scanContext.close();
  }
});

test('手工备用入口：输入完整核销凭证；paid 直接核销被拒绝并引导确认页，confirmed 正常核销，重复提交提示已核销', async ({
  page,
}) => {
  await page.goto('/pages/merchant/login/index');
  await loginMerchantViaUi(page);
  await expect(tid(page, 'merchant-workbench')).toBeVisible();
  await tid(page, 'dashboard-scan-panel').waitFor();
  await capture(page, 'm-dashboard');

  // paid 待接单：手工查单可提示待接单并跳转确认页；直接核销被拒且不会自动接单
  const paidBooking = await createPaidBookingApi('TEST_I74_185_手工待接单');
  const paidToken = (await fetchRedeemTokenApi(paidBooking.id)).redeem_token;
  expect(paidToken.length).toBeGreaterThan(100);

  await page.goto('/pages/merchant/redeem/index');
  await expect(tid(page, 'merchant-redeem-page')).toBeVisible();
  await tid(page, 'redeem-code-input').fill(paidToken);
  await expect(tid(page, 'redeem-code-input')).toHaveValue(paidToken);
  await tid(page, 'redeem-lookup').click();
  await expect(tid(page, 'redeem-lookup-card')).toBeVisible();
  await expect(tid(page, 'redeem-lookup-can-redeem')).toContainText('不可核销');
  await expect(tid(page, 'redeem-lookup-paid-guidance')).toBeVisible();
  await expect(tid(page, 'redeem-lookup-confirm-link')).toBeVisible();
  await capture(page, 'm-manual');

  await tid(page, 'redeem-submit').click();
  await expect(tid(page, 'redeem-error')).toContainText('尚未确认接单');
  await expect(tid(page, 'redeem-error-confirm-link')).toBeVisible();
  expect((await fetchCustomerBooking(paidBooking.id)).booking.status).toBe('paid');

  await tid(page, 'redeem-error-confirm-link').click();
  await expect(tid(page, 'redeem-confirm-page')).toBeVisible();
  await expect(tid(page, 'redeem-confirm-requires-order')).toBeVisible();
  expect(new URL(page.url()).searchParams.get('code')).toBe(paidToken);

  // confirmed：手工输入完整凭证正常核销，再次提交提示已核销
  const confirmedBooking = await createPaidBookingApi('TEST_I74_185_手工已确认');
  await confirmOrderApi(confirmedBooking.id);
  const confirmedToken = (await fetchRedeemTokenApi(confirmedBooking.id)).redeem_token;

  await page.goto('/pages/merchant/redeem/index');
  await expect(tid(page, 'merchant-redeem-page')).toBeVisible();
  await tid(page, 'redeem-code-input').fill(confirmedToken);
  await expect(tid(page, 'redeem-code-input')).toHaveValue(confirmedToken);
  await tid(page, 'redeem-lookup').click();
  await expect(tid(page, 'redeem-lookup-can-redeem')).toContainText('可核销');
  await tid(page, 'redeem-submit').click();
  await expect(tid(page, 'redeem-success-card')).toBeVisible();
  await expect(tid(page, 'redeem-success-notice')).toContainText(confirmedBooking.booking_no);

  await tid(page, 'redeem-submit').click();
  await expect(tid(page, 'redeem-duplicate-notice')).toContainText('不可重复核销');
  expect((await fetchCustomerBooking(confirmedBooking.id)).booking.status).toBe('redeemed');
});

test('异常与拦截：过期/非法凭证、未支付、取消退款、无商户角色、错商户均清晰提示且不展示核销提交', async ({
  page,
  browser,
}) => {
  // 1) 过期凭证（使用同一测试会话密钥签发过期 token，验证服务端 TTL 校验与页面提示）
  const expiredBooking = await createPaidBookingApi('TEST_I74_185_过期凭证');
  const expiredToken = signExpiredRedeemToken(expiredBooking.id);
  await page.goto('/pages/merchant/login/index');
  await loginMerchantViaUi(page);
  await expect(tid(page, 'merchant-workbench')).toBeVisible();

  await page.goto(`/pages/merchant/redeem-confirm/index?code=${encodeURIComponent(expiredToken)}`);
  await expect(tid(page, 'redeem-confirm-error')).toContainText('核销凭证已过期');
  await expect(tid(page, 'redeem-confirm-error')).toContainText('GONE');
  await expect(tid(page, 'redeem-confirm-submit')).toHaveCount(0);
  expect((await fetchCustomerBooking(expiredBooking.id)).booking.status).toBe('paid');

  // 2) 非法签名凭证
  await page.goto('/pages/merchant/redeem-confirm/index?code=abc.def');
  await expect(tid(page, 'redeem-confirm-error')).toContainText('核销凭证签名非法');
  await expect(tid(page, 'redeem-confirm-submit')).toHaveCount(0);

  // 3) 未支付订单（按订单号查询）
  const unpaid = await createBookingApi({ remark: 'TEST_I74_185_未支付', pay: false });
  expect(unpaid.booking.status ?? 'pending_payment').toBe('pending_payment');
  await page.goto(`/pages/merchant/redeem-confirm/index?code=${encodeURIComponent(unpaid.booking.booking_no)}`);
  await expect(tid(page, 'redeem-confirm-blocked')).toContainText('订单未支付');
  await expect(tid(page, 'redeem-confirm-submit')).toHaveCount(0);

  // 4) 支付后取消/退款中：凭证仍有效但订单不可核销
  const cancelBooking = await createPaidBookingApi('TEST_I74_185_取消退款');
  const cancelToken = (await fetchRedeemTokenApi(cancelBooking.id)).redeem_token;
  const cancelResponse = await apiCtx.post(`/v1/bookings/${cancelBooking.id}/cancel`, {
    headers: auth(customerToken),
    data: { reason: 'TEST_I74_185_模拟取消退款' },
  });
  const cancelled = await expectOk<{ booking: BookingPayload }>(cancelResponse, '顾客取消订单');
  expect(['cancelled', 'refund_pending', 'refunded']).toContain(cancelled.booking.status);
  await page.goto(`/pages/merchant/redeem-confirm/index?code=${encodeURIComponent(cancelToken)}`);
  await expect(tid(page, 'redeem-confirm-blocked')).toContainText(/退款|取消/);
  await expect(tid(page, 'redeem-confirm-submit')).toHaveCount(0);
  expect((await fetchCustomerBooking(cancelBooking.id)).booking.status).not.toBe('redeemed');

  // 5) 已登录但无商户角色：不展示核销确认内容
  const customerContext = await newMobileContext(browser);
  const customerPage = await customerContext.newPage();
  try {
    await loginCustomerViaUi(customerPage);
    await customerPage.goto(`/pages/merchant/redeem-confirm/index?code=${encodeURIComponent(cancelToken)}`);
    await expect(tid(customerPage, 'merchant-apply-notice')).toBeVisible();
    await expect(tid(customerPage, 'redeem-confirm-submit')).toHaveCount(0);
  } finally {
    await customerContext.close();
  }

  // 6) 错商户：另一商户 owner 打开 TEST_MERCHANT 订单，服务端 404 不泄露订单信息
  const otherContext = await newMobileContext(browser);
  const otherPage = await otherContext.newPage();
  try {
    await otherPage.goto('/pages/merchant/login/index');
    await loginMerchantViaUi(otherPage, OTHER_MERCHANT_USERNAME, OTHER_MERCHANT_PASSWORD);
    await expect(tid(otherPage, 'merchant-workbench')).toBeVisible();
    await otherPage.goto(`/pages/merchant/redeem-confirm/index?code=${encodeURIComponent(cancelToken)}`);
    await expect(tid(otherPage, 'redeem-confirm-error')).toContainText('订单不存在或不属于当前商户');
    await expect(tid(otherPage, 'redeem-confirm-error')).toContainText('NOT_FOUND');
    await expect(tid(otherPage, 'redeem-confirm-submit')).toHaveCount(0);
    expect((await fetchCustomerBooking(cancelBooking.id)).booking.status).not.toBe('redeemed');
  } finally {
    await otherContext.close();
  }
});
