package httpapi

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

const (
	// HeaderRequestID 是请求追踪号请求/响应头。
	HeaderRequestID = "X-Request-Id"
	ctxRequestID    = "multica.request_id"
)

// RequestID 中间件：复用客户端传入的 X-Request-Id（限长），否则生成 ULID；写入响应头与 context。
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := strings.TrimSpace(c.GetHeader(HeaderRequestID))
		if rid == "" || len(rid) > 64 {
			rid = idgen.New()
		}
		c.Set(ctxRequestID, rid)
		c.Header(HeaderRequestID, rid)
		c.Next()
	}
}

// RequestIDFrom 返回当前请求的追踪号（无则空串）。
func RequestIDFrom(c *gin.Context) string {
	if v, ok := c.Get(ctxRequestID); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

// AccessLog 中间件：输出 slog JSON 结构化访问日志（request_id/route/status/latency_ms）。
func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		logger.LogAttrs(c.Request.Context(), slog.LevelInfo, "http_request",
			slog.String("request_id", RequestIDFrom(c)),
			slog.String("method", c.Request.Method),
			slog.String("route", route),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
		)
	}
}

// Recovery 中间件：捕获 panic，记录堆栈并返回统一 500 错误体。
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("panic_recovered",
					slog.String("request_id", RequestIDFrom(c)),
					slog.Any("panic", rec),
					slog.String("stack", string(debug.Stack())),
				)
				writeError(c, http.StatusInternalServerError, apperr.CodeInternalError, "服务内部错误", nil)
				c.Abort()
			}
		}()
		c.Next()
	}
}

// writeError 输出 §5.2 统一错误体。
func writeError(c *gin.Context, status int, code, message string, details map[string]any) {
	e := &apperr.E{Code: code, HTTPStatus: status, Message: message, Details: details}
	c.AbortWithStatusJSON(status, apperr.Body(e, RequestIDFrom(c)))
}
