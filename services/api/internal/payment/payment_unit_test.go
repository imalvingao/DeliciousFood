package payment

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
)

func TestCanTransitionBooking(t *testing.T) {
	allowed := []struct{ from, to string }{
		{BookingStatusPendingPayment, BookingStatusPaid},
		{BookingStatusPendingPayment, BookingStatusCancelled},
		{BookingStatusPendingPayment, BookingStatusExpired},
		{BookingStatusPaid, BookingStatusConfirmed},
		{BookingStatusPaid, BookingStatusRedeemed},
		{BookingStatusPaid, BookingStatusCancelled},
		{BookingStatusPaid, BookingStatusRefundPending},
		{BookingStatusPaid, BookingStatusRefunded},
		{BookingStatusConfirmed, BookingStatusRedeemed},
		{BookingStatusConfirmed, BookingStatusCancelled},
		{BookingStatusConfirmed, BookingStatusRefundPending},
		{BookingStatusConfirmed, BookingStatusRefunded},
		{BookingStatusConfirmed, BookingStatusClosedNoShow},
		{BookingStatusRedeemed, BookingStatusRefundPending},
		{BookingStatusRedeemed, BookingStatusRefunded},
		{BookingStatusRefundPending, BookingStatusRefunded},
		{BookingStatusRefundPending, BookingStatusPaid},
		{BookingStatusRefundPending, BookingStatusConfirmed},
		{BookingStatusRefundPending, BookingStatusRedeemed},
		{BookingStatusRefundPending, BookingStatusClosedNoShow},
		{BookingStatusRefundPending, BookingStatusExpired},
		{BookingStatusCancelled, BookingStatusRefundPending},
		{BookingStatusExpired, BookingStatusRefundPending},
		{BookingStatusClosedNoShow, BookingStatusRefundPending},
	}
	for _, tc := range allowed {
		if !CanTransitionBooking(tc.from, tc.to) {
			t.Errorf("CanTransitionBooking(%s, %s) = false, want true", tc.from, tc.to)
		}
	}
	illegal := []struct{ from, to string }{
		{BookingStatusPendingPayment, BookingStatusConfirmed},
		{BookingStatusPendingPayment, BookingStatusRedeemed},
		{BookingStatusPendingPayment, BookingStatusRefundPending},
		{BookingStatusPaid, BookingStatusPendingPayment},
		{BookingStatusConfirmed, BookingStatusPaid},
		{BookingStatusConfirmed, BookingStatusExpired},
		{BookingStatusRedeemed, BookingStatusCancelled},
		{BookingStatusRedeemed, BookingStatusConfirmed},
		{BookingStatusCancelled, BookingStatusPaid},
		{BookingStatusExpired, BookingStatusPaid},
		{BookingStatusClosedNoShow, BookingStatusConfirmed},
		{BookingStatusRefunded, BookingStatusPaid},
		{BookingStatusRefunded, BookingStatusRefunded},
		{BookingStatusPaid, BookingStatusPaid},
		{"unknown", BookingStatusPaid},
	}
	for _, tc := range illegal {
		if CanTransitionBooking(tc.from, tc.to) {
			t.Errorf("CanTransitionBooking(%s, %s) = true, want false", tc.from, tc.to)
		}
	}
}

func TestComputeDepositFen(t *testing.T) {
	cases := []struct {
		total, bp, want int
	}{
		{0, 2000, 0},
		{-100, 2000, 0},
		{1000, 0, 0},
		{10000, 2000, 2000},
		{3800, 2000, 760},
		{1001, 2000, 201}, // ceil(200.2)
		{1, 2000, 1},      // ceil(0.2)
		{9999, 2000, 2000},
		{10000, 10000, 10000},
		{10000, 20000, 10000}, // ratio 上限 100%
		{3333, 3333, 1111},    // ceil(1110.8889)
	}
	for _, tc := range cases {
		if got := ComputeDepositFen(tc.total, tc.bp); got != tc.want {
			t.Errorf("ComputeDepositFen(%d,%d)=%d want %d", tc.total, tc.bp, got, tc.want)
		}
	}
}

