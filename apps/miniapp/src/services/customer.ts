/**
 * 顾客端业务接口访问层（T12；NE-02-01 / NE-03 / NE-04）。
 *
 * 全部经 packages/api-client 的 api 单例与 executeApiCall 统一解包、错误归一化；
 * 页面与组件禁止直接 fetch / Taro.request 或硬编码接口路径。
 */

import { executeApiCall, type ApiCallResult, type components } from 'api-client';
import { api } from './api';

type Schemas = components['schemas'];

export type RuleSnapshot = Schemas['RuleSnapshot'];
export type MerchantPublic = Schemas['MerchantPublic'];
export type MerchantTodayResponse = Schemas['MerchantTodayResponse'];
export type BusinessSession = Schemas['BusinessSession'];
export type SessionMenuItem = Schemas['SessionMenuItem'];
export type TimeSlot = Schemas['TimeSlot'];
export type ContentPost = Schemas['ContentPost'];
export type CreateBookingRequest = Schemas['CreateBookingRequest'];
export type CreateBookingResponse = Schemas['CreateBookingResponse'];
export type Booking = Schemas['Booking'];
export type BookingDetail = Schemas['BookingDetail'];
export type Payment = Schemas['Payment'];
export type Refund = Schemas['Refund'];
export type RefundBookingRequest = Schemas['RefundBookingRequest'];
export type RefundBookingResponse = Schemas['RefundBookingResponse'];
export type CancelBookingRequest = Schemas['CancelBookingRequest'];
export type CancelBookingResponse = Schemas['CancelBookingResponse'];
export type RedeemTokenResponse = Schemas['RedeemTokenResponse'];
export type Review = Schemas['Review'];
export type CreateReviewRequest = Schemas['CreateReviewRequest'];
export type CoCreationIdea = Schemas['CoCreationIdea'];
export type IdeaCreateRequest = Schemas['IdeaCreateRequest'];
export type IdeaComment = Schemas['IdeaComment'];
export type CommentRequest = Schemas['CommentRequest'];
export type ShareCardResolveResponse = Schemas['ShareCardResolveResponse'];
export type ShareEventRequest = Schemas['ShareEventRequest'];
export type AcceptedResponse = Schemas['AcceptedResponse'];
export type MerchantSummary = Schemas['MerchantSummary'];
export type PageOfBooking = Schemas['PageOfBooking'];
export type PageOfCoCreationIdea = Schemas['PageOfCoCreationIdea'];
export type PageOfBusinessSession = Schemas['PageOfBusinessSession'];
export type PageOfMerchantSummary = Schemas['PageOfMerchantSummary'];
export type FollowState = Schemas['FollowState'];

const RETRYABLE_PAYMENT_STATUSES = new Set(['pending']);

/** GET /v1/merchants/{id}/today：商户今日主页（公开）。 */
export function fetchMerchantToday(merchantId: string): Promise<MerchantTodayResponse> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchants/{id}/today', {
        params: { path: { id: merchantId } },
      })) as ApiCallResult<MerchantTodayResponse>,
  );
}

/** GET /v1/merchants/{id}：商户公开信息。 */
export function fetchMerchantPublic(merchantId: string): Promise<MerchantPublic> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchants/{id}', {
        params: { path: { id: merchantId } },
      })) as ApiCallResult<MerchantPublic>,
  );
}

/** GET /v1/merchants/{id}/sessions：商户公开场次列表。 */
export function fetchMerchantSessions(merchantId: string): Promise<PageOfBusinessSession> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchants/{id}/sessions', {
        params: { path: { id: merchantId }, query: { page: 1, page_size: 20 } },
      })) as ApiCallResult<PageOfBusinessSession>,
  );
}

/** GET /v1/merchants/{id}/sessions/{sid}：公开场次详情（含菜品与时段）。 */
export function fetchPublicSession(merchantId: string, sessionId: string): Promise<BusinessSession> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/merchants/{id}/sessions/{sid}', {
        params: { path: { id: merchantId, sid: sessionId } },
      })) as ApiCallResult<BusinessSession>,
  );
}

