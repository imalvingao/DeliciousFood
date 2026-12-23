package integration

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
)

func t10AuditCountForBooking(t *testing.T, gdb *gorm.DB, action, targetID string) int64 {
	t.Helper()
	return int64(t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM audit_log WHERE action = ? AND target_id = ?", action, targetID))
}

func t10SeedNoPermStaff(t *testing.T, e *t10Env) string {
	t.Helper()
	const token = "TEST_T10_TOK_NOPERM"
	userID := t05ID(61)
	mustExec(t, e.gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', 'TEST_无核销权限员工', ?, ?)`, userID, t09Fixed, t09Fixed)
	mustExec(t, e.gdb,
		`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
		t05ID(71), userID, authz.RoleMerchantStaff, authz.ScopeMerchant, e.f.merchantID, `["session.edit"]`, e.f.adminID, t09Fixed, t09Fixed, t09Fixed)
	t05IssueToken(t, e.gdb, userID, token, "merchant")
	return token
}

func t10SeedOtherMerchantOwner(t *testing.T, e *t10Env) string {
	t.Helper()
	const token = "TEST_T10_TOK_OWNER2"
	userID := t05ID(41)
	mustExec(t, e.gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', 'TEST_商户二老板', ?, ?)`, userID, t09Fixed, t09Fixed)
	mustExec(t, e.gdb,
		`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
		t05ID(51), userID, authz.RoleMerchantOwner, authz.ScopeMerchant, e.f.merchant2, `["session.edit","trade.redeem","content.publish"]`, e.f.adminID, t09Fixed, t09Fixed, t09Fixed)
	t05IssueToken(t, e.gdb, userID, token, "merchant")
	return token
}

// TestT10PaidImmediateQrAndConfirmRedeemFlow 覆盖“支付成功立即出码 → 扫码查询 → 登录/权限确认 → 显式确认接单并核销”闭环：
// paid 订单可立即生成 HTTPS 落地页二维码；查询只返回 requires_order_confirm，不静默接单；
// 未携带 confirm_order 的核销被拒绝且订单保持 paid；显式 confirm_order=true 时同事务 paid→confirmed→redeemed 并各记一条审计；
// 重复核销仅一次成功；错商户 404、无权限 403、客户 403；按订单号确认核销路径同样原子生效。
func TestT10PaidImmediateQrAndConfirmRedeemFlow(t *testing.T) {
	e := t10Setup(t)
	const landingBase = "  https://df.example.com/  "
	e.f.router = t10RouterWithLanding(t, e.gdb, e.clk, payment.ProviderMock, payment.WechatConfig{}, landingBase)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]

	pub := e.newSession(t, 3800, 5, 3)
	book := e.createAndPay(t, pub, 2, "TEST_T10_IMMEDIATE_QR")
	bid := book.Booking.ID
	bno := book.Booking.BookingNo

	// 支付成功即出码：不等待商户确认，qr_payload 为 HTTPS 核销确认页并携带 URL 编码凭证。
	w := f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "paid 立即生成核销凭证")
	tok := t09Decode[t10RedeemTokenResp](t, w, "paid 立即生成核销凭证")
	if tok.RedeemToken == "" {
		t.Fatalf("paid 生成核销凭证为空: %+v", tok)
	}
	wantPayload := "https://df.example.com/pages/merchant/redeem-confirm/index?code=" + url.QueryEscape(tok.RedeemToken)
	if tok.QrPayload == nil || *tok.QrPayload != wantPayload {
		t.Fatalf("paid qr_payload=%v want=%s", tok.QrPayload, wantPayload)
	}
	t10EqualTime(t, "paid 凭证过期时间", &tok.ExpiresAt, t09Fixed.Add(10*time.Minute))
	t09Equal(t, "出码后订单仍为 paid（不自动确认）", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "paid")

	// 商户查询：仅核对，不自动接单。
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "paid 扫码查询")
	lookup := t09Decode[t10LookupResp](t, w, "paid 扫码查询")
	t09Equal(t, "paid 查询 can_redeem", lookup.CanRedeem, false)
	if lookup.RequiresOrderConfirm == nil || !*lookup.RequiresOrderConfirm {
		t.Fatalf("paid 查询 requires_order_confirm 应为 true: %+v", lookup)
	}
	if lookup.Reason == nil || !strings.Contains(*lookup.Reason, "待商户确认接单") {
		t.Fatalf("paid 查询 reason 异常: %v", lookup.Reason)
	}
	t09Equal(t, "paid 查询 booking.status", lookup.Booking.Status, "paid")
	t09Equal(t, "paid 查询 booking.booking_no", lookup.Booking.BookingNo, bno)
	t09Equal(t, "查询后订单仍为 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "paid")
	t09Equal(t, "查询不写 booking.confirm 审计", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(0))

	// 按订单号查询同样保留 paid 语义。
	w = f.do(t, "GET", "/v1/merchant/redemptions/lookup?code="+url.QueryEscape(bno), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "paid 订单号查询")
	lookupNo := t09Decode[t10LookupResp](t, w, "paid 订单号查询")
	t09Equal(t, "paid 订单号查询 can_redeem", lookupNo.CanRedeem, false)
	if lookupNo.RequiresOrderConfirm == nil || !*lookupNo.RequiresOrderConfirm {
		t.Fatalf("paid 订单号查询 requires_order_confirm 应为 true: %+v", lookupNo)
	}

	// 错商户：404 不泄露；无 trade.redeem 权限：403；顾客：403。
	otherOwner := t10SeedOtherMerchantOwner(t, e)
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), otherOwner, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "错商户查询")
	w = f.do(t, "POST", "/v1/merchant/redemptions", otherOwner, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "错商户核销")
	noPerm := t10SeedNoPermStaff(t, e)
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), noPerm, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无核销权限查询")
	w = f.do(t, "POST", "/v1/merchant/redemptions", noPerm, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无核销权限核销")
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), cust, "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客查询核销")
	w = f.do(t, "POST", "/v1/merchant/redemptions", cust, `{"redeem_token":`+jsonString(tok.RedeemToken)+`}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客核销")
	t09Equal(t, "越权尝试后订单仍为 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "paid")

	// 非法码：不存在订单号 404、非法签名凭证 400，均不泄露订单信息。
	w = f.do(t, "GET", "/v1/merchant/redemptions/lookup?code=TEST_NOT_EXISTS_CODE", staff, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在订单号查询")
	w = f.do(t, "GET", "/v1/merchant/redemptions/lookup?code=abc.def", staff, "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法签名凭证查询")

	// paid 不携带 confirm_order / 显式 false → 409，不得静默接单或核销。
	for _, body := range []string{
		`{"redeem_token":` + jsonString(tok.RedeemToken) + `}`,
		`{"redeem_token":` + jsonString(tok.RedeemToken) + `,"confirm_order":false}`,
	} {
		w = f.do(t, "POST", "/v1/merchant/redemptions", staff, body, nil)
		msg, _ := t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "paid 未显式确认核销")
		if !strings.Contains(msg, "待接单") || !strings.Contains(msg, "确认接单") {
			t.Errorf("paid 未确认核销提示异常: %q", msg)
		}
	}
	t09Equal(t, "未确认核销后订单仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "paid")
	if t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bid) != nil {
		t.Errorf("未确认核销不应写 confirmed_at")
	}
	t09Equal(t, "未确认核销无核销记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 0)
	t09Equal(t, "未确认核销无 booking.confirm 审计", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(0))
	t09Equal(t, "未确认核销无 booking.redeem 审计", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(0))

	// 显式确认接单并核销：同一事务 paid→confirmed→redeemed。
	confirmBody := `{"redeem_token":` + jsonString(tok.RedeemToken) + `,"confirm_order":true}`
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, confirmBody, nil)
	t09ExpectOK(t, w, http.StatusOK, "paid 显式确认核销")
	red := t09Decode[t10RedeemResp](t, w, "paid 显式确认核销")
	t09Equal(t, "确认核销后订单状态", red.Booking.Status, "redeemed")
	t09Equal(t, "确认核销记录 booking_id", red.Redemption.BookingID, bid)
	t09Equal(t, "确认核销人", red.Redemption.RedeemedBy, f.staffID)
	if red.Booking.RedeemedAt == nil {
		t.Errorf("确认核销后 redeemed_at 为空")
	}
	t09Equal(t, "DB 核销 method", t09QueryStr(t, gdb, "SELECT method AS v FROM redemption WHERE booking_id = ?", bid), payment.RedeemMethodMerchantScan)
	t10EqualTime(t, "DB confirmed_at", t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bid), t09Fixed)
	t10EqualTime(t, "DB redeemed_at", t10QueryNullTime(t, gdb, "SELECT redeemed_at AS v FROM booking WHERE id = ?", bid), t09Fixed)
	t10EqualTime(t, "DB paid_at 保持", t10QueryNullTime(t, gdb, "SELECT paid_at AS v FROM booking WHERE id = ?", bid), t09Fixed)
	t09Equal(t, "booking.confirm 审计数", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(1))
	t09Equal(t, "booking.redeem 审计数", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(1))
	confirmAudit := t09QueryStr(t, gdb, "SELECT CAST(after_json AS CHAR) AS v FROM audit_log WHERE action = ? AND target_id = ?", "booking.confirm", bid)
	t10RequireContains(t, "booking.confirm 审计 after_json", confirmAudit, "redeem_confirm")
	t10RequireContains(t, "核销后支付单仍为 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM payment WHERE id = ?", book.Payment.PaymentID), "paid")

	// 重复/并发语义：再次提交同凭证 → 409 ALREADY_REDEEMED，不新增核销与审计。
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, confirmBody, nil)
	t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "重复确认核销")
	t09Equal(t, "重复后核销记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 1)
	t09Equal(t, "重复后 booking.confirm 审计仍为 1", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(1))
	t09Equal(t, "重复后 booking.redeem 审计仍为 1", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(1))

	// 核销后：再出码 410；查询返回已核销且不可再核销；详情含核销记录。
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
	t09ExpectErr(t, w, http.StatusGone, "GONE", "已核销再出码")
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "已核销查询")
	lookupRedeemed := t09Decode[t10LookupResp](t, w, "已核销查询")
	t09Equal(t, "已核销 can_redeem", lookupRedeemed.CanRedeem, false)
	if lookupRedeemed.RequiresOrderConfirm != nil && *lookupRedeemed.RequiresOrderConfirm {
		t.Errorf("已核销不应要求再确认接单: %+v", lookupRedeemed)
	}
	if lookupRedeemed.Reason == nil || !strings.Contains(*lookupRedeemed.Reason, "已核销") {
		t.Errorf("已核销 reason 异常: %v", lookupRedeemed.Reason)
	}
	w = f.do(t, "GET", "/v1/bookings/"+bid, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "核销后顾客详情")
	det := t09Decode[t10Detail](t, w, "核销后顾客详情")
	t09Equal(t, "详情状态", det.Booking.Status, "redeemed")
	if det.Redemption == nil || det.Redemption.BookingID != bid {
		t.Errorf("详情核销记录异常: %+v", det.Redemption)
	}

	// 备用路径：paid 订单按 booking_no + confirm_order=true 原子确认接单并核销（staff_confirm）；
	// 按订单 ID 的人工核销接口不自动确认 paid。
	pub2 := e.newSession(t, 4200, 5, 3)
	book2 := e.createAndPay(t, pub2, 1, "TEST_T10_PAID_BOOKING_NO")
	bid2 := book2.Booking.ID
	w = f.do(t, "POST", "/v1/bookings/"+bid2+"/redeem", staff, `{"code":"TEST_MANUAL"}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "paid 按订单 ID 核销不自动确认")
	t09Equal(t, "paid 按 ID 核销后仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid2), "paid")
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"booking_no":`+jsonString(book2.Booking.BookingNo)+`,"confirm_order":true}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "paid 订单号显式确认核销")
	red2 := t09Decode[t10RedeemResp](t, w, "paid 订单号显式确认核销")
	t09Equal(t, "订单号确认核销后状态", red2.Booking.Status, "redeemed")
	t09Equal(t, "订单号确认核销 method", t09QueryStr(t, gdb, "SELECT method AS v FROM redemption WHERE booking_id = ?", bid2), payment.RedeemMethodStaffConfirm)
	t10EqualTime(t, "订单号确认核销 confirmed_at", t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bid2), t09Fixed)
	t09Equal(t, "订单号路径 booking.confirm 审计数", t10AuditCountForBooking(t, gdb, "booking.confirm", bid2), int64(1))
	t09Equal(t, "订单号路径 booking.redeem 审计数", t10AuditCountForBooking(t, gdb, "booking.redeem", bid2), int64(1))
}

// TestT10RedeemTokenExpiryAndInvalid 覆盖凭证 10 分钟 TTL、过期后查询/核销 410 且不改变订单，
// 以及重新出码可用；同时验证确认凭证算法仍为 HMAC 签名。
func TestT10RedeemTokenExpiryAndInvalid(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]

	pub := e.newSession(t, 3500, 4, 3)
	book := e.createAndPay(t, pub, 1, "TEST_T10_TOKEN_EXPIRY")
	bid := book.Booking.ID

	w := f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "生成首张凭证")
	tok := t09Decode[t10RedeemTokenResp](t, w, "生成首张凭证")
	if !strings.Contains(tok.RedeemToken, ".") {
		t.Fatalf("核销凭证格式异常: %q", tok.RedeemToken)
	}
	t10EqualTime(t, "凭证过期时间=+10m", &tok.ExpiresAt, t09Fixed.Add(10*time.Minute))

	// TTL 保持 10 分钟：到期边界即失效。
	e.clk.Advance(10 * time.Minute)
	w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
	msg, _ := t09ExpectErr(t, w, http.StatusGone, "GONE", "过期凭证查询")
	t10RequireContains(t, "过期查询提示", msg, "过期")
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
	msg, _ = t09ExpectErr(t, w, http.StatusGone, "GONE", "过期凭证核销")
	t10RequireContains(t, "过期核销提示", msg, "过期")
	// 过期核销后订单仍 paid
	t09Equal(t, "过期核销后订单仍 paid", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "paid")
	t09Equal(t, "过期核销无核销记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 0)
	t09Equal(t, "过期核销无 booking.confirm 审计", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(0))
	t09Equal(t, "过期核销无 booking.redeem 审计", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(0))

	// 过期后重新出码：过期时间基于当前时钟，新码可查询并显式确认核销。
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "过期后重新生成凭证")
	fresh := t09Decode[t10RedeemTokenResp](t, w, "过期后重新生成凭证")
	if fresh.RedeemToken == tok.RedeemToken {
		t.Errorf("重新生成的凭证不应与旧凭证相同")
	}
	t10EqualTime(t, "新凭证过期时间", &fresh.ExpiresAt, t09Fixed.Add(20*time.Minute))
	w = f.do(t, "GET", t10LookupTokenPath(fresh.RedeemToken), staff, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "新凭证查询")
	freshLookup := t09Decode[t10LookupResp](t, w, "新凭证查询")
	t09Equal(t, "新凭证 can_redeem", freshLookup.CanRedeem, false)
	if freshLookup.RequiresOrderConfirm == nil || !*freshLookup.RequiresOrderConfirm {
		t.Fatalf("新凭证应要求确认接单: %+v", freshLookup)
	}
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(fresh.RedeemToken)+`,"confirm_order":true}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "新凭证确认核销")
	t09Equal(t, "新凭证核销后状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "redeemed")
}