func TestParseRuleSnapshot(t *testing.T) {
	def := DefaultRuleSnapshot()
	rs, ok := ParseRuleSnapshot("")
	if ok || rs != def {
		t.Errorf("empty snapshot = (%+v,%v), want default", rs, ok)
	}
	if _, ok := ParseRuleSnapshot("{bad"); ok {
		t.Errorf("invalid json should not be parsed")
	}
	if _, ok := ParseRuleSnapshot(`{"deposit_ratio_bp":3000}`); ok {
		t.Errorf("missing rule_version should fall back")
	}
	raw, _ := json.Marshal(RuleSnapshot{
		DepositRatioBp: 3000, CancelCutoffHours: 12,
		RefundPolicyText: "退", MissedPolicyText: "爽", RuleVersion: "v2",
	})
	got, ok := ParseRuleSnapshot(string(raw))
	if !ok || got.DepositRatioBp != 3000 || got.CancelCutoffHours != 12 || got.RuleVersion != "v2" ||
		got.RefundPolicyText != "退" || got.MissedPolicyText != "爽" {
		t.Errorf("parsed snapshot = (%+v,%v)", got, ok)
	}
	badRatio, ok := ParseRuleSnapshot(`{"deposit_ratio_bp":99999,"rule_version":"v3"}`)
	if !ok || badRatio.DepositRatioBp != 2000 {
		t.Errorf("out-of-range ratio = (%+v,%v), want reset to 2000", badRatio, ok)
	}
	if def.RuleVersion == "" || def.RefundPolicyText == "" || def.MissedPolicyText == "" || def.CancelCutoffHours != 0 {
		t.Errorf("default rule snapshot incomplete: %+v", def)
	}
}

func TestMaskPhone(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"1234":        "****",
		"1234567":     "1****7",
		"13800138000": "138****8000",
	}
	for in, want := range cases {
		if got := maskPhone(in); got != want {
			t.Errorf("maskPhone(%q)=%q want %q", in, got, want)
		}
	}
}

func TestMockGatewayCreateAndVerifyCallback(t *testing.T) {
	gw := NewMockGateway("s3cret", func() time.Time { return time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC) })
	if gw.Name() != ProviderMock || !gw.Configured() {
		t.Fatalf("mock gateway name/configured wrong")
	}
	res, err := gw.CreatePayment(context.Background(), CreatePaymentRequest{PaymentID: "P1", AmountFen: 500})
	if err != nil || res.ExternalRef != "MOCK-PAY-P1" || res.Params["provider"] != ProviderMock {
		t.Fatalf("CreatePayment = (%+v,%v)", res, err)
	}
	if _, err := gw.CreatePayment(context.Background(), CreatePaymentRequest{}); err == nil {
		t.Errorf("CreatePayment without payment_id should fail")
	}
	rr, err := gw.Refund(context.Background(), RefundRequest{RefundNo: "R1", AmountFen: 100})
	if err != nil || rr.Status != RefundStatusSuccess || rr.ExternalRef != "MOCK-REF-R1" {
		t.Fatalf("Refund = (%+v,%v)", rr, err)
	}
	if _, err := gw.Refund(context.Background(), RefundRequest{RefundNo: "R1", AmountFen: 0}); err == nil {
		t.Errorf("Refund with zero amount should fail")
	}
	if _, err := gw.Refund(context.Background(), RefundRequest{AmountFen: 100}); err == nil {
		t.Errorf("Refund without refund_no should fail")
	}

	payload, _ := json.Marshal(map[string]any{
		"provider": "mock", "payment_id": "P1", "external_ref": "MOCK-PAY-P1",
		"amount_fen": 500, "status": "paid", "transaction_id": "T1",
	})
	headers := http.Header{}
	headers.Set(MockSignatureHeader, SignMockPayload("s3cret", payload))
	ev, err := gw.VerifyCallback(context.Background(), payload, headers)
	if err != nil {
		t.Fatalf("VerifyCallback failed: %v", err)
	}
	if ev.Status != "success" || ev.ExternalRef != "MOCK-PAY-P1" || ev.AmountFen != 500 || ev.PaidAt == nil {
		t.Errorf("unexpected callback event: %+v", ev)
	}
	// 缺少签名 / 错误签名 / 篡改负载均失败。
	if _, err := gw.VerifyCallback(context.Background(), payload, http.Header{}); err == nil {
		t.Errorf("missing signature should fail")
	}
	badHeaders := http.Header{}
	badHeaders.Set(MockSignatureHeader, "deadbeef")
	if _, err := gw.VerifyCallback(context.Background(), payload, badHeaders); err == nil {
		t.Errorf("bad signature should fail")
	}
	var ge *GatewayError
	if _, err := gw.VerifyCallback(context.Background(), payload, badHeaders); !errors.As(err, &ge) || ge.Code != ChannelErrorInvalidCallback {
		t.Errorf("bad signature error = %v, want CHANNEL_INVALID_CALLBACK", err)
	}
	if _, err := gw.VerifyRefundCallback(context.Background(), payload, headers); err != nil {
		t.Errorf("VerifyRefundCallback valid signature failed: %v", err)
	}
	if _, err := gw.VerifyRefundCallback(context.Background(), payload, badHeaders); err == nil {
		t.Errorf("VerifyRefundCallback bad signature should fail")
	}
}

