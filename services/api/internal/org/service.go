package org

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// 领域状态常量（与迁移 CHECK 约束一致）。
const (
	StatusActive     = "active"
	StatusInactive   = "inactive"
	StatusEnded      = "ended"
	StatusRevoked    = "revoked"
	StatusSuspended  = "suspended"
	StatusTerminated = "terminated"
	StatusClosed     = "closed"
	StatusOnboarding = "onboarding"

	// ScopePlatform 是 DB/审计层的平台范围名（API 层 feature flag 对外称 global）。
	ScopePlatform = "platform"
)

// 实体名（用于审计 target_type）。
const (
	EntityCity           = "city"
	EntityMerchant       = "merchant"
	EntityAgent          = "agent"
	EntityFeatureFlag    = "feature_flag"
	EntityPilotWhitelist = "pilot_whitelist"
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

// Service 是 org 模块对外暴露的业务接口（架构 §8.1）。
type Service interface {
	// 城市
	ListActiveCities(ctx context.Context) ([]City, error)
	ListCities(ctx context.Context, f CityListFilter, page Page) ([]City, int64, error)
	CreateCity(ctx context.Context, actor Actor, in CityInput) (*City, error)
	UpdateCity(ctx context.Context, actor Actor, id string, in CityInput) (*City, error)

	// 商户
	ListMerchants(ctx context.Context, f MerchantFilter, page Page) ([]Merchant, int64, error)
	GetMerchant(ctx context.Context, id string) (*Merchant, error)
	GetPublicMerchant(ctx context.Context, id string) (*Merchant, error)
	CreateMerchant(ctx context.Context, actor Actor, in MerchantInput) (*Merchant, error)
	UpdateMerchant(ctx context.Context, actor Actor, id string, p MerchantPatch) (*Merchant, error)
	BindMerchantAgent(ctx context.Context, actor Actor, merchantID, agentID, reason string) (*Merchant, error)
	TransferMerchantCity(ctx context.Context, actor Actor, merchantID, cityID, reason string) (*Merchant, error)

	// 代理
	ListAgents(ctx context.Context, page Page) ([]AgentView, int64, error)
	CreateAgent(ctx context.Context, actor Actor, in AgentInput) (*AgentView, error)
	UpdateAgent(ctx context.Context, actor Actor, id string, p AgentPatch) (*AgentView, error)
	GrantAgentCity(ctx context.Context, actor Actor, agentID string, in AgentCityInput) (*AgentView, error)
	RevokeAgentCity(ctx context.Context, actor Actor, agentID, cityID string) error

	// 功能开关
	ListFlags(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error)
	PutFlag(ctx context.Context, actor Actor, in FeatureFlagUpdate) (*FeatureFlag, error)
	ListFlagHistory(ctx context.Context, f FlagHistoryFilter, page Page) ([]FeatureFlagHistory, int64, error)
	KillFlag(ctx context.Context, actor Actor, key, reason string) (*FeatureFlag, error)
	RollbackFlag(ctx context.Context, actor Actor, id string, version int, reason string) (*FeatureFlag, error)

	// 试点白名单
	ListPilotWhitelist(ctx context.Context, scopeType *string, page Page) ([]PilotWhitelist, int64, error)
	UpsertPilotWhitelist(ctx context.Context, actor Actor, in PilotWhitelistInput) (*PilotWhitelist, error)
	DeletePilotWhitelist(ctx context.Context, actor Actor, scopeType, scopeID string) error

	// 审计日志（仅追加，只读查询）
	ListAuditLogs(ctx context.Context, f AuditFilter, page Page) ([]AuditLogRow, int64, error)
}

// CityListFilter 是城市列表过滤条件。
type CityListFilter struct {
	Status *string
	Code   *string
}

// CityInput 是创建/更新城市的输入。
type CityInput struct {
	Code     string
	Name     string
	Timezone string
	Status   *string
}

// MerchantInput 是创建商户的输入。
type MerchantInput struct {
	Name        string
	CityID      string
	OwnerUserID *string
	Category    *string
	Description *string
	Address     *string
	Lat         *float64
	Lng         *float64
	Phone       *string
	Status      *string
}

// MerchantPatch 是更新商户的部分字段输入（Set* 为 true 表示请求中出现该字段）。
type MerchantPatch struct {
	SetName, SetCategory, SetDescription, SetAddress, SetPhone, SetLat, SetLng, SetStatus, SetOwnerUserID bool
	Name                                                                                                  string
	Category, Description, Address, Phone, OwnerUserID                                                    *string
	Lat, Lng                                                                                              *float64
	Status                                                                                                string
}

// AgentView 是代理及其当前有效授权城市。
type AgentView struct {
	Agent
	CityIDs []string
}

// AgentInput 是创建代理的输入。
type AgentInput struct {
	Name         string
	UserID       *string
	ContactName  *string
	ContactPhone *string
	Status       *string
}

// AgentPatch 是更新代理的部分字段输入。
type AgentPatch struct {
	SetName, SetUserID, SetContactName, SetContactPhone, SetStatus bool
	Name                                                           string
	UserID, ContactName, ContactPhone                              *string
	Status                                                         string
}

// AgentCityInput 是授权代理城市的输入。
type AgentCityInput struct {
	CityID    string
	ValidFrom *time.Time
	ValidTo   *time.Time
}

// FeatureFlagUpdate 是 PUT /v1/admin/feature-flags 的输入（ScopeType 已映射为 DB 范围名）。
type FeatureFlagUpdate struct {
	ScopeType  string
	ScopeID    string
	FeatureKey string
	Enabled    bool
	ValueJSON  *map[string]any
	Reason     string
}

// PilotWhitelistInput 是新增/更新白名单的输入。
type PilotWhitelistInput struct {
	ScopeType string
	ScopeID   string
	ExpiresAt *time.Time
	Note      *string
}

type service struct {
	repo *Repo
	gdb  *gorm.DB
	clk  clock.Clock
}

// NewService 构造 org 服务。clk 为空时使用系统时钟。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock) Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &service{repo: repo, gdb: gdb, clk: clk}
}

func (s *service) now() time.Time { return s.clk.Now().UTC() }

// ---- 通用校验 ----

var codePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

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

func strPtr(s string) *string { return &s }

// txRetry 标记事务内遇到的瞬时并发错误（死锁 1213 / 锁等待超时 1205 / 并发首次创建同一行的唯一键冲突），
// 由 withWriteTx 以全新事务重试；重试耗尽时返回 mapped（业务错误）。
type txRetry struct {
	raw    error
	mapped *apperr.E
}

func (r *txRetry) Error() string { return r.raw.Error() }

// writeTxMaxAttempts 是写事务遇到瞬时并发错误时的最大尝试次数（含首次）。
const writeTxMaxAttempts = 5

