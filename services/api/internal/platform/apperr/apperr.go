// Package apperr 定义领域/接口统一错误类型、§5.2 错误码常量与错误码→HTTP 状态映射。
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// 统一错误码（架构 §5.2，与 openapi.yaml 的 x-error-code-status、Error.code 枚举一致）。
const (
	CodeValidationFailed       = "VALIDATION_FAILED"
	CodeUnauthenticated        = "UNAUTHENTICATED"
	CodeForbidden              = "FORBIDDEN"
	CodeFeatureDisabled        = "FEATURE_DISABLED"
	CodeWhitelistRequired      = "WHITELIST_REQUIRED"
	CodeNotFound               = "NOT_FOUND"
	CodeConflict               = "CONFLICT"
	CodeInvalidStateTransition = "INVALID_STATE_TRANSITION"
	CodeStockInsufficient      = "STOCK_INSUFFICIENT"
	CodeSlotFull               = "SLOT_FULL"
	CodeAlreadyRedeemed        = "ALREADY_REDEEMED"
	CodeIdempotencyConflict    = "IDEMPOTENCY_CONFLICT"
	CodeBookingExpired         = "BOOKING_EXPIRED"
	CodeSessionNotOpen         = "SESSION_NOT_OPEN"
	CodeDuplicateReview        = "DUPLICATE_REVIEW"
	CodeGone                   = "GONE"
	CodeRuleViolation          = "RULE_VIOLATION"
	CodeRateLimited            = "RATE_LIMITED"
	CodeInternalError          = "INTERNAL_ERROR"
	CodeDependencyUnavailable  = "DEPENDENCY_UNAVAILABLE"
	// CodeChannelUnauthorized 渠道未授权或配置缺失（架构 §4.7 / §8.1 T06：ChannelAdapter 缺少授权配置时返回）。
	CodeChannelUnauthorized = "CHANNEL_UNAUTHORIZED"
	// CodeNotImplemented 仅用于 T02 契约骨架阶段的 501 占位接口。
	CodeNotImplemented = "NOT_IMPLEMENTED"
)

// codeStatus 是错误码 → HTTP 状态的唯一映射（与 openapi.yaml x-error-code-status 逐项一致）。
var codeStatus = map[string]int{
	CodeValidationFailed:       http.StatusBadRequest,
	CodeUnauthenticated:        http.StatusUnauthorized,
	CodeForbidden:              http.StatusForbidden,
	CodeFeatureDisabled:        http.StatusForbidden,
	CodeWhitelistRequired:      http.StatusForbidden,
	CodeNotFound:               http.StatusNotFound,
	CodeConflict:               http.StatusConflict,
	CodeInvalidStateTransition: http.StatusConflict,
	CodeStockInsufficient:      http.StatusConflict,
	CodeSlotFull:               http.StatusConflict,
	CodeAlreadyRedeemed:        http.StatusConflict,
	CodeIdempotencyConflict:    http.StatusConflict,
	CodeBookingExpired:         http.StatusConflict,
	CodeSessionNotOpen:         http.StatusConflict,
	CodeDuplicateReview:        http.StatusConflict,
	CodeGone:                   http.StatusGone,
	CodeRuleViolation:          http.StatusUnprocessableEntity,
	CodeRateLimited:            http.StatusTooManyRequests,
	CodeInternalError:          http.StatusInternalServerError,
	CodeDependencyUnavailable:  http.StatusServiceUnavailable,
	CodeChannelUnauthorized:    http.StatusServiceUnavailable,
	CodeNotImplemented:         http.StatusNotImplemented,
}

// StatusFor 返回错误码对应的 HTTP 状态码；未知错误码返回 (500, false)。
func StatusFor(code string) (int, bool) {
	status, ok := codeStatus[code]
	if !ok {
		return http.StatusInternalServerError, false
	}
	return status, true
}

// Codes 返回全部已定义错误码（顺序与 §5.2 表格一致），用于契约一致性测试。
func Codes() []string {
	return []string{
		CodeValidationFailed,
		CodeUnauthenticated,
		CodeForbidden,
		CodeFeatureDisabled,
		CodeWhitelistRequired,
		CodeNotFound,
		CodeConflict,
		CodeInvalidStateTransition,
		CodeStockInsufficient,
		CodeSlotFull,
		CodeAlreadyRedeemed,
		CodeIdempotencyConflict,
		CodeBookingExpired,
		CodeSessionNotOpen,
		CodeDuplicateReview,
		CodeGone,
		CodeRuleViolation,
		CodeRateLimited,
		CodeInternalError,
		CodeDependencyUnavailable,
		CodeChannelUnauthorized,
		CodeNotImplemented,
	}
}

// E 是统一领域错误：handler 统一转为 §5.2 错误体。
type E struct {
	Code       string         `json:"code"`
	HTTPStatus int            `json:"-"`
	Message    string         `json:"message"`
	Details    map[string]any `json:"details,omitempty"`
}

// Error 实现 error 接口。
func (e *E) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s(%d): %s", e.Code, e.HTTPStatus, e.Message)
}

// New 构造错误；HTTPStatus 以错误码映射为准，未知错误码归一为 500。
func New(code string, status int, message string) *E {
	if mapped, ok := codeStatus[code]; ok {
		status = mapped
	} else if status == 0 {
		status = http.StatusInternalServerError
	}
	return &E{Code: code, HTTPStatus: status, Message: message}
}