func TestParseCallbackEventStatuses(t *testing.T) {
	fallback := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	cases := []struct {
		body       string
		wantStatus string
		wantErr    bool
	}{
		{`{"external_ref":"X","amount_fen":1,"status":"success"}`, "success", false},
		{`{"external_ref":"X","amount_fen":1,"trade_state":"SUCCESS"}`, "success", false},
		{`{"external_ref":"X","amount_fen":1,"status":"closed"}`, "failed", false},
		{`{"refund_no":"RF1","amount_fen":1,"status":"fail"}`, "failed", false},
		{`{"external_ref":"X","amount_fen":1,"status":"weird"}`, "", true},
		{`{"amount_fen":1,"status":"success"}`, "", true},
		{`not-json`, "", true},
	}
	for _, tc := range cases {
		ev, err := parseCallbackEvent(ProviderMock, []byte(tc.body), fallback)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseCallbackEvent(%s) expected error", tc.body)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseCallbackEvent(%s) error: %v", tc.body, err)
			continue
		}
		if ev.Status != tc.wantStatus {
			t.Errorf("parseCallbackEvent(%s) status=%q want %q", tc.body, ev.Status, tc.wantStatus)
		}
		if ev.Status == "success" && ev.PaidAt == nil {
			t.Errorf("success event should default paid_at")
		}
	}
}

func TestWechatGatewaySkeleton(t *testing.T) {
	unconfigured := NewWechatGateway(WechatConfig{}, nil)
	if unconfigured.Configured() {
		t.Errorf("empty wechat config should be unconfigured")
	}
	var ge *GatewayError
	if _, err := unconfigured.CreatePayment(context.Background(), CreatePaymentRequest{}); !errors.As(err, &ge) || ge.Code != ChannelErrorUnauthorized {
		t.Errorf("unconfigured CreatePayment err=%v, want CHANNEL_UNAUTHORIZED", err)
	}
	if _, err := unconfigured.Refund(context.Background(), RefundRequest{}); !errors.As(err, &ge) || ge.Code != ChannelErrorUnauthorized {
		t.Errorf("unconfigured Refund err=%v, want CHANNEL_UNAUTHORIZED", err)
	}
	if _, err := unconfigured.VerifyCallback(context.Background(), []byte(`{}`), nil); !errors.As(err, &ge) || ge.Code != ChannelErrorUnauthorized {
		t.Errorf("unconfigured VerifyCallback err=%v, want CHANNEL_UNAUTHORIZED", err)
	}
	if _, err := unconfigured.VerifyRefundCallback(context.Background(), []byte(`{}`), nil); !errors.As(err, &ge) || ge.Code != ChannelErrorUnauthorized {
		t.Errorf("unconfigured VerifyRefundCallback err=%v, want CHANNEL_UNAUTHORIZED", err)
	}

	cfg := WechatConfig{AppID: "wxapp", MchID: "mch1", APIV3Key: "v3key"}
	configured := NewWechatGateway(cfg, func() time.Time { return time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC) })
	if !configured.Configured() {
		t.Fatalf("complete wechat config should be configured")
	}
	if _, err := configured.CreatePayment(context.Background(), CreatePaymentRequest{}); !errors.As(err, &ge) || ge.Code != ChannelErrorNotImplemented {
		t.Errorf("configured CreatePayment err=%v, want CHANNEL_NOT_IMPLEMENTED", err)
	}
	if _, err := configured.Refund(context.Background(), RefundRequest{}); !errors.As(err, &ge) || ge.Code != ChannelErrorNotImplemented {
		t.Errorf("configured Refund err=%v, want CHANNEL_NOT_IMPLEMENTED", err)
	}
	raw := []byte(`{"external_ref":"wx1","amount_fen":200,"status":"success"}`)
	h := http.Header{}
	h.Set(WechatSignatureHeader, SignMockPayload("v3key", raw))
	ev, err := configured.VerifyCallback(context.Background(), raw, h)
	if err != nil || ev.Provider != ProviderWechat || ev.AmountFen != 200 || ev.Status != "success" {
		t.Errorf("wechat VerifyCallback = (%+v,%v)", ev, err)
	}
	if _, err := configured.VerifyCallback(context.Background(), raw, http.Header{}); err == nil {
		t.Errorf("wechat callback without signature should fail")
	}
	if _, err := configured.VerifyRefundCallback(context.Background(), raw, h); err != nil {
		t.Errorf("wechat VerifyRefundCallback valid failed: %v", err)
	}
}

