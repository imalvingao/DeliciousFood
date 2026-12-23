import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ApiError } from 'api-client';
import {
  calculateBookingTotals,
  canCustomerCancel,
  canGenerateRedeemCode,
  canReviewBooking,
  computeDepositFen,
  customerErrorTestId,
  describeCustomerError,
  formatCancelCutoffHours,
  formatDateTime,
  formatDepositRatio,
  formatFenAsYuanText,
  formatTime,
  formatYuan,
  generateIdempotencyKey,
  hasFieldErrors,
  hasPendingChangeNotice,
  isFeatureDisabledError,
  isWhitelistRequiredError,
  parseImageUrls,
  ruleSnapshotsEqual,
  validateBookingSelection,
  validateIdeaForm,
  validateReviewForm,
  buildCreateBookingBody,
  BOOKING_STATUS_LABELS,
  IDEA_STATUS_LABELS,
  bookingStatusLabel,
  ideaStatusLabel,
  paymentProviderLabel,
  paymentStatusLabel,
  refundStatusLabel,
  IDEA_PROGRESS_STEPS,
} from './customer-flow.ts';

test('computeDepositFen：向上取整、边界与封顶 100%', () => {
  assert.equal(computeDepositFen(8800, 2000), 1760);
  assert.equal(computeDepositFen(8801, 2000), 1761); // ceil(1760.2)
  assert.equal(computeDepositFen(1, 2000), 1); // ceil(0.2)
  assert.equal(computeDepositFen(100, 0), 0);
  assert.equal(computeDepositFen(0, 2000), 0);
  assert.equal(computeDepositFen(-10, 2000), 0);
  assert.equal(computeDepositFen(100, -1), 0);
  assert.equal(computeDepositFen(100, 20000), 100); // 超过 100% 按 100%
  assert.equal(computeDepositFen(Number.NaN, 2000), 0);
});

test('calculateBookingTotals：菜品总额、订金、尾款一致', () => {
  const totals = calculateBookingTotals(
    [
      { price_fen: 8800, qty: 1 },
      { price_fen: 1200, qty: 2 },
    ],
    2000,
  );
  assert.equal(totals.items_amount_fen, 11200);
  assert.equal(totals.deposit_amount_fen, 2240);
  assert.equal(totals.payable_amount_fen, 8960);

  // 脏数据（非法数量/价格）按 0 处理
  const dirty = calculateBookingTotals(
    [
      { price_fen: 500, qty: 0 },
      { price_fen: Number.NaN, qty: 2 },
      { price_fen: 300, qty: 1.8 },
    ],
    2000,
  );
  assert.equal(dirty.items_amount_fen, 300);
  assert.equal(dirty.deposit_amount_fen, 60);
  assert.equal(dirty.payable_amount_fen, 240);

  // 比例为 0 时无订金，尾款等于总额
  const zero = calculateBookingTotals([{ price_fen: 1000, qty: 1 }], 0);
  assert.deepEqual(zero, { items_amount_fen: 1000, deposit_amount_fen: 0, payable_amount_fen: 1000 });
});

test('金额与文案格式化：分转元、订金比例、取消截止', () => {
  assert.equal(formatFenAsYuanText(1760), '17.60');
  assert.equal(formatFenAsYuanText(0), '0.00');
  assert.equal(formatFenAsYuanText(Number.NaN), '0.00');
  assert.equal(formatYuan(66000), '660.00 元');

  assert.equal(formatDepositRatio(2000), '20%（2000 bp）');
  assert.equal(formatDepositRatio(2050), '20.5%（2050 bp）');
  assert.equal(formatDepositRatio(0), '0%（0 bp）');
  assert.equal(formatDepositRatio(20000), '100%（10000 bp）');

  assert.match(formatCancelCutoffHours(0), /不设开席前取消截止时间/);
  assert.match(formatCancelCutoffHours(-1), /不设开席前取消截止时间/);
  assert.match(formatCancelCutoffHours(2), /开席前 2 小时截止取消/);
  assert.match(formatCancelCutoffHours(24), /开席前 24 小时截止取消/);
});

