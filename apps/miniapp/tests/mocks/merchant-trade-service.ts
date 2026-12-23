import { vi } from 'vitest';
import { ApiError } from 'api-client';
import type {
  Booking,
  BookingDetail,
  BusinessSession,
  BusinessSessionDetail,
  CancelBookingRequest,
  CancelBookingResponse,
  Dish,
  DishUpsertRequest,
  Merchant,
  MerchantDashboardResponse,
  MerchantRedeemRequest,
  PageOfBooking,
  PageOfBusinessSession,
  PageOfDish,
  PrepSummary,
  RedeemBookingResponse,
  RedemptionLookupResponse,
  RefundBookingRequest,
  RefundBookingResponse,
  SessionMenuItem,
  SessionMenuItemUpdateRequest,
  SessionUpsertRequest,
  TimeSlot,
} from '../../src/services/merchant-trade';
import { addSessionMock, merchantState, nextMerchantId, resetMerchantState } from './merchant-state';

// ---- 默认实现（组件测试内存后端，行为对齐契约） ----

function nowIso(): string {
  return new Date().toISOString();
}

function pageOf<T>(items: T[], query?: { page?: number; page_size?: number }) {
  const page = query?.page ?? 1;
  const pageSize = query?.page_size ?? 20;
  return { items, page, page_size: pageSize, total: items.length };
}

function notFound(message: string): ApiError {
  return new ApiError({ code: 'NOT_FOUND', status: 404, message });
}

function validation(message: string, fields?: Record<string, string>): ApiError {
  return new ApiError({
    code: 'VALIDATION_FAILED',
    status: 400,
    message,
    details: fields ? { fields } : undefined,
  });
}

function requireDetail(id: string): BusinessSessionDetail {
  const detail = merchantState.sessionDetails.get(id);
  if (!detail) {
    throw notFound('场次不存在');
  }
  return detail;
}

function buildItems(
  sessionId: string,
  inputs: SessionUpsertRequest['items'],
  existing: SessionMenuItem[] = [],
): SessionMenuItem[] {
  const now = nowIso();
  return (inputs ?? []).map((input, index) => {
    const prev = existing.find((item) => item.dish_id === input.dish_id);
    const dish = merchantState.dishes.find((item) => item.id === input.dish_id);
    const soldQty = prev?.sold_qty ?? 0;
    return {
      id: prev?.id ?? nextMerchantId('smi'),
      session_id: sessionId,
      dish_id: input.dish_id,
      name: prev?.name ?? dish?.name ?? `菜品 ${index + 1}`,
      price_fen: input.price_fen,
      total_qty: input.total_qty,
      sold_qty: soldQty,
      remaining_qty: Math.max(input.total_qty - soldQty, 0),
      is_sold_out: prev?.is_sold_out ?? false,
      status: prev?.status ?? 'active',
      created_at: prev?.created_at ?? now,
      updated_at: now,
    };
  });
}

function buildSlots(
  sessionId: string,
  inputs: SessionUpsertRequest['slots'],
  existing: TimeSlot[] = [],
): TimeSlot[] {
  const now = nowIso();
  return (inputs ?? []).map((input, index) => {
    const prev = existing[index];
    const booked = prev?.booked_count ?? 0;
    return {
      id: prev?.id ?? nextMerchantId('slot'),
      session_id: sessionId,
      start_at: input.start_at,
      end_at: input.end_at,
      capacity: input.capacity,
      booked_count: booked,
      status: prev?.status ?? 'active',
      created_at: prev?.created_at ?? now,
      updated_at: now,
    };
  });
}

function cloneSessionForCopy(src: BusinessSession): BusinessSession {
  const newId = nextMerchantId('session');
  const dayMs = new Date(`${src.day}T00:00:00Z`).getTime() + 24 * 60 * 60 * 1000;
  const day = Number.isNaN(dayMs) ? src.day : new Date(dayMs).toISOString().slice(0, 10);
  const shift = (value: string) =>
    new Date(new Date(value).getTime() + 24 * 60 * 60 * 1000).toISOString().replace(/\.000Z$/, 'Z');
  const detail = merchantState.sessionDetails.get(src.id);
  const now = nowIso();
  const items = (detail?.session.items ?? src.items ?? []).map((item) => ({
    ...item,
    id: nextMerchantId('smi'),
    session_id: newId,
    sold_qty: 0,
    remaining_qty: item.total_qty,
    is_sold_out: false,
    status: 'active' as const,
    created_at: now,
    updated_at: now,
  }));
  const slots = (detail?.session.slots ?? src.slots ?? []).map((slot) => ({
    ...slot,
    id: nextMerchantId('slot'),
    session_id: newId,
    start_at: shift(slot.start_at),
    end_at: shift(slot.end_at),
    booked_count: 0,
    status: 'active' as const,
    created_at: now,
    updated_at: now,
  }));
  return {
    ...src,
    id: newId,
    day,
    start_at: shift(src.start_at),
    end_at: shift(src.end_at),
    status: 'draft',
    published_at: undefined,
    items,
    slots,
    created_at: now,
    updated_at: now,
  };
}

