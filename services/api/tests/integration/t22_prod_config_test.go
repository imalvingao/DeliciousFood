package integration

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// TestT22EmergencyDisableKeepsExistingBookings 验证 T22 验收要求（AC-16 紧急关闭）：
// 平台紧急关闭 trade.payment 与 content.publish 后：
//   - 新建下单被 403 FEATURE_DISABLED 拦截（开关确实生效）；
//   - 已有订单的查询（顾客/商户/平台）、取消、商户退款、核销全部不受影响，且业务结果正确；
//   - content.publish 关闭后已有内容查询仍放行，新建发布被拦截。
func TestT22EmergencyDisableKeepsExistingBookings(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]
	staff := f.tokens["staff"]
	owner := f.tokens["owner"]
	admin := f.tokens["admin"]

	// 关闭开关前准备 4 个可预订场次与 3 笔已支付订单（覆盖取消/退款/核销），以及 1 个用于验证新下单被拒的场次。
	pubCancel := e.newSession(t, 3800, 5, 5)
	pubRefund := e.newSession(t, 3800, 5, 5)
	pubRedeem := e.newSession(t, 3800, 5, 5)
	pubNew := e.newSession(t, 3800, 5, 5)

	bCancel := e.createAndPay(t, pubCancel, 1, "TEST_T22_CANCEL_BOOK")
	bRefund := e.createAndPay(t, pubRefund, 1, "TEST_T22_REFUND_BOOK")
	bRedeem := e.createAndPay(t, pubRedeem, 1, "TEST_T22_REDEEM_BOOK")

	// 核销前先完成商户确认（与 T10 标准链路一致）。
	w := f.do(t, "POST", "/v1/merchant/orders/"+bRedeem.Booking.ID+"/confirm", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭开关前确认待核销订单")

	// 紧急关闭（kill）trade.payment / content.publish（平台级最高优先级开关）。
	killInfo := make(map[string]t05FlagResp, 2)
	for _, key := range []string{featureflag.TradePayment, featureflag.ContentPublish} {
		w := f.do(t, "POST", "/v1/admin/feature-flags/kill", admin,
			fmt.Sprintf(`{"feature_key":%q,"reason":"TEST_T22_紧急关闭"}`, key), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("POST /v1/admin/feature-flags/kill %s status=%d body=%s", key, w.Code, w.Body.String())
		}
		flag := t05DecodeFlag(t, w)
		if flag.FeatureKey != key || flag.ScopeType != "global" {
			t.Fatalf("紧急关闭 %s 响应异常: %+v", key, flag)
		}
		if killed := t09QueryInt(t, gdb, "SELECT killed AS v FROM feature_flag WHERE scope_type = 'platform' AND scope_id = '' AND feature_key = ?", key); killed != 1 {
			t.Fatalf("紧急关闭 %s 后误未写入 killed=1: got %d", key, killed)
		}
		killInfo[key] = flag
	}

	// ---- (a) 开关确实生效：新下单 / 新发布被 403 FEATURE_DISABLED 拦截 ----
	w = e.postBooking(t, "TEST_T22_NEW_BOOK_DENIED", t10BookingBody(pubNew.ID, pubNew.Slots[0].ID, pubNew.Items[0].ID, 1, 2))
	_, details := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "关闭 trade.payment 后新建下单")
	if details["feature_key"] != featureflag.TradePayment {
		t.Fatalf("新下单被拒 feature_key=%v，期望 %s", details["feature_key"], featureflag.TradePayment)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks", cust, `{}`, nil)
	_, details = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "关闭 content.publish 后新建发布")
	if details["feature_key"] != featureflag.ContentPublish {
		t.Fatalf("新发布被拒 feature_key=%v，期望 %s", details["feature_key"], featureflag.ContentPublish)
	}

	// ---- (b) 已有订单查询不受影响（顾客详情/列表、商户列表、平台列表）----
	w = f.do(t, "GET", "/v1/bookings/"+bCancel.Booking.ID, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后顾客查询已有订单详情")
	det := t09Decode[t10Detail](t, w, "关闭后顾客查询已有订单详情")
	t09Equal(t, "关闭后查询订单状态", det.Booking.Status, "paid")

	w = f.do(t, "GET", "/v1/bookings", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后顾客查询订单列表")
	page := t09Decode[t09Page[t10Booking]](t, w, "关闭后顾客查询订单列表")
	t09Equal(t, "关闭后顾客订单列表 total", page.Total, 3)

	w = f.do(t, "GET", "/v1/merchant/orders", owner, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后商户查询订单列表")
	mOrders := t09Decode[t09Page[t10Booking]](t, w, "关闭后商户查询订单列表")
	t09Equal(t, "关闭后商户订单列表 total", mOrders.Total, 3)

	w = f.do(t, "GET", "/v1/admin/bookings", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后平台查询订单列表")
	aOrders := t09Decode[t09Page[t10Booking]](t, w, "关闭后平台查询订单列表")
	t09Equal(t, "关闭后平台订单列表 total", aOrders.Total, 3)

	// ---- (c) 已有订单取消：仍走退款流程并由 worker 完成 ----
	w = f.do(t, "POST", "/v1/bookings/"+bCancel.Booking.ID+"/cancel", cust, `{"reason":"TEST_T22_关闭后取消"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后取消已有订单")
	cancelResp := t09Decode[t10CancelResp](t, w, "关闭后取消已有订单")
	t09Equal(t, "关闭后取消订单状态", cancelResp.Booking.Status, "refund_pending")
	if cancelResp.Refund == nil {
		t.Fatalf("关闭后取消应创建退款单")
	}
	t09Equal(t, "关闭后取消退款金额", cancelResp.Refund.AmountFen, 760)
	res := e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("关闭后取消退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "关闭后取消退款最终状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bCancel.Booking.ID), "refunded")
	t09Equal(t, "关闭后取消退款单", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", cancelResp.Refund.ID), "success")

	// ---- (d) 已有订单商户退款：仍可发起并由 worker 完成 ----
	w = f.do(t, "POST", "/v1/bookings/"+bRefund.Booking.ID+"/refund", owner,
		`{"reason":"TEST_T22_关闭后退款"}`,
		map[string]string{"Idempotency-Key": "TEST_T22_REFUND_AFTER_DISABLE"})
	t09ExpectOK(t, w, http.StatusOK, "关闭后商户退款已有订单")
	refundResp := t09Decode[t10RefundResp](t, w, "关闭后商户退款已有订单")
	t09Equal(t, "关闭后退款订单状态", refundResp.Booking.Status, "refund_pending")
	t09Equal(t, "关闭后退款金额", refundResp.Refund.AmountFen, 760)
	res = e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("关闭后退款 outbox 未成功: %+v", res)
	}
	t09Equal(t, "关闭后退款订单最终状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bRefund.Booking.ID), "refunded")
	t09Equal(t, "关闭后退款单最终状态", t09QueryStr(t, gdb, "SELECT status AS v FROM refund WHERE id = ?", refundResp.Refund.ID), "success")

	// ---- (e) 已有已确认订单核销：生成凭证 + 商户扫码核销仍可用 ----
	w = f.do(t, "POST", "/v1/bookings/"+bRedeem.Booking.ID+"/redeem-token", cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后生成核销凭证")
	tok := t09Decode[t10RedeemTokenResp](t, w, "关闭后生成核销凭证")
	if tok.RedeemToken == "" {
		t.Fatalf("关闭后生成核销凭证为空")
	}
	w = f.do(t, "POST", "/v1/merchant/redemptions", staff, `{"redeem_token":`+jsonString(tok.RedeemToken)+`}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "关闭后商户扫码核销")
	redeemResp := t09Decode[t10RedeemResp](t, w, "关闭后商户扫码核销")
	t09Equal(t, "关闭后核销订单状态", redeemResp.Booking.Status, "redeemed")
	t09Equal(t, "关闭后核销记录数", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM redemption WHERE booking_id = ?", bRedeem.Booking.ID), 1)

	// 已核销/已退款订单详情仍可查询。
	for _, id := range []string{bCancel.Booking.ID, bRefund.Booking.ID, bRedeem.Booking.ID} {
		w = f.do(t, "GET", "/v1/bookings/"+id, cust, "", nil)
		t09ExpectOK(t, w, http.StatusOK, "关闭后查询已完成订单详情 "+id)
	}

	// ---- (f) content.publish 关闭后已有内容查询仍放行 ----
	w = f.do(t, "GET", "/v1/distribution-tasks", cust, "", nil)
	t05ExpectNotFeatureDisabled(t, w, "关闭 content.publish 后查询分发任务")
	w = f.do(t, "GET", "/v1/admin/distribution-tasks", admin, "", nil)
	t05ExpectNotFeatureDisabled(t, w, "关闭 content.publish 后平台查询分发任务")

	// ---- (g) 回滚恢复：按 kill 返回的版本回滚，恢复默认启用（killed=false, enabled=true）----
	for _, key := range []string{featureflag.TradePayment, featureflag.ContentPublish} {
		info := killInfo[key]
		w = f.do(t, "POST", "/v1/admin/feature-flags/"+info.ID+"/rollback", admin,
			fmt.Sprintf(`{"version":%d,"reason":"TEST_T22_恢复"}`, info.Version), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("回滚 %s version=%d status=%d body=%s", key, info.Version, w.Code, w.Body.String())
		}
		flag := t05DecodeFlag(t, w)
		if flag.FeatureKey != key || !flag.Enabled || flag.Version != info.Version+1 {
			t.Fatalf("回滚 %s 响应异常: %+v", key, flag)
		}
		if killed := t09QueryInt(t, gdb, "SELECT killed AS v FROM feature_flag WHERE scope_type = 'platform' AND scope_id = '' AND feature_key = ?", key); killed != 0 {
			t.Fatalf("回滚 %s 后 killed 应为 0: got %d", key, killed)
		}
	}
}
