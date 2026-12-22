package integration

import (
	"net/http"
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// TestT10TrialNoPaymentAndFeatureFlags 覆盖无款试预约：
//   - trade.payment=false + booking.trial_no_payment=true 时，POST /v1/bookings 跳过订金、无支付单、直接 confirmed；
//   - 仍按库存/时段预占，取消后释放且无退款；
//   - 关闭 booking.trial_no_payment 后，trade.payment=false 时下单被 FeatureGuard 拒绝 403 FEATURE_DISABLED。
func TestT10TrialNoPaymentAndFeatureFlags(t *testing.T) {
	e := t10Setup(t)
	f := e.f
	gdb := e.gdb
	cust := f.tokens["customer"]

	pub := e.newSession(t, 3800, 5, 5)
	if w := f.t05PutFlag(t, "global", "", featureflag.TradePayment, false, "TEST_关闭支付"); w.Code != http.StatusOK {
		t.Fatalf("关闭 trade.payment status=%d body=%s", w.Code, w.Body.String())
	}
	if w := f.t05PutFlag(t, "global", "", featureflag.BookingTrialNoPayment, true, "TEST_开启无款试预约"); w.Code != http.StatusOK {
		t.Fatalf("开启 booking.trial_no_payment status=%d body=%s", w.Code, w.Body.String())
	}

	body := t10BookingBody(pub.ID, pub.Slots[0].ID, pub.Items[0].ID, 2, 3)
	w := e.postBooking(t, "TEST_T10_TRIAL_1", body)
	t09ExpectOK(t, w, http.StatusCreated, "无款试预约下单")
	resp := t09Decode[t10CreateResp](t, w, "无款试预约下单")
	b := resp.Booking
	bid := b.ID
	t09Equal(t, "试预约订单状态", b.Status, payment.BookingStatusConfirmed)
	t09Equal(t, "试预约订金=0", t10DerefInt(b.DepositAmountFen), 0)
	t09Equal(t, "试预约菜品总额", t10DerefInt(b.ItemsAmountFen), 7600)
	t09Equal(t, "试预约应付=总额", b.PayableAmountFen, 7600)
	if b.ExpiresAt != nil {
		t.Errorf("试预约不应设置支付截止时间: %v", b.ExpiresAt)
	}
	t09Equal(t, "试预约响应无支付单 id", resp.Payment.PaymentID, "")
	t09Equal(t, "试预约响应无支付金额", resp.Payment.AmountFen, 0)
	t09Equal(t, "试预约响应无渠道", resp.Payment.Provider, "")

	t09Equal(t, "DB 试预约状态", t09QueryStr(t, gdb, "SELECT status AS v FROM booking WHERE id = ?", bid), "confirmed")
	t09Equal(t, "DB 试预约 deposit_fen", t09QueryInt(t, gdb, "SELECT deposit_fen AS v FROM booking WHERE id = ?", bid), 0)
	if t10QueryNullTime(t, gdb, "SELECT confirmed_at AS v FROM booking WHERE id = ?", bid) == nil {
		t.Errorf("试预约 confirmed_at 为空")
	}
	if t10QueryNullTime(t, gdb, "SELECT expires_at AS v FROM booking WHERE id = ?", bid) != nil {
		t.Errorf("试预约 expires_at 应为空")
	}
	t10AssertPaymentCount(t, gdb, bid, 0)
	t09Equal(t, "试预约无 outbox 任务", t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM outbox_task"), 0)
	t09Equal(t, "试预约预占库存", t10ItemSoldQty(t, gdb, pub.Items[0].ID), 2)
	t09Equal(t, "试预约预占时段", t10SlotReservedQty(t, gdb, pub.Slots[0].ID), 1)

	w = f.do(t, "GET", "/v1/bookings/"+bid, cust, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "试预约详情")
	det := t09Decode[t10Detail](t, w, "试预约详情")
	t09Equal(t, "试预约详情状态", det.Booking.Status, "confirmed")
	if det.Payment != nil {
		t.Errorf("试预约详情不应有支付单: %+v", det.Payment)
	}
	if len(det.Refunds) != 0 {
		t.Errorf("试预约不应有退款: %+v", det.Refunds)
	}
	t09Equal(t, "试预约详情规则快照存在", det.Booking.RuleSnapshot != nil, true)

	// 取消试预约：无退款，释放库存/时段
	w = f.do(t, "POST", "/v1/bookings/"+bid+"/cancel", cust, `{"reason":"TEST_取消试预约"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "取消试预约")
	cr := t09Decode[t10CancelResp](t, w, "取消试预约")
	t09Equal(t, "取消试预约状态", cr.Booking.Status, "cancelled")
	if cr.Refund != nil {
		t.Errorf("试预约取消不应有退款: %+v", cr.Refund)
	}
	t10AssertNoRefund(t, gdb, bid)
	t09Equal(t, "试预约取消释放库存", t10ItemSoldQty(t, gdb, pub.Items[0].ID), 0)
	t09Equal(t, "试预约取消释放时段", t10SlotReservedQty(t, gdb, pub.Slots[0].ID), 0)

	// 关闭无款试预约：trade.payment=false → 403 FEATURE_DISABLED
	if w := f.t05PutFlag(t, "global", "", featureflag.BookingTrialNoPayment, false, "TEST_关闭无款试预约"); w.Code != http.StatusOK {
		t.Fatalf("关闭 booking.trial_no_payment status=%d body=%s", w.Code, w.Body.String())
	}
	before := t10BookingCount(t, gdb)
	w = e.postBooking(t, "TEST_T10_TRIAL_DENIED", body)
	_, detErr := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "关闭试预约后下单")
	t09Equal(t, "拒绝 feature_key", detErr["feature_key"], featureflag.TradePayment)
	t09Equal(t, "拒绝后订单数不变", t10BookingCount(t, gdb), before)
	t09Equal(t, "拒绝后库存不变", t10ItemSoldQty(t, gdb, pub.Items[0].ID), 0)
}
