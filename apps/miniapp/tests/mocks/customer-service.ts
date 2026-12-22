import { vi } from 'vitest';

/**
 * 顾客端业务服务替身（组件测试隔离真实请求；真实链路见 tests/integration）。
 * 测试可直接修改 customerMockState，或用 vi.mocked(fn).mockRejectedValueOnce 注入错误。
 */

export const MOCK_RULE_SNAPSHOT = {
  deposit_ratio_bp: 2000,
  cancel_cutoff_hours: 0,
  refund_policy_text:
    '开席前顾客通过小程序通知商户取消并通知到商户的，全额退还订金；商户取消或变更地点的，全额退还订金。',
  missed_policy_text: '开席后未到店（爽约）的，订金不予退还。',
  rule_version: 'v1',
};

export const MOCK_MERCHANT = {
  id: 'm_test_1',
  name: 'TEST_夜宵小馆',
  category: '夜宵',
  description: 'TEST_商户简介',
  address: 'TEST_上海市测试路 1 号',
  following: false,
};

export const MOCK_SESSION = {
  id: 's_test_1',
  merchant_id: 'm_test_1',
  day: '2026-12-22',
  title: 'TEST_冬至夜宵场',
  start_at: '2026-12-22T11:00:00Z',
  end_at: '2026-12-22T14:00:00Z',
  address: 'TEST_上海市测试路 1 号',
  status: 'published',
  rule_snapshot: MOCK_RULE_SNAPSHOT,
  items: [
    {
      id: 'mi_1',
      session_id: 's_test_1',
      dish_id: 'd_1',
      name: 'TEST_招牌烤串',
      price_fen: 8800,
      total_qty: 20,
      sold_qty: 10,
      remaining_qty: 10,
      is_sold_out: false,
      status: 'active',
    },
    {
      id: 'mi_2',
      session_id: 's_test_1',
      dish_id: 'd_2',
      name: 'TEST_售罄小食',
      price_fen: 3800,
      total_qty: 5,
      sold_qty: 5,
      remaining_qty: 0,
      is_sold_out: true,
      status: 'active',
    },
  ],
  slots: [
    {
      id: 'slot_1',
      session_id: 's_test_1',
      start_at: '2026-12-22T11:00:00Z',
      end_at: '2026-12-22T12:00:00Z',
      capacity: 10,
      booked_count: 2,
      status: 'active',
    },
    {
      id: 'slot_2',
      session_id: 's_test_1',
      start_at: '2026-12-22T12:00:00Z',
      end_at: '2026-12-22T13:00:00Z',
      capacity: 10,
      booked_count: 10,
      status: 'full',
    },
  ],
};

export const MOCK_BOOKING = {
  id: 'b_test_1',
  created_at: '2026-12-22T08:00:00Z',
  updated_at: '2026-12-22T08:00:00Z',
  booking_no: 'BK202612220001',
  merchant_id: 'm_test_1',
  session_id: 's_test_1',
  slot_id: 'slot_1',
  user_id: 'u_test_1',
  status: 'pending_payment',
  party_size: 2,
  contact_name: 'TEST_顾客',
  contact_phone: '13800000000',
  items_amount_fen: 8800,
  deposit_amount_fen: 1760,
  payable_amount_fen: 7040,
  refunded_amount_fen: 0,
  rule_snapshot: MOCK_RULE_SNAPSHOT,
  items: [
    {
      id: 'bi_1',
      booking_id: 'b_test_1',
      session_menu_item_id: 'mi_1',
      name: 'TEST_招牌烤串',
      qty: 1,
      unit_price_fen: 8800,
      subtotal_fen: 8800,
    },
  ],
};

export const MOCK_PAYMENT = {
  id: 'pay_test_1',
  booking_id: 'b_test_1',
  provider: 'mock',
  amount_fen: 1760,
  status: 'pending',
};

export const MOCK_IDEA = {
  id: 'idea_test_1',
  created_at: '2026-12-22T09:00:00Z',
  merchant_id: 'm_test_1',
  author_user_id: 'u_other',
  title: 'TEST_增加低辣锅底',
  description: 'TEST_照顾不吃辣的顾客',
  status: 'voting',
  vote_count: 3,
  comment_count: 1,
  voted_by_me: false,
};

