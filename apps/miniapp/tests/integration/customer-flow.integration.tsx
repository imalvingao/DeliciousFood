import type { ReactElement } from 'react';
import { beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { ApiError, executeApiCall, type ApiCallResult, type components } from 'api-client';
import { AuthProvider } from '../../src/services/auth-context';
import { loginWithPassword } from '../../src/services/auth';
import { api, clearToken, getToken, setToken } from '../../src/services/api';
import { generateIdempotencyKey } from '../../src/config/customer-flow';
import {
  createBooking,
  fetchBookingDetail,
  fetchBookings,
  fetchMerchantToday,
  fetchPublicSession,
  mockConfirmPayment,
  resolveShareCard,
  submitBookingReview,
  type BookingDetail,
  type RuleSnapshot,
} from '../../src/services/customer';
import CustomerHome from '../../src/pages/customer/home/index';
import CustomerBookingPage from '../../src/pages/customer/booking/index';
import CustomerBookingsPage from '../../src/pages/customer/bookings/index';
import CustomerReviewPage from '../../src/pages/customer/review/index';
import CustomerIdeasPage from '../../src/pages/customer/ideas/index';
import { navigateTo, setClipboardData, setRouterParams } from '../mocks/taro';

/**
 * T12 真实后端集成测试（H5 运行时链路）：
 * 真实 Go API + MySQL 隔离测试库 deliciousfood_t12_test + 真实 api-client/fetch；
 * 仅替换 Taro 运行时（Storage/路由/导航）与 @tarojs/components 为 DOM 替身。
 *
 * 前置：
 *   1. 启动服务端（DATABASE_URL 指向 deliciousfood_t12_test，PAYMENT_PROVIDER=mock）；
 *   2. 执行 `go run ./cmd/seed --test`，并导入：
 *        tests/integration/fixtures/test-customer.sql
 *        tests/integration/fixtures/t12-customer-flow.sql（每次集成测试前重新导入以重置时间与竞态夹具）
 * 环境变量：
 *   MINIAPP_API_BASE_URL（默认 http://127.0.0.1:8080）
 *   T12_MERCHANT_USERNAME / T12_MERCHANT_PASSWORD / T12_CUSTOMER_USERNAME / T12_CUSTOMER_PASSWORD（可选覆盖）
 *   T12_MERCHANT_ID（可选覆盖；未设置时从商户登录响应 merchant_context.merchant_id 动态解析隔离种子 TEST_MERCHANT，
 *                   避免 seed --test 每次生成新 ULID 导致硬编码旧商户 ID）
 * 注意：登录接口按 IP 限流 10 次/分钟，本文件仅登录 2 次（商户 1 次 + 顾客 1 次）。
 */

function tokenFromQrPayload(payload: string | null): string {
  if (!payload) {
    return '';
  }
  if (payload.startsWith('dfredeem://')) {
    return payload.slice('dfredeem://'.length).split(/[/?#]/)[0] ?? '';
  }
  try {
    return new URL(payload).searchParams.get('code') ?? '';
  } catch {
    return '';
  }
}

let merchantId = '';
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

const MERCHANT_USERNAME = process.env.T12_MERCHANT_USERNAME ?? 'TEST_merchant_owner';
const MERCHANT_PASSWORD = process.env.T12_MERCHANT_PASSWORD ?? 'TEST_Merchant#Passw0rd';
const CUSTOMER_USERNAME = process.env.T12_CUSTOMER_USERNAME ?? 'TEST_customer';
const CUSTOMER_PASSWORD = process.env.T12_CUSTOMER_PASSWORD ?? 'TEST_Customer#Passw0rd';

type ShareCard = components['schemas']['ShareCard'];
type SessionResponse = components['schemas']['BusinessSession'];
type ReviewPage = components['schemas']['PageOfReview'];

let merchantToken = '';
let customerToken = '';
let mainShareToken = '';
let changeShareToken = '';

function renderInAuth(ui: ReactElement) {
  return render(<AuthProvider>{ui}</AuthProvider>);
}

async function expectApiError(promise: Promise<unknown>, status: number): Promise<ApiError> {
  try {
    await promise;
  } catch (caught) {
    expect(caught).toBeInstanceOf(ApiError);
    const error = caught as ApiError;
    expect(error.status).toBe(status);
    return error;
  }
  throw new Error(`期望请求失败（HTTP ${status}），但请求成功`);
}

async function runWithToken<T>(token: string, action: () => Promise<T>): Promise<T> {
  const previous = getToken();
  setToken(token);
  try {
    return await action();
  } finally {
    if (previous) {
      setToken(previous);
    } else {
      clearToken();
    }
  }
}

async function merchantCreateShareCard(sessionId: string): Promise<ShareCard> {
  return runWithToken(merchantToken, () =>
    executeApiCall(
      async () =>
        (await api.POST('/v1/merchant/share-cards', {
          body: { merchant_id: merchantId, session_id: sessionId, channel: 'miniapp' },
        })) as ApiCallResult<ShareCard>,
    ),
  );
}

async function merchantConfirmOrder(bookingId: string): Promise<void> {
  await runWithToken(merchantToken, () =>
    executeApiCall(
      async () =>
        (await api.POST('/v1/merchant/orders/{id}/confirm', {
          params: { path: { id: bookingId } },
        })) as ApiCallResult<unknown>,
    ),
  );
}

async function merchantRedeem(redeemToken: string): Promise<void> {
  await runWithToken(merchantToken, () =>
    executeApiCall(
      async () =>
        (await api.POST('/v1/merchant/redemptions', {
          body: { redeem_token: redeemToken },
        })) as ApiCallResult<unknown>,
    ),
  );
}

async function merchantListReviews(): Promise<ReviewPage> {
  return runWithToken(merchantToken, () =>
    executeApiCall(
      async () =>
        (await api.GET('/v1/merchant/reviews', {
          params: { query: { page: 1, page_size: 100 } },
        })) as ApiCallResult<ReviewPage>,
    ),
  );
}

async function merchantChangeSessionLocation(sessionId: string, address: string): Promise<SessionResponse> {
  return runWithToken(merchantToken, () =>
    executeApiCall(
      async () =>
        (await api.PATCH('/v1/merchant/sessions/{id}/location', {
          params: { path: { id: sessionId } },
          body: { address, reason: 'TEST_场地临时调整' },
        })) as ApiCallResult<SessionResponse>,
    ),
  );
}

async function createPaidBooking(sessionId: string, slotId: string, menuItemId: string): Promise<BookingDetail['booking']> {
  const key = generateIdempotencyKey('it');
  const created = await createBooking(
    {
      session_id: sessionId,
      slot_id: slotId,
      party_size: 2,
      contact_name: '测试顾客',
      contact_phone: '13800001234',
      remark: 'TEST_联调订单',
      items: [{ session_menu_item_id: menuItemId, qty: 1 }],
      idempotency_key: key,
    },
    key,
  );
  expect(created.payment.payment_id).toBeTruthy();
  const payment = await mockConfirmPayment(created.payment.payment_id);
  expect(payment.status).toBe('paid');
  return created.booking;
}

async function selectSlotAndDish(slotId: string, menuItemId: string, remark?: string): Promise<void> {
  await screen.findByTestId('booking-session-info');
  const slotOption = screen
    .getAllByTestId('slot-option')
    .find((node) => node.getAttribute('data-slot-id') === slotId);
  expect(slotOption).toBeTruthy();
  expect(slotOption!.getAttribute('data-disabled')).toBe('false');
  fireEvent.click(slotOption!);

  const dishItem = screen
    .getAllByTestId('dish-item')
    .find((node) => node.getAttribute('data-dish-id') === menuItemId);
  expect(dishItem).toBeTruthy();
  fireEvent.click(within(dishItem!).getByTestId('dish-add'));

  fireEvent.change(screen.getByTestId('contact-name-input'), { target: { value: '测试顾客' } });
  fireEvent.change(screen.getByTestId('contact-phone-input'), { target: { value: '13800001234' } });
  if (remark) {
    fireEvent.change(screen.getByTestId('remark-input'), { target: { value: remark } });
  }
}

function expectMainRuleText(text: string, snapshot?: RuleSnapshot | null): void {
  expect(snapshot).toBeTruthy();
  expect(snapshot!.refund_policy_text).toBe(MAIN_REFUND_TEXT);
  expect(snapshot!.missed_policy_text).toBe(MAIN_MISSED_TEXT);
  expect(text).toContain(MAIN_REFUND_TEXT);
  expect(text).toContain(MAIN_MISSED_TEXT);
  expect(text).toContain(`规则版本：${snapshot!.rule_version}`);
  expect(text).toContain('20%（2000 bp）');
  expect(text).toContain('不设开席前取消截止时间');
}

beforeAll(async () => {
  const merchantLogin = await loginWithPassword(MERCHANT_USERNAME, MERCHANT_PASSWORD);
  merchantToken = merchantLogin.access_token;
  expect(merchantToken).toBeTruthy();
  // 隔离测试库由 seed --test 每次生成新的商户 ULID：优先用环境参数，否则取当前登录商户的上下文，
  // 不改动服务端权限校验（仍由 /v1/merchant/share-cards 校验只能为当前商户生成分享卡）。
  const envMerchantId = process.env.T12_MERCHANT_ID?.trim() ?? '';
  const loginMerchantId = merchantLogin.merchant_context?.merchant_id?.trim() ?? '';
  merchantId = envMerchantId || loginMerchantId;
  if (!merchantId) {
    throw new Error(
      '无法解析隔离测试商户 ID：商户登录响应缺少 merchant_context.merchant_id，请检查 seed --test 执行结果或设置 T12_MERCHANT_ID',
    );
  }

  const mainCard = await merchantCreateShareCard(MAIN_SESSION_ID);
  expect(mainCard.token).toBeTruthy();
  mainShareToken = mainCard.token;
  const changeCard = await merchantCreateShareCard(CHANGE_SESSION_ID);
  changeShareToken = changeCard.token;

  const customerLogin = await loginWithPassword(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
  customerToken = customerLogin.access_token;
  expect(customerToken).toBeTruthy();

  // 携带登录态解析分享卡：后端按分享 token 入口将顾客自动加入试点白名单
  setToken(customerToken);
  const resolved = await resolveShareCard(mainShareToken);
  expect(resolved.valid).toBe(true);
  expect(resolved.merchant_id).toBe(merchantId);
  expect(resolved.session_id).toBe(MAIN_SESSION_ID);
  const resolvedChange = await resolveShareCard(changeShareToken);
  expect(resolvedChange.valid).toBe(true);
});

describe('T12 真实后端顾客端全流程', () => {
  it('未登录通过分享卡进入商户主页：展示今日场次/售罄提示/rule_snapshot 原文，预约引导登录', async () => {
    clearToken();
    setRouterParams({ share_token: mainShareToken });
    const view = renderInAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('merchant-name').textContent).toBe('TEST_MERCHANT');
      expect(screen.getByTestId('session-card').textContent).toContain('TEST_主流程夜宵场');
    });
    expect(screen.getByTestId('merchant-address').textContent).toContain('TEST_测试路 1 号');
    expect(screen.getByTestId('sold-out-notice')).toBeTruthy();
    expect(screen.getAllByTestId('menu-preview-item').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByTestId('merchant-login-guidance').textContent).toContain('登录');
    expect(screen.getByTestId('share-card')).toBeTruthy();

    const today = await fetchMerchantToday(merchantId);
    expect(today.session?.id).toBe(MAIN_SESSION_ID);
    expect(today.rule_snapshot.refund_policy_text).toBe(MAIN_REFUND_TEXT);
    expectMainRuleText(screen.getByTestId('home-rule-snapshot').textContent ?? '', today.rule_snapshot);

    navigateTo.mockClear();
    fireEvent.click(screen.getByTestId('booking-entry'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: `/pages/customer/home/index?login=1&merchant_id=${merchantId}&session_id=${MAIN_SESSION_ID}&share_token=${mainShareToken}`,
    });
    view.unmount();
  });

  it('已登录分享卡落地：关注/取消关注、复制分享链接并上报分享事件、进入预约页', async () => {
    setToken(customerToken);
    const before = await fetchMerchantToday(merchantId);
    const initiallyFollowing = Boolean(before.merchant.following);
    setRouterParams({ share_token: mainShareToken });
    const view = renderInAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    expect(screen.queryByTestId('merchant-login-guidance')).toBeNull();
    expect(await screen.findByTestId('follow-button')).toBeTruthy();

    fireEvent.click(screen.getByTestId('follow-button'));
    await waitFor(() => {
      expect(screen.getByTestId('merchant-action-success').textContent).toContain(
        initiallyFollowing ? '已取消关注商户' : '已关注商户',
      );
    });
    fireEvent.click(screen.getByTestId('follow-button'));
    await waitFor(() => {
      expect(screen.getByTestId('merchant-action-success').textContent).toContain(
        initiallyFollowing ? '已关注商户' : '已取消关注商户',
      );
    });

    fireEvent.click(screen.getByTestId('share-action'));
    await waitFor(() => {
      expect(setClipboardData).toHaveBeenCalledWith({
        data: expect.stringContaining(`share_token=${mainShareToken}`),
      });
    });
    expect((await screen.findByTestId('share-status')).textContent).toContain('分享链接已准备');

    navigateTo.mockClear();
    fireEvent.click(screen.getByTestId('booking-entry'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: `/pages/customer/booking/index?merchant_id=${merchantId}&session_id=${MAIN_SESSION_ID}&share_token=${mainShareToken}`,
    });
    view.unmount();
  });

  it('全链路：选场次/时段/人数/菜品 → 规则确认（rule_snapshot）→ Mock 支付 → 商户确认 → 核销码 → 商户核销 → 评价', async () => {
    setToken(customerToken);
    const backendSession = await fetchPublicSession(merchantId, MAIN_SESSION_ID);

    setRouterParams({
      merchant_id: merchantId,
      session_id: MAIN_SESSION_ID,
      share_token: mainShareToken,
    });
    const bookingView = renderInAuth(<CustomerBookingPage />);

    await screen.findByTestId('booking-session-info');

    // 已售罄菜品不可添加，满时段禁用不可选
    const soldOutRow = screen
      .getAllByTestId('dish-item')
      .find((node) => node.getAttribute('data-dish-id') === MAIN_SOLD_OUT_ITEM_ID);
    expect(soldOutRow).toBeTruthy();
    expect(within(soldOutRow!).getByTestId('dish-sold-out').textContent).toContain('已售罄');
    const fullSlot = screen
      .getAllByTestId('slot-option')
      .find((node) => node.getAttribute('data-slot-id') === MAIN_FULL_SLOT_ID);
    expect(fullSlot?.getAttribute('data-disabled')).toBe('true');
    expect(fullSlot?.getAttribute('data-slot-status')).toBe('full');
    expect(screen.getByTestId('slot-full-hint')).toBeTruthy();

    await selectSlotAndDish(MAIN_SLOT_ID, MAIN_MENU_ITEM_ID, 'TEST_全流程订单');
    expect(screen.getByTestId('selection-total').textContent).toContain('88.00 元');

    fireEvent.click(screen.getByTestId('booking-next'));
    expect(await screen.findByTestId('booking-rules-step')).toBeTruthy();
    expect(screen.getByTestId('booking-items-amount').textContent).toContain('88.00 元');
    expect(screen.getByTestId('booking-deposit-amount').textContent).toContain('17.60 元');
    expect(screen.getByTestId('booking-balance-amount').textContent).toContain('70.40 元');

    // 规则确认页必须展示完整 rule_snapshot（抵扣说明 + 退款/爽约原文）
    const confirmCard = screen.getByTestId('rule-snapshot');
    const confirmText = confirmCard.textContent ?? '';
    expectMainRuleText(confirmText, backendSession.rule_snapshot as RuleSnapshot);
    expect(within(confirmCard).getByTestId('rule-deduction-note').textContent).toContain('抵扣');
    fireEvent.click(screen.getByTestId('booking-submit'));
    expect(await screen.findByTestId('payment-step')).toBeTruthy();
    expect(screen.getByTestId('payment-provider').textContent).toContain('Mock 支付');
    expect(screen.getByTestId('payment-amount').textContent).toContain('17.60 元');
    expectMainRuleText(
      screen.getByTestId('booking-order-rule-snapshot').textContent ?? '',
      backendSession.rule_snapshot as RuleSnapshot,
    );

    fireEvent.click(screen.getByTestId('mock-pay-confirm'));
    expect(await screen.findByTestId('booking-success')).toBeTruthy();
    expect(screen.getByText('预订成功')).toBeTruthy();
    expect(screen.getByTestId('booking-paid-hint').textContent).toContain('核销码');
    expect(await screen.findByTestId('booking-redeem-code')).toBeTruthy();
    const bookingQrPayload = (await screen.findByTestId('booking-redeem-qr')).getAttribute('data-qr-value') ?? '';
    // 配置 REDEEM_LANDING_BASE_URL 时 payload 为 HTTPS 确认页落地地址，否则为 dfredeem:// 占位协议
    expect(bookingQrPayload).toMatch(/^(dfredeem:\/\/|https?:\/\/.+\/pages\/merchant\/redeem-confirm\/index\?code=)/);
    expect(tokenFromQrPayload(bookingQrPayload).length).toBeGreaterThan(10);
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('booking-redeem-code-backup-hint').textContent).toContain('订单号');
    const bookingNoText = screen.getByTestId('booking-success-no').textContent ?? '';
    const bookingNo = bookingNoText.replace('订单号：', '').trim();
    expect(bookingNo.length).toBeGreaterThan(8);
    bookingView.unmount();

    // 订单详情：rule_snapshot 与规则确认页/场次快照一致
    const list = await fetchBookings({ page: 1, page_size: 50 });
    const booking = (list.items ?? []).find((item) => item.booking_no === bookingNo);
    expect(booking).toBeTruthy();
    const detailInitial = await fetchBookingDetail(booking!.id);
    expect(detailInitial.booking.rule_snapshot).toEqual(backendSession.rule_snapshot);

    setRouterParams({ booking_id: booking!.id });
    const detailView = renderInAuth(<CustomerBookingsPage />);
    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    expect(screen.getByTestId('booking-status').textContent).toContain('已支付');
    expect(screen.getByTestId('paid-wait-confirm-hint')).toBeTruthy();
    // 支付成功后立即提供核销码，paid 待接单亦可出示
    expect(screen.getByTestId('redeem-code-button')).toBeTruthy();
    const orderCard = screen.getByTestId('order-rule-snapshot');
    expectMainRuleText(orderCard.textContent ?? '', backendSession.rule_snapshot as RuleSnapshot);
    expect(within(orderCard).getByTestId('rule-deduction-note').textContent).toContain('抵扣');

    // 商户确认后，顾客生成核销码
    await merchantConfirmOrder(booking!.id);
    setToken(customerToken);
    fireEvent.click(screen.getByTestId('refresh-booking-detail'));
    await waitFor(() => {
      expect(screen.getByTestId('booking-status').textContent).toContain('已确认');
    });
    const redeemButton = await screen.findByTestId('redeem-code-button');
    fireEvent.click(redeemButton);
    expect(await screen.findByTestId('redeem-code')).toBeTruthy();
    // D5：默认隐藏完整 token / 落地 URL 文本，测试从二维码内容属性提取凭证（等待异步出码完成）
    const qrPayload = (await screen.findByTestId('redeem-qr')).getAttribute('data-qr-value') ?? '';
    const redeemToken = tokenFromQrPayload(qrPayload);
    expect(redeemToken.length).toBeGreaterThan(10);
    expect(qrPayload).toMatch(/^(dfredeem:\/\/|https?:\/\/.+\/pages\/merchant\/redeem-confirm\/index\?code=)/);
    expect(tokenFromQrPayload(qrPayload)).toBe(redeemToken);
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('redeem-code').textContent).not.toContain(redeemToken);
    expect(screen.getByTestId('redeem-code-backup-hint').textContent).toContain('订单号');

    // 商户核销后，订单变为已核销并出现评价入口
    await merchantRedeem(redeemToken);
    setToken(customerToken);
    fireEvent.click(screen.getByTestId('refresh-booking-detail'));
    await waitFor(() => {
      expect(screen.getByTestId('booking-status').textContent).toContain('已核销');
    });
    expect(await screen.findByTestId('redemption-info')).toBeTruthy();
    navigateTo.mockClear();
    fireEvent.click(screen.getByTestId('go-review'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: `/pages/customer/review/index?booking_id=${booking!.id}`,
    });
    detailView.unmount();

    // 已核销订单评价提交成功
    setRouterParams({ booking_id: booking!.id });
    const reviewView = renderInAuth(<CustomerReviewPage />);
    expect(await screen.findByTestId('review-form')).toBeTruthy();
    fireEvent.click(screen.getByTestId('rating-5'));
    fireEvent.change(screen.getByTestId('review-content-input'), {
      target: { value: 'TEST_真实后端全流程评价' },
    });
    fireEvent.click(screen.getByTestId('review-submit'));
    expect(await screen.findByTestId('review-success')).toBeTruthy();
    expect(screen.getByTestId('review-submitted-notice').textContent).toContain('评价提交成功');
    expect(screen.getByTestId('review-content-display').textContent).toContain('TEST_真实后端全流程评价');
    reviewView.unmount();

    // 重复评价返回 409 DUPLICATE_REVIEW；订单详情展示已有评价
    const duplicate = await expectApiError(
      submitBookingReview(booking!.id, { rating: 4, content: 'TEST_重复评价' }),
      409,
    );
    expect(duplicate.code).toBe('DUPLICATE_REVIEW');

    // 评价已落库：通过商户评价列表接口核验（当前后端订单详情的 review 恒为 null，见交付报告遗留问题；
    // 订单详情展示已有评价的界面逻辑由组件测试覆盖）。
    const reviews = await merchantListReviews();
    const savedReview = (reviews.items ?? []).find((item) => item.booking_id === booking!.id);
    expect(savedReview).toBeTruthy();
    expect(savedReview!.rating).toBe(5);
    expect(savedReview!.content).toBe('TEST_真实后端全流程评价');
    setToken(customerToken);
  });

  it('地点变更通知：展示变更后地址，可确认知悉；已自动退款的订单申请退款时提示无需重复申请', async () => {
    setToken(customerToken);
    const bookingA = await createPaidBooking(CHANGE_SESSION_ID, CHANGE_SLOT_ID, CHANGE_MENU_ITEM_ID);
    const bookingB = await createPaidBooking(CHANGE_SESSION_ID, CHANGE_SLOT_ID, CHANGE_MENU_ITEM_ID);

    const changed = await merchantChangeSessionLocation(CHANGE_SESSION_ID, 'TEST_变更后地点 C 座');
    expect(changed.address).toBe('TEST_变更后地点 C 座');
    setToken(customerToken);

    const detailBefore = await fetchBookingDetail(bookingA.id);
    expect(detailBefore.booking.rule_snapshot?.deposit_ratio_bp).toBe(3000);
    expect(detailBefore.booking.rule_snapshot?.refund_policy_text).toBe(CHANGE_REFUND_TEXT);
    expect(detailBefore.booking.rule_snapshot?.missed_policy_text).toBe(CHANGE_MISSED_TEXT);
    expect(detailBefore.change_acknowledgement_required).toBe(true);

    setRouterParams({ booking_id: bookingA.id });
    const viewA = renderInAuth(<CustomerBookingsPage />);
    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    const noticeA = await screen.findByTestId('change-notice');
    expect(screen.getByTestId('change-notice-address').textContent).toContain('TEST_变更后地点 C 座');
    expect(noticeA.textContent).toContain('确认知悉');
    expect(noticeA.textContent).toContain('申请退款');
    const changeRuleText = screen.getByTestId('order-rule-snapshot').textContent ?? '';
    expect(changeRuleText).toContain(CHANGE_REFUND_TEXT);
    expect(changeRuleText).toContain(CHANGE_MISSED_TEXT);
    expect(changeRuleText).toContain('规则版本：v1');
    expect(changeRuleText).toContain('30%（3000 bp）');
    expect(changeRuleText).toContain('开席前 2 小时截止取消');
    expect(screen.getByTestId('booking-status').textContent).toContain('退款处理中');

    fireEvent.click(screen.getByTestId('acknowledge-change'));
    expect(await screen.findByTestId('booking-action-success')).toBeTruthy();
    expect(screen.getByTestId('booking-action-success').textContent).toContain('已确认知悉变更');
    await waitFor(() => {
      expect(screen.queryByTestId('change-notice')).toBeNull();
    });
    const afterAck = await fetchBookingDetail(bookingA.id);
    expect(afterAck.change_acknowledgement_required).toBe(false);
    expect(afterAck.booking.status).toBe('refund_pending');
    viewA.unmount();

    setRouterParams({ booking_id: bookingB.id });
    const viewB = renderInAuth(<CustomerBookingsPage />);
    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    expect(await screen.findByTestId('change-notice')).toBeTruthy();
    expect(await screen.findByTestId('booking-refunds')).toBeTruthy();
    fireEvent.click(screen.getByTestId('request-refund'));
    expect(await screen.findByTestId('booking-action-info')).toBeTruthy();
    expect(screen.getByTestId('booking-action-info').textContent).toContain('订单已进入退款处理中，无需重复申请。');
    expect(screen.getByTestId('refund-item').textContent).toContain('退款');
    viewB.unmount();
  });

  it('真实后端下单错误：时段被抢占返回 SLOT_FULL 并展示固定提示', async () => {
    setToken(customerToken);
    setRouterParams({ merchant_id: merchantId, session_id: MAIN_SESSION_ID });
    const view = renderInAuth(<CustomerBookingPage />);

    await selectSlotAndDish(MAIN_RACE_SLOT_1, MAIN_MENU_ITEM_ID, 'TEST_时段竞态');
    fireEvent.click(screen.getByTestId('booking-next'));
    expect(await screen.findByTestId('booking-rules-step')).toBeTruthy();

    // 其他顾客先占用唯一名额
    await createPaidBooking(MAIN_SESSION_ID, MAIN_RACE_SLOT_1, MAIN_MENU_ITEM_ID);

    fireEvent.click(screen.getByTestId('booking-submit'));
    const notice = await screen.findByTestId('slot-full-notice');
    expect(notice.textContent).toContain('该时段已满');
    expect(notice.textContent).toContain('错误码：SLOT_FULL');
    expect(screen.getByTestId('booking-back-from-error')).toBeTruthy();
    view.unmount();
  });

  it('真实后端下单错误：库存被抢占返回 STOCK_INSUFFICIENT 并展示固定提示', async () => {
    setToken(customerToken);
    setRouterParams({ merchant_id: merchantId, session_id: MAIN_SESSION_ID });
    const view = renderInAuth(<CustomerBookingPage />);

    await selectSlotAndDish(MAIN_RACE_SLOT_2, MAIN_LIMITED_ITEM_ID, 'TEST_库存竞态');
    fireEvent.click(screen.getByTestId('booking-next'));
    expect(await screen.findByTestId('booking-rules-step')).toBeTruthy();

    // 其他顾客先买走限量菜品最后一份
    await createPaidBooking(MAIN_SESSION_ID, MAIN_SLOT_ID, MAIN_LIMITED_ITEM_ID);

    fireEvent.click(screen.getByTestId('booking-submit'));
    const notice = await screen.findByTestId('stock-insufficient-notice');
    expect(notice.textContent).toContain('库存不足');
    expect(notice.textContent).toContain('错误码：STOCK_INSUFFICIENT');
    view.unmount();
  });

  it('共创提议：真实后端提交提议、投票、评论并展示商户回复/进度数据', async () => {
    setToken(customerToken);
    setRouterParams({ merchant_id: merchantId });
    const suffix = `${Date.now()}`;
    const title = `TEST_共创提议_${suffix}`;
    const ideaView = renderInAuth(<CustomerIdeasPage />);

    expect(await screen.findByTestId('idea-create-form')).toBeTruthy();
    fireEvent.change(screen.getByTestId('idea-title-input'), { target: { value: title } });
    fireEvent.change(screen.getByTestId('idea-description-input'), {
      target: { value: 'TEST_希望增加低辣锅底与夜宵拼盘' },
    });
    fireEvent.click(screen.getByTestId('idea-submit'));

    let createdItem: HTMLElement | null = null;
    await waitFor(() => {
      const match = screen
        .getAllByTestId('idea-item')
        .find((node) => (node.textContent ?? '').includes(title));
      expect(match).toBeTruthy();
      createdItem = match as HTMLElement;
    });

    fireEvent.click(within(createdItem!).getByTestId('idea-vote'));
    await waitFor(() => {
      expect(within(createdItem!).getByTestId('idea-vote').textContent).toContain('已投票');
    });
    expect(within(createdItem!).getByTestId('idea-counts').textContent).toContain('票数：1');

    fireEvent.click(within(createdItem!).getByTestId('idea-comments-toggle'));
    expect(await within(createdItem!).findByTestId('idea-comment-panel')).toBeTruthy();
    fireEvent.change(within(createdItem!).getByTestId('idea-comment-input'), {
      target: { value: `TEST_评论_${suffix}` },
    });
    fireEvent.click(within(createdItem!).getByTestId('idea-comment-submit'));
    await waitFor(() => {
      expect(within(createdItem!).getByTestId('idea-my-comment').textContent).toContain(`TEST_评论_${suffix}`);
    });
    expect(within(createdItem!).getByTestId('idea-counts').textContent).toContain('评论：1');
    expect(within(createdItem!).getByTestId('idea-progress').textContent).toContain('已上架');
    ideaView.unmount();
  });
});
