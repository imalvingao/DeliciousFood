package org

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装 org 模块的 GORM 查询；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// ---- platform ----

// GetPlatformByName 按名称查询平台。
func (r *Repo) GetPlatformByName(ctx context.Context, name string) (*Platform, error) {
	var p Platform
	err := r.conn(ctx).Where("name = ?", name).Order("created_at ASC, id ASC").First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// FirstPlatform 返回最早创建的平台（单平台占位实现中用于解析 platform_id）。
func (r *Repo) FirstPlatform(ctx context.Context) (*Platform, error) {
	var p Platform
	err := r.conn(ctx).Order("created_at ASC, id ASC").First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// CreatePlatform 插入平台。
func (r *Repo) CreatePlatform(ctx context.Context, p *Platform) error {
	return r.conn(ctx).Create(p).Error
}

// ---- city ----

// CreateCity 插入城市。
func (r *Repo) CreateCity(ctx context.Context, c *City) error {
	return r.conn(ctx).Create(c).Error
}

// GetCityByID 按主键查询城市（不存在返回 nil, nil）。
func (r *Repo) GetCityByID(ctx context.Context, id string) (*City, error) {
	var c City
	err := r.conn(ctx).Where("id = ?", id).First(&c).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// GetCityByCode 按 (platform_id, code) 自然键查询城市。
func (r *Repo) GetCityByCode(ctx context.Context, platformID, code string) (*City, error) {
	var c City
	err := r.conn(ctx).Where("platform_id = ? AND code = ?", platformID, code).First(&c).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CityFilter 是城市列表过滤条件。
type CityFilter struct {
	Status *string
	Code   *string
}

// ListCities 分页查询城市。
func (r *Repo) ListCities(ctx context.Context, f CityFilter, offset, limit int) ([]City, int64, error) {
	q := r.conn(ctx).Model(&City{})
	if f.Status != nil && strings.TrimSpace(*f.Status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(*f.Status))
	}
	if f.Code != nil && strings.TrimSpace(*f.Code) != "" {
		q = q.Where("code = ?", strings.TrimSpace(*f.Code))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []City
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ListActiveCities 返回全部 active 城市（公开列表，按创建时间升序）。
func (r *Repo) ListActiveCities(ctx context.Context) ([]City, error) {
	var rows []City
	if err := r.conn(ctx).Where("status = ?", StatusActive).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// UpdateCity 按主键更新城市全部可变字段。
func (r *Repo) UpdateCity(ctx context.Context, c *City) error {
	return r.conn(ctx).Model(&City{}).Where("id = ?", c.ID).
		Updates(map[string]any{
			"code":                      c.Code,
			"name":                      c.Name,
			"timezone":                  c.Timezone,
			"status":                    c.Status,
			"business_day_cutoff_hours": c.BusinessDayCutoffHours,
			"updated_at":                c.UpdatedAt,
		}).Error
}

// ---- merchant ----

// CreateMerchant 插入商户。
func (r *Repo) CreateMerchant(ctx context.Context, m *Merchant) error {
	return r.conn(ctx).Create(m).Error
}

// GetMerchantByID 按主键查询商户（不存在返回 nil, nil）。
func (r *Repo) GetMerchantByID(ctx context.Context, id string) (*Merchant, error) {
	var m Merchant
	err := r.conn(ctx).Where("id = ?", id).First(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// MerchantFilter 是商户列表过滤条件。
type MerchantFilter struct {
	CityID   *string
	Status   *string
	Platform string
}

// ListMerchants 分页查询商户。
func (r *Repo) ListMerchants(ctx context.Context, f MerchantFilter, offset, limit int) ([]Merchant, int64, error) {
	q := r.conn(ctx).Model(&Merchant{})
	if f.CityID != nil && strings.TrimSpace(*f.CityID) != "" {
		q = q.Where("city_id = ?", strings.TrimSpace(*f.CityID))
	}
	if f.Status != nil && strings.TrimSpace(*f.Status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(*f.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Merchant
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateMerchant 按主键更新商户全部可变字段。
func (r *Repo) UpdateMerchant(ctx context.Context, m *Merchant) error {
	return r.conn(ctx).Model(&Merchant{}).Where("id = ?", m.ID).
		Updates(map[string]any{
			"city_id":       m.CityID,
			"owner_user_id": m.OwnerUserID,
			"name":          m.Name,
			"category":      m.Category,
			"description":   m.Description,
			"address":       m.Address,
			"lat":           m.Lat,
			"lng":           m.Lng,
			"phone":         m.Phone,
			"agent_id":      m.AgentID,
			"status":        m.Status,
			"onboarded_at":  m.OnboardedAt,
			"updated_at":    m.UpdatedAt,
		}).Error
}

// ---- agent ----

// CreateAgent 插入代理。
func (r *Repo) CreateAgent(ctx context.Context, a *Agent) error {
	return r.conn(ctx).Create(a).Error
}

// GetAgentByID 按主键查询代理（不存在返回 nil, nil）。
func (r *Repo) GetAgentByID(ctx context.Context, id string) (*Agent, error) {
	var a Agent
	err := r.conn(ctx).Where("id = ?", id).First(&a).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// ListAgents 分页查询代理。
func (r *Repo) ListAgents(ctx context.Context, offset, limit int) ([]Agent, int64, error) {
	q := r.conn(ctx).Model(&Agent{})
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Agent
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// UpdateAgent 按主键更新代理全部可变字段。
func (r *Repo) UpdateAgent(ctx context.Context, a *Agent) error {
	return r.conn(ctx).Model(&Agent{}).Where("id = ?", a.ID).
		Updates(map[string]any{
			"user_id":       a.UserID,
			"name":          a.Name,
			"status":        a.Status,
			"contact_name":  a.ContactName,
			"contact_phone": a.ContactPhone,
			"updated_at":    a.UpdatedAt,
		}).Error
}

// ---- agent_city ----

// ListAgentCityIDs 返回代理当前有效（status=active 且窗口覆盖 now）的城市 ID 列表。
func (r *Repo) ListAgentCityIDs(ctx context.Context, agentID string) ([]string, error) {
	var ids []string
	err := r.conn(ctx).Model(&AgentCity{}).
		Where("agent_id = ? AND status = ? AND valid_to IS NULL", agentID, StatusActive).
		Order("valid_from ASC, id ASC").
		Pluck("city_id", &ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// LockAgentCityRows 以 FOR UPDATE 锁定某代理在某城市的全部授权行（用于时间窗不重叠校验）。
func (r *Repo) LockAgentCityRows(ctx context.Context, agentID, cityID string) ([]AgentCity, error) {
	var rows []AgentCity
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("agent_id = ? AND city_id = ?", agentID, cityID).
		Order("valid_from ASC, id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// GetAgentCityRow 查询某代理对某城市当前有效的授权行（valid_to IS NULL 且 status=active）。
func (r *Repo) GetAgentCityRow(ctx context.Context, agentID, cityID string) (*AgentCity, error) {
	var row AgentCity
	err := r.conn(ctx).Where("agent_id = ? AND city_id = ? AND valid_to IS NULL AND status = ?", agentID, cityID, StatusActive).
		Order("valid_from DESC, id DESC").First(&row).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CreateAgentCity 插入代理-城市授权行。
func (r *Repo) CreateAgentCity(ctx context.Context, row *AgentCity) error {
	return r.conn(ctx).Create(row).Error
}

// EndAgentCityRow 按主键结束单条授权行（valid_to 置为给定时间）。
func (r *Repo) EndAgentCityRow(ctx context.Context, id string, validTo time.Time, status string) error {
	return r.conn(ctx).Model(&AgentCity{}).Where("id = ?", id).
		Updates(map[string]any{"valid_to": validTo, "status": status, "updated_at": validTo}).Error
}

// DeleteAgentCityRow 按主键删除尚未开始的授权行。
func (r *Repo) DeleteAgentCityRow(ctx context.Context, id string) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&AgentCity{}).Error
}

// UserExists 判断用户是否存在（只读跨表查询，不引入 user 包依赖循环）。
func (r *Repo) UserExists(ctx context.Context, userID string) (bool, error) {
	var n int64
	if err := r.conn(ctx).Table("user").Where("id = ?", userID).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// EndAgentCityRows 结束某代理在某城市当前有效的授权行（valid_to=now, status=ended）。
func (r *Repo) EndAgentCityRows(ctx context.Context, agentID, cityID string, now time.Time, status string) error {
	return r.conn(ctx).Model(&AgentCity{}).
		Where("agent_id = ? AND city_id = ? AND valid_to IS NULL AND status = ?", agentID, cityID, StatusActive).
		Updates(map[string]any{"valid_to": now, "status": status, "updated_at": now}).Error
}

// HasActiveAgentCity 判断代理在给定城市是否有生效授权（valid_from <= at 且 valid_to 为空或 > at，且 status=active）。
func (r *Repo) HasActiveAgentCity(ctx context.Context, agentID, cityID string, at time.Time) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&AgentCity{}).
		Where("agent_id = ? AND city_id = ? AND status = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)",
			agentID, cityID, StatusActive, at, at).
		Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ---- merchant_agent_binding ----

// GetActiveBinding 查询商户当前有效绑定（valid_to IS NULL；由唯一生成列保证至多一条）。
func (r *Repo) GetActiveBinding(ctx context.Context, merchantID string) (*MerchantAgentBinding, error) {
	var b MerchantAgentBinding
	err := r.conn(ctx).Where("merchant_id = ? AND valid_to IS NULL", merchantID).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// LockActiveBinding 以 FOR UPDATE 锁定商户当前有效绑定（valid_to IS NULL）。
func (r *Repo) LockActiveBinding(ctx context.Context, merchantID string) (*MerchantAgentBinding, error) {
	var b MerchantAgentBinding
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("merchant_id = ? AND valid_to IS NULL", merchantID).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// EndActiveBindings 结束商户当前有效绑定（valid_to=now, status=ended）。
// 为避免同一时间戳下的 valid_to <= valid_from CHECK 冲突，valid_to 不小于 valid_from + 1ms
// （生成列 active_city_id 随 valid_to 置空，历史绑定保留发生时城市）。
func (r *Repo) EndActiveBindings(ctx context.Context, merchantID string, now time.Time) error {
	return r.conn(ctx).Model(&MerchantAgentBinding{}).
		Where("merchant_id = ? AND valid_to IS NULL", merchantID).
		Updates(map[string]any{
			"valid_to":   gorm.Expr("GREATEST(?, DATE_ADD(valid_from, INTERVAL 1000 MICROSECOND))", now),
			"status":     StatusEnded,
			"updated_at": now,
		}).Error
}

// CreateBinding 插入商户-代理绑定。
func (r *Repo) CreateBinding(ctx context.Context, b *MerchantAgentBinding) error {
	return r.conn(ctx).Create(b).Error
}

// ---- feature_flag ----

// GetFlag 按 (scope_type, scope_id, feature_key) 查询开关。
func (r *Repo) GetFlag(ctx context.Context, scopeType, scopeID, key string) (*FeatureFlag, error) {
	var f FeatureFlag
	err := r.conn(ctx).Where("scope_type = ? AND scope_id = ? AND feature_key = ?", scopeType, scopeID, key).First(&f).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// GetFlagByID 按主键查询开关。
func (r *Repo) GetFlagByID(ctx context.Context, id string) (*FeatureFlag, error) {
	var f FeatureFlag
	err := r.conn(ctx).Where("id = ?", id).First(&f).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// LockFlag 以 FOR UPDATE 按 (scope_type, scope_id, feature_key) 锁定开关行。
func (r *Repo) LockFlag(ctx context.Context, scopeType, scopeID, key string) (*FeatureFlag, error) {
	var f FeatureFlag
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("scope_type = ? AND scope_id = ? AND feature_key = ?", scopeType, scopeID, key).First(&f).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// LockFlagByID 以 FOR UPDATE 按主键锁定开关行。
func (r *Repo) LockFlagByID(ctx context.Context, id string) (*FeatureFlag, error) {
	var f FeatureFlag
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&f).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// CreateFlag 插入开关。
func (r *Repo) CreateFlag(ctx context.Context, f *FeatureFlag) error {
	return r.conn(ctx).Create(f).Error
}

// UpdateFlag 更新开关可变字段。
func (r *Repo) UpdateFlag(ctx context.Context, f *FeatureFlag) error {
	return r.conn(ctx).Model(&FeatureFlag{}).Where("id = ?", f.ID).
		Updates(map[string]any{
			"enabled":        f.Enabled,
			"killed":         f.Killed,
			"config_json":    nullableJSON(f.ConfigJSON),
			"config_version": f.ConfigVersion,
			"updated_by":     f.UpdatedBy,
			"updated_at":     f.UpdatedAt,
		}).Error
}

// ListFlags 按范围过滤查询开关（scope_type/scope_id 均可空）。
func (r *Repo) ListFlags(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error) {
	q := r.conn(ctx).Model(&FeatureFlag{})
	if scopeType != nil && strings.TrimSpace(*scopeType) != "" {
		q = q.Where("scope_type = ?", strings.TrimSpace(*scopeType))
	}
	if scopeID != nil && strings.TrimSpace(*scopeID) != "" {
		q = q.Where("scope_id = ?", strings.TrimSpace(*scopeID))
	}
	var rows []FeatureFlag
	if err := q.Order("scope_type ASC, scope_id ASC, feature_key ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// CreateFlagHistory 插入开关历史。
func (r *Repo) CreateFlagHistory(ctx context.Context, h *FeatureFlagHistory) error {
	return r.conn(ctx).Create(h).Error
}

// GetFlagHistoryByVersion 查询某开关指定版本的历史记录（版本号 = 该版本写入后的 config_version）。
func (r *Repo) GetFlagHistoryByVersion(ctx context.Context, flagID string, version int) (*FeatureFlagHistory, error) {
	var h FeatureFlagHistory
	err := r.conn(ctx).Where("flag_id = ? AND config_version = ?", flagID, version).Order("created_at DESC, id DESC").First(&h).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// FlagHistoryFilter 是开关历史查询条件。
type FlagHistoryFilter struct {
	ScopeType  *string
	ScopeID    *string
	FeatureKey *string
}

// ListFlagHistory 分页查询开关历史（按创建时间倒序）。
func (r *Repo) ListFlagHistory(ctx context.Context, f FlagHistoryFilter, offset, limit int) ([]FeatureFlagHistory, int64, error) {
	q := r.conn(ctx).Model(&FeatureFlagHistory{})
	if f.ScopeType != nil && strings.TrimSpace(*f.ScopeType) != "" {
		q = q.Where("scope_type = ?", strings.TrimSpace(*f.ScopeType))
	}
	if f.ScopeID != nil && strings.TrimSpace(*f.ScopeID) != "" {
		q = q.Where("scope_id = ?", strings.TrimSpace(*f.ScopeID))
	}
	if f.FeatureKey != nil && strings.TrimSpace(*f.FeatureKey) != "" {
		q = q.Where("feature_key = ?", strings.TrimSpace(*f.FeatureKey))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []FeatureFlagHistory
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- pilot_whitelist ----

// GetPilotWhitelist 按 (scope_type, scope_id) 查询白名单。
func (r *Repo) GetPilotWhitelist(ctx context.Context, scopeType, scopeID string) (*PilotWhitelist, error) {
	var p PilotWhitelist
	err := r.conn(ctx).Where("scope_type = ? AND scope_id = ?", scopeType, scopeID).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// LockPilotWhitelist 以 FOR UPDATE 按 (scope_type, scope_id) 锁定白名单行。
func (r *Repo) LockPilotWhitelist(ctx context.Context, scopeType, scopeID string) (*PilotWhitelist, error) {
	var p PilotWhitelist
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("scope_type = ? AND scope_id = ?", scopeType, scopeID).First(&p).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// CreatePilotWhitelist 插入白名单。
func (r *Repo) CreatePilotWhitelist(ctx context.Context, p *PilotWhitelist) error {
	return r.conn(ctx).Create(p).Error
}

// UpdatePilotWhitelist 更新白名单可变字段。
func (r *Repo) UpdatePilotWhitelist(ctx context.Context, p *PilotWhitelist) error {
	return r.conn(ctx).Model(&PilotWhitelist{}).Where("id = ?", p.ID).
		Updates(map[string]any{
			"status":     p.Status,
			"enabled":    p.Enabled,
			"expires_at": p.ExpiresAt,
			"note":       p.Note,
			"added_by":   p.AddedBy,
			"updated_at": p.UpdatedAt,
		}).Error
}

// DeletePilotWhitelist 物理删除白名单行（白名单不是审计表；删除动作写 audit_log 留痕）。
func (r *Repo) DeletePilotWhitelist(ctx context.Context, id string) error {
	return r.conn(ctx).Where("id = ?", id).Delete(&PilotWhitelist{}).Error
}

// ListPilotWhitelist 分页查询白名单。
func (r *Repo) ListPilotWhitelist(ctx context.Context, scopeType *string, offset, limit int) ([]PilotWhitelist, int64, error) {
	q := r.conn(ctx).Model(&PilotWhitelist{})
	if scopeType != nil && strings.TrimSpace(*scopeType) != "" {
		q = q.Where("scope_type = ?", strings.TrimSpace(*scopeType))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []PilotWhitelist
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- audit_log（只读查询） ----

// AuditFilter 是审计日志查询条件。
type AuditFilter struct {
	ScopeType *string
	ScopeID   *string
	Action    *string
	From      *string
	To        *string
}

// ListAuditLogs 分页查询审计日志（按 created_at 倒序）。
func (r *Repo) ListAuditLogs(ctx context.Context, f AuditFilter, offset, limit int) ([]AuditLogRow, int64, error) {
	q := r.conn(ctx).Model(&AuditLogRow{})
	if f.ScopeType != nil && strings.TrimSpace(*f.ScopeType) != "" {
		q = q.Where("scope_type = ?", strings.TrimSpace(*f.ScopeType))
	}
	if f.ScopeID != nil && strings.TrimSpace(*f.ScopeID) != "" {
		q = q.Where("scope_id = ?", strings.TrimSpace(*f.ScopeID))
	}
	if f.Action != nil && strings.TrimSpace(*f.Action) != "" {
		q = q.Where("action = ?", strings.TrimSpace(*f.Action))
	}
	if f.From != nil && strings.TrimSpace(*f.From) != "" {
		q = q.Where("created_at >= ?", strings.TrimSpace(*f.From))
	}
	if f.To != nil && strings.TrimSpace(*f.To) != "" {
		q = q.Where("created_at <= ?", strings.TrimSpace(*f.To))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AuditLogRow
	if err := q.Order("created_at DESC, id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func nullableJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}
