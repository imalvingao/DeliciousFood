package integration

import (
	"net/http"
	"strings"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
)

// TestT10CallbackEdgeCasesAndReconcile 覆盖：
//   - 回调验签失败 403 / 非法负载 400；
//   - 金额不一致 → amount_mismatch 对账工单（幂等、不推进支付）；
//   - 孤儿回调 → orphan_callback 工单（幂等）；
//   - 支付失败回调 → payment failed 并释放 pending_key；
//   - 微信渠道未配置 → 503 CHANNEL_UNAUTHORIZED；配置后骨架回调验签可用（HMAC）；
//   - 退款回调验签与落账、重复退款回调幂等；
//   - 对账工单列表/处理（仅平台管理员）与 outbox 任务列表；
//   - mock-confirm 模拟支付确认（非生产）幂等。
func TestT10CallbackEdgeCasesAndReconcile(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	admin := f.tokens["admin"]

	pub := e.newSession(t, 3800, 8, 8)

	// ---- (a) 创建待支付订单，验证异常回调 ----
	body1 := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2)
	w := e.postBooking(t, "TEST_T10_CB_EDGE_1", body1)
	t09ExpectOK(t, w, http.StatusCreated, "创建回调测试订单")
	book1 := t09Decode[t10CreateResp](t, w, "创建回调测试订单")
	bid1 := book1.Booking.ID
	pid1 := book1.Payment.PaymentID
	ext1 := "MOCK-PAY-" + pid1

	rawValid := e.mockCallbackPayload(pid1, ext1, 760, "success")

	// 缺少签名 → 403
	w = e.postPaymentCallback(t, payment.ProviderMock, rawValid, "")
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "回调缺少签名")
	// 错误签名 → 403
	w = e.postPaymentCallback(t, payment.ProviderMock, rawValid, payment.SignMockPayload("WRONG_SECRET", rawValid))
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "回调签名错误")
	// 签名正确但缺少 external_ref → 400 VALIDATION_FAILED
	rawNoRef := []byte(`{"status":"success","amount_fen":760}`)
	w = e.postPaymentCallback(t, payment.ProviderMock, rawNoRef, payment.SignMockPayload(t10MockSecret, rawNoRef))
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "回调缺少外部单号")
	// 签名正确但状态非法 → 400 VALIDATION_FAILED
	rawBadStatus := []byte(`{"external_ref":"` + ext1 + `","amount_fen":760,"status":"unknown_state"}`)
	w = e.postPaymentCallback(t, payment.ProviderMock, rawBadStatus, payment.SignMockPayload(t10MockSecret, rawBadStatus))
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "回调状态非法")
	// 签名正确但非 JSON → 400
	rawBadJSON := []byte(`{not-json`)
	w = e.postPaymentCallback(t, payment.ProviderMock, rawBadJSON, payment.SignMockPayload(t10MockSecret, rawBadJSON))
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "回调非法 JSON")

	// 以上失败均未推进状态
	t09Equal(t, "异常回调后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid1), "pending")
	t09Equal(t, "异常回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "pending_payment")

	// ---- (b) 金额不一致：记录 amount_mismatch，幂等，不推进支付 ----
	rawMismatch := e.mockCallbackPayload(pid1, ext1, 761, "success")
	sigMismatch := payment.SignMockPayload(t10MockSecret, rawMismatch)
	w = e.postPaymentCallback(t, payment.ProviderMock, rawMismatch, sigMismatch)
	t09ExpectOK(t, w, http.StatusOK, "金额不一致回调")
	t09Equal(t, "金额不一致后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid1), "pending")
	t09Equal(t, "金额不一致后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "pending_payment")
	t09Equal(t, "amount_mismatch 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1), 1)
	t09Equal(t, "amount_mismatch 期望金额", t09QueryInt(t, gdb, "SELECT expected_amount_fen AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1), 760)
	t09Equal(t, "amount_mismatch 实际金额", t09QueryInt(t, gdb, "SELECT actual_amount_fen AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1), 761)
	t09Equal(t, "amount_mismatch 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1), "open")
	mismatchCaseID := t09QueryStr(t, gdb, "SELECT id AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1)
	t10RequireContains(t, "amount_mismatch payload_json", t09QueryStr(t, gdb, "SELECT CAST(payload_json AS CHAR) AS v FROM reconcile_case WHERE id = ?", mismatchCaseID), "external_ref", ext1)

	// 重复金额不一致回调幂等
	w = e.postPaymentCallback(t, payment.ProviderMock, rawMismatch, sigMismatch)
	t09ExpectOK(t, w, http.StatusOK, "重复金额不一致回调")
	t09Equal(t, "重复金额不一致工单数仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "amount_mismatch", ext1), 1)

	// mock-confirm 模拟支付成功（使用正确金额，重新走真实验签与状态机）
	w = f.do(t, "POST", "/v1/payments/"+pid1+"/mock-confirm", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "mock-confirm 支付确认")
	payView := t09Decode[t10Payment](t, w, "mock-confirm 支付确认")
	t09Equal(t, "mock-confirm 后 payment 状态", payView.Status, "paid")
	t09Equal(t, "mock-confirm 后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "paid")
	t09Equal(t, "mock-confirm 后 payment.succeeded 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", pid1), 1)
	// 重复 mock-confirm 幂等
	w = f.do(t, "POST", "/v1/payments/"+pid1+"/mock-confirm", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复 mock-confirm")
	t09Equal(t, "重复 mock-confirm 后审计数仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", pid1), 1)
	// 未知支付单 404
	w = f.do(t, "POST", "/v1/payments/TEST_NOT_EXISTS_PAYMENT/mock-confirm", cust, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "mock-confirm 不存在支付单")
	// 非订单相关方不能 mock-confirm
	w = f.do(t, "POST", "/v1/payments/"+pid1+"/mock-confirm", f.tokens["operator"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无关用户 mock-confirm")

	// ---- (c) 退款回调：验签、落账、幂等 ----
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid1+"/refund", admin, `{"reason":"TEST_管理员退款回调"}`, map[string]string{"Idempotency-Key": "TEST_T10_CB_REFUND_1"})
	t09ExpectOK(t, w, http.StatusOK, "管理员发起退款（等待回调）")
	rr := t09Decode[t10RefundResp](t, w, "管理员发起退款（等待回调）")
	t09Equal(t, "回调前退款状态", rr.Refund.Status, "pending")
	refund1ID := rr.Refund.ID
	refund1No := t09QueryStr(t, gdb, "SELECT refund_no AS v FROM refund WHERE id = ?", refund1ID)

	refundRaw := payment.BuildMockCallbackPayload(payment.CallbackEvent{
		Provider:  payment.ProviderMock,
		RefundNo:  refund1No,
		AmountFen: 760,
		Status:    "success",
	})
	// 退款回调错误签名 → 403
	w = e.f.do(t, "POST", "/v1/refunds/callback/mock", "", string(refundRaw), map[string]string{
		payment.MockSignatureHeader: payment.SignMockPayload("WRONG", refundRaw),
	})
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "退款回调签名错误")
	t09Equal(t, "退款回调失败后 refund 仍 pending", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", refund1ID), "pending")

	// 正确签名退款回调 → 200 并完成退款
	w = f.do(t, "POST", "/v1/refunds/callback/mock", "", string(refundRaw), map[string]string{
		payment.MockSignatureHeader: payment.SignMockPayload(t10MockSecret, refundRaw),
	})
	t09ExpectOK(t, w, http.StatusOK, "退款回调成功")
	t09Equal(t, "退款回调后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", refund1ID), "success")
	if t10QueryNullTime(t, gdb, "SELECT completed_at AS v FROM refund WHERE id = ?", refund1ID) == nil {
		t.Errorf("退款回调后 completed_at 为空")
	}
	t09Equal(t, "退款回调后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid1), "refunded")
	t09Equal(t, "退款回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "refunded")
	t09Equal(t, "退款回调后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid1), 760)
	t09Equal(t, "退款回调后 refund.succeeded 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "refund.succeeded", refund1ID), 1)

	// 重复退款回调幂等
	w = f.do(t, "POST", "/v1/refunds/callback/mock", "", string(refundRaw), map[string]string{
		payment.MockSignatureHeader: payment.SignMockPayload(t10MockSecret, refundRaw),
	})
	t09ExpectOK(t, w, http.StatusOK, "重复退款回调")
	t09Equal(t, "重复退款回调后 refund.succeeded 审计仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "refund.succeeded", refund1ID), 1)
	t09Equal(t, "重复退款回调后退款记录仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bid1), 1)

	// ---- (d) 支付失败回调：payment failed 并释放 pending_key，订单保持待支付可取消 ----
	body2 := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_CB_EDGE_2", body2)
	t09ExpectOK(t, w, http.StatusCreated, "创建失败回调订单")
	book2 := t09Decode[t10CreateResp](t, w, "创建失败回调订单")
	bid2 := book2.Booking.ID
	pid2 := book2.Payment.PaymentID
	ext2 := "MOCK-PAY-" + pid2

	w = e.postSignedMockPaymentCallback(t, pid2, ext2, 760, "failed")
	t09ExpectOK(t, w, http.StatusOK, "支付失败回调")
	t09Equal(t, "失败回调后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid2), "failed")
	t09Equal(t, "失败回调后 pending_key 释放", t09QueryNullStr(t, gdb, "SELECT pending_key AS v FROM payment WHERE id = ?", pid2) == nil, true)
	t09Equal(t, "失败回调后 booking 仍 pending_payment", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid2), "pending_payment")
	t09Equal(t, "payment.failed 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.failed", pid2), 1)
	t10AssertNoRefund(t, gdb, bid2)

	// 取消待支付订单：释放库存/时段，无退款；支付单保持 failed
	soldBefore := t10ItemSoldQty(t, gdb, pub.Items[0].ID)
	slotBefore := t10SlotReservedQty(t, gdb, pub.Slots[0].ID)
	w = f.do(t, "POST", "/v1/bookings/"+bid2+"/cancel", cust, `{"reason":"TEST_取消待支付"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消待支付订单")
	cr := t09Decode[t10CancelResp](t, w, "取消待支付订单")
	t09Equal(t, "取消待支付订单状态", cr.Booking.Status, "cancelled")
	if cr.Refund != nil {
		t.Errorf("取消待支付订单不应产生退款: %+v", cr.Refund)
	}
	t09Equal(t, "取消待支付库存释放", t10ItemSoldQty(t, gdb, pub.Items[0].ID), soldBefore-1)
	t09Equal(t, "取消待支付时段释放", t10SlotReservedQty(t, gdb, pub.Slots[0].ID), slotBefore-1)
	t09Equal(t, "取消待支付 payment 保持 failed", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid2), "failed")
	t10AssertNoRefund(t, gdb, bid2)

	// ---- (e) 孤儿回调（未知外部单号）：落 orphan_callback 工单，重复幂等 ----
	rawOrphan := e.mockCallbackPayload("", "MOCK-PAY-ORPHAN-UNKNOWN", 500, "success")
	sigOrphan := payment.SignMockPayload(t10MockSecret, rawOrphan)
	w = e.postPaymentCallback(t, payment.ProviderMock, rawOrphan, sigOrphan)
	t09ExpectOK(t, w, http.StatusOK, "孤儿回调")
	t09Equal(t, "orphan_callback 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "orphan_callback", "MOCK-PAY-ORPHAN-UNKNOWN"), 1)
	orphanCaseID := t09QueryStr(t, gdb, "SELECT id AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "orphan_callback", "MOCK-PAY-ORPHAN-UNKNOWN")
	if t09QueryNullStr(t, gdb, "SELECT payment_id AS v FROM reconcile_case WHERE id = ?", orphanCaseID) != nil {
		t.Errorf("orphan_callback 不应关联 payment_id")
	}
	if t09QueryNullStr(t, gdb, "SELECT booking_id AS v FROM reconcile_case WHERE id = ?", orphanCaseID) != nil {
		t.Errorf("orphan_callback 不应关联 booking_id")
	}
	t09Equal(t, "孤儿回调实际金额", t09QueryInt(t, gdb, "SELECT actual_amount_fen AS v FROM reconcile_case WHERE id = ?", orphanCaseID), 500)
	// 重复孤儿回调幂等
	w = e.postPaymentCallback(t, payment.ProviderMock, rawOrphan, sigOrphan)
	t09ExpectOK(t, w, http.StatusOK, "重复孤儿回调")
	t09Equal(t, "重复孤儿回调工单数仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "orphan_callback", "MOCK-PAY-ORPHAN-UNKNOWN"), 1)

	// ---- (f) 微信渠道骨架：未配置 → 503 CHANNEL_UNAUTHORIZED ----
	if t10Err := e.f.do(t, "POST", "/v1/payments/callback/wechat", "", `{}`, nil); t10Err.Code != http.StatusServiceUnavailable {
		t.Fatalf("微信未配置支付回调 status=%d body=%s want=503", t10Err.Code, t10Err.Body.String())
	} else {
		_, det := t09ExpectErr(t, t10Err, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "微信未配置支付回调")
		t09Equal(t, "微信回调 details.channel_code", det["channel_code"], "CHANNEL_UNAUTHORIZED")
	}
	w = f.do(t, "POST", "/v1/refunds/callback/wechat", "", `{}`, nil)
	_, det := t09ExpectErr(t, w, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "微信未配置退款回调")
	t09Equal(t, "微信退款回调 details.channel_code", det["channel_code"], "CHANNEL_UNAUTHORIZED")

	// 微信渠道未配置时下单：整事务回滚（不占库存、不建订单/支付）
	defaultRouter := f.router
	f.router = t10Router(t, gdb, e.clk, payment.ProviderWechat, payment.WechatConfig{})
	bookingsBefore := t10BookingCount(t, gdb)
	soldBeforeWechat := t10ItemSoldQty(t, gdb, pub.Items[0].ID)
	w = e.postBooking(t, "TEST_T10_WECHAT_UNCONFIGURED", t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2))
	_, det = t09ExpectErr(t, w, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "微信未配置下单")
	t09Equal(t, "微信下单 details.channel_code", det["channel_code"], "CHANNEL_UNAUTHORIZED")
	t09Equal(t, "微信下单失败事务回滚-订单数", t10BookingCount(t, gdb), bookingsBefore)
	t09Equal(t, "微信下单失败事务回滚-库存", t10ItemSoldQty(t, gdb, pub.Items[0].ID), soldBeforeWechat)

	// 微信骨架已配置：回调按 HMAC 验签可用，未知外部单号落 orphan_callback(provider=wechat)
	wechatKey := "TEST_WECHAT_APIV3_KEY"
	f.router = t10Router(t, gdb, e.clk, payment.ProviderWechat, payment.WechatConfig{
		AppID: "TEST_APPID", MchID: "TEST_MCHID", APIV3Key: wechatKey,
	})
	wechatRaw := []byte(`{"external_ref":"TEST_WECHAT_ORPHAN_EXT","amount_fen":100,"status":"success"}`)
	// 缺少/错误签名 403
	w = f.do(t, "POST", "/v1/payments/callback/wechat", "", string(wechatRaw), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "微信已配置缺签名")
	w = f.do(t, "POST", "/v1/payments/callback/wechat", "", string(wechatRaw), map[string]string{
		payment.WechatSignatureHeader: payment.SignMockPayload(wechatKey, wechatRaw),
	})
	t09ExpectOK(t, w, http.StatusOK, "微信已配置骨架回调")
	t09Equal(t, "微信 orphan 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND provider = ? AND external_ref = ?", "orphan_callback", "wechat", "TEST_WECHAT_ORPHAN_EXT"), 1)
	f.router = defaultRouter

	// ---- (g) 对账工单管理 API ----
	w = f.do(t, "GET", "/v1/admin/reconcile-cases?status=open", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "对账工单列表")
	rcPage := t09Decode[t09Page[t10ReconcileCase]](t, w, "对账工单列表")
	if rcPage.Total < 3 {
		t.Errorf("对账工单 total=%d want>=3 (amount_mismatch+orphan+wechat_orphan)", rcPage.Total)
	}
	for _, rc := range rcPage.Items {
		if rc.Status != "open" {
			t.Errorf("status=open 过滤返回非 open 工单: %+v", rc)
		}
		if rc.ID == mismatchCaseID {
			t09Equal(t, "列表 amount_mismatch 类型", rc.Type, "amount_mismatch")
			t09Equal(t, "列表 expected", t10DerefInt(rc.ExpectedAmountFen), 760)
			t09Equal(t, "列表 actual", t10DerefInt(rc.ActualAmountFen), 761)
		}
	}
	w = f.do(t, "GET", "/v1/admin/reconcile-cases", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问对账工单")
	w = f.do(t, "GET", "/v1/admin/reconcile-cases", f.tokens["operator"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营访问对账工单")

	// 处理状态非法 → 400
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+mismatchCaseID+"/resolve", admin, `{"status":"open","resolution":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "对账处理状态非法")
	// 处理结论超长 → 400
	longRes := strings.Repeat("长", 513)
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+mismatchCaseID+"/resolve", admin, `{"resolution":`+jsonString(longRes)+`}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "对账处理结论超长")
	// 正常处理为 resolved（默认 status）
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+mismatchCaseID+"/resolve", admin, `{"resolution":"TEST_已人工核对金额"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "对账工单处理")
	resolved := t09Decode[t10ReconcileCase](t, w, "对账工单处理")
	t09Equal(t, "处理后状态", resolved.Status, "resolved")
	t09Equal(t, "处理结论", t10DerefStr(resolved.Resolution), "TEST_已人工核对金额")
	t09Equal(t, "处理人", t10DerefStr(resolved.ResolvedBy), f.adminID)
	if resolved.ResolvedAt == nil {
		t.Errorf("resolved_at 为空")
	}
	t09Equal(t, "处理审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "reconcile_case.resolve", mismatchCaseID), 1)
	// 重复处理 → 409 INVALID_STATE_TRANSITION
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+mismatchCaseID+"/resolve", admin, `{"status":"ignored"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复处理对账工单")
	// 标记 ignored
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+orphanCaseID+"/resolve", admin, `{"status":"ignored","conclusion":"TEST_忽略孤儿回调"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "对账工单标记 ignored")
	ignored := t09Decode[t10ReconcileCase](t, w, "对账工单标记 ignored")
	t09Equal(t, "ignored 状态", ignored.Status, "ignored")
	t09Equal(t, "ignored conclusion 字段写入 resolution", t10DerefStr(ignored.Resolution), "TEST_忽略孤儿回调")
	// 不存在工单 404；非管理员处理 403
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/TEST_NOT_EXISTS_CASE/resolve", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "处理不存在对账工单")
	w = f.do(t, "POST", "/v1/admin/reconcile-cases/"+mismatchCaseID+"/resolve", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客处理对账工单")

	// ---- (h) outbox 任务管理列表 ----
	w = f.do(t, "GET", "/v1/admin/outbox-tasks", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "outbox 任务列表")
	obPage := t09Decode[t09Page[t10OutboxTask]](t, w, "outbox 任务列表")
	if obPage.Total < 3 {
		t.Errorf("outbox 任务 total=%d want>=3", obPage.Total)
	}
	foundMockTask := false
	for _, task := range obPage.Items {
		if task.Topic == payment.TaskMockPaymentCallback && task.Status == "pending" {
			foundMockTask = true
			if task.PayloadJSON == nil || task.PayloadJSON["payment_id"] == nil {
				t.Errorf("outbox 任务 payload_json 缺 payment_id: %+v", task)
			}
		}
		// API 状态枚举不应暴露 DB 的 succeeded/running
		if task.Status == "succeeded" || task.Status == "running" {
			t.Errorf("outbox API 状态未映射: %+v", task)
		}
	}
	if !foundMockTask {
		t.Errorf("outbox 列表未找到 pending mock_payment_callback 任务")
	}
	w = f.do(t, "GET", "/v1/admin/outbox-tasks?status=pending", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "outbox 任务 pending 过滤")
	obPending := t09Decode[t09Page[t10OutboxTask]](t, w, "outbox 任务 pending 过滤")
	for _, task := range obPending.Items {
		if task.Status != "pending" {
			t.Errorf("status=pending 过滤返回 %q", task.Status)
		}
	}
	w = f.do(t, "GET", "/v1/admin/outbox-tasks", cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问 outbox 列表")

	// 错误 JSON 处理参数不影响：使用非合法 JSON 已覆盖；校验 unknown 支付渠道回调 400
	w = f.do(t, "POST", "/v1/payments/callback/unknown", "", `{}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "未知渠道回调")
}
