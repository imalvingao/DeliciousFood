package integration

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func t15AssertAppErr(t *testing.T, err error, wantCode, label string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: 期望错误 %s，实际为 nil", label, wantCode)
	}
	var ae *apperr.E
	if !errors.As(err, &ae) || ae == nil {
		t.Fatalf("%s: 期望 *apperr.E(%s)，实际 %T: %v", label, wantCode, err, err)
	}
	if ae.Code != wantCode {
		t.Fatalf("%s: 错误码=%s，期望 %s (message=%s)", label, ae.Code, wantCode, ae.Message)
	}
}

// TestT15RefundAdjustmentFlow 覆盖 AC-11/AC-06 退款联动与调整审批流：
//   - 全额退款导致当日不再有效 → 在退款成功同一事务内生成 pending 的 refund_adjust(-660)；
//   - 同日仍有其他有效订单 → 不生成调整；未结算/无账单 → no-op；
//   - 调整单幂等（同退款单不重复生成）；审批通过应用到账单并写审计；驳回不改账单且不可再审批；
//   - 退款后的订单不再计入有效营业日。
func TestT15RefundAdjustmentFlow(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	admin := f.tokens["admin"]
	const (
		day1 = "2026-02-01"
		day3 = "2026-02-03"
		day5 = "2026-02-05"
	)

	// 02-01：单笔已支付订单 → 全额退款后当日失效。
	s1 := e.newSessionOnDay(t, day1, 3800, 5, 5)
	book1 := e.createAndPay(t, s1, 1, "TEST_T15_RF_D1_B1")
	// 02-03：两笔已支付订单 → 仅退一笔仍有效，退完第二笔才失效。
	s3 := e.newSessionOnDay(t, day3, 3800, 5, 5)
	book31 := e.createAndPay(t, s3, 1, "TEST_T15_RF_D3_B1")
	book32 := e.createAndPay(t, s3, 1, "TEST_T15_RF_D3_B2")
	// 02-05：先退款、后结算 → 退款后不再计入有效营业日。
	s5 := e.newSessionOnDay(t, day5, 3800, 5, 5)
	book5 := e.createAndPay(t, s5, 1, "TEST_T15_RF_D5_B1")

	// 结算 02-01 与 02-03。
	e.setClock(t, time.Date(2026, 2, 1, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-01 应创建 1 条账单: %+v", res)
	}
	bill1, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day1)
	e.setClock(t, time.Date(2026, 2, 3, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-03 应创建 1 条账单: %+v", res)
	}
	bill3, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day3)

	// ---- 02-01 管理员全额退款 → 触发 refund_adjust(-660) pending ----
	refundFull := func(t *testing.T, bookingID, key, reason string) t10RefundResp {
		t.Helper()
		body := `{"reason":"` + reason + `"}`
		w := f.do(t, "POST", "/v1/admin/bookings/"+bookingID+"/refund", admin, body, map[string]string{"Idempotency-Key": key})
		t09ExpectOK(t, w, http.StatusOK, "管理员退款 "+key)
		resp := t09Decode[t10RefundResp](t, w, "管理员退款 "+key)
		res := e.runOutbox(t)
		if res.Succeeded < 1 {
			t.Fatalf("退款 outbox 未成功执行: %+v", res)
		}
		if got := t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", resp.Refund.ID); got != "success" {
			t.Fatalf("退款单 %s 状态=%s，期望 success", resp.Refund.ID, got)
		}
		if got := t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookingID); got != "refunded" {
			t.Fatalf("订单 %s 状态=%s，期望 refunded", bookingID, got)
		}
		return resp
	}

	r1 := refundFull(t, book1.Booking.ID, "TEST_T15_RF_1", "TEST_T15_全额退款D1")
	rows := t15AdjustmentRows(t, gdb, bill1)
	if len(rows) != 1 {
		t.Fatalf("02-01 退款后应生成 1 条调整单，实际 %d", len(rows))
	}
	adj1 := rows[0]
	if adj1.Type != "refund_adjust" || adj1.AmountFen != -660 || adj1.Status != "pending" ||
		adj1.SourceType != "refund" || adj1.SourceID != r1.Refund.ID || adj1.ApprovedBy != nil || adj1.ApprovedAt != nil {
		t.Fatalf("退款调整单不符: %+v", adj1)
	}
	if adj1.Reason == "" {
		t.Errorf("退款调整原因不应为空")
	}
	// 调整单未审批前不影响账单。
	if _, amt, pay, adj, st := t15BillByDay(t, gdb, f.merchantID, day1); amt != 660 || pay != 660 || adj != 0 || st != "pending" {
		t.Fatalf("退款调整未审批前账单不应变化: amount=%d payable=%d adj=%d status=%s", amt, pay, adj, st)
	}
	createdAudit := t15AssertAudit(t, f, "billing_adjustment.created", adj1.ID, "")
	if createdAudit.ActorType != "system" {
		t.Errorf("billing_adjustment.created 审计应为系统事件，实际 %s", createdAudit.ActorType)
	}

	// 幂等：同一退款单重复回调（如重试/重放）不重复生成调整单。
	err := e.billingSvc.HandleRefundSuccess(context.Background(), nil, billing.RefundSuccessEvent{
		MerchantID: f.merchantID,
		BookingID:  book1.Booking.ID,
		SessionID:  s1.ID,
		RefundID:   r1.Refund.ID,
		AmountFen:  r1.Refund.AmountFen,
		Now:        e.clk.Now(),
	})
	if err != nil {
		t.Fatalf("重复退款回调应幂等: %v", err)
	}
	if got := len(t15AdjustmentRows(t, gdb, bill1)); got != 1 {
		t.Fatalf("重复退款回调不应新增调整单，实际 %d", got)
	}

	// ---- 调整审批通过：应用 -660 到账单 ----
	approved, err := e.billingSvc.ApproveAdjustment(context.Background(), e.adminActor(), adj1.ID)
	if err != nil {
		t.Fatalf("审批通过调整单失败: %v", err)
	}
	if approved.Status != "approved" || t10DerefStr(approved.ApprovedBy) != f.adminID || approved.ApprovedAt == nil {
		t.Fatalf("审批后调整单不符: %+v", approved)
	}
	if _, amt, pay, adj, st := t15BillByDay(t, gdb, f.merchantID, day1); amt != 660 || pay != 0 || adj != -660 || st != "pending" {
		t.Fatalf("审批通过后账单应应付清零: amount=%d payable=%d adj=%d status=%s", amt, pay, adj, st)
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM billing_adjustment WHERE id = ? AND approved_by = ? AND approved_at IS NOT NULL", adj1.ID, f.adminID); got != "approved" {
		t.Fatalf("DB 调整单审批字段不符，status=%q", got)
	}
	if got := f.countAudit(t, "billing_adjustment.approved", f.adminID); got != 1 {
		t.Fatalf("billing_adjustment.approved 审计应为 1，实际 %d", got)
	}
	// 重复审批幂等。
	if _, err := e.billingSvc.ApproveAdjustment(context.Background(), e.adminActor(), adj1.ID); err != nil {
		t.Fatalf("重复审批应幂等: %v", err)
	}
	if got := f.countAudit(t, "billing_adjustment.approved", f.adminID); got != 1 {
		t.Fatalf("重复审批不应重复写审计，实际 %d", got)
	}
	// 已通过后驳回 → INVALID_STATE_TRANSITION。
	_, err = e.billingSvc.RejectAdjustment(context.Background(), e.adminActor(), adj1.ID)
	t15AssertAppErr(t, err, apperr.CodeInvalidStateTransition, "已通过调整单驳回")
	// 不存在的调整单 → NOT_FOUND。
	_, err = e.billingSvc.ApproveAdjustment(context.Background(), e.adminActor(), "01ARZ3NDEKTSV4RRFFQ69G5FAV")
	t15AssertAppErr(t, err, apperr.CodeNotFound, "审批不存在调整单")

	// ---- 02-03 退款一笔：仍有有效订单 → 不生成调整 ----
	_ = refundFull(t, book31.Booking.ID, "TEST_T15_RF_2", "TEST_T15_部分日退款1")
	if got := len(t15AdjustmentRows(t, gdb, bill3)); got != 0 {
		t.Fatalf("同日仍有有效订单时不应生成调整单，实际 %d", got)
	}
	if _, _, pay, adj, _ := t15BillByDay(t, gdb, f.merchantID, day3); pay != 660 || adj != 0 {
		t.Fatalf("同日仍有效时账单不应变化: payable=%d adj=%d", pay, adj)
	}
	if got := f.countAudit(t, "billing_adjustment.created", ""); got != 1 {
		t.Fatalf("此时全局仅应有 1 条 billing_adjustment.created 审计，实际 %d", got)
	}

	// ---- 02-03 退完第二笔：当日失效 → 生成调整单，走驳回流程 ----
	r3 := refundFull(t, book32.Booking.ID, "TEST_T15_RF_3", "TEST_T15_部分日退款2")
	rows3 := t15AdjustmentRows(t, gdb, bill3)
	if len(rows3) != 1 {
		t.Fatalf("02-03 全部退款后应生成 1 条调整单，实际 %d", len(rows3))
	}
	adj3 := rows3[0]
	if adj3.Type != "refund_adjust" || adj3.AmountFen != -660 || adj3.Status != "pending" || adj3.SourceID != r3.Refund.ID {
		t.Fatalf("02-03 退款调整单不符: %+v", adj3)
	}
	rejected, err := e.billingSvc.RejectAdjustment(context.Background(), e.adminActor(), adj3.ID)
	if err != nil {
		t.Fatalf("驳回调整单失败: %v", err)
	}
	if rejected.Status != "rejected" || t10DerefStr(rejected.ApprovedBy) != f.adminID || rejected.ApprovedAt == nil {
		t.Fatalf("驳回后调整单不符: %+v", rejected)
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM billing_adjustment WHERE id = ?", adj3.ID); got != "rejected" {
		t.Fatalf("DB 调整单状态应为 rejected，实际 %s", got)
	}
	if _, amt, pay, adj, st := t15BillByDay(t, gdb, f.merchantID, day3); amt != 660 || pay != 660 || adj != 0 || st != "pending" {
		t.Fatalf("驳回调整后账单不应变化: amount=%d payable=%d adj=%d status=%s", amt, pay, adj, st)
	}
	if got := f.countAudit(t, "billing_adjustment.rejected", f.adminID); got != 1 {
		t.Fatalf("billing_adjustment.rejected 审计应为 1，实际 %d", got)
	}
	// 重复驳回幂等。
	if _, err := e.billingSvc.RejectAdjustment(context.Background(), e.adminActor(), adj3.ID); err != nil {
		t.Fatalf("重复驳回应幂等: %v", err)
	}
	if got := f.countAudit(t, "billing_adjustment.rejected", f.adminID); got != 1 {
		t.Fatalf("重复驳回不应重复写审计，实际 %d", got)
	}
	// 驳回后审批 → INVALID_STATE_TRANSITION。
	_, err = e.billingSvc.ApproveAdjustment(context.Background(), e.adminActor(), adj3.ID)
	t15AssertAppErr(t, err, apperr.CodeInvalidStateTransition, "已驳回调整单审批")

	// ---- 02-05：退款后不计入有效营业日，结算不生成账单、无调整单 ----
	_ = refundFull(t, book5.Booking.ID, "TEST_T15_RF_4", "TEST_T15_结算前退款D5")
	e.setClock(t, time.Date(2026, 2, 5, 16, 10, 0, 0, time.UTC))
	res := e.settle(t)
	if res.BillsCreated != 0 {
		t.Fatalf("02-05 订单已退款不应计费: %+v", res)
	}
	if got := t15BillCount(t, gdb, f.merchantID, day5); got != 0 {
		t.Fatalf("02-05 不应有账单，实际 %d", got)
	}
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM billing_adjustment"); got != 2 {
		t.Fatalf("全局调整单应仅 2 条（02-01 与 02-03 各 1），实际 %d", got)
	}
}