test('时间格式化：固定按 Asia/Shanghai 输出，避免时区漂移', () => {
  assert.equal(formatDateTime('2026-12-22T10:00:00Z'), '2026-12-22 18:00');
  assert.equal(formatDateTime('2026-12-22T16:30:00Z'), '2026-12-23 00:30');
  assert.equal(formatTime('2026-12-22T10:05:00Z'), '18:05');
  assert.equal(formatDateTime(null), '—');
  assert.equal(formatDateTime('not-a-date'), 'not-a-date');
  assert.equal(formatTime(null), '—');
});

test('状态文案映射：覆盖订单/支付/退款/共创状态与进度步骤', () => {
  assert.equal(bookingStatusLabel('pending_payment'), '待支付');
  assert.equal(bookingStatusLabel('paid'), BOOKING_STATUS_LABELS.paid);
  assert.equal(bookingStatusLabel('confirmed'), '已确认');
  assert.equal(bookingStatusLabel('redeemed'), '已核销');
  assert.equal(bookingStatusLabel('refund_pending'), '退款处理中');
  assert.equal(bookingStatusLabel('closed_no_show'), '爽约关闭');
  assert.equal(bookingStatusLabel('custom_status'), 'custom_status');
  assert.equal(bookingStatusLabel(), '未知状态');

  assert.equal(paymentStatusLabel('expired'), '支付已超时');
  assert.equal(paymentStatusLabel('paid'), '已支付');
  assert.equal(refundStatusLabel('succeeded'), '退款成功');
  assert.equal(refundStatusLabel('failed'), '退款失败');
  assert.equal(ideaStatusLabel('voting'), IDEA_STATUS_LABELS.voting);
  assert.equal(ideaStatusLabel('launched'), '已上架');
  assert.equal(ideaStatusLabel(null), '未知状态');

  assert.equal(paymentProviderLabel('mock'), 'Mock 支付（联调）');
  assert.equal(paymentProviderLabel('wechat'), '微信支付');
  assert.equal(paymentProviderLabel(), '支付渠道');

  assert.deepEqual([...IDEA_PROGRESS_STEPS], ['submitted', 'accepted', 'trial', 'launched']);
});

test('describeCustomerError：固定错误码提示覆盖服务端文案，并标记可重试', () => {
  const stock = describeCustomerError(
    new ApiError({ code: 'STOCK_INSUFFICIENT', status: 409, message: '服务端原始库存提示' }),
  );
  assert.equal(stock.code, 'STOCK_INSUFFICIENT');
  assert.equal(stock.message, '库存不足，请调整菜品数量后重试');
  assert.equal(stock.retryable, false);

  const slotFull = describeCustomerError(new ApiError({ code: 'SLOT_FULL', status: 409 }));
  assert.equal(slotFull.message, '该时段已满，请选择其他时段');

  const expired = describeCustomerError(new ApiError({ code: 'BOOKING_EXPIRED', status: 410 }));
  assert.equal(expired.message, '订单已超时关闭，请重新下单');

  const disabled = describeCustomerError(new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'raw' }));
  assert.equal(disabled.message, '当前功能暂未开放');

  const whitelist = describeCustomerError(new ApiError({ code: 'WHITELIST_REQUIRED', status: 403 }));
  assert.match(whitelist.message, /邀请制试点/);

  const unknown = describeCustomerError(new ApiError({ code: 'RULE_VIOLATION', status: 422, message: '订单未核销' }));
  assert.equal(unknown.message, '订单未核销');
  assert.equal(unknown.retryable, false);

  const serverError = describeCustomerError(new ApiError({ code: 'INTERNAL_ERROR', status: 500 }));
  assert.equal(serverError.retryable, true);

  const nonApi = describeCustomerError(new Error('boom'));
  assert.equal(nonApi.code, 'UNKNOWN_ERROR');
  assert.equal(nonApi.retryable, false);
});

