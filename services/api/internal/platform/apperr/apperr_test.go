package apperr

import (
	"errors"
	"net/http"
	"testing"
)

func TestFromWrapsUnknownAsInternal(t *testing.T) {
	e := From(errors.New("db down: secret"))
	if e.Code != CodeInternalError || e.HTTPStatus != http.StatusInternalServerError {
		t.Fatalf("got %+v", e)
	}
	if e.Message == "db down: secret" {
		t.Errorf("underlying error leaked to client message")
	}
}

func TestFromKeepsAppError(t *testing.T) {
	src := Validation("手机号格式不正确").WithDetails(map[string]any{"field": "phone"})
	got := From(src)
	if got.Code != CodeValidationFailed || got.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("got %+v", got)
	}
	if got.Details["field"] != "phone" {
		t.Errorf("details lost: %+v", got.Details)
	}
}

func TestBodyShape(t *testing.T) {
	b := Body(NotFound("预约不存在"), "req-1")
	m, ok := b["error"].(map[string]any)
	if !ok {
		t.Fatalf("body = %+v", b)
	}
	if m["code"] != "NOT_FOUND" || m["message"] != "预约不存在" || m["request_id"] != "req-1" {
		t.Errorf("body.error = %+v", m)
	}
	if _, has := m["details"]; has {
		t.Errorf("empty details should be omitted")
	}
}

func TestErrorMessage(t *testing.T) {
	var e *E
	if e.Error() != "<nil>" {
		t.Errorf("nil Error() = %q", e.Error())
	}
	if got := Forbidden("无权访问").Error(); got == "" {
		t.Errorf("empty Error()")
	}
}

// TestStatusMapMatchesSpec 校验 §5.2 错误码 → HTTP 状态映射（与 openapi.yaml x-error-code-status 一致）。
func TestStatusMapMatchesSpec(t *testing.T) {
	want := map[string]int{
		"VALIDATION_FAILED":        400,
		"UNAUTHENTICATED":          401,
		"FORBIDDEN":                403,
		"FEATURE_DISABLED":         403,
		"WHITELIST_REQUIRED":       403,
		"NOT_FOUND":                404,
		"CONFLICT":                 409,
		"INVALID_STATE_TRANSITION": 409,
		"STOCK_INSUFFICIENT":       409,
		"SLOT_FULL":                409,
		"ALREADY_REDEEMED":         409,
		"IDEMPOTENCY_CONFLICT":     409,
		"BOOKING_EXPIRED":          409,
		"SESSION_NOT_OPEN":         409,
		"DUPLICATE_REVIEW":         409,
		"GONE":                     410,
		"RULE_VIOLATION":           422,
		"RATE_LIMITED":             429,
		"INTERNAL_ERROR":           500,
		"DEPENDENCY_UNAVAILABLE":   503,
		"CHANNEL_UNAUTHORIZED":     503,
		"NOT_IMPLEMENTED":          501,
	}
	if len(Codes()) != len(want) {
		t.Fatalf("Codes() len = %d, want %d", len(Codes()), len(want))
	}
	seen := map[string]bool{}
	for _, code := range Codes() {
		if seen[code] {
			t.Errorf("duplicate code %q", code)
		}
		seen[code] = true
		got, ok := StatusFor(code)
		if !ok {
			t.Errorf("StatusFor(%q) not found", code)
		}
		if got != want[code] {
			t.Errorf("StatusFor(%q) = %d, want %d", code, got, want[code])
		}
	}
	if status, ok := StatusFor("NO_SUCH_CODE"); ok || status != http.StatusInternalServerError {
		t.Errorf("StatusFor(unknown) = (%d, %v), want (500, false)", status, ok)
	}
}

func TestConstructorsMapToSpecStatuses(t *testing.T) {
	cases := []struct {
		name   string
		err    *E
		code   string
		status int
	}{
		{"validation", Validation("x"), CodeValidationFailed, 400},
		{"unauthenticated", Unauthenticated("x"), CodeUnauthenticated, 401},
		{"forbidden", Forbidden("x"), CodeForbidden, 403},
		{"feature", FeatureDisabled("trade.payment", ""), CodeFeatureDisabled, 403},
		{"whitelist", WhitelistRequired(""), CodeWhitelistRequired, 403},
		{"notfound", NotFound("x"), CodeNotFound, 404},
		{"conflict", Conflict("x"), CodeConflict, 409},
		{"transition", InvalidStateTransition("pending", "paid", ""), CodeInvalidStateTransition, 409},
		{"stock", StockInsufficient("x"), CodeStockInsufficient, 409},
		{"slot", SlotFull("x"), CodeSlotFull, 409},
		{"redeemed", AlreadyRedeemed("x"), CodeAlreadyRedeemed, 409},
		{"idem", IdempotencyConflict(""), CodeIdempotencyConflict, 409},
		{"expired", BookingExpired("x"), CodeBookingExpired, 409},
		{"session", SessionNotOpen("x"), CodeSessionNotOpen, 409},
		{"review", DuplicateReview("x"), CodeDuplicateReview, 409},
		{"gone", Gone("x"), CodeGone, 410},
		{"rule", RuleViolation("x"), CodeRuleViolation, 422},
		{"rate", RateLimited(30, ""), CodeRateLimited, 429},
		{"internal", Internal(""), CodeInternalError, 500},
		{"dep", DependencyUnavailable(""), CodeDependencyUnavailable, 503},
		{"channel", ChannelUnauthorized(""), CodeChannelUnauthorized, 503},
		{"notimpl", NotImplemented(""), CodeNotImplemented, 501},
	}
	for _, tc := range cases {
		if tc.err.Code != tc.code || tc.err.HTTPStatus != tc.status {
			t.Errorf("%s: got (%s,%d), want (%s,%d)", tc.name, tc.err.Code, tc.err.HTTPStatus, tc.code, tc.status)
		}
		if tc.err.Message == "" {
			t.Errorf("%s: empty message", tc.name)
		}
	}
}

func TestDetailsForSpecialCodes(t *testing.T) {
	if e := FeatureDisabled("trade.payment", ""); e.Details["feature_key"] != "trade.payment" {
		t.Errorf("feature_key details = %v", e.Details)
	}
	if e := InvalidStateTransition("pending", "confirmed", ""); e.Details["from"] != "pending" || e.Details["to"] != "confirmed" {
		t.Errorf("from/to details = %v", e.Details)
	}
	if e := RateLimited(30, ""); e.Details["retry_after_seconds"] != 30 {
		t.Errorf("retry_after_seconds details = %v", e.Details)
	}
	if e := RateLimited(0, ""); e.Details != nil {
		t.Errorf("zero retry_after_seconds should omit details: %v", e.Details)
	}
}

func TestNewOverridesStatusByCode(t *testing.T) {
	e := New(CodeNotFound, http.StatusBadRequest, "x")
	if e.HTTPStatus != http.StatusNotFound {
		t.Errorf("HTTPStatus = %d, want 404 (mapped by code)", e.HTTPStatus)
	}
}