// TestT10RedeemBlockedStatuses 覆盖未支付/退款中/已退款/已取消/已过期/爽约关闭/已核销状态：
// 不可核销、不可出码、核销被拒绝且订单状态不变；已核销出码 410 GONE。
func TestT10RedeemBlockedStatuses(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]

	cases := []struct {
		status string
		reason string
		audit  bool
		keySfx string
	}{
		{payment.BookingStatusPendingPayment, "未支付", true, "PENDING"},
		{payment.BookingStatusRefundPending, "退款中", true, "REFUND_PENDING"},
		{payment.BookingStatusRefunded, "已退款", true, "REFUNDED"},
		{payment.BookingStatusCancelled, "已取消", true, "CANCELLED"},
		{payment.BookingStatusExpired, "已过期", true, "EXPIRED"},
		{payment.BookingStatusClosedNoShow, "爽约", true, "NO_SHOW"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.status, func(t *testing.T) {
			pub := e.newSession(t, 3600, 4, 3)
			book := e.createAndPay(t, pub, 1, "TEST_T10_BLOCK_"+tc.keySfx)
			bid := book.Booking.ID
			w := f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
			t09ExpectOK(t, w, http.StatusOK, "变更状态前生成凭证")
			tok := t09Decode[t10RedeemTokenResp](t, w, "变更状态前生成凭证")
			mustExec(t, gdb, "UPDATE booking SET status = ? WHERE id = ?", tc.status, bid)

			w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
			t09ExpectOK(t, w, http.StatusOK, "阻塞状态查询")
			lookup := t09Decode[t10LookupResp](t, w, "阻塞状态查询")
			t09Equal(t, tc.status+" can_redeem", lookup.CanRedeem, false)
			if lookup.RequiresOrderConfirm != nil && *lookup.RequiresOrderConfirm {
				t.Errorf("%s 不应返回 requires_order_confirm=true: %+v", tc.status, lookup)
			}
			if lookup.Reason == nil || !strings.Contains(*lookup.Reason, tc.reason) {
				t.Errorf("%s 查询 reason=%v 应包含 %q", tc.status, lookup.Reason, tc.reason)
			}
			t09Equal(t, tc.status+" 查询 booking.status", lookup.Booking.Status, tc.status)

			w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
			t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", tc.status+" 生成凭证")
			w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
			msg, _ := t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", tc.status+" 核销")
			if !strings.Contains(msg, tc.reason) {
				t.Errorf("%s 核销拒绝提示=%q 应包含 %q", tc.status, msg, tc.reason)
			}
			t09Equal(t, tc.status+" 核销后状态不变", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), tc.status)
			t09Equal(t, tc.status+" 无核销记录", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 0)
			if tc.audit {
				t09Equal(t, tc.status+" 无 booking.confirm 审计", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(0))
				t09Equal(t, tc.status+" 无 booking.redeem 审计", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(0))
			}
		})
	}

	// 已核销：出码 410 GONE，查询/核销均提示已核销，不产生新记录。
	t.Run("redeemed", func(t *testing.T) {
		pub := e.newSession(t, 3600, 4, 3)
		book := e.createAndPay(t, pub, 1, "TEST_T10_BLOCK_REDEEMED")
		bid := book.Booking.ID
		w := f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
		t09ExpectOK(t, w, http.StatusOK, "核销前生成凭证")
		tok := t09Decode[t10RedeemTokenResp](t, w, "核销前生成凭证")
		w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
		t09ExpectOK(t, w, http.StatusOK, "先完成一次确认核销")

		w = f.do(t, "GET", t10LookupTokenPath(tok.RedeemToken), staff, "", nil)
		t09ExpectOK(t, w, http.StatusOK, "已核销查询")
		lookup := t09Decode[t10LookupResp](t, w, "已核销查询")
		t09Equal(t, "已核销 can_redeem", lookup.CanRedeem, false)
		if lookup.Reason == nil || !strings.Contains(*lookup.Reason, "已核销") {
			t.Errorf("已核销 reason=%v", lookup.Reason)
		}
		w = f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
		t09ExpectErr(t, w, http.StatusGone, "GONE", "已核销出码")
		w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`,"confirm_order":true}`, nil)
		t09ExpectErr(t, w, http.StatusConflict, "ALREADY_REDEEMED", "已核销重复核销")
		t09Equal(t, "已核销记录数仍为 1", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 1)
		t09Equal(t, "已核销 booking.confirm 审计仍为 1", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(1))
		t09Equal(t, "已核销 booking.redeem 审计仍为 1", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(1))
	})
}

