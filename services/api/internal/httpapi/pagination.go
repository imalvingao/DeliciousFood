package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

const (
	// DefaultPage 默认页码（架构 §5.1：?page=1&page_size=20）。
	DefaultPage = 1
	// DefaultPageSize 默认每页条数。
	DefaultPageSize = 20
	// MaxPageSize 每页最大条数（page_size ≤ 100）。
	MaxPageSize = 100
)

// Page 是已归一化、校验通过的分页参数。
type Page struct {
	Page     int
	PageSize int
}

// Offset 返回 SQL OFFSET。
func (p Page) Offset() int {
	return (p.Page - 1) * p.PageSize
}

// Limit 返回 SQL LIMIT。
func (p Page) Limit() int {
	return p.PageSize
}

// NormalizePage 校验并归一化分页参数：0 表示使用默认值；越界返回 400 VALIDATION_FAILED（details.fields）。
func NormalizePage(page, pageSize int) (Page, *apperr.E) {
	fields := []FieldError{}
	if page == 0 {
		page = DefaultPage
	}
	if pageSize == 0 {
		pageSize = DefaultPageSize
	}
	if page < 1 {
		fields = append(fields, FieldError{Field: "page", Message: "页码必须大于等于 1"})
	}
	if pageSize < 1 || pageSize > MaxPageSize {
		fields = append(fields, FieldError{Field: "page_size", Message: "每页条数必须在 1 到 100 之间"})
	}
	if len(fields) > 0 {
		return Page{}, ValidationFailed("分页参数校验失败", fields...)
	}
	return Page{Page: page, PageSize: pageSize}, nil
}

// NewPage 由 oapi-codegen 生成的 *int 分页参数（nil 视为未提供）构造 Page。
func NewPage(page, pageSize *int) (Page, *apperr.E) {
	p, ps := 0, 0
	if page != nil {
		p = *page
	}
	if pageSize != nil {
		ps = *pageSize
	}
	return NormalizePage(p, ps)
}

// ParsePage 从查询串解析分页参数（未在 OpenAPI 中声明 page/page_size 的接口使用）。
func ParsePage(c *gin.Context) (Page, *apperr.E) {
	fields := []FieldError{}
	parseInt := func(name string, def int) int {
		raw := strings.TrimSpace(c.Query(name))
		if raw == "" {
			return def
		}
		v, err := strconv.Atoi(raw)
		if err != nil {
			fields = append(fields, FieldError{Field: name, Message: "必须为整数"})
			return def
		}
		return v
	}
	page := parseInt("page", DefaultPage)
	pageSize := parseInt("page_size", DefaultPageSize)
	if len(fields) > 0 {
		return Page{}, ValidationFailed("分页参数校验失败", fields...)
	}
	return NormalizePage(page, pageSize)
}

// PageResponse 是 §5.1 统一分页响应 {items, page, page_size, total}。
type PageResponse[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

// NewPageResponse 构造分页响应；items 为 nil 时输出空数组 []。
func NewPageResponse[T any](items []T, page Page, total int) PageResponse[T] {
	if items == nil {
		items = []T{}
	}
	if total < 0 {
		total = 0
	}
	return PageResponse[T]{Items: items, Page: page.Page, PageSize: page.PageSize, Total: total}
}