test('错误判定与稳定 testid 映射', () => {
  assert.equal(isFeatureDisabledError(new ApiError({ code: 'FEATURE_DISABLED', status: 403 })), true);
  assert.equal(isFeatureDisabledError(new ApiError({ code: 'SLOT_FULL', status: 409 })), false);
  assert.equal(isFeatureDisabledError(new Error('x')), false);
  assert.equal(isWhitelistRequiredError(new ApiError({ code: 'WHITELIST_REQUIRED', status: 403 })), true);

  assert.equal(customerErrorTestId('FEATURE_DISABLED'), 'feature-disabled-notice');
  assert.equal(customerErrorTestId('WHITELIST_REQUIRED'), 'whitelist-required-notice');
  assert.equal(customerErrorTestId('STOCK_INSUFFICIENT'), 'stock-insufficient-notice');
  assert.equal(customerErrorTestId('SLOT_FULL'), 'slot-full-notice');
  assert.equal(customerErrorTestId('BOOKING_EXPIRED'), 'booking-expired-notice');
  assert.equal(customerErrorTestId('OTHER'), 'customer-error-notice');
});

test('generateIdempotencyKey：前缀、长度与唯一性', () => {
  const a = generateIdempotencyKey('bk');
  const b = generateIdempotencyKey('bk');
  assert.match(a, /^bk-/);
  assert.ok(a.length <= 128);
  assert.notEqual(a, b);
});

test('validateBookingSelection：正常、边界与菜品异常', () => {
  const menuItems = [
    { id: 'mi_1', name: '招牌炒饭', remaining_qty: 3, status: 'active' },
    { id: 'mi_2', name: '售罄菜', remaining_qty: 0, is_sold_out: true, status: 'active' },
    { id: 'mi_3', name: '下架菜', remaining_qty: 5, status: 'inactive' },
  ];
  const base = {
    slotId: 'slot_1',
    partySize: '2',
    contactName: '张三',
    contactPhone: '13800000000',
    remark: '',
    quantities: { mi_1: 1 },
    menuItems,
  };
  assert.deepEqual(validateBookingSelection(base), {});
  assert.equal(hasFieldErrors(validateBookingSelection(base)), false);

  const empty = validateBookingSelection({
    ...base,
    slotId: ' ',
    partySize: '0',
    contactName: ' ',
    contactPhone: 'abc',
    quantities: {},
  });
  assert.equal(empty.slot_id, '请选择时段');
  assert.equal(empty.party_size, '用餐人数必须大于等于 1');
  assert.equal(empty.contact_name, '请填写联系人');
  assert.equal(empty.contact_phone, '联系电话格式不正确');
  assert.equal(empty.items, '请至少选择 1 个菜品');
  assert.equal(hasFieldErrors(empty), true);

  assert.equal(validateBookingSelection({ ...base, partySize: '100' }).party_size, '用餐人数不能超过 99');
  assert.equal(validateBookingSelection({ ...base, partySize: '1.5' }).party_size, undefined);
  assert.equal(validateBookingSelection({ ...base, remark: 'x'.repeat(256) }).remark, '备注不能超过 255 个字符');
  assert.match(validateBookingSelection({ ...base, quantities: { mi_2: 1 } }).items!, /已售罄/);
  assert.match(validateBookingSelection({ ...base, quantities: { mi_3: 1 } }).items!, /已下架/);
  assert.match(validateBookingSelection({ ...base, quantities: { mi_1: 4 } }).items!, /库存不足/);
  assert.match(validateBookingSelection({ ...base, quantities: { missing: 1 } }).items!, /不属于当前场次/);
  assert.equal(validateBookingSelection({ ...base, quantities: { mi_1: 3 } }).items, undefined);
});

test('buildCreateBookingBody：过滤 0 数量、trim 字段、携带幂等键', () => {
  const body = buildCreateBookingBody({
    sessionId: 's_1',
    slotId: 'slot_1',
    partySize: 2,
    contactName: ' 张三 ',
    contactPhone: ' 13800000000 ',
    remark: ' 少辣 ',
    quantities: { mi_1: 2, mi_2: 0 },
    idempotencyKey: 'bk-1',
  });
  assert.deepEqual(body, {
    session_id: 's_1',
    slot_id: 'slot_1',
    items: [{ session_menu_item_id: 'mi_1', qty: 2 }],
    party_size: 2,
    contact_name: '张三',
    contact_phone: '13800000000',
    remark: '少辣',
    idempotency_key: 'bk-1',
  });
  const withoutRemark = buildCreateBookingBody({
    sessionId: 's_1',
    slotId: 'slot_1',
    partySize: 2,
    contactName: '张三',
    contactPhone: '13800000000',
    remark: '   ',
    quantities: { mi_1: 1 },
    idempotencyKey: 'bk-2',
  });
  assert.equal('remark' in withoutRemark, false);
});

