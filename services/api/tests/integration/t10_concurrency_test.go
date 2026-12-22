package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
)

type t10ConcOutcome struct {
	status int
	code   string
	body   string
}

func t10RunConcurrent(n int, fn func(i int) *httptest.ResponseRecorder) []t10ConcOutcome {
	out := make([]t10ConcOutcome, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(idx int) {
			defer wg.Done()
			<-start
			w := fn(idx)
			var eb t09ErrorBody
			_ = json.Unmarshal(w.Body.Bytes(), &eb)
			out[idx] = t10ConcOutcome{status: w.Code, code: eb.Error.Code, body: w.Body.String()}
		}(i)
	}
	close(start)
	wg.Wait()
	return out
}

// TestT10ConcurrencyInventorySlot 覆盖 AC-03：并发抢最后库存/最后时段时仅允许成功数量与容量一致，其余返回
// STOCK_INSUFFICIENT / SLOT_FULL，不超卖、不超订、不产生负库存。
func TestT10ConcurrencyInventorySlot(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]

	// (a) 最后 1 份库存，6 个并发请求
	pubStock := e.newSession(t, 3800, 1, 10)
	stockItem := pubStock.Items[0].ID
	stockSlot := pubStock.Slots[0].ID
	stockBody := t10BookingBody(pubStock.ID, stockSlot, stockItem, 1, 2)
	resStock := t10RunConcurrent(6, func(i int) *httptest.ResponseRecorder {
		return t10Do(f.router, "POST", "/v1/bookings", cust, stockBody, map[string]string{
			"Idempotency-Key": fmt.Sprintf("TEST_T10_CONC_STOCK_%d", i),
		})
	})
	okStock, failStock := 0, 0
	for i, r := range resStock {
		switch r.status {
		case http.StatusCreated:
			okStock++
		case http.StatusConflict:
			if r.code != "STOCK_INSUFFICIENT" {
				t.Errorf("库存并发[%d] code=%q want STOCK_INSUFFICIENT body=%s", i, r.code, r.body)
			}
			failStock++
		default:
			t.Errorf("库存并发[%d] 意外状态 %d body=%s", i, r.status, r.body)
		}
	}
	t09Equal(t, "最后库存并发成功数", okStock, 1)
	t09Equal(t, "最后库存并发失败数", failStock, 5)
	t09Equal(t, "库存并发后 sold_qty", t10ItemSoldQty(t, gdb, stockItem), 1)
	t09Equal(t, "库存并发后 slot reserved_qty", t10SlotReservedQty(t, gdb, stockSlot), 1)
	t09Equal(t, "库存并发后订单数", t10BookingCount(t, gdb), 1)

	// (b) 最后 1 个时段名额，6 个并发请求（库存充足）
	pubSlot := e.newSession(t, 3800, 10, 1)
	slotItem := pubSlot.Items[0].ID
	slotID := pubSlot.Slots[0].ID
	slotBody := t10BookingBody(pubSlot.ID, slotID, slotItem, 1, 2)
	resSlot := t10RunConcurrent(6, func(i int) *httptest.ResponseRecorder {
		return t10Do(f.router, "POST", "/v1/bookings", cust, slotBody, map[string]string{
			"Idempotency-Key": fmt.Sprintf("TEST_T10_CONC_SLOT_%d", i),
		})
	})
	okSlot, failSlot := 0, 0
	for i, r := range resSlot {
		switch r.status {
		case http.StatusCreated:
			okSlot++
		case http.StatusConflict:
			if r.code != "SLOT_FULL" {
				t.Errorf("时段并发[%d] code=%q want SLOT_FULL body=%s", i, r.code, r.body)
			}
			failSlot++
		default:
			t.Errorf("时段并发[%d] 意外状态 %d body=%s", i, r.status, r.body)
		}
	}
	t09Equal(t, "最后时段并发成功数", okSlot, 1)
	t09Equal(t, "最后时段并发失败数", failSlot, 5)
	t09Equal(t, "时段并发后 reserved_qty", t10SlotReservedQty(t, gdb, slotID), 1)
	// 失败事务已回滚库存预占，仅成功订单占 1 份
	t09Equal(t, "时段并发后 item sold_qty", t10ItemSoldQty(t, gdb, slotItem), 1)
	t09Equal(t, "时段并发后订单总数", t10BookingCount(t, gdb), 2)
}

