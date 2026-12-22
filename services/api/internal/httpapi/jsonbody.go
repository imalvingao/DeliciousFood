package httpapi

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// ObjectBody 是已解析的 JSON 对象请求体，保留字段存在性以便 PATCH 区分「未提供」与「显式置空」。
type ObjectBody struct {
	raw map[string]json.RawMessage
}

// BindObjectBody 读取并解析 JSON 对象请求体；非对象或非法 JSON 返回 400 VALIDATION_FAILED。
func BindObjectBody(c *gin.Context) (*ObjectBody, *apperr.E) {
	var raw map[string]json.RawMessage
	if appErr := BindJSON(c, &raw); appErr != nil {
		return nil, appErr
	}
	if raw == nil {
		raw = map[string]json.RawMessage{}
	}
	return &ObjectBody{raw: raw}, nil
}

// Has 判断请求体中是否存在该字段（即使值为 null）。
func (b *ObjectBody) Has(key string) bool {
	if b == nil {
		return false
	}
	_, ok := b.raw[key]
	return ok
}

// Raw 读取原始 JSON 字段值（用于嵌套对象/数组字段）；不存在时返回 false。
func (b *ObjectBody) Raw(key string) (json.RawMessage, bool) {
	if b == nil {
		return nil, false
	}
	raw, ok := b.raw[key]
	return raw, ok
}

func (b *ObjectBody) isNull(key string) bool {
	raw, ok := b.raw[key]
	if !ok {
		return true
	}
	return strings.TrimSpace(string(raw)) == "null"
}

func (b *ObjectBody) typeErr(field, message string) *apperr.E {
	return ValidationFailed("请求参数校验失败", FieldError{Field: field, Message: message})
}

// Str 读取字符串字段：present 表示字段存在；JSON null 时 value 为 nil 且 present 为 true。
func (b *ObjectBody) Str(key string) (value *string, present bool, appErr *apperr.E) {
	if b == nil || !b.Has(key) {
		return nil, false, nil
	}
	if b.isNull(key) {
		return nil, true, nil
	}
	var v string
	if err := json.Unmarshal(b.raw[key], &v); err != nil {
		return nil, true, b.typeErr(key, "必须为字符串")
	}
	return &v, true, nil
}

// Float 读取数值字段（接受整型或浮点 JSON 数字）；JSON null 时 value 为 nil 且 present 为 true。
func (b *ObjectBody) Float(key string) (value *float64, present bool, appErr *apperr.E) {
	if b == nil || !b.Has(key) {
		return nil, false, nil
	}
	if b.isNull(key) {
		return nil, true, nil
	}
	var v float64
	if err := json.Unmarshal(b.raw[key], &v); err != nil {
		return nil, true, b.typeErr(key, "必须为数字")
	}
	return &v, true, nil
}

// Bool 读取布尔字段；JSON null 时 value 为 nil 且 present 为 true。
func (b *ObjectBody) Bool(key string) (value *bool, present bool, appErr *apperr.E) {
	if b == nil || !b.Has(key) {
		return nil, false, nil
	}
	if b.isNull(key) {
		return nil, true, nil
	}
	var v bool
	if err := json.Unmarshal(b.raw[key], &v); err != nil {
		return nil, true, b.typeErr(key, "必须为布尔值")
	}
	return &v, true, nil
}

// Time 读取 RFC3339 时间字段（UTC）；JSON null 时 value 为 nil 且 present 为 true。
func (b *ObjectBody) Time(key string) (value *time.Time, present bool, appErr *apperr.E) {
	if b == nil || !b.Has(key) {
		return nil, false, nil
	}
	if b.isNull(key) {
		return nil, true, nil
	}
	var s string
	if err := json.Unmarshal(b.raw[key], &s); err != nil {
		return nil, true, b.typeErr(key, "必须为 RFC3339 时间字符串")
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		return nil, true, b.typeErr(key, "时间格式需为 RFC3339")
	}
	utc := t.UTC()
	return &utc, true, nil
}

// StrSlice 读取字符串数组字段；present 表示字段存在，JSON null 时返回空切片。
func (b *ObjectBody) StrSlice(key string) (value []string, present bool, appErr *apperr.E) {
	if b == nil || !b.Has(key) {
		return nil, false, nil
	}
	if b.isNull(key) {
		return []string{}, true, nil
	}
	var v []string
	if err := json.Unmarshal(b.raw[key], &v); err != nil {
		return nil, true, b.typeErr(key, "必须为字符串数组")
	}
	if v == nil {
		v = []string{}
	}
	return v, true, nil
}