/** POST /v1/merchants/{id}/follow：关注商户。 */
export function followMerchant(merchantId: string): Promise<FollowState> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/merchants/{id}/follow', {
        params: { path: { id: merchantId } },
      })) as ApiCallResult<FollowState>,
  );
}

/** DELETE /v1/merchants/{id}/follow：取消关注。 */
export function unfollowMerchant(merchantId: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/merchants/{id}/follow', {
        params: { path: { id: merchantId } },
      })) as ApiCallResult<void>,
  );
}

/** GET /v1/users/me/follows：我关注的商户。 */
export function fetchMyFollows(): Promise<PageOfMerchantSummary> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/users/me/follows', {
        params: { query: { page: 1, page_size: 20 } },
      })) as ApiCallResult<PageOfMerchantSummary>,
  );
}

/** POST /v1/share-cards/{token}/resolve：解析分享卡落地参数（公开；带令牌时自动加入白名单）。 */
export function resolveShareCard(token: string): Promise<ShareCardResolveResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/share-cards/{token}/resolve', {
        params: { path: { token } },
        body: {},
      })) as ApiCallResult<ShareCardResolveResponse>,
  );
}

/** POST /v1/share-events：上报分享/浏览/点击/下单归因事件（202）。 */
export function reportShareEvent(body: ShareEventRequest): Promise<AcceptedResponse> {
  return executeApiCall(
    async () => (await api.POST('/v1/share-events', { body })) as ApiCallResult<AcceptedResponse>,
  );
}

/** POST /v1/bookings：创建预订（Idempotency-Key 头 + 请求体幂等键）。 */
export function createBooking(
  body: CreateBookingRequest,
  idempotencyKey: string,
): Promise<CreateBookingResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings', {
        params: { header: { 'Idempotency-Key': idempotencyKey } },
        body,
      })) as ApiCallResult<CreateBookingResponse>,
  );
}

/** GET /v1/bookings：我的订单列表。 */
export function fetchBookings(query?: { status?: string; page?: number; page_size?: number }): Promise<PageOfBooking> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/bookings', {
        params: { query: { page: query?.page ?? 1, page_size: query?.page_size ?? 50, status: query?.status } },
      })) as ApiCallResult<PageOfBooking>,
  );
}

/** GET /v1/bookings/{id}：订单详情（含支付/退款/核销/变更通知标记）。 */
export function fetchBookingDetail(id: string): Promise<BookingDetail> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/bookings/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<BookingDetail>,
  );
}

/** POST /v1/bookings/{id}/cancel：取消订单（按规则快照计算退款）。 */
export function cancelBooking(id: string, reason?: string): Promise<CancelBookingResponse> {
  const body: CancelBookingRequest = reason?.trim() ? { reason: reason.trim() } : {};
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/cancel', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<CancelBookingResponse>,
  );
}

/** POST /v1/bookings/{id}/refund：申请退款（Idempotency-Key 头 + 请求体）。 */
export function requestBookingRefund(
  id: string,
  body: RefundBookingRequest,
  idempotencyKey: string,
): Promise<RefundBookingResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/refund', {
        params: { path: { id }, header: { 'Idempotency-Key': idempotencyKey } },
        body: { ...body, idempotency_key: idempotencyKey },
      })) as ApiCallResult<RefundBookingResponse>,
  );
}

/** POST /v1/bookings/{id}/acknowledge-change：确认知悉地点/时间变更。 */
export function acknowledgeBookingChange(id: string): Promise<Booking> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/acknowledge-change', {
        params: { path: { id } },
      })) as ApiCallResult<Booking>,
  );
}

/** POST /v1/bookings/{id}/redeem-token：生成短期核销凭证（支付成功后 paid/confirmed 均可出码；已核销 410 GONE）。 */
export function fetchRedeemToken(id: string): Promise<RedeemTokenResponse> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/redeem-token', {
        params: { path: { id } },
      })) as ApiCallResult<RedeemTokenResponse>,
  );
}