// withWriteTx 以新事务执行 fn；遇到 txRetry 时重试，耗尽后返回业务错误。
func (s *service) withWriteTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	var err error
	for attempt := 0; attempt < writeTxMaxAttempts; attempt++ {
		err = db.WithTx(ctx, s.gdb, fn)
		var r *txRetry
		if err == nil || !errors.As(err, &r) {
			return err
		}
	}
	var r *txRetry
	if errors.As(err, &r) {
		return r.mapped
	}
	return err
}

// mapWriteErr 将事务内错误映射为业务错误；瞬时并发错误改为 txRetry 触发外层重试。
func mapWriteErr(err error, conflictMsg, fkViolationMsg string, retryDuplicate bool) error {
	if err == nil {
		return nil
	}
	mapped := dberr.Map(err, conflictMsg, fkViolationMsg)
	if dberr.IsRetryable(err) || (retryDuplicate && dberr.IsDuplicate(err)) {
		return &txRetry{raw: err, mapped: mapped}
	}
	return mapped
}

func validateTimezone(tz string) *apperr.E {
	if strings.TrimSpace(tz) == "" {
		return validationErr("时区不能为空", map[string]string{"timezone": "必填"})
	}
	if len(tz) > 64 {
		return validationErr("时区长度不能超过 64 个字符", map[string]string{"timezone": "长度超出限制"})
	}
	if tz == "Local" {
		return validationErr("时区必须为 IANA 时区名称", map[string]string{"timezone": "非法时区"})
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return validationErr("时区必须为合法的 IANA 时区名称", map[string]string{"timezone": "非法时区"})
	}
	return nil
}

func (s *service) platformID(ctx context.Context) (string, error) {
	p, err := s.repo.FirstPlatform(ctx)
	if err != nil {
		return "", err
	}
	if p == nil {
		return "", apperr.Conflict("平台尚未初始化，无法执行该操作")
	}
	return p.ID, nil
}

// ---- 城市 ----

// ListActiveCities 返回公开城市列表（仅 active）。
func (s *service) ListActiveCities(ctx context.Context) ([]City, error) {
	rows, err := s.repo.ListActiveCities(ctx)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return rows, nil
}

