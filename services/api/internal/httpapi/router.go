// Package httpapi 负责 HTTP 路由装配、中间件与健康检查接口。
//
// T01 仅提供 /healthz 与 /readyz；完整的 OpenAPI 生成代码（oapi-codegen）、认证/权限/幂等
// 中间件与各模块路由由 T02 及后续任务在此包内扩展。
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Deps 是路由装配所需依赖（显式注入，禁止全局单例，见架构 §8.1）。
type Deps struct {
	// DB 可为 nil（例如未配置 DATABASE_URL 时 /healthz 仍可用，/readyz 返回 503）。
	DB     *gorm.DB
	Logger *slog.Logger
	// ReadyTimeout 是 /readyz 探测依赖的超时，默认 2s。
	ReadyTimeout time.Duration
}

// NewRouter 构建 Gin 引擎并注册基础中间件与健康检查路由。
func NewRouter(deps Deps) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	timeout := deps.ReadyTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}

	r.Use(RequestID(), AccessLog(logger), Recovery(logger))

	r.GET("/healthz", Healthz)
	r.GET("/readyz", Ready(func(ctx context.Context) error {
		return db.Ping(ctx, deps.DB, timeout)
	}))
	return r
}

// HealthResponse 是 /healthz 响应体。
type HealthResponse struct {
	Status string `json:"status"`
}

// Healthz 是进程存活探针（架构 §6.2）：不检查外部依赖，恒返回 200 {"status":"ok"}。
func Healthz(c *gin.Context) {
	c.JSON(http.StatusOK, HealthResponse{Status: "ok"})
}

// ReadyCheck 是就绪探测的具体依赖检查函数。
type ReadyCheck func(ctx context.Context) error

// ReadyResponse 是 /readyz 响应体。
type ReadyResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

// Ready 构造就绪探针：任一依赖失败返回 503 与统一错误体。
func Ready(check ReadyCheck) gin.HandlerFunc {
	return func(c *gin.Context) {
		if check == nil {
			c.JSON(http.StatusOK, ReadyResponse{Status: "ok", Checks: map[string]string{}})
			return
		}
		if err := check(c.Request.Context()); err != nil {
			writeError(c, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "依赖服务不可用", map[string]any{
				"checks": map[string]string{"db": "unavailable"},
			})
			return
		}
		c.JSON(http.StatusOK, ReadyResponse{Status: "ok", Checks: map[string]string{"db": "ok"}})
	}
}
