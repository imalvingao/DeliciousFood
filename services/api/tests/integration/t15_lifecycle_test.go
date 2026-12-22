package integration

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestT15BillLifecycleAndAdjustments 覆盖账单状态流转与调整：
//   - pending → confirmed → paid（幂等重放/非法流转 409）；
//   - 豁免：pending → waived，应付清零并生成 approved 的 waive 调整单；
//   - 人工调整：可正可负，立即生效并生成 approved 的 manual 调整单；防负应付与非法参数；
//   - 管理员权限校验与审计。
func TestT15BillLifecycleAndAdjustments(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	admin := f.tokens["admin"]
	const (
		day1 = "2026-02-01"
		day2 = "2026-02-02"
		day3 = "2026-02-03"
	)

	s1 := e.newSessionOnDay(t, day1, 3800, 5, 5)
	e.createAndPay(t, s1, 1, "TEST_T15_LIFE_D1")
	s2 := e.newSessionOnDay(t, day2, 3800, 5, 5)
	e.createAndPay(t, s2, 1, "TEST_T15_LIFE_D2")
	s3 := e.newSessionOnDay(t, day3, 3800, 5, 5)
	e.createAndPay(t, s3, 1, "TEST_T15_LIFE_D3")

	e.setClock(t, time.Date(2026, 2, 1, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-01 应创建 1 条账单: %+v", res)
	}
	e.setClock(t, time.Date(2026, 2, 2, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-02 应创建 1 条账单: %+v", res)
	}
	e.setClock(t, time.Date(2026, 2, 3, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-03 应创建 1 条账单: %+v", res)
	}
	bill1, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day1)
	bill2, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day2)
	bill3, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day3)

	// ---- 权限：平台账单写接口仅平台管理员可调用 ----
	w := f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录确认账单")
	for _, tok := range []string{f.tokens["owner"], f.tokens["operator"], f.tokens["agent"], f.tokens["customer"]} {
		w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", tok, "", nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员确认账单")
		w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/mark-paid", tok, `{}`, nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员标记已支付")
		w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/waive", tok, `{"reason":"TEST_越权"}`, nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员豁免账单")
		w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", tok, `{"adjustment_fen":-1,"reason":"TEST_越权"}`, nil)
		t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员调整账单")
		if got := t09QueryStr(t, gdb, "SELECT status AS v FROM service_day_bill WHERE id = ?", bill1); got != "pending" {
			t.Fatalf("越权调用后账单状态不应变化，实际 %s", got)
		}
	}

	// ---- pending → confirmed（幂等） ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认账单")
	b := t09Decode[t15Bill](t, w, "确认账单")
	if b.ID != bill1 || b.Status != "confirmed" || b.ConfirmedAt == nil {
		t.Fatalf("确认账单响应不符: %+v", b)
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM service_day_bill WHERE id = ?", bill1); got != "confirmed" {
		t.Fatalf("DB 账单状态应为 confirmed，实际 %s", got)
	}
	if t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM service_day_bill WHERE id = ?", bill1) == nil {
		t.Fatalf("confirmed_at 应写入")
	}
	auditConfirm := t15AssertAudit(t, f, "bill.confirmed", bill1, f.adminID)
	if auditConfirm.ActorType != "user" {
		t.Errorf("bill.confirmed 审计 actor_type=%s，期望 user", auditConfirm.ActorType)
	}
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复确认账单（幂等）")
	if got := f.countAudit(t, "bill.confirmed", f.adminID); got != 1 {
		t.Fatalf("幂等确认不应重复写审计，实际 %d", got)
	}

	// ---- confirmed → paid（幂等） ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/mark-paid", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "标记账单已支付")
	b = t09Decode[t15Bill](t, w, "标记账单已支付")
	if b.Status != "paid" || b.PaidAt == nil {
		t.Fatalf("标记支付响应不符: %+v", b)
	}
	paidAt1 := t10QueryNullTime(t, gdb, "SELECT paid_at AS v FROM service_day_bill WHERE id = ?", bill1)
	if paidAt1 == nil {
		t.Fatalf("paid_at 应写入")
	}
	if got := f.countAudit(t, "bill.paid", f.adminID); got != 1 {
		t.Fatalf("bill.paid 审计应为 1，实际 %d", got)
	}
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/mark-paid", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重复标记已支付（幂等）")
	paidAt2 := t10QueryNullTime(t, gdb, "SELECT paid_at AS v FROM service_day_bill WHERE id = ?", bill1)
	if paidAt2 == nil || !paidAt2.Equal(*paidAt1) {
		t.Errorf("幂等标记支付不应改写 paid_at: before=%v after=%v", paidAt1, paidAt2)
	}
	if got := f.countAudit(t, "bill.paid", f.adminID); got != 1 {
		t.Fatalf("幂等标记支付不应重复写审计，实际 %d", got)
	}

	// ---- 非法流转 ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已支付账单再次确认")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/waive", admin, `{"reason":"TEST_已支付不可豁免"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已支付账单豁免")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill3+"/mark-paid", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "pending 账单直接标记支付")
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM service_day_bill WHERE id = ?", bill3); got != "pending" {
		t.Fatalf("非法流转后 bill3 应保持 pending，实际 %s", got)
	}
	const nonexistentBill = "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	w = f.do(t, "POST", "/v1/admin/bills/"+nonexistentBill+"/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "确认不存在账单")
	w = f.do(t, "POST", "/v1/admin/bills/"+nonexistentBill+"/adjust", admin, `{"adjustment_fen":-1,"reason":"TEST_不存在"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "调整不存在账单")

	// ---- 人工调整（已支付账单）：-100 再 +50 ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, `{"adjustment_fen":0,"reason":"TEST_T15_零调整"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "调整金额为 0")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, `{"adjustment_fen":-100,"reason":"   "}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "调整原因为空")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, fmt.Sprintf(`{"adjustment_fen":-100,"reason":%q}`, strings.Repeat("理", 501)), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "调整原因超长")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, `{"adjustment_fen":-700,"reason":"TEST_T15_超限负调整"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "调整后应付为负")
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM billing_adjustment WHERE bill_id = ?", bill1); got != 0 {
		t.Fatalf("非法调整不应生成调整单，实际 %d", got)
	}

	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, `{"adjustment_fen":-100,"reason":"TEST_T15_人工减免"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "人工减调账单")
	b = t09Decode[t15Bill](t, w, "人工减调账单")
	if t15DerefInt(b.AdjustmentFen) != -100 || t15DerefInt(b.PayableFen) != 560 || b.AmountFen != 660 || b.Status != "paid" {
		t.Fatalf("减调后账单不符: %+v", b)
	}
	if _, amt, pay, adj, st := t15BillByDay(t, gdb, f.merchantID, day1); amt != 660 || pay != 560 || adj != -100 || st != "paid" {
		t.Fatalf("减调后 DB 账单不符: amount=%d payable=%d adj=%d status=%s", amt, pay, adj, st)
	}
	rows := t15AdjustmentRows(t, gdb, bill1)
	if len(rows) != 1 {
		t.Fatalf("应生成 1 条人工调整单，实际 %d", len(rows))
	}
	a := rows[0]
	if a.Type != "manual" || a.AmountFen != -100 || a.Status != "approved" || a.SourceType != "manual" || a.SourceID != a.ID || a.Reason != "TEST_T15_人工减免" || t10DerefStr(a.ApprovedBy) != f.adminID || a.ApprovedAt == nil {
		t.Fatalf("人工调整单不符: %+v", a)
	}
	t15AssertAudit(t, f, "bill.adjusted", bill1, f.adminID)

	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/adjust", admin, `{"adjustment_fen":50,"reason":"TEST_T15_人工加调"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "人工加调账单")
	b = t09Decode[t15Bill](t, w, "人工加调账单")
	if t15DerefInt(b.AdjustmentFen) != -50 || t15DerefInt(b.PayableFen) != 610 {
		t.Fatalf("加调后账单不符: %+v", b)
	}
	if rows := t15AdjustmentRows(t, gdb, bill1); len(rows) != 2 {
		t.Fatalf("应累计 2 条人工调整单，实际 %d", len(rows))
	}

	// ---- 豁免（pending → waived）与防重复/非法操作 ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/waive", admin, `{"reason":""}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "豁免原因为空")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/waive", admin, fmt.Sprintf(`{"reason":%q}`, strings.Repeat("理", 501)), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "豁免原因超长")
	w = f.do(t, "POST", "/v1/admin/bills/"+nonexistentBill+"/waive", admin, `{"reason":"TEST_不存在"}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "豁免不存在账单")

	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/waive", admin, `{"reason":"TEST_T15_试点豁免"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "豁免账单")
	b = t09Decode[t15Bill](t, w, "豁免账单")
	if b.Status != "waived" || t15DerefInt(b.PayableFen) != 0 || t15DerefInt(b.AdjustmentFen) != -660 || t15DerefStr(b.WaiveReason) != "TEST_T15_试点豁免" || b.WaivedAt == nil {
		t.Fatalf("豁免后账单不符: %+v", b)
	}
	if got := t09QueryStr(t, gdb, "SELECT status AS v FROM service_day_bill WHERE id = ?", bill2); got != "waived" {
		t.Fatalf("DB 账单状态应为 waived，实际 %s", got)
	}
	waiveRows := t15AdjustmentRows(t, gdb, bill2)
	if len(waiveRows) != 1 {
		t.Fatalf("豁免应生成 1 条调整单，实际 %d", len(waiveRows))
	}
	wa := waiveRows[0]
	if wa.Type != "waive" || wa.AmountFen != -660 || wa.Status != "approved" || wa.SourceType != "bill" || wa.SourceID != bill2 || t10DerefStr(wa.ApprovedBy) != f.adminID || wa.ApprovedAt == nil {
		t.Fatalf("豁免调整单不符: %+v", wa)
	}
	if got := f.countAudit(t, "bill.waived", f.adminID); got != 1 {
		t.Fatalf("bill.waived 审计应为 1，实际 %d", got)
	}
	// 幂等重放
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/waive", admin, `{"reason":"TEST_T15_试点豁免"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重复豁免账单（幂等）")
	if got := len(t15AdjustmentRows(t, gdb, bill2)); got != 1 {
		t.Fatalf("幂等豁免不应重复生成调整单，实际 %d", got)
	}
	if got := f.countAudit(t, "bill.waived", f.adminID); got != 1 {
		t.Fatalf("幂等豁免不应重复写审计，实际 %d", got)
	}
	// 豁免后不可再确认/支付/调整
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "豁免账单确认")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/mark-paid", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "豁免账单标记支付")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/adjust", admin, `{"adjustment_fen":10,"reason":"TEST_豁免后调整"}`, nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "豁免账单调整")
}
