package integration

// T10（预订、支付、退款、核销、Worker）集成测试公共夹具与断言辅助。
//
// 说明：
//   - 每个用例通过 resetSchema 执行全量迁移（包含 0005 T10 表），不使用 T09 的 stub 表；
//   - 使用可控时钟驱动支付超时、核销凭证过期、outbox 退避与爽约扫描；
//   - Worker 通过 Runner.ProcessOutboxOnce / RunScheduled 确定性触发，不使用 sleep；
//   - 外部支付渠道使用真实 MockGateway（HMAC 验签、外部单号可预测、回调经 outbox 异步触发）；
//     微信渠道仅验证未配置时的 CHANNEL_UNAUTHORIZED 行为（骨架不在首期接入真实渠道）。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

const (
	t10MockSecret     = "TEST_T10_MOCK_SECRET"
	t10TokenSecret    = "TEST_T10_TOKEN_SECRET"
	t10PaymentTimeout = 15 * time.Minute
)

var t10DishSeq atomic.Int64

// t10MutableClock 是可手动推进的测试时钟。
type t10MutableClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *t10MutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *t10MutableClock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t.UTC()
	c.mu.Unlock()
}

func (c *t10MutableClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// t10Env 聚合 T10 集成测试依赖。
type t10Env struct {
	f      *t05Fixture
	gdb    *gorm.DB
	clk    *t10MutableClock
	svc    *payment.Service
	runner *worker.Runner
}

func t10Router(t *testing.T, gdb *gorm.DB, clk *t10MutableClock, provider string, wechat payment.WechatConfig) http.Handler {
	t.Helper()
	return t10RouterWithLanding(t, gdb, clk, provider, wechat, "")
}

func t10RouterWithLanding(t *testing.T, gdb *gorm.DB, clk *t10MutableClock, provider string, wechat payment.WechatConfig, redeemLandingBaseURL string) http.Handler {
	t.Helper()
	resolver := featureflag.NewResolver(gdb, nil)
	return httpapi.NewRouter(httpapi.Deps{
		DB: gdb,
		Server: app.NewServer(app.ServerDeps{
			DB:                   gdb,
			Clock:                clk,
			AppEnv:               "test",
			PaymentProvider:      provider,
			PaymentTimeout:       t10PaymentTimeout,
			MockPaymentSecret:    t10MockSecret,
			TokenSecret:          t10TokenSecret,
			WeChatPaymentConfig:  wechat,
			RedeemLandingBaseURL: redeemLandingBaseURL,
		}),
		Auth:         app.NewSessionResolver(gdb),
		Authorizer:   authz.NewDBAuthorizer(gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(gdb, resolver),
		Audit:        gdb,
	})
}

func t10Setup(t *testing.T) *t10Env {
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
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := worker.NewRunner(gdb, prepo, psvc, clk, "t10-worker", logger)
	return &t10Env{f: f, gdb: gdb, clk: clk, svc: psvc, runner: runner}
}

func (e *t10Env) newSession(t *testing.T, priceFen, itemCap, slotCap int) t09Session {
	t.Helper()
	seq := t10DishSeq.Add(1)
	name := fmt.Sprintf("TEST_菜品_%d", seq)
	d := t09CreateDishHTTP(t, e.f, e.f.tokens["owner"], name, priceFen)
	return t09StandardPublished(t, e.f, d.ID, priceFen, itemCap, slotCap)
}

func (e *t10Env) runOutbox(t *testing.T) worker.Result {
	t.Helper()
	res, err := e.runner.RunOutboxCycle(context.Background())
	if err != nil {
		t.Fatalf("outbox 周期执行失败: %v", err)
	}
	return res
}

func (e *t10Env) processOutbox(t *testing.T, limit int) worker.Result {
	t.Helper()
	res, err := e.runner.ProcessOutboxOnce(context.Background(), limit)
	if err != nil {
		t.Fatalf("outbox 处理失败: %v", err)
	}
	return res
}

func (e *t10Env) runScheduled(t *testing.T) (int, int64) {
	t.Helper()
	expired, noShow, err := e.runner.RunScheduled(context.Background())
	if err != nil {
		t.Fatalf("定时扫描失败: %v", err)
	}
	return expired, noShow
}

// ---- T10 响应投影 ----

type t10RuleSnapshot struct {
	DepositRatioBp    int    `json:"deposit_ratio_bp"`
	CancelCutoffHours int    `json:"cancel_cutoff_hours"`
	RefundPolicyText  string `json:"refund_policy_text"`
	MissedPolicyText  string `json:"missed_policy_text"`
	RuleVersion       string `json:"rule_version"`
}

type t10BookingItem struct {
	ID                string `json:"id"`
	BookingID         string `json:"booking_id"`
	SessionMenuItemID string `json:"session_menu_item_id"`
	Name              string `json:"name"`
	Qty               int    `json:"qty"`
	UnitPriceFen      int    `json:"unit_price_fen"`
	SubtotalFen       int    `json:"subtotal_fen"`
}

type t10Booking struct {
	ID                string           `json:"id"`
	BookingNo         string           `json:"booking_no"`
	MerchantID        string           `json:"merchant_id"`
	UserID            string           `json:"user_id"`
	SessionID         string           `json:"session_id"`
	SlotID            *string          `json:"slot_id"`
	Status            string           `json:"status"`
	PartySize         int              `json:"party_size"`
	PayableAmountFen  int              `json:"payable_amount_fen"`
	DepositAmountFen  *int             `json:"deposit_amount_fen"`
	ItemsAmountFen    *int             `json:"items_amount_fen"`
	RefundedAmountFen *int             `json:"refunded_amount_fen"`
	ContactName       *string          `json:"contact_name"`
	ContactPhone      *string          `json:"contact_phone"`
	RuleSnapshot      *t10RuleSnapshot `json:"rule_snapshot"`
	ExpiresAt         *time.Time       `json:"expires_at"`
	PaidAt            *time.Time       `json:"paid_at"`
	CancelledAt       *time.Time       `json:"cancelled_at"`
	RedeemedAt        *time.Time       `json:"redeemed_at"`
	Items             []t10BookingItem `json:"items"`
}

type t10Payment struct {
	ID            string         `json:"id"`
	BookingID     string         `json:"booking_id"`
	Provider      string         `json:"provider"`
	AmountFen     int            `json:"amount_fen"`
	Status        string         `json:"status"`
	TransactionID *string        `json:"transaction_id"`
	PaidAt        *time.Time     `json:"paid_at"`
	Params        map[string]any `json:"params"`
}

type t10Refund struct {
	ID               string     `json:"id"`
	BookingID        string     `json:"booking_id"`
	PaymentID        string     `json:"payment_id"`
	AmountFen        int        `json:"amount_fen"`
	Reason           *string    `json:"reason"`
	Status           string     `json:"status"`
	ProviderRefundID *string    `json:"provider_refund_id"`
	RefundedAt       *time.Time `json:"refunded_at"`
}

type t10Redemption struct {
	ID         string    `json:"id"`
	BookingID  string    `json:"booking_id"`
	MerchantID *string   `json:"merchant_id"`
	Code       *string   `json:"code"`
	RedeemedBy string    `json:"redeemed_by"`
	RedeemedAt time.Time `json:"redeemed_at"`
}

type t10CreateResp struct {
	Booking t10Booking `json:"booking"`
	Payment struct {
		AmountFen int            `json:"amount_fen"`
		Params    map[string]any `json:"params"`
		PaymentID string         `json:"payment_id"`
		Provider  string         `json:"provider"`
	} `json:"payment"`
}

type t10Detail struct {
	Booking    t10Booking     `json:"booking"`
	Payment    *t10Payment    `json:"payment"`
	Redemption *t10Redemption `json:"redemption"`
	Refunds    []t10Refund    `json:"refunds"`
}

type t10CancelResp struct {
	Booking t10Booking `json:"booking"`
	Refund  *t10Refund `json:"refund"`
}

type t10RefundResp struct {
	Booking t10Booking `json:"booking"`
	Refund  t10Refund  `json:"refund"`
}

type t10RedeemResp struct {
	Booking    t10Booking    `json:"booking"`
	Redemption t10Redemption `json:"redemption"`
}

type t10LookupResp struct {
	Booking              t10Booking `json:"booking"`
	CanRedeem            bool       `json:"can_redeem"`
	RequiresOrderConfirm *bool      `json:"requires_order_confirm"`
	Reason               *string    `json:"reason"`
}

type t10RedeemTokenResp struct {
	RedeemToken string    `json:"redeem_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	QrPayload   *string   `json:"qr_payload"`
}

type t10ReconcileCase struct {
	ID                string     `json:"id"`
	Type              string     `json:"type"`
	Provider          *string    `json:"provider"`
	PaymentID         *string    `json:"payment_id"`
	BookingID         *string    `json:"booking_id"`
	ExpectedAmountFen *int       `json:"expected_amount_fen"`
	ActualAmountFen   *int       `json:"actual_amount_fen"`
	Status            string     `json:"status"`
	Resolution        *string    `json:"resolution"`
	ResolvedBy        *string    `json:"resolved_by"`
	ResolvedAt        *time.Time `json:"resolved_at"`
}

type t10OutboxTask struct {
	ID          string         `json:"id"`
	Topic       string         `json:"topic"`
	Status      string         `json:"status"`
	Attempts    int            `json:"attempts"`
	LastError   *string        `json:"last_error"`
	NextRunAt   *time.Time     `json:"next_run_at"`
	DedupeKey   *string        `json:"dedupe_key"`
	PayloadJSON map[string]any `json:"payload_json"`
}

// ---- HTTP / 回调 helpers ----

func t10Do(router http.Handler, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func t10BookingBody(sessionID, slotID, itemID string, qty, partySize int) string {
	payload := map[string]any{
		"session_id":    sessionID,
		"slot_id":       slotID,
		"party_size":    partySize,
		"contact_name":  "TEST_顾客",
		"contact_phone": "13800138000",
		"remark":        "TEST_备注",
		"items": []map[string]any{{
			"session_menu_item_id": itemID,
			"qty":                  qty,
		}},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

func (e *t10Env) postBooking(t *testing.T, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	return e.f.do(t, "POST", "/v1/bookings", e.f.tokens["customer"], body, headers)
}

// createAndPay 创建预订并执行一轮 outbox，使 mock 回调落账为 paid。
func (e *t10Env) createAndPay(t *testing.T, pub t09Session, qty int, key string) t10CreateResp {
	t.Helper()
	body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, qty, 2)
	w := e.postBooking(t, key, body)
	t09ExpectOK(t, w, http.StatusCreated, "创建预订 "+key)
	resp := t09Decode[t10CreateResp](t, w, "创建预订 "+key)
	if resp.Payment.PaymentID == "" {
		t.Fatalf("创建预订 %s 未返回 payment_id: %s", key, w.Body.String())
	}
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

func (e *t10Env) mockCallbackPayload(paymentID, externalRef string, amountFen int, status string) []byte {
	now := e.clk.Now().UTC()
	return payment.BuildMockCallbackPayload(payment.CallbackEvent{
		Provider:      payment.ProviderMock,
		PaymentID:     paymentID,
		ExternalRef:   externalRef,
		AmountFen:     amountFen,
		Status:        status,
		TransactionID: "TEST-TXN-" + paymentID,
		PaidAt:        &now,
	})
}

func (e *t10Env) postPaymentCallback(t *testing.T, provider string, raw []byte, signature string) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if signature != "" {
		headers[payment.MockSignatureHeader] = signature
	}
	return e.f.do(t, "POST", "/v1/payments/callback/"+provider, "", string(raw), headers)
}

func (e *t10Env) postSignedMockPaymentCallback(t *testing.T, paymentID, externalRef string, amountFen int, status string) *httptest.ResponseRecorder {
	t.Helper()
	raw := e.mockCallbackPayload(paymentID, externalRef, amountFen, status)
	sig := payment.SignMockPayload(t10MockSecret, raw)
	return e.postPaymentCallback(t, payment.ProviderMock, raw, sig)
}

// ---- DB / 断言 helpers ----

func t10QueryNullTime(t *testing.T, gdb *gorm.DB, query string, args ...any) *time.Time {
	t.Helper()
	var rows []struct {
		V *time.Time `gorm:"column:v"`
	}
	if err := gdb.Raw(query, args...).Scan(&rows).Error; err != nil {
		t.Fatalf("查询失败 (%s): %v", query, err)
	}
	if len(rows) == 0 {
		t.Fatalf("查询无结果 (%s) args=%v", query, args)
	}
	if rows[0].V == nil {
		return nil
	}
	v := rows[0].V.UTC()
	return &v
}

func t10EqualTime(t *testing.T, label string, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s: 时间为 nil，期望 %s", label, want.UTC().Format(time.RFC3339))
	}
	if !got.UTC().Equal(want.UTC()) {
		t.Errorf("%s: got=%s want=%s", label, got.UTC().Format(time.RFC3339Nano), want.UTC().Format(time.RFC3339Nano))
	}
}

func t10DerefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func t10DerefInt(p *int) int {
	if p == nil {
		return -1
	}
	return *p
}

func t10ErrCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	code, _, _ := t09Err(t, w)
	return code
}

func t10AssertPaymentCount(t *testing.T, gdb *gorm.DB, bookingID string, want int) {
	t.Helper()
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM payment WHERE booking_id = ?", bookingID); got != want {
		t.Errorf("payment 数量 %s: got=%d want=%d", bookingID, got, want)
	}
}

func t10AssertNoRefund(t *testing.T, gdb *gorm.DB, bookingID string) {
	t.Helper()
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM refund WHERE booking_id = ?", bookingID); got != 0 {
		t.Errorf("订单 %s 不应存在退款记录，实际 %d", bookingID, got)
	}
}

func t10BookingCount(t *testing.T, gdb *gorm.DB) int {
	t.Helper()
	return t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM booking")
}

func t10AuditActionCount(t *testing.T, f *t05Fixture, action string) int64 {
	t.Helper()
	return f.countAudit(t, action, "")
}

func t10ItemSoldQty(t *testing.T, gdb *gorm.DB, itemID string) int {
	t.Helper()
	return t09QueryInt(t, gdb, "SELECT sold_qty AS v FROM session_menu_item WHERE id = ?", itemID)
}

func t10SlotReservedQty(t *testing.T, gdb *gorm.DB, slotID string) int {
	t.Helper()
	return t09QueryInt(t, gdb, "SELECT reserved_qty AS v FROM time_slot WHERE id = ?", slotID)
}

func t10HashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func t10DecodeErrDetails(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	_, _, det := t09Err(t, w)
	return det
}

func t10RequireContains(t *testing.T, label, haystack string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(haystack, n) {
			t.Errorf("%s: %q 未包含 %q", label, haystack, n)
		}
	}
}

func t10LookupTokenPath(token string) string {
	return "/v1/merchant/redemptions/lookup?code=" + url.QueryEscape(token)
}
