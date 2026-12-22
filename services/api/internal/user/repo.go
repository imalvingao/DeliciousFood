package user

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装 user 模块的 GORM 查询；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// ---- user ----

// GetUserByID 按主键查询用户（不存在返回 nil, nil）。
func (r *Repo) GetUserByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := r.conn(ctx).Where("id = ?", id).First(&u).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// LockUserByID 以 FOR UPDATE 按主键锁定用户行。
func (r *Repo) LockUserByID(ctx context.Context, id string) (*User, error) {
	var u User
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&u).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// CreateUser 插入用户（seed 与测试使用）。
func (r *Repo) CreateUser(ctx context.Context, u *User) error {
	return r.conn(ctx).Create(u).Error
}

// UpdateUserStatus 更新用户状态。
func (r *Repo) UpdateUserStatus(ctx context.Context, id, status string, now time.Time) error {
	return r.conn(ctx).Model(&User{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "updated_at": now}).Error
}

// FindUsersByPhone 按手机号精确匹配用户（按创建时间升序；手机号列非唯一，调用方需处理多于 1 条的歧义）。
func (r *Repo) FindUsersByPhone(ctx context.Context, phone string) ([]User, error) {
	var rows []User
	if err := r.conn(ctx).Where("phone = ?", phone).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// escapeLike 转义 LIKE 通配符（配合 ESCAPE '\\' 使用）。
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ListUsers 分页查询用户；q 非空时按昵称/展示名/手机号模糊匹配。
func (r *Repo) ListUsers(ctx context.Context, q string, offset, limit int) ([]User, int64, error) {
	base := func() *gorm.DB {
		tx := r.conn(ctx).Model(&User{})
		if s := strings.TrimSpace(q); s != "" {
			like := "%" + escapeLike(s) + "%"
			tx = tx.Where("nickname LIKE ? ESCAPE '\\\\' OR display_name LIKE ? ESCAPE '\\\\' OR phone LIKE ? ESCAPE '\\\\'", like, like, like)
		}
		return tx
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []User
	if err := base().Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- user_identity ----

// ListIdentitiesByUser 查询用户的全部登录身份（按绑定时间升序）。
func (r *Repo) ListIdentitiesByUser(ctx context.Context, userID string) ([]UserIdentity, error) {
	var rows []UserIdentity
	if err := r.conn(ctx).Where("user_id = ?", userID).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetIdentityByID 按主键查询身份（不存在返回 nil, nil）。
func (r *Repo) GetIdentityByID(ctx context.Context, id string) (*UserIdentity, error) {
	var row UserIdentity
	err := r.conn(ctx).Where("id = ?", id).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// GetIdentityByKey 按自然键 (provider, app_id, external_subject) 查询身份。
func (r *Repo) GetIdentityByKey(ctx context.Context, provider, appID, subject string) (*UserIdentity, error) {
	var row UserIdentity
	err := r.conn(ctx).Where("provider = ? AND app_id = ? AND external_subject = ?", provider, appID, subject).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CountIdentitiesByUser 统计用户已绑定的登录方式数量。
func (r *Repo) CountIdentitiesByUser(ctx context.Context, userID string) (int64, error) {
	var n int64
	if err := r.conn(ctx).Model(&UserIdentity{}).Where("user_id = ?", userID).Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// CreateIdentity 插入用户身份。
func (r *Repo) CreateIdentity(ctx context.Context, row *UserIdentity) error {
	return r.conn(ctx).Create(row).Error
}

// DeleteIdentity 物理删除用户身份（解绑）。
func (r *Repo) DeleteIdentity(ctx context.Context, id string) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&UserIdentity{}).Error
}

// ---- auth_session ----

// CreateSession 插入认证会话（仅存令牌 SHA-256 摘要，不存明文）。
func (r *Repo) CreateSession(ctx context.Context, s *AuthSession) error {
	return r.conn(ctx).Create(s).Error
}

// TouchSession 滑动续期：更新 last_seen_at 与 expires_at（仅未吊销会话）。
func (r *Repo) TouchSession(ctx context.Context, sessionID string, now, expiresAt time.Time) error {
	return r.conn(ctx).Model(&AuthSession{}).
		Where("id = ? AND revoked_at IS NULL", sessionID).
		Updates(map[string]any{"last_seen_at": now, "expires_at": expiresAt, "updated_at": now}).Error
}

// RevokeSessionByID 吊销指定用户的指定会话；返回受影响行数（已吊销/不存在为 0）。
func (r *Repo) RevokeSessionByID(ctx context.Context, sessionID, userID string, now time.Time) (int64, error) {
	res := r.conn(ctx).Model(&AuthSession{}).
		Where("id = ? AND user_id = ? AND revoked_at IS NULL", sessionID, userID).
		Updates(map[string]any{"revoked_at": now, "updated_at": now})
	return res.RowsAffected, res.Error
}

// RevokeActiveSessionsByUser 吊销用户全部未吊销会话（冻结用户时立即失效）；返回受影响行数。
func (r *Repo) RevokeActiveSessionsByUser(ctx context.Context, userID string, now time.Time) (int64, error) {
	res := r.conn(ctx).Model(&AuthSession{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Updates(map[string]any{"revoked_at": now, "updated_at": now})
	return res.RowsAffected, res.Error
}

// GetActiveSessionByTokenHash 按令牌摘要查询有效会话（未吊销且未过期）；不存在返回 nil, nil。
func (r *Repo) GetActiveSessionByTokenHash(ctx context.Context, tokenHash string, now time.Time) (*AuthSession, error) {
	var s AuthSession
	err := r.conn(ctx).
		Where("token_hash = ? AND revoked_at IS NULL AND expires_at > ?", tokenHash, now).
		First(&s).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// ---- merchant_customer ----

// GetMerchantCustomer 按 (merchant_id, user_id) 查询商户-顾客关系。
func (r *Repo) GetMerchantCustomer(ctx context.Context, merchantID, userID string) (*MerchantCustomer, error) {
	var row MerchantCustomer
	err := r.conn(ctx).Where("merchant_id = ? AND user_id = ?", merchantID, userID).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CreateMerchantCustomer 插入商户-顾客关系。
func (r *Repo) CreateMerchantCustomer(ctx context.Context, row *MerchantCustomer) error {
	return r.conn(ctx).Create(row).Error
}

// UpdateMerchantCustomerFollow 更新关注状态。
func (r *Repo) UpdateMerchantCustomerFollow(ctx context.Context, id, status string, now time.Time) error {
	return r.conn(ctx).Model(&MerchantCustomer{}).Where("id = ?", id).
		Updates(map[string]any{"follow_status": status, "updated_at": now}).Error
}

// ListFollowedMerchants 分页查询用户关注的 active 商户（按关注关系最近更新时间倒序）。
func (r *Repo) ListFollowedMerchants(ctx context.Context, userID string, offset, limit int) ([]MerchantRef, int64, error) {
	base := func() *gorm.DB {
		return r.conn(ctx).Table("merchant AS m").
			Joins("JOIN merchant_customer AS mc ON mc.merchant_id = m.id").
			Where("mc.user_id = ? AND mc.follow_status = ? AND m.status = ?", userID, FollowStatusFollowed, "active")
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []MerchantRef
	if err := base().Select("m.*").Order("mc.updated_at DESC, mc.id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- role_grant ----

// CreateRoleGrant 插入角色授权（active_key 由数据库生成）。
func (r *Repo) CreateRoleGrant(ctx context.Context, g *RoleGrant) error {
	return r.conn(ctx).Create(g).Error
}

// GetRoleGrantByID 按主键查询授权（不存在返回 nil, nil）。
func (r *Repo) GetRoleGrantByID(ctx context.Context, id string) (*RoleGrant, error) {
	var g RoleGrant
	err := r.conn(ctx).Where("id = ?", id).First(&g).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// LockRoleGrantByID 以 FOR UPDATE 按主键锁定授权行。
func (r *Repo) LockRoleGrantByID(ctx context.Context, id string) (*RoleGrant, error) {
	var g RoleGrant
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&g).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// GetActiveGrant 按 (user, role, scope_type, scope_id) 查询当前生效授权（active_key 语义）。
func (r *Repo) GetActiveGrant(ctx context.Context, userID, role, scopeType, scopeID string) (*RoleGrant, error) {
	var g RoleGrant
	err := r.conn(ctx).Where("user_id = ? AND role = ? AND scope_type = ? AND scope_id = ? AND status = ?",
		userID, role, scopeType, scopeID, StatusActive).First(&g).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

// ListActiveRoleGrantsByUser 查询用户全部生效授权（按授予时间升序）。
func (r *Repo) ListActiveRoleGrantsByUser(ctx context.Context, userID string) ([]RoleGrant, error) {
	var rows []RoleGrant
	if err := r.conn(ctx).Where("user_id = ? AND status = ?", userID, StatusActive).
		Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListActiveMerchantGrants 查询用户生效的商户范围授权（merchant_owner / merchant_staff，按授予时间升序）。
func (r *Repo) ListActiveMerchantGrants(ctx context.Context, userID string) ([]RoleGrant, error) {
	var rows []RoleGrant
	if err := r.conn(ctx).
		Where("user_id = ? AND status = ? AND scope_type = ? AND role IN ?",
			userID, StatusActive, ScopeMerchant, []string{RoleMerchantOwner, RoleMerchantStaff}).
		Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListMerchantStaff 查询商户当前生效的员工授权（merchant_owner / merchant_staff）。
func (r *Repo) ListMerchantStaff(ctx context.Context, merchantID string) ([]RoleGrant, error) {
	var rows []RoleGrant
	if err := r.conn(ctx).
		Where("scope_type = ? AND scope_id = ? AND status = ? AND role IN ?",
			ScopeMerchant, merchantID, StatusActive, []string{RoleMerchantOwner, RoleMerchantStaff}).
		Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// RoleGrantFilter 是授权列表过滤条件。
type RoleGrantFilter struct {
	UserID    *string
	ScopeType *string
}

// ListRoleGrants 分页查询授权（含已撤销历史，按创建时间倒序）。
func (r *Repo) ListRoleGrants(ctx context.Context, f RoleGrantFilter, offset, limit int) ([]RoleGrant, int64, error) {
	base := func() *gorm.DB {
		q := r.conn(ctx).Model(&RoleGrant{})
		if f.UserID != nil && strings.TrimSpace(*f.UserID) != "" {
			q = q.Where("user_id = ?", strings.TrimSpace(*f.UserID))
		}
		if f.ScopeType != nil && strings.TrimSpace(*f.ScopeType) != "" {
			q = q.Where("scope_type = ?", strings.TrimSpace(*f.ScopeType))
		}
		return q
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []RoleGrant
	if err := base().Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateRoleGrantPermissions 更新授权的 permissions_json。
func (r *Repo) UpdateRoleGrantPermissions(ctx context.Context, id string, perms []byte, now time.Time) error {
	return r.conn(ctx).Model(&RoleGrant{}).Where("id = ?", id).
		Updates(map[string]any{"permissions_json": nullableJSON(perms), "updated_at": now}).Error
}

// RevokeRoleGrant 将授权置为 revoked（保留记录留痕）。
func (r *Repo) RevokeRoleGrant(ctx context.Context, id string, now time.Time, by, reason string) error {
	return r.conn(ctx).Model(&RoleGrant{}).Where("id = ?", id).
		Updates(map[string]any{
			"status":        StatusRevoked,
			"revoked_at":    now,
			"revoked_by":    by,
			"revoke_reason": reason,
			"updated_at":    now,
		}).Error
}

// ---- 跨模块只读引用（merchant / city / agent / agent_city / audit_log） ----

// GetMerchantByID 读取商户只读投影（不存在返回 nil, nil）。
func (r *Repo) GetMerchantByID(ctx context.Context, id string) (*MerchantRef, error) {
	var m MerchantRef
	err := r.conn(ctx).Where("id = ?", id).First(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// LockMerchantByID 以 FOR UPDATE 读取商户只读投影。
func (r *Repo) LockMerchantByID(ctx context.Context, id string) (*MerchantRef, error) {
	var m MerchantRef
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// UpdateMerchantProfile 更新商户资料字段（不含归属 city_id/platform_id/owner_user_id/agent_id/status）。
func (r *Repo) UpdateMerchantProfile(ctx context.Context, m *MerchantRef) error {
	return r.conn(ctx).Model(&MerchantRef{}).Where("id = ?", m.ID).
		Updates(map[string]any{
			"name":        m.Name,
			"category":    m.Category,
			"description": m.Description,
			"address":     m.Address,
			"phone":       m.Phone,
			"lat":         m.Lat,
			"lng":         m.Lng,
			"updated_at":  m.UpdatedAt,
		}).Error
}

// CityExists 判断城市是否存在（只读跨表查询，不引入 org 包依赖）。
func (r *Repo) CityExists(ctx context.Context, id string) (bool, error) {
	var n int64
	if err := r.conn(ctx).Table("city").Where("id = ?", id).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// HasActiveAgentCityForUser 判断用户是否关联到某城市当前有效授权的 active 代理。
func (r *Repo) HasActiveAgentCityForUser(ctx context.Context, userID, cityID string, now time.Time) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("agent AS a").
		Joins("JOIN agent_city AS ac ON ac.agent_id = a.id").
		Where("a.user_id = ? AND a.status = ? AND ac.city_id = ? AND ac.status = ? AND ac.valid_from <= ? AND (ac.valid_to IS NULL OR ac.valid_to > ?)",
			userID, StatusActive, cityID, StatusActive, now, now).
		Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// HasAuditLogsByAction 判断是否存在指定动作的审计记录（测试/诊断用）。
func (r *Repo) HasAuditLogsByAction(ctx context.Context, action, targetID string) (bool, error) {
	var n int64
	if err := r.conn(ctx).Table("audit_log").Where("action = ? AND target_id = ?", action, targetID).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

func nullableJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}
