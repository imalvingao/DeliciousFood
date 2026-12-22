import type {
  Booking,
  BusinessSession,
  BusinessSessionDetail,
  Dish,
  SessionMenuItem,
  TimeSlot,
} from '../../src/services/merchant-trade';
import { seedAccount, seedPasswordAccount, seedSession } from '../mocks/backend';
import { addSessionMock, merchantState } from '../mocks/merchant-state';

export const OWNER_USERNAME = 'TEST_merchant_owner';
export const OWNER_PASSWORD = 'TEST_Merchant#Passw0rd';

export function loginAsOwner(permissions?: string[]) {
  const account = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, {
    nickname: '测试老板',
    roles: ['merchant_owner', 'customer'],
    merchant_context: {
      merchant_id: 'm-1',
      merchant_name: '测试商户',
      role: 'merchant_owner',
      permissions,
    },
  });
  seedSession(account);
  return account;
}

export function loginAsStaff(permissions?: string[]) {
  const account = seedAccount({
    nickname: '测试员工',
    roles: ['merchant_staff'],
    merchant_context: {
      merchant_id: 'm-1',
      merchant_name: '测试商户',
      role: 'merchant_staff',
      permissions,
    },
  });
  seedSession(account);
  return account;
}

export function seedDishMock(overrides: Partial<Dish> = {}): Dish {
  const dish: Dish = {
    id: overrides.id ?? 'dish-1',
    merchant_id: 'm-1',
    name: overrides.name ?? '测试烤串',
    price_fen: overrides.price_fen ?? 2800,
    status: overrides.status ?? 'active',
    ...overrides,
  };
  merchantState.dishes = [dish, ...merchantState.dishes.filter((item) => item.id !== dish.id)];
  return dish;
}

export function seedMenuItemMock(overrides: Partial<SessionMenuItem> = {}): SessionMenuItem {
  return {
    id: overrides.id ?? 'smi-1',
    session_id: overrides.session_id ?? 'session-1',
    dish_id: overrides.dish_id ?? 'dish-1',
    name: overrides.name ?? '测试烤串',
    price_fen: overrides.price_fen ?? 2800,
    total_qty: overrides.total_qty ?? 10,
    sold_qty: overrides.sold_qty ?? 0,
    remaining_qty: overrides.remaining_qty ?? 10,
    is_sold_out: overrides.is_sold_out ?? false,
    status: overrides.status ?? 'active',
    ...overrides,
  };
}

export function seedTimeSlotMock(overrides: Partial<TimeSlot> = {}): TimeSlot {
  return {
    id: overrides.id ?? 'slot-1',
    session_id: overrides.session_id ?? 'session-1',
    start_at: overrides.start_at ?? '2026-12-23T18:00:00Z',
    end_at: overrides.end_at ?? '2026-12-23T20:00:00Z',
    capacity: overrides.capacity ?? 20,
    booked_count: overrides.booked_count ?? 0,
    status: overrides.status ?? 'active',
    ...overrides,
  };
}

export function seedSessionMock(input?: {
  session?: Partial<BusinessSession>;
  items?: SessionMenuItem[];
  slots?: TimeSlot[];
  ordersSummary?: BusinessSessionDetail['orders_summary'];
}): BusinessSessionDetail {
  const sessionId = input?.session?.id ?? 'session-1';
  const items = (input?.items ?? [seedMenuItemMock({ session_id: sessionId })]).map((item) => ({
    ...item,
    session_id: sessionId,
  }));
  const slots = (input?.slots ?? [seedTimeSlotMock({ session_id: sessionId })]).map((slot) => ({
    ...slot,
    session_id: sessionId,
  }));
  const session: BusinessSession = {
    id: sessionId,
    merchant_id: 'm-1',
    day: '2026-12-23',
    title: '测试夜宵场',
    start_at: '2026-12-23T18:00:00Z',
    end_at: '2026-12-23T22:00:00Z',
    address: '测试地址',
    status: 'published',
    created_at: '2026-12-20T00:00:00Z',
    updated_at: '2026-12-20T00:00:00Z',
    ...input?.session,
    items,
    slots,
  };
  const detail: BusinessSessionDetail = {
    session,
    orders_summary: input?.ordersSummary ?? { paid_count: 1, redeemed_count: 0, revenue_fen: 5600 },
  };
  addSessionMock(detail);
  return detail;
}

export function seedOrderMock(overrides: Partial<Booking> = {}): Booking {
  const booking: Booking = {
    id: overrides.id ?? 'booking-1',
    booking_no: overrides.booking_no ?? 'BK202612230001',
    merchant_id: 'm-1',
    session_id: 'session-1',
    slot_id: 'slot-1',
    user_id: 'user-1',
    status: overrides.status ?? 'paid',
    party_size: overrides.party_size ?? 2,
    contact_name: overrides.contact_name ?? '测试顾客',
    contact_phone: overrides.contact_phone ?? '139****0000',
    items: overrides.items ?? [
      {
        id: 'bi-1',
        booking_id: overrides.id ?? 'booking-1',
        session_menu_item_id: 'smi-1',
        name: '测试烤串',
        qty: 2,
        unit_price_fen: 2800,
        subtotal_fen: 5600,
      },
    ],
    items_amount_fen: overrides.items_amount_fen ?? 5600,
    deposit_amount_fen: overrides.deposit_amount_fen ?? 1120,
    payable_amount_fen: overrides.payable_amount_fen ?? 1120,
    refunded_amount_fen: overrides.refunded_amount_fen ?? 0,
    paid_at: overrides.paid_at ?? '2026-12-22T10:00:00Z',
    created_at: overrides.created_at ?? '2026-12-22T09:00:00Z',
    updated_at: overrides.updated_at ?? '2026-12-22T10:00:00Z',
    ...overrides,
  };
  merchantState.orders = [booking, ...merchantState.orders.filter((item) => item.id !== booking.id)];
  return booking;
}
