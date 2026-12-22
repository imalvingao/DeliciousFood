package ai

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// Options 是 AI 域服务依赖选项。
type Options struct {
	Flags *featureflag.Resolver
	// Access 是授权只读存储（默认由 DB 构造 authz.NewDBStore）。
	Access authz.Store
	// Provider 可直接注入自定义 Provider（单测/扩展）；非 nil 时忽略 ProviderName/APIBase/APIKey/Model。
	Provider Provider
	// ProviderName 是配置的提供方名称（""|mock|openai_compatible）。
	ProviderName    string
	APIBase         string
	APIKey          string
	Model           string
	DailyQuota      int
	ProviderTimeout time.Duration
	HTTPClient      *http.Client
	Logger          *slog.Logger
}

// Service 是 AI 域业务服务：统一 Provider 生成、人工审批/反馈、降级与知识系统。
type Service struct {
	repo            *Repo
	gdb             *gorm.DB
	clk             clock.Clock
	flags           *featureflag.Resolver
	access          authz.Store
	provider        Provider
	providerName    string
	configured      bool
	degradedReason  string
	dailyQuota      int
	providerTimeout time.Duration
	logger          *slog.Logger
}

// NewService 构造 AI 域服务。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock, opts Options) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	if repo == nil && gdb != nil {
		repo = NewRepo(gdb)
	}
	access := opts.Access
	if access == nil && gdb != nil {
		access = authz.NewDBStore(gdb)
	}
	timeout := opts.ProviderTimeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	quota := opts.DailyQuota
	if quota <= 0 {
		quota = 100
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Service{
		repo:            repo,
		gdb:             gdb,
		clk:             clk,
		flags:           opts.Flags,
		access:          access,
		dailyQuota:      quota,
		providerTimeout: timeout,
		logger:          logger,
	}
	if opts.Provider != nil {
		name := strings.TrimSpace(opts.ProviderName)
		if name == "" {
			name = opts.Provider.Name()
		}
		s.provider = opts.Provider
		s.providerName = name
		s.configured = true
	} else {
		p, name, configured, reason := NewProvider(ProviderOptions{
			Name:       opts.ProviderName,
			APIBase:    opts.APIBase,
			APIKey:     opts.APIKey,
			Model:      opts.Model,
			HTTPClient: opts.HTTPClient,
			Timeout:    timeout,
		})
		s.provider = p
		s.providerName = name
		s.configured = configured
		s.degradedReason = reason
	}
	return s
}

// ProviderName 返回生效提供方名称（供测试/装配检查）。
func (s *Service) ProviderName() string { return s.providerName }

// Configured 表示是否配置了可用模型（false 表示恒降级）。
func (s *Service) Configured() bool { return s.configured }

func (s *Service) now() time.Time { return s.clk.Now().UTC() }

func (s *Service) withTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return db.WithTx(ctx, s.gdb, fn)
}

func dbErr(err error) *apperr.E {
	if err == nil {
		return nil
	}
	return dberr.Map(err, "", "")
}

// ---- 授权判定（Authz.Require 语义：以 role_grant 为权威，范围来自服务端资源查询） ----

func (s *Service) requireUser(actor Actor) *apperr.E {
	if strings.TrimSpace(actor.UserID) == "" {
		return apperr.Unauthenticated("缺少认证令牌")
	}
	return nil
}

func (s *Service) loadGrants(ctx context.Context, userID string) ([]authz.GrantRow, *apperr.E) {
	if s.access == nil {
		return nil, apperr.Forbidden("没有操作权限")
	}
	grants, err := s.access.ListActiveGrants(ctx, userID)
	if err != nil {
		return nil, apperr.DependencyUnavailable("依赖服务不可用")
	}
	return grants, nil
}

func isPlatformAdminGrant(g authz.GrantRow) bool {
	return g.Role == authz.RolePlatformAdmin && g.ScopeType == authz.ScopePlatform
}

func (s *Service) requireAdmin(ctx context.Context, actor Actor) (string, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return "", appErr
	}
	grants, appErr := s.loadGrants(ctx, actor.UserID)
	if appErr != nil {
		return "", appErr
	}
	for _, g := range grants {
		if isPlatformAdminGrant(g) {
			return g.Role, nil
		}
	}
	return "", apperr.Forbidden("没有操作权限")
}