func TestRedeemTokenSignVerify(t *testing.T) {
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	svc := &Service{
		clk:  clock.Fixed{T: now},
		opts: Options{TokenSecret: "token-secret"},
	}
	exp := now.Add(10 * time.Minute)
	token, err := svc.signRedeemToken("B1", exp)
	if err != nil {
		t.Fatalf("signRedeemToken: %v", err)
	}
	if !looksLikeRedeemToken(token) {
		t.Errorf("token should look like token")
	}
	id, err := svc.verifyRedeemToken(token)
	if err != nil || id != "B1" {
		t.Fatalf("verifyRedeemToken = (%q,%v)", id, err)
	}
	// 篡改签名
	parts := strings.Split(token, ".")
	bad := parts[0] + "." + strings.Repeat("0", len(parts[1]))
	if _, err := svc.verifyRedeemToken(bad); err == nil {
		t.Errorf("tampered token should fail")
	}
	if _, err := svc.verifyRedeemToken("abc"); err == nil {
		t.Errorf("malformed token should fail")
	}
	// 篡改负载
	raw, _ := json.Marshal(redeemTokenPayload{BookingID: "B2", ExpiresAt: exp.Unix()})
	forgedPayload := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := svc.verifyRedeemToken(forgedPayload + "." + parts[1]); err == nil {
		t.Errorf("forged payload token should fail")
	}
	// 过期
	svcExpired := &Service{clk: clock.Fixed{T: exp}, opts: Options{TokenSecret: "token-secret"}}
	if _, err := svcExpired.verifyRedeemToken(token); err == nil {
		t.Errorf("expired token should fail")
	} else if ae := errorCodeOf(err); ae != "GONE" {
		t.Errorf("expired token code=%q, want GONE", ae)
	}
	if looksLikeRedeemToken("BK123") {
		t.Errorf("plain booking no should not look like token")
	}
}

