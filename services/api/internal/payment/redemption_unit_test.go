package payment

import (
	"strings"
	"testing"
)

func TestRedeemBlockReason(t *testing.T) {
	cases := map[string]string{
		BookingStatusPendingPayment: "未支付",
		BookingStatusPaid:           "待商户确认接单",
		BookingStatusRefundPending:  "退款中",
		BookingStatusRefunded:       "已退款",
		BookingStatusCancelled:      "已取消",
		BookingStatusExpired:        "已过期",
		BookingStatusClosedNoShow:   "爽约",
		BookingStatusRedeemed:       "已核销",
		"unknown":                   "不可核销",
	}
	for status, want := range cases {
		if got := redeemBlockReason(status); !strings.Contains(got, want) {
			t.Errorf("redeemBlockReason(%s) = %q, want contains %q", status, got, want)
		}
	}
}

func TestQRPayloadLandingURLAndFallback(t *testing.T) {
	withLanding := NewHandler(nil, nil, "https://df.example.com///")
	got := withLanding.qrPayload("payload+token.sig")
	want := "https://df.example.com/pages/merchant/redeem-confirm/index?code=payload%2Btoken.sig"
	if got != want {
		t.Errorf("qrPayload with landing = %q, want %q", got, want)
	}
	if strings.Contains(got, "dfredeem://") {
		t.Errorf("landing payload should not use dfredeem scheme: %q", got)
	}

	fallback := NewHandler(nil, nil, "   ")
	if got := fallback.qrPayload("token.sig"); got != "dfredeem://token.sig" {
		t.Errorf("qrPayload fallback = %q, want dfredeem://token.sig", got)
	}
	empty := NewHandler(nil, nil)
	if got := empty.qrPayload("token.sig"); got != "dfredeem://token.sig" {
		t.Errorf("qrPayload empty = %q, want dfredeem://token.sig", got)
	}
}