function updateOrderStatus(id: string, patch: Partial<Booking>): Booking {
  const index = merchantState.orders.findIndex((item) => item.id === id);
  if (index < 0) {
    throw notFound('订单不存在');
  }
  const updated = { ...merchantState.orders[index], ...patch };
  merchantState.orders[index] = updated;
  const detail = merchantState.bookingDetails.get(id);
  if (detail) {
    merchantState.bookingDetails.set(id, { ...detail, booking: updated });
  }
  return updated;
}

function makeRefund(order: Booking, amountFen: number, reason?: string): NonNullable<RefundBookingResponse['refund']> {
  const now = nowIso();
  const refund = {
    id: nextMerchantId('refund'),
    booking_id: order.id,
    payment_id: `pay-${order.id}`,
    amount_fen: amountFen,
    reason: reason || undefined,
    status: 'pending' as const,
    created_at: now,
    updated_at: now,
  };
  merchantState.listingRefunds = [refund, ...merchantState.listingRefunds];
  const detail = merchantState.bookingDetails.get(order.id);
  if (detail) {
    merchantState.bookingDetails.set(order.id, {
      ...detail,
      refunds: [refund, ...(detail.refunds ?? [])],
    });
  }
  return refund;
}

async function defaultListDishes(query?: { page?: number; page_size?: number }): Promise<PageOfDish> {
  return pageOf([...merchantState.dishes], query);
}

async function defaultCreateDish(body: DishUpsertRequest): Promise<Dish> {
  const now = nowIso();
  const dish: Dish = {
    id: nextMerchantId('dish'),
    merchant_id: merchantState.merchantId,
    name: body.name,
    description: body.description,
    price_fen: body.price_fen,
    image_url: body.image_url,
    status: body.status ?? 'active',
    created_at: now,
    updated_at: now,
  };
  merchantState.dishes = [dish, ...merchantState.dishes];
  return dish;
}

async function defaultUpdateDish(id: string, body: DishUpsertRequest): Promise<Dish> {
  const index = merchantState.dishes.findIndex((item) => item.id === id);
  if (index < 0) {
    throw notFound('菜品不存在');
  }
  const updated: Dish = {
    ...merchantState.dishes[index],
    name: body.name,
    description: body.description,
    price_fen: body.price_fen,
    image_url: body.image_url,
    status: body.status ?? merchantState.dishes[index].status,
    updated_at: nowIso(),
  };
  merchantState.dishes[index] = updated;
  return updated;
}

async function defaultListSessions(query?: {
  page?: number;
  page_size?: number;
  status?: string;
}): Promise<PageOfBusinessSession> {
  const list = merchantState.sessions.filter((item) => !query?.status || item.status === query.status);
  return pageOf(list, query) as PageOfBusinessSession;
}

async function defaultGetSession(id: string): Promise<BusinessSessionDetail> {
  const detail = merchantState.sessionDetails.get(id);
  if (detail) {
    return detail;
  }
  const session = merchantState.sessions.find((item) => item.id === id);
  if (!session) {
    throw notFound('场次不存在');
  }
  return { session, orders_summary: { paid_count: 0, redeemed_count: 0, revenue_fen: 0 } };
}

async function defaultCreateSession(body: SessionUpsertRequest): Promise<BusinessSession> {
  const id = nextMerchantId('session');
  const now = nowIso();
  const session: BusinessSession = {
    id,
    merchant_id: merchantState.merchantId,
    day: body.day,
    title: body.title,
    start_at: body.start_at,
    end_at: body.end_at,
    address: body.address,
    lat: body.lat,
    lng: body.lng,
    status: 'draft',
    note: body.note,
    created_at: now,
    updated_at: now,
  };
  const items = buildItems(id, body.items);
  const slots = buildSlots(id, body.slots);
  session.items = items;
  session.slots = slots;
  addSessionMock({
    session,
    orders_summary: { paid_count: 0, redeemed_count: 0, revenue_fen: 0 },
  });
  return session;
}

