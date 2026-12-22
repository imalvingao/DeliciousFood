package integration

// T15（营业日计费、账单、调整与代理收益账本）集成测试公共夹具与断言辅助。
//
// 说明：
//   - 每个用例通过 resetSchema 执行全量迁移（包含 0006 T15 四张表）；
//   - 时钟可控：可推进至城市本地 00:09/00:10 验证每日结算门限、跨时区与昨日营业日计算；
//   - 营业场次/订单/支付/退款走真实 HTTP + MockPayment + outbox 链路；
//   - Worker 通过 Runner.RunBillingSettlement 确定性触发，不使用 sleep；Runner 注入真实 billing.Service；
//   - 退款联动通过 payment.RefundSuccessHook 在同一事务内回调 billing.Service.HandleRefundSuccess。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

type t15Env struct {
	f          *t05Fixture
	gdb        *gorm.DB
	clk        *t10MutableClock
	billingSvc *billing.Service
	runner     *worker.Runner
}

func t15Setup(t *testing.T) *t15Env {
	t.Helper()
	resetSchema(t)
	gdb := openDB(t)
	clk := &t10MutableClock{t: t09Fixed}
	f := t05Seed(t, gdb, t09Fixed)
	f.router = t10Router(t, gdb, clk, payment.ProviderMock, payment.WechatConfig{})

	tradeRepo := trade.NewRepo(gdb)
	tradeSvc := trade.NewService(tradeRepo, gdb, clk)
	prepo := payment.NewRepo(gdb)
	psvc := payment.NewService(prepo, tradeRepo, tradeSvc, gdb, clk, payment.Options{
		AppEnv:         "test",
		Provider:       payment.ProviderMock,
		PaymentTimeout: t10PaymentTimeout,
		MockSecret:     t10MockSecret,
		TokenSecret:    t10TokenSecret,
	})
	billingRepo := billing.NewRepo(gdb)
	billingSvc := billing.NewService(billingRepo, gdb, clk, nil, billing.Options{WorkerID: "t15-worker"})
	// 与组合根一致：退款成功同事务回调计费钩子。
	psvc.SetRefundSuccessHook(func(ctx context.Context, tx *gorm.DB, ev payment.RefundSuccessEvent) error {
		return billingSvc.HandleRefundSuccess(ctx, tx, billing.RefundSuccessEvent{
			MerchantID: ev.MerchantID,
			BookingID:  ev.BookingID,
			SessionID:  ev.SessionID,
			RefundID:   ev.RefundID,
			PaymentID:  ev.PaymentID,
			AmountFen:  ev.AmountFen,
			Now:        ev.Now,
		})
	})

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := worker.NewRunner(gdb, prepo, psvc, clk, "t15-worker", logger)
	runner.SetBillingSettler(billingSvc)
	return &t15Env{f: f, gdb: gdb, clk: clk, billingSvc: billingSvc, runner: runner}
}

func (e *t15Env) newSessionOnDay(t *testing.T, day string, priceFen, itemCap, slotCap int) t09Session {
	t.Helper()
	seq := t10DishSeq.Add(1)
	name := fmt.Sprintf("TEST_T15_菜品_%d", seq)
	d := t09CreateDishHTTP(t, e.f, e.f.tokens["owner"], name, priceFen)
	start := day + "T11:00:00Z"
	end := day + "T15:00:00Z"
	slotStart := day + "T11:00:00Z"
	slotEnd := day + "T12:30:00Z"
	body := t09SessionBody(day, "TEST_T15_场次_"+day, start, end,
		t09ItemsJSON(t09ItemEntry(d.ID, priceFen, itemCap))+
			t09SlotsJSON(t09SlotEntry(slotStart, slotEnd, slotCap)))
	draft := t09CreateDraft(t, e.f, e.f.tokens["owner"], body)
	return t09PublishOK(t, e.f, e.f.tokens["owner"], draft.ID)
}

func (e *t15Env) runOutbox(t *testing.T) worker.Result {
	t.Helper()
	res, err := e.runner.RunOutboxCycle(context.Background())
	if err != nil {
		t.Fatalf("outbox 周期执行失败: %v", err)
	}
	return res
}

func (e *t15Env) postBooking(t *testing.T, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	return e.f.do(t, "POST", "/v1/bookings", e.f.tokens["customer"], body, headers)
}

