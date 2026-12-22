package user

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/builtin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// 领域状态常量（与迁移 CHECK 约束一致）。
const (
	StatusActive  = "active"
	StatusFrozen  = "frozen"
	StatusRevoked = "revoked"

	FollowStatusNone       = "none"
	FollowStatusFollowed   = "followed"
	FollowStatusUnfollowed = "unfollowed"

	ScopePlatform = "platform"
	ScopeCity     = "city"
	ScopeMerchant = "merchant"

	RolePlatformAdmin = "platform_admin"
	RoleCityOperator  = "city_operator"
	RoleCityAgent     = "city_agent"
	RoleMerchantOwner = "merchant_owner"
	RoleMerchantStaff = "merchant_staff"
	RoleCustomer      = "customer"

	merchantStatusActive = "active"

	// IdentityProviderPassword 仅用于 seed/测试写入的 password 身份；登录（T06）校验。
	IdentityProviderPassword = "password"

	// 说明字段最大长度（与迁移列定义一致）。
	maxReasonLen   = 255
	maxNameLen     = 128
	maxCategoryLen = 64
	maxDescLen     = 512
	maxAddressLen  = 255
	maxPhoneLen    = 32
)

// 实体名（用于审计 target_type）。
const (
	EntityUser             = "user"
	EntityUserIdentity     = "user_identity"
	EntityRoleGrant        = "role_grant"
	EntityMerchantCustomer = "merchant_customer"
	EntityMerchant         = "merchant"
)

// 商户员工权限点（架构 §3.1：merchant_staff 按 permissions_json 限定事项；首期至少支持核销与场次查看）。
const (
	PermTradeRedeem    = "trade.redeem"
	PermContentPublish = "content.publish"
	PermSessionEdit    = "session.edit"
)

var (
	roleOrder = []string{
		RolePlatformAdmin, RoleCityOperator, RoleCityAgent,
		RoleMerchantOwner, RoleMerchantStaff, RoleCustomer,
	}
	validGrantRoles = map[string]struct{}{
		RolePlatformAdmin: {}, RoleCityOperator: {}, RoleCityAgent: {},
		RoleMerchantOwner: {}, RoleMerchantStaff: {}, RoleCustomer: {},
	}
	validScopeTypes = map[string]struct{}{
		ScopePlatform: {}, ScopeCity: {}, ScopeMerchant: {},
	}
	allowedStaffPermissions = map[string]struct{}{
		PermTradeRedeem: {}, PermContentPublish: {}, PermSessionEdit: {},
	}
	defaultOwnerPermissions = []string{PermSessionEdit, PermTradeRedeem, PermContentPublish}
	defaultStaffPermissions = []string{PermTradeRedeem}
	validBindProviders      = map[string]struct{}{
		"phone": {}, "wechat_miniapp": {}, "wechat_oa": {},
	}
)

// Page 是服务层分页参数（已校验）。
type Page struct {
	Page     int
	PageSize int
}

// Offset 返回 SQL OFFSET。
func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }

// Limit 返回 SQL LIMIT。
func (p Page) Limit() int { return p.PageSize }

// Actor 是执行写操作的主体信息（来自认证会话）。
type Actor struct {
	ID        string
	Role      string
	RequestID string
	IP        string
}

func (a Actor) event(scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	return audit.Event{
		ActorID:    a.ID,
		ActorType:  audit.ActorTypeUser,
		ActorRole:  a.Role,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Before:     before,
		After:      after,
		RequestID:  a.RequestID,
		IP:         a.IP,
	}
}

// MerchantContext 是 /v1/auth/me 的商户工作台上下文。
type MerchantContext struct {
	MerchantID   string
	MerchantName string
	Role         string
	Permissions  []string
}

// AuthMe 是 /v1/auth/me 的聚合结果。
type AuthMe struct {
	User            User
	Roles           []string
	Permissions     []string
	MerchantContext *MerchantContext
}

// MerchantAccess 是当前用户在商户范围的有效授权上下文（DB role_grant 为权威）。
type MerchantAccess struct {
	UserID      string
	MerchantID  string
	GrantID     string
	Role        string
	Permissions []string
}

// IsOwner 判断是否商户所有者（全部商户资源写权限）。
func (a MerchantAccess) IsOwner() bool { return a.Role == RoleMerchantOwner }

// BindInput 是绑定另一登录方式的输入；ExternalSubject 必须由调用方完成提供方验证（T06）。
type BindInput struct {
	Provider        string
	AppID           string
	ExternalSubject string
	ConfirmMerge    bool
}

// MerchantProfilePatch 是商户资料 PATCH 的字段集合（只含资料字段，不含归属/状态）。
type MerchantProfilePatch struct {
	SetName bool
	Name    string

	SetCategory bool
	Category    *string

	SetDescription bool
	Description    *string

	SetAddress bool
	Address    *string

	SetPhone bool
	Phone    *string

	SetLat bool
	Lat    *float64

	SetLng bool
	Lng    *float64
}

// StaffInput 是新增员工授权的输入。
type StaffInput struct {
	UserID         string
	Phone          string
	Role           string
	Permissions    []string
	PermissionsSet bool
	Reason         string
}

// StaffPatch 是修改员工授权的输入。
type StaffPatch struct {
	Permissions    []string
	PermissionsSet bool
	Reason         string
}

// GrantInput 是平台授予角色授权的输入。
type GrantInput struct {
	Role      string
	ScopeType string
	ScopeID   string
	Reason    string
}

