package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// SessionResolver 基于 auth_session 的 Bearer 令牌解析器（httpapi.TokenResolver 实现）。
//
// 令牌为不透明随机串，DB 仅存 SHA-256 十六进制摘要（auth_session.token_hash）。
// 解析链：令牌摘要 → 未吊销且未过期的 auth_session → user 状态必须为 active → 有效 role_grant 角色列表。
// 冻结用户（status=frozen）或会话被吊销时立即返回 401 UNAUTHENTICATED。
type SessionResolver struct {
	repo *user.Repo
	now  func() time.Time
}

var _ httpapi.TokenResolver = (*SessionResolver)(nil)

// NewSessionResolver 构造会话解析器；gdb 为 nil 时返回 nil（由 httpapi.Auth 使用占位解析器）。
func NewSessionResolver(gdb *gorm.DB) *SessionResolver {
	if gdb == nil {
		return nil
	}
	return &SessionResolver{
		repo: user.NewRepo(gdb),
		now:  func() time.Time { return time.Now().UTC() },
	}
}

// SetClock 覆盖时钟（测试便利）。
func (r *SessionResolver) SetClock(fn func() time.Time) {
	if fn != nil {
		r.now = fn
	}
}

// HashToken 返回令牌的 SHA-256 十六进制摘要（auth_session.token_hash 存储口径）。
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Resolve 将 Bearer 令牌解析为会话；有效会话滑动续期（expires_at = now + 30 天，更新 last_seen_at）。
func (r *SessionResolver) Resolve(ctx context.Context, token string) (*httpapi.Session, error) {
	now := r.now()
	hash := HashToken(token)
	sess, err := r.repo.GetActiveSessionByTokenHash(ctx, hash, now)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if sess == nil {
		return nil, apperr.Unauthenticated("令牌无效或已过期")
	}
	u, err := r.repo.GetUserByID(ctx, sess.UserID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if u == nil || u.Status != user.StatusActive {
		return nil, apperr.Unauthenticated("登录状态已失效")
	}
	// 滑动续期：仅对有效会话与 active 用户执行；冻结/失效用户的会话不续期。
	if err := r.repo.TouchSession(ctx, sess.ID, now, now.Add(user.SessionTTL)); err != nil {
		return nil, dberr.Map(err, "", "")
	}
	sess.ExpiresAt = now.Add(user.SessionTTL)
	sess.LastSeenAt = &now
	grants, err := r.repo.ListActiveRoleGrantsByUser(ctx, sess.UserID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	roles := make([]string, 0, len(grants)+1)
	seen := map[string]bool{}
	for _, g := range grants {
		if g.Role == "" || seen[g.Role] {
			continue
		}
		seen[g.Role] = true
		roles = append(roles, g.Role)
	}
	// 顾客为认证用户的默认角色（架构 §3.1：customer 为 user 默认具备）。
	if !seen[authz.RoleCustomer] {
		roles = append(roles, authz.RoleCustomer)
	}
	return &httpapi.Session{UserID: u.ID, Roles: roles, TokenID: sess.ID}, nil
}

// RuntimeDeps 返回 T05 运行时依赖（授权器、功能开关解析器、试点白名单校验器），供 main 装配 httpapi.Deps。
// gdb 为 nil 时返回零值（对应中间件完全 no-op）。overrides 来自环境变量 FEATURE_<KEY> 覆盖。
func RuntimeDeps(gdb *gorm.DB, overrides map[string]bool) (authorizer *authz.Authorizer, flags *featureflag.Resolver, checker httpapi.PilotChecker) {
	if gdb == nil {
		return nil, nil, nil
	}
	authorizer = authz.NewDBAuthorizer(gdb)
	flags = featureflag.NewResolver(gdb, overrides)
	checker = pilot.NewChecker(gdb, flags)
	return authorizer, flags, checker
}
