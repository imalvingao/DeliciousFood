import type { ReactElement } from 'react';
import { beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { AuthProvider } from '../../src/services/auth-context';
import { api, setToken } from '../../src/services/api';
import { loginWithPassword, type LoginResponse } from '../../src/services/auth';
import MerchantSessionEditPage from '../../src/pages/merchant/session-edit/index';
import MerchantOrdersPage from '../../src/pages/merchant/orders/index';
import MerchantRedeemPage from '../../src/pages/merchant/redeem/index';
import MerchantRefundsPage from '../../src/pages/merchant/refunds/index';
import MerchantSessionMediaPage from '../../src/pages/merchant/session-media/index';
import MerchantIdeasPage from '../../src/pages/merchant/ideas/index';
import MerchantReviewsPage from '../../src/pages/merchant/reviews/index';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard/index';
import {
  confirmMerchantOrder,
  createDish,
  createSession,
  getBookingDetail,
  getSession,
  listSessions,
  publishSession,
  redeemMerchant,
  type Booking,
  type BusinessSession,
} from '../../src/services/merchant-trade';
import { listMerchantIdeas, listMerchantReviews } from '../../src/services/merchant-content';

/**
 * T13 真实后端集成测试（H5 运行时链路）：
 * 真实 Go API + MySQL 隔离测试库（如 deliciousfood_t13_test）+ 真实 api-client/fetch/services；
 * 仅替换 Taro 运行时（Storage/路由/选择文件 mock/导航）与 @tarojs/components 为 DOM 替身。
 *
 * 前置：迁移 + `go run ./cmd/seed --test` + 导入 tests/integration/fixtures/test-customer.sql；
 * API 以 BLOB_STORE=local、PUBLIC_BASE_URL=http://127.0.0.1:<port> 启动（媒体上传直传需绝对地址）。
 * 环境变量：MINIAPP_API_BASE_URL（默认 http://127.0.0.1:8080）。
 * 登录限流 10 次/分钟/IP：本文件仅 2 次登录（owner + fixture customer）。
 */

type Schemas = components['schemas'];

const OWNER_USERNAME = 'TEST_merchant_owner';
const OWNER_PASSWORD = 'TEST_Merchant#Passw0rd';
const CUSTOMER_USERNAME = 'TEST_customer';
const CUSTOMER_PASSWORD = 'TEST_Customer#Passw0rd';
const FIXTURE_CUSTOMER_ID = '01JT08TESTCUSTOMER00000001';

let ownerLogin: LoginResponse;
let staffLogin: LoginResponse;
let ownerToken = '';
let staffToken = '';
let ownerMerchantId = '';
let dayCursor = 0;

function renderInAuth(ui: ReactElement) {
  return render(<AuthProvider>{ui}</AuthProvider>);
}

async function waitSessionDetailLoaded(): Promise<void> {
  await waitFor(() => {
    expect(screen.queryByTestId('session-detail-loading')).toBeNull();
  });
}

async function waitSessionEditLoaded(): Promise<void> {
  await screen.findByTestId('merchant-session-edit-page', {}, { timeout: 15000 });
  await waitFor(() => {
    expect(screen.queryByTestId('session-edit-loading')).toBeNull();
  });
}

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

function makeSuffix(): string {
  return `${Date.now()}_${Math.floor(Math.random() * 10000)}`;
}

function addDays(day: string, delta: number): string {
  const base = new Date(`${day}T00:00:00Z`);
  base.setUTCDate(base.getUTCDate() + delta);
  return base.toISOString().slice(0, 10);
}

function nextFutureDay(): string {
  dayCursor += 1;
  const offset = 365 + (Math.floor(Date.now() / 1000) % 100000) + dayCursor;
  const date = new Date(Date.now() + offset * 24 * 60 * 60 * 1000);
  return date.toISOString().slice(0, 10);
}

async function waitForBooking(id: string, expectedStatuses: string[], timeoutMs = 10000): Promise<Booking> {
  const started = Date.now();
  let last: Booking | undefined;
  while (Date.now() - started < timeoutMs) {
    const detail = await getBookingDetail(id);
    last = detail.booking;
    if (expectedStatuses.includes(detail.booking.status)) {
      return detail.booking;
    }
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  throw new Error(`订单 ${id} 状态未变为 ${expectedStatuses.join('/')}，当前=${last?.status ?? 'unknown'}`);
}

async function createPaidBooking(
  sessionId: string,
  menuItemId: string,
  slotId: string,
  suffix: string,
  partySize: number,
  qty = 1,
): Promise<Booking> {
  const created = await executeApiCall(
    async () =>
      (await api.POST('/v1/bookings', {
        body: {
          session_id: sessionId,
          slot_id: slotId,
          items: [{ session_menu_item_id: menuItemId, qty }],
          party_size: partySize,
          contact_name: 'TEST_顾客',
          contact_phone: '13900000000',
          remark: `TEST_${suffix}`,
          idempotency_key: `TEST_bk_${suffix}_${partySize}_${qty}`,
        },
      })) as ApiCallResult<Schemas['CreateBookingResponse']>,
  );
  const paymentId = created.payment?.payment_id;
  if (!paymentId) {
    throw new Error('预订响应缺少支付单号');
  }
  await executeApiCall(
    async () =>
      (await api.POST('/v1/payments/{id}/mock-confirm', {
        params: { path: { id: paymentId } },
      })) as ApiCallResult<Schemas['Payment']>,
  );
  return waitForBooking(created.booking.id, ['paid']);
}

async function createPublishedSession(suffix: string): Promise<{
  day: string;
  dishId: string;
  dishName: string;
  session: BusinessSession;
  slotId: string;
  menuItemId: string;
}> {
  const day = nextFutureDay();
  const dishName = `TEST_菜品_${suffix}`;
  const dish = await createDish({ name: dishName, price_fen: 2800, status: 'active' });
  const draft = await createSession({
    day,
    title: `TEST_场次_${suffix}`,
    start_at: `${day}T18:00:00Z`,
    end_at: `${day}T22:00:00Z`,
    address: 'TEST_初始地址',
    items: [{ dish_id: dish.id, price_fen: 2800, total_qty: 10 }],
    slots: [{ start_at: `${day}T18:00:00Z`, end_at: `${day}T20:00:00Z`, capacity: 10 }],
  });
  await publishSession(draft.id);
  const detail = await getSession(draft.id);
  const menuItemId = detail.session.items?.[0]?.id ?? '';
  const slotId = detail.session.slots?.[0]?.id ?? '';
  if (!menuItemId || !slotId) {
    throw new Error('场次发布后缺少菜单项或时段');
  }
  return {
    day,
    dishId: dish.id,
    dishName,
    session: detail.session,
    slotId,
    menuItemId,
  };
}

beforeAll(async () => {
  ownerLogin = await loginWithPassword(OWNER_USERNAME, OWNER_PASSWORD);
  ownerToken = ownerLogin.access_token;
  ownerMerchantId = ownerLogin.merchant_context?.merchant_id ?? '';
  staffLogin = await loginWithPassword(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
  staffToken = staffLogin.access_token;
});

describe('T13 真实后端商户工作台全流程', () => {
  it(
    '复制菜单 → 发布 → 接单 → 备菜汇总/时段 → 核销 → 重复核销已核销 → 地点变更通知/自动退款 → 手动退款 → 取消营业批量退款',
    async () => {
      setToken(ownerToken);
      const suffix = makeSuffix();
      const dishName = `TEST_菜品_${suffix}`;
      const title = `TEST_场次_${suffix}`;
      const day = nextFutureDay();
      const copyDay = addDays(day, 1);

      // 1) 场次编辑页：新建空白草稿 → 新增菜品 → 加入菜单 → 添加时段 → 保存并发布基础场次
      const editView = renderInAuth(<MerchantSessionEditPage />);
      await waitSessionEditLoaded();
      // 若库中已有历史场次，先清空表单沿用项并新建空白草稿，避免受历史数据影响
      while (screen.queryByTestId('form-item-0')) {
        fireEvent.click(screen.getByTestId('remove-item-0'));
      }
      while (screen.queryByTestId('form-slot-0')) {
        fireEvent.click(screen.getByTestId('remove-slot-0'));
      }
      fireEvent.click(screen.getByTestId('session-create'));
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('草稿');
      });

      changeInput('新菜品名称', dishName);
      changeInput('新菜品参考价(元)', '28');
      fireEvent.click(screen.getByTestId('create-dish'));
      await waitFor(() => {
        expect(screen.getByTestId('dish-library').textContent ?? '').toContain(dishName);
      });

      const newDishRow = Array.from(
        screen.getByTestId('dish-library').querySelectorAll('[data-testid^="dish-item-"]'),
      ).find((row) => (row.textContent ?? '').includes(dishName));
      expect(newDishRow).toBeTruthy();
      const addDishButton = newDishRow?.querySelector('[data-testid^="add-dish-"]') as HTMLElement | null;
      expect(addDishButton).toBeTruthy();
      fireEvent.click(addDishButton as HTMLElement);
      await waitFor(() => {
        expect(screen.getByTestId('form-item-0').textContent ?? '').toContain(dishName);
      });

      changeInput('场次标题', title);
      changeInput('营业日', day);
      fireEvent.click(screen.getByTestId('add-slot'));
      await screen.findByTestId('form-slot-0');
      fireEvent.click(screen.getByTestId('save-draft'));
      await waitFor(() => {
        expect(screen.getByTestId('session-edit-success').textContent ?? '').toContain('草稿已保存');
      });
      await waitFor(() => {
        expect(screen.getByTestId('session-publish').getAttribute('data-disabled')).toBe('false');
      });
      fireEvent.click(screen.getByTestId('session-publish'));
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('已发布');
      });

      const sessionsAfterBase = await listSessions({ page: 1, page_size: 100 });
      const baseSession = sessionsAfterBase.items?.find(
        (item) => item.title === title && item.day === day,
      );
      expect(baseSession).toBeTruthy();
      expect(baseSession?.status).toBe('published');

      // 2) 复制昨日菜单为新草稿并发布
      fireEvent.click(screen.getByTestId('copy-yesterday'));
      await waitFor(() => {
        expect(screen.getByTestId('session-edit-success').textContent).toContain('已复制昨日菜单为新草稿');
      });
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('草稿');
      });
      fireEvent.click(screen.getByTestId('session-publish'));
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('已发布');
      });

      const sessionsAfterCopy = await listSessions({ page: 1, page_size: 100 });
      const copiedSession = sessionsAfterCopy.items?.find(
        (item) => item.title === title && item.day === copyDay,
      );
      expect(copiedSession).toBeTruthy();
      expect(copiedSession?.status).toBe('published');

      // 3) 售罄标记与恢复
      fireEvent.click(screen.getAllByTestId('dish-soldout')[0]);
      const soldOutTag = await screen.findByTestId('dish-soldout-tag');
      expect(soldOutTag.textContent).toBe('已售罄');
      fireEvent.click(screen.getAllByTestId('dish-soldout')[0]);
      await waitFor(() => {
        expect(screen.queryByTestId('dish-soldout-tag')).toBeNull();
      });
      editView.unmount();

      // 4) 创建两笔已支付预订（后续分别用于核销与地点变更自动退款）
      const copiedDetail = await getSession(copiedSession!.id);
      const copiedItemId = copiedDetail.session.items?.[0]?.id ?? '';
      const copiedSlotId = copiedDetail.session.slots?.[0]?.id ?? '';
      expect(copiedDetail.session.items?.[0]?.name).toBe(dishName);
      expect(copiedSlotId).toBeTruthy();
      const bookingA = await createPaidBooking(copiedSession!.id, copiedItemId, copiedSlotId, `${suffix}_A`, 2, 1);
      const bookingB = await createPaidBooking(copiedSession!.id, copiedItemId, copiedSlotId, `${suffix}_B`, 3, 1);

      // 5) 订单管理页：接单确认 → 备菜汇总 → 时段容量调整 → 快速核销与重复核销
      const ordersView = renderInAuth(<MerchantOrdersPage />);
      await screen.findByTestId('orders-list', {}, { timeout: 15000 });
      await waitFor(() => {
        expect(screen.getByTestId(`order-${bookingA.id}`)).toBeTruthy();
      });
      fireEvent.click(screen.getByTestId(`confirm-order-${bookingA.id}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`order-${bookingA.id}`).textContent ?? '').toContain('已确认');
        },
        { timeout: 10000 },
      );
      expect((await getBookingDetail(bookingA.id)).booking.status).toBe('confirmed');

      fireEvent.click(screen.getByTestId(`select-session-${copiedSession!.id}`));
      const prep = await screen.findByTestId('prep-summary', {}, { timeout: 10000 });
      expect(prep.textContent).toContain(dishName);
      expect(prep.textContent).toContain('备菜数量 2');
      expect(prep.textContent).toContain('合计就餐人数 5');

      changeInput(`调整时段容量 ${copiedSlotId}`, '25');
      fireEvent.click(screen.getByTestId(`order-slot-save-${copiedSlotId}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`order-slot-${copiedSlotId}`).textContent ?? '').toContain('容量 25');
        },
        { timeout: 10000 },
      );

      // 真实接口生成 145 字符核销凭证，商户端输入框需完整保留并提交（T24 D-01 / AC-13）
      const redeemTokenRes = await executeApiCall(
        async () =>
          (await api.POST('/v1/bookings/{id}/redeem-token', {
            params: { path: { id: bookingA.id } },
          })) as ApiCallResult<Schemas['RedeemTokenResponse']>,
      );
      const redeemToken = redeemTokenRes.redeem_token ?? '';
      expect(redeemToken).toHaveLength(145);
      changeInput('核销码或订单号', redeemToken);
      const redeemInput = screen.getByLabelText('核销码或订单号') as HTMLInputElement;
      expect(redeemInput.value).toBe(redeemToken);
      fireEvent.click(screen.getByTestId('redeem-submit'));
      const redeemSuccess = await screen.findByTestId('orders-redeem-success', {}, { timeout: 10000 });
      expect(redeemSuccess.textContent).toContain('核销成功');

      fireEvent.click(screen.getByTestId('redeem-submit'));
      const duplicateNotice = await screen.findByTestId('orders-redeem-duplicate', {}, { timeout: 10000 });
      expect(duplicateNotice.textContent).toContain('ALREADY_REDEEMED');
      expect((await getBookingDetail(bookingA.id)).booking.status).toBe('redeemed');
      ordersView.unmount();

      // 核销页再次提交同一订单（409 已核销）
      const redeemView = renderInAuth(<MerchantRedeemPage />);
      await screen.findByTestId('merchant-redeem-page', {}, { timeout: 15000 });
      changeInput('订单号或核销凭证', bookingA.booking_no);
      fireEvent.click(screen.getByTestId('redeem-submit'));
      const redeemDuplicate = await screen.findByTestId('redeem-duplicate-notice', {}, { timeout: 10000 });
      expect(redeemDuplicate.textContent).toContain('ALREADY_REDEEMED');
      expect(redeemDuplicate.textContent).toContain('已核销');
      redeemView.unmount();

      // 6) 场次地点变更（通知顾客 + 已支付订单自动发起退款）
      const newAddress = `TEST_新地点_${suffix}`;
      const locationView = renderInAuth(<MerchantSessionEditPage />);
      await waitSessionEditLoaded();
      await screen.findByTestId(`select-session-${copiedSession!.id}`, {}, { timeout: 10000 });
      fireEvent.click(screen.getByTestId(`select-session-${copiedSession!.id}`));
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('已发布');
      });
      await waitSessionDetailLoaded();
      changeInput('新地点', newAddress);
      fireEvent.click(screen.getByRole('button', { name: '确认变更' }));
      const locationNotice = await screen.findByTestId('session-location-notice', {}, { timeout: 10000 });
      expect(locationNotice.textContent).toContain('已通知顾客');
      locationView.unmount();

      const bookingBDetail = await getBookingDetail(bookingB.id);
      expect(bookingBDetail.booking.status).toBe('refund_pending');
      expect(bookingBDetail.refunds && bookingBDetail.refunds.length > 0).toBe(true);
      expect(bookingBDetail.refunds?.[0]?.reason ?? '').toContain('商户变更场次地点');

      // 7) 退款处理页：查看自动退款记录 + 手动发起部分退款
      const bookingC = await createPaidBooking(copiedSession!.id, copiedItemId, copiedSlotId, `${suffix}_C`, 1, 1);
      const refundsView = renderInAuth(<MerchantRefundsPage />);
      await screen.findByTestId('refunds-list', {}, { timeout: 15000 });
      await waitFor(() => {
        expect(screen.getByTestId(`refund-order-${bookingC.id}`)).toBeTruthy();
      });
      changeInput(`退款金额(元) ${bookingC.booking_no}`, '5');
      changeInput(`退款原因 ${bookingC.booking_no}`, 'TEST_部分退款');
      fireEvent.click(screen.getByTestId(`refund-submit-${bookingC.id}`));
      const refundResult = await screen.findByTestId(`refund-result-${bookingC.id}`, {}, { timeout: 10000 });
      expect(refundResult.textContent).toContain('5.00 元');
      expect(refundResult.textContent).toContain('待处理');
      const bookingCDetail = await getBookingDetail(bookingC.id);
      expect(bookingCDetail.booking.status).toBe('refund_pending');
      expect(
        bookingCDetail.refunds?.some(
          (refund) => refund.amount_fen === 500 && (refund.reason ?? '') === 'TEST_部分退款',
        ),
      ).toBe(true);

      fireEvent.click(screen.getByTestId(`refund-history-${bookingB.id}`));
      const historyPanel = await screen.findByTestId(`refund-history-panel-${bookingB.id}`, {}, { timeout: 10000 });
      expect(historyPanel.textContent).toContain('商户变更场次地点');
      refundsView.unmount();

      // 8) 取消营业：已支付订单批量全额退款 + 通知提示
      const baseDetail = await getSession(baseSession!.id);
      const bookingD = await createPaidBooking(
        baseSession!.id,
        baseDetail.session.items?.[0]?.id ?? '',
        baseDetail.session.slots?.[0]?.id ?? '',
        `${suffix}_D`,
        1,
        1,
      );
      const cancelView = renderInAuth(<MerchantSessionEditPage />);
      await waitSessionEditLoaded();
      await screen.findByTestId(`select-session-${baseSession!.id}`, {}, { timeout: 10000 });
      fireEvent.click(screen.getByTestId(`select-session-${baseSession!.id}`));
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('已发布');
      });
      await waitSessionDetailLoaded();
      changeInput('取消原因', 'TEST_取消营业');
      fireEvent.click(screen.getByTestId('session-cancel'));
      fireEvent.click(screen.getByTestId('session-cancel-confirm'));
      const cancelResult = await screen.findByTestId('session-cancel-result', {}, { timeout: 10000 });
      expect(cancelResult.textContent).toContain('已通知顾客');
      expect(cancelResult.textContent).toContain('批量全额退款');
      await waitFor(() => {
        expect(screen.getByTestId('session-active-status').textContent).toBe('已取消');
      });
      cancelView.unmount();

      expect((await getSession(baseSession!.id)).session.status).toBe('cancelled');
      const bookingDDetail = await getBookingDetail(bookingD.id);
      expect(bookingDDetail.booking.status).toBe('refunded');
      expect(bookingDDetail.refunds && bookingDDetail.refunds.length > 0).toBe(true);
      expect(bookingDDetail.refunds?.[0]?.status).toBe('succeeded');
    },
    120000,
  );

  it(
    '素材上传（预签名直传 + SHA-256 校验）、内容发布、分享卡生成与解析',
    async () => {
      setToken(ownerToken);
      const suffix = makeSuffix();
      const created = await createPublishedSession(suffix);
      const mediaView = renderInAuth(<MerchantSessionMediaPage />);
      await screen.findByTestId('merchant-session-media-page', {}, { timeout: 15000 });
      await waitFor(() => {
        expect(screen.getByTestId('share-session-' + created.session.id)).toBeTruthy();
      });

      // 选择图片（mock 返回 data URL）→ 真实预签名上传 → complete 校验
      fireEvent.click(screen.getByTestId('media-pick-image'));
      await waitFor(() => {
        expect((screen.getByLabelText('素材文件地址') as HTMLInputElement).value).toContain('data:image/png');
      });
      const mediaName = `TEST_media_${suffix}.png`;
      changeInput('素材文件名', mediaName);
      fireEvent.click(screen.getByTestId('media-upload'));
      const uploadSuccess = await screen.findByTestId('session-media-success', {}, { timeout: 15000 });
      expect(uploadSuccess.textContent).toContain('素材上传成功');
      const assets = await screen.findByTestId('media-assets');
      expect(assets.textContent).toContain('ready');
      expect(assets.textContent).toContain('/media/');

      // 内容发布
      const contentTitle = `TEST_内容_${suffix}`;
      changeInput('内容标题', contentTitle);
      changeInput('内容正文', 'TEST_内容正文');
      fireEvent.click(screen.getByTestId('content-create'));
      await waitFor(
        () => {
          expect(screen.getByTestId('contents-list').textContent ?? '').toContain(contentTitle);
        },
        { timeout: 10000 },
      );

      // 分享卡生成与公开解析
      fireEvent.click(screen.getByTestId(`share-session-${created.session.id}`));
      fireEvent.click(screen.getByTestId('share-card-create'));
      const card = await screen.findByTestId('share-card-result', {}, { timeout: 10000 });
      expect(card.textContent).toContain('/share/');
      expect(card.textContent).toContain('/share/cards/');
      const tokenText = screen.getByTestId('share-card-token').textContent ?? '';
      expect(tokenText).toContain('Token');
      const tokenMatch = tokenText.match(/Token：([A-Za-z0-9_.-]+)/);
      expect(tokenMatch?.[1]).toBeTruthy();
      const resolved = await executeApiCall(
        async () =>
          (await api.POST('/v1/share-cards/{token}/resolve', {
            params: { path: { token: tokenMatch?.[1] ?? '' } },
            body: {},
          })) as ApiCallResult<Schemas['ShareCardResolveResponse']>,
      );
      expect(resolved.valid).toBe(true);
      expect(resolved.merchant_id).toBe(ownerMerchantId);
      mediaView.unmount();
    },
    60000,
  );

  it(
    '评价回复与共创提议处理（真实接口）',
    async () => {
      setToken(ownerToken);
      const suffix = makeSuffix();
      const created = await createPublishedSession(suffix);
      const booking = await createPaidBooking(created.session.id, created.menuItemId, created.slotId, `${suffix}_R`, 2, 1);
      await confirmMerchantOrder(booking.id);
      await redeemMerchant({ booking_no: booking.booking_no });

      // 顾客评价（同一 owner 账号具备 customer 角色）→ 商户回复
      const review = await executeApiCall(
        async () =>
          (await api.POST('/v1/bookings/{id}/review', {
            params: { path: { id: booking.id } },
            body: { rating: 5, content: `TEST_评价_${suffix}` },
          })) as ApiCallResult<Schemas['Review']>,
      );
      const reviewsView = renderInAuth(<MerchantReviewsPage />);
      await screen.findByTestId('merchant-reviews-page', {}, { timeout: 15000 });
      await screen.findByTestId(`review-${review.id}`, {}, { timeout: 10000 });
      changeInput(`评价回复 ${review.id}`, 'TEST_感谢光临');
      fireEvent.click(screen.getByTestId(`review-reply-${review.id}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`review-${review.id}`).textContent ?? '').toContain('TEST_感谢光临');
        },
        { timeout: 10000 },
      );
      const reviewPage = await listMerchantReviews({ page: 1, page_size: 30 });
      expect(reviewPage.items?.find((item) => item.id === review.id)?.reply).toBe('TEST_感谢光临');
      reviewsView.unmount();

      // 共创提议：提交 → 回复 → 采纳 → 上架关联菜品
      const idea = await executeApiCall(
        async () =>
          (await api.POST('/v1/ideas', {
            body: {
              merchant_id: ownerMerchantId,
              title: `TEST_提议_${suffix}`,
              description: 'TEST_想吃新品',
            },
          })) as ApiCallResult<Schemas['CoCreationIdea']>,
      );
      const ideasView = renderInAuth(<MerchantIdeasPage />);
      await screen.findByTestId('merchant-ideas-page', {}, { timeout: 15000 });
      await screen.findByTestId(`idea-${idea.id}`, {}, { timeout: 10000 });
      changeInput(`回复内容 ${idea.title}`, 'TEST_已收到建议');
      fireEvent.click(screen.getByTestId(`idea-reply-${idea.id}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`idea-${idea.id}`).textContent ?? '').toContain('TEST_已收到建议');
        },
        { timeout: 10000 },
      );
      fireEvent.click(screen.getByTestId(`idea-accept-${idea.id}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`idea-${idea.id}`).textContent ?? '').toContain('已采纳');
        },
        { timeout: 10000 },
      );
      changeInput(`关联菜品 ID ${idea.title}`, created.dishId);
      changeInput(`授权同意记录 ${idea.title}`, `TEST_命名授权_${suffix}`);
      fireEvent.click(screen.getByTestId(`idea-launch-${idea.id}`));
      await waitFor(
        () => {
          expect(screen.getByTestId(`idea-${idea.id}`).textContent ?? '').toContain('已上架');
        },
        { timeout: 10000 },
      );
      const ideaPage = await listMerchantIdeas({ page: 1, page_size: 30 });
      const launched = ideaPage.items?.find((item) => item.id === idea.id);
      expect(launched?.status).toBe('launched');
      expect(launched?.launched_dish_id).toBe(created.dishId);
      ideasView.unmount();
    },
    90000,
  );

  it(
    '员工权限由 role_grant 控制（默认 trade.redeem 可核销、不可编辑场次；授权 session.edit 后可访问）+ 看板 501 降级',
    async () => {
      setToken(ownerToken);
      const listGrants = () =>
        executeApiCall(
          async () =>
            (await api.GET('/v1/merchant/staff')) as ApiCallResult<Schemas['RoleGrant'][]>,
        );
      const existing = (await listGrants()).find(
        (grant) =>
          grant.user_id === FIXTURE_CUSTOMER_ID &&
          grant.role === 'merchant_staff' &&
          grant.status === 'active',
      );
      let grantId = existing?.id ?? '';
      if (existing) {
        await executeApiCall(
          async () =>
            (await api.PATCH('/v1/merchant/staff/{id}', {
              params: { path: { id: existing.id } },
              body: { permissions: ['trade.redeem'], reason: 'TEST_重置员工权限' },
            })) as ApiCallResult<Schemas['RoleGrant']>,
        );
      } else {
        const created = await executeApiCall(
          async () =>
            (await api.POST('/v1/merchant/staff', {
              body: {
                user_id: FIXTURE_CUSTOMER_ID,
                role: 'merchant_staff',
                permissions: ['trade.redeem'],
                reason: 'TEST_集成测试员工授权',
              },
            })) as ApiCallResult<Schemas['RoleGrant']>,
        );
        grantId = created.id;
      }

      // 员工仅 trade.redeem：场次编辑页被守卫拒绝，核销页可访问
      setToken(staffToken);
      const deniedView = renderInAuth(<MerchantSessionEditPage />);
      const denied = await screen.findByTestId('permission-denied', {}, { timeout: 15000 });
      expect(denied.textContent).toContain('无权限访问「场次编辑」');
      expect(screen.queryByTestId('merchant-session-edit-page')).toBeNull();
      deniedView.unmount();

      const redeemView = renderInAuth(<MerchantRedeemPage />);
      await screen.findByTestId('merchant-redeem-page', {}, { timeout: 15000 });
      expect(screen.queryByTestId('permission-denied')).toBeNull();
      redeemView.unmount();

      // owner 更新 role_grant 增加 session.edit 后，员工重新进入可访问场次编辑页
      setToken(ownerToken);
      await executeApiCall(
        async () =>
          (await api.PATCH('/v1/merchant/staff/{id}', {
            params: { path: { id: grantId } },
            body: { permissions: ['trade.redeem', 'session.edit'], reason: 'TEST_增加场次编辑权限' },
          })) as ApiCallResult<Schemas['RoleGrant']>,
      );
      setToken(staffToken);
      const allowedView = renderInAuth(<MerchantSessionEditPage />);
      await screen.findByTestId('merchant-session-edit-page', {}, { timeout: 15000 });
      expect(screen.queryByTestId('permission-denied')).toBeNull();
      allowedView.unmount();

      // 看板接口当前返回 501：工作台展示降级提示且仍保留功能入口
      setToken(ownerToken);
      const dashboardView = renderInAuth(<MerchantDashboardPage />);
      await screen.findByTestId('merchant-workbench', {}, { timeout: 15000 });
      const unavailable = await screen.findByTestId('dashboard-unavailable-notice', {}, { timeout: 10000 });
      expect(unavailable.textContent).toContain('经营看板数据暂未开放');
      expect(unavailable.textContent).toContain('NOT_IMPLEMENTED');
      expect(screen.getByTestId('workbench-nav-session-edit')).toBeTruthy();
      expect(screen.getByTestId('workbench-nav-orders')).toBeTruthy();
      dashboardView.unmount();

      // 清理测试员工授权
      if (grantId) {
        await executeApiCall(
          async () =>
            (await api.DELETE('/v1/merchant/staff/{id}', {
              params: { path: { id: grantId } },
            })) as ApiCallResult<void>,
        );
      }
    },
    90000,
  );
});