/** GET /v1/payments/{id}：查询支付单。 */
export function fetchPayment(id: string): Promise<Payment> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/payments/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<Payment>,
  );
}

/** POST /v1/payments/{id}/mock-confirm：模拟支付成功回调（mock 渠道、非生产、幂等）。 */
export function mockConfirmPayment(id: string): Promise<Payment> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/payments/{id}/mock-confirm', {
        params: { path: { id } },
      })) as ApiCallResult<Payment>,
  );
}

/** 轮询支付结果：查询 GET /v1/payments/{id} 直到终态或达到上限（默认 5 次 × 400ms）。 */
export async function waitForPaymentStatus(
  paymentId: string,
  options?: { attempts?: number; intervalMs?: number; fetcher?: (id: string) => Promise<Payment> },
): Promise<Payment> {
  const attempts = Math.max(1, options?.attempts ?? 5);
  const intervalMs = Math.max(0, options?.intervalMs ?? 400);
  const fetcher = options?.fetcher ?? fetchPayment;
  let latest: Payment | undefined;
  for (let i = 0; i < attempts; i += 1) {
    latest = await fetcher(paymentId);
    if (!RETRYABLE_PAYMENT_STATUSES.has(latest.status)) {
      return latest;
    }
    if (i < attempts - 1 && intervalMs > 0) {
      await new Promise((resolve) => setTimeout(resolve, intervalMs));
    }
  }
  return latest as Payment;
}

/** POST /v1/bookings/{id}/review：提交评价（仅本人已核销订单）。 */
export function submitBookingReview(bookingId: string, body: CreateReviewRequest): Promise<Review> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/bookings/{id}/review', {
        params: { path: { id: bookingId } },
        body,
      })) as ApiCallResult<Review>,
  );
}

/** GET /v1/ideas：公开共创提议列表（可选 merchant_id / status）。 */
export function fetchIdeas(query?: {
  merchant_id?: string;
  status?: string;
  page?: number;
  page_size?: number;
}): Promise<PageOfCoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ideas', {
        params: {
          query: {
            page: query?.page ?? 1,
            page_size: query?.page_size ?? 50,
            merchant_id: query?.merchant_id || undefined,
            status: query?.status || undefined,
          },
        },
      })) as ApiCallResult<PageOfCoCreationIdea>,
  );
}

/** GET /v1/ideas/{id}：提议详情。 */
export function fetchIdea(id: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.GET('/v1/ideas/{id}', {
        params: { path: { id } },
      })) as ApiCallResult<CoCreationIdea>,
  );
}

/** POST /v1/ideas：提交共创提议。 */
export function createIdea(body: IdeaCreateRequest): Promise<CoCreationIdea> {
  return executeApiCall(
    async () => (await api.POST('/v1/ideas', { body })) as ApiCallResult<CoCreationIdea>,
  );
}

/** POST /v1/ideas/{id}/votes：投票支持（幂等，返回最新计数与 voted_by_me）。 */
export function voteIdea(id: string): Promise<CoCreationIdea> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ideas/{id}/votes', {
        params: { path: { id } },
      })) as ApiCallResult<CoCreationIdea>,
  );
}

/** DELETE /v1/ideas/{id}/votes：取消投票（204 幂等）。 */
export function unvoteIdea(id: string): Promise<void> {
  return executeApiCall(
    async () =>
      (await api.DELETE('/v1/ideas/{id}/votes', {
        params: { path: { id } },
      })) as ApiCallResult<void>,
  );
}

/** POST /v1/ideas/{id}/comments：评论提议。 */
export function commentIdea(id: string, body: CommentRequest): Promise<IdeaComment> {
  return executeApiCall(
    async () =>
      (await api.POST('/v1/ideas/{id}/comments', {
        params: { path: { id } },
        body,
      })) as ApiCallResult<IdeaComment>,
  );
}