// authorizeScope 校验主体对目标作用域的访问权：
//   - platform_admin（scope platform）可访问全部作用域；
//   - 商户作用域要求 merchant_owner/merchant_staff 授权（needOwner 时仅 owner）；
//   - 城市作用域要求 city_operator 或 city_agent 授权（city_agent 还需有效 active 代理城市）；
//   - platform 作用域仅平台管理员可访问。
func (s *Service) authorizeScope(ctx context.Context, actor Actor, scopeType, scopeID string, needOwner bool) (string, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return "", appErr
	}
	grants, appErr := s.loadGrants(ctx, actor.UserID)
	if appErr != nil {
		return "", appErr
	}
	for _, g := range grants {
		if isPlatformAdminGrant(g) {
			return g.Role, nil
		}
	}
	switch scopeType {
	case ScopeMerchant:
		for _, g := range grants {
			if g.ScopeType != authz.ScopeMerchant || g.ScopeID != scopeID {
				continue
			}
			if g.Role == authz.RoleMerchantOwner {
				return g.Role, nil
			}
			if g.Role == authz.RoleMerchantStaff && !needOwner {
				return g.Role, nil
			}
		}
	case ScopeCity:
		for _, g := range grants {
			if g.ScopeType != authz.ScopeCity || g.ScopeID != scopeID {
				continue
			}
			switch g.Role {
			case authz.RoleCityOperator:
				return g.Role, nil
			case authz.RoleCityAgent:
				if s.access == nil {
					continue
				}
				ok, err := s.access.HasActiveAgentCity(ctx, actor.UserID, scopeID, s.now())
				if err != nil {
					return "", apperr.DependencyUnavailable("依赖服务不可用")
				}
				if ok {
					return g.Role, nil
				}
			}
		}
	case ScopePlatform:
		// 仅平台管理员（已在上面处理）。
	}
	return "", apperr.Forbidden("没有操作权限")
}

// listAccess 返回主体在 AI 建议列表中可见的作用域集合；admin 返回 allAccess=true。
func (s *Service) listAccess(ctx context.Context, actor Actor) (allAccess bool, access []ScopeRef, role string, appErr *apperr.E) {
	if appErr = s.requireUser(actor); appErr != nil {
		return false, nil, "", appErr
	}
	grants, appErr := s.loadGrants(ctx, actor.UserID)
	if appErr != nil {
		return false, nil, "", appErr
	}
	seen := map[string]bool{}
	for _, g := range grants {
		if isPlatformAdminGrant(g) {
			return true, nil, g.Role, nil
		}
	}
	for _, g := range grants {
		var ref ScopeRef
		switch g.Role {
		case authz.RoleMerchantOwner, authz.RoleMerchantStaff:
			if g.ScopeType == authz.ScopeMerchant && g.ScopeID != "" {
				ref = ScopeRef{Type: ScopeMerchant, ID: g.ScopeID}
			}
		case authz.RoleCityOperator:
			if g.ScopeType == authz.ScopeCity && g.ScopeID != "" {
				ref = ScopeRef{Type: ScopeCity, ID: g.ScopeID}
			}
		case authz.RoleCityAgent:
			if g.ScopeType == authz.ScopeCity && g.ScopeID != "" && s.access != nil {
				ok, err := s.access.HasActiveAgentCity(ctx, actor.UserID, g.ScopeID, s.now())
				if err != nil {
					return false, nil, "", apperr.DependencyUnavailable("依赖服务不可用")
				}
				if ok {
					ref = ScopeRef{Type: ScopeCity, ID: g.ScopeID}
				}
			}
		}
		if ref.Type == "" {
			continue
		}
		key := ref.Type + ":" + ref.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		access = append(access, ref)
		if role == "" {
			role = g.Role
		}
	}
	if len(access) == 0 {
		return false, nil, "", apperr.Forbidden("没有操作权限")
	}
	return false, access, role, nil
}

// resolvedScope 是已校验存在性的作用域及其归属。
type resolvedScope struct {
	ScopeType  string
	ScopeID    string
	CityID     string
	MerchantID string
	PlatformID string
}