export const customerMockState: {
  merchant: typeof MOCK_MERCHANT;
  session: typeof MOCK_SESSION;
  sessions: Array<typeof MOCK_SESSION>;
  today: {
    merchant: typeof MOCK_MERCHANT;
    session: typeof MOCK_SESSION | null;
    next_session: typeof MOCK_SESSION | null;
    rule_snapshot: typeof MOCK_RULE_SNAPSHOT;
    contents: unknown[];
    ideas_preview: unknown[];
  };
  shareResolve: { valid: boolean; merchant_id?: string; session_id?: string };
  booking: typeof MOCK_BOOKING;
  bookingDetail: {
    booking: typeof MOCK_BOOKING;
    payment: typeof MOCK_PAYMENT | null;
    refunds: Array<Record<string, unknown>>;
    redemption: Record<string, unknown> | null;
    review: Record<string, unknown> | null;
    change_acknowledgement_required?: boolean;
  };
  bookings: Array<typeof MOCK_BOOKING>;
  payment: typeof MOCK_PAYMENT;
  createdResponse: {
    booking: typeof MOCK_BOOKING;
    payment: { payment_id: string; provider: string; amount_fen: number; params: Record<string, unknown> };
  };
  ideas: Array<typeof MOCK_IDEA>;
  redeemToken: { redeem_token: string; expires_at: string; qr_payload: string };
  review: Record<string, unknown>;
  comment: Record<string, unknown>;
} = {
  merchant: { ...MOCK_MERCHANT },
  session: {
    ...MOCK_SESSION,
    items: MOCK_SESSION.items.map((item) => ({ ...item })),
    slots: MOCK_SESSION.slots.map((slot) => ({ ...slot })),
  },
  sessions: [],
  today: {
    merchant: { ...MOCK_MERCHANT },
    session: MOCK_SESSION,
    next_session: null,
    rule_snapshot: { ...MOCK_RULE_SNAPSHOT },
    contents: [],
    ideas_preview: [MOCK_IDEA],
  },
  shareResolve: { valid: true, merchant_id: "m_test_1", session_id: 's_test_1' },
  booking: { ...MOCK_BOOKING },
  bookingDetail: {
    booking: { ...MOCK_BOOKING },
    payment: { ...MOCK_PAYMENT },
    refunds: [],
    redemption: null,
    review: null,
    change_acknowledgement_required: false,
  },
  bookings: [{ ...MOCK_BOOKING }],
  payment: { ...MOCK_PAYMENT },
  createdResponse: {
    booking: { ...MOCK_BOOKING },
    payment: { payment_id: 'pay_test_1', provider: 'mock', amount_fen: 1760, params: {} },
  },
  ideas: [{ ...MOCK_IDEA }],
  redeemToken: {
    redeem_token: 'rdm_test_token_123',
    expires_at: '2026-12-22T10:00:00Z',
    qr_payload: 'dfredeem://rdm_test_token_123',
  },
  review: {
    id: 'rev_test_1',
    booking_id: 'b_test_1',
    merchant_id: 'm_test_1',
    user_id: 'u_test_1',
    rating: 5,
    content: '很好吃',
    images: [],
    status: 'published',
  },
  comment: {
    id: 'ic_test_1',
    idea_id: 'idea_test_1',
    user_id: 'u_test_1',
    content: '支持这个提议',
  },
};

export function resetCustomerMock(): void {
  customerMockState.merchant = { ...MOCK_MERCHANT };
  customerMockState.session = {
    ...MOCK_SESSION,
    items: MOCK_SESSION.items.map((item) => ({ ...item })),
    slots: MOCK_SESSION.slots.map((slot) => ({ ...slot })),
  };
  customerMockState.sessions = [];
  customerMockState.today = {
    merchant: { ...MOCK_MERCHANT },
    session: customerMockState.session,
    next_session: null,
    rule_snapshot: { ...MOCK_RULE_SNAPSHOT },
    contents: [],
    ideas_preview: [MOCK_IDEA],
  };
  customerMockState.shareResolve = { valid: true, merchant_id: 'm_test_1', session_id: 's_test_1' };
  customerMockState.booking = { ...MOCK_BOOKING };
  customerMockState.bookingDetail = {
    booking: { ...MOCK_BOOKING },
    payment: { ...MOCK_PAYMENT },
    refunds: [],
    redemption: null,
    review: null,
    change_acknowledgement_required: false,
  };
  customerMockState.bookings = [{ ...MOCK_BOOKING }];
  customerMockState.payment = { ...MOCK_PAYMENT };
  customerMockState.createdResponse = {
    booking: { ...MOCK_BOOKING },
    payment: { payment_id: 'pay_test_1', provider: 'mock', amount_fen: 1760, params: {} },
  };
  customerMockState.ideas = [{ ...MOCK_IDEA }];
  customerMockState.redeemToken = {
    redeem_token: 'rdm_test_token_123',
    expires_at: '2026-12-22T10:00:00Z',
    qr_payload: 'dfredeem://rdm_test_token_123',
  };
  customerMockState.review = {
    id: 'rev_test_1',
    booking_id: 'b_test_1',
    merchant_id: 'm_test_1',
    user_id: 'u_test_1',
    rating: 5,
    content: '很好吃',
    images: [],
    status: 'published',
  };
  customerMockState.comment = {
    id: 'ic_test_1',
    idea_id: 'idea_test_1',
    user_id: 'u_test_1',
    content: '支持这个提议',
  };
}

