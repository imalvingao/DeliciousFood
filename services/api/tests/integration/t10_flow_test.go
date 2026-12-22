package integration

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
)

// TestT10BookingPaymentRedeemFlow 覆盖 mock 支付全链路：
// 下单锁定库存/时段 → 规则快照/订金/过期时间 → 幂等重放与冲突 → outbox mock 回调 → 商户确认 →
// 生成核销凭证 → 核销查询 → 商户核销（单次成功 + 重复 409）→ 订单/支付/核销视图与审计。
func TestT10BookingPaymentRedeemFlow(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	admin := f.tokens["admin"]
	operator := f.tokens["operator"]

	pub := e.newSession(t, 3800, 5, 3)
	itemID := pub.Items[0].ID
	slotID := pub.Slots[0].ID
	body := t10BookingBody(pub.ID, slotID, itemID, 2, 2)
	const key = "TEST_T10_BK_FLOW_1"

	w := e.postBooking(t, key, body)
	if w.Code != http.StatusCreated {
		t.Fatalf("创建预订 status=%d body=%s", w.Code, w.Body.String())
	}
	resp := t09Decode[t10CreateResp](t, w, "创建预订")
	b := resp.Booking
	bookingID := b.ID
	paymentID := resp.Payment.PaymentID

	t09Equal(t, "订单 ID 长度", len(bookingID), 26)
	t09Equal(t, "订单号以 BK 开头", strings.HasPrefix(b.BookingNo, "BK"), true)
	t09Equal(t, "订单状态", b.Status, payment.BookingStatusPendingPayment)
	t09Equal(t, "订单商户", b.MerchantID, f.merchantID)
	t09Equal(t, "订单用户", b.UserID, f.custID)
	t09Equal(t, "订单场次", b.SessionID, pub.ID)
	t09Equal(t, "订单时段", t10DerefStr(b.SlotID), slotID)
	t09Equal(t, "人数", b.PartySize, 2)
	t09Equal(t, "菜品总额", t10DerefInt(b.ItemsAmountFen), 7600)
	t09Equal(t, "订金=ceil(7600*20%)=1520", t10DerefInt(b.DepositAmountFen), 1520)
	t09Equal(t, "应付余额=总额-订金", b.PayableAmountFen, 6080)
	t09Equal(t, "首期已退金额", t10DerefInt(b.RefundedAmountFen), 0)
	t09Equal(t, "联系人", t10DerefStr(b.ContactName), "TEST_顾客")
	t09Equal(t, "手机号脱敏", t10DerefStr(b.ContactPhone), "138****8000")
	if b.RuleSnapshot == nil {
		t.Fatalf("订单缺少 rule_snapshot")
	}
	t09Equal(t, "快照 deposit_ratio_bp", b.RuleSnapshot.DepositRatioBp, 2000)
	t09Equal(t, "快照 cancel_cutoff_hours", b.RuleSnapshot.CancelCutoffHours, 0)
	t09Equal(t, "快照 rule_version", b.RuleSnapshot.RuleVersion, "v1")
	if strings.TrimSpace(b.RuleSnapshot.RefundPolicyText) == "" || strings.TrimSpace(b.RuleSnapshot.MissedPolicyText) == "" {
		t.Errorf("快照退款/爽约文案为空: %+v", b.RuleSnapshot)
	}
	t10EqualTime(t, "支付截止时间", b.ExpiresAt, t09Fixed.Add(t10PaymentTimeout))
	if len(b.Items) != 1 {
		t.Fatalf("订单明细数量=%d want=1: %+v", len(b.Items), b.Items)
	}
	it := b.Items[0]
	t09Equal(t, "明细菜品快照", it.Name, pub.Items[0].Name)
	t09Equal(t, "明细数量", it.Qty, 2)
	t09Equal(t, "明细单价", it.UnitPriceFen, 3800)
	t09Equal(t, "明细小计", it.SubtotalFen, 7600)
	t09Equal(t, "明细 session_menu_item_id", it.SessionMenuItemID, itemID)

	// 支付单响应与 DB
	t09Equal(t, "支付金额", resp.Payment.AmountFen, 1520)
	t09Equal(t, "支付渠道", resp.Payment.Provider, payment.ProviderMock)
	t09Equal[any](t, "支付 params.provider", resp.Payment.Params["provider"], payment.ProviderMock)
	t09Equal[any](t, "支付 params.external_ref", resp.Payment.Params["external_ref"], "MOCK-PAY-"+paymentID)
	t09Equal[any](t, "支付 params.amount_fen", resp.Payment.Params["amount_fen"], float64(1520))
	t09Equal[any](t, "支付 params.mock_confirm", resp.Payment.Params["mock_confirm"], true)

	t09Equal(t, "DB 订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID), "pending_payment")
	t10EqualTime(t, "DB expires_at", t10QueryNullTime(t, gdb, "SELECT expires_at AS v FROM booking WHERE id = ?", bookingID), t09Fixed.Add(t10PaymentTimeout))
	ruleRaw := t09QueryStr(t, gdb, "SELECT CAST(rule_snapshot_json AS CHAR) AS v FROM booking WHERE id = ?", bookingID)
	t10RequireContains(t, "DB rule_snapshot_json", ruleRaw, "deposit_ratio_bp", "cancel_cutoff_hours", "refund_policy_text", "missed_policy_text", "rule_version")
	locRaw := t09QueryStr(t, gdb, "SELECT CAST(location_snapshot_json AS CHAR) AS v FROM booking WHERE id = ?", bookingID)
	t10RequireContains(t, "DB location_snapshot_json", locRaw, "TEST_地址", pub.ID)
	t09Equal(t, "DB 明细名称快照", t09QueryStr(t, gdb, "SELECT dish_name_snapshot AS v FROM booking_item WHERE booking_id = ?", bookingID), pub.Items[0].Name)
	t09Equal(t, "DB 明细 price_fen", t09QueryInt(t, gdb, "SELECT price_fen AS v FROM booking_item WHERE booking_id = ?", bookingID), 3800)
	t09Equal(t, "DB 明细 unit_price_fen", t09QueryInt(t, gdb, "SELECT unit_price_fen AS v FROM booking_item WHERE booking_id = ?", bookingID), 3800)
	t09Equal(t, "DB 明细 amount_fen", t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM booking_item WHERE booking_id = ?", bookingID), 7600)
	t09Equal(t, "DB 支付状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", paymentID), "pending")
	t09Equal(t, "DB 支付 external_ref", t09QueryStr(t, gdb, "SELECT external_ref AS v FROM payment WHERE id = ?", paymentID), "MOCK-PAY-"+paymentID)
	t09Equal(t, "DB 支付 pending_key", t09QueryStr(t, gdb, "SELECT pending_key AS v FROM payment WHERE id = ?", paymentID), bookingID)
	t09Equal(t, "DB mock 回调任务数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskMockPaymentCallback, paymentID), 1)
	t09Equal(t, "DB mock 回调任务状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskMockPaymentCallback, paymentID), "pending")
	t09Equal(t, "库存已预占", t10ItemSoldQty(t, gdb, itemID), 2)
	t09Equal(t, "时段已预占", t10SlotReservedQty(t, gdb, slotID), 1)

	// 幂等重放：同 key 同请求体返回首次结果且不重复扣减
	w = e.postBooking(t, key, body)
	t09ExpectOK(t, w, http.StatusCreated, "幂等重放")
	replay := t09Decode[t10CreateResp](t, w, "幂等重放")
	t09Equal(t, "重放 booking id", replay.Booking.ID, bookingID)
	t09Equal(t, "重放 payment id", replay.Payment.PaymentID, paymentID)
	t09Equal(t, "重放后订单总数", t10BookingCount(t, gdb), 1)
	t09Equal(t, "重放后库存", t10ItemSoldQty(t, gdb, itemID), 2)
	t09Equal(t, "重放后时段", t10SlotReservedQty(t, gdb, slotID), 1)

	// 同 key 不同请求体 → 409 IDEMPOTENCY_CONFLICT
	w = e.postBooking(t, key, t10BookingBody(pub.ID, slotID, itemID, 3, 2))
	t09ExpectErr(t, w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "同 key 不同请求体")
	t09Equal(t, "冲突后订单总数", t10BookingCount(t, gdb), 1)
	t09Equal(t, "冲突后库存", t10ItemSoldQty(t, gdb, itemID), 2)

	// 列表与详情权限
	w = f.do(t, "GET", "/v1/bookings", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "顾客预订列表")
	page := t09Decode[t09Page[t10Booking]](t, w, "顾客预订列表")
	t09Equal(t, "顾客订单列表 total", page.Total, 1)
	t09Equal(t, "顾客订单列表 id", page.Items[0].ID, bookingID)

	w = f.do(t, "GET", "/v1/bookings/"+bookingID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "顾客订单详情")
	det := t09Decode[t10Detail](t, w, "顾客订单详情")
	t09Equal(t, "详情订单状态", det.Booking.Status, "pending_payment")
	if det.Payment == nil || det.Payment.ID != paymentID || det.Payment.Status != "pending" {
		t.Errorf("详情支付单异常: %+v", det.Payment)
	}
	if len(det.Refunds) != 0 || det.Redemption != nil {
		t.Errorf("待支付订单不应有退款/核销: refunds=%+v redemption=%+v", det.Refunds, det.Redemption)
	}

	w = f.do(t, "GET", "/v1/payments/"+paymentID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "顾客查询支付单")
	payView := t09Decode[t10Payment](t, w, "顾客查询支付单")
	t09Equal(t, "支付单视图状态", payView.Status, "pending")
	t09Equal(t, "支付单视图金额", payView.AmountFen, 1520)
	if payView.Params != nil && len(payView.Params) != 0 {
		t.Errorf("支付单详情不应返回 params: %v", payView.Params)
	}

	w = f.do(t, "GET", "/v1/merchant/orders", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户订单列表")
	mOrders := t09Decode[t09Page[t10Booking]](t, w, "商户订单列表")
	t09Equal(t, "商户订单列表 total", mOrders.Total, 1)
	w = f.do(t, "GET", "/v1/merchant/orders", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问商户订单列表")

	w = f.do(t, "GET", "/v1/admin/bookings", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员订单列表")
	aOrders := t09Decode[t09Page[t10Booking]](t, w, "管理员订单列表")
	t09Equal(t, "管理员订单列表 total", aOrders.Total, 1)
	w = f.do(t, "GET", "/v1/admin/bookings", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问管理员订单列表")
	w = f.do(t, "GET", "/v1/payments/"+paymentID, operator, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营访问支付单")

	// 非法状态迁移：未支付不能确认/核销；未确认不能生成核销凭证
	w = f.do(t, "POST", "/v1/merchant/orders/"+bookingID+"/confirm", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "未支付订单确认")
	w = f.do(t, "POST", "/v1/bookings/"+bookingID+"/redeem-token", cust, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "未支付订单生成核销凭证")
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"booking_no":`+jsonString(b.BookingNo)+`}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "未支付订单核销")

	// Worker 消费 mock 回调 outbox：payment paid → booking paid
	res := e.runOutbox(t)
	if res.Claimed < 1 || res.Succeeded < 1 {
		t.Fatalf("outbox 执行结果异常: %+v", res)
	}
	t09Equal(t, "支付后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", paymentID), "paid")
	t09Equal(t, "支付后 pending_key 释放", t09QueryNullStr(t, gdb, "SELECT pending_key AS v FROM payment WHERE id = ?", paymentID) == nil, true)
	t10RequireContains(t, "支付交易号", t09QueryStr(t, gdb, "SELECT transaction_id AS v FROM payment WHERE id = ?", paymentID), "MOCK-TXN-")
	if t10QueryNullTime(t, gdb, "SELECT paid_at AS v FROM payment WHERE id = ?", paymentID) == nil {
		t.Errorf("payment.paid_at 为空")
	}
	t09Equal(t, "支付后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID), "paid")
	t10EqualTime(t, "支付后 booking.paid_at", t10QueryNullTime(t, gdb, "SELECT paid_at AS v FROM booking WHERE id = ?", bookingID), t09Fixed)
	t09Equal(t, "mock 任务状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskMockPaymentCallback, paymentID), "succeeded")
	t09Equal(t, "payment.succeeded 审计数", t10AuditActionCount(t, f, "payment.succeeded"), int64(1))
	t09Equal(t, "支付后库存（保持占用）", t10ItemSoldQty(t, gdb, itemID), 2)
	t09Equal(t, "支付后时段（保持占用）", t10SlotReservedQty(t, gdb, slotID), 1)

	// 重复回调幂等：不重复审计、不产生退款/对账工单
	w = e.postSignedMockPaymentCallback(t, paymentID, "MOCK-PAY-"+paymentID, 1520, "success")
	t09ExpectOK(t, w, http.StatusOK, "重复支付回调")
	t09Equal(t, "重复回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID), "paid")
	t09Equal(t, "重复回调后 payment.succeeded 审计数", t10AuditActionCount(t, f, "payment.succeeded"), int64(1))
	t09Equal(t, "重复回调后对账工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case"), 0)
	t09Equal(t, "重复回调后退款单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 0)

	// 商户确认 paid → confirmed
	w = f.do(t, "POST", "/v1/merchant/orders/"+bookingID+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户确认订单")
	confirmed := t09Decode[t10Booking](t, w, "商户确认订单")
	t09Equal(t, "确认后状态", confirmed.Status, "confirmed")
	if confirmed.PaidAt == nil {
		t.Errorf("确认后 paid_at 为空")
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID); got != "confirmed" {
		t.Errorf("DB 确认后状态=%s", got)
	}
	if t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bookingID) == nil {
		t.Errorf("confirmed_at 为空")
	}
	t09Equal(t, "booking.confirm 审计数", t10AuditActionCount(t, f, "booking.confirm"), int64(1))
	w = f.do(t, "POST", "/v1/merchant/orders/"+bookingID+"/confirm", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复确认订单")

	// 生成核销凭证（10 分钟短时效）
	w = f.do(t, "POST", "/v1/bookings/"+bookingID+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "生成核销凭证")
	tok := t09Decode[t10RedeemTokenResp](t, w, "生成核销凭证")
	if tok.RedeemToken == "" || tok.QrPayload == nil || !strings.HasPrefix(*tok.QrPayload, "dfredeem://") {
		t.Fatalf("核销凭证响应异常: %+v", tok)
	}
	if !tok.ExpiresAt.UTC().Equal(t09Fixed.Add(10 * time.Minute)) {
		t.Errorf("核销凭证 expires_at=%s want=%s", tok.ExpiresAt, t09Fixed.Add(10*time.Minute))
	}

	// 核销查询
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "核销查询")
	lookup := t09Decode[t10LookupResp](t, w, "核销查询")
	t09Equal(t, "查询 can_redeem", lookup.CanRedeem, true)
	t09Equal(t, "查询 booking id", lookup.Booking.ID, bookingID)
	t09Equal(t, "查询 booking status", lookup.Booking.Status, "confirmed")

	// 商户扫码核销：仅一次成功
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户核销")
	red := t09Decode[t10RedeemResp](t, w, "商户核销")
	t09Equal(t, "核销后订单状态", red.Booking.Status, "redeemed")
	if red.Booking.RedeemedAt == nil {
		t.Errorf("核销后 booking.redeemed_at 为空")
	}
	t09Equal(t, "核销记录 booking_id", red.Redemption.BookingID, bookingID)
	t09Equal(t, "核销记录 merchant_id", t10DerefStr(red.Redemption.MerchantID), f.merchantID)
	t09Equal(t, "核销人", red.Redemption.RedeemedBy, f.staffID)
	if red.Redemption.RedeemedAt.IsZero() {
		t.Errorf("核销记录 redeemed_at 为空")
	}
	t09Equal(t, "DB 核销 method=merchant_scan", t09QueryStr(t, gdb, "SELECT method AS v FROM redemption WHERE booking_id = ?", bookingID), payment.RedeemMethodMerchantScan)
	t09Equal(t, "DB 核销 code_hash", t09QueryStr(t, gdb, "SELECT code_hash AS v FROM redemption WHERE booking_id = ?", bookingID), t10HashHex(tok.RedeemToken))
	t09Equal(t, "DB 核销 redeemed_by", t09QueryStr(t, gdb, "SELECT redeemed_by AS v FROM redemption WHERE booking_id = ?", bookingID), f.staffID)
	t09Equal(t, "DB 订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID), "redeemed")
	t09Equal(t, "booking.redeem 审计数", t10AuditActionCount(t, f, "booking.redeem"), int64(1))

	// 重复核销 → 409 ALREADY_REDEEMED（不产生第二条核销记录）
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "重复核销凭证")
	w = f.do(t, "POST", "/v1/bookings/"+bookingID+"/redeem", staff, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "按订单 ID 重复核销")
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"booking_no":`+jsonString(b.BookingNo)+`}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "按订单号重复核销")
	t09Equal(t, "核销记录总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bookingID), 1)
	t09Equal(t, "重复核销审计数仍为 1", t10AuditActionCount(t, f, "booking.redeem"), int64(1))

	// 已核销后：生成凭证 410 GONE；查询返回不可核销；详情包含核销与支付
	w = f.do(t, "POST", "/v1/bookings/"+bookingID+"/redeem-token", cust, "", nil)
	t09ExpectErr(t, w, http.StatusGone, "GONE", "已核销生成凭证")
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "已核销查询")
	lookup2 := t09Decode[t10LookupResp](t, w, "已核销查询")
	t09Equal(t, "已核销 can_redeem", lookup2.CanRedeem, false)
	if lookup2.Reason == nil || !strings.Contains(*lookup2.Reason, "已核销") {
		t.Errorf("已核销查询 reason 异常: %+v", lookup2.Reason)
	}

	w = f.do(t, "GET", "/v1/bookings/"+bookingID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "已核销订单详情")
	det2 := t09Decode[t10Detail](t, w, "已核销订单详情")
	t09Equal(t, "详情状态", det2.Booking.Status, "redeemed")
	if det2.Redemption == nil || det2.Redemption.BookingID != bookingID || det2.Redemption.RedeemedBy != f.staffID {
		t.Errorf("详情核销记录异常: %+v", det2.Redemption)
	}
	if det2.Payment == nil || det2.Payment.Status != "paid" {
		t.Errorf("详情支付单异常: %+v", det2.Payment)
	}

	w = f.do(t, "POST", "/v1/merchant/orders/"+bookingID+"/confirm", owner, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已核销订单确认")
}

// TestT10StaffConfirmRedeemByBookingID 覆盖按订单 ID 的 staff_confirm 核销路径。
func TestT10StaffConfirmRedeemByBookingID(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	cust := f.tokens["customer"]

	pub := e.newSession(t, 5000, 3, 3)
	book := e.createAndPay(t, pub, 1, "TEST_T10_STAFF_CONFIRM")
	bid := book.Booking.ID
	w := f.do(t, "POST", "/v1/merchant/orders/"+bid+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认订单")

	// 非商户角色不能核销；未知订单 404
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客核销订单")
	w = f.do(t, "POST", "/v1/bookings/TEST_NOT_EXISTS_BOOKING_ID/redeem", staff, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "核销不存在订单")

	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem", staff, `{"code":"TEST_STAFF_CONFIRM_CODE"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "staff_confirm 核销")
	red := t09Decode[t10RedeemResp](t, w, "staff_confirm 核销")
	t09Equal(t, "核销后状态", red.Booking.Status, "redeemed")
	t09Equal(t, "核销记录码", t10DerefStr(red.Redemption.Code), "TEST_STAFF_CONFIRM_CODE")
	t09Equal(t, "DB 核销方法", t09QueryStr(t, gdb, "SELECT method AS v FROM redemption WHERE booking_id = ?", bid), payment.RedeemMethodStaffConfirm)
	t09Equal(t, "DB code_hash", t09QueryStr(t, gdb, "SELECT code_hash AS v FROM redemption WHERE booking_id = ?", bid), t10HashHex("TEST_STAFF_CONFIRM_CODE"))
	t09Equal(t, "DB 核销人", t09QueryStr(t, gdb, "SELECT redeemed_by AS v FROM redemption WHERE booking_id = ?", bid), f.staffID)
	t10EqualTime(t, "DB 核销时间", t10QueryNullTime(t, gdb, "SELECT redeemed_at AS v FROM redemption WHERE booking_id = ?", bid), t09Fixed)

	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem", staff, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "重复按订单 ID 核销")
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