func (s *Service) resolveScope(ctx context.Context, scopeType, scopeID string) (resolvedScope, *apperr.E) {
	st := strings.ToLower(strings.TrimSpace(scopeType))
	if !isScopeType(st) {
		return resolvedScope{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "scope_type", Message: "必须为 merchant/city/platform 之一",
		})
	}
	id := strings.TrimSpace(scopeID)
	if id == "" {
		return resolvedScope{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "scope_id", Message: "不能为空",
		})
	}
	rs := resolvedScope{ScopeType: st, ScopeID: id}
	switch st {
	case ScopeMerchant:
		cityID, platformID, found, err := s.repo.MerchantScope(ctx, id)
		if err != nil {
			return resolvedScope{}, apperr.DependencyUnavailable("依赖服务不可用")
		}
		if !found {
			return resolvedScope{}, apperr.NotFound("商户不存在")
		}
		rs.CityID, rs.MerchantID, rs.PlatformID = cityID, id, platformID
	case ScopeCity:
		platformID, found, err := s.repo.CityPlatform(ctx, id)
		if err != nil {
			return resolvedScope{}, apperr.DependencyUnavailable("依赖服务不可用")
		}
		if !found {
			return resolvedScope{}, apperr.NotFound("城市不存在")
		}
		rs.CityID, rs.PlatformID = id, platformID
	case ScopePlatform:
		found, err := s.repo.PlatformExists(ctx, id)
		if err != nil {
			return resolvedScope{}, apperr.DependencyUnavailable("依赖服务不可用")
		}
		if !found {
			return resolvedScope{}, apperr.NotFound("平台不存在")
		}
		rs.PlatformID = id
	}
	return rs, nil
}

func (s *Service) checkScopeFeature(ctx context.Context, rs resolvedScope, assistant string) *apperr.E {
	key := featureKeyForAssistant(assistant)
	if key == "" || s.flags == nil {
		return nil
	}
	_, appErr := s.flags.Check(ctx, featureflag.Scope{CityID: rs.CityID, MerchantID: rs.MerchantID}, key)
	return appErr
}

func (s *Service) auditEvent(actor Actor, scopeType, scopeID, action, targetType, targetID string, before, after any) audit.Event {
	role := strings.TrimSpace(actor.Role)
	if role == "" {
		role = authz.RoleCustomer
	}
	return audit.Event{
		ActorID:    actor.UserID,
		ActorType:  audit.ActorTypeUser,
		ActorRole:  role,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Before:     before,
		After:      after,
		RequestID:  actor.RequestID,
		IP:         actor.IP,
	}
}

// Status 返回 AI 提供方与助手可用状态；GET /v1/ai/status 始终 200（降级不返回 5xx）。
func (s *Service) Status(ctx context.Context) httpapi.AiStatusResponse {
	assistants := struct {
		Business bool `json:"business"`
		City     bool `json:"city"`
		Material bool `json:"material"`
	}{}
	checkEnabled := func(key string) bool {
		if s.flags == nil {
			return featureflag.DefaultValue(key)
		}
		d := s.flags.Resolve(ctx, featureflag.Scope{}, key)
		return d.Enabled && !d.Killed
	}
	assistants.Material = checkEnabled(featureflag.AIMaterial)
	assistants.Business = checkEnabled(featureflag.AIBusiness)
	assistants.City = checkEnabled(featureflag.AICity)

	resp := httpapi.AiStatusResponse{Assistants: assistants}
	configured := s.configured
	degraded := !configured
	resp.Configured = &configured
	resp.Degraded = &degraded
	if s.providerName != "" {
		name := s.providerName
		resp.Provider = &name
	}
	if !configured {
		resp.Status = httpapi.AiStatusResponseStatusDegraded
		msg := NoticeDegraded
		resp.Message = &msg
		reason := s.degradedReason
		if reason == "" {
			reason = "provider_not_configured"
		}
		resp.Reason = &reason
		return resp
	}
	if !assistants.Material && !assistants.Business && !assistants.City {
		resp.Status = httpapi.AiStatusResponseStatusDisabled
		msg := "AI 助手功能开关均已关闭"
		reason := "assistants_disabled"
		resp.Message = &msg
		resp.Reason = &reason
		return resp
	}
	resp.Status = httpapi.AiStatusResponseStatusOk
	msg := "AI 服务正常"
	resp.Message = &msg
	return resp
}