async function defaultUpdateSession(id: string, body: SessionUpsertRequest): Promise<BusinessSession> {
  const detail = requireDetail(id);
  const prev = detail.session;
  const items = body.items ? buildItems(id, body.items, prev.items ?? []) : prev.items;
  const slots = body.slots ? buildSlots(id, body.slots, prev.slots ?? []) : prev.slots;
  const updated: BusinessSession = {
    ...prev,
    day: body.day,
    title: body.title ?? prev.title,
    start_at: body.start_at,
    end_at: body.end_at,
    address: body.address ?? prev.address,
    lat: body.lat,
    lng: body.lng,
    note: body.note,
    items,
    slots,
    updated_at: nowIso(),
  };
  const next: BusinessSessionDetail = { session: updated, orders_summary: detail.orders_summary };
  addSessionMock(next);
  return updated;
}

async function defaultCopySession(body: { day?: string } = {}): Promise<BusinessSession> {
  const source = merchantState.sessions.find((item) => item.status === 'published');
  if (!source) {
    throw new ApiError({ code: 'NOT_FOUND', status: 404, message: '该商户暂无已发布场次' });
  }
  const copied = cloneSessionForCopy(source);
  if (body.day) {
    copied.day = body.day;
  }
  addSessionMock({
    session: copied,
    orders_summary: { paid_count: 0, redeemed_count: 0, revenue_fen: 0 },
  });
  return copied;
}

async function defaultPublishSession(id: string): Promise<BusinessSession> {
  const detail = requireDetail(id);
  const session = detail.session;
  if (session.status !== 'draft') {
    throw new ApiError({
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
      message: '当前状态不可发布',
    });
  }
  const fields: Record<string, string> = {};
  const saleCount = (session.items ?? []).filter(
    (item) => item.status !== 'inactive' && !item.is_sold_out && item.total_qty > 0,
  ).length;
  if (saleCount < 1) {
    fields.items = '至少需要 1 个可售（on_sale）菜品';
  }
  const totalCap = (session.slots ?? []).reduce((sum, slot) => sum + (slot.capacity > 0 ? slot.capacity : 0), 0);
  if (totalCap <= 0) {
    fields.slots = '至少需要 1 个容量大于 0 的时段';
  }
  if (Object.keys(fields).length > 0) {
    throw validation('场次发布校验失败', fields);
  }
  const now = nowIso();
  const updated: BusinessSession = {
    ...session,
    status: 'published',
    published_at: now,
    updated_at: now,
  };
  const next: BusinessSessionDetail = { session: updated, orders_summary: detail.orders_summary };
  addSessionMock(next);
  return updated;
}

async function defaultCancelSession(id: string): Promise<BusinessSession> {
  const detail = requireDetail(id);
  if (detail.session.status === 'cancelled') {
    throw new ApiError({ code: 'INVALID_STATE_TRANSITION', status: 409, message: '场次已取消' });
  }
  const updated: BusinessSession = {
    ...detail.session,
    status: 'cancelled',
    updated_at: nowIso(),
  };
  addSessionMock({ session: updated, orders_summary: detail.orders_summary });
  return updated;
}

async function defaultChangeSessionLocation(
  id: string,
  body: { address: string; lat?: number; lng?: number; reason?: string },
): Promise<BusinessSession> {
  if (!body.address.trim()) {
    throw validation('地点变更参数校验失败', { address: '必填' });
  }
  const detail = requireDetail(id);
  const updated: BusinessSession = {
    ...detail.session,
    address: body.address.trim(),
    lat: body.lat ?? detail.session.lat,
    lng: body.lng ?? detail.session.lng,
    updated_at: nowIso(),
  };
  addSessionMock({ session: updated, orders_summary: detail.orders_summary });
  return updated;
}

