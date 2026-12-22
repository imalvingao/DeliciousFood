package httpapi

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// FieldError 是 §5.2 VALIDATION_FAILED details.fields 的单项结构。
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationFailed 构造 400 VALIDATION_FAILED，details.fields 列出校验失败字段（可为空）。
func ValidationFailed(message string, fields ...FieldError) *apperr.E {
	if message == "" {
		message = "请求参数校验失败"
	}
	e := apperr.Validation(message)
	if len(fields) > 0 {
		e.Details = map[string]any{"fields": fields}
	}
	return e
}

// BindJSON 解析 JSON 请求体到 dst；解析失败返回 400 VALIDATION_FAILED（不透传底层解析细节）。
func BindJSON(c *gin.Context, dst any) *apperr.E {
	if c.Request == nil || c.Request.Body == nil {
		return ValidationFailed("请求体不能为空")
	}
	dec := json.NewDecoder(c.Request.Body)
	if err := dec.Decode(dst); err != nil {
		return ValidationFailed("请求体不是合法 JSON")
	}
	return nil
}

// ParseTimeRange 解析 from/to 时间过滤参数（RFC3339，UTC 语义）；可选，非法或 from>to 返回 400。
func ParseTimeRange(c *gin.Context) (from, to *time.Time, appErr *apperr.E) {
	fields := []FieldError{}
	parse := func(name string) *time.Time {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" {
			return nil
		}
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			fields = append(fields, FieldError{Field: name, Message: "时间格式需为 RFC3339"})
			return nil
		}
		utc := t.UTC()
		return &utc
	}
	from = parse("from")
	to = parse("to")
	if len(fields) == 0 && from != nil && to != nil && from.After(*to) {
		fields = append(fields, FieldError{Field: "from", Message: "开始时间不能晚于结束时间"})
	}
	if len(fields) > 0 {
		return nil, nil, ValidationFailed("时间区间参数校验失败", fields...)
	}
	return from, to, nil
}

// RequireRole 是对 RoleGuard 的便捷包装（见 auth.go）。
func RequireRole(roles ...string) gin.HandlerFunc {
	return RequireRoles(roles...)
}
