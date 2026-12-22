// Package pilot 实现试点白名单（pilot_whitelist）的入站校验与配置查询。
//
// 规则（架构 §3.2）：
//   - pilot.whitelist_only=true 时，顾客入口/下单需 user 在 pilot_whitelist（active、enabled 且未过期）；
//   - 分享 token 进入的微信用户自动记录并允许（user 白名单）；
//   - 商户/城市维度白名单用于商户/城市入口放行（merchant/city 命中即放行）；
//   - 未命中返回 403 WHITELIST_REQUIRED（apperr.WhitelistRequired）；
//   - 数据库不可用（gdb 为 nil）时 Checker 完全放行（nil-safe，便于无 DB 的契约测试/健康检查）。
package pilot

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// scope_type 枚举（与 pilot_whitelist CHECK 一致）。
const (
	ScopeCity     = "city"
	ScopeMerchant = "merchant"
	ScopeUser     = "user"
)

// Subject 描述一次白名单校验的主体（来自已认证会话、路径参数或资源查询，绝不取自请求体）。
type Subject struct {
	UserID     string
	MerchantID string
	CityID     string
}

// Checker 判定试点白名单。
type Checker struct {
	gdb *gorm.DB
	// resolver 为 nil 时按 pilot.whitelist_only 注册表默认 true 判定；仅当开关关闭时才放行。
	resolver *featureflag.Resolver
	clk      func() time.Time
}

// NewChecker 构造白名单校验器；gdb 为 nil 时 Checker 完全放行（nil-safe）。
func NewChecker(gdb *gorm.DB, resolver *featureflag.Resolver) *Checker {
	return &Checker{gdb: gdb, resolver: resolver, clk: func() time.Time { return time.Now().UTC() }}
}

// SetClock 覆盖时钟（单测用）。
func (c *Checker) SetClock(fn func() time.Time) {
	if fn != nil {
		c.clk = fn
	}
}

// Enabled 判断在当前作用域下是否仅白名单可访问。
func (c *Checker) Enabled(ctx context.Context, scope featureflag.Scope) bool {
	if c == nil || c.gdb == nil {
		return false
	}
	if c.resolver == nil {
		// 无解析器时用注册表默认（true → 仅白名单）。
		return featureflag.DefaultValue(featureflag.PilotWhitelistOnly)
	}
	return c.resolver.Enabled(ctx, scope, featureflag.PilotWhitelistOnly)
}

// Check 校验主体是否被允许访问。
//
// 返回 nil 表示允许（或白名单模式关闭、或数据库不可用）；否则返回 403 WHITELIST_REQUIRED，
// 并在 details.whitelist_scope 标明需匹配的主体类型（user/merchant/city）。
func (c *Checker) Check(ctx context.Context, scope featureflag.Scope, subj Subject) *apperr.E {
	if !c.Enabled(ctx, scope) {
		return nil
	}
	// 命中顺序：user → merchant → city（任一命中即放行）。
	if subj.UserID != "" {
		if ok, err := c.hasActive(ctx, ScopeUser, subj.UserID); err == nil && ok {
			return nil
		}
	}
	if subj.MerchantID != "" {
		if ok, err := c.hasActive(ctx, ScopeMerchant, subj.MerchantID); err == nil && ok {
			return nil
		}
	}
	if subj.CityID != "" {
		if ok, err := c.hasActive(ctx, ScopeCity, subj.CityID); err == nil && ok {
			return nil
		}
	}
	return apperr.WhitelistRequired("")
}

// CheckUser 是 Check 的便捷形式：仅校验用户维度（顾客入口/下单）。
func (c *Checker) CheckUser(ctx context.Context, scope featureflag.Scope, userID string) *apperr.E {
	return c.Check(ctx, scope, Subject{UserID: userID, MerchantID: scope.MerchantID, CityID: scope.CityID})
}

// hasActive 查询 (scope_type, scope_id) 是否命中有效白名单：
// status='active' AND enabled=1 AND (expires_at IS NULL OR expires_at > now)。
func (c *Checker) hasActive(ctx context.Context, scopeType, scopeID string) (bool, error) {
	if c == nil || c.gdb == nil || scopeID == "" {
		return false, nil
	}
	conn := db.Conn(ctx, c.gdb)
	if conn == nil {
		return false, nil
	}
	var count int64
	const q = "SELECT COUNT(*) FROM `pilot_whitelist` WHERE `scope_type` = ? AND `scope_id` = ? " +
		"AND `status` = 'active' AND `enabled` = 1 AND (`expires_at` IS NULL OR `expires_at` > ?)"
	if err := conn.WithContext(ctx).Raw(q, scopeType, scopeID, c.clk()).Scan(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// EnsureUser 将用户自动记录为有效白名单（用于经分享 token 进入的微信用户）。
// 已存在且有效的记录不重复写入；已存在但失效的记录恢复为 active/enabled。写入失败不影响主流程（由调用方决定日志）。
func (c *Checker) EnsureUser(ctx context.Context, userID, note, addedBy string) error {
	if c == nil || c.gdb == nil || strings.TrimSpace(userID) == "" {
		return nil
	}
	conn := db.Conn(ctx, c.gdb)
	if conn == nil {
		return nil
	}
	now := c.clk()
	const upsert = "INSERT INTO `pilot_whitelist` " +
		"(`id`, `scope_type`, `scope_id`, `status`, `enabled`, `expires_at`, `note`, `added_by`, `created_at`, `updated_at`) " +
		"VALUES (?, 'user', ?, 'active', 1, NULL, ?, ?, ?, ?) " +
		"ON DUPLICATE KEY UPDATE `status` = 'active', `enabled` = 1, `expires_at` = NULL, " +
		"`note` = COALESCE(VALUES(`note`), `note`), `updated_at` = VALUES(`updated_at`)"
	var noteArg any
	if strings.TrimSpace(note) != "" {
		noteArg = strings.TrimSpace(note)
	}
	var byArg any
	if strings.TrimSpace(addedBy) != "" {
		byArg = strings.TrimSpace(addedBy)
	}
	return conn.WithContext(ctx).Exec(upsert, idgen.New(), userID, noteArg, byArg, now, now).Error
}

// IsUserWhitelisted 返回用户是否在白名单中（供单测与调用方便捷判断）。
func (c *Checker) IsUserWhitelisted(ctx context.Context, userID string) bool {
	ok, err := c.hasActive(ctx, ScopeUser, userID)
	return err == nil && ok
}