const allFns: Array<{ mockClear: () => void }> = [];

function fn<T extends (...args: never[]) => unknown>(impl: T) {
  const mock = vi.fn(impl);
  allFns.push(mock);
  return mock;
}

export function clearCustomerMockCalls(): void {
  for (const mock of allFns) {
    mock.mockClear();
  }
}

export const fetchMerchantToday = fn(async (_merchantId: string) => customerMockState.today);
export const fetchMerchantPublic = fn(async (_merchantId: string) => customerMockState.merchant);
export const fetchMerchantSessions = fn(async (_merchantId: string) => ({
  items: customerMockState.sessions.length > 0 ? customerMockState.sessions : [customerMockState.session],
  page: 1,
  page_size: 20,
  total: customerMockState.sessions.length > 0 ? customerMockState.sessions.length : 1,
}));
export const fetchPublicSession = fn(async (_merchantId: string, _sessionId: string) => customerMockState.session);
export const followMerchant = fn(async (merchantId: string) => ({ merchant_id: merchantId, following: true }));
export const unfollowMerchant = fn(async (_merchantId: string) => undefined);
export const fetchMyFollows = fn(async () => ({ items: [], page: 1, page_size: 20, total: 0 }));
export const resolveShareCard = fn(async (_token: string) => customerMockState.shareResolve);
export const reportShareEvent = fn(async (_body: unknown) => ({ job_id: 'job_test_1', status: 'accepted' as const }));
export const createBooking = fn(async (_body: unknown, _key: string) => customerMockState.createdResponse);
export const fetchBookings = fn(async (_query?: unknown) => ({
  items: customerMockState.bookings,
  page: 1,
  page_size: 50,
  total: customerMockState.bookings.length,
}));
export const fetchBookingDetail = fn(async (_id: string) => customerMockState.bookingDetail);
export const cancelBooking = fn(async (id: string, _reason?: string) => ({
  booking: { ...customerMockState.booking, id, status: 'cancelled' },
  refund: null,
}));
export const requestBookingRefund = fn(async (id: string, _body: unknown, _key: string) => ({
  refund: {
    id: 'rf_test_1',
    booking_id: id,
    payment_id: 'pay_test_1',
    amount_fen: 1760,
    status: 'pending',
    reason: '顾客因地点/时间变更申请退款',
  },
  booking: { ...customerMockState.booking, id, status: 'refund_pending' },
}));
export const acknowledgeBookingChange = fn(async (id: string) => ({
  ...customerMockState.booking,
  id,
}));
export const fetchRedeemToken = fn(async (_id: string) => customerMockState.redeemToken);
export const fetchPayment = fn(async (_id: string) => customerMockState.payment);
export const mockConfirmPayment = fn(async (_id: string) => ({ ...customerMockState.payment, status: 'paid' as const }));
export const waitForPaymentStatus = fn(async (_paymentId: string) => ({
  ...customerMockState.payment,
  status: 'paid' as const,
}));
export const submitBookingReview = fn(async (_bookingId: string, body: unknown) => ({
  ...customerMockState.review,
  ...(body as Record<string, unknown>),
}) as never);
export const fetchIdeas = fn(async (_query?: unknown) => ({
  items: customerMockState.ideas,
  page: 1,
  page_size: 50,
  total: customerMockState.ideas.length,
}));
export const fetchIdea = fn(async (id: string) => {
  return customerMockState.ideas.find((idea) => idea.id === id) ?? customerMockState.ideas[0];
});
export const createIdea = fn(async (body: { merchant_id: string; title: string; description: string }) => ({
  id: 'idea_created_1',
  merchant_id: body.merchant_id,
  author_user_id: 'u_test_1',
  title: body.title,
  description: body.description,
  status: 'submitted' as const,
  vote_count: 0,
  comment_count: 0,
  voted_by_me: false,
}));
export const voteIdea = fn(async (id: string) => {
  const found = customerMockState.ideas.find((idea) => idea.id === id) ?? customerMockState.ideas[0];
  return {
    ...found,
    id,
    voted_by_me: true,
    vote_count: (found.vote_count ?? 0) + 1,
  };
});
export const unvoteIdea = fn(async (_id: string) => undefined);
export const commentIdea = fn(async (id: string, body: { content: string }) => ({
  ...customerMockState.comment,
  idea_id: id,
  content: body.content,
}));
