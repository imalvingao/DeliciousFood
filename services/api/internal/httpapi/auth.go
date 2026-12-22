package httpapi

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

const (
	ctxSession      = "multica.session"
	ctxAuthResolver = "multica.auth_resolver"
)

// Session 是认证中间件解析出的会话上下文（token → user + 角色；完整校验由 T06 接入）。
type Session struct {
	UserID string
	// Roles 是 role_grant 的有效角色列表（如 platform_admin / merchant_owner / customer）。
	Roles []string
	// TokenID 是会话标识（auth_session.id），用于日志与吊销追踪。
	TokenID string
}

// HasRole 判断会话是否具备任一指定角色。
func (s *Session) HasRole(roles ...string) bool {
	if s == nil {
		return false
	}
	for _, want := range roles {
		for _, got := range s.Roles {
			if got == want {
				return true
			}
		}
	}
	return false
}

// TokenResolver 将 Bearer 令牌解析为会话；T06 以 auth_session 查询实现，当前默认返回 UNAUTHENTICATED 占位。
type TokenResolver interface {
	Resolve(ctx context.Context, token string) (*Session, error)
}

// TokenResolverFunc 允许以函数适配 TokenResolver（测试/装配便利）。
type TokenResolverFunc func(ctx context.Context, token string) (*Session, error)

// Resolve 实现 TokenResolver。
func (f TokenResolverFunc) Resolve(ctx context.Context, token string) (*Session, error) {
	return f(ctx, token)
}

// placeholderTokenResolver 是 T02 的占位实现：尚未接入会话存储，任何令牌均视为无效。
type placeholderTokenResolver struct{}

func (placeholderTokenResolver) Resolve(_ context.Context, _ string) (*Session, error) {
	return nil, apperr.Unauthenticated("令牌无效或已过期")
}

// SessionFrom 返回认证中间件写入的会话。
func SessionFrom(c *gin.Context) (*Session, bool) {
	if v, ok := c.Get(ctxSession); ok {
		if s, ok := v.(*Session); ok && s != nil {
			return s, true
		}
	}
	return nil, false
}

// OptionalSession 返回当前请求的可选会话：公开端点若携带了合法 Bearer 令牌，则解析出会话；
// 未携带、令牌非法或路由未经过认证中间件时返回 (nil, false)，不产生 401/403。
func OptionalSession(c *gin.Context) (*Session, bool) {
	if sess, ok := SessionFrom(c); ok {
		return sess, true
	}
	v, ok := c.Get(ctxAuthResolver)
	if !ok {
		return nil, false
	}
	resolver, _ := v.(TokenResolver)
	if resolver == nil {
		return nil, false
	}
	token, ok := bearerToken(c.GetHeader("Authorization"))
	if !ok {
		return nil, false
	}
	sess, err := resolver.Resolve(c.Request.Context(), token)
	if err != nil || sess == nil || sess.UserID == "" {
		return nil, false
	}
	return sess, true
}

// bearerToken 解析 Authorization: Bearer <token>（scheme 大小写不敏感）。
func bearerToken(header string) (string, bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", false
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}

// Auth 中间件：对 OpenAPI 中声明的受保护操作（非 PublicOperations）解析 Bearer 令牌并写入会话。
//
// 公开操作（security: []）与未在 OpenAPI 中注册的路由直接放行；受保护操作缺少/非法令牌返回 401 UNAUTHENTICATED。
func Auth(resolver TokenResolver) gin.HandlerFunc {
	if resolver == nil {
		resolver = placeholderTokenResolver{}
	}
	return func(c *gin.Context) {
		// 记录解析器以便公开路由通过 OptionalSession 读取可选会话。
		c.Set(ctxAuthResolver, resolver)
		route := c.FullPath()
		key := c.Request.Method + " " + route
		if route == "" {
			c.Next()
			return
		}
		if _, ok := AllOperations[key]; !ok {
			c.Next()
			return
		}
		if _, public := PublicOperations[key]; public {
			c.Next()
			return
		}
		header := c.GetHeader("Authorization")
		if strings.TrimSpace(header) == "" {
			respondError(c, apperr.Unauthenticated("缺少认证令牌"))
			return
		}
		token, ok := bearerToken(header)
		if !ok {
			respondError(c, apperr.Unauthenticated("认证令牌格式不正确"))
			return
		}
		sess, err := resolver.Resolve(c.Request.Context(), token)
		if err != nil {
			writeAppError(c, err)
			return
		}
		if sess == nil || sess.UserID == "" {
			respondError(c, apperr.Unauthenticated("令牌无效或已过期"))
			return
		}
		c.Set(ctxSession, sess)
		c.Next()
	}
}

// RequireRoles 返回角色守卫中间件（权限骨架；细粒度 Authz.Require 由 T05 实现）：
// 无会话返回 401 UNAUTHENTICATED，角色不匹配返回 403 FORBIDDEN。
func RequireRoles(roles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		sess, ok := SessionFrom(c)
		if !ok {
			respondError(c, apperr.Unauthenticated("缺少认证令牌"))
			return
		}
		if len(roles) > 0 && !sess.HasRole(roles...) {
			respondError(c, apperr.Forbidden("没有操作权限"))
			return
		}
		c.Next()
	}
}
