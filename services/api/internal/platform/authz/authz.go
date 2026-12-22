// Package authz 实现统一的权限校验（Authz.Require）：角色授权、作用域与权限点判定。
//
// 校验链（架构 §3.1）：
//   - 认证中间件解析 Bearer token → user + 有效 auth_session（并写入会话上下文）；
//   - Authz.Require(permission, scope) 以数据库 role_grant 为权威，校验角色、范围与 permissions_json；
//   - 资源归属校验（如 booking.merchant_id == 路径 merchant_id）由调用方传入 Scope 完成；
//   - 归属字段只来自路径参数或服务端查询结果，绝不取自客户端请求体。
//
// 角色语义（架构 §3.1）：
//   - platform_admin（scope platform）：覆盖平台下全部城市/商户；permissions_json 为空视为拥有全部权限，
//     非空时仅允许列出的权限点（如 billing.manage、flag.manage、agent.grant）；
//   - city_operator / city_agent（scope city）：覆盖被授予城市及该城市下商户；城市级权限点同理，
//     permissions_json 为空视为城市范围全部权限；city_agent 还必须关联该城市当前有效的 active 代理（agent_city）；
//   - merchant_owner（scope merchant）：本人商户全部资源与权限；
//   - merchant_staff（scope merchant）：按 permissions_json 限定事项；为空时默认 trade.redeem；
//   - customer：由 user 默认具备，不需要 role_grant。
//
// 授权撤销（role_grant.status=revoked）立即生效：Require 每次实时读取数据库，不使用跨请求缓存。
package authz

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// 角色常量（与 role_grant.role 枚举一致）。
const (
	RolePlatformAdmin = "platform_admin"
	RoleCityOperator  = "city_operator"
	RoleCityAgent     = "city_agent"
	RoleMerchantOwner = "merchant_owner"
	RoleMerchantStaff = "merchant_staff"
	RoleCustomer      = "customer"
)

// 作用域类型（与 role_grant.scope_type 一致）。
const (
	ScopePlatform = "platform"
	ScopeCity     = "city"
	ScopeMerchant = "merchant"
)

// 权限点（架构 §3.1；敏感操作按 permissions_json 细分）。
const (
	PermBillingManage  = "billing.manage"
	PermFlagManage     = "flag.manage"
	PermAgentGrant     = "agent.grant"
	PermTradeRedeem    = "trade.redeem"
	PermTradeRefund    = "trade.refund"
	PermContentPublish = "content.publish"
	PermSessionEdit    = "session.edit"
)

// 拒绝原因（用于审计与日志，不作为客户端错误码）。
const (
	DenyNoGrant     = "no_grant"
	DenyScope       = "scope_mismatch"
	DenyPermission  = "permission_missing"
	DenyAgentCity   = "agent_city_inactive"
	DenyUnknownRole = "unknown_role"
)

// defaultStaffPermissions 与 user 模块保持一致：merchant_staff 未配置 permissions_json 时的默认权限点。
var defaultStaffPermissions = []string{PermTradeRedeem}

// Scope 是一次授权校验的目标范围（来自路径参数或服务端资源查询，绝不取自请求体）。
// 空字段表示该维度未限定（例如 /v1/merchant/sessions 不带 merchant_id 时仅要求存在有效商户授权）。
type Scope struct {
	PlatformID string
	CityID     string
	MerchantID string
}

// GrantRow 是 role_grant 的只读投影（权限判定权威数据）。
type GrantRow struct {
	ID              string
	UserID          string
	Role            string
	ScopeType       string
	ScopeID         string
	PermissionsJSON []byte
}

// Store 提供授权数据的只读查询（DB 实现见 DBStore；单测可注入内存实现）。
type Store interface {
	// ListActiveGrants 返回用户全部生效授权（status='active'）。
	ListActiveGrants(ctx context.Context, userID string) ([]GrantRow, error)
	// HasActiveAgentCity 判断用户是否关联指定城市当前有效的 active 代理。
	HasActiveAgentCity(ctx context.Context, userID, cityID string, now time.Time) (bool, error)
}

