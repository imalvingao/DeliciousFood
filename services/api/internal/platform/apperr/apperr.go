// Package apperr 定义领域/接口统一错误类型与 §5.2 错误码常量。
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// 统一错误码（架构 §5.2）。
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
)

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

// New 构造错误。
func New(code string, status int, message string) *E {
	return &E{Code: code, HTTPStatus: status, Message: message}
}

// WithDetails 附加排查详情（不得放置敏感数据）。
func (e *E) WithDetails(details map[string]any) *E {
	e.Details = details
	return e
}

// 常用构造器。
func Validation(message string) *E {
	return New(CodeValidationFailed, http.StatusBadRequest, message)
}
func Unauthenticated(message string) *E {
	return New(CodeUnauthenticated, http.StatusUnauthorized, message)
}
func Forbidden(message string) *E {
	return New(CodeForbidden, http.StatusForbidden, message)
}
func NotFound(message string) *E {
	return New(CodeNotFound, http.StatusNotFound, message)
}
func Internal(message string) *E {
	if message == "" {
		message = "服务内部错误"
	}
	return New(CodeInternalError, http.StatusInternalServerError, message)
}
func DependencyUnavailable(message string) *E {
	return New(CodeDependencyUnavailable, http.StatusServiceUnavailable, message)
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