// createAndPay 创建预订并执行 outbox，使 mock 回调将订单置为 paid。
func (e *t15Env) createAndPay(t *testing.T, pub t09Session, qty int, key string) t10CreateResp {
	t.Helper()
	body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, qty, 2)
	w := e.postBooking(t, key, body)
	t09ExpectOK(t, w, http.StatusCreated, "创建预订 "+key)
	resp := t09Decode[t10CreateResp](t, w, "创建预订 "+key)
	res := e.runOutbox(t)
	if res.Claimed < 1 || res.Succeeded < 1 {
		t.Fatalf("mock 回调 outbox 未成功执行: %+v", res)
	}
	st := t09QueryStr(t, e.gdb, "SELECT status AS v FROM booking WHERE id = ?", resp.Booking.ID)
	if st != payment.BookingStatusPaid {
		t.Fatalf("支付后订单状态=%s，期望 paid", st)
	}
	return resp
}

// createUnpaid 创建预订但不执行 outbox（订单保持未支付）。
func (e *t15Env) createUnpaid(t *testing.T, pub t09Session, qty int, key string) t10CreateResp {
	t.Helper()
	body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, qty, 2)
	w := e.postBooking(t, key, body)
	t09ExpectOK(t, w, http.StatusCreated, "创建未支付预订 "+key)
	return t09Decode[t10CreateResp](t, w, "创建未支付预订 "+key)
}

func (e *t15Env) setClock(t *testing.T, tm time.Time) {
	t.Helper()
	e.clk.Set(tm.UTC())
}

// settle 执行一轮每日结算。
func (e *t15Env) settle(t *testing.T) billing.SettlementResult {
	t.Helper()
	res, err := e.runner.RunBillingSettlement(context.Background())
	if err != nil {
		t.Fatalf("每日结算执行失败: %v", err)
	}
	return res
}

func (e *t15Env) enableFlag(t *testing.T, key string, enabled bool) {
	t.Helper()
	body := fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":"TEST_T15_切换开关"}`, key, enabled)
	w := e.f.do(t, "PUT", "/v1/admin/feature-flags", e.f.tokens["admin"], body, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("切换开关 %s=%v 失败: status=%d body=%s", key, enabled, w.Code, w.Body.String())
	}
}

func (e *t15Env) bindAgent(t *testing.T, merchantID, agentID, cityID string) {
	t.Helper()
	ts := e.clk.Now().UTC().Add(-time.Hour)
	mustExec(t, e.gdb,
		`INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`,
		ouNewID(t, e.gdb), merchantID, agentID, cityID, ts, ts, ts)
}

func (e *t15Env) adminActor() billing.Actor {
	return billing.Actor{UserID: e.f.adminID, Role: "platform_admin", RequestID: "TEST_T15_REQ", IP: "127.0.0.1"}
}

// ---- 响应投影 ----

type t15Bill struct {
	ID            string     `json:"id"`
	BillNo        *string    `json:"bill_no"`
	MerchantID    string     `json:"merchant_id"`
	CityID        *string    `json:"city_id"`
	BusinessDay   string     `json:"business_day"`
	FeeType       string     `json:"fee_type"`
	TariffVersion *int       `json:"tariff_version"`
	AmountFen     int        `json:"amount_fen"`
	AdjustmentFen *int       `json:"adjustment_fen"`
	PayableFen    *int       `json:"payable_fen"`
	Status        string     `json:"status"`
	ConfirmedAt   *time.Time `json:"confirmed_at"`
	PaidAt        *time.Time `json:"paid_at"`
	WaivedAt      *time.Time `json:"waived_at"`
	WaiveReason   *string    `json:"waive_reason"`
	CreatedAt     *time.Time `json:"created_at"`
	UpdatedAt     *time.Time `json:"updated_at"`
}

type t15BillPage struct {
	Items    []t15Bill `json:"items"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
	Total    int       `json:"total"`
}

type t15Ledger struct {
	ID          string     `json:"id"`
	AgentID     string     `json:"agent_id"`
	CityID      *string    `json:"city_id"`
	MerchantID  *string    `json:"merchant_id"`
	SourceType  *string    `json:"source_type"`
	SourceID    *string    `json:"source_id"`
	AmountFen   int        `json:"amount_fen"`
	Status      string     `json:"status"`
	BusinessDay *string    `json:"business_day"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
	SettledAt   *time.Time `json:"settled_at"`
	Note        *string    `json:"note"`
	CreatedAt   *time.Time `json:"created_at"`
	UpdatedAt   *time.Time `json:"updated_at"`
}

