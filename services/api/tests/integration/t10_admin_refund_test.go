package integration

import (
	"net/http"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
)

// TestT10AdminRefundLimits 覆盖：
//   - 已核销订单：商户/顾客不能通过 POST /v1/bookings/{id}/refund 退款（403）；仅平台管理员可通过
//     POST /v1/admin/bookings/{id}/refund 退款并留存 booking.refund_request 审计；
//   - 管理员部分退款 → payment partially_refunded、订单恢复原状态、累计可退减少；
//   - 累计退款超过实付 → 422 RULE_VIOLATION；全额退完后订单 refunded、payment refunded；
//   - 幂等键重放与冲突；未核销订单商户可退（走 /v1/bookings/{id}/refund + outbox 执行）。
func TestT10AdminRefundLimits(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	cust := f.tokens["customer"]
	admin := f.tokens["admin"]
	operator := f.tokens["operator"]

	pub := e.newSession(t, 3800, 5, 5)
	book := e.createAndPay(t, pub, 1, "TEST_T10_ADMIN_REFUND_BOOK")
	bid := book.Booking.ID
	pid := book.Payment.PaymentID
	t09Equal(t, "订金", t10DerefInt(book.Booking.DepositAmountFen), 760)

	// 确认并核销（staff_confirm）
	w := f.do(t, "POST", "/v1/merchant/orders/"+bid+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认订单")
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem", staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "核销订单")
	t09Equal(t, "核销后状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "redeemed")

	// 已核销：商户 owner、顾客、staff 走普通退款入口均被拒绝 403
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/refund", owner, `{"reason":"TEST_商户试图退已核销"}`, nil)
	msg, _ := t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "商户退已核销订单")
	if msg != "已核销订单仅平台管理员可退款" {
		t.Errorf("商户退已核销 message=%q", msg)
	}
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/refund", cust, `{"reason":"TEST_顾客试图退已核销"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客退已核销订单")
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/refund", staff, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 退已核销订单")
	t10AssertNoRefund(t, gdb, bid)

	// 管理员专用入口：非管理员 403
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", owner, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "商户访问管理员退款入口")
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客访问管理员退款入口")
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", operator, `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营访问管理员退款入口")
	t10AssertNoRefund(t, gdb, bid)

	// 参数校验：负数 400；超过实付 422 RULE_VIOLATION
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{"amount_fen":-1}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "负数退款金额")
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{"amount_fen":761}`, map[string]string{"Idempotency-Key": "TEST_T10_ADMIN_RF_OVER"})
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "退款超过实付")
	t09Equal(t, "超限后仍为 redeemed", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "redeemed")
	t10AssertNoRefund(t, gdb, bid)
	t09Equal(t, "超限后无退款审计", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.refund_request", bid), 0)
	// 不存在订单 404（用合法 ULID 形态的不存在 ID）
	w = f.do(t, "POST", "/v1/admin/bookings/01ITT10NOTEXISTBOOKING0000/refund", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "管理员退款不存在订单")

	// 第一次部分退款 300
	const key1 = "TEST_T10_ADMIN_RF_1"
	body1 := `{"amount_fen":300,"reason":"TEST_部分退款一"}`
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, body1, map[string]string{"Idempotency-Key": key1})
	t09ExpectOK(t, w, http.StatusOK, "管理员部分退款")
	r1 := t09Decode[t10RefundResp](t, w, "管理员部分退款")
	t09Equal(t, "部分退款金额", r1.Refund.AmountFen, 300)
	t09Equal(t, "部分退款状态", r1.Refund.Status, "pending")
	t09Equal(t, "部分退款后订单状态", r1.Booking.Status, "refund_pending")
	rf1 := r1.Refund.ID
	t09Equal(t, "部分退款 payment_id", t09QueryStr(t, gdb, "SELECT payment_id AS v FROM refund WHERE id = ?", rf1), pid)
	t09Equal(t, "部分退款请求人=admin", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", rf1), f.adminID)
	t09Equal(t, "部分退款审批人=admin", t09QueryStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE id = ?", rf1), f.adminID)
	t09Equal(t, "部分退款 refund_from_status=redeemed", t09QueryStr(t, gdb, "SELECT refund_from_status AS v FROM booking WHERE id = ?", bid), "redeemed")
	t09Equal(t, "booking.refund_request 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ? AND actor_id = ?", "booking.refund_request", bid, f.adminID), 1)
	t09Equal(t, "部分退款 refund.execute 任务数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskRefundExecute, rf1), 1)

	// 幂等冲突：同 key 不同金额 → 409
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{"amount_fen":301,"reason":"TEST_部分退款一"}`, map[string]string{"Idempotency-Key": key1})
	t09ExpectErr(t, w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "管理员退款同 key 不同金额")
	// 幂等重放：同 key 同金额返回同一退款单
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, body1, map[string]string{"Idempotency-Key": key1})
	t09ExpectOK(t, w, http.StatusOK, "管理员退款幂等重放")
	r1Replay := t09Decode[t10RefundResp](t, w, "管理员退款幂等重放")
	t09Equal(t, "幂等重放退款 id", r1Replay.Refund.ID, rf1)
	t09Equal(t, "幂等重放不新增退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bid), 1)
	t09Equal(t, "幂等重放不新增审计", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.refund_request", bid), 1)

	// 部分退款执行：累计 300 < 760 → payment partially_refunded，订单恢复 redeemed
	res := e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("部分退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "部分退款后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", rf1), "success")
	t09Equal(t, "部分退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid), "partially_refunded")
	t09Equal(t, "部分退款后 booking 恢复 redeemed", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "redeemed")
	t09Equal(t, "部分退款后 refund_from_status 清空", t09QueryNullStr(t, gdb, "SELECT refund_from_status AS v FROM booking WHERE id = ?", bid) == nil, true)
	t09Equal(t, "部分退款后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid), 300)
	t09Equal(t, "部分退款后 booking.refunded_at 为空", t10QueryNullTime(t, gdb, "SELECT refunded_at AS v FROM booking WHERE id = ?", bid) == nil, true)

	w = f.do(t, "GET", "/v1/bookings/"+bid, admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "部分退款后订单详情")
	det := t09Decode[t10Detail](t, w, "部分退款后订单详情")
	t09Equal(t, "详情订单状态", det.Booking.Status, "redeemed")
	t09Equal(t, "详情已退金额", t10DerefInt(det.Booking.RefundedAmountFen), 300)
	if det.Payment == nil || det.Payment.Status != "partially_refunded" {
		t.Errorf("详情支付单状态异常: %+v", det.Payment)
	}
	if len(det.Refunds) != 1 || det.Refunds[0].Status != "succeeded" || det.Refunds[0].AmountFen != 300 {
		t.Errorf("详情退款记录异常: %+v", det.Refunds)
	}

	// 第二次退款超过剩余可退（760-300=460）→ 422 RULE_VIOLATION
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{"amount_fen":461,"reason":"TEST_超过剩余"}`, map[string]string{"Idempotency-Key": "TEST_T10_ADMIN_RF_OVER2"})
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "累计退款超过实付")
	t09Equal(t, "累计超限后仍只有 1 笔退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bid), 1)

	// 第二次退款默认退剩余全部 460
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{"reason":"TEST_补齐剩余退款"}`, map[string]string{"Idempotency-Key": "TEST_T10_ADMIN_RF_2"})
	t09ExpectOK(t, w, http.StatusOK, "第二次管理员退款")
	r2 := t09Decode[t10RefundResp](t, w, "第二次管理员退款")
	t09Equal(t, "第二次退款金额=剩余 460", r2.Refund.AmountFen, 460)
	r2ID := r2.Refund.ID
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("第二次退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "累计退款后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", r2ID), "success")
	t09Equal(t, "累计退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid), "refunded")
	t09Equal(t, "累计退款后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "refunded")
	t09Equal(t, "累计退款后 refunded_amount_fen=760", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid), 760)
	if t10QueryNullTime(t, gdb, "SELECT refunded_at AS v FROM booking WHERE id = ?", bid) == nil {
		t.Errorf("累计退款后 refunded_at 为空")
	}
	t09Equal(t, "累计退款总额=实付", t09QueryInt(t, gdb, "SELECT COALESCE(SUM(amount_fen),0) AS v FROM refund WHERE booking_id = ? AND status = 'success'", bid), 760)
	t09Equal(t, "累计退款记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bid), 2)
	t09Equal(t, "booking.refund_request 审计总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.refund_request", bid), 2)
	t09Equal(t, "refund.succeeded 审计总数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id IN (?, ?)", "refund.succeeded", rf1, r2ID), 2)

	// 已全额退款后再退 → 409 INVALID_STATE_TRANSITION
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid+"/refund", admin, `{}`, map[string]string{"Idempotency-Key": "TEST_T10_ADMIN_RF_3"})
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已退款订单再次管理员退款")

	// ---- 未核销订单：商户 owner 可通过 /v1/bookings/{id}/refund 退款，worker 执行 ----
	pub2 := e.newSession(t, 3800, 3, 3)
	book2 := e.createAndPay(t, pub2, 1, "TEST_T10_MERCHANT_REFUND_BOOK")
	bid2 := book2.Booking.ID
	pid2 := book2.Payment.PaymentID
	const mkey = "TEST_T10_MERCHANT_RF_1"
	mbody := `{"reason":"TEST_商户主动退款"}`
	w = f.do(t, "POST", "/v1/bookings/"+bid2+"/refund", owner, mbody, map[string]string{"Idempotency-Key": mkey})
	t09ExpectOK(t, w, http.StatusOK, "商户退款未核销订单")
	mr := t09Decode[t10RefundResp](t, w, "商户退款未核销订单")
	t09Equal(t, "商户退款金额", mr.Refund.AmountFen, 760)
	t09Equal(t, "商户退款状态", mr.Refund.Status, "pending")
	t09Equal(t, "商户退款后订单状态", mr.Booking.Status, "refund_pending")
	t09Equal(t, "商户退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", mr.Refund.ID), f.ownerID)
	// 重放
	w = f.do(t, "POST", "/v1/bookings/"+bid2+"/refund", owner, mbody, map[string]string{"Idempotency-Key": mkey})
	t09ExpectOK(t, w, http.StatusOK, "商户退款幂等重放")
	mrReplay := t09Decode[t10RefundResp](t, w, "商户退款幂等重放")
	t09Equal(t, "商户退款重放 id", mrReplay.Refund.ID, mr.Refund.ID)
	t09Equal(t, "商户退款不重复写入", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bid2), 1)
	// 已进入 refund_pending 后再次退款（新 key）→ 409
	w = f.do(t, "POST", "/v1/bookings/"+bid2+"/refund", owner, `{"reason":"TEST_再次退款"}`, map[string]string{"Idempotency-Key": "TEST_T10_MERCHANT_RF_2"})
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "退款中再次商户退款")
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("商户退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "商户退款后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid2), "refunded")
	t09Equal(t, "商户退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid2), "refunded")
	t09Equal(t, "商户退款后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid2), 760)
	t09Equal(t, "商户退款后库存释放", t10ItemSoldQty(t, gdb, pub2.Items[0].ID), 0)
	t09Equal(t, "商户退款后时段释放", t10SlotReservedQty(t, gdb, pub2.Slots[0].ID), 0)

}
