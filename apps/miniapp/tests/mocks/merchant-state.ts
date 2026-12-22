import type {
  Booking,
  BookingDetail,
  BusinessSession,
  BusinessSessionDetail,
  Dish,
  MerchantDashboardResponse,
  PrepSummary,
  RedemptionLookupResponse,
  RefundBookingResponse,
  TimeSlot,
} from '../../src/services/merchant-trade';
import type {
  CoCreationIdea,
  ContentPost,
  MediaAsset,
  Review,
  ShareCard,
} from '../../src/services/merchant-content';

type Refund = NonNullable<RefundBookingResponse['refund']>;

/**
 * 组件测试用商户工作台内存状态（真实服务/真实 API 行为由 tests/integration 覆盖）。
 * 各测试通过 `merchantState` 注入种子数据与错误场景。
 */
export const merchantState = {
  merchantId: 'm-1',
  dishes: [] as Dish[],
  sessions: [] as BusinessSession[],
  sessionDetails: new Map<string, BusinessSessionDetail>(),
  timeSlotsBySession: new Map<string, TimeSlot[]>(),
  orders: [] as Booking[],
  bookingDetails: new Map<string, BookingDetail>(),
  prepSummaries: new Map<string, PrepSummary>(),
  refundsByKey: new Map<string, Refund>(),
  listingRefunds: [] as Refund[],
  redeemTokens: new Map<string, string>(),
  redemptionLookupOverrides: new Map<string, RedemptionLookupResponse>(),
  contents: [] as ContentPost[],
  ideas: [] as CoCreationIdea[],
  reviews: [] as Review[],
  shareCards: [] as ShareCard[],
  mediaAssets: [] as MediaAsset[],
  dashboard: null as MerchantDashboardResponse | null,
  counters: {} as Record<string, number>,
};

export function nextMerchantId(prefix: string): string {
  const next = (merchantState.counters[prefix] ?? 0) + 1;
  merchantState.counters[prefix] = next;
  return `${prefix}-${next}`;
}

export function addSessionMock(detail: BusinessSessionDetail): void {
  const session = detail.session;
  merchantState.sessions = [session, ...merchantState.sessions.filter((item) => item.id !== session.id)];
  merchantState.sessionDetails.set(session.id, detail);
  if (session.slots) {
    merchantState.timeSlotsBySession.set(session.id, session.slots);
  }
}

export function resetMerchantState(): void {
  merchantState.merchantId = 'm-1';
  merchantState.dishes = [];
  merchantState.sessions = [];
  merchantState.sessionDetails = new Map();
  merchantState.timeSlotsBySession = new Map();
  merchantState.orders = [];
  merchantState.bookingDetails = new Map();
  merchantState.prepSummaries = new Map();
  merchantState.refundsByKey = new Map();
  merchantState.listingRefunds = [];
  merchantState.redeemTokens = new Map();
  merchantState.redemptionLookupOverrides = new Map();
  merchantState.contents = [];
  merchantState.ideas = [];
  merchantState.reviews = [];
  merchantState.shareCards = [];
  merchantState.mediaAssets = [];
  merchantState.dashboard = null;
  merchantState.counters = {};
}

export type { Booking, Refund };