test('validateReviewForm / parseImageUrls：评分区间、内容长度、图片地址', () => {
  assert.deepEqual(validateReviewForm({ rating: 5, content: '很好吃', imagesText: '' }), {});
  assert.equal(validateReviewForm({ rating: 0, content: '', imagesText: '' }).rating, '请选择 1-5 星评分');
  assert.equal(validateReviewForm({ rating: 6, content: '', imagesText: '' }).rating, '请选择 1-5 星评分');
  assert.equal(validateReviewForm({ rating: 3.5, content: '', imagesText: '' }).rating, '请选择 1-5 星评分');
  assert.equal(validateReviewForm({ rating: 4, content: 'x'.repeat(2001), imagesText: '' }).content, '评价内容不能超过 2000 字');

  assert.deepEqual(parseImageUrls('https://a.com/1.png\n\n https://a.com/2.png \n'), [
    'https://a.com/1.png',
    'https://a.com/2.png',
  ]);
  assert.equal(
    validateReviewForm({ rating: 4, content: '', imagesText: 'ftp://a.com/1.png' }).images,
    '图片地址需以 http:// 或 https:// 开头',
  );
  const tenImages = Array.from({ length: 10 }, (_, i) => `https://a.com/${i}.png`).join('\n');
  assert.equal(validateReviewForm({ rating: 4, content: '', imagesText: tenImages }).images, '评价图片不能超过 9 张');
});

test('validateIdeaForm：商户、标题、说明必填与长度限制', () => {
  assert.deepEqual(validateIdeaForm({ merchantId: 'm_1', title: '夜宵新品', description: '希望增加粥品' }), {});
  const errors = validateIdeaForm({ merchantId: ' ', title: ' ', description: ' ' });
  assert.equal(errors.merchant_id, '请填写商户 ID');
  assert.equal(errors.title, '请填写提议标题');
  assert.equal(errors.description, '请填写提议说明');
  assert.equal(validateIdeaForm({ merchantId: 'm_1', title: 'x'.repeat(201), description: 'd' }).title, '提议标题不能超过 200 字');
});

test('业务谓词与规则快照一致性', () => {
  assert.equal(hasPendingChangeNotice({ change_acknowledgement_required: true }), true);
  assert.equal(hasPendingChangeNotice({ change_acknowledgement_required: false }), false);
  assert.equal(hasPendingChangeNotice(null), false);

  assert.equal(canCustomerCancel('pending_payment'), true);
  assert.equal(canCustomerCancel('paid'), true);
  assert.equal(canCustomerCancel('confirmed'), true);
  assert.equal(canCustomerCancel('redeemed'), false);
  assert.equal(canCustomerCancel('refunded'), false);

  assert.equal(canGenerateRedeemCode('confirmed'), true);
  assert.equal(canGenerateRedeemCode('confirmed', true), false);
  assert.equal(canGenerateRedeemCode('paid'), true);
  assert.equal(canGenerateRedeemCode('paid', true), false);
  assert.equal(canGenerateRedeemCode('redeemed'), false);
  assert.equal(canGenerateRedeemCode('pending_payment'), false);
  assert.equal(canGenerateRedeemCode('cancelled'), false);

  assert.equal(canReviewBooking('redeemed'), true);
  assert.equal(canReviewBooking('confirmed'), false);

  const snapshot = {
    deposit_ratio_bp: 2000,
    cancel_cutoff_hours: 0,
    refund_policy_text: '退款规则',
    missed_policy_text: '爽约规则',
    rule_version: 'v1',
  };
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot }), true);
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot, deposit_ratio_bp: 2500 }), false);
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot, cancel_cutoff_hours: 2 }), false);
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot, refund_policy_text: 'other' }), false);
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot, missed_policy_text: 'other' }), false);
  assert.equal(ruleSnapshotsEqual(snapshot, { ...snapshot, rule_version: 'v2' }), false);
  assert.equal(ruleSnapshotsEqual(snapshot, null), false);
  assert.equal(ruleSnapshotsEqual(null, null), false);
});