// Service 是 user 模块对外暴露的业务接口（架构 §8.1）。
type Service interface {
	// 认证与身份
	Login(ctx context.Context, in LoginInput) (*LoginResult, error)
	ExchangeLoginCode(ctx context.Context, provider, appID, code string) (string, error)
	GetAuthMe(ctx context.Context, userID string) (*AuthMe, error)
	ListIdentities(ctx context.Context, userID string) ([]UserIdentity, error)
	BindIdentity(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error)
	UnbindIdentity(ctx context.Context, actor Actor, userID, identityID string) error
	Logout(ctx context.Context, userID, sessionID string) error

	// 授权判定（DB role_grant 为权威）
	AuthorizePlatformAdmin(ctx context.Context, userID string) error
	ResolveMerchantAccess(ctx context.Context, userID string) (*MerchantAccess, error)

	// 顾客关注
	FollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error
	UnfollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error
	ListFollows(ctx context.Context, userID string, page Page) ([]MerchantRef, int64, error)

	// 商户资料与员工
	GetMerchantProfile(ctx context.Context, userID string) (*MerchantRef, error)
	UpdateMerchantProfile(ctx context.Context, actor Actor, userID string, p MerchantProfilePatch) (*MerchantRef, error)
	ListMerchantStaff(ctx context.Context, userID string) ([]RoleGrant, error)
	AddMerchantStaff(ctx context.Context, actor Actor, userID string, in StaffInput) (*RoleGrant, error)
	UpdateMerchantStaff(ctx context.Context, actor Actor, userID, grantID string, p StaffPatch) (*RoleGrant, error)
	RemoveMerchantStaff(ctx context.Context, actor Actor, userID, grantID string) error

	// 平台管理
	ListUsers(ctx context.Context, q string, page Page) ([]User, int64, error)
	FreezeUser(ctx context.Context, actor Actor, userID, reason string) (*User, error)
	UnfreezeUser(ctx context.Context, actor Actor, userID string) (*User, error)
	ListRoleGrants(ctx context.Context, f RoleGrantFilter, page Page) ([]RoleGrant, int64, error)
	GrantRole(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error)
	RevokeRoleGrant(ctx context.Context, actor Actor, grantID, reason string) (*RoleGrant, error)
}

type service struct {
	repo     *Repo
	gdb      *gorm.DB
	clk      clock.Clock
	registry *channel.Registry
	limiter  *RateLimiter
}

// NewService 构造 user 服务。clk 为空时使用系统时钟。
// 登录依赖使用默认值：默认渠道适配器集合（微信未配置时明确返回 CHANNEL_UNAUTHORIZED）与进程内限流器。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock) Service {
	return NewServiceWithOptions(repo, gdb, clk, ServiceOptions{})
}

// NewServiceWithOptions 构造 user 服务并注入登录依赖（渠道适配器注册表、限流器）。
func NewServiceWithOptions(repo *Repo, gdb *gorm.DB, clk clock.Clock, opts ServiceOptions) Service {
	if clk == nil {
		clk = clock.System{}
	}
	reg := opts.Registry
	if reg == nil {
		reg = builtin.NewDefaultRegistry(builtin.WeChatConfig{})
	}
	limiter := opts.Limiter
	if limiter == nil {
		limiter = NewRateLimiter(func() time.Time { return clk.Now().UTC() })
	}
	return &service{repo: repo, gdb: gdb, clk: clk, registry: reg, limiter: limiter}
}

func (s *service) now() time.Time { return s.clk.Now().UTC() }

func validationErr(message string, fields map[string]string) *apperr.E {
	e := apperr.Validation(message)
	if len(fields) > 0 {
		list := make([]map[string]string, 0, len(fields))
		for k, v := range fields {
			list = append(list, map[string]string{"field": k, "message": v})
		}
		e = e.WithDetails(map[string]any{"fields": list})
	}
	return e
}

func blankToNil(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func trimSpace(s string) string { return strings.TrimSpace(s) }

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// normalizeText 去除首尾空白；空串视为清空（nil）。
func normalizeText(p *string) *string {
	if p == nil {
		return nil
	}
	return blankToNil(p)
}

// ---- 授权判定 ----

// activeUser 读取用户并校验其为 active；不存在或已冻结返回 401。
func (s *service) activeUser(ctx context.Context, userID string) (*User, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if u == nil || u.Status != StatusActive {
		return nil, apperr.Unauthenticated("登录状态已失效")
	}
	return u, nil
}

// AuthorizePlatformAdmin 以 DB role_grant 为权威校验平台管理员授权（T05 Authz 落地前的 T04 守卫）。
func (s *service) AuthorizePlatformAdmin(ctx context.Context, userID string) error {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return err
	}
	g, err := s.repo.GetActiveGrant(ctx, userID, RolePlatformAdmin, ScopePlatform, "")
	if err != nil {
		return dberr.Map(err, "", "")
	}
	if g == nil {
		return apperr.Forbidden("没有操作权限")
	}
	return nil
}