// WithDetails 附加排查详情（不得放置敏感数据）。
func (e *E) WithDetails(details map[string]any) *E {
	e.Details = details
	return e
}

// 常用构造器（HTTP 状态取自 codeStatus，避免与 §5.2 映射漂移）。
func Validation(message string) *E {
	return New(CodeValidationFailed, http.StatusBadRequest, message)
}
func Unauthenticated(message string) *E {
	return New(CodeUnauthenticated, http.StatusUnauthorized, message)
}
func Forbidden(message string) *E {
	return New(CodeForbidden, http.StatusForbidden, message)
}

// FeatureDisabled 构造 FEATURE_DISABLED，details 含 feature_key（架构 §5.2/§3.2）。
func FeatureDisabled(featureKey, message string) *E {
	if message == "" {
		message = "该功能暂未开放"
	}
	e := New(CodeFeatureDisabled, http.StatusForbidden, message)
	if featureKey != "" {
		e.Details = map[string]any{"feature_key": featureKey}
	}
	return e
}

// WhitelistRequired 构造 WHITELIST_REQUIRED。
func WhitelistRequired(message string) *E {
	if message == "" {
		message = "当前为邀请制阶段，暂未对你开放"
	}
	return New(CodeWhitelistRequired, http.StatusForbidden, message)
}
func NotFound(message string) *E {
	return New(CodeNotFound, http.StatusNotFound, message)
}
func Conflict(message string) *E {
	return New(CodeConflict, http.StatusConflict, message)
}

// InvalidStateTransition 构造 INVALID_STATE_TRANSITION，details 含 from/to。
func InvalidStateTransition(from, to, message string) *E {
	if message == "" {
		message = "当前状态不支持该操作"
	}
	e := New(CodeInvalidStateTransition, http.StatusConflict, message)
	if from != "" || to != "" {
		e.Details = map[string]any{"from": from, "to": to}
	}
	return e
}
func StockInsufficient(message string) *E {
	return New(CodeStockInsufficient, http.StatusConflict, message)
}
func SlotFull(message string) *E {
	return New(CodeSlotFull, http.StatusConflict, message)
}
func AlreadyRedeemed(message string) *E {
	return New(CodeAlreadyRedeemed, http.StatusConflict, message)
}

// IdempotencyConflict 构造 IDEMPOTENCY_CONFLICT。
func IdempotencyConflict(message string) *E {
	if message == "" {
		message = "幂等键冲突：相同幂等键的请求体不一致"
	}
	return New(CodeIdempotencyConflict, http.StatusConflict, message)
}
func BookingExpired(message string) *E {
	return New(CodeBookingExpired, http.StatusConflict, message)
}
func SessionNotOpen(message string) *E {
	return New(CodeSessionNotOpen, http.StatusConflict, message)
}
func DuplicateReview(message string) *E {
	return New(CodeDuplicateReview, http.StatusConflict, message)
}
func Gone(message string) *E {
	return New(CodeGone, http.StatusGone, message)
}
func RuleViolation(message string) *E {
	return New(CodeRuleViolation, http.StatusUnprocessableEntity, message)
}

// RateLimited 构造 RATE_LIMITED，details 含 retry_after_seconds。
func RateLimited(retryAfterSeconds int, message string) *E {
	if message == "" {
		message = "操作过于频繁，请稍后再试"
	}
	e := New(CodeRateLimited, http.StatusTooManyRequests, message)
	if retryAfterSeconds > 0 {
		e.Details = map[string]any{"retry_after_seconds": retryAfterSeconds}
	}
	return e
}
func Internal(message string) *E {
	if message == "" {
		message = "服务内部错误"
	}
	return New(CodeInternalError, http.StatusInternalServerError, message)
}
func DependencyUnavailable(message string) *E {
	if message == "" {
		message = "依赖服务不可用"
	}
	return New(CodeDependencyUnavailable, http.StatusServiceUnavailable, message)
}

// ChannelUnauthorized 构造 CHANNEL_UNAUTHORIZED（渠道未授权或配置缺失，HTTP 503）。
func ChannelUnauthorized(message string) *E {
	if message == "" {
		message = "渠道未授权或配置缺失"
	}
	return New(CodeChannelUnauthorized, http.StatusServiceUnavailable, message)
}

// NotImplemented 构造 NOT_IMPLEMENTED（T02 占位接口统一 501）。
func NotImplemented(message string) *E {
	if message == "" {
		message = "接口尚未实现"
	}
	return New(CodeNotImplemented, http.StatusNotImplemented, message)
}

// From 将任意 error 归一化为 *E；非 *E 一律视为 INTERNAL_ERROR（不向客户端泄露 DB/底层错误）。
func From(err error) *E {
	if err == nil {
		return nil
	}
	var ae *E
	if errors.As(err, &ae) && ae != nil {
		return ae
	}
	return Internal("")
}

// Body 生成 §5.2 统一错误体：{"error":{"code","message","details","request_id"}}。
func Body(err *E, requestID string) map[string]any {
	e := map[string]any{
		"code":       err.Code,
		"message":    err.Message,
		"request_id": requestID,
	}
	if len(err.Details) > 0 {
		e["details"] = err.Details
	}
	return map[string]any{"error": e}
}
