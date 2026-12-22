// Package httpapi 负责 HTTP 路由装配、统一响应/错误/认证/幂等中间件与健康检查接口。
//
// 路由与请求/响应类型来自 OpenAPI 生成的 openapi.gen.go（由 `make gen` 产出，禁止手改）。
// T02 阶段除 /healthz、/readyz 外全部接口为契约骨架，统一返回 501 NOT_IMPLEMENTED；
// 后续任务通过覆写 ServerInterface 对应方法逐步实现。
package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/storage"
)

// Deps 是路由装配所需依赖（显式注入，禁止全局单例，见架构 §8.1）。
type Deps struct {
	// DB 可为 nil（例如未配置 DATABASE_URL 时 /healthz 仍可用，/readyz 返回 503）。
	DB     *gorm.DB
	Logger *slog.Logger
	// ReadyTimeout 是 /readyz 探测依赖的超时，默认 2s。
	ReadyTimeout time.Duration

	// Server 可覆盖默认占位处理器（嵌入 Unimplemented 并覆写所需方法）；为空时全部业务接口返回 501。
	Server ServerInterface
	// Auth 是 Bearer 令牌解析器；为空时使用占位实现（任何令牌均返回 401 UNAUTHENTICATED，T06 接入真实会话）。
	Auth TokenResolver
	// Idempotency 配置幂等中间件；Store 为空时使用进程内内存存储。
	Idempotency IdempotencyOptions
	// ReadyCheck 可覆盖 /readyz 的依赖探测函数；为空时默认探测 DB Ping。
	ReadyCheck ReadyCheck

	// ---- T05 权限与功能开关依赖（均为 nil 时对应中间件完全 no-op，保证无 DB 场景可用） ----
	// Authorizer 是 Authz.Require(permission, scope) 授权器（实时读 role_grant）。
	Authorizer *authz.Authorizer
	// FeatureFlags 是功能开关解析器（merchant > city > platform，killed 最高优先）。
	FeatureFlags *featureflag.Resolver
	// Pilot 是试点白名单校验器（pilot.whitelist_only）。
	Pilot PilotChecker
	// Audit 是审计日志写入连接；为空时使用 DB（DB 也为空则不写审计）。
	Audit *gorm.DB
	// BlobStore 可传入对象存储实例；当其为 *storage.LocalStore 时挂载本地直传（PUT /v1/media/local/<key>）
	// 与媒体访问（GET /media/<key>）路由，配合预签名 URL 完成本地直传闭环。
	BlobStore storage.BlobStore
}

// ReadyCheck 是就绪探测的具体依赖检查函数。
type ReadyCheck func(ctx context.Context) error

// NewRouter 构建 Gin 引擎：基础中间件、OpenAPI 路由注册（gin-server）、认证/幂等与统一错误处理。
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

	check := deps.ReadyCheck
	if check == nil {
		check = func(ctx context.Context) error {
			return db.Ping(ctx, deps.DB, timeout)
		}
	}

	idemOpts := deps.Idempotency
	if idemOpts.Store == nil {
		idemOpts.Store = NewMemoryIdempotencyStore()
	}
	if idemOpts.UserScope == nil {
		idemOpts.UserScope = func(c *gin.Context) string {
			if sess, ok := SessionFrom(c); ok {
				return sess.UserID
			}
			return ""
		}
	}

	auditDB := deps.Audit
	if auditDB == nil {
		auditDB = deps.DB
	}
	// 中间件顺序（架构 §3.1/§3.2，固定不可调换）：
	// RequestID → AccessLog → Recovery → Auth → RouteAuthorizer → FeatureGuard → PilotWhitelist → Audit → Idempotency → handler
	// 授权失败（403 FORBIDDEN）必须早于功能开关（403 FEATURE_DISABLED）。
	r.Use(
		RequestID(),
		AccessLog(logger),
		Recovery(logger),
		Auth(deps.Auth),
		RouteAuthorizer(deps.Authorizer, auditDB),
		FeatureGuard(deps.FeatureFlags, auditDB),
		PilotWhitelist(deps.Pilot, deps.Auth, auditDB),
		Audit(auditDB),
		Idempotency(idemOpts),
	)

	server := deps.Server
	if server == nil {
		server = &defaultServer{ready: check}
	}
	// 注意：oapi-codegen gin wrapper 的 HandlerMiddlewares 仅在 handler 前顺序调用、无法包裹 handler 前后，
	// 因此幂等中间件作为全局 Gin 中间件注册在 Auth 之后（认证写入会话后确定用户 scope）。
	RegisterHandlersWithOptions(r, server, GinServerOptions{
		ErrorHandler: bindErrorHandler,
	})
	if local, ok := deps.BlobStore.(*storage.LocalStore); ok && local != nil {
		registerLocalMediaRoutes(r, local)
	}
	r.NoRoute(noRouteHandler)
	return r
}