// TestT10ConcurrencyCallbackRedemptionRace 覆盖：
//   - 重复支付回调并发幂等（仅一次落账/审计）；
//   - 并发核销仅一次成功，其余 ALREADY_REDEEMED；
//   - 超时任务与迟到回调先到先得：超时释放后迟到回调自动原路退款；
//   - 重复超时扫描不重复处理已支付订单；
//   - 支付截止时刻并发超时扫描与回调，最终状态一致、不超卖、不重复释放。
func TestT10ConcurrencyCallbackRedemptionRace(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]

	// ---- (a) 重复支付回调并发幂等 ----
	pubA := e.newSession(t, 3800, 5, 5)
	bodyA := t10BookingBody(pubA.ID, pubA.Slots[0].ID, pubA.Items[0].ID, 1, 2)
	w := e.postBooking(t, "TEST_T10_CONC_CB_A", bodyA)
	t09ExpectOK(t, w, http.StatusCreated, "并发回调订单创建")
	bookA := t09Decode[t10CreateResp](t, w, "并发回调订单创建")
	pidA := bookA.Payment.PaymentID
	extA := "MOCK-PAY-" + pidA
	rawA := e.mockCallbackPayload(pidA, extA, 760, "success")
	sigA := payment.SignMockPayload(t10MockSecret, rawA)

	resCB := t10RunConcurrent(8, func(i int) *httptest.ResponseRecorder {
		return t10Do(f.router, "POST", "/v1/payments/callback/mock", "", string(rawA), map[string]string{
			payment.MockSignatureHeader: sigA,
		})
	})
	for i, r := range resCB {
		if r.status != http.StatusOK {
			t.Errorf("并发回调[%d] status=%d body=%s", i, r.status, r.body)
		}
	}
	t09Equal(t, "并发回调后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidA), "paid")
	t09Equal(t, "并发回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookA.Booking.ID), "paid")
	t09Equal(t, "并发回调后 payment.succeeded 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", pidA), 1)
	t09Equal(t, "并发回调后对账工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case"), 0)
	t09Equal(t, "并发回调后退款单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund"), 0)
	// outbox 中 mock 回调任务在人工回调后执行仍幂等
	res := e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("并发回调后 outbox 未消费成功: %+v", res)
	}
	t09Equal(t, "outbox 消费后 payment.succeeded 仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", pidA), 1)

	// ---- (b) 并发核销仅一次成功 ----
	pubB := e.newSession(t, 3800, 5, 5)
	bookB := e.createAndPay(t, pubB, 1, "TEST_T10_CONC_RED_B")
	bidB := bookB.Booking.ID
	w = f.do(t, "POST", "/v1/merchant/orders/"+bidB+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "核销前确认")
	w = f.do(t, "POST", "/v1/bookings/"+bidB+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "核销前生成凭证")
	tokB := t09Decode[t10RedeemTokenResp](t, w, "核销前生成凭证")
	redeemBody := `{"redeem_token":` + jsonString(tokB.RedeemToken) + `}`

	resRed := t10RunConcurrent(8, func(i int) *httptest.ResponseRecorder {
		return t10Do(f.router, "POST", "/v1/merchant/redemptions", staff, redeemBody, nil)
	})
	okRed, failRed := 0, 0
	for i, r := range resRed {
		switch r.status {
		case http.StatusOK:
			okRed++
		case http.StatusConflict:
			if r.code != "ALREADY_REDEEMED" {
				t.Errorf("并发核销[%d] code=%q want ALREADY_REDEEMED body=%s", i, r.code, r.body)
			}
			failRed++
		default:
			t.Errorf("并发核销[%d] 意外状态 %d body=%s", i, r.status, r.body)
		}
	}
	t09Equal(t, "并发核销成功数", okRed, 1)
	t09Equal(t, "并发核销失败数", failRed, 7)
	t09Equal(t, "并发核销后核销记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bidB), 1)
	t09Equal(t, "并发核销后订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidB), "redeemed")
	t09Equal(t, "并发核销后 booking.redeem 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.redeem", bidB), 1)

	// ---- (c) 超时释放后迟到回调：落对账工单并自动原路全额退款 ----
	e.clk.Set(t09Fixed)
	pubC := e.newSession(t, 3800, 3, 3)
	bodyC := t10BookingBody(pubC.ID, pubC.Slots[0].ID, pubC.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_LATE_CB", bodyC)
	t09ExpectOK(t, w, http.StatusCreated, "迟到回调订单创建")
	bookC := t09Decode[t10CreateResp](t, w, "迟到回调订单创建")
	bidC := bookC.Booking.ID
	pidC := bookC.Payment.PaymentID
	extC := "MOCK-PAY-" + pidC

	e.clk.Advance(t10PaymentTimeout)
	expired, noShow := e.runScheduled(t)
	if expired < 1 {
		t.Fatalf("超时扫描 expired=%d want>=1", expired)
	}
	t09Equal(t, "超时扫描 noShow", noShow, int64(0))
	t09Equal(t, "超时后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidC), "expired")
	t09Equal(t, "超时后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidC), "expired")
	t09Equal(t, "超时后 pending_key 释放", t09QueryNullStr(t, gdb, "SELECT pending_key AS v FROM payment WHERE id = ?", pidC) == nil, true)
	t09Equal(t, "超时释放库存", t10ItemSoldQty(t, gdb, pubC.Items[0].ID), 0)
	t09Equal(t, "超时释放时段", t10SlotReservedQty(t, gdb, pubC.Slots[0].ID), 0)
	t09Equal(t, "booking.expire 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.expire", bidC), 1)

	// 已过截止时间的支付成功回调：不恢复订单，记录 late_callback 并发起自动退款
	w = e.postSignedMockPaymentCallback(t, pidC, extC, 760, "success")
	t09ExpectOK(t, w, http.StatusOK, "迟到支付回调")
	t09Equal(t, "迟到回调后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidC), "paid")
	t09Equal(t, "迟到回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidC), "refund_pending")
	t09Equal(t, "迟到回调 late_callback 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "late_callback", extC), 1)
	t09Equal(t, "迟到回调 late_callback 工单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "late_callback", extC), "open")
	t09Equal(t, "迟到回调自动退款单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE booking_id = ?", bidC), "pending")
	t09Equal(t, "迟到回调自动退款金额", t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM refund WHERE booking_id = ?", bidC), 760)
	t09Equal(t, "迟到回调退款请求人=system", t09QueryStr(t, gdb, "SELECT requested_by AS v FROM refund WHERE booking_id = ?", bidC), "system")
	t09Equal(t, "迟到回调退款审批人=system", t09QueryStr(t, gdb, "SELECT approved_by AS v FROM refund WHERE booking_id = ?", bidC), "system")
	t09Equal(t, "迟到回调 refund.execute 任务数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id IN (SELECT id FROM refund WHERE booking_id = ?)", payment.TaskRefundExecute, bidC), 1)
	t09Equal(t, "迟到回调后库存仍未占用", t10ItemSoldQty(t, gdb, pubC.Items[0].ID), 0)
	t09Equal(t, "迟到回调后时段仍未占用", t10SlotReservedQty(t, gdb, pubC.Slots[0].ID), 0)

	// 再次重复回调：payment 已 paid，幂等忽略，不重复建工单/退款
	w = e.postSignedMockPaymentCallback(t, pidC, extC, 760, "success")
	t09ExpectOK(t, w, http.StatusOK, "迟到回调重复")
	t09Equal(t, "重复迟到回调 late_callback 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "late_callback", extC), 1)
	t09Equal(t, "重复迟到回调退款单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidC), 1)

	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("迟到回调退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "自动退款后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE booking_id = ?", bidC), "success")
	t09Equal(t, "自动退款后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidC), "refunded")
	t09Equal(t, "自动退款后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidC), "refunded")
	t09Equal(t, "自动退款后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidC), 760)
	t09Equal(t, "自动退款后库存保持释放", t10ItemSoldQty(t, gdb, pubC.Items[0].ID), 0)
	t09Equal(t, "自动退款后时段保持释放", t10SlotReservedQty(t, gdb, pubC.Slots[0].ID), 0)

	// ---- (d) 截止前回调 → paid；之后超时扫描不重复处理 ----
	e.clk.Set(t09Fixed)
	pubD := e.newSession(t, 3800, 3, 3)
	bodyD := t10BookingBody(pubD.ID, pubD.Slots[0].ID, pubD.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_BEFORE_EXPIRY", bodyD)
	t09ExpectOK(t, w, http.StatusCreated, "截止前回调订单创建")
	bookD := t09Decode[t10CreateResp](t, w, "截止前回调订单创建")
	pidD := bookD.Payment.PaymentID
	extD := "MOCK-PAY-" + pidD
	e.clk.Advance(t10PaymentTimeout - time.Minute)
	w = e.postSignedMockPaymentCallback(t, pidD, extD, 760, "success")
	t09ExpectOK(t, w, http.StatusOK, "截止前支付回调")
	t09Equal(t, "截止前回调后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookD.Booking.ID), "paid")
	t09Equal(t, "截止前回调后无对账工单", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE external_ref = ?", extD), 0)
	e.clk.Advance(10 * time.Minute)
	expired, _ = e.runScheduled(t)
	t09Equal(t, "已支付订单不再被超时释放", expired, 0)
	t09Equal(t, "超时扫描后 booking 仍为 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bookD.Booking.ID), "paid")
	t09Equal(t, "已支付订单库存保持占用", t10ItemSoldQty(t, gdb, pubD.Items[0].ID), 1)
	t09Equal(t, "已支付订单时段保持占用", t10SlotReservedQty(t, gdb, pubD.Slots[0].ID), 1)
	// 清掉该订单待消费的 mock 回调 outbox（幂等）
	_ = e.runOutbox(t)
	t09Equal(t, "paid 订单票据仍为 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidD), "paid")
	t09Equal(t, "paid 订单 payment.succeeded 审计仅 1 次", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", pidD), 1)

	// ---- (e) 截止时刻并发：超时扫描与回调同时到达 ----
	e.clk.Set(t09Fixed)
	pubE := e.newSession(t, 3800, 3, 3)
	bodyE := t10BookingBody(pubE.ID, pubE.Slots[0].ID, pubE.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_RACE_EXPIRY_CB", bodyE)
	t09ExpectOK(t, w, http.StatusCreated, "竞态订单创建")
	bookE := t09Decode[t10CreateResp](t, w, "竞态订单创建")
	bidE := bookE.Booking.ID
	pidE := bookE.Payment.PaymentID
	extE := "MOCK-PAY-" + pidE
	e.clk.Set(t09Fixed.Add(t10PaymentTimeout))
	rawE := e.mockCallbackPayload(pidE, extE, 760, "success")
	sigE := payment.SignMockPayload(t10MockSecret, rawE)

	start := make(chan struct{})
	var wg sync.WaitGroup
	var cbStatus int
	var cbBody string
	var schedErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, _, schedErr = e.runner.RunScheduled(context.Background())
	}()
	go func() {
		defer wg.Done()
		<-start
		w := t10Do(f.router, "POST", "/v1/payments/callback/mock", "", string(rawE), map[string]string{
			payment.MockSignatureHeader: sigE,
		})
		cbStatus = w.Code
		cbBody = w.Body.String()
	}()
	close(start)
	wg.Wait()
	if schedErr != nil {
		t.Fatalf("并发定时扫描失败: %v", schedErr)
	}
	if cbStatus != http.StatusOK {
		t.Fatalf("并发回调 status=%d body=%s", cbStatus, cbBody)
	}
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("竞态后 outbox 退款未消费: %+v", res)
	}
	t09Equal(t, "竞态后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bidE), "refunded")
	t09Equal(t, "竞态后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pidE), "refunded")
	t09Equal(t, "竞态后 late_callback 工单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM reconcile_case WHERE type = ? AND external_ref = ?", "late_callback", extE), 1)
	t09Equal(t, "竞态后 refund 单数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bidE), 1)
	t09Equal(t, "竞态后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE booking_id = ?", bidE), "success")
	t09Equal(t, "竞态后 refund 金额", t09QueryInt(t, gdb, "SELECT amount_fen AS v FROM refund WHERE booking_id = ?", bidE), 760)
	t09Equal(t, "竞态后库存释放且不超卖", t10ItemSoldQty(t, gdb, pubE.Items[0].ID), 0)
	t09Equal(t, "竞态后时段释放且不超订", t10SlotReservedQty(t, gdb, pubE.Slots[0].ID), 0)
	t09Equal(t, "竞态后 booking.expire 审计仅 1 次", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.expire", bidE), 1)
	t09Equal(t, "竞态后 payment.late_callback 审计仅 1 次", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.late_callback", pidE), 1)
	t09Equal(t, "竞态后 booking.refunded 金额", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bidE), 760)
	t09Equal(t, "竞态后 outbox 退款任务仅 1 条", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = ? AND aggregate_id IN (SELECT id FROM refund WHERE booking_id = ?)", payment.TaskRefundExecute, bidE), 1)
}
