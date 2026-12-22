package ops

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装 ops 模块及跨域只读投影的 GORM 查询；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB {
	return db.Conn(ctx, r.db)
}

// ---- 跨域只读：用户/角色/代理/城市/商户 ----

// ListActiveGrantsByUser 返回用户当前生效的角色授权（按创建时间升序）。
func (r *Repo) ListActiveGrantsByUser(ctx context.Context, userID string) ([]RoleGrantRow, error) {
	var rows []RoleGrantRow
	err := r.conn(ctx).Table("role_grant").
		Select("id, user_id, role, scope_type, scope_id, status, granted_at, created_at").
		Where("user_id = ? AND status = ?", userID, "active").
		Order("created_at ASC, id ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// GetAgentByUserID 返回用户关联的有效代理主体（status=active，最早创建）。
func (r *Repo) GetAgentByUserID(ctx context.Context, userID string) (*AgentRow, error) {
	var a AgentRow
	err := r.conn(ctx).Where("user_id = ? AND status = ?", userID, "active").
		Order("created_at ASC, id ASC").First(&a).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// GetAgentByID 按主键查询代理（不存在返回 nil, nil）。
func (r *Repo) GetAgentByID(ctx context.Context, id string) (*AgentRow, error) {
	var a AgentRow
	err := r.conn(ctx).Where("id = ?", id).First(&a).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// HasActiveAgentCity 判断代理在指定城市是否存在有效授权。
func (r *Repo) HasActiveAgentCity(ctx context.Context, agentID, cityID string, at time.Time) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("agent_city").
		Where("agent_id = ? AND city_id = ? AND status = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)",
			agentID, cityID, "active", at, at).Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ListActiveAgentCityIDs 返回代理当前有效的授权城市 ID 列表。
func (r *Repo) ListActiveAgentCityIDs(ctx context.Context, agentID string, at time.Time) ([]string, error) {
	var ids []string
	err := r.conn(ctx).Table("agent_city").
		Where("agent_id = ? AND status = ? AND valid_from <= ? AND (valid_to IS NULL OR valid_to > ?)",
			agentID, "active", at, at).
		Order("city_id ASC").Pluck("city_id", &ids).Error
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// GetCityByID 按主键查询城市（不存在返回 nil, nil）。
func (r *Repo) GetCityByID(ctx context.Context, id string) (*CityRow, error) {
	var c CityRow
	err := r.conn(ctx).Where("id = ?", id).First(&c).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// ListCitiesByIDs 按 ID 列表查询城市（按创建时间升序）。
func (r *Repo) ListCitiesByIDs(ctx context.Context, ids []string) ([]CityRow, error) {
	if len(ids) == 0 {
		return []CityRow{}, nil
	}
	var rows []CityRow
	if err := r.conn(ctx).Where("id IN ?", ids).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListAllCities 返回全部城市（平台管理员视角，按创建时间升序）。
func (r *Repo) ListAllCities(ctx context.Context) ([]CityRow, error) {
	var rows []CityRow
	if err := r.conn(ctx).Order("created_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// FirstPlatformID 返回平台 ID（单平台占位实现）。
func (r *Repo) FirstPlatformID(ctx context.Context) (string, error) {
	var id string
	err := r.conn(ctx).Table("platform").Order("created_at ASC, id ASC").Limit(1).Pluck("id", &id).Error
	if err != nil {
		return "", err
	}
	return id, nil
}

// GetMerchantByID 按主键查询商户（不存在返回 nil, nil）。
func (r *Repo) GetMerchantByID(ctx context.Context, id string) (*MerchantRow, error) {
	var m MerchantRow
	err := r.conn(ctx).Where("id = ?", id).First(&m).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// GetActiveBindingByMerchant 返回商户当前有效绑定（valid_to IS NULL）。
func (r *Repo) GetActiveBindingByMerchant(ctx context.Context, merchantID string) (*BindingRow, error) {
	var b BindingRow
	err := r.conn(ctx).Where("merchant_id = ? AND valid_to IS NULL", merchantID).First(&b).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// merchantAgentScope 构造城市代理可见商户的 SQL 条件（有效绑定优先，其次商户冗余 agent_id；未绑定商户对授权城市代理可见）。
func merchantAgentScope(agentID string) (string, []any) {
	const cond = "(" +
		"EXISTS (SELECT 1 FROM merchant_agent_binding b WHERE b.merchant_id = merchant.id AND b.valid_to IS NULL AND b.agent_id = ?) " +
		"OR (NOT EXISTS (SELECT 1 FROM merchant_agent_binding b WHERE b.merchant_id = merchant.id AND b.valid_to IS NULL) " +
		"AND (merchant.agent_id = ? OR merchant.agent_id IS NULL)))"
	return cond, []any{agentID, agentID}
}

// ListMerchants 按城市/代理可见范围分页查询商户。
// cityIDs 为空且 agentID 为空/allowAll=true 时返回全部商户；agentID 非空时按代理可见性条件过滤。
func (r *Repo) ListMerchants(ctx context.Context, cityIDs []string, agentID string, status string, offset, limit int) ([]MerchantRow, int64, error) {
	q := r.conn(ctx).Model(&MerchantRow{})
	if cityIDs != nil {
		if len(cityIDs) == 0 {
			return []MerchantRow{}, 0, nil
		}
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		cond, args := merchantAgentScope(agentID)
		q = q.Where(cond, args...)
	}
	if strings.TrimSpace(status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []MerchantRow
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CountMerchants 统计可见商户数（status 为空统计全部，否则按状态）。
func (r *Repo) CountMerchants(ctx context.Context, cityIDs []string, agentID, status string) (int64, error) {
	if cityIDs != nil && len(cityIDs) == 0 {
		return 0, nil
	}
	q := r.conn(ctx).Table("merchant")
	if cityIDs != nil {
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		cond, args := merchantAgentScope(agentID)
		q = q.Where(cond, args...)
	}
	if strings.TrimSpace(status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(status))
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// GetUserByID 查询用户（不存在返回 nil, nil）。
func (r *Repo) GetUserByID(ctx context.Context, id string) (*UserRow, error) {
	var u UserRow
	err := r.conn(ctx).Where("id = ?", id).First(&u).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// HasActiveRoleGrant 判断用户是否已有指定生效授权。
func (r *Repo) HasActiveRoleGrant(ctx context.Context, userID, role, scopeType, scopeID string) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("role_grant").
		Where("user_id = ? AND role = ? AND scope_type = ? AND scope_id = ? AND status = ?",
			userID, role, scopeType, scopeID, "active").Count(&n).Error
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateRoleGrant 插入商户所有者授权（lead 转化开通账号时使用）。
func (r *Repo) CreateRoleGrant(ctx context.Context, g *RoleGrantRow, permsJSON string, grantedBy *string, now time.Time) error {
	return r.conn(ctx).Exec(
		"INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)",
		g.ID, g.UserID, g.Role, g.ScopeType, g.ScopeID, permsJSON, grantedBy, now, now, now).Error
}

// FindUserIDByIdentity 按 (provider, app_id, external_subject) 查找已绑定用户 ID。
func (r *Repo) FindUserIDByIdentity(ctx context.Context, provider, appID, externalSubject string) (string, error) {
	var uid string
	err := r.conn(ctx).Table("user_identity").
		Where("provider = ? AND app_id = ? AND external_subject = ?", provider, appID, externalSubject).
		Limit(1).Pluck("user_id", &uid).Error
	if err == gorm.ErrRecordNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return uid, nil
}

// CreateUser 插入用户。
func (r *Repo) CreateUser(ctx context.Context, id, displayName, phone string, now time.Time) error {
	return r.conn(ctx).Exec(
		"INSERT INTO `user` (id, status, display_name, phone, created_at, updated_at) VALUES (?, 'active', ?, ?, ?, ?)",
		id, nullableStr(displayName), nullableStr(phone), now, now).Error
}

// CreatePhoneIdentity 插入 phone 身份记录。
func (r *Repo) CreatePhoneIdentity(ctx context.Context, id, userID, phone string, now time.Time) error {
	return r.conn(ctx).Exec(
		"INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'phone', '', ?, ?, ?)",
		id, userID, phone, now, now).Error
}

// ---- 线索 ----

// CreateLead 插入招募线索。
func (r *Repo) CreateLead(ctx context.Context, l *AgentOnboardingLead) error {
	return r.conn(ctx).Create(l).Error
}

// GetLeadByID 按主键查询线索（不存在返回 nil, nil）。
func (r *Repo) GetLeadByID(ctx context.Context, id string) (*AgentOnboardingLead, error) {
	var l AgentOnboardingLead
	err := r.conn(ctx).Where("id = ?", id).First(&l).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// LockLeadByID 以 FOR UPDATE 查询线索。
func (r *Repo) LockLeadByID(ctx context.Context, id string) (*AgentOnboardingLead, error) {
	var l AgentOnboardingLead
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&l).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}

// UpdateLead 按主键更新线索全部可变字段。
func (r *Repo) UpdateLead(ctx context.Context, l *AgentOnboardingLead) error {
	return r.conn(ctx).Model(&AgentOnboardingLead{}).Where("id = ?", l.ID).
		Updates(map[string]any{
			"city_id":               l.CityID,
			"agent_id":              l.AgentID,
			"merchant_name":         l.MerchantName,
			"contact_name":          l.ContactName,
			"contact_phone":         l.ContactPhone,
			"address":               l.Address,
			"source":                l.Source,
			"stage":                 l.Stage,
			"next_action_at":        l.NextActionAt,
			"owner_user_id":         l.OwnerUserID,
			"notes":                 l.Notes,
			"converted_merchant_id": l.ConvertedMerchantID,
			"updated_at":            l.UpdatedAt,
		}).Error
}

// LeadFilter 是线索列表过滤条件。
type LeadFilter struct {
	CityIDs []string // nil 表示不限制
	AgentID string   // 非空表示仅该代理的线索
	Stage   string
	Offset  int
	Limit   int
}

// ListLeads 分页查询线索。
func (r *Repo) ListLeads(ctx context.Context, f LeadFilter) ([]AgentOnboardingLead, int64, error) {
	q := r.conn(ctx).Model(&AgentOnboardingLead{})
	if f.CityIDs != nil {
		if len(f.CityIDs) == 0 {
			return []AgentOnboardingLead{}, 0, nil
		}
		q = q.Where("city_id IN ?", f.CityIDs)
	}
	if strings.TrimSpace(f.AgentID) != "" {
		q = q.Where("agent_id = ?", strings.TrimSpace(f.AgentID))
	}
	if strings.TrimSpace(f.Stage) != "" {
		q = q.Where("stage = ?", strings.TrimSpace(f.Stage))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []AgentOnboardingLead
	if err := q.Order("created_at ASC, id ASC").Offset(f.Offset).Limit(f.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CountPendingLeads 统计待跟进线索数（未转化且未流失）。
func (r *Repo) CountPendingLeads(ctx context.Context, cityIDs []string, agentID string) (int64, error) {
	if cityIDs != nil && len(cityIDs) == 0 {
		return 0, nil
	}
	q := r.conn(ctx).Table("agent_onboarding_lead").Where("stage NOT IN ('active','lost')")
	if cityIDs != nil {
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// CountAgentMerchantsByLead 统计代理转化商户数（按平台绑定/线索转化统计，可用于看板）。
func (r *Repo) CountLeadsByStage(ctx context.Context, cityIDs []string, agentID string) (map[string]int64, error) {
	out := map[string]int64{}
	if cityIDs != nil && len(cityIDs) == 0 {
		return out, nil
	}
	type row struct {
		Stage string
		Cnt   int64
	}
	q := r.conn(ctx).Table("agent_onboarding_lead").Select("stage, COUNT(*) AS cnt")
	if cityIDs != nil {
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		q = q.Where("agent_id = ?", agentID)
	}
	var rows []row
	if err := q.Group("stage").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, it := range rows {
		out[it.Stage] = it.Cnt
	}
	return out, nil
}

// ---- 运营模板 ----

// CreateTemplate 插入运营模板。
func (r *Repo) CreateTemplate(ctx context.Context, t *OperatingTemplate) error {
	return r.conn(ctx).Create(t).Error
}

// GetTemplateByID 按主键查询模板。
func (r *Repo) GetTemplateByID(ctx context.Context, id string) (*OperatingTemplate, error) {
	var t OperatingTemplate
	err := r.conn(ctx).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// LockTemplateByID 以 FOR UPDATE 查询模板。
func (r *Repo) LockTemplateByID(ctx context.Context, id string) (*OperatingTemplate, error) {
	var t OperatingTemplate
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateTemplate 按主键更新模板可变字段。
func (r *Repo) UpdateTemplate(ctx context.Context, t *OperatingTemplate) error {
	return r.conn(ctx).Model(&OperatingTemplate{}).Where("id = ?", t.ID).
		Updates(map[string]any{
			"title":        t.Title,
			"category":     t.Category,
			"body_md":      t.BodyMD,
			"status":       t.Status,
			"version":      t.Version,
			"reviewed_by":  t.ReviewedBy,
			"reviewed_at":  t.ReviewedAt,
			"published_at": t.PublishedAt,
			"updated_at":   t.UpdatedAt,
		}).Error
}

// ListTemplates 分页查询模板（admin 视角；status 可选）。
func (r *Repo) ListTemplates(ctx context.Context, status, scopeType string, offset, limit int) ([]OperatingTemplate, int64, error) {
	q := r.conn(ctx).Model(&OperatingTemplate{})
	if strings.TrimSpace(status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(status))
	}
	if strings.TrimSpace(scopeType) != "" {
		q = q.Where("scope_type = ?", strings.TrimSpace(scopeType))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []OperatingTemplate
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ListPublishedTemplates 返回当前主体可用（published）模板。
// platformAdmin=true 时返回全部 published 模板；否则按授权城市/商户范围过滤。
func (r *Repo) ListPublishedTemplates(ctx context.Context, platformID string, cityIDs []string, agentID string, platformAdmin bool, offset, limit int) ([]OperatingTemplate, int64, error) {
	q := r.conn(ctx).Model(&OperatingTemplate{}).Where("status = ?", "published")
	if platformID != "" {
		q = q.Where("platform_id = ?", platformID)
	}
	if !platformAdmin {
		if len(cityIDs) == 0 {
			return []OperatingTemplate{}, 0, nil
		}
		cond := "(scope_type = 'platform' OR (scope_type = 'city' AND scope_id IN ?) OR (scope_type = 'merchant' AND scope_id IN (" +
			"SELECT merchant.id FROM merchant WHERE merchant.city_id IN ?"
		args := []any{cityIDs, cityIDs}
		if agentID != "" {
			ac, aargs := merchantAgentScope(agentID)
			cond += " AND " + ac
			args = append(args, aargs...)
		}
		cond += ")))"
		q = q.Where(cond, args...)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []OperatingTemplate
	if err := q.Order("created_at ASC, id ASC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- 培训任务 ----

// CreateTrainingTask 插入培训任务。
func (r *Repo) CreateTrainingTask(ctx context.Context, t *TrainingTask) error {
	return r.conn(ctx).Create(t).Error
}

// GetTrainingTaskByID 按主键查询培训任务。
func (r *Repo) GetTrainingTaskByID(ctx context.Context, id string) (*TrainingTask, error) {
	var t TrainingTask
	err := r.conn(ctx).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// LockTrainingTaskByID 以 FOR UPDATE 查询培训任务。
func (r *Repo) LockTrainingTaskByID(ctx context.Context, id string) (*TrainingTask, error) {
	var t TrainingTask
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateTrainingTask 按主键更新培训任务。
func (r *Repo) UpdateTrainingTask(ctx context.Context, t *TrainingTask) error {
	return r.conn(ctx).Model(&TrainingTask{}).Where("id = ?", t.ID).
		Updates(map[string]any{
			"title":            t.Title,
			"description":      t.Description,
			"assignee_user_id": t.AssigneeUserID,
			"due_at":           t.DueAt,
			"status":           t.Status,
			"feedback_json":    nullableJSONBytes(t.FeedbackJSON),
			"completed_at":     t.CompletedAt,
			"updated_at":       t.UpdatedAt,
		}).Error
}

// TrainingFilter 是培训任务列表过滤条件。
type TrainingFilter struct {
	CityIDs []string
	AgentID string // 非空表示城市代理视角
	UserID  string
	Status  string
	Offset  int
	Limit   int
}

// ListTrainingTasks 分页查询培训任务。
func (r *Repo) ListTrainingTasks(ctx context.Context, f TrainingFilter) ([]TrainingTask, int64, error) {
	q := r.conn(ctx).Model(&TrainingTask{})
	if f.CityIDs != nil {
		if len(f.CityIDs) == 0 {
			return []TrainingTask{}, 0, nil
		}
		q = q.Where("city_id IN ?", f.CityIDs)
	}
	if f.AgentID != "" {
		cond := "((owner_type = 'agent' AND owner_id = ?) OR (owner_type = 'merchant' AND owner_id IN (" +
			"SELECT merchant.id FROM merchant WHERE merchant.city_id IN ?"
		args := []any{f.AgentID, f.CityIDs}
		ac, aargs := merchantAgentScope(f.AgentID)
		cond += " AND " + ac
		args = append(args, aargs...)
		cond += ")) OR assignee_user_id = ?)"
		args = append(args, f.UserID)
		q = q.Where(cond, args...)
	}
	if strings.TrimSpace(f.Status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(f.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []TrainingTask
	if err := q.Order("created_at ASC, id ASC").Offset(f.Offset).Limit(f.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CountTrainingByStatus 统计培训任务状态分布。
func (r *Repo) CountTrainingByStatus(ctx context.Context, cityIDs []string, agentID, userID string) (map[string]int64, error) {
	out := map[string]int64{}
	if cityIDs != nil && len(cityIDs) == 0 {
		return out, nil
	}
	type row struct {
		Status string
		Cnt    int64
	}
	q := r.conn(ctx).Table("training_task").Select("status, COUNT(*) AS cnt")
	if cityIDs != nil {
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		cond := "((owner_type = 'agent' AND owner_id = ?) OR (owner_type = 'merchant' AND owner_id IN (" +
			"SELECT merchant.id FROM merchant WHERE merchant.city_id IN ?"
		args := []any{agentID, cityIDs}
		ac, aargs := merchantAgentScope(agentID)
		cond += " AND " + ac
		args = append(args, aargs...)
		cond += ")) OR assignee_user_id = ?)"
		args = append(args, userID)
		q = q.Where(cond, args...)
	}
	var rows []row
	if err := q.Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, it := range rows {
		out[it.Status] = it.Cnt
	}
	return out, nil
}

// ---- 巡检记录 ----

// CreateInspection 插入巡检记录。
func (r *Repo) CreateInspection(ctx context.Context, rec *InspectionRecord) error {
	return r.conn(ctx).Create(rec).Error
}

// GetInspectionByID 按主键查询巡检记录。
func (r *Repo) GetInspectionByID(ctx context.Context, id string) (*InspectionRecord, error) {
	var rec InspectionRecord
	err := r.conn(ctx).Where("id = ?", id).First(&rec).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// InspectionFilter 是巡检列表过滤条件。
type InspectionFilter struct {
	CityIDs []string
	AgentID string // 非空表示城市代理视角（仅本人/本人提交）
	UserID  string
	Offset  int
	Limit   int
}

// ListInspections 分页查询巡检记录。
func (r *Repo) ListInspections(ctx context.Context, f InspectionFilter) ([]InspectionRecord, int64, error) {
	q := r.conn(ctx).Model(&InspectionRecord{})
	if f.CityIDs != nil {
		if len(f.CityIDs) == 0 {
			return []InspectionRecord{}, 0, nil
		}
		q = q.Where("city_id IN ?", f.CityIDs)
	}
	if f.AgentID != "" {
		q = q.Where("(agent_id = ? OR inspector_user_id = ?)", f.AgentID, f.UserID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []InspectionRecord
	if err := q.Order("inspected_at DESC, id DESC").Offset(f.Offset).Limit(f.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- 服务工单 ----

// CreateServiceTicket 插入服务工单。
func (r *Repo) CreateServiceTicket(ctx context.Context, t *ServiceTicket) error {
	return r.conn(ctx).Create(t).Error
}

// GetServiceTicketByID 按主键查询服务工单。
func (r *Repo) GetServiceTicketByID(ctx context.Context, id string) (*ServiceTicket, error) {
	var t ServiceTicket
	err := r.conn(ctx).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// LockServiceTicketByID 以 FOR UPDATE 查询服务工单。
func (r *Repo) LockServiceTicketByID(ctx context.Context, id string) (*ServiceTicket, error) {
	var t ServiceTicket
	err := r.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&t).Error
	if err == gorm.ErrRecordNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ServiceTicketNoExists 判断工单编号是否已存在。
func (r *Repo) ServiceTicketNoExists(ctx context.Context, no string) (bool, error) {
	var n int64
	if err := r.conn(ctx).Model(&ServiceTicket{}).Where("ticket_no = ?", no).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// UpdateServiceTicket 按主键更新服务工单可变字段。
func (r *Repo) UpdateServiceTicket(ctx context.Context, t *ServiceTicket) error {
	return r.conn(ctx).Model(&ServiceTicket{}).Where("id = ?", t.ID).
		Updates(map[string]any{
			"priority":         t.Priority,
			"title":            t.Title,
			"description":      t.Description,
			"status":           t.Status,
			"assignee_user_id": t.AssigneeUserID,
			"resolution":       t.Resolution,
			"resolved_at":      t.ResolvedAt,
			"closed_at":        t.ClosedAt,
			"updated_at":       t.UpdatedAt,
		}).Error
}

// TicketFilter 是服务工单列表过滤条件。
type TicketFilter struct {
	CityIDs []string
	AgentID string // 非空表示城市代理视角（仅本人相关）
	UserID  string
	Status  string
	Offset  int
	Limit   int
}

// ListServiceTickets 分页查询服务工单。
func (r *Repo) ListServiceTickets(ctx context.Context, f TicketFilter) ([]ServiceTicket, int64, error) {
	q := r.conn(ctx).Model(&ServiceTicket{})
	if f.CityIDs != nil {
		if len(f.CityIDs) == 0 {
			return []ServiceTicket{}, 0, nil
		}
		q = q.Where("city_id IN ?", f.CityIDs)
	}
	if f.AgentID != "" {
		q = q.Where("(agent_id = ? OR created_by = ? OR assignee_user_id = ?)", f.AgentID, f.UserID, f.UserID)
	}
	if strings.TrimSpace(f.Status) != "" {
		q = q.Where("status = ?", strings.TrimSpace(f.Status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ServiceTicket
	if err := q.Order("created_at DESC, id DESC").Offset(f.Offset).Limit(f.Limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CountOpenTickets 统计未关闭工单数。
func (r *Repo) CountOpenTickets(ctx context.Context, cityIDs []string, agentID, userID string) (int64, error) {
	if cityIDs != nil && len(cityIDs) == 0 {
		return 0, nil
	}
	q := r.conn(ctx).Table("service_ticket").Where("status <> 'closed'")
	if cityIDs != nil {
		q = q.Where("city_id IN ?", cityIDs)
	}
	if agentID != "" {
		q = q.Where("(agent_id = ? OR created_by = ? OR assignee_user_id = ?)", agentID, userID, userID)
	}
	var n int64
	if err := q.Count(&n).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// CreateMerchant 插入商户（lead 转化开通商户）。
func (r *Repo) CreateMerchant(ctx context.Context, m *MerchantRow) error {
	return r.conn(ctx).Create(m).Error
}

// CreateBinding 插入商户-代理有效绑定（lead 转化/换绑）。
func (r *Repo) CreateBinding(ctx context.Context, id, merchantID, agentID, cityID, reason string, now time.Time) error {
	return r.conn(ctx).Exec(
		"INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, reason, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?)",
		id, merchantID, agentID, cityID, now, nullableStr(reason), now, now).Error
}

func nullableStr(s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return s
}

func nullableJSONBytes(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}