// DBStore 基于 GORM 读取 role_grant / agent_city。
//
// 规则要求写操作实时读取 role_grant；本实现不缓存，每次 Require 直接查询数据库，保证撤权立即生效。
type DBStore struct {
	gdb *gorm.DB
}

// NewDBStore 构造数据库授权存储。
func NewDBStore(gdb *gorm.DB) *DBStore { return &DBStore{gdb: gdb} }

// ListActiveGrants 查询用户全部生效授权（按授予时间升序）。
func (s *DBStore) ListActiveGrants(ctx context.Context, userID string) ([]GrantRow, error) {
	if s == nil || s.gdb == nil {
		return nil, nil
	}
	conn := db.Conn(ctx, s.gdb)
	if conn == nil {
		return nil, nil
	}
	rows, err := conn.Raw(
		"SELECT `id`, `user_id`, `role`, `scope_type`, `scope_id`, `permissions_json` "+
			"FROM `role_grant` WHERE `user_id` = ? AND `status` = 'active' ORDER BY `created_at` ASC, `id` ASC",
		userID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GrantRow
	for rows.Next() {
		var r GrantRow
		var perms []byte
		if err := rows.Scan(&r.ID, &r.UserID, &r.Role, &r.ScopeType, &r.ScopeID, &perms); err != nil {
			return nil, err
		}
		r.PermissionsJSON = append([]byte(nil), perms...)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// HasActiveAgentCity 判断用户是否关联指定城市当前有效的 active 代理（与 user 模块 SQL 语义一致）。
func (s *DBStore) HasActiveAgentCity(ctx context.Context, userID, cityID string, now time.Time) (bool, error) {
	if s == nil || s.gdb == nil || cityID == "" {
		return false, nil
	}
	conn := db.Conn(ctx, s.gdb)
	if conn == nil {
		return false, nil
	}
	var count int64
	const q = "SELECT COUNT(*) FROM `agent` AS a JOIN `agent_city` AS ac ON ac.`agent_id` = a.`id` " +
		"WHERE a.`user_id` = ? AND a.`status` = 'active' AND ac.`city_id` = ? AND ac.`status` = 'active' " +
		"AND ac.`valid_from` <= ? AND (ac.`valid_to` IS NULL OR ac.`valid_to` > ?)"
	if err := conn.Raw(q, userID, cityID, now, now).Scan(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// Check 描述一次权限校验的要求。
type Check struct {
	// Roles 是允许的角色集合；为空表示任意有效会话（含仅具备默认 customer 的用户）。
	Roles []string
	// Permission 是需要的权限点（为空表示仅校验角色与范围）。
	Permission string
	// Scope 是目标资源范围（来自路径参数/服务端查询，不取自请求体）。
	Scope Scope
	// AllowPlatformAdmin 为 true 时 platform_admin（scope platform）可代用（如 /v1/agent/*）。
	AllowPlatformAdmin bool
	// RequireAgentCity 为 true 时 city_agent 必须关联有效 active 代理城市（agent_city）。
	RequireAgentCity bool
}

// Decision 是一次权限校验的结果（用于审计与上下文）。
type Decision struct {
	Allowed     bool
	GrantID     string
	Role        string
	ScopeType   string
	ScopeID     string
	Permissions []string
	Reason      string
}

// Authorizer 执行 Authz.Require 权限判定。
type Authorizer struct {
	store Store
	clk   func() time.Time
}

// NewAuthorizer 使用给定 Store 构造授权校验器。
func NewAuthorizer(store Store) *Authorizer {
	return &Authorizer{store: store, clk: func() time.Time { return time.Now().UTC() }}
}

// NewDBAuthorizer 使用数据库构造授权校验器；gdb 为 nil 时 Require 放行（未配置，nil-safe）。
func NewDBAuthorizer(gdb *gorm.DB) *Authorizer {
	if gdb == nil {
		return &Authorizer{clk: func() time.Time { return time.Now().UTC() }}
	}
	return NewAuthorizer(NewDBStore(gdb))
}

// SetClock 覆盖时钟（单测用）。
func (a *Authorizer) SetClock(fn func() time.Time) {
	if fn != nil {
		a.clk = fn
	}
}

// Require 校验用户对指定检查项的权限：允许返回 (decision, nil)，拒绝返回 (decision, 403 FORBIDDEN)。
// 数据库错误归一为 503 DEPENDENCY_UNAVAILABLE（不泄露底层错误）。
func (a *Authorizer) Require(ctx context.Context, userID string, chk Check) (*Decision, *apperr.E) {
	if a == nil || a.store == nil {
		// 未配置存储（无 DB 的契约测试/健康检查场景）：放行并标记空决策。
		return &Decision{Allowed: true, Reason: "not_configured"}, nil
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return &Decision{Reason: DenyNoGrant}, apperr.Unauthenticated("缺少认证令牌")
	}
	grants, err := a.store.ListActiveGrants(ctx, userID)
	if err != nil {
		return &Decision{Reason: "store_error"}, apperr.DependencyUnavailable("依赖服务不可用")
	}
	// 无角色要求：任意有效会话可访问（customer 由 user 默认具备）。
	if len(chk.Roles) == 0 {
		return &Decision{Allowed: true, Role: RoleCustomer, Reason: "authenticated"}, nil
	}

	var reason string
	// 优先按 Roles 顺序匹配；同级下优先范围完全命中的授权。
	candidates := make([]GrantRow, 0, len(grants))
	for _, role := range chk.Roles {
		for _, g := range grants {
			if g.Role == role {
				candidates = append(candidates, g)
			}
		}
	}
	// platform_admin 代用（放在其他角色之后，避免覆盖更贴近资源的授权）。
	if chk.AllowPlatformAdmin && !containsString(chk.Roles, RolePlatformAdmin) {
		for _, g := range grants {
			if g.Role == RolePlatformAdmin && g.ScopeType == ScopePlatform {
				candidates = append(candidates, g)
			}
		}
	}

	for _, g := range candidates {
		if g.ScopeType == "" {
			continue
		}
		if !scopeMatches(g, chk.Scope) {
			reason = DenyScope
			continue
		}
		if g.Role == RoleCityAgent && chk.RequireAgentCity {
			ok, err := a.store.HasActiveAgentCity(ctx, userID, g.ScopeID, a.now())
			if err != nil {
				return &Decision{Reason: "store_error"}, apperr.DependencyUnavailable("依赖服务不可用")
			}
			if !ok {
				reason = DenyAgentCity
				continue
			}
		}
		perms, present := effectivePermissions(g)
		if chk.Permission != "" && !present(chk.Permission) {
			reason = DenyPermission
			continue
		}
		return &Decision{
			Allowed:     true,
			GrantID:     g.ID,
			Role:        g.Role,
			ScopeType:   g.ScopeType,
			ScopeID:     g.ScopeID,
			Permissions: perms,
			Reason:      "grant",
		}, nil
	}
	if reason == "" {
		reason = DenyNoGrant
	}
	return &Decision{Reason: reason}, apperr.Forbidden("没有操作权限")
}

func (a *Authorizer) now() time.Time {
	if a != nil && a.clk != nil {
		return a.clk()
	}
	return time.Now().UTC()
}

// scopeMatches 判断授权范围是否覆盖目标范围。
//   - platform 授权覆盖一切；
//   - city 授权覆盖 CityID 为空（未限定具体城市，如城市工作台列表）或等于授予城市的请求；
//   - merchant 授权覆盖 MerchantID 为空（未限定具体商户）或等于授予商户的请求；
//   - 目标范围与授权类型不匹配（例如城市授权访问指定商户）一律不覆盖。
func scopeMatches(g GrantRow, sc Scope) bool {
	switch g.ScopeType {
	case ScopePlatform:
		if g.ScopeID != "" {
			return false
		}
		if sc.PlatformID != "" && sc.PlatformID != g.ScopeID {
			return false
		}
		return true
	case ScopeCity:
		if g.ScopeID == "" {
			return false
		}
		if sc.MerchantID != "" && sc.CityID == "" {
			// 只给出商户而未给出城市，无法证明城市授权覆盖该商户。
			return false
		}
		return sc.CityID == "" || sc.CityID == g.ScopeID
	case ScopeMerchant:
		if g.ScopeID == "" {
			return false
		}
		if sc.CityID != "" && sc.MerchantID == "" {
			return false
		}
		return sc.MerchantID == "" || sc.MerchantID == g.ScopeID
	default:
		return false
	}
}

// effectivePermissions 返回授权对应的有效权限点集合与判断函数。
//   - platform_admin / city_operator / city_agent：permissions_json 为空视为全部权限，非空仅限列出项；
//   - merchant_owner：全部商户权限；
//   - merchant_staff：permissions_json 非空仅限列出项，为空默认 [trade.redeem]；
//   - customer：无显式权限点。
func effectivePermissions(g GrantRow) ([]string, func(string) bool) {
	raw := parsePermissions(g.PermissionsJSON)
	switch g.Role {
	case RolePlatformAdmin, RoleCityOperator, RoleCityAgent:
		if len(raw) == 0 {
			return nil, func(string) bool { return true }
		}
		set := toSet(raw)
		return raw, func(p string) bool { return set[p] }
	case RoleMerchantOwner:
		return nil, func(string) bool { return true }
	case RoleMerchantStaff:
		if len(raw) == 0 {
			raw = append([]string(nil), defaultStaffPermissions...)
		}
		set := toSet(raw)
		return raw, func(p string) bool { return set[p] }
	default:
		return nil, func(string) bool { return false }
	}
}

func parsePermissions(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	cleaned := out[:0]
	for _, p := range out {
		if p = strings.TrimSpace(p); p != "" {
			cleaned = append(cleaned, p)
		}
	}
	if len(cleaned) == 0 {
		return nil
	}
	return cleaned
}

func toSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// ValidateGrant 校验一条授权记录的基本合法性（测试/诊断辅助）。
func ValidateGrant(g GrantRow) error {
	if strings.TrimSpace(g.UserID) == "" {
		return errors.New("authz: user_id 不能为空")
	}
	switch g.Role {
	case RolePlatformAdmin, RoleCityOperator, RoleCityAgent, RoleMerchantOwner, RoleMerchantStaff, RoleCustomer:
	default:
		return errors.New("authz: role 非法")
	}
	return nil
}

// MergeScope 合并两个范围的未限定字段（路径参数优先，其次资源查询结果）。
func MergeScope(base, override Scope) Scope {
	out := base
	if override.PlatformID != "" {
		out.PlatformID = override.PlatformID
	}
	if override.CityID != "" {
		out.CityID = override.CityID
	}
	if override.MerchantID != "" {
		out.MerchantID = override.MerchantID
	}
	return out
}

// SortedPermissions 返回权限点副本（按字典序，便于审计与测试断言）。
func SortedPermissions(perms []string) []string {
	if len(perms) == 0 {
		return nil
	}
	out := append([]string(nil), perms...)
	sort.Strings(out)
	return out
}

// String 返回决策的简短描述（日志/审计用）。
func (d *Decision) String() string {
	if d == nil {
		return "nil"
	}
	if !d.Allowed {
		return "deny:" + d.Reason
	}
	if d.Role == "" {
		return "allow:" + d.Reason
	}
	return "allow:" + d.Role + ":" + d.Reason
}