async function defaultPatchSessionMenuItem(
  id: string,
  body: SessionMenuItemUpdateRequest,
): Promise<SessionMenuItem> {
  for (const detail of merchantState.sessionDetails.values()) {
    const items = detail.session.items ?? [];
    const index = items.findIndex((item) => item.id === id);
    if (index >= 0) {
      const prev = items[index];
      const totalQty = body.total_qty ?? prev.total_qty;
      const soldQty = prev.sold_qty;
      const updated: SessionMenuItem = {
        ...prev,
        price_fen: body.price_fen ?? prev.price_fen,
        total_qty: totalQty,
        remaining_qty: Math.max(totalQty - soldQty, 0),
        is_sold_out: body.is_sold_out ?? prev.is_sold_out ?? false,
        status: body.status ?? prev.status,
        updated_at: nowIso(),
      };
      if (soldQty >= totalQty) {
        updated.is_sold_out = true;
      }
      const nextItems = items.map((item) => (item.id === id ? updated : item));
      addSessionMock({
        session: { ...detail.session, items: nextItems },
        orders_summary: detail.orders_summary,
      });
      return updated;
    }
  }
  throw notFound('场次菜品不存在');
}

async function defaultGetPrepSummary(sessionId: string): Promise<PrepSummary> {
  const stored = merchantState.prepSummaries.get(sessionId);
  if (stored) {
    return stored;
  }
  const detail = requireDetail(sessionId);
  return {
    session_id: sessionId,
    session_item_summary: (detail.session.items ?? []).map((item) => ({
      name: item.name,
      sold_qty: item.sold_qty,
      total_qty: item.total_qty,
    })),
    slot_summary: (detail.session.slots ?? []).map((slot) => ({
      slot_id: slot.id,
      party_count: 0,
      booking_count: 0,
    })),
    generated_at: nowIso(),
  };
}

async function defaultListTimeSlots(sessionId?: string): Promise<TimeSlot[]> {
  if (sessionId) {
    return [...(merchantState.timeSlotsBySession.get(sessionId) ?? [])];
  }
  return Array.from(merchantState.timeSlotsBySession.values()).flat();
}

async function defaultUpdateTimeSlots(
  items: Array<{ id: string; capacity?: number; status?: string }>,
): Promise<TimeSlot[]> {
  const updated: TimeSlot[] = [];
  for (const patch of items) {
    let found = false;
    for (const [sessionId, slots] of merchantState.timeSlotsBySession.entries()) {
      const index = slots.findIndex((slot) => slot.id === patch.id);
      if (index < 0) continue;
      const prev = slots[index];
      const next: TimeSlot = {
        ...prev,
        capacity: patch.capacity ?? prev.capacity,
        status: (patch.status as TimeSlot['status']) ?? prev.status,
        updated_at: nowIso(),
      };
      if (next.status === 'active' && next.capacity <= (next.booked_count ?? 0)) {
        next.status = 'full';
      }
      slots[index] = next;
      merchantState.timeSlotsBySession.set(sessionId, slots);
      const detail = merchantState.sessionDetails.get(sessionId);
      if (detail) {
        merchantState.sessionDetails.set(sessionId, {
          ...detail,
          session: { ...detail.session, slots: [...slots] },
        });
      }
      updated.push(next);
      found = true;
      break;
    }
    if (!found) {
      throw notFound('时段不存在');
    }
  }
  return updated;
}

async function defaultListMerchantOrders(query?: {
  page?: number;
  page_size?: number;
  session_id?: string;
  status?: string;
  slot_id?: string;
}): Promise<PageOfBooking> {
  const list = merchantState.orders.filter(
    (order) =>
      (!query?.session_id || order.session_id === query.session_id) &&
      (!query?.status || order.status === query.status) &&
      (!query?.slot_id || order.slot_id === query.slot_id),
  );
  return pageOf(list, query) as PageOfBooking;
}

async function defaultConfirmMerchantOrder(id: string): Promise<Booking> {
  const order = merchantState.orders.find((item) => item.id === id);
  if (!order) {
    throw notFound('订单不存在');
  }
  if (order.status !== 'paid') {
    throw new ApiError({ code: 'INVALID_STATE_TRANSITION', status: 409, message: '当前订单状态不可确认' });
  }
  return updateOrderStatus(id, { status: 'confirmed', updated_at: nowIso() });
}

async function defaultGetBookingDetail(id: string): Promise<BookingDetail> {
  const stored = merchantState.bookingDetails.get(id);
  if (stored) {
    return stored;
  }
  const order = merchantState.orders.find((item) => item.id === id);
  if (!order) {
    throw notFound('订单不存在');
  }
  return {
    booking: order,
    payment: null,
    refunds: merchantState.listingRefunds.filter((refund) => refund.booking_id === id),
    redemption: null,
  };
}

