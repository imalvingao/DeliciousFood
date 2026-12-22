package integration

import (
	"net/http"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
)

// TestT10CancelAndRefundRules 覆盖取消/退款规则：
//   - 顾客开席前取消（默认 cancel_cutoff_hours=0 不设截止）全额退订金，幂等键 cancel:<bookingID>，worker 执行原路退款；
//   - 规则快照 cancel_cutoff_hours=24 时，超过截止线取消不退订金；
//   - 开席后顾客取消不退；未到场（closed_no_show）顾客/商户不能直接退款；
//   - 商户取消全额退订金（系统自动审批）；
//   - 商户变更场次地点自动全额退订金（系统发起、自动审批，refund.execute 异步执行）；
//   - 爽约关闭后平台管理员可人工全额退款；
//   - 非法状态迁移返回 409 INVALID_STATE_TRANSITION。
func TestT10CancelAndRefundRules(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	owner := f.tokens["owner"]
	admin := f.tokens["admin"]

	// ---- (a) 顾客开席前取消：默认不设截止，全额退订金 ----
	pubA := e.newSession(t, 3800, 5, 5)
	bookA := e.createAndPay(t, pubA, 1, "TEST_T10_CANCEL_A")
	bidA := bookA.Booking.ID
	pidA := bookA.Payment.PaymentID
	t09Equal(t, "A 订金", t10DerefInt(bookA.Booking.DepositAmountFen), 760)
	if bookA.Booking.RuleSnapshot == nil || bookA.Booking.RuleSnapshot.CancelCutoffHours != 0 {
		t.Fatalf("A 默认规则快照 cancel_cutoff_hours 应为 0: %+v", bookA.Booking.RuleSnapshot)
	}
	t09Equal(t, "A 支付后库存", t10ItemSoldQty(t, gdb, pubA.Items[0].ID), 1)
	t09Equal(t, "A 支付后时段", t10SlotReservedQty(t, gdb, pubA.Slots[0].ID), 1)

	w := f.do(t, "POST", "/v1/bookings/"+bidA+"/cancel", cust, `{"reason":"TEST_顾客临时有事"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "顾客开席前取消")
	ca := t09Decode[t10CancelResp](t, w, "顾客开席前取消")
	t09Equal(t, "A 取消后订单状态", ca.Booking.Status, "refund_pending")
	if ca.Booking.CancelledAt == nil {
		t.Errorf("A 取消后 cancelled_at 为空")
	}
	if ca.Refund == nil {
		t.Fatalf("A 应创建退款单")
	}
	t09Equal(t, "A 退款状态", ca.Refund.Status, "pending")
	t09Equal(t, "A 退款金额", ca.Refund.AmountFen, 760)
	t09Equal(t, "A 退款原因", t10DerefStr(ca.Refund.Reason), "TEST_顾客临时有事")
	if ca.Refund.RefundedAt != nil {
		t.Errorf("pending 退款不应有 refunded_at")
	}
	t09Equal(t, "A 退款幂等键", t09QueryStr(t, gdb, "SELECT idempotency_key AS v FROM refund WHERE id = ?", ca.Refund.ID), "cancel:"+bidA)
	t09Equal(t, "A 退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", ca.Refund.ID), f.custID)
	t09Equal(t, "A 顾客取消无自动审批人", t09QueryNullStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE id = ?", ca.Refund.ID) == nil, true)
	t09Equal(t, "A 取消后库存释放", t10ItemSoldQty(t, gdb, pubA.Items[0].ID), 0)
	t09Equal(t, "A 取消后时段释放", t10SlotReservedQty(t, gdb, pubA.Slots[0].ID), 0)
	t09Equal(t, "A 取消后支付仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidA), "paid")
	t09Equal(t, "A refund.execute 任务数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskRefundExecute, ca.Refund.ID), 1)
	t09Equal(t, "A booking.cancel 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ? AND actor_id = ?", "booking.cancel", bidA, f.custID), 1)

	// 退款处理中重复取消 → 409
	w = f.do(t, "POST", "/v1/bookings/"+bidA+"/cancel", cust, `{"reason":"TEST_重复取消"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "退款处理中重复取消")
	t09Equal(t, "A 重复取消不新增退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidA), 1)

	// Worker 执行退款
	res := e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("A 退款 outbox 未成功: %+v", res)
	}
	refundAID := ca.Refund.ID
	refundANo := t09QueryStr(t, gdb, "SELECT refund_no AS v FROM refund WHERE id = ?", refundAID)
	t09Equal(t, "A worker 后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", refundAID), "success")
	t09Equal(t, "A 渠道退款单号", t09QueryStr(t, gdb, "SELECT external_ref AS v FROM refund WHERE id = ?", refundAID), "MOCK-REF-"+refundANo)
	if t10QueryNullTime(t, gdb, "SELECT completed_at AS v FROM refund WHERE id = ?", refundAID) == nil {
		t.Errorf("A completed_at 为空")
	}
	t09Equal(t, "A refund 后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidA), "refunded")
	t09Equal(t, "A refund 后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidA), "refunded")
	t09Equal(t, "A refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidA), 760)
	if t10QueryNullTime(t, gdb, "SELECT refunded_at AS v FROM booking WHERE id = ?", bidA) == nil {
		t.Errorf("A booking.refunded_at 为空")
	}
	t09Equal(t, "A refund_from_status 清空", t09QueryNullStr(t, gdb, "SELECT refund_from_status AS v FROM booking WHERE id = ?", bidA) == nil, true)
	t09Equal(t, "A refund.succeeded 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "refund.succeeded", refundAID), 1)

	w = f.do(t, "GET", "/v1/bookings/"+bidA, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "A 退款后详情")
	detA := t09Decode[t10Detail](t, w, "A 退款后详情")
	t09Equal(t, "A 详情订单状态", detA.Booking.Status, "refunded")
	t09Equal(t, "A 详情已退金额", t10DerefInt(detA.Booking.RefundedAmountFen), 760)
	if detA.Payment == nil || detA.Payment.Status != "refunded" {
		t.Errorf("A 详情支付单状态异常: %+v", detA.Payment)
	}
	if len(detA.Refunds) != 1 || detA.Refunds[0].Status != "succeeded" || detA.Refunds[0].AmountFen != 760 {
		t.Errorf("A 详情退款记录异常: %+v", detA.Refunds)
	}
	if t10DerefStr(detA.Refunds[0].ProviderRefundID) == "" {
		t.Errorf("A 详情退款缺少渠道退款单号")
	}
	w = f.do(t, "POST", "/v1/bookings/"+bidA+"/cancel", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已退款订单再次取消")

	// ---- (b) 规则快照 cancel_cutoff_hours=24：超过截止线取消不退 ----
	pubC := e.newSession(t, 3800, 5, 5)
	cutoffRule := `{"deposit_ratio_bp":2000,"cancel_cutoff_hours":24,"refund_policy_text":"TEST_取消需提前24小时","missed_policy_text":"TEST_爽约不退","rule_version":"v2"}`
	mustExec(t, gdb, "UPDATE business_session SET rule_snapshot_json = ?, version = version + 1 WHERE id = ?", cutoffRule, pubC.ID)
	bookC := e.createAndPay(t, pubC, 1, "TEST_T10_CANCEL_CUTOFF")
	bidC := bookC.Booking.ID
	pidC := bookC.Payment.PaymentID
	if bookC.Booking.RuleSnapshot == nil {
		t.Fatalf("C 缺少规则快照")
	}
	t09Equal(t, "C 快照 cutoff", bookC.Booking.RuleSnapshot.CancelCutoffHours, 24)
	t09Equal(t, "C 快照 rule_version", bookC.Booking.RuleSnapshot.RuleVersion, "v2")
	t10RequireContains(t, "C 快照退款文案", bookC.Booking.RuleSnapshot.RefundPolicyText, "24")

	// 08:00 距 11:00 开席仅 3 小时 < 24 小时 → 取消不退订金
	w = f.do(t, "POST", "/v1/bookings/"+bidC+"/cancel", cust, `{"reason":"TEST_截止后取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "超过取消截止线取消")
	cc := t09Decode[t10CancelResp](t, w, "超过取消截止线取消")
	t09Equal(t, "C 取消后状态", cc.Booking.Status, "cancelled")
	if cc.Refund != nil {
		t.Errorf("超过截止线不应退款: %+v", cc.Refund)
	}
	t09Equal(t, "C 无退款记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidC), 0)
	t09Equal(t, "C payment 仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidC), "paid")
	t09Equal(t, "C booking.refunded_amount_fen=0", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidC), 0)
	t09Equal(t, "C 库存释放", t10ItemSoldQty(t, gdb, pubC.Items[0].ID), 0)
	t09Equal(t, "C 时段释放", t10SlotReservedQty(t, gdb, pubC.Slots[0].ID), 0)
	// 已取消订单再请求退款 → 409
	w = f.do(t, "POST", "/v1/bookings/"+bidC+"/refund", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已取消订单请求退款")

	// ---- (c) 商户变更地点：自动全额退订金（系统发起/审批，worker 执行） ----
	pubE := e.newSession(t, 4200, 5, 5)
	bookE := e.createAndPay(t, pubE, 1, "TEST_T10_LOCATION_E")
	bidE := bookE.Booking.ID
	pidE := bookE.Payment.PaymentID
	w = f.do(t, "POST", "/v1/merchant/orders/"+bidE+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "E 确认订单")
	t09Equal(t, "E 实际订金", t09QueryInt(t, gdb, "SELECT deposit_fen AS v FROM booking WHERE id = ?", bidE), 840)

	w = f.do(t, "PATCH", "/v1/merchant/sessions/"+pubE.ID+"/location", owner, `{"address":"TEST_新地点","lat":32.22,"lng":122.22,"reason":"TEST_场地变更"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "E 变更场次地点")
	t09Equal(t, "E 订单进入 refund_pending", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidE), "refund_pending")
	t09Equal(t, "E refund_from_status=confirmed", t09QueryStr(t, gdb, "SELECT refund_from_status AS v FROM booking WHERE id = ?", bidE), "confirmed")
	t09Equal(t, "E 自动退款单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidE), 1)
	t09Equal(t, "E 自动退款金额", t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM refund WHERE booking_id = ?", bidE), 840)
	t09Equal(t, "E 自动退款请求人=system", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE booking_id = ?", bidE), "system")
	t09Equal(t, "E 自动退款审批人=system", t09QueryStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE booking_id = ?", bidE), "system")
	eRefundID := t09QueryStr(t, gdb, "SELECT id AS v FROM refund WHERE booking_id = ?", bidE)
	t10RequireContains(t, "E 自动退款原因", t09QueryStr(t, gdb, "SELECT reason AS v FROM refund WHERE id = ?", eRefundID), "地点")
	t09Equal(t, "E refund.execute 任务数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskRefundExecute, eRefundID), 1)
	t09Equal(t, "E 库存释放", t10ItemSoldQty(t, gdb, pubE.Items[0].ID), 0)
	t09Equal(t, "E 时段释放", t10SlotReservedQty(t, gdb, pubE.Slots[0].ID), 0)
	res = e.runOutbox(t)
	// 同时消费 notify_session_changed + refund.execute；至少 2 个成功任务
	if res.Succeeded < 2 {
		t.Fatalf("E 地点变更 outbox 任务成功数=%d want>=2: %+v", res.Succeeded, res)
	}
	t09Equal(t, "E 退款完成后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidE), "refunded")
	t09Equal(t, "E 退款完成后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidE), "refunded")
	t09Equal(t, "E refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidE), 840)

	// ---- (d) 准备开席后场景：B（confirmed）/ NS（confirmed 爽约）/ D（paid 商户取消） ----
	pubB := e.newSession(t, 3800, 5, 5)
	bookB := e.createAndPay(t, pubB, 1, "TEST_T10_CANCEL_AFTER_START")
	bidB := bookB.Booking.ID
	pidB := bookB.Payment.PaymentID
	w = f.do(t, "POST", "/v1/merchant/orders/"+bidB+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "B 确认订单")

	pubNS := e.newSession(t, 3800, 5, 5)
	bookNS := e.createAndPay(t, pubNS, 1, "TEST_T10_NO_SHOW")
	bidNS := bookNS.Booking.ID
	pidNS := bookNS.Payment.PaymentID
	w = f.do(t, "POST", "/v1/merchant/orders/"+bidNS+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "NS 确认订单")

	pubD := e.newSession(t, 3800, 5, 5)
	bookD := e.createAndPay(t, pubD, 1, "TEST_T10_MERCHANT_CANCEL_D")
	bidD := bookD.Booking.ID
	pidD := bookD.Payment.PaymentID

	// 推进到 11:05（开席后，尚未结束）
	e.clk.Set(t09Fixed.Add(3*time.Hour + 5*time.Minute))

	// B：开席后顾客取消 → 不退订金
	w = f.do(t, "POST", "/v1/bookings/"+bidB+"/cancel", cust, `{"reason":"TEST_开席后取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "开席后顾客取消")
	cb := t09Decode[t10CancelResp](t, w, "开席后顾客取消")
	t09Equal(t, "B 取消后状态", cb.Booking.Status, "cancelled")
	if cb.Refund != nil {
		t.Errorf("开席后顾客取消不应退款: %+v", cb.Refund)
	}
	t09Equal(t, "B 无退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidB), 0)
	t09Equal(t, "B payment 仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidB), "paid")
	t09Equal(t, "B 库存释放", t10ItemSoldQty(t, gdb, pubB.Items[0].ID), 0)
	t09Equal(t, "B 时段释放", t10SlotReservedQty(t, gdb, pubB.Slots[0].ID), 0)
	w = f.do(t, "POST", "/v1/bookings/"+bidB+"/refund", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "开席取消后请求退款")
	t10AssertNoRefund(t, gdb, bidB)

	// D：开席后商户取消 → 仍全额退订金（系统自动审批）
	w = f.do(t, "POST", "/v1/bookings/"+bidD+"/cancel", owner, `{"reason":"TEST_商户临时取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "商户取消订单")
	cd := t09Decode[t10CancelResp](t, w, "商户取消订单")
	t09Equal(t, "D 取消后状态", cd.Booking.Status, "refund_pending")
	if cd.Refund == nil {
		t.Fatalf("商户取消应创建退款单")
	}
	t09Equal(t, "D 退款金额", cd.Refund.AmountFen, 760)
	dRefundID := cd.Refund.ID
	t09Equal(t, "D 退款请求人=owner", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", dRefundID), f.ownerID)
	t09Equal(t, "D 退款审批人=system", t09QueryStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE id = ?", dRefundID), "system")
	t09Equal(t, "D 取消幂等键", t09QueryStr(t, gdb, "SELECT idempotency_key AS v FROM refund WHERE id = ?", dRefundID), "cancel:"+bidD)
	t09Equal(t, "D 库存释放", t10ItemSoldQty(t, gdb, pubD.Items[0].ID), 0)
	t09Equal(t, "D 时段释放", t10SlotReservedQty(t, gdb, pubD.Slots[0].ID), 0)
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("D 退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "D 退款后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidD), "refunded")
	t09Equal(t, "D 退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidD), "refunded")

	// ---- (e) 会话结束：爽约关闭 closed_no_show，订金不退；管理员可人工退款 ----
	e.clk.Set(t09Fixed.Add(7*time.Hour + 5*time.Minute))
	expired, noShow := e.runScheduled(t)
	t09Equal(t, "15:05 无新的超时订单", expired, 0)
	if noShow < 1 {
		t.Fatalf("爽约扫描 noShow=%d want>=1", noShow)
	}
	t09Equal(t, "NS 状态 closed_no_show", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidNS), "closed_no_show")
	t09Equal(t, "NS payment 仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidNS), "paid")
	t09Equal(t, "NS 无自动退款", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidNS), 0)

	w = f.do(t, "POST", "/v1/bookings/"+bidNS+"/cancel", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "爽约订单顾客取消")
	w = f.do(t, "POST", "/v1/bookings/"+bidNS+"/refund", cust, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "爽约订单顾客退款")
	w = f.do(t, "POST", "/v1/bookings/"+bidNS+"/refund", owner, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "爽约订单商户退款")
	t10AssertNoRefund(t, gdb, bidNS)

	// 管理员可对爽约订单人工全额退款
	w = f.do(t, "POST", "/v1/admin/bookings/"+bidNS+"/refund", admin, `{"reason":"TEST_爽约人工退款"}`, map[string]string{"Idempotency-Key": "TEST_T10_NS_ADMIN_REFUND"})
	t09ExpectOK(t, w, http.StatusOK, "管理员爽约退款")
	nsr := t09Decode[t10RefundResp](t, w, "管理员爽约退款")
	t09Equal(t, "NS 管理员退款金额", nsr.Refund.AmountFen, 760)
	t09Equal(t, "NS 管理员退款状态", nsr.Refund.Status, "pending")
	t09Equal(t, "NS 管理员退款请求人", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE id = ?", nsr.Refund.ID), f.adminID)
	t09Equal(t, "NS 管理员退款审批人", t09QueryStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE id = ?", nsr.Refund.ID), f.adminID)
	t09Equal(t, "NS booking.refund_request 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.refund_request", bidNS), 1)
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("NS 管理员退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "NS 管理员退款后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidNS), "refunded")
	t09Equal(t, "NS 管理员退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidNS), "refunded")
	t09Equal(t, "NS refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidNS), 760)
	t09Equal(t, "NS 退款原因", t10DerefStr(nsr.Refund.Reason), "TEST_爽约人工退款")
}