// defaultServer 是 T02 的占位 ServerInterface：仅实现 /healthz 与 /readyz，其余方法由内嵌 Unimplemented 返回 501。
type defaultServer struct {
	Unimplemented
	ready ReadyCheck
}

// GetHealthz 是进程存活探针（架构 §6.2）：不检查外部依赖，恒返回 200 {"status":"ok"}。
func (s *defaultServer) GetHealthz(c *gin.Context) {
	c.JSON(http.StatusOK, HealthResponse{Status: HealthResponseStatusOk})
}

// GetReadyz 是就绪探针：依赖可用返回 200 {"status":"ok","checks":{"db":"ok"}}；否则 503 统一错误体。
func (s *defaultServer) GetReadyz(c *gin.Context) {
	if s.ready == nil {
		c.JSON(http.StatusOK, ReadyResponse{Status: ReadyResponseStatusOk, Checks: map[string]string{}})
		return
	}
	if err := s.ready(c.Request.Context()); err != nil {
		respondError(c, apperr.DependencyUnavailable("依赖服务不可用").WithDetails(map[string]any{
			"checks": map[string]string{"db": "unavailable"},
		}))
		return
	}
	c.JSON(http.StatusOK, ReadyResponse{Status: ReadyResponseStatusOk, Checks: map[string]string{"db": "ok"}})
}

// registerLocalMediaRoutes 挂载本地对象存储的预签名直传与媒体访问路由（仅 BLOB_STORE=local）。
func registerLocalMediaRoutes(r *gin.Engine, local *storage.LocalStore) {
	r.PUT("/v1/media/local/*key", func(c *gin.Context) {
		key := strings.TrimPrefix(c.Param("key"), "/")
		q := c.Request.URL.Query()
		exp, err1 := strconv.ParseInt(q.Get("exp"), 10, 64)
		size, err2 := strconv.ParseInt(q.Get("size"), 10, 64)
		mime := q.Get("mime")
		sig := q.Get("sig")
		if err1 != nil || err2 != nil || key == "" || mime == "" || size <= 0 ||
			!local.VerifyPutURL(key, mime, size, exp, sig, time.Now().UTC()) {
			respondError(c, apperr.Forbidden("上传地址无效或已过期"))
			return
		}
		if ct := strings.TrimSpace(c.GetHeader("Content-Type")); ct != "" {
			base := ct
			if i := strings.Index(base, ";"); i >= 0 {
				base = strings.TrimSpace(base[:i])
			}
			if !strings.EqualFold(base, mime) {
				respondError(c, apperr.Validation("Content-Type 与预签名声明不一致"))
				return
			}
		}
		data, err := io.ReadAll(io.LimitReader(c.Request.Body, size+1))
		if err != nil || int64(len(data)) > size {
			respondError(c, apperr.Validation("上传内容超过声明大小"))
			return
		}
		if int64(len(data)) != size {
			respondError(c, apperr.Validation("上传内容大小与声明不一致"))
			return
		}
		if _, err := local.Put(c.Request.Context(), key, mime, data); err != nil {
			writeAppError(c, err)
			return
		}
		c.Status(http.StatusNoContent)
	})
	r.GET("/media/*key", func(c *gin.Context) {
		key := strings.TrimPrefix(c.Param("key"), "/")
		data, mime, err := local.Get(c.Request.Context(), key)
		if err != nil {
			respondError(c, apperr.NotFound("媒体不存在"))
			return
		}
		c.Data(http.StatusOK, mime, data)
	})
}