async function defaultCancelBooking(
  id: string,
  _body: CancelBookingRequest = {},
): Promise<CancelBookingResponse> {
  const order = merchantState.orders.find((item) => item.id === id);
  if (!order) {
    throw notFound('订单不存在');
  }
  let refund: CancelBookingResponse['refund'] = null;
  if (order.status === 'paid' || order.status === 'confirmed') {
    refund = makeRefund(order, order.payable_amount_fen, '订单取消退款');
  }
  const updated = updateOrderStatus(id, { status: 'cancelled', cancelled_at: nowIso() });
  return { booking: updated, refund };
}

async function defaultRequestBookingRefund(
  id: string,
  body: RefundBookingRequest,
  idempotencyKey?: string,
): Promise<RefundBookingResponse> {
  const order = merchantState.orders.find((item) => item.id === id);
  if (!order) {
    throw notFound('订单不存在');
  }
  if (order.status === 'redeemed') {
    throw new ApiError({ code: 'FORBIDDEN', status: 403, message: '已核销订单仅平台管理员可退款' });
  }
  const key = idempotencyKey || body.idempotency_key || `refund-${id}`;
  const existing = merchantState.refundsByKey.get(key);
  if (existing) {
    return { refund: existing, booking: order };
  }
  const amount = body.amount_fen ?? order.payable_amount_fen;
  if (amount <= 0) {
    throw validation('退款金额必须大于 0', { amount_fen: '必须大于 0' });
  }
  const refund = makeRefund(order, amount, body.reason);
  merchantState.refundsByKey.set(key, refund);
  const updated = updateOrderStatus(id, { status: 'refund_pending' });
  return { refund, booking: updated };
}

const REDEEM_BLOCK_REASONS: Record<string, string> = {
  pending_payment: '订单未支付，不可核销',
  paid: '订单已支付，待商户确认接单；确认接单并核销后可完成核销',
  refund_pending: '订单退款中，不可核销',
  refunded: '订单已退款，不可核销',
  cancelled: '订单已取消，不可核销',
  expired: '订单已过期，不可核销',
  closed_no_show: '订单已爽约关闭，不可核销',
  redeemed: '订单已核销，不可重复核销',
};

async function defaultLookupRedemption(code: string): Promise<RedemptionLookupResponse> {
  const override = merchantState.redemptionLookupOverrides.get(code);
  if (override) {
    return override;
  }
  const mappedBookingNo = merchantState.redeemTokens.get(code);
  const booking = merchantState.orders.find(
    (item) => item.booking_no === (mappedBookingNo ?? code),
  );
  if (!booking) {
    throw notFound('订单不存在或不属于当前商户');
  }
  if (booking.status === 'confirmed') {
    return { booking, can_redeem: true, requires_order_confirm: false };
  }
  if (booking.status === 'paid') {
    return {
      booking,
      can_redeem: false,
      requires_order_confirm: true,
      reason: REDEEM_BLOCK_REASONS.paid,
    };
  }
  return {
    booking,
    can_redeem: false,
    requires_order_confirm: false,
    reason: REDEEM_BLOCK_REASONS[booking.status] ?? '订单当前状态不可核销',
  };
}

async function defaultRedeemMerchant(body: MerchantRedeemRequest): Promise<RedeemBookingResponse> {
  const code = body.booking_no?.trim() || body.redeem_token?.trim() || '';
  if (!code) {
    throw validation('请提供订单号或核销凭证');
  }
  const bookingNo = body.booking_no?.trim() || merchantState.redeemTokens.get(code) || '';
  const order = merchantState.orders.find((item) => item.booking_no === bookingNo);
  if (!order) {
    throw notFound('订单不存在');
  }
  if (order.status === 'redeemed') {
    throw new ApiError({ code: 'ALREADY_REDEEMED', status: 409, message: '订单已核销，不可重复核销' });
  }
  if (order.status === 'paid') {
    if (body.confirm_order !== true) {
      throw new ApiError({
        code: 'INVALID_STATE_TRANSITION',
        status: 409,
        message: '订单待接单，请先确认接单后再核销',
      });
    }
    updateOrderStatus(order.id, { status: 'confirmed' });
  } else if (order.status !== 'confirmed') {
    throw new ApiError({
      code: 'INVALID_STATE_TRANSITION',
      status: 409,
      message: REDEEM_BLOCK_REASONS[order.status] ?? '订单当前状态不可核销',
    });
  }
  const now = nowIso();
  const updated = updateOrderStatus(order.id, { status: 'redeemed', redeemed_at: now });
  return {
    booking: updated,
    redemption: {
      id: nextMerchantId('redemption'),
      booking_id: order.id,
      merchant_id: merchantState.merchantId,
      code,
      redeemed_by: 'user-1',
      redeemed_at: now,
      created_at: now,
    },
  };
}

