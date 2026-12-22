/**
 * 商户工作台交易与场次接口（T09 / T10 / T15 契约，经 packages/api-client 统一发出）。
 * 不直接拼接接口路径或手写 fetch；错误由 executeApiCall 归一化为 ApiError。
 */

import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';

type Schemas = components['schemas'];

export type Dish = Schemas['Dish'];
export type PageOfDish = Schemas['PageOfDish'];
export type DishUpsertRequest = Schemas['DishUpsertRequest'];
export type BusinessSession = Schemas['BusinessSession'];
export type BusinessSessionDetail = Schemas['BusinessSessionDetail'];
export type PageOfBusinessSession = Schemas['PageOfBusinessSession'];
export type SessionUpsertRequest = Schemas['SessionUpsertRequest'];
export type SessionMenuItem = Schemas['SessionMenuItem'];
export type SessionMenuItemUpdateRequest = Schemas['SessionMenuItemUpdateRequest'];
export type TimeSlot = Schemas['TimeSlot'];
export type PrepSummary = Schemas['PrepSummary'];
export type Booking = Schemas['Booking'];
export type PageOfBooking = Schemas['PageOfBooking'];
export type BookingDetail = Schemas['BookingDetail'];
export type RefundBookingRequest = Schemas['RefundBookingRequest'];
export type RefundBookingResponse = Schemas['RefundBookingResponse'];
export type CancelBookingRequest = Schemas['CancelBookingRequest'];
export type CancelBookingResponse = Schemas['CancelBookingResponse'];
export type RedemptionLookupResponse = Schemas['RedemptionLookupResponse'];
export type MerchantRedeemRequest = Schemas['MerchantRedeemRequest'];
export type RedeemBookingResponse = Schemas['RedeemBookingResponse'];
export type MerchantDashboardResponse = Schemas['MerchantDashboardResponse'];
export type Merchant = Schemas['Merchant'];

// ---- 菜品库 ----

export function listDishes(query?: { page?: number; page_size?: number }): Promise<PageOfDish> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/dishes', { params: { query: query ?? {} } })) as ApiCallResult<PageOfDish>,
  );
}

export function createDish(body: DishUpsertRequest): Promise<Dish> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/dishes', { body })) as ApiCallResult<Dish>,
  );
}

export function updateDish(id: string, body: DishUpsertRequest): Promise<Dish> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/merchant/dishes/{id}', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<Dish>,
  );
}

// ---- 营业场次 ----

export function listSessions(query?: {
  page?: number;
  page_size?: number;
  status?: string;
  from?: string;
  to?: string;
}): Promise<PageOfBusinessSession> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/sessions', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfBusinessSession>,
  );
}

export function getSession(id: string): Promise<BusinessSessionDetail> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/sessions/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<BusinessSessionDetail>,
  );
}

export function createSession(body: SessionUpsertRequest): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/sessions', { body })) as ApiCallResult<BusinessSession>,
  );
}

export function updateSession(id: string, body: SessionUpsertRequest): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/merchant/sessions/{id}', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<BusinessSession>,
  );
}

export function copySession(body: {
  day?: string;
  start_at?: string;
  end_at?: string;
} = {}): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/sessions/copy', {
        body: body as Record<string, unknown>,
      })) as ApiCallResult<BusinessSession>,
  );
}

export function publishSession(id: string): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/sessions/{id}/publish', {
        params: { path: { id } },
      })) as ApiCallResult<BusinessSession>,
  );
}

export function cancelSession(id: string, reason?: string): Promise<BusinessSession> {
  const body: Record<string, unknown> = {};
  if (reason && reason.trim()) {
    body.reason = reason.trim();
  }
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/sessions/{id}/cancel', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<BusinessSession>,
  );
}

export function changeSessionLocation(
  id: string,
  body: { address: string; lat?: number; lng?: number; reason?: string },
): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/merchant/sessions/{id}/location', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<BusinessSession>,
  );
}

export function patchSessionMenuItem(
  id: string,
  body: SessionMenuItemUpdateRequest,
): Promise<SessionMenuItem> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/merchant/session-menu-items/{id}', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<SessionMenuItem>,
  );
}

export function getPrepSummary(sessionId: string): Promise<PrepSummary> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/sessions/{id}/prep-summary', {
        params: { path: { id: sessionId } },
      })) as ApiCallResult<PrepSummary>,
  );
}

// ---- 时段 ----

export function listTimeSlots(sessionId?: string): Promise<TimeSlot[]> {
  const query: Record<string, string> = {};
  if (sessionId) {
    query.session_id = sessionId;
  }
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/time-slots', { params: { query } })) as ApiCallResult<TimeSlot[]>,
  );
}

export function updateTimeSlots(
  items: Array<{ id: string; capacity?: number; status?: string }>,
): Promise<TimeSlot[]> {
  return executeApiCall(
    async () =>
      (await api.PATCH('/v1/merchant/time-slots', {
        body: { items } as unknown as Record<string, unknown>,
      })) as ApiCallResult<TimeSlot[]>,
  );
}

// ---- 订单 / 确认 / 取消 / 退款 ----

export function listMerchantOrders(query?: {
  page?: number;
  page_size?: number;
  session_id?: string;
  status?: string;
  slot_id?: string;
}): Promise<PageOfBooking> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/orders', {
        params: { query: query ?? {} },
      })) as ApiCallResult<PageOfBooking>,
  );
}

export function confirmMerchantOrder(id: string): Promise<Booking> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/orders/{id}/confirm', {
        params: { path: { id } },
      })) as ApiCallResult<Booking>,
  );
}

export function getBookingDetail(id: string): Promise<BookingDetail> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/bookings/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<BookingDetail>,
  );
}

export function cancelBooking(id: string, body: CancelBookingRequest = {}): Promise<CancelBookingResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/cancel', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<CancelBookingResponse>,
  );
}

export function requestBookingRefund(
  id: string,
  body: RefundBookingRequest,
  idempotencyKey?: string,
): Promise<RefundBookingResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/refund', {
        params: { path: { id }, header: idempotencyKey ? { 'Idempotency-Key': idempotencyKey } : undefined },
        body,
      })) as ApiCallResult<RefundBookingResponse>,
  );
}

// ---- 核销 ----

export function lookupRedemption(code: string): Promise<RedemptionLookupResponse> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/redemptions/lookup', {
        params: { query: { code } },
      })) as ApiCallResult<RedemptionLookupResponse>,
  );
}

export function redeemMerchant(body: MerchantRedeemRequest): Promise<RedeemBookingResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchant/redemptions', { body })) as ApiCallResult<RedeemBookingResponse>,
  );
}

// ---- 商户看板与资料 ----

export function getMerchantDashboard(query?: {
  from?: string;
  to?: string;
}): Promise<MerchantDashboardResponse> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchant/dashboard', {
        params: { query: query ?? {} },
      })) as ApiCallResult<MerchantDashboardResponse>,
  );
}

export function getMerchantProfile(): Promise<Merchant> {
  return executeApiCall(
    async () => (await api.GET('/v1/merchant/profile')) as ApiCallResult<Merchant>,
  );
}