type t15LedgerPage struct {
	Items    []t15Ledger `json:"items"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
	Total    int         `json:"total"`
}

type t15Tariff struct {
	ID            string     `json:"id"`
	FeeType       string     `json:"fee_type"`
	Version       int        `json:"version"`
	AmountFen     int        `json:"amount_fen"`
	RatioBp       *int       `json:"ratio_bp"`
	EffectiveFrom *time.Time `json:"effective_from"`
	EffectiveTo   *time.Time `json:"effective_to"`
	Status        string     `json:"status"`
	CreatedAt     *time.Time `json:"created_at"`
	UpdatedAt     *time.Time `json:"updated_at"`
}

// ---- 通用断言 helpers ----

func t15DerefInt(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func t15DerefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func t15BillCount(t *testing.T, gdb *gorm.DB, merchantID, day string) int {
	t.Helper()
	if day == "" {
		return t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM service_day_bill WHERE merchant_id = ?", merchantID)
	}
	return t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM service_day_bill WHERE merchant_id = ? AND business_day = ?", merchantID, day)
}

func t15BillByDay(t *testing.T, gdb *gorm.DB, merchantID, day string) (id string, amount, payable, adjustment int, status string) {
	t.Helper()
	var rows []struct {
		ID         string `gorm:"column:id"`
		Amount     int    `gorm:"column:amount_fen"`
		Payable    int    `gorm:"column:payable_fen"`
		Adjustment int    `gorm:"column:adjustment_fen"`
		Status     string `gorm:"column:status"`
	}
	if err := gdb.Raw(`SELECT id, amount_fen, payable_fen, adjustment_fen, status FROM service_day_bill WHERE merchant_id = ? AND business_day = ?`, merchantID, day).Scan(&rows).Error; err != nil {
		t.Fatalf("查询账单失败: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("营业日 %s 应有恰好 1 条账单，实际 %d", day, len(rows))
	}
	r := rows[0]
	return r.ID, r.Amount, r.Payable, r.Adjustment, r.Status
}

func t15LedgerRows(t *testing.T, gdb *gorm.DB, where string, args ...any) []billing.AgentRevenueLedger {
	t.Helper()
	var rows []billing.AgentRevenueLedger
	q := gdb.Model(&billing.AgentRevenueLedger{})
	if where != "" {
		q = q.Where(where, args...)
	}
	if err := q.Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查询账本失败: %v", err)
	}
	return rows
}

func t15AdjustmentRows(t *testing.T, gdb *gorm.DB, billID string) []billing.BillingAdjustment {
	t.Helper()
	var rows []billing.BillingAdjustment
	if err := gdb.Where("bill_id = ?", billID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		t.Fatalf("查询调整单失败: %v", err)
	}
	return rows
}

func t15Snapshot(t *testing.T, raw []byte) billing.RuleSnapshot {
	t.Helper()
	var snap billing.RuleSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		t.Fatalf("解析 rule_snapshot_json 失败: %v raw=%s", err, string(raw))
	}
	return snap
}

func t15ErrCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	return t10ErrCode(t, w)
}

func t15AssertAudit(t *testing.T, f *t05Fixture, action, targetID, actorID string) *t05AuditRow {
	t.Helper()
	var row t05AuditRow
	q := f.gdb.Model(&t05AuditRow{}).Where("action = ? AND target_id = ?", action, targetID)
	if actorID != "" {
		q = q.Where("actor_id = ?", actorID)
	}
	if err := q.Order("id DESC").Take(&row).Error; err != nil {
		t.Fatalf("未找到审计 action=%s target_id=%s actor=%s: %v", action, targetID, actorID, err)
	}
	return &row
}

func t15PagePath(base string, kv ...string) string {
	if len(kv) == 0 {
		return base
	}
	parts := make([]string, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, kv[i]+"="+kv[i+1])
	}
	return base + "?" + strings.Join(parts, "&")
}
