import { mkdirSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { expect, request as playwrightRequest, test, type APIRequestContext, type APIResponse, type Locator, type Page } from '@playwright/test';
import { loadE2eAuthTokens, applyAuthSession } from './auth-tokens';

/**
 * T12 顾客端全流程 Playwright E2E（H5 构建产物 + 真实 Go API + MySQL 隔离测试库）。
 *
 * 前置由 global-setup.mjs 完成：导入 t12-customer-flow.sql、从数据库解析 TEST_MERCHANT 商户 ID
 * （T12_E2E_MERCHANT_ID 可覆盖）、启动 Go API、托管 dist/h5 并代理 /api。
 * 覆盖：分享卡落地未登录浏览与登录引导 → 规则确认/支付/订单/核销/评价全链路 → 地点变更通知确认知悉/申请退款
 *      → SLOT_FULL / STOCK_INSUFFICIENT 错误提示 → 共创提议提交/投票/评论/分享卡。
 */

test.describe.configure({ mode: 'serial' });

const API_BASE =
  process.env.T12_E2E_API_TARGET ?? `http://127.0.0.1:${process.env.T12_E2E_API_PORT ?? 18086}`;

function resolveMerchantId(): string {
  const override = process.env.T12_E2E_MERCHANT_ID?.trim();
  if (override) {
    return override;
  }
  const candidates = [
    path.resolve(process.cwd(), 'apps/miniapp/e2e/.merchant-id'),
    path.resolve(process.cwd(), '.merchant-id'),
  ];
  for (const file of candidates) {
    try {
      const value = readFileSync(file, 'utf8').trim();
      if (value) {
        return value;
      }
    } catch {
      // 尝试下一个候选路径
    }
  }
  throw new Error(
    '未找到 TEST_MERCHANT 商户 ID：请通过 Playwright globalSetup 运行（自动查询并写入 apps/miniapp/e2e/.merchant-id），或设置 T12_E2E_MERCHANT_ID',
  );
}

const MERCHANT_ID = resolveMerchantId();
const MAIN_SESSION_ID = '01JT12MAINSESS000000000000';
const CHANGE_SESSION_ID = '01JT12CHGSESS0000000000000';
const MAIN_SLOT_ID = '01JT12SLOTMAIN100000000000';
const MAIN_FULL_SLOT_ID = '01JT12SLOTMAINFULL00000000';
const MAIN_RACE_SLOT_1 = '01JT12SLOTMAINRACE10000000';
const MAIN_RACE_SLOT_2 = '01JT12SLOTMAINRACE20000000';
const CHANGE_SLOT_ID = '01JT12SLOTCHG1000000000000';
const MAIN_MENU_ITEM_ID = '01JT12MENUMAIN100000000000';
const MAIN_SOLD_OUT_ITEM_ID = '01JT12MENUMAIN200000000000';
const MAIN_LIMITED_ITEM_ID = '01JT12MENUMAIN300000000000';
const CHANGE_MENU_ITEM_ID = '01JT12MENUCHG1000000000000';

const MAIN_REFUND_TEXT = 'TEST_开席前通过小程序通知商户取消并通知到商户的，全额退还订金。';
const MAIN_MISSED_TEXT = 'TEST_开席后未到店（爽约）的，订金不予退还。';
const CHANGE_REFUND_TEXT = 'TEST_变更场规则：开席前通知取消全额退还订金。';
const CHANGE_MISSED_TEXT = 'TEST_变更场规则：爽约订金不予退还。';

const CUSTOMER_USERNAME = process.env.T12_CUSTOMER_USERNAME ?? 'TEST_customer';
const CUSTOMER_PASSWORD = process.env.T12_CUSTOMER_PASSWORD ?? 'TEST_Customer#Passw0rd';

interface BookingPayload {
  id: string;
  booking_no: string;
  status: string;
  rule_snapshot?: {
    deposit_ratio_bp?: number;
    cancel_cutoff_hours?: number;
    refund_policy_text?: string;
    missed_policy_text?: string;
    rule_version?: string;
  } | null;
}

interface CreateBookingResponse {
  booking: BookingPayload;
  payment: { payment_id?: string; provider?: string; amount_fen?: number; status?: string };
}

interface ReviewPage {
  items?: Array<{ booking_id?: string; rating?: number; content?: string }>;
}

let apiCtx: APIRequestContext;
let merchantToken = '';
let customerToken = '';
let mainShareToken = '';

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

async function createPaidBookingApi(
  sessionId: string,
  slotId: string,
  menuItemId: string,
  remark: string,
): Promise<BookingPayload> {
  const key = `e2e-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
  const response = await apiCtx.post('/v1/bookings', {
    headers: { ...auth(customerToken), 'Idempotency-Key': key },
    data: {
      session_id: sessionId,
      slot_id: slotId,
      party_size: 2,
      contact_name: 'TEST_浏览器顾客',
      contact_phone: '13800001234',
      remark,
      items: [{ session_menu_item_id: menuItemId, qty: 1 }],
      idempotency_key: key,
    },
  });
  const created = await expectOk<CreateBookingResponse>(response, 'API 创建预订');
  expect(created.payment.payment_id).toBeTruthy();
  const paidResponse = await apiCtx.post(`/v1/payments/${created.payment.payment_id}/mock-confirm`, {
    headers: auth(customerToken),
  });
  const payment = await expectOk<{ status: string }>(paidResponse, 'API Mock 支付确认');
  expect(payment.status).toBe('paid');
  return created.booking;
}

async function merchantConfirmOrder(bookingId: string): Promise<void> {
  const response = await apiCtx.post(`/v1/merchant/orders/${bookingId}/confirm`, {
    headers: auth(merchantToken),
  });
  await expectOk<unknown>(response, '商户确认订单');
}

async function merchantRedeem(redeemToken: string): Promise<void> {
  const response = await apiCtx.post('/v1/merchant/redemptions', {
    headers: auth(merchantToken),
    data: { redeem_token: redeemToken },
  });
  await expectOk<unknown>(response, '商户核销');
}

async function merchantChangeSessionLocation(sessionId: string, address: string): Promise<void> {
  const response = await apiCtx.patch(`/v1/merchant/sessions/${sessionId}/location`, {
    headers: auth(merchantToken),
    data: { address, reason: 'TEST_浏览器 E2E 场地临时调整' },
  });
  const updated = await expectOk<{ address?: string }>(response, '商户变更场次地点');
  expect(updated.address).toBe(address);
}

async function listCustomerBookings(): Promise<BookingPayload[]> {
  const response = await apiCtx.get('/v1/bookings?page=1&page_size=50', {
    headers: auth(customerToken),
  });
  const page = await expectOk<{ items?: BookingPayload[] }>(response, '查询我的订单');
  return page.items ?? [];
}

async function listMerchantReviews(): Promise<ReviewPage> {
  const response = await apiCtx.get('/v1/merchant/reviews?page=1&page_size=100', {
    headers: auth(merchantToken),
  });
  return expectOk<ReviewPage>(response, '查询商户评价');
}

function expectMainRuleText(text: string): void {
  expect(text).toContain(MAIN_REFUND_TEXT);
  expect(text).toContain(MAIN_MISSED_TEXT);
  expect(text).toContain('规则版本：v1');
  expect(text).toContain('20%（2000 bp）');
  expect(text).toContain('不设开席前取消截止时间');
}

function expectChangeRuleText(text: string): void {
  expect(text).toContain(CHANGE_REFUND_TEXT);
  expect(text).toContain(CHANGE_MISSED_TEXT);
  expect(text).toContain('规则版本：v1');
  expect(text).toContain('30%（3000 bp）');
  expect(text).toContain('开席前 2 小时截止取消');
}

function bookingUrl(params: Record<string, string>): string {
  const query = new URLSearchParams(params).toString();
  return `/pages/customer/booking/index?${query}`;
}

// Taro H5 路由切换后旧页面仍保留在 DOM（display:none），按可见元素定位并取最新页面。
function tidAll(page: Page, testId: string): Locator {
  return page.getByTestId(testId).filter({ visible: true });
}

function tid(page: Page, testId: string): Locator {
  return tidAll(page, testId).last();
}

async function applyCustomerSession(page: Page): Promise<void> {
  await applyAuthSession(page, customerToken);
}

function tokenFromQrPayload(payload: string): string {
  if (payload.startsWith('dfredeem://')) {
    return payload.slice('dfredeem://'.length).split(/[/?#]/)[0] ?? '';
  }
  try {
    return new URL(payload).searchParams.get('code') ?? '';
  } catch {
    return '';
  }
}

async function openBookingPage(page: Page, params: Record<string, string>): Promise<void> {
  await page.goto(bookingUrl(params));
  await expect(tid(page, 'booking-session-info')).toBeVisible();
}

async function selectSlotAndDish(
  page: Page,
  slotId: string,
  dishId: string,
  remark: string,
): Promise<void> {
  const slot = page.locator(`[data-testid="slot-option"][data-slot-id="${slotId}"]`);
  await expect(slot).toBeVisible();
  await expect(slot).toHaveAttribute('data-disabled', 'false');
  await slot.click();

  const dish = page.locator(`[data-testid="dish-item"][data-dish-id="${dishId}"]`);
  await expect(dish).toBeVisible();
  await dish.getByTestId('dish-add').click();

  await tid(page, 'contact-name-input').fill('测试顾客');
  await tid(page, 'contact-phone-input').fill('13800001234');
  if (remark) {
    await tid(page, 'remark-input').fill(remark);
  }
}

test.beforeAll(async () => {
  apiCtx = await playwrightRequest.newContext({ baseURL: API_BASE });
  const cachedAuth = loadE2eAuthTokens();
  merchantToken = cachedAuth.merchant_owner;
  customerToken = cachedAuth.customer;
  expect(merchantToken).toBeTruthy();
  expect(customerToken).toBeTruthy();

  for (const sessionId of [MAIN_SESSION_ID, CHANGE_SESSION_ID]) {
    const cardResponse = await apiCtx.post('/v1/merchant/share-cards', {
      headers: auth(merchantToken),
      data: { merchant_id: MERCHANT_ID, session_id: sessionId, channel: 'miniapp' },
    });
    const card = await expectOk<{ token: string }>(cardResponse, '创建分享卡');
    expect(card.token).toBeTruthy();
    if (sessionId === MAIN_SESSION_ID) {
      mainShareToken = card.token;
    }
    // 携带顾客登录态解析分享卡：后端将顾客加入分享卡入口白名单
    const resolveResponse = await apiCtx.post(`/v1/share-cards/${card.token}/resolve`, {
      headers: auth(customerToken),
      data: {},
    });
    const resolved = await expectOk<{ valid?: boolean }>(resolveResponse, '解析分享卡');
    expect(resolved.valid).toBe(true);
  }
});

test.afterAll(async () => {
  await apiCtx?.dispose();
});

test('分享卡落地：未登录浏览商户主页并引导登录，登录后关注/分享/进入预约页（售罄与满时段禁用）', async ({ page }) => {
  await page.goto(`/pages/customer/home/index?share_token=${encodeURIComponent(mainShareToken)}`);

  await expect(tid(page, 'merchant-card')).toBeVisible();
  await expect(tid(page, 'merchant-name')).toHaveText('TEST_MERCHANT');
  await expect(tid(page, 'merchant-address')).toContainText('TEST_测试路 1 号');
  await expect(tid(page, 'session-card')).toContainText('TEST_主流程夜宵场');
  await expect(tid(page, 'sold-out-notice')).toBeVisible();
  expect(await tidAll(page, 'menu-preview-item').count()).toBeGreaterThanOrEqual(2);
  await expect(tid(page, 'merchant-login-guidance')).toContainText('登录');
  await expect(tid(page, 'share-card')).toBeVisible();
  expectMainRuleText((await tid(page, 'home-rule-snapshot').innerText()).replace(/\s+/g, ' '));

  // D6 回归：延迟登录页的今日数据请求，验证 today 返回时账户卡/登录面板不重挂载、已填输入保留
  let markTodayStarted: () => void = () => undefined;
  const todayStarted = new Promise<void>((resolve) => {
    markTodayStarted = resolve;
  });
  let releaseToday: () => void = () => undefined;
  let delayedTodayCount = 0;
  const todayPattern = '**/api/v1/merchants/*/today';
  await page.route(todayPattern, async (route) => {
    if (delayedTodayCount === 0) {
      delayedTodayCount = 1;
      const gate = new Promise<void>((resolve) => {
        releaseToday = resolve;
      });
      markTodayStarted();
      await gate;
    }
    await route.continue();
  });

  try {
    // 未登录点击预约：跳转到登录引导并保留分享上下文
    await tid(page, 'booking-entry').click();
    await expect(tid(page, 'login-panel')).toBeVisible();
    expect(page.url()).toContain('login=1');
    expect(page.url()).toContain(`share_token=${mainShareToken}`);

    // 确认登录页的 today 请求已发出但尚未返回，在此期间填写登录表单
    await todayStarted;
    await tid(page, 'login-username').fill(CUSTOMER_USERNAME);
    await tid(page, 'login-password').fill(CUSTOMER_PASSWORD);
    await expect(tid(page, 'login-username')).toHaveValue(CUSTOMER_USERNAME);
    await expect(tid(page, 'login-password')).toHaveValue(CUSTOMER_PASSWORD);

    // 放行延迟的 today 响应：首页切换到完整布局后，登录表单输入不得被清空
    releaseToday();
    await expect(tid(page, 'merchant-card')).toBeVisible();
    await expect(tid(page, 'login-panel')).toBeVisible();
    await expect(tid(page, 'login-username')).toHaveValue(CUSTOMER_USERNAME);
    await expect(tid(page, 'login-password')).toHaveValue(CUSTOMER_PASSWORD);
    // 记录延迟 today 返回后登录表单仍保留输入值的真实浏览器画面
    const screenshotDir = process.env.I74_185_SCREENSHOT_DIR;
    if (screenshotDir) {
      mkdirSync(screenshotDir, { recursive: true });
      await tid(page, 'login-panel').scrollIntoViewIfNeeded();
      await page.screenshot({ path: path.join(screenshotDir, 'c-login-delayed-today.png') });
    }
    await expect(tid(page, 'login-username')).toHaveValue(CUSTOMER_USERNAME);
    await expect(tid(page, 'login-password')).toHaveValue(CUSTOMER_PASSWORD);
    await page.unroute(todayPattern);
    await tid(page, 'login-submit').click();
  } finally {
    releaseToday();
    await page.unroute(todayPattern).catch(() => undefined);
  }
  // D1：商户上下文的顾客主页使用统一设计，账户能力归入主页账户卡，不再渲染旧会员/导航/门户/健康检查卡片
  await expect(tid(page, 'merchant-account')).toBeVisible();
  await expect(tid(page, 'merchant-card')).toBeVisible();
  await expect(tid(page, 'merchant-login-guidance')).toHaveCount(0);
  await expect(tidAll(page, 'home-member')).toHaveCount(0);
  await expect(tidAll(page, 'home-customer-nav')).toHaveCount(0);
  await expect(tidAll(page, 'home-merchant-section')).toHaveCount(0);
  await expect(page.getByText('服务连通性')).toHaveCount(0);
  await expect(tid(page, 'merchant-account-bookings')).toBeVisible();
  await expect(tid(page, 'merchant-account-ideas')).toBeVisible();
  await expect(tid(page, 'merchant-account-profile')).toBeVisible();

  // 关注/取消关注
  await expect(tid(page, 'follow-button')).toBeVisible();
  await tid(page, 'follow-button').click();
  await expect(tid(page, 'merchant-action-success')).toContainText(/已(取消)?关注商户/);

  // 分享卡：复制/展示含 share_token 的分享链接
  const shareLink = await tid(page, 'share-link').innerText();
  expect(shareLink).toContain(`share_token=${mainShareToken}`);
  await tid(page, 'share-action').click();
  await expect(tid(page, 'share-status')).toContainText('分享链接已准备');

  // 进入预约页：售罄菜品禁用、满时段禁用并提示
  await tid(page, 'booking-entry').click();
  await expect(tid(page, 'booking-session-info')).toBeVisible();
  expect(page.url()).toContain('/pages/customer/booking/index');
  expect(page.url()).toContain(`session_id=${MAIN_SESSION_ID}`);
  expect(page.url()).toContain(`share_token=${mainShareToken}`);

  const soldOutDish = page.locator(`[data-testid="dish-item"][data-dish-id="${MAIN_SOLD_OUT_ITEM_ID}"]`);
  await expect(soldOutDish.getByTestId('dish-sold-out')).toContainText('已售罄');
  await expect(soldOutDish.getByTestId('dish-add')).toHaveCount(0);

  const fullSlot = page.locator(`[data-testid="slot-option"][data-slot-id="${MAIN_FULL_SLOT_ID}"]`);
  await expect(fullSlot).toHaveAttribute('data-disabled', 'true');
  await expect(fullSlot).toHaveAttribute('data-slot-status', 'full');
  await expect(tid(page, 'slot-full-hint')).toBeVisible();
});

test('全链路：选时段/菜品 → 规则确认（rule_snapshot）→ Mock 支付 → 商户确认 → 核销码 → 商户核销 → 评价', async ({ page }) => {
  await applyCustomerSession(page);
  await openBookingPage(page, {
    merchant_id: MERCHANT_ID,
    session_id: MAIN_SESSION_ID,
    share_token: mainShareToken,
  });

  await selectSlotAndDish(page, MAIN_SLOT_ID, MAIN_MENU_ITEM_ID, 'TEST_E2E_全流程订单');
  await expect(tid(page, 'selection-total')).toContainText('88.00 元');
  await tid(page, 'booking-next').click();
  await expect(tid(page, 'booking-rules-step')).toBeVisible();
  await expect(tid(page, 'booking-items-amount')).toContainText('88.00 元');
  await expect(tid(page, 'booking-deposit-amount')).toContainText('17.60 元');
  await expect(tid(page, 'booking-balance-amount')).toContainText('70.40 元');

  const confirmRule = tid(page, 'rule-snapshot');
  await expect(confirmRule).toBeVisible();
  await expect(confirmRule.getByTestId('rule-deduction-note')).toContainText('抵扣');
  expectMainRuleText((await confirmRule.innerText()).replace(/\s+/g, ' '));

  await tid(page, 'booking-submit').click();
  await expect(tid(page, 'payment-step')).toBeVisible();
  await expect(tid(page, 'payment-provider')).toContainText('Mock 支付');
  await expect(tid(page, 'payment-amount')).toContainText('17.60 元');
  expectMainRuleText(
    (await tid(page, 'booking-order-rule-snapshot').innerText()).replace(/\s+/g, ' '),
  );

  await tid(page, 'mock-pay-confirm').click();
  await expect(tid(page, 'booking-success')).toBeVisible();
  await expect(tid(page, 'booking-paid-hint')).toContainText('待商户接单');
  await expect(tid(page, 'booking-paid-hint')).toContainText('核销码已可出示');
  const successQrCard = tid(page, 'booking-redeem-code');
  await expect(successQrCard).toBeVisible();
  await expect(successQrCard.getByTestId('booking-redeem-qr-image')).toBeVisible();
  const successQrPayload = await successQrCard.getByTestId('booking-redeem-qr').getAttribute('data-qr-value');
  expect(successQrPayload).toContain('/pages/merchant/redeem-confirm/index?code=');
  await expect(successQrCard.getByTestId('redeem-token')).toHaveCount(0);
  await expect(successQrCard.getByTestId('redeem-qr-payload')).toHaveCount(0);
  await expect(successQrCard.getByTestId('booking-redeem-code-backup-hint')).toContainText('订单号');
  const bookingNoText = await tid(page, 'booking-success-no').innerText();
  const bookingNo = bookingNoText.replace('订单号：', '').trim();
  expect(bookingNo.length).toBeGreaterThan(8);

  // 订单详情：rule_snapshot 与规则确认页一致
  const bookings = await listCustomerBookings();
  const booking = bookings.find((item) => item.booking_no === bookingNo);
  expect(booking).toBeTruthy();
  expect(booking!.rule_snapshot?.refund_policy_text).toBe(MAIN_REFUND_TEXT);
  expect(booking!.rule_snapshot?.missed_policy_text).toBe(MAIN_MISSED_TEXT);

  await tid(page, 'view-order-detail').click();
  await expect(tid(page, 'booking-detail')).toBeVisible();
  await expect(tid(page, 'booking-no')).toContainText(bookingNo);
  await expect(tid(page, 'booking-status')).toContainText('已支付');
  await expect(tid(page, 'paid-wait-confirm-hint')).toContainText('待商户接单');
  await expect(tid(page, 'paid-wait-confirm-hint')).toContainText('已可出示核销码');
  await expect(tid(page, 'redeem-code-button')).toBeVisible();
  const orderRule = tid(page, 'order-rule-snapshot');
  await expect(orderRule.getByTestId('rule-deduction-note')).toContainText('抵扣');
  expectMainRuleText((await orderRule.innerText()).replace(/\s+/g, ' '));

  // 商户确认后：顾客刷新详情并生成核销码
  await merchantConfirmOrder(booking!.id);
  await tid(page, 'refresh-booking-detail').click();
  await expect(tid(page, 'booking-status')).toContainText('已确认');
  await tid(page, 'redeem-code-button').click();
  await expect(tid(page, 'redeem-code')).toBeVisible();
  const detailQrPayload = await tid(page, 'redeem-qr').getAttribute('data-qr-value');
  expect(detailQrPayload).toContain('/pages/merchant/redeem-confirm/index?code=');
  const redeemToken = tokenFromQrPayload(detailQrPayload ?? '');
  expect(redeemToken.length).toBeGreaterThan(10);
  await expect(tid(page, 'redeem-token')).toHaveCount(0);
  await expect(tid(page, 'redeem-qr-payload')).toHaveCount(0);
  await expect(tid(page, 'redeem-code-backup-hint')).toContainText('订单号');

  // 商户核销后：订单变为已核销，进入评价页提交评价
  await merchantRedeem(redeemToken);
  await tid(page, 'refresh-booking-detail').click();
  await expect(tid(page, 'booking-status')).toContainText('已核销');
  await expect(tid(page, 'redemption-info')).toBeVisible();
  await tid(page, 'go-review').click();
  await expect(tid(page, 'review-form')).toBeVisible();

  await tid(page, 'rating-5').click();
  const reviewContent = `TEST_E2E_全流程评价_${Date.now()}`;
  await tid(page, 'review-content-input').fill(reviewContent);
  await tid(page, 'review-submit').click();
  await expect(tid(page, 'review-success')).toBeVisible();
  await expect(tid(page, 'review-submitted-notice')).toContainText('评价提交成功');
  await expect(tid(page, 'review-content-display')).toContainText(reviewContent);

  // 评价已落库（后端订单详情 review 字段当前恒为 null，经商户评价列表核验）
  const reviews = await listMerchantReviews();
  const savedReview = (reviews.items ?? []).find((item) => item.booking_id === booking!.id);
  expect(savedReview).toBeTruthy();
  expect(savedReview!.rating).toBe(5);
  expect(savedReview!.content).toBe(reviewContent);
});

test('地点变更通知：展示变更后地址与规则快照，可确认知悉；已自动退款时申请退款提示无需重复申请', async ({ page }) => {
  const bookingA = await createPaidBookingApi(
    CHANGE_SESSION_ID,
    CHANGE_SLOT_ID,
    CHANGE_MENU_ITEM_ID,
    'TEST_E2E_变更确认订单',
  );
  const bookingB = await createPaidBookingApi(
    CHANGE_SESSION_ID,
    CHANGE_SLOT_ID,
    CHANGE_MENU_ITEM_ID,
    'TEST_E2E_变更退款订单',
  );
  await merchantChangeSessionLocation(CHANGE_SESSION_ID, 'TEST_变更后地点 C 座');

  await applyCustomerSession(page);

  // 订单 A：展示地点变更通知与变更场规则快照，点击确认知悉
  await page.goto(`/pages/customer/bookings/index?booking_id=${bookingA.id}`);
  await expect(tid(page, 'booking-detail')).toBeVisible();
  const changeNoticeA = tid(page, 'change-notice');
  await expect(changeNoticeA).toBeVisible();
  await expect(changeNoticeA).toContainText('确认知悉');
  await expect(changeNoticeA).toContainText('申请退款');
  await expect(tid(page, 'change-notice-address')).toContainText('TEST_变更后地点 C 座');
  await expect(tid(page, 'booking-status')).toContainText('退款处理中');
  expectChangeRuleText((await tid(page, 'order-rule-snapshot').innerText()).replace(/\s+/g, ' '));
  await expect(tid(page, 'refund-item')).toHaveCount(1);

  await tid(page, 'acknowledge-change').click();
  await expect(tid(page, 'booking-action-success')).toContainText('已确认知悉变更');
  await expect(tid(page, 'change-notice')).toHaveCount(0);

  // 订单 B：点击申请退款，后端已自动发起退款时提示无需重复申请
  await page.goto(`/pages/customer/bookings/index?booking_id=${bookingB.id}`);
  await expect(tid(page, 'booking-detail')).toBeVisible();
  await expect(tid(page, 'change-notice')).toBeVisible();
  await expect(tid(page, 'booking-refunds')).toBeVisible();
  await tid(page, 'request-refund').click();
  await expect(tid(page, 'booking-action-info')).toContainText('无需重复申请');
  await expect(tid(page, 'refund-item')).toContainText('退款');
});

test('下单错误提示：时段被抢占 SLOT_FULL、库存被抢占 STOCK_INSUFFICIENT', async ({ page }) => {
  await applyCustomerSession(page);
  await openBookingPage(page, { merchant_id: MERCHANT_ID, session_id: MAIN_SESSION_ID });

  // 时段竞态
  await selectSlotAndDish(page, MAIN_RACE_SLOT_1, MAIN_MENU_ITEM_ID, 'TEST_E2E_时段竞态');
  await tid(page, 'booking-next').click();
  await expect(tid(page, 'booking-rules-step')).toBeVisible();
  await createPaidBookingApi(MAIN_SESSION_ID, MAIN_RACE_SLOT_1, MAIN_MENU_ITEM_ID, 'TEST_E2E_抢占时段');
  await tid(page, 'booking-submit').click();
  const slotNotice = tid(page, 'slot-full-notice');
  await expect(slotNotice).toContainText('该时段已满');
  await expect(slotNotice).toContainText('错误码：SLOT_FULL');
  await expect(tid(page, 'booking-back-from-error')).toBeVisible();

  // 库存竞态
  await openBookingPage(page, { merchant_id: MERCHANT_ID, session_id: MAIN_SESSION_ID });
  await selectSlotAndDish(page, MAIN_RACE_SLOT_2, MAIN_LIMITED_ITEM_ID, 'TEST_E2E_库存竞态');
  await tid(page, 'booking-next').click();
  await expect(tid(page, 'booking-rules-step')).toBeVisible();
  await createPaidBookingApi(MAIN_SESSION_ID, MAIN_SLOT_ID, MAIN_LIMITED_ITEM_ID, 'TEST_E2E_抢占库存');
  await tid(page, 'booking-submit').click();
  const stockNotice = tid(page, 'stock-insufficient-notice');
  await expect(stockNotice).toContainText('库存不足');
  await expect(stockNotice).toContainText('错误码：STOCK_INSUFFICIENT');
});

test('共创提议：提交提议、投票、评论并在列表展示计数与进度', async ({ page }) => {
  await applyCustomerSession(page);
  await page.goto(`/pages/customer/ideas/index?merchant_id=${MERCHANT_ID}`);
  await expect(tid(page, 'idea-create-form')).toBeVisible();

  const suffix = `${Date.now()}`;
  const title = `TEST_E2E_共创提议_${suffix}`;
  const comment = `TEST_E2E_评论_${suffix}`;
  await tid(page, 'idea-title-input').fill(title);
  await tid(page, 'idea-description-input').fill('TEST_E2E_希望增加低辣锅底与夜宵拼盘');
  await tid(page, 'idea-submit').click();
  await expect(tid(page, 'idea-action-success')).toContainText('提议已提交');

  const ideaItem = tidAll(page, 'idea-item').filter({ hasText: title }).last();
  await expect(ideaItem).toBeVisible();
  await ideaItem.getByTestId('idea-vote').click();
  await expect(ideaItem.getByTestId('idea-vote')).toContainText('已投票');
  await expect(ideaItem.getByTestId('idea-counts')).toContainText('票数：1');

  await ideaItem.getByTestId('idea-comments-toggle').click();
  await expect(ideaItem.getByTestId('idea-comment-panel')).toBeVisible();
  await ideaItem.getByTestId('idea-comment-input').fill(comment);
  await ideaItem.getByTestId('idea-comment-submit').click();
  await expect(ideaItem.getByTestId('idea-my-comment')).toContainText(comment);
  await expect(ideaItem.getByTestId('idea-counts')).toContainText('评论：1');
  await expect(ideaItem.getByTestId('idea-progress')).toContainText('已上架');
});
