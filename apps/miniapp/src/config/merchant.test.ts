import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  BOOKING_STATUS_LABELS,
  IDEA_STATUS_LABELS,
  REVIEW_STATUS_LABELS,
  SESSION_STATUS_LABELS,
  SLOT_STATUS_LABELS,
  buildDefaultSessionDraft,
  buildRedeemRequest,
  combineDayTime,
  extractRedeemCodeFromScan,
  isPaidAwaitingConfirm,
  merchantBookingStatusLabel,
  formatDateTime,
  formatMetricValue,
  formatYuan,
  normalizeDateTimeInput,
  statusLabel,
  sumSlotPartyCount,
  toDateTimeInput,
  toDayString,
  toTimeInput,
  validateSessionDraft,
} from './merchant.ts';

test('statusLabel：命中映射返回中文，未知状态回退原值，空值返回 —', () => {
  assert.equal(statusLabel(BOOKING_STATUS_LABELS, 'confirmed'), '已确认');
  assert.equal(statusLabel(BOOKING_STATUS_LABELS, 'redeemed'), '已核销');
  assert.equal(statusLabel(SESSION_STATUS_LABELS, 'published'), '已发布');
  assert.equal(statusLabel(SLOT_STATUS_LABELS, 'active'), '可预订');
  assert.equal(statusLabel(IDEA_STATUS_LABELS, 'trial'), '试做中');
  assert.equal(statusLabel(REVIEW_STATUS_LABELS, 'approved'), '已发布');
  assert.equal(statusLabel(BOOKING_STATUS_LABELS, 'unknown_state'), 'unknown_state');
  assert.equal(statusLabel(BOOKING_STATUS_LABELS, undefined), '—');
});

test('formatYuan：分转元保留两位小数，空值显示 —', () => {
  assert.equal(formatYuan(660), '6.60 元');
  assert.equal(formatYuan(0), '0.00 元');
  assert.equal(formatYuan(1999), '19.99 元');
  assert.equal(formatYuan(undefined), '—');
  assert.equal(formatYuan(null), '—');
  assert.equal(formatYuan(Number.NaN), '—');
});

test('时间格式化与反解析（UTC）：formatDateTime / toDateTimeInput / toTimeInput', () => {
  const iso = '2026-12-23T18:30:00Z';
  assert.equal(formatDateTime(iso), '2026-12-23 18:30');
  assert.equal(toDateTimeInput(iso), '2026-12-23T18:30');
  assert.equal(toTimeInput(iso), '18:30');
  assert.equal(formatDateTime(undefined), '—');
  assert.equal(toDateTimeInput('not-a-date'), 'not-a-date');
  assert.equal(toTimeInput('not-a-date'), '');
});

test('toDayString 与 buildDefaultSessionDraft：默认次日 18:00-22:00（UTC）', () => {
  const now = new Date('2026-12-22T10:00:00Z');
  assert.equal(toDayString(now), '2026-12-22');
  const draft = buildDefaultSessionDraft(now);
  assert.equal(draft.day, '2026-12-23');
  assert.equal(draft.start_at, '2026-12-23T18:00:00Z');
  assert.equal(draft.end_at, '2026-12-23T22:00:00Z');
  assert.equal(draft.address, '');
});

test('normalizeDateTimeInput：支持 YYYY-MM-DDTHH:mm 与 RFC3339，非法返回 null', () => {
  assert.equal(normalizeDateTimeInput('2026-12-23T18:00'), '2026-12-23T18:00:00Z');
  assert.equal(normalizeDateTimeInput(' 2026-12-23T18:00:00Z '), '2026-12-23T18:00:00Z');
  assert.equal(normalizeDateTimeInput(''), null);
  assert.equal(normalizeDateTimeInput('2026-13-40T99:99'), null);
  assert.equal(normalizeDateTimeInput('2026/12/23 18:00'), null);
});

test('combineDayTime：日期 + HH:mm 组合为 RFC3339 UTC，非法返回 null', () => {
  assert.equal(combineDayTime('2026-12-23', '18:00'), '2026-12-23T18:00:00Z');
  assert.equal(combineDayTime('2026-12-23', '22:30'), '2026-12-23T22:30:00Z');
  assert.equal(combineDayTime('2026-12-23', '7:00'), null);
  assert.equal(combineDayTime('bad-day', '18:00'), null);
});