async function defaultGetMerchantDashboard(): Promise<MerchantDashboardResponse> {
  if (merchantState.dashboard) {
    return merchantState.dashboard;
  }
  throw new ApiError({ code: 'NOT_IMPLEMENTED', status: 501, message: '功能开发中，敬请期待' });
}

async function defaultGetMerchantProfile(): Promise<Merchant> {
  return {
    id: merchantState.merchantId,
    name: '测试商户',
    category: '夜宵',
    status: 'active',
  } as unknown as Merchant;
}

export const listDishes = vi.fn(defaultListDishes);
export const createDish = vi.fn(defaultCreateDish);
export const updateDish = vi.fn(defaultUpdateDish);
export const listSessions = vi.fn(defaultListSessions);
export const getSession = vi.fn(defaultGetSession);
export const createSession = vi.fn(defaultCreateSession);
export const updateSession = vi.fn(defaultUpdateSession);
export const copySession = vi.fn(defaultCopySession);
export const publishSession = vi.fn(defaultPublishSession);
export const cancelSession = vi.fn(defaultCancelSession);
export const changeSessionLocation = vi.fn(defaultChangeSessionLocation);
export const patchSessionMenuItem = vi.fn(defaultPatchSessionMenuItem);
export const getPrepSummary = vi.fn(defaultGetPrepSummary);
export const listTimeSlots = vi.fn(defaultListTimeSlots);
export const updateTimeSlots = vi.fn(defaultUpdateTimeSlots);
export const listMerchantOrders = vi.fn(defaultListMerchantOrders);
export const confirmMerchantOrder = vi.fn(defaultConfirmMerchantOrder);
export const getBookingDetail = vi.fn(defaultGetBookingDetail);
export const cancelBooking = vi.fn(defaultCancelBooking);
export const requestBookingRefund = vi.fn(defaultRequestBookingRefund);
export const lookupRedemption = vi.fn(defaultLookupRedemption);
export const redeemMerchant = vi.fn(defaultRedeemMerchant);
export const getMerchantDashboard = vi.fn(defaultGetMerchantDashboard);
export const getMerchantProfile = vi.fn(defaultGetMerchantProfile);

/** 重置商户交易 mock 状态与实现（供组件测试 beforeEach 调用）。 */
export function resetMerchantTradeMock(): void {
  resetMerchantState();
  listDishes.mockReset().mockImplementation(defaultListDishes);
  createDish.mockReset().mockImplementation(defaultCreateDish);
  updateDish.mockReset().mockImplementation(defaultUpdateDish);
  listSessions.mockReset().mockImplementation(defaultListSessions);
  getSession.mockReset().mockImplementation(defaultGetSession);
  createSession.mockReset().mockImplementation(defaultCreateSession);
  updateSession.mockReset().mockImplementation(defaultUpdateSession);
  copySession.mockReset().mockImplementation(defaultCopySession);
  publishSession.mockReset().mockImplementation(defaultPublishSession);
  cancelSession.mockReset().mockImplementation(defaultCancelSession);
  changeSessionLocation.mockReset().mockImplementation(defaultChangeSessionLocation);
  patchSessionMenuItem.mockReset().mockImplementation(defaultPatchSessionMenuItem);
  getPrepSummary.mockReset().mockImplementation(defaultGetPrepSummary);
  listTimeSlots.mockReset().mockImplementation(defaultListTimeSlots);
  updateTimeSlots.mockReset().mockImplementation(defaultUpdateTimeSlots);
  listMerchantOrders.mockReset().mockImplementation(defaultListMerchantOrders);
  confirmMerchantOrder.mockReset().mockImplementation(defaultConfirmMerchantOrder);
  getBookingDetail.mockReset().mockImplementation(defaultGetBookingDetail);
  cancelBooking.mockReset().mockImplementation(defaultCancelBooking);
  requestBookingRefund.mockReset().mockImplementation(defaultRequestBookingRefund);
  lookupRedemption.mockReset().mockImplementation(defaultLookupRedemption);
  redeemMerchant.mockReset().mockImplementation(defaultRedeemMerchant);
  getMerchantDashboard.mockReset().mockImplementation(defaultGetMerchantDashboard);
  getMerchantProfile.mockReset().mockImplementation(defaultGetMerchantProfile);
}
