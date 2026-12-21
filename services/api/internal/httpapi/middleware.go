package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"regexp"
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

// HashUserID 将用户 ID 转为不可逆的短哈希，用于日志（架构 §8.1：user_id 哈希/截断）。
func HashUserID(userID string) string {
	if userID == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(userID))
	return hex.EncodeToString(sum[:])[:12]
}

// AccessLog 中间件：输出 slog JSON 结构化访问日志（request_id/user_id(哈希)/route/status/latency_ms）。
// 不记录请求体、查询串中的敏感值、Authorization 等凭据。
func AccessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		route := c.FullPath()
		if route == "" {
			route = "unmatched"
		}
		attrs := []slog.Attr{
			slog.String("request_id", RequestIDFrom(c)),
			slog.String("method", c.Request.Method),
			slog.String("route", route),
			slog.Int("status", c.Writer.Status()),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
		}
		if sess, ok := SessionFrom(c); ok && sess != nil && sess.UserID != "" {
			attrs = append(attrs, slog.String("user_id", HashUserID(sess.UserID)))
		}
		logger.LogAttrs(c.Request.Context(), slog.LevelInfo, "http_request", attrs...)
	}
}

// Recovery 中间件：捕获 panic，记录堆栈并返回统一 500 错误体。
func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("panic_recovered",
					slog.String("request_id", RequestIDFrom(c)),
					slog.String("route", c.FullPath()),
					slog.Any("panic", rec),
					slog.String("stack", string(debug.Stack())),
				)
				c.Abort()
				respondError(c, apperr.Internal(""))
			}
		}()
		c.Next()
	}
}

// writeError 输出 §5.2 统一错误体（按 code 取 §5.2 映射状态，显式 status 仅在未知码时兜底）。
func writeError(c *gin.Context, status int, code, message string, details map[string]any) {
	e := apperr.New(code, status, message).WithDetails(details)
	respondError(c, e)
}

// respondError 输出 §5.2 统一错误体：HTTP 状态取 e.HTTPStatus，request_id 与响应头一致。
func respondError(c *gin.Context, e *apperr.E) {
	if e == nil {
		e = apperr.Internal("")
	}
	if e.HTTPStatus == 0 {
		status, _ := apperr.StatusFor(e.Code)
		e.HTTPStatus = status
	}
	c.AbortWithStatusJSON(e.HTTPStatus, apperr.Body(e, RequestIDFrom(c)))
}

// writeAppError 将任意 error 归一化后输出统一错误体（handler 统一入口，不泄露底层错误）。
func writeAppError(c *gin.Context, err error) {
	respondError(c, apperr.From(err))
}

// notImplemented 是 T02 占位处理器统一出口：501 NOT_IMPLEMENTED 统一错误体。
func notImplemented(c *gin.Context) {
	respondError(c, apperr.NotImplemented("接口尚未实现"))
}

// noRouteHandler 处理未匹配路由：404 NOT_FOUND 统一错误体。
func noRouteHandler(c *gin.Context) {
	respondError(c, apperr.NotFound("接口不存在"))
}

// bindErrorHandler 将 oapi-codegen 参数绑定错误（路径/查询/请求头解析失败）转为 400 VALIDATION_FAILED 统一错误体。
func bindErrorHandler(c *gin.Context, err error, statusCode int) {
	if statusCode != http.StatusBadRequest {
		writeAppError(c, apperr.New(apperr.CodeInternalError, statusCode, "服务内部错误"))
		return
	}
	field, msg := parseBindErrorMessage(err.Error())
	fields := []FieldError{}
	if field != "" || msg != "" {
		fields = append(fields, FieldError{Field: field, Message: msg})
	}
	respondError(c, ValidationFailed("请求参数校验失败", fields...))
}

var (
	reInvalidFormat   = regexp.MustCompile(`^Invalid format for parameter ([^:]+):`)
	reQueryRequired   = regexp.MustCompile(`^Query argument (.+) is required, but not found$`)
	reHeaderRequired  = regexp.MustCompile(`^Header argument (.+) is required, but not found$`)
	reUnmarshalParam  = regexp.MustCompile(`^Error unmarshaling parameter '([^']+)'`)
	reHeaderOneValue  = regexp.MustCompile(`^Expected one value for (.+), got \d+$`)
	rePathInvalid     = regexp.MustCompile(`^Invalid format for parameter ([^:]+):`)
	reParamRequiredIn = regexp.MustCompile(`^Parameter ([^ ]+) is required`)
)

// parseBindErrorMessage 从 oapi-codegen 运行时错误文本中提取字段名并给出中文提示（不透传底层细节）。
func parseBindErrorMessage(raw string) (field, message string) {
	switch {
	case reInvalidFormat.MatchString(raw), rePathInvalid.MatchString(raw):
		m := reInvalidFormat.FindStringSubmatch(raw)
		if len(m) < 2 {
			m = rePathInvalid.FindStringSubmatch(raw)
		}
		return strings.TrimSpace(m[1]), "参数格式不正确"
	case reQueryRequired.MatchString(raw):
		m := reQueryRequired.FindStringSubmatch(raw)
		return strings.TrimSpace(m[1]), "缺少必填查询参数"
	case reHeaderRequired.MatchString(raw):
		m := reHeaderRequired.FindStringSubmatch(raw)
		return strings.TrimSpace(m[1]), "缺少必填请求头"
	case reUnmarshalParam.MatchString(raw):
		m := reUnmarshalParam.FindStringSubmatch(raw)
		return strings.TrimSpace(m[1]), "参数格式不正确"
	case reHeaderOneValue.MatchString(raw):
		m := reHeaderOneValue.FindStringSubmatch(raw)
		return strings.TrimSpace(m[1]), "请求头只能出现一次"
	case reParamRequiredIn.MatchString(raw):
		m := reParamRequiredIn.FindStringSubmatch(raw)
		return strings.TrimSpace(m[1]), "缺少必填参数"
	default:
		return "", "请求参数格式不正确"
	}
}

// WriteError 将任意错误归一化为 §5.2 统一错误体输出（供各业务模块 handler 复用，不泄露底层错误）。
func WriteError(c *gin.Context, err error) {
	writeAppError(c, err)
}