test('validateSessionDraft：合法草稿无错误；非法日期/时间/顺序/地址返回字段错误', () => {
  assert.deepEqual(
    validateSessionDraft({
      day: '2026-12-23',
      start_at: '2026-12-23T18:00:00Z',
      end_at: '2026-12-23T22:00:00Z',
      address: '测试地址',
    }),
    {},
  );

  const badDay = validateSessionDraft({ day: '12/23', start_at: '2026-12-23T18:00:00Z', end_at: '2026-12-23T22:00:00Z' });
  assert.ok(badDay.day);

  const badTimes = validateSessionDraft({ day: '2026-12-23', start_at: '', end_at: 'not-time' });
  assert.ok(badTimes.start_at);
  assert.ok(badTimes.end_at);

  const reversed = validateSessionDraft({
    day: '2026-12-23',
    start_at: '2026-12-23T22:00:00Z',
    end_at: '2026-12-23T18:00:00Z',
  });
  assert.equal(reversed.end_at, '结束时间必须晚于开始时间');

  const sameTime = validateSessionDraft({
    day: '2026-12-23',
    start_at: '2026-12-23T18:00:00Z',
    end_at: '2026-12-23T18:00:00Z',
  });
  assert.equal(sameTime.end_at, '结束时间必须晚于开始时间');

  const longAddress = validateSessionDraft({
    day: '2026-12-23',
    start_at: '2026-12-23T18:00:00Z',
    end_at: '2026-12-23T22:00:00Z',
    address: 'a'.repeat(256),
  });
  assert.ok(longAddress.address);
});

test('buildRedeemRequest：单个点号识别为 redeem_token，其余按 booking_no；空输入生成空 booking_no', () => {
  assert.deepEqual(buildRedeemRequest('tok.sig'), { redeem_token: 'tok.sig' });
  assert.deepEqual(buildRedeemRequest('  tok.sig  '), { redeem_token: 'tok.sig' });
  assert.deepEqual(buildRedeemRequest('BK20261222'), { booking_no: 'BK20261222' });
  assert.deepEqual(buildRedeemRequest('a.b.c'), { booking_no: 'a.b.c' });
  assert.deepEqual(buildRedeemRequest('   '), { booking_no: '' });
});

test('buildRedeemRequest：仅显式确认订单时附带 confirm_order=true', () => {
  assert.deepEqual(buildRedeemRequest('BK20261222', { confirmOrder: true }), {
    booking_no: 'BK20261222',
    confirm_order: true,
  });
  assert.deepEqual(buildRedeemRequest('tok.sig', { confirmOrder: false }), { redeem_token: 'tok.sig' });
  assert.deepEqual(buildRedeemRequest('tok.sig', { confirmOrder: true }), {
    redeem_token: 'tok.sig',
    confirm_order: true,
  });
});

test('extractRedeemCodeFromScan：解析 HTTPS 落地链接/占位协议/裸码，非法返回空串', () => {
  assert.equal(
    extractRedeemCodeFromScan('https://shop.example.com/pages/merchant/redeem-confirm/index?code=abc.def_123'),
    'abc.def_123',
  );
  assert.equal(
    extractRedeemCodeFromScan('/pages/merchant/redeem-confirm/index?code=BK%2D2026'),
    'BK-2026',
  );
  assert.equal(extractRedeemCodeFromScan('dfredeem://rdm_test_token_123'), 'rdm_test_token_123');
  assert.equal(extractRedeemCodeFromScan('BK202612220001'), 'BK202612220001');
  assert.equal(extractRedeemCodeFromScan('https://shop.example.com/pages/merchant/home/index'), '');
  assert.equal(extractRedeemCodeFromScan('https://evil.example.com/other?code=bad'), '');
  assert.equal(extractRedeemCodeFromScan('/pages/merchant/home/index?code=bad'), '');
  assert.equal(extractRedeemCodeFromScan('javascript:alert(1)'), '');
  assert.equal(extractRedeemCodeFromScan(''), '');
});

test('isPaidAwaitingConfirm 与 merchantBookingStatusLabel：paid 明确区分为待接单', () => {
  assert.equal(isPaidAwaitingConfirm({ booking: { status: 'paid' }, can_redeem: false }), true);
  assert.equal(
    isPaidAwaitingConfirm({ booking: { status: 'paid' }, can_redeem: false, requires_order_confirm: true }),
    true,
  );
  assert.equal(isPaidAwaitingConfirm({ booking: { status: 'confirmed' }, can_redeem: true }), false);
  assert.equal(merchantBookingStatusLabel('paid'), '已支付·待接单');
  assert.equal(merchantBookingStatusLabel('confirmed'), '已确认');
  assert.equal(merchantBookingStatusLabel('redeemed'), '已核销');
});

test('formatMetricValue：fen 转元、ratio 转百分比、count 与自定义单位、空值 —', () => {
  assert.equal(formatMetricValue({ value: 660, unit: 'fen' }), '6.60 元');
  assert.equal(formatMetricValue({ value: 0.125, unit: 'ratio' }), '12.5%');
  assert.equal(formatMetricValue({ value: 12, unit: 'count' }), '12');
  assert.equal(formatMetricValue({ value: 3, unit: '单' }), '3 单');
  assert.equal(formatMetricValue({ value: 3 }), '3');
  assert.equal(formatMetricValue({ value: undefined, unit: 'fen' }), '—');
  assert.equal(formatMetricValue({ value: Number.NaN, unit: 'ratio' }), '—');
});

test('sumSlotPartyCount：汇总就餐人数并忽略缺失值', () => {
  assert.equal(sumSlotPartyCount([{ party_count: 2 }, { party_count: 3 }]), 5);
  assert.equal(sumSlotPartyCount([{ party_count: 2 }, {}]), 2);
  assert.equal(sumSlotPartyCount([]), 0);
});