func TestDTOAndRuleHelpers(t *testing.T) {
	b := Booking{
		ID: "B1", BookingNo: "BK1", MerchantID: "M1", UserID: "U1", SessionID: "S1",
		Status: BookingStatusConfirmed, PartySize: 2, TotalAmountFen: 10000, DepositFen: 2000,
		RefundedAmountFen: 500, RuleSnapshotJSON: strPtr(`{"deposit_ratio_bp":2000,"cancel_cutoff_hours":0,"refund_policy_text":"a","missed_policy_text":"b","rule_version":"v1"}`),
	}
	dto := BookingDTO(b, []BookingItem{{ID: "I1", BookingID: "B1", SessionMenuItemID: "MI1", DishNameSnapshot: "菜", Qty: 2, UnitPriceFen: 5000, AmountFen: 10000}})
	if dto.PayableAmountFen != 8000 || dto.RuleSnapshot == nil || *dto.DepositAmountFen != 2000 ||
		*dto.ItemsAmountFen != 10000 || *dto.RefundedAmountFen != 500 || len(*dto.Items) != 1 {
		t.Errorf("BookingDTO unexpected: %+v", dto)
	}
	if dto.Items != nil && (*dto.Items)[0].Name != "菜" {
		t.Errorf("BookingItemDTO name wrong")
	}
	noRule := BookingDTO(Booking{ID: "B2", BookingNo: "BK2", TotalAmountFen: 100, DepositFen: 200}, nil)
	if noRule.RuleSnapshot != nil || noRule.PayableAmountFen != 0 || noRule.Items != nil {
		t.Errorf("BookingDTO edge unexpected: %+v", noRule)
	}

	r := RefundDTO(Refund{ID: "R1", BookingID: "B1", PaymentID: "P1", AmountFen: 100, Status: RefundStatusSuccess})
	if r.Status != "succeeded" {
		t.Errorf("RefundDTO success status=%q want succeeded", r.Status)
	}
	if RefundDTO(Refund{Status: RefundStatusPending}).Status != "pending" {
		t.Errorf("RefundDTO pending status wrong")
	}

	cases := map[string]string{
		OutboxStatusPending:   "pending",
		OutboxStatusRunning:   "processing",
		OutboxStatusSucceeded: "done",
		OutboxStatusDead:      "dead",
	}
	for dbStatus, apiStatus := range cases {
		if got := OutboxTaskDTO(OutboxTask{ID: "O1", TaskType: "refund.execute", Status: dbStatus, IdempotencyKey: "k"}).Status; string(got) != apiStatus {
			t.Errorf("OutboxTaskDTO(%s).Status=%q want %q", dbStatus, got, apiStatus)
		}
	}
	rc := ReconcileCaseDTO(ReconcileCase{ID: "C1", Type: ReconcileLateCallback, Provider: "mock", Status: ReconcileStatusOpen})
	if string(rc.Type) != "late_callback" || rc.Provider == nil || *rc.Provider != "mock" {
		t.Errorf("ReconcileCaseDTO unexpected: %+v", rc)
	}

	pd := PaymentDTO(Payment{ID: "P1", BookingID: "B1", Provider: ProviderMock, AmountFen: 500, Status: PaymentStatusPending, ParamsJSON: strPtr(`{"k":"v"}`)}, true)
	if pd.Params == nil || (*pd.Params)["k"] != "v" {
		t.Errorf("PaymentDTO params missing: %+v", pd.Params)
	}
	pd2 := PaymentDTO(Payment{ID: "P1", BookingID: "B1", Provider: ProviderMock, AmountFen: 500, Status: PaymentStatusPaid}, false)
	if pd2.Params != nil {
		t.Errorf("PaymentDTO includeParams=false should omit params")
	}
}

func TestCustomerCancelRefundEligible(t *testing.T) {
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	start := now.Add(24 * time.Hour)
	mk := func(rule RuleSnapshot) *Booking {
		raw, _ := json.Marshal(rule)
		return &Booking{RuleSnapshotJSON: strPtr(string(raw)), SessionStartAtSnapshot: &start}
	}
	svc := &Service{clk: clock.Fixed{T: now}}
	// 默认不设截止线：开席前可退
	if !svc.customerCancelRefundEligible(mk(DefaultRuleSnapshot()), start.Add(-time.Minute)) {
		t.Errorf("before start with no cutoff should be eligible")
	}
	// 开席时刻及之后不可退
	if svc.customerCancelRefundEligible(mk(DefaultRuleSnapshot()), start) {
		t.Errorf("at start should not be eligible")
	}
	if svc.customerCancelRefundEligible(mk(DefaultRuleSnapshot()), start.Add(time.Minute)) {
		t.Errorf("after start should not be eligible")
	}
	// 配置 2 小时截止线：截止前可退，截止后不可退
	rule := DefaultRuleSnapshot()
	rule.CancelCutoffHours = 2
	b := mk(rule)
	deadline := start.Add(-2 * time.Hour)
	if !svc.customerCancelRefundEligible(b, deadline.Add(-time.Second)) {
		t.Errorf("before cutoff should be eligible")
	}
	if !svc.customerCancelRefundEligible(b, deadline) {
		t.Errorf("at cutoff should be eligible (now.After deadline false)")
	}
	if svc.customerCancelRefundEligible(b, deadline.Add(time.Second)) {
		t.Errorf("after cutoff should not be eligible")
	}
	// 无快照开席时间视为可退
	if !svc.customerCancelRefundEligible(&Booking{}, now) {
		t.Errorf("missing start snapshot should default eligible")
	}
}

func errorCodeOf(err error) string {
	if ae := apperr.From(err); ae != nil {
		return ae.Code
	}
	return ""
}