// TestT10PaidConcurrentConfirmRedeemOnce 覆盖 paid 订单多个并发显式确认核销请求仅一个成功，
// 且 booking.confirm 与 booking.redeem 审计均只记录一次。
func TestT10PaidConcurrentConfirmRedeemOnce(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]

	pub := e.newSession(t, 3800, 5, 5)
	book := e.createAndPay(t, pub, 1, "TEST_T10_PAID_CONCURRENT")
	bid := book.Booking.ID
	w := f.do(t, "POST", "/v1/bookings/"+bid+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "并发前生成凭证")
	tok := t09Decode[t10RedeemTokenResp](t, w, "并发前生成凭证")
	body := `{"redeem_token":` + jsonString(tok.RedeemToken) + `,"confirm_order":true}`

	results := t10RunConcurrent(8, func(i int) *httptest.ResponseRecorder {
		return t10Do(f.router, "POST", "/v1/merchant/redemptions", staff, body, nil)
	})
	okCount, conflictCount := 0, 0
	for i, r := range results {
		switch r.status {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			if r.code != "ALREADY_REDEEMED" {
				t.Errorf("并发确认核销[%d] code=%q want ALREADY_REDEEMED body=%s", i, r.code, r.body)
			}
			conflictCount++
		default:
			t.Errorf("并发确认核销[%d] 意外状态 %d body=%s", i, r.status, r.body)
		}
	}
	t09Equal(t, "并发确认核销成功数", okCount, 1)
	t09Equal(t, "并发确认核销冲突数", conflictCount, 7)
	t09Equal(t, "并发确认核销后订单状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "redeemed")
	t09Equal(t, "并发确认核销后核销记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bid), 1)
	t09Equal(t, "并发确认核销 booking.confirm 审计数", t10AuditCountForBooking(t, gdb, "booking.confirm", bid), int64(1))
	t09Equal(t, "并发确认核销 booking.redeem 审计数", t10AuditCountForBooking(t, gdb, "booking.redeem", bid), int64(1))
	t10EqualTime(t, "并发确认核销 confirmed_at", t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bid), t09Fixed)
	t10EqualTime(t, "并发确认核销 redeemed_at", t10QueryNullTime(t, gdb, "SELECT redeemed_at AS v FROM booking WHERE id = ?", bid), t09Fixed)
}
