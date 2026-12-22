package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

// TestT10WorkerRetryDeadLetterAndStale 覆盖：
//   - outbox 失败按指数退避（2s/4s/8s/16s）重试，未到 next_run_at 不会被认领；
//   - 达到 max_attempts=5 进入 dead，并联动退款 failed、refund_failed 对账工单、订单状态恢复、refund.failed 审计；
//   - 失败后恢复渠道可重试成功；outbox API 状态映射 succeeded→done；
//   - running 超时租约任务可被 RequeueStaleRunning 回收并重新执行；
//   - 两个 Worker 并发认领（FOR UPDATE SKIP LOCKED）不重复执行任务。
func TestT10WorkerRetryDeadLetterAndStale(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	admin := f.tokens["admin"]
	ctx := context.Background()

	pub := e.newSession(t, 3800, 10, 10)

	// ---- (a) 退款渠道不可用 → 指数退避 5 次后 dead + 对账 + 订单恢复 ----
	book1 := e.createAndPay(t, pub, 1, "TEST_T10_DEAD_BOOK")
	bid1 := book1.Booking.ID
	pid1 := book1.Payment.PaymentID
	w := f.do(t, "POST", "/v1/admin/bookings/"+bid1+"/refund", admin, `{"amount_fen":100,"reason":"TEST_死信退款"}`, map[string]string{"Idempotency-Key": "TEST_T10_DEAD_RF"})
	t09ExpectOK(t, w, http.StatusOK, "创建待执行退款")
	rf1 := t09Decode[t10RefundResp](t, w, "创建待执行退款")
	rf1ID := rf1.Refund.ID
	task1ID := t09QueryStr(t, gdb, "SELECT id AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskRefundExecute, rf1ID)
	// 将退款渠道改为未配置的 wechat 骨架，使 ExecuteRefund 返回 CHANNEL_UNAUTHORIZED
	mustExec(t, gdb, "UPDATE refund SET provider = ? WHERE id = ?", payment.ProviderWechat, rf1ID)

	res := e.processOutbox(t, 20)
	t09Equal(t, "首次失败 claimed", res.Claimed, 1)
	t09Equal(t, "首次失败 retried", res.Retried, 1)
	t09Equal(t, "首次失败 dead", res.Dead, 0)
	t09Equal(t, "首次失败 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task1ID), 1)
	t09Equal(t, "首次失败 task 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE id = ?", task1ID), "pending")
	lastErr := t09QueryNullStr(t, gdb, "SELECT last_error AS v FROM outbox_task WHERE id = ?", task1ID)
	if lastErr == nil || !strings.Contains(*lastErr, "CHANNEL_UNAUTHORIZED") {
		t.Errorf("首次失败 last_error 异常: %v", lastErr)
	}
	t10EqualTime(t, "首次失败 next_run_at=+2s", t10QueryNullTime(t, gdb, "SELECT next_run_at AS v FROM outbox_task WHERE id = ?", task1ID), t09Fixed.Add(2*time.Second))
	t09Equal(t, "首次失败 refund 仍 pending", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", rf1ID), "pending")
	t09Equal(t, "首次失败 booking 仍 refund_pending", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "refund_pending")

	// 未到 next_run_at 不认领
	if res = e.processOutbox(t, 20); res.Claimed != 0 {
		t.Errorf("同时间重复认领 claimed=%d want=0", res.Claimed)
	}
	e.clk.Advance(time.Second)
	if res = e.processOutbox(t, 20); res.Claimed != 0 {
		t.Errorf("未到 next_run_at(+1s) 认领 claimed=%d want=0", res.Claimed)
	}
	e.clk.Advance(time.Second) // 到达 +2s
	res = e.processOutbox(t, 20)
	t09Equal(t, "第 2 次失败 claimed", res.Claimed, 1)
	t09Equal(t, "第 2 次失败 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task1ID), 2)
	t10EqualTime(t, "第 2 次失败 next_run_at=+4s", t10QueryNullTime(t, gdb, "SELECT next_run_at AS v FROM outbox_task WHERE id = ?", task1ID), e.clk.Now().Add(4*time.Second))

	e.clk.Advance(4 * time.Second)
	res = e.processOutbox(t, 20)
	t09Equal(t, "第 3 次失败 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task1ID), 3)
	t10EqualTime(t, "第 3 次失败 next_run_at=+8s", t10QueryNullTime(t, gdb, "SELECT next_run_at AS v FROM outbox_task WHERE id = ?", task1ID), e.clk.Now().Add(8*time.Second))

	e.clk.Advance(8 * time.Second)
	res = e.processOutbox(t, 20)
	t09Equal(t, "第 4 次失败 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task1ID), 4)
	t10EqualTime(t, "第 4 次失败 next_run_at=+16s", t10QueryNullTime(t, gdb, "SELECT next_run_at AS v FROM outbox_task WHERE id = ?", task1ID), e.clk.Now().Add(16*time.Second))

	e.clk.Advance(16 * time.Second)
	res = e.processOutbox(t, 20)
	t09Equal(t, "第 5 次失败 dead", res.Dead, 1)
	t09Equal(t, "dead 后 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task1ID), 5)
	t09Equal(t, "dead 后 task 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE id = ?", task1ID), "dead")
	if t09QueryNullStr(t, gdb, "SELECT next_run_at AS v FROM outbox_task WHERE id = ?", task1ID) != nil {
		t.Errorf("dead 任务 next_run_at 应为 NULL")
	}
	if t09QueryNullStr(t, gdb, "SELECT locked_by AS v FROM outbox_task WHERE id = ?", task1ID) != nil {
		t.Errorf("dead 任务 locked_by 应为 NULL")
	}
	t09Equal(t, "dead 后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", rf1ID), "failed")
	if t10QueryNullTime(t, gdb, "SELECT completed_at AS v FROM refund WHERE id = ?", rf1ID) == nil {
		t.Errorf("dead 后 refund.completed_at 为空")
	}
	rfCaseID := t09QueryStr(t, gdb, "SELECT id AS v FROM reconcile_case WHERE type = ? AND provider = ? AND booking_id = ?", "refund_failed", payment.ProviderWechat, bid1)
	t09Equal(t, "refund_failed 对账状态", t09QueryStr(t, gdb, "SELECT status AS v FROM reconcile_case WHERE id = ?", rfCaseID), "open")
	t09Equal(t, "refund_failed 期望金额", t09QueryInt(t, gdb, "SELECT expected_amount_fen AS v FROM reconcile_case WHERE id = ?", rfCaseID), 100)
	t09Equal(t, "refund_failed 实际金额", t09QueryInt(t, gdb, "SELECT actual_amount_fen AS v FROM reconcile_case WHERE id = ?", rfCaseID), 0)
	t09Equal(t, "dead 后 booking 恢复 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid1), "paid")
	t09Equal(t, "dead 后 refund_from_status 清空", t09QueryNullStr(t, gdb, "SELECT refund_from_status AS v FROM booking WHERE id = ?", bid1) == nil, true)
	t09Equal(t, "dead 后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid1), 0)
	t09Equal(t, "dead 后 refund.failed 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "refund.failed", rf1ID), 1)
	t09Equal(t, "dead 后 payment 仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid1), "paid")

	// 管理端 outbox / 对账工单 API
	w = f.do(t, "GET", "/v1/admin/outbox-tasks?status=dead", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "dead outbox 列表")
	deadPage := t09Decode[t09Page[t10OutboxTask]](t, w, "dead outbox 列表")
	t09Equal(t, "dead outbox total", deadPage.Total, 1)
	if len(deadPage.Items) != 1 {
		t.Fatalf("dead outbox items=%d want=1", len(deadPage.Items))
	}
	dt := deadPage.Items[0]
	t09Equal(t, "dead task API 状态", dt.Status, "dead")
	t09Equal(t, "dead task topic", dt.Topic, payment.TaskRefundExecute)
	t09Equal(t, "dead task attempts", dt.Attempts, 5)
	if dt.LastError == nil || *dt.LastError == "" {
		t.Errorf("dead task last_error 为空")
	}
	if dt.PayloadJSON == nil || dt.PayloadJSON["refund_id"] != rf1ID {
		t.Errorf("dead task payload_json 异常: %+v", dt.PayloadJSON)
	}
	w = f.do(t, "GET", "/v1/admin/reconcile-cases?status=open", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "refund_failed 对账列表")
	rcPage := t09Decode[t09Page[t10ReconcileCase]](t, w, "refund_failed 对账列表")
	foundRefundFailed := false
	for _, rc := range rcPage.Items {
		if rc.ID == rfCaseID {
			foundRefundFailed = true
			t09Equal(t, "列表 refund_failed 类型", rc.Type, "refund_failed")
			t09Equal(t, "列表 refund_failed provider", t10DerefStr(rc.Provider), payment.ProviderWechat)
			t09Equal(t, "列表 refund_failed expected", t10DerefInt(rc.ExpectedAmountFen), 100)
			t09Equal(t, "列表 refund_failed actual", t10DerefInt(rc.ActualAmountFen), 0)
		}
	}
	if !foundRefundFailed {
		t.Errorf("对账列表中未找到 refund_failed 工单 %s", rfCaseID)
	}

	// ---- (b) 失败一次后恢复渠道，重试成功；API 状态映射 succeeded→done ----
	book2 := e.createAndPay(t, pub, 1, "TEST_T10_RETRY_OK_BOOK")
	bid2 := book2.Booking.ID
	pid2 := book2.Payment.PaymentID
	w = f.do(t, "POST", "/v1/admin/bookings/"+bid2+"/refund", admin, `{"reason":"TEST_重试后成功"}`, map[string]string{"Idempotency-Key": "TEST_T10_RETRY_OK"})
	t09ExpectOK(t, w, http.StatusOK, "创建重试退款")
	rf2 := t09Decode[t10RefundResp](t, w, "创建重试退款")
	rf2ID := rf2.Refund.ID
	rf2No := t09QueryStr(t, gdb, "SELECT refund_no AS v FROM refund WHERE id = ?", rf2ID)
	task2ID := t09QueryStr(t, gdb, "SELECT id AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskRefundExecute, rf2ID)
	mustExec(t, gdb, "UPDATE refund SET provider = ? WHERE id = ?", payment.ProviderWechat, rf2ID)
	res = e.processOutbox(t, 20)
	t09Equal(t, "恢复前失败 attempts", t09QueryInt(t, gdb, "SELECT attempts AS v FROM outbox_task WHERE id = ?", task2ID), 1)
	mustExec(t, gdb, "UPDATE refund SET provider = ? WHERE id = ?", payment.ProviderMock, rf2ID)
	e.clk.Advance(2 * time.Second)
	res = e.processOutbox(t, 20)
	t09Equal(t, "恢复后 claimed", res.Claimed, 1)
	t09Equal(t, "恢复后 succeeded", res.Succeeded, 1)
	t09Equal(t, "恢复后 task 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE id = ?", task2ID), "succeeded")
	t09Equal(t, "恢复后 refund 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", rf2ID), "success")
	t09Equal(t, "恢复后 refund external_ref", t09QueryStr(t, gdb, "SELECT external_ref AS v FROM refund WHERE id = ?", rf2ID), "MOCK-REF-"+rf2No)
	t09Equal(t, "恢复后 payment 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", pid2), "refunded")
	t09Equal(t, "恢复后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid2), "refunded")
	t09Equal(t, "恢复后 refunded_amount_fen", t09QueryInt(t, gdb, "SELECT refunded_amount_fen AS v FROM booking WHERE id = ?", bid2), 760)
	t09Equal(t, "恢复后 refund.succeeded 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "refund.succeeded", rf2ID), 1)

	w = f.do(t, "GET", "/v1/admin/outbox-tasks", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "outbox 全量列表")
	allTasks := t09Decode[t09Page[t10OutboxTask]](t, w, "outbox 全量列表")
	foundDone := false
	for _, task := range allTasks.Items {
		if task.Topic == payment.TaskRefundExecute && task.PayloadJSON != nil && task.PayloadJSON["refund_id"] == rf2ID {
			foundDone = true
			t09Equal(t, "退款成功任务 API 状态映射", task.Status, "done")
			t09Equal(t, "退款成功任务 attempts", task.Attempts, 1)
			if task.LastError != nil && *task.LastError != "" {
				t.Errorf("成功任务 last_error 应清空: %q", *task.LastError)
			}
		}
	}
	if !foundDone {
		t.Errorf("outbox 列表中未找到退款成功任务")
	}

	// ---- (c) stale running 回收 ----
	book3Body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_STALE_BOOK", book3Body)
	t09ExpectOK(t, w, http.StatusCreated, "创建 stale 测试订单")
	book3 := t09Decode[t10CreateResp](t, w, "创建 stale 测试订单")
	bid3 := book3.Booking.ID
	pid3 := book3.Payment.PaymentID
	task3ID := t09QueryStr(t, gdb, "SELECT id AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskMockPaymentCallback, pid3)
	mustExec(t, gdb, "UPDATE outbox_task SET status = 'running', locked_by = 'crashed-worker', locked_at = ? WHERE id = ?", e.clk.Now().Add(-10*time.Minute), task3ID)
	if err := e.runner.RequeueStaleRunning(ctx); err != nil {
		t.Fatalf("回收 stale running 失败: %v", err)
	}
	t09Equal(t, "stale 任务恢复 pending", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE id = ?", task3ID), "pending")
	if t09QueryNullStr(t, gdb, "SELECT locked_by AS v FROM outbox_task WHERE id = ?", task3ID) != nil {
		t.Errorf("stale 任务 locked_by 应清空")
	}
	if t09QueryNullStr(t, gdb, "SELECT locked_at AS v FROM outbox_task WHERE id = ?", task3ID) != nil {
		t.Errorf("stale 任务 locked_at 应清空")
	}
	res = e.processOutbox(t, 20)
	t09Equal(t, "stale 恢复后 claimed", res.Claimed, 1)
	t09Equal(t, "stale 恢复后 succeeded", res.Succeeded, 1)
	t09Equal(t, "stale 恢复后 booking 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid3), "paid")
	t09Equal(t, "stale 恢复后 task 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE id = ?", task3ID), "succeeded")

	// ---- (d) 两个 Worker 并发认领（SKIP LOCKED）不重复执行 ----
	book4Body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_PARALLEL_4", book4Body)
	t09ExpectOK(t, w, http.StatusCreated, "创建并发任务订单4")
	book4 := t09Decode[t10CreateResp](t, w, "创建并发任务订单4")
	book5Body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 1, 2)
	w = e.postBooking(t, "TEST_T10_PARALLEL_5", book5Body)
	t09ExpectOK(t, w, http.StatusCreated, "创建并发任务订单5")
	book5 := t09Decode[t10CreateResp](t, w, "创建并发任务订单5")

	repo2 := payment.NewRepo(gdb)
	runner2 := worker.NewRunner(gdb, repo2, e.svc, e.clk, "t10-worker-2", slog.New(slog.NewTextHandler(io.Discard, nil)))
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]worker.Result, 2)
	errs := make([]error, 2)
	wg.Add(2)
	for i, r := range []*worker.Runner{e.runner, runner2} {
		go func(idx int, run *worker.Runner) {
			defer wg.Done()
			<-start
			results[idx], errs[idx] = run.ProcessOutboxOnce(ctx, 20)
		}(i, r)
	}
	close(start)
	wg.Wait()
	totalClaimed, totalSucceeded := 0, 0
	for i := 0; i < 2; i++ {
		if errs[i] != nil {
			t.Fatalf("并发 worker[%d] 错误: %v", i, errs[i])
		}
		totalClaimed += results[i].Claimed
		totalSucceeded += results[i].Succeeded
	}
	t09Equal(t, "并发 worker 合计 claimed", totalClaimed, 2)
	t09Equal(t, "并发 worker 合计 succeeded", totalSucceeded, 2)
	t09Equal(t, "并发 worker 后 booking4 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", book4.Booking.ID), "paid")
	t09Equal(t, "并发 worker 后 booking5 状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", book5.Booking.ID), "paid")
	t09Equal(t, "并发 worker 后 payment4 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", book4.Payment.PaymentID), 1)
	t09Equal(t, "并发 worker 后 payment5 审计数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", "payment.succeeded", book5.Payment.PaymentID), 1)

	// 确认两个任务均只执行一次（outbox 状态 succeeded，无重复任务）
	for _, pid := range []string{book4.Payment.PaymentID, book5.Payment.PaymentID} {
		t09Equal(t, "并发任务状态 "+pid, t09QueryStr(t, gdb, "SELECT status AS v FROM outbox_task WHERE task_type = ? AND aggregate_id = ?", payment.TaskMockPaymentCallback, pid), "succeeded")
	}
}