// ResolveMerchantAccess 解析当前用户生效的商户范围授权（优先 merchant_owner，其次 merchant_staff）。
func (s *service) ResolveMerchantAccess(ctx context.Context, userID string) (*MerchantAccess, error) {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return nil, err
	}
	grants, err := s.repo.ListActiveMerchantGrants(ctx, userID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	var chosen *RoleGrant
	for i := range grants {
		if grants[i].Role == RoleMerchantOwner {
			chosen = &grants[i]
			break
		}
	}
	if chosen == nil && len(grants) > 0 {
		chosen = &grants[0]
	}
	if chosen == nil || chosen.ScopeID == "" {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return &MerchantAccess{
		UserID:      userID,
		MerchantID:  chosen.ScopeID,
		GrantID:     chosen.ID,
		Role:        chosen.Role,
		Permissions: effectivePermissions(chosen.Role, chosen.PermissionsJSON),
	}, nil
}

func effectivePermissions(role string, raw []byte) []string {
	if perms := parsePermissions(raw); len(perms) > 0 {
		return perms
	}
	if role == RoleMerchantOwner {
		return append([]string(nil), defaultOwnerPermissions...)
	}
	return append([]string(nil), defaultStaffPermissions...)
}

// ---- 认证与身份 ----

// GetAuthMe 返回当前用户、生效角色、权限点与商户工作台上下文（全部以 DB 为准）。
func (s *service) GetAuthMe(ctx context.Context, userID string) (*AuthMe, error) {
	u, err := s.activeUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	grants, err := s.repo.ListActiveRoleGrantsByUser(ctx, userID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	roleSet := map[string]struct{}{RoleCustomer: {}}
	permSet := map[string]struct{}{}
	var merchantGrants []RoleGrant
	for _, g := range grants {
		roleSet[g.Role] = struct{}{}
		if g.Role == RoleMerchantOwner || g.Role == RoleMerchantStaff {
			merchantGrants = append(merchantGrants, g)
		}
		if strings.EqualFold(g.ScopeType, ScopeMerchant) || g.Role == RoleMerchantOwner || g.Role == RoleMerchantStaff {
			for _, p := range effectivePermissions(g.Role, g.PermissionsJSON) {
				permSet[p] = struct{}{}
			}
		} else {
			for _, p := range parsePermissions(g.PermissionsJSON) {
				permSet[p] = struct{}{}
			}
		}
	}
	me := &AuthMe{User: *u}
	for _, r := range roleOrder {
		if _, ok := roleSet[r]; ok {
			me.Roles = append(me.Roles, r)
		}
	}
	me.Permissions = make([]string, 0, len(permSet))
	for p := range permSet {
		me.Permissions = append(me.Permissions, p)
	}
	sort.Strings(me.Permissions)

	if len(merchantGrants) > 0 {
		var chosen *RoleGrant
		for i := range merchantGrants {
			if merchantGrants[i].Role == RoleMerchantOwner {
				chosen = &merchantGrants[i]
				break
			}
		}
		if chosen == nil {
			chosen = &merchantGrants[0]
		}
		m, err := s.repo.GetMerchantByID(ctx, chosen.ScopeID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if m != nil {
			me.MerchantContext = &MerchantContext{
				MerchantID:   m.ID,
				MerchantName: m.Name,
				Role:         chosen.Role,
				Permissions:  effectivePermissions(chosen.Role, chosen.PermissionsJSON),
			}
		}
	}
	return me, nil
}

// ListIdentities 返回当前用户已绑定的全部登录方式。
func (s *service) ListIdentities(ctx context.Context, userID string) ([]UserIdentity, error) {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := s.repo.ListIdentitiesByUser(ctx, userID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return rows, nil
}

// BindIdentity 将已验证的提供方身份绑定到当前用户。
// 规则：必须显式确认；不同 provider 的 external_subject 永不自动合并；
// 已绑定到其他用户的身份返回 409；已绑定到当前用户返回 409。
func (s *service) BindIdentity(ctx context.Context, actor Actor, userID string, in BindInput) (*UserIdentity, error) {
	if !in.ConfirmMerge {
		return nil, validationErr("绑定身份需用户显式确认", map[string]string{"confirm_merge": "必须为 true"})
	}
	provider := strings.TrimSpace(in.Provider)
	if _, ok := validBindProviders[provider]; !ok {
		return nil, validationErr("不支持的身份提供方", map[string]string{"provider": "仅支持 phone/wechat_miniapp/wechat_oa"})
	}
	appID := strings.TrimSpace(in.AppID)
	subject := strings.TrimSpace(in.ExternalSubject)
	if subject == "" {
		return nil, validationErr("external_subject 不能为空", map[string]string{"external_subject": "必填"})
	}
	if runeLen(subject) > 191 {
		return nil, validationErr("external_subject 长度不能超过 191 个字符", map[string]string{"external_subject": "长度超出限制"})
	}
	if provider == "phone" {
		if appID != "" {
			return nil, validationErr("phone 身份不支持 app_id", map[string]string{"app_id": "必须为空"})
		}
	} else if appID == "" {
		return nil, validationErr("微信类身份必须提供 app_id", map[string]string{"app_id": "必填"})
	}
	if runeLen(appID) > 64 {
		return nil, validationErr("app_id 长度不能超过 64 个字符", map[string]string{"app_id": "长度超出限制"})
	}

	var out *UserIdentity
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		u, err := s.repo.LockUserByID(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if u == nil || u.Status != StatusActive {
			return apperr.Unauthenticated("登录状态已失效")
		}
		existing, err := s.repo.GetIdentityByKey(ctx, provider, appID, subject)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if existing != nil {
			if existing.UserID == userID {
				return apperr.Conflict("该登录方式已绑定到当前账号")
			}
			// 不同 provider / 不同 external_subject 永不自动合并。
			return apperr.Conflict("该身份已绑定到其他账号，不会自动合并；请由用户显式操作")
		}
		now := s.now()
		row := &UserIdentity{
			ID:              idgen.NewAt(now, nil),
			UserID:          userID,
			Provider:        provider,
			AppID:           appID,
			ExternalSubject: subject,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := s.repo.CreateIdentity(ctx, row); err != nil {
			return dberr.Map(err, "该登录方式已被绑定", "")
		}
		ev := actor.event(EntityUser, userID, "auth.identity.bind", EntityUserIdentity, row.ID, nil, identitySnapshot(*row))
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UnbindIdentity 解绑当前用户的一个登录身份；至少保留一种登录方式。
func (s *service) UnbindIdentity(ctx context.Context, actor Actor, userID, identityID string) error {
	if strings.TrimSpace(identityID) == "" {
		return apperr.NotFound("登录身份不存在")
	}
	return db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		u, err := s.repo.LockUserByID(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if u == nil || u.Status != StatusActive {
			return apperr.Unauthenticated("登录状态已失效")
		}
		ident, err := s.repo.GetIdentityByID(ctx, identityID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		// 非本人身份统一返回 404，避免枚举。
		if ident == nil || ident.UserID != userID {
			return apperr.NotFound("登录身份不存在")
		}
		count, err := s.repo.CountIdentitiesByUser(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if count <= 1 {
			return apperr.Conflict("至少需要保留一种登录方式")
		}
		if err := s.repo.DeleteIdentity(ctx, identityID); err != nil {
			return dberr.Map(err, "", "")
		}
		ev := actor.event(EntityUser, userID, "auth.identity.unbind", EntityUserIdentity, ident.ID, identitySnapshot(*ident), nil)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		return nil
	})
}

// Logout 吊销当前会话（幂等：会话已吊销/不存在时不报错）。
func (s *service) Logout(ctx context.Context, userID, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return nil
	}
	if _, err := s.repo.RevokeSessionByID(ctx, sessionID, userID, s.now()); err != nil {
		return dberr.Map(err, "", "")
	}
	return nil
}

// ---- 顾客关注 ----

// FollowMerchant 关注商户（幂等；写 merchant_customer.follow_status=followed）。
func (s *service) FollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return err
	}
	if strings.TrimSpace(merchantID) == "" {
		return apperr.NotFound("商户不存在")
	}
	return db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		m, err := s.repo.LockMerchantByID(ctx, merchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil || m.Status != merchantStatusActive {
			return apperr.NotFound("商户不存在")
		}
		now := s.now()
		mc, err := s.repo.GetMerchantCustomer(ctx, merchantID, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if mc == nil {
			row := &MerchantCustomer{
				ID:           idgen.NewAt(now, nil),
				MerchantID:   merchantID,
				UserID:       userID,
				FollowStatus: FollowStatusFollowed,
				FirstSeenAt:  now,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if err := s.repo.CreateMerchantCustomer(ctx, row); err != nil {
				if !dberr.IsDuplicate(err) {
					return dberr.Map(err, "", "")
				}
				// 并发下另一请求已创建关系行：转为更新。
				mc, err = s.repo.GetMerchantCustomer(ctx, merchantID, userID)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if mc == nil {
					return dberr.Map(err, "关注关系写入冲突", "")
				}
			} else {
				ev := actor.event(EntityMerchant, merchantID, "merchant_customer.follow", EntityMerchantCustomer, row.ID, nil,
					map[string]any{"merchant_id": merchantID, "user_id": userID, "follow_status": FollowStatusFollowed})
				return audit.Record(ctx, tx, ev)
			}
		}
		if mc.FollowStatus == FollowStatusFollowed {
			return nil // 幂等：已关注，不重复写审计
		}
		before := map[string]any{"follow_status": mc.FollowStatus}
		if err := s.repo.UpdateMerchantCustomerFollow(ctx, mc.ID, FollowStatusFollowed, now); err != nil {
			return dberr.Map(err, "", "")
		}
		ev := actor.event(EntityMerchant, merchantID, "merchant_customer.follow", EntityMerchantCustomer, mc.ID, before,
			map[string]any{"merchant_id": merchantID, "user_id": userID, "follow_status": FollowStatusFollowed})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		return nil
	})
}

// UnfollowMerchant 取消关注（幂等）。
func (s *service) UnfollowMerchant(ctx context.Context, actor Actor, userID, merchantID string) error {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return err
	}
	if strings.TrimSpace(merchantID) == "" {
		return apperr.NotFound("商户不存在")
	}
	return db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		m, err := s.repo.GetMerchantByID(ctx, merchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil {
			return apperr.NotFound("商户不存在")
		}
		mc, err := s.repo.GetMerchantCustomer(ctx, merchantID, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if mc == nil || mc.FollowStatus != FollowStatusFollowed {
			return nil // 幂等：未关注则无需变更
		}
		now := s.now()
		before := map[string]any{"follow_status": mc.FollowStatus}
		if err := s.repo.UpdateMerchantCustomerFollow(ctx, mc.ID, FollowStatusUnfollowed, now); err != nil {
			return dberr.Map(err, "", "")
		}
		ev := actor.event(EntityMerchant, merchantID, "merchant_customer.unfollow", EntityMerchantCustomer, mc.ID, before,
			map[string]any{"merchant_id": merchantID, "user_id": userID, "follow_status": FollowStatusUnfollowed})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		return nil
	})
}

// ListFollows 返回当前用户关注的 active 商户分页列表。
func (s *service) ListFollows(ctx context.Context, userID string, page Page) ([]MerchantRef, int64, error) {
	if _, err := s.activeUser(ctx, userID); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.repo.ListFollowedMerchants(ctx, userID, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// ---- 商户资料与员工 ----

// GetMerchantProfile 返回当前用户所属商户的资料（owner/staff 均可读）。
func (s *service) GetMerchantProfile(ctx context.Context, userID string) (*MerchantRef, error) {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.GetMerchantByID(ctx, access.MerchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

// UpdateMerchantProfile 修改商户资料（仅 merchant_owner；不修改 city_id/owner_user_id/status/agent_id）。
func (s *service) UpdateMerchantProfile(ctx context.Context, actor Actor, userID string, p MerchantProfilePatch) (*MerchantRef, error) {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !access.IsOwner() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	actor.Role = access.Role

	// 字段校验（在事务外完成，避免持锁做无谓校验）。
	fields := map[string]string{}
	var name string
	if p.SetName {
		name = strings.TrimSpace(p.Name)
		if name == "" {
			fields["name"] = "不能为空"
		} else if runeLen(name) > maxNameLen {
			fields["name"] = "长度不能超过 128 个字符"
		}
	}
	checkOptionalLen := func(key string, v *string, max int) {
		if v != nil && runeLen(strings.TrimSpace(*v)) > max {
			fields[key] = "长度超出限制"
		}
	}
	if p.SetCategory {
		checkOptionalLen("category", p.Category, maxCategoryLen)
	}
	if p.SetDescription {
		checkOptionalLen("description", p.Description, maxDescLen)
	}
	if p.SetAddress {
		checkOptionalLen("address", p.Address, maxAddressLen)
	}
	if p.SetPhone {
		checkOptionalLen("phone", p.Phone, maxPhoneLen)
	}
	if p.SetLat && p.Lat != nil && (*p.Lat < -90 || *p.Lat > 90) {
		fields["lat"] = "纬度范围需在 [-90, 90]"
	}
	if p.SetLng && p.Lng != nil && (*p.Lng < -180 || *p.Lng > 180) {
		fields["lng"] = "经度范围需在 [-180, 180]"
	}
	if len(fields) > 0 {
		return nil, validationErr("请求参数校验失败", fields)
	}

	var out *MerchantRef
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockMerchantByID(ctx, access.MerchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("商户不存在")
		}
		before := merchantProfileSnapshot(cur)
		next := *cur
		if p.SetName {
			next.Name = name
		}
		if p.SetCategory {
			next.Category = normalizeText(p.Category)
		}
		if p.SetDescription {
			next.Description = normalizeText(p.Description)
		}
		if p.SetAddress {
			next.Address = normalizeText(p.Address)
		}
		if p.SetPhone {
			next.Phone = normalizeText(p.Phone)
		}
		if p.SetLat {
			next.Lat = p.Lat
		}
		if p.SetLng {
			next.Lng = p.Lng
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateMerchantProfile(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		ev := actor.event(EntityMerchant, next.ID, "merchant.update", EntityMerchant, next.ID, before, merchantProfileSnapshot(&next))
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListMerchantStaff 返回当前商户生效的员工授权（owner/staff 均可读）。
func (s *service) ListMerchantStaff(ctx context.Context, userID string) ([]RoleGrant, error) {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListMerchantStaff(ctx, access.MerchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return rows, nil
}

// AddMerchantStaff 为当前商户新增 merchant_staff 授权（仅 merchant_owner；发 role_grant）。
func (s *service) AddMerchantStaff(ctx context.Context, actor Actor, userID string, in StaffInput) (*RoleGrant, error) {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !access.IsOwner() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	actor.Role = access.Role

	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = RoleMerchantStaff
	}
	if role != RoleMerchantStaff {
		return nil, validationErr("仅支持通过员工接口授予 merchant_staff", map[string]string{"role": "仅支持 merchant_staff"})
	}
	var perms []string
	if in.PermissionsSet {
		normalized, perr := normalizeStaffPermissions(in.Permissions)
		if perr != nil {
			return nil, perr
		}
		perms = normalized
	} else {
		perms = append([]string(nil), defaultStaffPermissions...)
	}
	reason := strings.TrimSpace(in.Reason)
	if runeLen(reason) > maxReasonLen {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}

	targetUserID := strings.TrimSpace(in.UserID)
	phone := strings.TrimSpace(in.Phone)
	if targetUserID == "" && phone == "" {
		return nil, validationErr("必须提供 user_id 或 phone", map[string]string{"user_id": "user_id 与 phone 至少提供一项"})
	}
	if targetUserID == "" {
		rows, err := s.repo.FindUsersByPhone(ctx, phone)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		switch len(rows) {
		case 0:
			return nil, apperr.NotFound("用户不存在")
		case 1:
			targetUserID = rows[0].ID
		default:
			return nil, apperr.Conflict("手机号匹配到多个用户，请改用 user_id")
		}
	}

	var out *RoleGrant
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		m, err := s.repo.LockMerchantByID(ctx, access.MerchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil {
			return apperr.NotFound("商户不存在")
		}
		target, err := s.repo.LockUserByID(ctx, targetUserID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if target == nil {
			return apperr.NotFound("用户不存在")
		}
		if target.Status != StatusActive {
			return apperr.Conflict("目标用户已被冻结，无法授予员工权限")
		}
		existing, err := s.repo.GetActiveGrant(ctx, targetUserID, role, ScopeMerchant, access.MerchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if existing != nil {
			return apperr.Conflict("该用户已有生效的商户授权")
		}
		now := s.now()
		grant := &RoleGrant{
			ID:              idgen.NewAt(now, nil),
			UserID:          targetUserID,
			Role:            role,
			ScopeType:       ScopeMerchant,
			ScopeID:         access.MerchantID,
			Status:          StatusActive,
			PermissionsJSON: permissionsJSON(perms),
			Reason:          blankToNil(&reason),
			GrantedBy:       strPtr(actor.ID),
			GrantedAt:       now,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := s.repo.CreateRoleGrant(ctx, grant); err != nil {
			return dberr.Map(err, "该用户已有生效的商户授权", "")
		}
		ev := actor.event(EntityMerchant, access.MerchantID, "merchant.staff.grant", EntityRoleGrant, grant.ID, nil, roleGrantSnapshot(*grant))
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateMerchantStaff 修改本商户员工授权的 permissions_json（仅 merchant_owner；不可修改所有者授权）。
func (s *service) UpdateMerchantStaff(ctx context.Context, actor Actor, userID, grantID string, p StaffPatch) (*RoleGrant, error) {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !access.IsOwner() {
		return nil, apperr.Forbidden("没有操作权限")
	}
	actor.Role = access.Role
	if !p.PermissionsSet {
		return nil, validationErr("permissions 必填", map[string]string{"permissions": "必填"})
	}
	perms, perr := normalizeStaffPermissions(p.Permissions)
	if perr != nil {
		return nil, perr
	}
	reason := strings.TrimSpace(p.Reason)
	if runeLen(reason) > maxReasonLen {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}

	var out *RoleGrant
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		g, err := s.repo.LockRoleGrantByID(ctx, grantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		// 其他商户的授权统一 404，避免枚举。
		if g == nil || g.ScopeType != ScopeMerchant || g.ScopeID != access.MerchantID {
			return apperr.NotFound("员工授权不存在")
		}
		if g.Status != StatusActive {
			return apperr.Conflict("授权已撤销")
		}
		if g.Role != RoleMerchantStaff {
			return validationErr("商户所有者授权不可通过员工接口修改", map[string]string{"id": "不可修改所有者授权"})
		}
		before := roleGrantSnapshot(*g)
		now := s.now()
		raw := permissionsJSON(perms)
		if err := s.repo.UpdateRoleGrantPermissions(ctx, g.ID, raw, now); err != nil {
			return dberr.Map(err, "", "")
		}
		g.PermissionsJSON = raw
		g.UpdatedAt = now
		after := roleGrantSnapshot(*g)
		if reason != "" {
			after["reason"] = reason
		}
		ev := actor.event(EntityMerchant, access.MerchantID, "merchant.staff.update", EntityRoleGrant, g.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveMerchantStaff 撤销本商户的员工授权（仅 merchant_owner；不可撤销所有者授权；幂等）。
func (s *service) RemoveMerchantStaff(ctx context.Context, actor Actor, userID, grantID string) error {
	access, err := s.ResolveMerchantAccess(ctx, userID)
	if err != nil {
		return err
	}
	if !access.IsOwner() {
		return apperr.Forbidden("没有操作权限")
	}
	actor.Role = access.Role
	return db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		g, err := s.repo.LockRoleGrantByID(ctx, grantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if g == nil || g.ScopeType != ScopeMerchant || g.ScopeID != access.MerchantID {
			return apperr.NotFound("员工授权不存在")
		}
		if g.Role != RoleMerchantStaff {
			return validationErr("商户所有者授权不可撤销", map[string]string{"id": "不可撤销所有者授权"})
		}
		if g.Status != StatusActive {
			return nil // 幂等：已撤销
		}
		before := roleGrantSnapshot(*g)
		now := s.now()
		if err := s.repo.RevokeRoleGrant(ctx, g.ID, now, actor.ID, ""); err != nil {
			return dberr.Map(err, "", "")
		}
		after := roleGrantSnapshot(*g)
		after["status"] = StatusRevoked
		ev := actor.event(EntityMerchant, access.MerchantID, "merchant.staff.revoke", EntityRoleGrant, g.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		return nil
	})
}

// normalizeStaffPermissions 校验并去重员工权限点（仅允许 trade.redeem/content.publish/session.edit）。
func normalizeStaffPermissions(perms []string) ([]string, *apperr.E) {
	if len(perms) == 0 {
		return nil, validationErr("至少需要包含一个权限点", map[string]string{"permissions": "不能为空"})
	}
	seen := make(map[string]struct{}, len(perms))
	out := make([]string, 0, len(perms))
	for _, raw := range perms {
		p := strings.TrimSpace(raw)
		if _, ok := allowedStaffPermissions[p]; !ok {
			return nil, validationErr("包含不支持的权限点", map[string]string{
				"permissions": "仅支持 trade.redeem、content.publish、session.edit",
			})
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	return out, nil
}

// ---- 平台管理：用户 ----

// ListUsers 分页查询用户（q 匹配昵称/展示名/手机号）。
func (s *service) ListUsers(ctx context.Context, q string, page Page) ([]User, int64, error) {
	rows, total, err := s.repo.ListUsers(ctx, q, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// FreezeUser 冻结用户：status=frozen，并立即吊销其全部未吊销会话（auth_session.revoked_at 置位）。
func (s *service) FreezeUser(ctx context.Context, actor Actor, userID, reason string) (*User, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, validationErr("冻结原因必填", map[string]string{"reason": "必填"})
	}
	if runeLen(reason) > maxReasonLen {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *User
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		u, err := s.repo.LockUserByID(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if u == nil {
			return apperr.NotFound("用户不存在")
		}
		if u.Status == StatusFrozen {
			return apperr.Conflict("用户已处于冻结状态")
		}
		before := map[string]any{"status": u.Status}
		now := s.now()
		if err := s.repo.UpdateUserStatus(ctx, u.ID, StatusFrozen, now); err != nil {
			return dberr.Map(err, "", "")
		}
		revoked, err := s.repo.RevokeActiveSessionsByUser(ctx, u.ID, now)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		after := map[string]any{"status": StatusFrozen, "revoked_sessions": revoked, "reason": reason}
		ev := actor.event(ScopePlatform, "", "user.freeze", EntityUser, u.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		u.Status = StatusFrozen
		u.UpdatedAt = now
		out = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UnfreezeUser 解冻用户：status=active（不恢复已吊销会话，用户需重新登录）。
func (s *service) UnfreezeUser(ctx context.Context, actor Actor, userID string) (*User, error) {
	var out *User
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		u, err := s.repo.LockUserByID(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if u == nil {
			return apperr.NotFound("用户不存在")
		}
		if u.Status == StatusActive {
			return apperr.Conflict("用户未被冻结")
		}
		before := map[string]any{"status": u.Status}
		now := s.now()
		if err := s.repo.UpdateUserStatus(ctx, u.ID, StatusActive, now); err != nil {
			return dberr.Map(err, "", "")
		}
		after := map[string]any{"status": StatusActive}
		ev := actor.event(ScopePlatform, "", "user.unfreeze", EntityUser, u.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		u.Status = StatusActive
		u.UpdatedAt = now
		out = u
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- 平台管理：角色授权 ----

// ListRoleGrants 分页查询角色授权（含已撤销历史）。
func (s *service) ListRoleGrants(ctx context.Context, f RoleGrantFilter, page Page) ([]RoleGrant, int64, error) {
	if f.ScopeType != nil {
		v := strings.TrimSpace(*f.ScopeType)
		if v != "" {
			if _, ok := validScopeTypes[v]; !ok {
				return nil, 0, validationErr("scope_type 参数非法", map[string]string{"scope_type": "仅支持 platform/city/merchant"})
			}
			f.ScopeType = &v
		}
	}
	rows, total, err := s.repo.ListRoleGrants(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// GrantRole 平台授予角色授权。
// 规则：角色集合以 DB CHECK 为准（6 种，不支持 content_creator）；范围仅 platform/city/merchant；
// 角色与 scope_type 必须匹配；platform 范围 scope_id 为空串；city_agent 需先有该城市有效代理授权；
// 相同 (user, role, scope) 的生效授权唯一（active_key 生成列兜底）。
func (s *service) GrantRole(ctx context.Context, actor Actor, userID string, in GrantInput) (*RoleGrant, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, validationErr("user_id 必填", map[string]string{"user_id": "必填"})
	}
	role := strings.TrimSpace(in.Role)
	if _, ok := validGrantRoles[role]; !ok {
		return nil, validationErr("角色不合法", map[string]string{"role": "仅支持 platform_admin/city_operator/city_agent/merchant_owner/merchant_staff/customer"})
	}
	if role == RoleCustomer {
		return nil, validationErr("customer 角色由用户默认具备，无需手工授予", map[string]string{"role": "不支持手工授予 customer"})
	}
	scopeType := strings.TrimSpace(in.ScopeType)
	if _, ok := validScopeTypes[scopeType]; !ok {
		return nil, validationErr("scope_type 不合法", map[string]string{"scope_type": "仅支持 platform/city/merchant"})
	}
	scopeID := strings.TrimSpace(in.ScopeID)
	expectedScope := map[string]string{
		RolePlatformAdmin: ScopePlatform,
		RoleCityOperator:  ScopeCity,
		RoleCityAgent:     ScopeCity,
		RoleMerchantOwner: ScopeMerchant,
		RoleMerchantStaff: ScopeMerchant,
	}[role]
	if expectedScope != scopeType {
		return nil, validationErr("角色与 scope_type 不匹配", map[string]string{"scope_type": "该角色要求 scope_type=" + expectedScope})
	}
	if scopeType == ScopePlatform {
		if scopeID != "" {
			return nil, validationErr("platform 范围不得指定 scope_id", map[string]string{"scope_id": "platform 范围必须为空"})
		}
	} else if scopeID == "" {
		return nil, validationErr("scope_id 必填", map[string]string{"scope_id": "必填"})
	}
	reason := strings.TrimSpace(in.Reason)
	if runeLen(reason) > maxReasonLen {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}

	var perms []string
	switch role {
	case RoleMerchantOwner:
		perms = append([]string(nil), defaultOwnerPermissions...)
	case RoleMerchantStaff:
		perms = append([]string(nil), defaultStaffPermissions...)
	}

	var out *RoleGrant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		u, err := s.repo.LockUserByID(ctx, userID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if u == nil {
			return apperr.NotFound("用户不存在")
		}
		if u.Status != StatusActive {
			return apperr.Conflict("用户已被冻结，无法授予角色")
		}
		now := s.now()
		switch scopeType {
		case ScopeCity:
			ok, err := s.repo.CityExists(ctx, scopeID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !ok {
				return apperr.NotFound("城市不存在")
			}
			if role == RoleCityAgent {
				ok, err := s.repo.HasActiveAgentCityForUser(ctx, userID, scopeID, now)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if !ok {
					return apperr.RuleViolation("city_agent 授权前需先为该用户配置该城市的有效代理授权")
				}
			}
		case ScopeMerchant:
			m, err := s.repo.GetMerchantByID(ctx, scopeID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if m == nil {
				return apperr.NotFound("商户不存在")
			}
		}
		existing, err := s.repo.GetActiveGrant(ctx, userID, role, scopeType, scopeID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if existing != nil {
			return apperr.Conflict("该用户已具备相同的生效授权")
		}
		grant := &RoleGrant{
			ID:              idgen.NewAt(now, nil),
			UserID:          userID,
			Role:            role,
			ScopeType:       scopeType,
			ScopeID:         scopeID,
			Status:          StatusActive,
			PermissionsJSON: permissionsJSON(perms),
			Reason:          blankToNil(&reason),
			GrantedBy:       strPtr(actor.ID),
			GrantedAt:       now,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := s.repo.CreateRoleGrant(ctx, grant); err != nil {
			return dberr.Map(err, "该用户已具备相同的生效授权", "")
		}
		scope := ScopePlatform
		auditScopeID := ""
		if scopeType != ScopePlatform {
			scope = scopeType
			auditScopeID = scopeID
		}
		ev := actor.event(scope, auditScopeID, "role_grant.grant", EntityRoleGrant, grant.ID, nil, roleGrantSnapshot(*grant))
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeRoleGrant 撤销角色授权（写 audit；active_key 置 NULL 后同一授权可重新授予，历史留痕保留）。
func (s *service) RevokeRoleGrant(ctx context.Context, actor Actor, grantID, reason string) (*RoleGrant, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, validationErr("撤销原因必填", map[string]string{"reason": "必填"})
	}
	if runeLen(reason) > maxReasonLen {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *RoleGrant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		g, err := s.repo.LockRoleGrantByID(ctx, grantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if g == nil {
			return apperr.NotFound("授权不存在")
		}
		if g.Status != StatusActive {
			return apperr.Conflict("授权已撤销")
		}
		before := roleGrantSnapshot(*g)
		now := s.now()
		if err := s.repo.RevokeRoleGrant(ctx, g.ID, now, actor.ID, reason); err != nil {
			return dberr.Map(err, "", "")
		}
		g.Status = StatusRevoked
		g.RevokedAt = &now
		g.RevokedBy = strPtr(actor.ID)
		g.RevokeReason = strPtr(reason)
		g.UpdatedAt = now
		scope := ScopePlatform
		auditScopeID := ""
		if g.ScopeType != ScopePlatform {
			scope = g.ScopeType
			auditScopeID = g.ScopeID
		}
		after := roleGrantSnapshot(*g)
		after["revoke_reason"] = reason
		ev := actor.event(scope, auditScopeID, "role_grant.revoke", EntityRoleGrant, g.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return dberr.Map(err, "", "")
		}
		out = g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- 审计快照 ----

// maskIdentitySubject 对身份标识脱敏后再写入审计快照：手机号保留掩码形式，
// openid 等渠道主体仅保留稳定哈希前缀，避免审计日志中出现明文手机号/openid（架构 §6.1）。
func maskIdentitySubject(provider, subject string) string {
	if strings.TrimSpace(subject) == "" {
		return ""
	}
	if provider == "phone" {
		if m := phoneMasked(&subject); m != nil {
			return *m
		}
		return "****"
	}
	sum := sha256.Sum256([]byte(subject))
	return "sha256:" + hex.EncodeToString(sum[:])[:12]
}

func identitySnapshot(row UserIdentity) map[string]any {
	return map[string]any{
		"id":                        row.ID,
		"user_id":                   row.UserID,
		"provider":                  row.Provider,
		"app_id":                    row.AppID,
		"external_subject":          maskIdentitySubject(row.Provider, row.ExternalSubject),
		"external_subject_redacted": true,
	}
}

func roleGrantSnapshot(g RoleGrant) map[string]any {
	var scopeID any
	if g.ScopeType != ScopePlatform {
		scopeID = g.ScopeID
	}
	var perms any
	if p := parsePermissions(g.PermissionsJSON); len(p) > 0 {
		perms = p
	}
	return map[string]any{
		"id":               g.ID,
		"user_id":          g.UserID,
		"role":             g.Role,
		"scope_type":       g.ScopeType,
		"scope_id":         scopeID,
		"status":           g.Status,
		"permissions_json": perms,
	}
}

func merchantProfileSnapshot(m *MerchantRef) map[string]any {
	return map[string]any{
		"id":            m.ID,
		"platform_id":   m.PlatformID,
		"city_id":       m.CityID,
		"owner_user_id": m.OwnerUserID,
		"name":          m.Name,
		"category":      m.Category,
		"description":   m.Description,
		"address":       m.Address,
		"phone":         m.Phone,
		"lat":           m.Lat,
		"lng":           m.Lng,
		"agent_id":      m.AgentID,
		"status":        m.Status,
	}
}