// ListCities 分页查询城市。
func (s *service) ListCities(ctx context.Context, f CityListFilter, page Page) ([]City, int64, error) {
	rows, total, err := s.repo.ListCities(ctx, CityFilter{Status: f.Status, Code: f.Code}, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

func validateCityInput(in CityInput) (CityInput, *apperr.E) {
	fields := map[string]string{}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Timezone = strings.TrimSpace(in.Timezone)
	if in.Code == "" {
		fields["code"] = "必填"
	} else if !codePattern.MatchString(in.Code) {
		fields["code"] = "仅允许字母、数字、下划线和连字符，长度 1-32"
	}
	if in.Name == "" {
		fields["name"] = "必填"
	} else if utf8.RuneCountInString(in.Name) > 128 {
		fields["name"] = "长度不能超过 128 个字符"
	}
	if len(fields) == 0 {
		if e := validateTimezone(in.Timezone); e != nil {
			return in, e
		}
	}
	if in.Status != nil {
		st := strings.TrimSpace(*in.Status)
		if st != StatusActive && st != StatusInactive {
			fields["status"] = "仅支持 active / inactive"
		} else {
			in.Status = &st
		}
	}
	if len(fields) > 0 {
		return in, validationErr("城市参数校验失败", fields)
	}
	return in, nil
}

// CreateCity 创建城市（默认业务日切换点为 6 点，由数据库默认值保证）。
func (s *service) CreateCity(ctx context.Context, actor Actor, in CityInput) (*City, error) {
	in, appErr := validateCityInput(in)
	if appErr != nil {
		return nil, appErr
	}
	platformID, err := s.platformID(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now()
	status := StatusActive
	if in.Status != nil {
		status = *in.Status
	}
	c := &City{
		ID:                     idgen.NewAt(now, nil),
		PlatformID:             platformID,
		Code:                   in.Code,
		Name:                   in.Name,
		Timezone:               in.Timezone,
		Status:                 status,
		BusinessDayCutoffHours: 6,
		CreatedAt:              now,
		UpdatedAt:              now,
	}
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateCity(ctx, c); err != nil {
			return dberr.Map(err, "城市编码已存在", "")
		}
		return audit.Record(ctx, tx, actor.event(ScopePlatform, "", "city.create", EntityCity, c.ID, nil, citySnapshot(c)))
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// UpdateCity 更新城市（code 在平台内唯一；不允许通过本接口修改 business_day_cutoff_hours）。
func (s *service) UpdateCity(ctx context.Context, actor Actor, id string, in CityInput) (*City, error) {
	in, appErr := validateCityInput(in)
	if appErr != nil {
		return nil, appErr
	}
	var out *City
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.GetCityByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("城市不存在")
		}
		before := citySnapshot(cur)
		next := *cur
		next.Code = in.Code
		next.Name = in.Name
		next.Timezone = in.Timezone
		if in.Status != nil {
			next.Status = *in.Status
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateCity(ctx, &next); err != nil {
			return dberr.Map(err, "城市编码已存在", "")
		}
		if err := audit.Record(ctx, tx, actor.event(ScopePlatform, next.ID, "city.update", EntityCity, next.ID, before, citySnapshot(&next))); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func citySnapshot(c *City) map[string]any {
	return map[string]any{
		"id":                        c.ID,
		"platform_id":               c.PlatformID,
		"code":                      c.Code,
		"name":                      c.Name,
		"timezone":                  c.Timezone,
		"status":                    c.Status,
		"business_day_cutoff_hours": c.BusinessDayCutoffHours,
	}
}

// ---- 商户 ----

// ListMerchants 分页查询商户。
func (s *service) ListMerchants(ctx context.Context, f MerchantFilter, page Page) ([]Merchant, int64, error) {
	rows, total, err := s.repo.ListMerchants(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// GetMerchant 按 ID 查询商户（不存在返回 404）。
func (s *service) GetMerchant(ctx context.Context, id string) (*Merchant, error) {
	m, err := s.repo.GetMerchantByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

// GetPublicMerchant 返回公开可见商户（仅 active；其余状态统一 404，避免枚举）。
func (s *service) GetPublicMerchant(ctx context.Context, id string) (*Merchant, error) {
	m, err := s.repo.GetMerchantByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil || m.Status != StatusActive {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

func validMerchantStatus(st string) bool {
	switch st {
	case StatusOnboarding, StatusActive, StatusSuspended, StatusClosed:
		return true
	}
	return false
}

func validateMerchantCommon(name string, category, description, address, phone *string, lat, lng *float64) (string, *string, *string, *string, *string, *float64, *float64, map[string]string) {
	fields := map[string]string{}
	name = strings.TrimSpace(name)
	if name == "" {
		fields["name"] = "必填"
	} else if utf8.RuneCountInString(name) > 128 {
		fields["name"] = "长度不能超过 128 个字符"
	}
	category = blankToNil(category)
	if category != nil && utf8.RuneCountInString(*category) > 64 {
		fields["category"] = "长度不能超过 64 个字符"
	}
	description = blankToNil(description)
	if description != nil && utf8.RuneCountInString(*description) > 512 {
		fields["description"] = "长度不能超过 512 个字符"
	}
	address = blankToNil(address)
	if address != nil && utf8.RuneCountInString(*address) > 255 {
		fields["address"] = "长度不能超过 255 个字符"
	}
	phone = blankToNil(phone)
	if phone != nil && utf8.RuneCountInString(*phone) > 32 {
		fields["phone"] = "长度不能超过 32 个字符"
	}
	if lat != nil && (*lat < -90 || *lat > 90) {
		fields["lat"] = "纬度范围 -90 ~ 90"
	}
	if lng != nil && (*lng < -180 || *lng > 180) {
		fields["lng"] = "经度范围 -180 ~ 180"
	}
	return name, category, description, address, phone, lat, lng, fields
}

// CreateMerchant 创建商户（平台归属由城市推导，不信任客户端提交的归属）。
func (s *service) CreateMerchant(ctx context.Context, actor Actor, in MerchantInput) (*Merchant, error) {
	name, category, description, address, phone, lat, lng, fields := validateMerchantCommon(
		in.Name, in.Category, in.Description, in.Address, in.Phone, in.Lat, in.Lng)
	in.CityID = strings.TrimSpace(in.CityID)
	if in.CityID == "" {
		fields["city_id"] = "必填"
	}
	status := StatusOnboarding
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		status = strings.TrimSpace(*in.Status)
	}
	if !validMerchantStatus(status) {
		fields["status"] = "仅支持 onboarding / active / suspended / closed"
	}
	if len(fields) > 0 {
		return nil, validationErr("商户参数校验失败", fields)
	}
	var out *Merchant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		city, err := s.repo.GetCityByID(ctx, in.CityID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if city == nil {
			return validationErr("城市不存在", map[string]string{"city_id": "城市不存在"})
		}
		owner := blankToNil(in.OwnerUserID)
		if owner != nil {
			ok, err := s.repo.UserExists(ctx, *owner)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !ok {
				return validationErr("商户管理员用户不存在", map[string]string{"owner_user_id": "用户不存在"})
			}
		}
		now := s.now()
		m := &Merchant{
			ID:          idgen.NewAt(now, nil),
			PlatformID:  city.PlatformID,
			CityID:      city.ID,
			OwnerUserID: owner,
			Name:        name,
			Category:    category,
			Description: description,
			Address:     address,
			Lat:         lat,
			Lng:         lng,
			Phone:       phone,
			Status:      status,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if status == StatusActive {
			m.OnboardedAt = &now
		}
		if err := s.repo.CreateMerchant(ctx, m); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(EntityMerchant, m.ID, "merchant.create", EntityMerchant, m.ID, nil, merchantSnapshot(m))); err != nil {
			return err
		}
		out = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateMerchant 更新商户资料/状态/管理员（不修改 city_id，城市转移走 TransferMerchantCity）。
func (s *service) UpdateMerchant(ctx context.Context, actor Actor, id string, p MerchantPatch) (*Merchant, error) {
	var out *Merchant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.GetMerchantByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("商户不存在")
		}
		before := merchantSnapshot(cur)
		next := *cur
		if p.SetName {
			next.Name = p.Name
		}
		if p.SetCategory {
			next.Category = p.Category
		}
		if p.SetDescription {
			next.Description = p.Description
		}
		if p.SetAddress {
			next.Address = p.Address
		}
		if p.SetPhone {
			next.Phone = p.Phone
		}
		if p.SetLat {
			next.Lat = p.Lat
		}
		if p.SetLng {
			next.Lng = p.Lng
		}
		fields := map[string]string{}
		if p.SetStatus {
			next.Status = strings.TrimSpace(p.Status)
			if !validMerchantStatus(next.Status) {
				fields["status"] = "仅支持 onboarding / active / suspended / closed"
			}
		}
		owner := next.OwnerUserID
		if p.SetOwnerUserID {
			owner = blankToNil(p.OwnerUserID)
			if owner != nil {
				ok, err := s.repo.UserExists(ctx, *owner)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if !ok {
					fields["owner_user_id"] = "用户不存在"
				}
			}
			next.OwnerUserID = owner
		}
		name, category, description, address, phone, lat, lng, f2 := validateMerchantCommon(
			next.Name, next.Category, next.Description, next.Address, next.Phone, next.Lat, next.Lng)
		for k, v := range f2 {
			fields[k] = v
		}
		if len(fields) > 0 {
			return validationErr("商户参数校验失败", fields)
		}
		next.Name, next.Category, next.Description, next.Address, next.Phone, next.Lat, next.Lng = name, category, description, address, phone, lat, lng
		now := s.now()
		if next.Status == StatusActive && next.OnboardedAt == nil {
			next.OnboardedAt = &now
		}
		next.UpdatedAt = now
		if err := s.repo.UpdateMerchant(ctx, &next); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(EntityMerchant, next.ID, "merchant.update", EntityMerchant, next.ID, before, merchantSnapshot(&next))); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// BindMerchantAgent 绑定商户到代理（同一商户仅一条 valid_to IS NULL 的有效绑定）。
func (s *service) BindMerchantAgent(ctx context.Context, actor Actor, merchantID, agentID, reason string) (*Merchant, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, validationErr("代理 ID 不能为空", map[string]string{"agent_id": "必填"})
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 255 {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *Merchant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		m, err := s.repo.GetMerchantByID(ctx, merchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil {
			return apperr.NotFound("商户不存在")
		}
		agent, err := s.repo.GetAgentByID(ctx, agentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if agent == nil {
			return apperr.NotFound("代理不存在")
		}
		if agent.Status != StatusActive {
			return apperr.InvalidStateTransition(agent.Status, "", "代理当前状态不可绑定商户")
		}
		now := s.now()
		ok, err := s.repo.HasActiveAgentCity(ctx, agent.ID, m.CityID, now)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if !ok {
			return apperr.RuleViolation("代理未获得商户所在城市的有效授权")
		}
		active, err := s.repo.LockActiveBinding(ctx, m.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if active != nil && active.AgentID == agent.ID {
			// 幂等：已绑定同一代理，无变更、不重复写审计。
			out = m
			return nil
		}
		before := merchantSnapshot(m)
		if active != nil {
			if err := s.repo.EndActiveBindings(ctx, m.ID, now); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		b := &MerchantAgentBinding{
			ID:         idgen.NewAt(now, nil),
			MerchantID: m.ID,
			AgentID:    agent.ID,
			CityID:     m.CityID,
			ValidFrom:  now,
			Status:     StatusActive,
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if reason != "" {
			b.Reason = strPtr(reason)
		}
		if err := s.repo.CreateBinding(ctx, b); err != nil {
			return dberr.Map(err, "商户已存在有效代理绑定", "关联资源不存在或归属不一致")
		}
		next := *m
		next.AgentID = strPtr(agent.ID)
		next.UpdatedAt = now
		if err := s.repo.UpdateMerchant(ctx, &next); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		after := merchantSnapshot(&next)
		if reason != "" {
			after["reason"] = reason
		}
		ev := actor.event(EntityMerchant, next.ID, "merchant.bind_agent", EntityMerchant, next.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// TransferMerchantCity 转移商户所属城市；旧绑定保留历史，若代理未覆盖新城市则结束绑定并清空 agent_id。
func (s *service) TransferMerchantCity(ctx context.Context, actor Actor, merchantID, cityID, reason string) (*Merchant, error) {
	cityID = strings.TrimSpace(cityID)
	if cityID == "" {
		return nil, validationErr("目标城市 ID 不能为空", map[string]string{"city_id": "必填"})
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 255 {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *Merchant
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		m, err := s.repo.GetMerchantByID(ctx, merchantID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil {
			return apperr.NotFound("商户不存在")
		}
		city, err := s.repo.GetCityByID(ctx, cityID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if city == nil {
			return validationErr("目标城市不存在", map[string]string{"city_id": "城市不存在"})
		}
		if city.PlatformID != m.PlatformID {
			return validationErr("目标城市不属于同一平台", map[string]string{"city_id": "平台不一致"})
		}
		if city.ID == m.CityID {
			out = m
			return nil
		}
		now := s.now()
		before := merchantSnapshot(m)
		next := *m
		next.CityID = city.ID
		next.UpdatedAt = now
		active, err := s.repo.LockActiveBinding(ctx, m.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		covered := false
		var prevBindingSnapshot map[string]any
		if active != nil {
			prevBindingSnapshot = bindingSnapshot(active)
			covered, err = s.repo.HasActiveAgentCity(ctx, active.AgentID, city.ID, now)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			// 先结束旧的生效绑定（生成列 active_city_id 随 valid_to 置空，解除与旧城市的复合外键耦合），
			// 历史绑定保留发生时城市不重算。
			if err := s.repo.EndActiveBindings(ctx, m.ID, now); err != nil {
				return dberr.Map(err, "", "")
			}
		}
		if active != nil && !covered {
			next.AgentID = nil
		} else if active != nil && covered {
			next.AgentID = strPtr(active.AgentID)
		}
		// 再更新 merchant.city_id（满足有效绑定表的复合外键 (merchant_id, active_city_id)）。
		if err := s.repo.UpdateMerchant(ctx, &next); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		var newBindingSnapshot map[string]any
		if active != nil && covered {
			// 代理覆盖新城市：按架构 §4.5 以 valid_from=now 建立新绑定。
			nb := &MerchantAgentBinding{
				ID:         idgen.NewAt(now, nil),
				MerchantID: m.ID,
				AgentID:    active.AgentID,
				CityID:     city.ID,
				ValidFrom:  now,
				Status:     StatusActive,
				CreatedAt:  now,
				UpdatedAt:  now,
			}
			if reason != "" {
				nb.Reason = strPtr(reason)
			}
			if err := s.repo.CreateBinding(ctx, nb); err != nil {
				return dberr.Map(err, "商户已存在有效代理绑定", "关联资源不存在或归属不一致")
			}
			newBindingSnapshot = bindingSnapshot(nb)
		}
		after := merchantSnapshot(&next)
		if reason != "" {
			after["reason"] = reason
		}
		// 审批记录（无独立实体表）：以审计快照固化审批人、审批时间、原因与请求 ID，
		// 同时记录迁移前后绑定快照，供追溯历史归属。
		after["approval"] = map[string]any{
			"approved_by":   actor.ID,
			"approved_role": actor.Role,
			"approved_at":   now,
			"reason":        reason,
			"request_id":    actor.RequestID,
		}
		after["previous_binding"] = prevBindingSnapshot
		after["new_binding"] = newBindingSnapshot
		after["agent_covered_new_city"] = covered
		after["historical_city_preserved"] = true
		ev := actor.event(EntityMerchant, next.ID, "merchant.transfer_city", EntityMerchant, next.ID, before, after)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func bindingSnapshot(b *MerchantAgentBinding) map[string]any {
	if b == nil {
		return nil
	}
	return map[string]any{
		"id":          b.ID,
		"merchant_id": b.MerchantID,
		"agent_id":    b.AgentID,
		"city_id":     b.CityID,
		"valid_from":  b.ValidFrom,
		"valid_to":    b.ValidTo,
		"status":      b.Status,
		"reason":      b.Reason,
	}
}

func merchantSnapshot(m *Merchant) map[string]any {
	return map[string]any{
		"id":            m.ID,
		"platform_id":   m.PlatformID,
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
	}
}

// ---- 代理 ----

func (s *service) agentView(ctx context.Context, a *Agent) (*AgentView, error) {
	ids, err := s.repo.ListAgentCityIDs(ctx, a.ID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if ids == nil {
		ids = []string{}
	}
	return &AgentView{Agent: *a, CityIDs: ids}, nil
}

// ListAgents 分页查询代理。
func (s *service) ListAgents(ctx context.Context, page Page) ([]AgentView, int64, error) {
	rows, total, err := s.repo.ListAgents(ctx, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	out := make([]AgentView, 0, len(rows))
	for i := range rows {
		v, err := s.agentView(ctx, &rows[i])
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *v)
	}
	return out, total, nil
}

func validAgentStatus(st string) bool {
	switch st {
	case StatusActive, StatusSuspended, StatusTerminated:
		return true
	}
	return false
}

// CreateAgent 创建代理（T04 基础接口；不虚构种子代理）。
func (s *service) CreateAgent(ctx context.Context, actor Actor, in AgentInput) (*AgentView, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.ContactName = blankToNil(in.ContactName)
	in.ContactPhone = blankToNil(in.ContactPhone)
	status := StatusActive
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		status = strings.TrimSpace(*in.Status)
	}
	fields := map[string]string{}
	if in.Name == "" {
		fields["name"] = "必填"
	} else if utf8.RuneCountInString(in.Name) > 128 {
		fields["name"] = "长度不能超过 128 个字符"
	}
	if in.ContactName != nil && utf8.RuneCountInString(*in.ContactName) > 64 {
		fields["contact_name"] = "长度不能超过 64 个字符"
	}
	if in.ContactPhone != nil && utf8.RuneCountInString(*in.ContactPhone) > 32 {
		fields["contact_phone"] = "长度不能超过 32 个字符"
	}
	if !validAgentStatus(status) {
		fields["status"] = "仅支持 active / suspended / terminated"
	}
	if len(fields) > 0 {
		return nil, validationErr("代理参数校验失败", fields)
	}
	platformID, err := s.platformID(ctx)
	if err != nil {
		return nil, err
	}
	var out *AgentView
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		uid := blankToNil(in.UserID)
		if uid != nil {
			ok, err := s.repo.UserExists(ctx, *uid)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !ok {
				return validationErr("关联用户不存在", map[string]string{"user_id": "用户不存在"})
			}
		}
		now := s.now()
		a := &Agent{
			ID:           idgen.NewAt(now, nil),
			PlatformID:   platformID,
			UserID:       uid,
			Name:         in.Name,
			Status:       status,
			ContactName:  in.ContactName,
			ContactPhone: in.ContactPhone,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.repo.CreateAgent(ctx, a); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(ScopePlatform, "", "agent.create", EntityAgent, a.ID, nil, agentSnapshot(a))); err != nil {
			return err
		}
		out = &AgentView{Agent: *a, CityIDs: []string{}}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateAgent 更新代理基础信息。
func (s *service) UpdateAgent(ctx context.Context, actor Actor, id string, p AgentPatch) (*AgentView, error) {
	var out *AgentView
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.GetAgentByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("代理不存在")
		}
		before := agentSnapshot(cur)
		next := *cur
		fields := map[string]string{}
		if p.SetName {
			next.Name = strings.TrimSpace(p.Name)
			if next.Name == "" {
				fields["name"] = "必填"
			} else if utf8.RuneCountInString(next.Name) > 128 {
				fields["name"] = "长度不能超过 128 个字符"
			}
		}
		if p.SetContactName {
			next.ContactName = blankToNil(p.ContactName)
			if next.ContactName != nil && utf8.RuneCountInString(*next.ContactName) > 64 {
				fields["contact_name"] = "长度不能超过 64 个字符"
			}
		}
		if p.SetContactPhone {
			next.ContactPhone = blankToNil(p.ContactPhone)
			if next.ContactPhone != nil && utf8.RuneCountInString(*next.ContactPhone) > 32 {
				fields["contact_phone"] = "长度不能超过 32 个字符"
			}
		}
		if p.SetStatus {
			next.Status = strings.TrimSpace(p.Status)
			if !validAgentStatus(next.Status) {
				fields["status"] = "仅支持 active / suspended / terminated"
			}
		}
		if p.SetUserID {
			uid := blankToNil(p.UserID)
			if uid != nil {
				ok, err := s.repo.UserExists(ctx, *uid)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if !ok {
					fields["user_id"] = "用户不存在"
				}
			}
			next.UserID = uid
		}
		if len(fields) > 0 {
			return validationErr("代理参数校验失败", fields)
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateAgent(ctx, &next); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(ScopePlatform, "", "agent.update", EntityAgent, next.ID, before, agentSnapshot(&next))); err != nil {
			return err
		}
		ids, err := s.repo.ListAgentCityIDs(ctx, next.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if ids == nil {
			ids = []string{}
		}
		out = &AgentView{Agent: next, CityIDs: ids}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func agentSnapshot(a *Agent) map[string]any {
	return map[string]any{
		"id":            a.ID,
		"platform_id":   a.PlatformID,
		"user_id":       a.UserID,
		"name":          a.Name,
		"status":        a.Status,
		"contact_name":  a.ContactName,
		"contact_phone": a.ContactPhone,
	}
}

type agentCitySnapshot struct {
	ID        string     `json:"id"`
	AgentID   string     `json:"agent_id"`
	CityID    string     `json:"city_id"`
	ValidFrom time.Time  `json:"valid_from"`
	ValidTo   *time.Time `json:"valid_to"`
	Status    string     `json:"status"`
}

// GrantAgentCity 授予代理城市授权（同一代理 + 城市的有效时间窗不得重叠）。
func (s *service) GrantAgentCity(ctx context.Context, actor Actor, agentID string, in AgentCityInput) (*AgentView, error) {
	in.CityID = strings.TrimSpace(in.CityID)
	if in.CityID == "" {
		return nil, validationErr("城市 ID 不能为空", map[string]string{"city_id": "必填"})
	}
	var out *AgentView
	err := db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		agent, err := s.repo.GetAgentByID(ctx, agentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if agent == nil {
			return apperr.NotFound("代理不存在")
		}
		city, err := s.repo.GetCityByID(ctx, in.CityID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if city == nil {
			return validationErr("城市不存在", map[string]string{"city_id": "城市不存在"})
		}
		if city.PlatformID != agent.PlatformID {
			return validationErr("城市不属于该代理所在平台", map[string]string{"city_id": "平台不一致"})
		}
		now := s.now()
		validFrom := now
		if in.ValidFrom != nil {
			validFrom = in.ValidFrom.UTC()
		}
		var validTo *time.Time
		if in.ValidTo != nil {
			t := in.ValidTo.UTC()
			validTo = &t
		}
		if validTo != nil && !validTo.After(validFrom) {
			return validationErr("valid_to 必须晚于 valid_from", map[string]string{"valid_to": "必须晚于 valid_from"})
		}
		rows, err := s.repo.LockAgentCityRows(ctx, agent.ID, city.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		// 处理时间窗重叠：若已有开放窗口且新窗口起点更晚，则在 validFrom 处结束旧窗口；否则视为冲突。
		for i := range rows {
			old := rows[i]
			if old.Status != StatusActive {
				continue
			}
			overlaps := (validTo == nil || old.ValidFrom.Before(*validTo)) &&
				(old.ValidTo == nil || old.ValidTo.After(validFrom))
			if !overlaps {
				continue
			}
			if old.ValidTo == nil && validFrom.After(old.ValidFrom) {
				if err := s.repo.EndAgentCityRow(ctx, old.ID, validFrom, StatusEnded); err != nil {
					return dberr.Map(err, "", "")
				}
				continue
			}
			return apperr.Conflict("该代理在此城市已存在时间重叠的授权")
		}
		row := &AgentCity{
			ID:        idgen.NewAt(now, nil),
			AgentID:   agent.ID,
			CityID:    city.ID,
			ValidFrom: validFrom,
			ValidTo:   validTo,
			Status:    StatusActive,
			CreatedAt: now,
			UpdatedAt: now,
		}
		row.GrantedBy = strPtr(actor.ID)
		if err := s.repo.CreateAgentCity(ctx, row); err != nil {
			return dberr.Map(err, "授权冲突", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(ScopePlatform, "", "agent.city_grant", EntityAgent, agent.ID, nil, agentCitySnapshot{
			ID: row.ID, AgentID: row.AgentID, CityID: row.CityID, ValidFrom: row.ValidFrom, ValidTo: row.ValidTo, Status: row.Status,
		})); err != nil {
			return err
		}
		ids, err := s.repo.ListAgentCityIDs(ctx, agent.ID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if ids == nil {
			ids = []string{}
		}
		out = &AgentView{Agent: *agent, CityIDs: ids}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeAgentCity 收回代理城市授权（当前开放窗口置 valid_to=now, status=revoked；尚未开始的窗口直接删除）。
func (s *service) RevokeAgentCity(ctx context.Context, actor Actor, agentID, cityID string) error {
	return db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		agent, err := s.repo.GetAgentByID(ctx, agentID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if agent == nil {
			return apperr.NotFound("代理不存在")
		}
		row, err := s.repo.GetAgentCityRow(ctx, agentID, cityID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if row == nil {
			return apperr.NotFound("该代理未授权此城市")
		}
		before := agentCitySnapshot{
			ID: row.ID, AgentID: row.AgentID, CityID: row.CityID, ValidFrom: row.ValidFrom, ValidTo: row.ValidTo, Status: row.Status,
		}
		now := s.now()
		var after agentCitySnapshot
		if now.After(row.ValidFrom) {
			if err := s.repo.EndAgentCityRow(ctx, row.ID, now, StatusRevoked); err != nil {
				return dberr.Map(err, "", "")
			}
			after = agentCitySnapshot{ID: row.ID, AgentID: row.AgentID, CityID: row.CityID, ValidFrom: row.ValidFrom, ValidTo: &now, Status: StatusRevoked}
		} else {
			if err := s.repo.DeleteAgentCityRow(ctx, row.ID); err != nil {
				return dberr.Map(err, "", "")
			}
			after = agentCitySnapshot{ID: row.ID, AgentID: row.AgentID, CityID: row.CityID, ValidFrom: row.ValidFrom, ValidTo: nowOrNil(now), Status: "deleted"}
		}
		return audit.Record(ctx, tx, actor.event(ScopePlatform, "", "agent.city_revoke", EntityAgent, agentID, before, after))
	})
}

func nowOrNil(t time.Time) *time.Time { return &t }

// ---- 功能开关 ----

// mapFlagScope 将 API 层范围类型映射为 DB 层（global → platform + 空 scope_id；platform 兼容内部调用）。
func mapFlagScope(apiScope, scopeID string) (string, string, *apperr.E) {
	scopeType := strings.TrimSpace(apiScope)
	scopeID = strings.TrimSpace(scopeID)
	switch scopeType {
	case "global", ScopePlatform:
		if scopeID != "" {
			return "", "", validationErr("global 范围不允许指定 scope_id", map[string]string{"scope_id": "必须为空"})
		}
		return ScopePlatform, "", nil
	case "city", "merchant":
		if scopeID == "" {
			return "", "", validationErr("该范围必须指定 scope_id", map[string]string{"scope_id": "必填"})
		}
		if len(scopeID) > 26 {
			return "", "", validationErr("scope_id 不合法", map[string]string{"scope_id": "长度超出限制"})
		}
		return scopeType, scopeID, nil
	default:
		return "", "", validationErr("不支持的开关范围类型", map[string]string{"scope_type": "仅支持 global / city / merchant"})
	}
}

func (s *service) checkScopeTarget(ctx context.Context, dbScopeType, scopeID string) *apperr.E {
	switch dbScopeType {
	case "city":
		c, err := s.repo.GetCityByID(ctx, scopeID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if c == nil {
			return validationErr("城市不存在", map[string]string{"scope_id": "城市不存在"})
		}
	case "merchant":
		m, err := s.repo.GetMerchantByID(ctx, scopeID)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if m == nil {
			return validationErr("商户不存在", map[string]string{"scope_id": "商户不存在"})
		}
	}
	return nil
}

// ListFlags 查询开关（可按范围过滤；不做层级合并，合并逻辑由 T05 featureflag.Resolve 提供）。
func (s *service) ListFlags(ctx context.Context, scopeType, scopeID *string) ([]FeatureFlag, error) {
	var dbScopeType *string
	if scopeType != nil && strings.TrimSpace(*scopeType) != "" {
		st := strings.TrimSpace(*scopeType)
		switch st {
		case "global", ScopePlatform:
			v := ScopePlatform
			dbScopeType = &v
		case "city", "merchant":
			dbScopeType = &st
		default:
			return nil, validationErr("不支持的开关范围类型", map[string]string{"scope_type": "仅支持 global / city / merchant"})
		}
	}
	rows, err := s.repo.ListFlags(ctx, dbScopeType, scopeID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return rows, nil
}

type flagState struct {
	Enabled    bool           `json:"enabled"`
	Killed     bool           `json:"killed"`
	ConfigJSON map[string]any `json:"config_json"`
	Version    int            `json:"version"`
}

func flagSnapshot(f *FeatureFlag) flagState {
	st := flagState{Enabled: f.Enabled, Killed: f.Killed, Version: f.ConfigVersion, ConfigJSON: map[string]any{}}
	if len(f.ConfigJSON) > 0 {
		var m map[string]any
		if err := json.Unmarshal(f.ConfigJSON, &m); err == nil && m != nil {
			st.ConfigJSON = m
		}
	}
	return st
}

func snapshotToFlagState(raw []byte) (flagState, bool) {
	if len(raw) == 0 {
		return flagState{}, false
	}
	var st flagState
	if err := json.Unmarshal(raw, &st); err != nil {
		return flagState{}, false
	}
	if st.ConfigJSON == nil {
		st.ConfigJSON = map[string]any{}
	}
	return st, true
}

// PutFlag 写入开关（scope 级 config_version 单调递增；同事务写 feature_flag_history + audit_log）。
func (s *service) PutFlag(ctx context.Context, actor Actor, in FeatureFlagUpdate) (*FeatureFlag, error) {
	dbScopeType, scopeID, appErr := mapFlagScope(in.ScopeType, in.ScopeID)
	if appErr != nil {
		return nil, appErr
	}
	in.FeatureKey = strings.TrimSpace(in.FeatureKey)
	if in.FeatureKey == "" {
		return nil, validationErr("feature_key 不能为空", map[string]string{"feature_key": "必填"})
	}
	if !featureflag.IsKnown(in.FeatureKey) {
		return nil, validationErr("未知的功能开关键", map[string]string{"feature_key": "不支持的 feature_key"})
	}
	reason := strings.TrimSpace(in.Reason)
	if utf8.RuneCountInString(reason) > 255 {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	if appErr := s.checkScopeTarget(ctx, dbScopeType, scopeID); appErr != nil {
		return nil, appErr
	}
	var out *FeatureFlag
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		now := s.now()
		cur, err := s.repo.LockFlag(ctx, dbScopeType, scopeID, in.FeatureKey)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		var beforeState *flagState
		var flag *FeatureFlag
		if cur == nil {
			flag = &FeatureFlag{
				ID:            idgen.NewAt(now, nil),
				ScopeType:     dbScopeType,
				ScopeID:       scopeID,
				FeatureKey:    in.FeatureKey,
				Enabled:       in.Enabled,
				Killed:        false,
				ConfigVersion: 1,
				UpdatedBy:     strPtr(actor.ID),
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if in.ValueJSON != nil {
				b, err := json.Marshal(*in.ValueJSON)
				if err != nil {
					return apperr.Validation("value_json 不是合法 JSON")
				}
				flag.ConfigJSON = b
			}
			if err := s.repo.CreateFlag(ctx, flag); err != nil {
				// 并发首次创建同一 (scope, key) 时唯一键冲突：以新事务重试，重试后走更新分支。
				return mapWriteErr(err, "功能开关已存在", "关联资源不存在或归属不一致", true)
			}
		} else {
			bs := flagSnapshot(cur)
			beforeState = &bs
			next := *cur
			next.Enabled = in.Enabled
			next.ConfigVersion = cur.ConfigVersion + 1
			next.UpdatedBy = strPtr(actor.ID)
			next.UpdatedAt = now
			if in.ValueJSON != nil {
				b, err := json.Marshal(*in.ValueJSON)
				if err != nil {
					return apperr.Validation("value_json 不是合法 JSON")
				}
				next.ConfigJSON = b
			} else {
				next.ConfigJSON = nil
			}
			if err := s.repo.UpdateFlag(ctx, &next); err != nil {
				return mapWriteErr(err, "", "", false)
			}
			flag = &next
		}
		afterState := flagSnapshot(flag)
		var beforeJSON []byte
		if beforeState != nil {
			beforeJSON, _ = json.Marshal(*beforeState)
		}
		afterJSON, _ := json.Marshal(afterState)
		h := &FeatureFlagHistory{
			ID:            idgen.NewAt(now, nil),
			FlagID:        flag.ID,
			ScopeType:     flag.ScopeType,
			ScopeID:       flag.ScopeID,
			FeatureKey:    flag.FeatureKey,
			Action:        "update",
			BeforeJSON:    beforeJSON,
			AfterJSON:     afterJSON,
			ConfigVersion: flag.ConfigVersion,
			ActorID:       strPtr(actor.ID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if reason != "" {
			h.Reason = strPtr(reason)
		}
		if err := s.repo.CreateFlagHistory(ctx, h); err != nil {
			return mapWriteErr(err, "", "", false)
		}
		var beforeSnapshot any
		if beforeState != nil {
			beforeSnapshot = *beforeState
		}
		ev := actor.event(flag.ScopeType, flag.ScopeID, "feature_flag.update", EntityFeatureFlag, flag.ID, beforeSnapshot, afterState)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		out = flag
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListFlagHistory 分页查询开关历史。
func (s *service) ListFlagHistory(ctx context.Context, f FlagHistoryFilter, page Page) ([]FeatureFlagHistory, int64, error) {
	ff := FlagHistoryFilter{ScopeID: f.ScopeID, FeatureKey: f.FeatureKey}
	if f.ScopeType != nil && strings.TrimSpace(*f.ScopeType) != "" {
		st := strings.TrimSpace(*f.ScopeType)
		switch st {
		case "global", ScopePlatform:
			v := ScopePlatform
			ff.ScopeType = &v
		case "city", "merchant":
			ff.ScopeType = &st
		default:
			return nil, 0, validationErr("不支持的开关范围类型", map[string]string{"scope_type": "仅支持 global / city / merchant"})
		}
	}
	rows, total, err := s.repo.ListFlagHistory(ctx, ff, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// KillFlag 一键全局关闭某 feature（平台级 killed=true，优先级最高；保留 enabled/config_json）。
func (s *service) KillFlag(ctx context.Context, actor Actor, key, reason string) (*FeatureFlag, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, validationErr("feature_key 不能为空", map[string]string{"feature_key": "必填"})
	}
	if !featureflag.IsKnown(key) {
		return nil, validationErr("未知的功能开关键", map[string]string{"feature_key": "不支持的 feature_key"})
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 255 {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *FeatureFlag
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		now := s.now()
		cur, err := s.repo.LockFlag(ctx, ScopePlatform, "", key)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		var beforeState *flagState
		var flag *FeatureFlag
		if cur == nil {
			// 首次 kill（此前无平台开关行）时记录该键的注册表默认状态为 before，
			// 使 RollbackFlag 可恢复到默认行为（否则新建的 kill 记录无 before 快照无法回滚）。
			def := featureflag.DefaultValue(key)
			beforeState = &flagState{Enabled: def, Killed: false, ConfigJSON: map[string]any{}, Version: 0}
			flag = &FeatureFlag{
				ID:            idgen.NewAt(now, nil),
				ScopeType:     ScopePlatform,
				ScopeID:       "",
				FeatureKey:    key,
				Enabled:       false,
				Killed:        true,
				ConfigVersion: 1,
				UpdatedBy:     strPtr(actor.ID),
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := s.repo.CreateFlag(ctx, flag); err != nil {
				return mapWriteErr(err, "功能开关已存在", "", true)
			}
		} else {
			bs := flagSnapshot(cur)
			beforeState = &bs
			next := *cur
			next.Killed = true
			next.ConfigVersion = cur.ConfigVersion + 1
			next.UpdatedBy = strPtr(actor.ID)
			next.UpdatedAt = now
			if err := s.repo.UpdateFlag(ctx, &next); err != nil {
				return mapWriteErr(err, "", "", false)
			}
			flag = &next
		}
		afterState := flagSnapshot(flag)
		var beforeJSON []byte
		if beforeState != nil {
			beforeJSON, _ = json.Marshal(*beforeState)
		}
		afterJSON, _ := json.Marshal(afterState)
		h := &FeatureFlagHistory{
			ID:            idgen.NewAt(now, nil),
			FlagID:        flag.ID,
			ScopeType:     flag.ScopeType,
			ScopeID:       flag.ScopeID,
			FeatureKey:    flag.FeatureKey,
			Action:        "kill",
			BeforeJSON:    beforeJSON,
			AfterJSON:     afterJSON,
			ConfigVersion: flag.ConfigVersion,
			ActorID:       strPtr(actor.ID),
			Reason:        blankToNil(&reason),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := s.repo.CreateFlagHistory(ctx, h); err != nil {
			return mapWriteErr(err, "", "", false)
		}
		var beforeSnapshot any
		if beforeState != nil {
			beforeSnapshot = *beforeState
		}
		ev := actor.event(ScopePlatform, "", "feature_flag.kill", EntityFeatureFlag, flag.ID, beforeSnapshot, afterState)
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		out = flag
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RollbackFlag 以目标 config_version 的 before 值为新版本（生成新 config_version，不修改历史）。
func (s *service) RollbackFlag(ctx context.Context, actor Actor, id string, version int, reason string) (*FeatureFlag, error) {
	if version < 1 {
		return nil, validationErr("version 必须大于等于 1", map[string]string{"version": "必须大于等于 1"})
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 255 {
		return nil, validationErr("原因长度不能超过 255 个字符", map[string]string{"reason": "长度超出限制"})
	}
	var out *FeatureFlag
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		flag, err := s.repo.LockFlagByID(ctx, id)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		if flag == nil {
			return apperr.NotFound("功能开关不存在")
		}
		hist, err := s.repo.GetFlagHistoryByVersion(ctx, flag.ID, version)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		if hist == nil {
			return apperr.NotFound("目标版本不存在")
		}
		target, ok := snapshotToFlagState(hist.BeforeJSON)
		if !ok {
			return apperr.Conflict("目标版本没有可回滚的历史快照")
		}
		now := s.now()
		before := flagSnapshot(flag)
		next := *flag
		next.Enabled = target.Enabled
		next.Killed = target.Killed
		if len(target.ConfigJSON) > 0 {
			b, err := json.Marshal(target.ConfigJSON)
			if err != nil {
				return apperr.Internal("")
			}
			next.ConfigJSON = b
		} else {
			next.ConfigJSON = nil
		}
		next.ConfigVersion = flag.ConfigVersion + 1
		next.UpdatedBy = strPtr(actor.ID)
		next.UpdatedAt = now
		if err := s.repo.UpdateFlag(ctx, &next); err != nil {
			return mapWriteErr(err, "", "", false)
		}
		beforeJSON, _ := json.Marshal(before)
		afterJSON, _ := json.Marshal(flagSnapshot(&next))
		h := &FeatureFlagHistory{
			ID:            idgen.NewAt(now, nil),
			FlagID:        next.ID,
			ScopeType:     next.ScopeType,
			ScopeID:       next.ScopeID,
			FeatureKey:    next.FeatureKey,
			Action:        "rollback",
			BeforeJSON:    beforeJSON,
			AfterJSON:     afterJSON,
			ConfigVersion: next.ConfigVersion,
			ActorID:       strPtr(actor.ID),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if reason != "" {
			h.Reason = strPtr(reason)
		}
		if err := s.repo.CreateFlagHistory(ctx, h); err != nil {
			return mapWriteErr(err, "", "", false)
		}
		ev := actor.event(next.ScopeType, next.ScopeID, "feature_flag.rollback", EntityFeatureFlag, next.ID, before, flagSnapshot(&next))
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		out = &next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- 试点白名单 ----

func validPilotScope(st string) bool {
	switch st {
	case "city", "merchant", "user":
		return true
	}
	return false
}

// ListPilotWhitelist 分页查询白名单。
func (s *service) ListPilotWhitelist(ctx context.Context, scopeType *string, page Page) ([]PilotWhitelist, int64, error) {
	if scopeType != nil && strings.TrimSpace(*scopeType) != "" && !validPilotScope(strings.TrimSpace(*scopeType)) {
		return nil, 0, validationErr("不支持的白名单范围类型", map[string]string{"scope_type": "仅支持 city / merchant / user"})
	}
	rows, total, err := s.repo.ListPilotWhitelist(ctx, scopeType, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// UpsertPilotWhitelist 新增或重新启用白名单（按 (scope_type, scope_id) 幂等）。
func (s *service) UpsertPilotWhitelist(ctx context.Context, actor Actor, in PilotWhitelistInput) (*PilotWhitelist, error) {
	in.ScopeType = strings.TrimSpace(in.ScopeType)
	in.ScopeID = strings.TrimSpace(in.ScopeID)
	fields := map[string]string{}
	if !validPilotScope(in.ScopeType) {
		fields["scope_type"] = "仅支持 city / merchant / user"
	}
	if in.ScopeID == "" {
		fields["scope_id"] = "必填"
	} else if len(in.ScopeID) > 26 {
		fields["scope_id"] = "长度超出限制"
	}
	in.Note = blankToNil(in.Note)
	if in.Note != nil && utf8.RuneCountInString(*in.Note) > 255 {
		fields["note"] = "长度不能超过 255 个字符"
	}
	if len(fields) > 0 {
		return nil, validationErr("白名单参数校验失败", fields)
	}
	var out *PilotWhitelist
	err := s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		switch in.ScopeType {
		case "city":
			c, err := s.repo.GetCityByID(ctx, in.ScopeID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if c == nil {
				return validationErr("城市不存在", map[string]string{"scope_id": "城市不存在"})
			}
		case "merchant":
			m, err := s.repo.GetMerchantByID(ctx, in.ScopeID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if m == nil {
				return validationErr("商户不存在", map[string]string{"scope_id": "商户不存在"})
			}
		case "user":
			ok, err := s.repo.UserExists(ctx, in.ScopeID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !ok {
				return validationErr("用户不存在", map[string]string{"scope_id": "用户不存在"})
			}
		}
		now := s.now()
		cur, err := s.repo.LockPilotWhitelist(ctx, in.ScopeType, in.ScopeID)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		var before, after map[string]any
		var row *PilotWhitelist
		if cur == nil {
			row = &PilotWhitelist{
				ID:        idgen.NewAt(now, nil),
				ScopeType: in.ScopeType,
				ScopeID:   in.ScopeID,
				Status:    StatusActive,
				Enabled:   true,
				ExpiresAt: in.ExpiresAt,
				Note:      in.Note,
				AddedBy:   strPtr(actor.ID),
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := s.repo.CreatePilotWhitelist(ctx, row); err != nil {
				return mapWriteErr(err, "白名单已存在", "", true)
			}
		} else {
			before = pilotSnapshot(cur)
			next := *cur
			next.Status = StatusActive
			next.Enabled = true
			next.ExpiresAt = in.ExpiresAt
			next.Note = in.Note
			next.AddedBy = strPtr(actor.ID)
			next.UpdatedAt = now
			if err := s.repo.UpdatePilotWhitelist(ctx, &next); err != nil {
				return mapWriteErr(err, "", "", false)
			}
			row = &next
		}
		after = pilotSnapshot(row)
		if err := audit.Record(ctx, tx, actor.event(in.ScopeType, in.ScopeID, "pilot_whitelist.upsert", EntityPilotWhitelist, row.ID, before, after)); err != nil {
			return err
		}
		out = row
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeletePilotWhitelist 移除白名单（不存在返回 404）。
func (s *service) DeletePilotWhitelist(ctx context.Context, actor Actor, scopeType, scopeID string) error {
	scopeType = strings.TrimSpace(scopeType)
	scopeID = strings.TrimSpace(scopeID)
	if !validPilotScope(scopeType) {
		return validationErr("不支持的白名单范围类型", map[string]string{"scope_type": "仅支持 city / merchant / user"})
	}
	if scopeID == "" {
		return validationErr("scope_id 不能为空", map[string]string{"scope_id": "必填"})
	}
	return s.withWriteTx(ctx, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockPilotWhitelist(ctx, scopeType, scopeID)
		if err != nil {
			return mapWriteErr(err, "", "", false)
		}
		if cur == nil {
			return apperr.NotFound("白名单记录不存在")
		}
		before := pilotSnapshot(cur)
		if err := s.repo.DeletePilotWhitelist(ctx, cur.ID); err != nil {
			return mapWriteErr(err, "", "", false)
		}
		return audit.Record(ctx, tx, actor.event(scopeType, scopeID, "pilot_whitelist.remove", EntityPilotWhitelist, cur.ID, before, nil))
	})
}

func pilotSnapshot(p *PilotWhitelist) map[string]any {
	return map[string]any{
		"id":         p.ID,
		"scope_type": p.ScopeType,
		"scope_id":   p.ScopeID,
		"status":     p.Status,
		"enabled":    p.Enabled,
		"expires_at": p.ExpiresAt,
		"note":       p.Note,
	}
}

// ---- 审计日志 ----

// ListAuditLogs 分页查询审计日志（仅平台管理员可访问，权限在 handler 层校验）。
func (s *service) ListAuditLogs(ctx context.Context, f AuditFilter, page Page) ([]AuditLogRow, int64, error) {
	rows, total, err := s.repo.ListAuditLogs(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}
