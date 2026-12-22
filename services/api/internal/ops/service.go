package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// ---- 领域常量（与迁移 CHECK 约束一致） ----

const (
	RolePlatformAdmin = "platform_admin"
	RoleCityOperator  = "city_operator"
	RoleCityAgent     = "city_agent"

	ScopePlatform = "platform"
	ScopeCity     = "city"
	ScopeMerchant = "merchant"

	// 线索阶段（§4.5：lead→contacted→visited→onboarding→contract_signed→active/lost）
	LeadStageLead           = "lead"
	LeadStageContacted      = "contacted"
	LeadStageVisited        = "visited"
	LeadStageOnboarding     = "onboarding"
	LeadStageContractSigned = "contract_signed"
	LeadStageActive         = "active"
	LeadStageLost           = "lost"

	// 运营模板状态/分类
	TemplateStatusDraft         = "draft"
	TemplateStatusPendingReview = "pending_review"
	TemplateStatusPublished     = "published"
	TemplateStatusArchived      = "archived"

	TemplateCategoryMenuPublish = "menu_publish"
	TemplateCategoryPrep        = "prep"
	TemplateCategoryPricing     = "pricing"
	TemplateCategoryDeposit     = "deposit"
	TemplateCategoryCoCreation  = "co_creation"
	TemplateCategoryRetention   = "retention"

	// 培训任务
	TrainingStatusPending    = "pending"
	TrainingStatusInProgress = "in_progress"
	TrainingStatusCompleted  = "completed"
	TrainingStatusOverdue    = "overdue"
	TrainingStatusCancelled  = "cancelled"

	OwnerTypeAgent    = "agent"
	OwnerTypeMerchant = "merchant"

	// 巡检
	InspectionResultPass       = "pass"
	InspectionResultRectify    = "rectify"
	InspectionResultFail       = "fail"
	InspectionStatusSubmitted  = "submitted"
	InspectionStatusRectifying = "rectifying"
	InspectionStatusClosed     = "closed"

	// 服务工单
	TicketTypeComplaint          = "complaint"
	TicketTypeSupport            = "support"
	TicketTypeExceptionOrder     = "exception_order"
	TicketTypeInspectionFollowup = "inspection_followup"

	TicketPriorityLow    = "low"
	TicketPriorityNormal = "normal"
	TicketPriorityHigh   = "high"
	TicketPriorityUrgent = "urgent"

	TicketStatusOpen       = "open"
	TicketStatusAssigned   = "assigned"
	TicketStatusInProgress = "in_progress"
	TicketStatusResolved   = "resolved"
	TicketStatusClosed     = "closed"

	// 审计目标类型
	EntityLead       = "agent_onboarding_lead"
	EntityTemplate   = "operating_template"
	EntityTraining   = "training_task"
	EntityInspection = "inspection_record"
	EntityTicket     = "service_ticket"
	EntityMerchant   = "merchant"
	EntityRoleGrant  = "role_grant"
	EntityUser       = "user"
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

// Access 是当前操作者的运营数据访问范围（以 DB role_grant / agent_city 为权威）。
type Access struct {
	UserID        string
	Role          string
	PlatformAdmin bool
	PlatformID    string
	AgentID       string // 仅 city_agent：本人有效代理主体 ID
	Agent         *AgentRow
	CityIDs       []string
	CitySet       map[string]struct{}
	Cities        []CityRow
}

// HasCity 判断城市是否在授权范围内。
func (a *Access) HasCity(cityID string) bool {
	if a == nil {
		return false
	}
	if a.PlatformAdmin {
		return true
	}
	_, ok := a.CitySet[cityID]
	return ok
}

// IsCityAgent 判断是否为城市代理视角（需要按代理主体隔离）。
func (a *Access) IsCityAgent() bool {
	return a != nil && a.Role == RoleCityAgent
}

// scopeCityIDs 返回列表过滤用城市集合：平台管理员返回 nil（不过滤），其余返回授权城市。
func (a *Access) scopeCityIDs() []string {
	if a == nil || a.PlatformAdmin {
		return nil
	}
	out := make([]string, len(a.CityIDs))
	copy(out, a.CityIDs)
	return out
}

// Dashboard 是代理/运营看板聚合数据。
type Dashboard struct {
	Access              *Access
	MerchantCount       int64
	ActiveMerchantCount int64
	PendingLeads        int64
	OpenTickets         int64
	LeadsByStage        map[string]int64
	TrainingByStatus    map[string]int64
}

// LeadListFilter 是线索列表过滤条件。
type LeadListFilter struct {
	Stage string
}

// LeadInput 是创建线索输入。
type LeadInput struct {
	MerchantName string
	ContactName  *string
	ContactPhone *string
	Address      *string
	Source       *string
	Notes        *string
	CityID       string
	AgentID      *string
	OwnerUserID  *string
	Stage        *string
	NextActionAt *time.Time
}

// LeadPatch 是更新线索的部分字段输入。
type LeadPatch struct {
	SetMerchantName bool
	MerchantName    string
	SetContactName  bool
	ContactName     *string
	SetContactPhone bool
	ContactPhone    *string
	SetAddress      bool
	Address         *string
	SetSource       bool
	Source          *string
	SetNotes        bool
	Notes           *string
	SetNextActionAt bool
	NextActionAt    *time.Time
	SetOwnerUserID  bool
	OwnerUserID     *string
	SetCityID       bool
	CityID          string
	SetStage        bool
	Stage           string
}

// LeadConvertInput 是线索转商户输入。
type LeadConvertInput struct {
	OwnerUserID  *string
	OwnerPhone   *string
	MerchantName *string
	Category     *string
	Description  *string
	Address      *string
	Phone        *string
}

// TemplateInput 是创建运营模板输入。
type TemplateInput struct {
	Title      string
	Category   string
	Content    string
	ScopeType  string
	ScopeID    *string
	CityID     *string
	MerchantID *string
	Status     *string
}

// TrainingTaskInput 是创建培训任务输入。
type TrainingTaskInput struct {
	Title          string
	Description    *string
	OwnerType      string
	OwnerID        string
	MerchantID     *string
	AgentID        *string
	TemplateID     *string
	AssigneeUserID *string
	DueAt          *time.Time
	CityID         *string
}

// TrainingTaskPatch 是培训任务更新输入。
type TrainingTaskPatch struct {
	SetTitle       bool
	Title          string
	SetDescription bool
	Description    *string
	SetAssignee    bool
	AssigneeUserID *string
	SetDueAt       bool
	DueAt          *time.Time
	SetStatus      bool
	Status         string
	SetFeedback    bool
	Feedback       map[string]any
}

// FindingInput 是巡检检查项结果。
type FindingInput struct {
	Item   string  `json:"item"`
	Passed bool    `json:"passed"`
	Note   *string `json:"note,omitempty"`
}

// InspectionInput 是提交巡检输入（兼容 OpenAPI score/findings/media_urls/note 与架构 checklist/result/attachments）。
type InspectionInput struct {
	MerchantID        string
	AgentID           *string
	InspectedAt       *time.Time
	Score             *int
	Findings          []FindingInput
	FindingsSet       bool
	MediaURLs         []string
	MediaURLsSet      bool
	Note              *string
	Checklist         any
	Attachments       any
	Result            *string
	RectificationNote *string
	Status            *string
}

// ServiceTicketInput 是创建服务工单输入。
type ServiceTicketInput struct {
	MerchantID       string
	AgentID          *string
	Type             string
	Priority         string
	Title            string
	Description      *string
	AssigneeUserID   *string
	RelatedBookingID *string
}

// ServiceTicketPatch 是更新服务工单输入。
type ServiceTicketPatch struct {
	SetTitle       bool
	Title          string
	SetDescription bool
	Description    *string
	SetPriority    bool
	Priority       string
	SetStatus      bool
	Status         string
	SetAssignee    bool
	AssigneeUserID *string
	SetResolution  bool
	Resolution     *string
}

// Service 是 ops 模块对外暴露的业务接口。
type Service interface {
	ResolveAccess(ctx context.Context, userID string) (*Access, error)

	GetAgentDashboard(ctx context.Context, actor Actor) (*Dashboard, error)
	ListAgentCities(ctx context.Context, actor Actor) ([]CityRow, error)
	ListAgentMerchants(ctx context.Context, actor Actor, status string, page Page) ([]MerchantRow, int64, error)
	GetAgentMerchant(ctx context.Context, actor Actor, id string) (*MerchantRow, error)

	ListLeads(ctx context.Context, actor Actor, f LeadListFilter, page Page) ([]AgentOnboardingLead, int64, error)
	GetLead(ctx context.Context, actor Actor, id string) (*AgentOnboardingLead, error)
	CreateLead(ctx context.Context, actor Actor, in LeadInput) (*AgentOnboardingLead, error)
	UpdateLead(ctx context.Context, actor Actor, id string, p LeadPatch) (*AgentOnboardingLead, error)
	AdvanceLeadStage(ctx context.Context, actor Actor, id, stage, note string) (*AgentOnboardingLead, error)
	ConvertLead(ctx context.Context, actor Actor, id string, in LeadConvertInput) (*AgentOnboardingLead, error)

	ListPublishedTemplates(ctx context.Context, actor Actor, page Page) ([]OperatingTemplate, int64, error)
	ListAdminTemplates(ctx context.Context, actor Actor, status, scopeType string, page Page) ([]OperatingTemplate, int64, error)
	CreateTemplate(ctx context.Context, actor Actor, in TemplateInput) (*OperatingTemplate, error)
	PublishTemplate(ctx context.Context, actor Actor, id string) (*OperatingTemplate, error)
	ArchiveTemplate(ctx context.Context, actor Actor, id string) (*OperatingTemplate, error)

	ListTrainingTasks(ctx context.Context, actor Actor, status string, page Page) ([]TrainingTask, int64, error)
	CreateTrainingTask(ctx context.Context, actor Actor, in TrainingTaskInput) (*TrainingTask, error)
	PatchTrainingTask(ctx context.Context, actor Actor, id string, p TrainingTaskPatch) (*TrainingTask, error)

	ListInspections(ctx context.Context, actor Actor, page Page) ([]InspectionRecord, int64, error)
	CreateInspection(ctx context.Context, actor Actor, in InspectionInput) (*InspectionRecord, error)

	ListServiceTickets(ctx context.Context, actor Actor, status string, page Page) ([]ServiceTicket, int64, error)
	CreateServiceTicket(ctx context.Context, actor Actor, in ServiceTicketInput) (*ServiceTicket, error)
	PatchServiceTicket(ctx context.Context, actor Actor, id string, p ServiceTicketPatch) (*ServiceTicket, error)
}

type service struct {
	repo *Repo
	gdb  *gorm.DB
	clk  clock.Clock
}

// NewService 构造 ops 服务。clk 为空时使用系统时钟。
func NewService(repo *Repo, gdb *gorm.DB, clk clock.Clock) Service {
	if clk == nil {
		clk = clock.System{}
	}
	return &service{repo: repo, gdb: gdb, clk: clk}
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

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func trimStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

func blankToNil(p *string) *string { return trimStrPtr(p) }

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func strPtr(s string) *string { return &s }

func strPtrOrNil(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func copyAnyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ---- 访问上下文解析（隔离核心） ----

// ResolveAccess 基于 DB role_grant / agent / agent_city 解析当前用户可访问的运营范围。
func (s *service) ResolveAccess(ctx context.Context, userID string) (*Access, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, apperr.Unauthenticated("缺少认证令牌")
	}
	grants, err := s.repo.ListActiveGrantsByUser(ctx, userID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	var operatorCities, agentCities []string
	var operatorGrant, agentGrant, adminGrant bool
	for _, g := range grants {
		switch {
		case g.Role == RolePlatformAdmin && g.ScopeType == ScopePlatform && g.ScopeID == "":
			adminGrant = true
		case g.Role == RoleCityOperator && g.ScopeType == ScopeCity && g.ScopeID != "":
			operatorGrant = true
			operatorCities = appendUnique(operatorCities, g.ScopeID)
		case g.Role == RoleCityAgent && g.ScopeType == ScopeCity && g.ScopeID != "":
			agentGrant = true
			agentCities = appendUnique(agentCities, g.ScopeID)
		}
	}
	if adminGrant {
		cities, err := s.repo.ListAllCities(ctx)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		platformID, err := s.repo.FirstPlatformID(ctx)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if platformID == "" && len(cities) > 0 {
			platformID = cities[0].PlatformID
		}
		ac := newAccess(userID, RolePlatformAdmin, true, platformID, cities)
		if agent, err := s.repo.GetAgentByUserID(ctx, userID); err != nil {
			return nil, dberr.Map(err, "", "")
		} else if agent != nil {
			ac.Agent = agent
		}
		return ac, nil
	}
	now := s.now()
	if operatorGrant {
		cities, err := s.repo.ListCitiesByIDs(ctx, operatorCities)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if len(cities) == 0 {
			return nil, apperr.Forbidden("没有授权城市")
		}
		platformID := cities[0].PlatformID
		ac := newAccess(userID, RoleCityOperator, false, platformID, cities)
		if agent, err := s.repo.GetAgentByUserID(ctx, userID); err != nil {
			return nil, dberr.Map(err, "", "")
		} else if agent != nil {
			ac.Agent = agent
		}
		return ac, nil
	}
	if agentGrant {
		agent, err := s.repo.GetAgentByUserID(ctx, userID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if agent == nil {
			return nil, apperr.Forbidden("未关联有效代理主体")
		}
		activeAgentCities, err := s.repo.ListActiveAgentCityIDs(ctx, agent.ID, now)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		activeSet := map[string]struct{}{}
		for _, id := range activeAgentCities {
			activeSet[id] = struct{}{}
		}
		var allowed []string
		for _, c := range agentCities {
			if _, ok := activeSet[c]; ok {
				allowed = append(allowed, c)
			}
		}
		cities, err := s.repo.ListCitiesByIDs(ctx, allowed)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if len(cities) == 0 {
			return nil, apperr.Forbidden("代理城市授权已失效")
		}
		ac := newAccess(userID, RoleCityAgent, false, cities[0].PlatformID, cities)
		if ac.PlatformID == "" {
			ac.PlatformID = agent.PlatformID
		}
		ac.Agent = agent
		ac.AgentID = agent.ID
		return ac, nil
	}
	return nil, apperr.Forbidden("没有操作权限")
}

func newAccess(userID, role string, platformAdmin bool, platformID string, cities []CityRow) *Access {
	ac := &Access{
		UserID:        userID,
		Role:          role,
		PlatformAdmin: platformAdmin,
		PlatformID:    platformID,
		Cities:        cities,
		CitySet:       make(map[string]struct{}, len(cities)),
	}
	for _, c := range cities {
		ac.CityIDs = append(ac.CityIDs, c.ID)
		ac.CitySet[c.ID] = struct{}{}
	}
	if ac.CityIDs == nil {
		ac.CityIDs = []string{}
	}
	return ac
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func (s *service) requireAgentAccess(ctx context.Context, actor Actor) (*Access, error) {
	ac, err := s.ResolveAccess(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	if ac.Role != RolePlatformAdmin && ac.Role != RoleCityOperator && ac.Role != RoleCityAgent {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return ac, nil
}

func (s *service) requirePlatformAdminAccess(ctx context.Context, actor Actor) (*Access, error) {
	ac, err := s.ResolveAccess(ctx, actor.ID)
	if err != nil {
		return nil, err
	}
	if !ac.PlatformAdmin {
		return nil, apperr.Forbidden("没有操作权限")
	}
	return ac, nil
}

func actorWithRole(actor Actor, ac *Access) Actor {
	actor.Role = ac.Role
	return actor
}

// ---- 状态机（导出供单元测试） ----

// CanTransitionLeadStage 判断线索阶段迁移是否合法。
// 主链：lead→contacted→visited→onboarding→contract_signed→active；任一非终态可转入 lost。
func CanTransitionLeadStage(from, to string) bool {
	if from == to {
		return false
	}
	switch from {
	case LeadStageLead:
		return to == LeadStageContacted || to == LeadStageLost
	case LeadStageContacted:
		return to == LeadStageVisited || to == LeadStageLost
	case LeadStageVisited:
		return to == LeadStageOnboarding || to == LeadStageLost
	case LeadStageOnboarding:
		return to == LeadStageContractSigned || to == LeadStageLost
	case LeadStageContractSigned:
		return to == LeadStageActive || to == LeadStageLost
	default:
		return false
	}
}

// CanConvertLeadStage 判断线索允许转入商户转化的阶段。
func CanConvertLeadStage(stage string) bool {
	switch stage {
	case LeadStageOnboarding, LeadStageContractSigned, LeadStageActive:
		return true
	default:
		return false
	}
}

// CanPublishTemplate 判断模板是否可发布。
func CanPublishTemplate(status string) bool {
	return status == TemplateStatusDraft || status == TemplateStatusPendingReview
}

// CanArchiveTemplate 判断模板是否可归档。
func CanArchiveTemplate(status string) bool {
	return status == TemplateStatusDraft || status == TemplateStatusPendingReview || status == TemplateStatusPublished
}

// CanTransitionTrainingTask 判断培训任务状态迁移是否合法。
func CanTransitionTrainingTask(from, to string) bool {
	if from == to {
		return false
	}
	switch from {
	case TrainingStatusPending:
		return to == TrainingStatusInProgress || to == TrainingStatusCompleted || to == TrainingStatusCancelled
	case TrainingStatusInProgress, TrainingStatusOverdue:
		return to == TrainingStatusCompleted || to == TrainingStatusCancelled
	case TrainingStatusCompleted, TrainingStatusCancelled:
		return false
	default:
		return false
	}
}

// CanTransitionServiceTicket 判断服务工单状态迁移是否合法。
func CanTransitionServiceTicket(from, to string) bool {
	if from == to {
		return false
	}
	switch from {
	case TicketStatusOpen:
		return to == TicketStatusAssigned || to == TicketStatusInProgress || to == TicketStatusClosed
	case TicketStatusAssigned:
		return to == TicketStatusInProgress || to == TicketStatusClosed
	case TicketStatusInProgress:
		return to == TicketStatusResolved || to == TicketStatusClosed
	case TicketStatusResolved:
		return to == TicketStatusClosed
	default:
		return false
	}
}

func validLeadStage(s string) bool {
	switch s {
	case LeadStageLead, LeadStageContacted, LeadStageVisited, LeadStageOnboarding, LeadStageContractSigned, LeadStageActive, LeadStageLost:
		return true
	default:
		return false
	}
}

func validTemplateCategory(s string) bool {
	switch s {
	case TemplateCategoryMenuPublish, TemplateCategoryPrep, TemplateCategoryPricing, TemplateCategoryDeposit, TemplateCategoryCoCreation, TemplateCategoryRetention:
		return true
	default:
		return false
	}
}

func validTemplateScope(s string) bool {
	return s == ScopePlatform || s == ScopeCity || s == ScopeMerchant
}

func validTrainingStatus(s string) bool {
	switch s {
	case TrainingStatusPending, TrainingStatusInProgress, TrainingStatusCompleted, TrainingStatusOverdue, TrainingStatusCancelled:
		return true
	default:
		return false
	}
}

func validTicketStatus(s string) bool {
	switch s {
	case TicketStatusOpen, TicketStatusAssigned, TicketStatusInProgress, TicketStatusResolved, TicketStatusClosed:
		return true
	default:
		return false
	}
}

func validTicketPriority(s string) bool {
	switch s {
	case TicketPriorityLow, TicketPriorityNormal, TicketPriorityHigh, TicketPriorityUrgent:
		return true
	default:
		return false
	}
}

func validTicketType(s string) bool {
	switch s {
	case TicketTypeComplaint, TicketTypeSupport, TicketTypeExceptionOrder, TicketTypeInspectionFollowup:
		return true
	default:
		return false
	}
}

func validInspectionResult(s string) bool {
	switch s {
	case InspectionResultPass, InspectionResultRectify, InspectionResultFail:
		return true
	default:
		return false
	}
}

// ---- 可见性判定 ----

func (s *service) leadVisible(ac *Access, l *AgentOnboardingLead) bool {
	if ac == nil || l == nil {
		return false
	}
	if ac.PlatformAdmin {
		return true
	}
	if !ac.HasCity(l.CityID) {
		return false
	}
	if ac.IsCityAgent() {
		return l.AgentID != nil && *l.AgentID == ac.AgentID
	}
	return true
}

func (s *service) merchantVisible(ctx context.Context, ac *Access, m *MerchantRow) (bool, error) {
	if ac == nil || m == nil {
		return false, nil
	}
	if ac.PlatformAdmin {
		return true, nil
	}
	if !ac.HasCity(m.CityID) {
		return false, nil
	}
	if ac.IsCityAgent() {
		b, err := s.repo.GetActiveBindingByMerchant(ctx, m.ID)
		if err != nil {
			return false, err
		}
		if b != nil {
			return b.AgentID == ac.AgentID, nil
		}
		if m.AgentID != nil && strings.TrimSpace(*m.AgentID) != "" {
			return *m.AgentID == ac.AgentID, nil
		}
	}
	return true, nil
}

func (s *service) trainingVisible(ctx context.Context, ac *Access, t *TrainingTask) (bool, error) {
	if ac == nil || t == nil {
		return false, nil
	}
	if ac.PlatformAdmin {
		return true, nil
	}
	if t.CityID != nil && strings.TrimSpace(*t.CityID) != "" {
		if !ac.HasCity(*t.CityID) {
			return false, nil
		}
	} else if ac.IsCityAgent() {
		// 无城市归属的任务只有本人/本代理相关时可见
		if t.AssigneeUserID == nil || *t.AssigneeUserID != ac.UserID {
			if !(t.OwnerType == OwnerTypeAgent && t.OwnerID == ac.AgentID) {
				return false, nil
			}
		}
	}
	if ac.IsCityAgent() {
		if t.OwnerType == OwnerTypeAgent && t.OwnerID == ac.AgentID {
			return true, nil
		}
		if t.AssigneeUserID != nil && *t.AssigneeUserID == ac.UserID {
			return true, nil
		}
		if t.OwnerType == OwnerTypeMerchant {
			m, err := s.repo.GetMerchantByID(ctx, t.OwnerID)
			if err != nil {
				return false, err
			}
			if m == nil {
				return false, nil
			}
			return s.merchantVisible(ctx, ac, m)
		}
		return false, nil
	}
	return true, nil
}

func (s *service) inspectionVisible(ac *Access, rec *InspectionRecord) bool {
	if ac == nil || rec == nil {
		return false
	}
	if ac.PlatformAdmin {
		return true
	}
	if !ac.HasCity(rec.CityID) {
		return false
	}
	if ac.IsCityAgent() {
		if rec.AgentID != nil && *rec.AgentID == ac.AgentID {
			return true
		}
		if rec.InspectorUserID != nil && *rec.InspectorUserID == ac.UserID {
			return true
		}
		return false
	}
	return true
}

func (s *service) ticketVisible(ctx context.Context, ac *Access, t *ServiceTicket) (bool, error) {
	if ac == nil || t == nil {
		return false, nil
	}
	if ac.PlatformAdmin {
		return true, nil
	}
	if !ac.HasCity(t.CityID) {
		return false, nil
	}
	if ac.IsCityAgent() {
		if t.AgentID != nil && *t.AgentID == ac.AgentID {
			return true, nil
		}
		if t.CreatedBy != nil && *t.CreatedBy == ac.UserID {
			return true, nil
		}
		if t.AssigneeUserID != nil && *t.AssigneeUserID == ac.UserID {
			return true, nil
		}
		m, err := s.repo.GetMerchantByID(ctx, t.MerchantID)
		if err != nil {
			return false, err
		}
		if m == nil {
			return false, nil
		}
		return s.merchantVisible(ctx, ac, m)
	}
	return true, nil
}

// ---- 看板与城市/商户只读接口 ----

// GetAgentDashboard 返回当前代理/运营主体的看板聚合数据。
func (s *service) GetAgentDashboard(ctx context.Context, actor Actor) (*Dashboard, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	cityIDs := ac.scopeCityIDs()
	agentFilter := ""
	userFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
		userFilter = ac.UserID
	}
	merchantCount, err := s.repo.CountMerchants(ctx, cityIDs, agentFilter, "")
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	activeCount, err := s.repo.CountMerchants(ctx, cityIDs, agentFilter, "active")
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	pendingLeads, err := s.repo.CountPendingLeads(ctx, cityIDs, agentFilter)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	openTickets, err := s.repo.CountOpenTickets(ctx, cityIDs, agentFilter, userFilter)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	leadsByStage, err := s.repo.CountLeadsByStage(ctx, cityIDs, agentFilter)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	trainingByStatus, err := s.repo.CountTrainingByStatus(ctx, cityIDs, agentFilter, userFilter)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	return &Dashboard{
		Access:              ac,
		MerchantCount:       merchantCount,
		ActiveMerchantCount: activeCount,
		PendingLeads:        pendingLeads,
		OpenTickets:         openTickets,
		LeadsByStage:        leadsByStage,
		TrainingByStatus:    trainingByStatus,
	}, nil
}

// ListAgentCities 返回当前主体授权城市列表。
func (s *service) ListAgentCities(ctx context.Context, actor Actor) ([]CityRow, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	return ac.Cities, nil
}

// ListAgentMerchants 返回授权范围内商户分页列表。
func (s *service) ListAgentMerchants(ctx context.Context, actor Actor, status string, page Page) ([]MerchantRow, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListMerchants(ctx, ac.scopeCityIDs(), agentFilter, status, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// GetAgentMerchant 返回授权范围内商户基本信息；越权/不存在统一 404。
func (s *service) GetAgentMerchant(ctx context.Context, actor Actor, id string) (*MerchantRow, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	m, err := s.repo.GetMerchantByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	ok, err := s.merchantVisible(ctx, ac, m)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if !ok {
		return nil, apperr.NotFound("商户不存在")
	}
	return m, nil
}

// ---- 招募线索 ----

// ListLeads 分页查询线索（城市代理仅本人线索）。
func (s *service) ListLeads(ctx context.Context, actor Actor, f LeadListFilter, page Page) ([]AgentOnboardingLead, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	if st := strings.TrimSpace(f.Stage); st != "" && !validLeadStage(st) {
		return nil, 0, validationErr("线索阶段非法", map[string]string{"stage": "仅支持 lead / contacted / visited / onboarding / contract_signed / active / lost"})
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListLeads(ctx, LeadFilter{
		CityIDs: ac.scopeCityIDs(),
		AgentID: agentFilter,
		Stage:   strings.TrimSpace(f.Stage),
		Offset:  page.Offset(),
		Limit:   page.Limit(),
	})
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// GetLead 查询线索详情（越权不可见 → 404）。
func (s *service) GetLead(ctx context.Context, actor Actor, id string) (*AgentOnboardingLead, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	l, err := s.repo.GetLeadByID(ctx, id)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if l == nil || !s.leadVisible(ac, l) {
		return nil, apperr.NotFound("线索不存在")
	}
	return l, nil
}

func normalizeLeadFields(in LeadInput) (LeadInput, *apperr.E) {
	fields := map[string]string{}
	in.MerchantName = strings.TrimSpace(in.MerchantName)
	if in.MerchantName == "" {
		fields["merchant_name"] = "必填"
	} else if runeLen(in.MerchantName) > 128 {
		fields["merchant_name"] = "长度不能超过 128 个字符"
	}
	in.ContactName = trimStrPtr(in.ContactName)
	in.ContactPhone = trimStrPtr(in.ContactPhone)
	in.Address = trimStrPtr(in.Address)
	in.Source = trimStrPtr(in.Source)
	in.Notes = trimStrPtr(in.Notes)
	in.CityID = strings.TrimSpace(in.CityID)
	if in.ContactName != nil && runeLen(*in.ContactName) > 64 {
		fields["contact_name"] = "长度不能超过 64 个字符"
	}
	if in.ContactPhone != nil && runeLen(*in.ContactPhone) > 32 {
		fields["contact_phone"] = "长度不能超过 32 个字符"
	}
	if in.Address != nil && runeLen(*in.Address) > 255 {
		fields["address"] = "长度不能超过 255 个字符"
	}
	if in.Source != nil && runeLen(*in.Source) > 64 {
		fields["source"] = "长度不能超过 64 个字符"
	}
	if in.Notes != nil && runeLen(*in.Notes) > 1024 {
		fields["notes"] = "长度不能超过 1024 个字符"
	}
	if in.Stage != nil {
		st := strings.TrimSpace(*in.Stage)
		if !validLeadStage(st) {
			fields["stage"] = "仅支持 lead / contacted / visited / onboarding / contract_signed / active / lost"
		} else {
			in.Stage = &st
		}
	}
	if len(fields) > 0 {
		return in, validationErr("线索参数校验失败", fields)
	}
	return in, nil
}

// CreateLead 创建招募线索（默认阶段 lead）。
func (s *service) CreateLead(ctx context.Context, actor Actor, in LeadInput) (*AgentOnboardingLead, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var appErr *apperr.E
	in, appErr = normalizeLeadFields(in)
	if appErr != nil {
		return nil, appErr
	}
	if in.CityID == "" {
		if len(ac.CityIDs) == 1 {
			in.CityID = ac.CityIDs[0]
		} else {
			return nil, validationErr("线索参数校验失败", map[string]string{"city_id": "必填"})
		}
	}
	if !ac.HasCity(in.CityID) {
		return nil, apperr.Forbidden("无权访问该城市")
	}
	city, err := s.repo.GetCityByID(ctx, in.CityID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if city == nil {
		return nil, validationErr("线索参数校验失败", map[string]string{"city_id": "城市不存在"})
	}
	now := s.now()
	var agentID *string
	if ac.IsCityAgent() {
		if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" && strings.TrimSpace(*in.AgentID) != ac.AgentID {
			return nil, apperr.Forbidden("无权操作其他代理线索")
		}
		agentID = strPtr(ac.AgentID)
	} else if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" {
		aid := strings.TrimSpace(*in.AgentID)
		agent, err := s.repo.GetAgentByID(ctx, aid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if agent == nil {
			return nil, validationErr("线索参数校验失败", map[string]string{"agent_id": "代理不存在"})
		}
		if agent.Status != "active" {
			return nil, apperr.InvalidStateTransition(agent.Status, "", "代理当前状态不可分配线索")
		}
		ok, err := s.repo.HasActiveAgentCity(ctx, agent.ID, city.ID, now)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if !ok {
			return nil, apperr.RuleViolation("代理未获得线索所在城市的有效授权")
		}
	}
	var ownerUserID *string
	if in.OwnerUserID != nil && strings.TrimSpace(*in.OwnerUserID) != "" {
		uid := strings.TrimSpace(*in.OwnerUserID)
		u, err := s.repo.GetUserByID(ctx, uid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if u == nil {
			return nil, validationErr("线索参数校验失败", map[string]string{"owner_user_id": "用户不存在"})
		}
		ownerUserID = strPtr(uid)
	} else if strings.TrimSpace(actor.ID) != "" {
		ownerUserID = strPtr(actor.ID)
	}
	stage := LeadStageLead
	if in.Stage != nil {
		stage = *in.Stage
	}
	l := &AgentOnboardingLead{
		ID:           idgen.NewAt(now, nil),
		CityID:       city.ID,
		PlatformID:   city.PlatformID,
		AgentID:      agentID,
		MerchantName: in.MerchantName,
		ContactName:  in.ContactName,
		ContactPhone: in.ContactPhone,
		Address:      in.Address,
		Source:       in.Source,
		Stage:        stage,
		NextActionAt: in.NextActionAt,
		OwnerUserID:  ownerUserID,
		Notes:        in.Notes,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	actor = actorWithRole(actor, ac)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateLead(ctx, l); err != nil {
			return dberr.Map(err, "", "")
		}
		return audit.Record(ctx, tx, actor.event(ScopeCity, l.CityID, "lead.create", EntityLead, l.ID, nil, leadSnapshot(l)))
	})
	if err != nil {
		return nil, err
	}
	return l, nil
}

// UpdateLead 更新线索（支持字段更新与阶段流转）。
func (s *service) UpdateLead(ctx context.Context, actor Actor, id string, p LeadPatch) (*AgentOnboardingLead, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *AgentOnboardingLead
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockLeadByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil || !s.leadVisible(ac, cur) {
			return apperr.NotFound("线索不存在")
		}
		before := leadSnapshot(cur)
		next := *cur
		fields := map[string]string{}
		if p.SetMerchantName {
			name := strings.TrimSpace(p.MerchantName)
			if name == "" {
				fields["merchant_name"] = "必填"
			} else if runeLen(name) > 128 {
				fields["merchant_name"] = "长度不能超过 128 个字符"
			}
			next.MerchantName = name
		}
		if p.SetContactName {
			next.ContactName = trimStrPtr(p.ContactName)
			if next.ContactName != nil && runeLen(*next.ContactName) > 64 {
				fields["contact_name"] = "长度不能超过 64 个字符"
			}
		}
		if p.SetContactPhone {
			next.ContactPhone = trimStrPtr(p.ContactPhone)
			if next.ContactPhone != nil && runeLen(*next.ContactPhone) > 32 {
				fields["contact_phone"] = "长度不能超过 32 个字符"
			}
		}
		if p.SetAddress {
			next.Address = trimStrPtr(p.Address)
			if next.Address != nil && runeLen(*next.Address) > 255 {
				fields["address"] = "长度不能超过 255 个字符"
			}
		}
		if p.SetSource {
			next.Source = trimStrPtr(p.Source)
			if next.Source != nil && runeLen(*next.Source) > 64 {
				fields["source"] = "长度不能超过 64 个字符"
			}
		}
		if p.SetNotes {
			next.Notes = trimStrPtr(p.Notes)
			if next.Notes != nil && runeLen(*next.Notes) > 1024 {
				fields["notes"] = "长度不能超过 1024 个字符"
			}
		}
		if p.SetNextActionAt {
			next.NextActionAt = p.NextActionAt
		}
		if p.SetOwnerUserID {
			uid := trimStrPtr(p.OwnerUserID)
			if uid != nil {
				u, err := s.repo.GetUserByID(ctx, *uid)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if u == nil {
					fields["owner_user_id"] = "用户不存在"
				}
			}
			next.OwnerUserID = uid
		}
		if p.SetCityID {
			cid := strings.TrimSpace(p.CityID)
			if cid == "" {
				fields["city_id"] = "必填"
			} else if !ac.HasCity(cid) {
				return apperr.Forbidden("无权访问该城市")
			} else {
				city, err := s.repo.GetCityByID(ctx, cid)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if city == nil {
					fields["city_id"] = "城市不存在"
				} else if city.PlatformID != cur.PlatformID {
					fields["city_id"] = "平台不一致"
				} else {
					next.CityID = cid
				}
			}
		}
		if len(fields) > 0 {
			return validationErr("线索参数校验失败", fields)
		}
		if p.SetStage {
			target := strings.TrimSpace(p.Stage)
			if !validLeadStage(target) {
				return validationErr("线索参数校验失败", map[string]string{"stage": "仅支持 lead / contacted / visited / onboarding / contract_signed / active / lost"})
			}
			if cur.ConvertedMerchantID != nil && *cur.ConvertedMerchantID != "" {
				return apperr.InvalidStateTransition(cur.Stage, target, "线索已转化，不可变更阶段")
			}
			if target != cur.Stage {
				if !CanTransitionLeadStage(cur.Stage, target) {
					return apperr.InvalidStateTransition(cur.Stage, target, "线索阶段迁移不合法")
				}
				next.Stage = target
			}
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateLead(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		actor = actorWithRole(actor, ac)
		if err := audit.Record(ctx, tx, actor.event(ScopeCity, next.CityID, "lead.update", EntityLead, next.ID, before, leadSnapshot(&next))); err != nil {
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

// AdvanceLeadStage 推进线索阶段（严格按状态机迁移）。
func (s *service) AdvanceLeadStage(ctx context.Context, actor Actor, id, stage, note string) (*AgentOnboardingLead, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	target := strings.TrimSpace(stage)
	if !validLeadStage(target) {
		return nil, validationErr("线索阶段非法", map[string]string{"stage": "仅支持 lead / contacted / visited / onboarding / contract_signed / active / lost"})
	}
	note = strings.TrimSpace(note)
	if runeLen(note) > 512 {
		return nil, validationErr("备注长度不能超过 512 个字符", map[string]string{"note": "长度超出限制"})
	}
	var out *AgentOnboardingLead
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockLeadByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil || !s.leadVisible(ac, cur) {
			return apperr.NotFound("线索不存在")
		}
		if cur.ConvertedMerchantID != nil && *cur.ConvertedMerchantID != "" {
			return apperr.InvalidStateTransition(cur.Stage, target, "线索已转化，不可变更阶段")
		}
		if !CanTransitionLeadStage(cur.Stage, target) {
			return apperr.InvalidStateTransition(cur.Stage, target, "线索阶段迁移不合法")
		}
		before := leadSnapshot(cur)
		next := *cur
		next.Stage = target
		if note != "" {
			if next.Notes != nil && strings.TrimSpace(*next.Notes) != "" {
				merged := strings.TrimSpace(*next.Notes) + "\n" + note
				next.Notes = &merged
			} else {
				next.Notes = &note
			}
		}
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateLead(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		actor = actorWithRole(actor, ac)
		after := leadSnapshot(&next)
		if note != "" {
			after["stage_note"] = note
		}
		if err := audit.Record(ctx, tx, actor.event(ScopeCity, next.CityID, "lead.stage", EntityLead, next.ID, before, after)); err != nil {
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

// ConvertLead 线索转入驻：同事务创建商户、可选开通商户管理员账号（user + phone identity + merchant_owner role_grant）、
// 写入代理绑定，并将线索置为 active 记录 converted_merchant_id。
func (s *service) ConvertLead(ctx context.Context, actor Actor, id string, in LeadConvertInput) (*AgentOnboardingLead, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *AgentOnboardingLead
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockLeadByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil || !s.leadVisible(ac, cur) {
			return apperr.NotFound("线索不存在")
		}
		if cur.ConvertedMerchantID != nil && *cur.ConvertedMerchantID != "" {
			return apperr.Conflict("线索已转化")
		}
		if !CanConvertLeadStage(cur.Stage) {
			return apperr.InvalidStateTransition(cur.Stage, LeadStageActive, "当前线索阶段不可转化")
		}
		now := s.now()
		before := leadSnapshot(cur)
		merchantName := strings.TrimSpace(cur.MerchantName)
		if in.MerchantName != nil && strings.TrimSpace(*in.MerchantName) != "" {
			merchantName = strings.TrimSpace(*in.MerchantName)
		}
		if runeLen(merchantName) > 128 {
			return validationErr("商户名称长度不能超过 128 个字符", map[string]string{"merchant_name": "长度超出限制"})
		}
		category := trimStrPtr(in.Category)
		description := trimStrPtr(in.Description)
		address := trimStrPtr(in.Address)
		if address == nil {
			address = cur.Address
		}
		phone := trimStrPtr(in.Phone)
		if phone == nil {
			phone = cur.ContactPhone
		}
		if in.OwnerPhone != nil && strings.TrimSpace(*in.OwnerPhone) != "" {
			phone = trimStrPtr(in.OwnerPhone)
		}
		// 解析/开通商户管理员账号。
		var ownerUserID *string
		createdUser := false
		if in.OwnerUserID != nil && strings.TrimSpace(*in.OwnerUserID) != "" {
			uid := strings.TrimSpace(*in.OwnerUserID)
			u, err := s.repo.GetUserByID(ctx, uid)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if u == nil {
				return validationErr("商户管理员用户不存在", map[string]string{"owner_user_id": "用户不存在"})
			}
			if u.Status != "active" {
				return apperr.Conflict("商户管理员用户已被冻结")
			}
			ownerUserID = strPtr(uid)
		} else if phone != nil && *phone != "" {
			uid, err := s.repo.FindUserIDByIdentity(ctx, "phone", "", *phone)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if uid == "" {
				display := merchantName
				if cur.ContactName != nil && strings.TrimSpace(*cur.ContactName) != "" {
					display = strings.TrimSpace(*cur.ContactName)
				}
				uid = idgen.NewAt(now, nil)
				if err := s.repo.CreateUser(ctx, uid, display, *phone, now); err != nil {
					return dberr.Map(err, "", "")
				}
				if err := s.repo.CreatePhoneIdentity(ctx, idgen.NewAt(now, nil), uid, *phone, now); err != nil {
					return dberr.Map(err, "", "")
				}
				createdUser = true
				if err := audit.Record(ctx, tx, actor.event(ScopeCity, cur.CityID, "user.create", EntityUser, uid, nil, map[string]any{
					"id": uid, "display_name": display, "status": "active", "source": "lead.convert",
				})); err != nil {
					return err
				}
			}
			u, err := s.repo.GetUserByID(ctx, uid)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if u == nil || u.Status != "active" {
				return apperr.Conflict("商户管理员用户已被冻结")
			}
			ownerUserID = strPtr(uid)
		}
		merchant := &MerchantRow{
			ID:          idgen.NewAt(now, nil),
			PlatformID:  cur.PlatformID,
			CityID:      cur.CityID,
			OwnerUserID: ownerUserID,
			Name:        merchantName,
			Category:    category,
			Description: description,
			Address:     address,
			Phone:       phone,
			OnboardedAt: &now,
			Status:      "active",
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		var agentID *string
		if cur.AgentID != nil && strings.TrimSpace(*cur.AgentID) != "" {
			agent, err := s.repo.GetAgentByID(ctx, *cur.AgentID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if agent == nil || agent.Status != "active" {
				return apperr.RuleViolation("线索关联代理不可用，无法完成入驻绑定")
			}
			ok, err := s.repo.HasActiveAgentCity(ctx, agent.ID, cur.CityID, now)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !ok {
				return apperr.RuleViolation("代理未获得线索所在城市的有效授权")
			}
			agentID = strPtr(agent.ID)
			merchant.AgentID = agentID
		}
		if err := s.repo.CreateMerchant(ctx, merchant); err != nil {
			return dberr.Map(err, "", "关联资源不存在或归属不一致")
		}
		if err := audit.Record(ctx, tx, actor.event(ScopeMerchant, merchant.ID, "merchant.create", EntityMerchant, merchant.ID, nil, merchantSnapshot(merchant))); err != nil {
			return err
		}
		var bindingID string
		if agentID != nil {
			bindingID = idgen.NewAt(now, nil)
			if err := s.repo.CreateBinding(ctx, bindingID, merchant.ID, *agentID, merchant.CityID, "lead.convert", now); err != nil {
				return dberr.Map(err, "商户已存在有效代理绑定", "关联资源不存在或归属不一致")
			}
			if err := audit.Record(ctx, tx, actor.event(ScopeMerchant, merchant.ID, "merchant.bind_agent", EntityMerchant, merchant.ID, nil, map[string]any{
				"merchant_id": merchant.ID,
				"agent_id":    *agentID,
				"city_id":     merchant.CityID,
				"binding_id":  bindingID,
				"reason":      "lead.convert",
			})); err != nil {
				return err
			}
		}
		if ownerUserID != nil {
			has, err := s.repo.HasActiveRoleGrant(ctx, *ownerUserID, "merchant_owner", ScopeMerchant, merchant.ID)
			if err != nil {
				return dberr.Map(err, "", "")
			}
			if !has {
				grant := &RoleGrantRow{
					ID:        idgen.NewAt(now, nil),
					UserID:    *ownerUserID,
					Role:      "merchant_owner",
					ScopeType: ScopeMerchant,
					ScopeID:   merchant.ID,
					Status:    "active",
				}
				if err := s.repo.CreateRoleGrant(ctx, grant, `["session.edit","trade.redeem","content.publish"]`, strPtr(actor.ID), now); err != nil {
					return dberr.Map(err, "该用户已有生效的商户授权", "")
				}
				if err := audit.Record(ctx, tx, actor.event(ScopeMerchant, merchant.ID, "role_grant.grant", EntityRoleGrant, grant.ID, nil, map[string]any{
					"id": grant.ID, "user_id": grant.UserID, "role": grant.Role, "scope_type": grant.ScopeType, "scope_id": grant.ScopeID,
				})); err != nil {
					return err
				}
			}
		}
		next := *cur
		next.Stage = LeadStageActive
		next.ConvertedMerchantID = strPtr(merchant.ID)
		next.UpdatedAt = now
		if err := s.repo.UpdateLead(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		after := leadSnapshot(&next)
		after["merchant"] = merchantSnapshot(merchant)
		after["binding_id"] = bindingID
		after["owner_user_id"] = ownerUserID
		after["owner_user_created"] = createdUser
		actor = actorWithRole(actor, ac)
		if err := audit.Record(ctx, tx, actor.event(ScopeCity, next.CityID, "lead.convert", EntityLead, next.ID, before, after)); err != nil {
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

// ---- 运营模板 ----

// ListPublishedTemplates 返回当前主体可用的已发布运营模板。
func (s *service) ListPublishedTemplates(ctx context.Context, actor Actor, page Page) ([]OperatingTemplate, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListPublishedTemplates(ctx, ac.PlatformID, ac.CityIDs, agentFilter, ac.PlatformAdmin, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// ListAdminTemplates 平台管理员查询运营模板列表。
func (s *service) ListAdminTemplates(ctx context.Context, actor Actor, status, scopeType string, page Page) ([]OperatingTemplate, int64, error) {
	if _, err := s.requirePlatformAdminAccess(ctx, actor); err != nil {
		return nil, 0, err
	}
	if st := strings.TrimSpace(status); st != "" {
		switch st {
		case TemplateStatusDraft, TemplateStatusPendingReview, TemplateStatusPublished, TemplateStatusArchived:
		default:
			return nil, 0, validationErr("模板状态非法", map[string]string{"status": "仅支持 draft / pending_review / published / archived"})
		}
	}
	if sc := strings.TrimSpace(scopeType); sc != "" && !validTemplateScope(sc) {
		return nil, 0, validationErr("模板作用域非法", map[string]string{"scope_type": "仅支持 platform / city / merchant"})
	}
	rows, total, err := s.repo.ListTemplates(ctx, strings.TrimSpace(status), strings.TrimSpace(scopeType), page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// CreateTemplate 创建运营模板（默认 draft；可指定 pending_review 等待发布审核）。
func (s *service) CreateTemplate(ctx context.Context, actor Actor, in TemplateInput) (*OperatingTemplate, error) {
	ac, err := s.requirePlatformAdminAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Category = strings.TrimSpace(in.Category)
	in.ScopeType = strings.TrimSpace(in.ScopeType)
	in.Content = strings.TrimSpace(in.Content)
	fields := map[string]string{}
	if in.Title == "" {
		fields["title"] = "必填"
	} else if runeLen(in.Title) > 128 {
		fields["title"] = "长度不能超过 128 个字符"
	}
	if !validTemplateCategory(in.Category) {
		fields["category"] = "仅支持 menu_publish / prep / pricing / deposit / co_creation / retention"
	}
	if in.Content == "" {
		fields["content"] = "必填"
	}
	if len(fields) > 0 {
		return nil, validationErr("运营模板参数校验失败", fields)
	}
	status := TemplateStatusDraft
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		st := strings.TrimSpace(*in.Status)
		if st != TemplateStatusDraft && st != TemplateStatusPendingReview {
			return nil, validationErr("运营模板参数校验失败", map[string]string{"status": "创建时仅支持 draft / pending_review"})
		}
		status = st
	}
	scopeType := in.ScopeType
	if scopeType == "" {
		switch {
		case in.MerchantID != nil && strings.TrimSpace(*in.MerchantID) != "":
			scopeType = ScopeMerchant
		case in.CityID != nil && strings.TrimSpace(*in.CityID) != "":
			scopeType = ScopeCity
		default:
			scopeType = ScopePlatform
		}
	}
	if !validTemplateScope(scopeType) {
		return nil, validationErr("运营模板参数校验失败", map[string]string{"scope_type": "仅支持 platform / city / merchant"})
	}
	var cityID, merchantID, scopeID *string
	switch scopeType {
	case ScopeCity:
		cid := ""
		if in.CityID != nil {
			cid = strings.TrimSpace(*in.CityID)
		}
		if cid == "" && in.ScopeID != nil {
			cid = strings.TrimSpace(*in.ScopeID)
		}
		if cid == "" {
			return nil, validationErr("运营模板参数校验失败", map[string]string{"scope_id": "city 作用域必填"})
		}
		city, err := s.repo.GetCityByID(ctx, cid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if city == nil {
			return nil, validationErr("运营模板参数校验失败", map[string]string{"scope_id": "城市不存在"})
		}
		cityID = strPtr(city.ID)
		scopeID = strPtr(city.ID)
	case ScopeMerchant:
		mid := ""
		if in.MerchantID != nil {
			mid = strings.TrimSpace(*in.MerchantID)
		}
		if mid == "" && in.ScopeID != nil {
			mid = strings.TrimSpace(*in.ScopeID)
		}
		if mid == "" {
			return nil, validationErr("运营模板参数校验失败", map[string]string{"scope_id": "merchant 作用域必填"})
		}
		merchant, err := s.repo.GetMerchantByID(ctx, mid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if merchant == nil {
			return nil, validationErr("运营模板参数校验失败", map[string]string{"scope_id": "商户不存在"})
		}
		merchantID = strPtr(merchant.ID)
		cityID = strPtr(merchant.CityID)
		scopeID = strPtr(merchant.ID)
	}
	platformID := ac.PlatformID
	if platformID == "" {
		pid, err := s.repo.FirstPlatformID(ctx)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		platformID = pid
	}
	now := s.now()
	t := &OperatingTemplate{
		ID:         idgen.NewAt(now, nil),
		PlatformID: platformID,
		CityID:     cityID,
		MerchantID: merchantID,
		ScopeType:  scopeType,
		ScopeID:    scopeID,
		Title:      in.Title,
		Category:   in.Category,
		BodyMD:     in.Content,
		Status:     status,
		Version:    1,
		CreatedBy:  strPtrOrNil(actor.ID),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	actor = actorWithRole(actor, ac)
	scopeTypeAudit, scopeIDAudit := templateAuditScope(t)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateTemplate(ctx, t); err != nil {
			return dberr.Map(err, "", "作用域关联的城市/商户不存在")
		}
		return audit.Record(ctx, tx, actor.event(scopeTypeAudit, scopeIDAudit, "operating_template.create", EntityTemplate, t.ID, nil, templateSnapshot(t)))
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// PublishTemplate 发布运营模板（draft/pending_review → published，需平台审核）。
func (s *service) PublishTemplate(ctx context.Context, actor Actor, id string) (*OperatingTemplate, error) {
	ac, err := s.requirePlatformAdminAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *OperatingTemplate
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockTemplateByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("运营模板不存在")
		}
		if !CanPublishTemplate(cur.Status) {
			return apperr.InvalidStateTransition(cur.Status, TemplateStatusPublished, "当前模板状态不可发布")
		}
		before := templateSnapshot(cur)
		now := s.now()
		next := *cur
		next.Status = TemplateStatusPublished
		next.ReviewedBy = strPtrOrNil(actor.ID)
		next.ReviewedAt = &now
		next.PublishedAt = &now
		next.UpdatedAt = now
		if err := s.repo.UpdateTemplate(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		actor = actorWithRole(actor, ac)
		scopeTypeAudit, scopeIDAudit := templateAuditScope(&next)
		if err := audit.Record(ctx, tx, actor.event(scopeTypeAudit, scopeIDAudit, "operating_template.publish", EntityTemplate, next.ID, before, templateSnapshot(&next))); err != nil {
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

// ArchiveTemplate 归档运营模板（draft/pending_review/published → archived）。
func (s *service) ArchiveTemplate(ctx context.Context, actor Actor, id string) (*OperatingTemplate, error) {
	ac, err := s.requirePlatformAdminAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *OperatingTemplate
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockTemplateByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("运营模板不存在")
		}
		if !CanArchiveTemplate(cur.Status) {
			return apperr.InvalidStateTransition(cur.Status, TemplateStatusArchived, "当前模板状态不可归档")
		}
		before := templateSnapshot(cur)
		next := *cur
		next.Status = TemplateStatusArchived
		next.UpdatedAt = s.now()
		if err := s.repo.UpdateTemplate(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		actor = actorWithRole(actor, ac)
		scopeTypeAudit, scopeIDAudit := templateAuditScope(&next)
		if err := audit.Record(ctx, tx, actor.event(scopeTypeAudit, scopeIDAudit, "operating_template.archive", EntityTemplate, next.ID, before, templateSnapshot(&next))); err != nil {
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

func templateAuditScope(t *OperatingTemplate) (string, string) {
	switch t.ScopeType {
	case ScopeCity:
		return ScopeCity, derefStr(t.ScopeID)
	case ScopeMerchant:
		return ScopeMerchant, derefStr(t.ScopeID)
	default:
		return ScopePlatform, ""
	}
}

// ---- 培训任务 ----

// ListTrainingTasks 分页查询培训任务。
func (s *service) ListTrainingTasks(ctx context.Context, actor Actor, status string, page Page) ([]TrainingTask, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	st := strings.TrimSpace(status)
	if st != "" && !validTrainingStatus(st) {
		return nil, 0, validationErr("培训任务状态非法", map[string]string{"status": "仅支持 pending / in_progress / completed / overdue / cancelled"})
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListTrainingTasks(ctx, TrainingFilter{
		CityIDs: ac.scopeCityIDs(),
		AgentID: agentFilter,
		UserID:  ac.UserID,
		Status:  st,
		Offset:  page.Offset(),
		Limit:   page.Limit(),
	})
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// CreateTrainingTask 创建并分配培训任务。
func (s *service) CreateTrainingTask(ctx context.Context, actor Actor, in TrainingTaskInput) (*TrainingTask, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		fields["title"] = "必填"
	} else if runeLen(title) > 128 {
		fields["title"] = "长度不能超过 128 个字符"
	}
	desc := trimStrPtr(in.Description)
	if desc != nil && runeLen(*desc) > 1024 {
		fields["description"] = "长度不能超过 1024 个字符"
	}
	ownerType := strings.ToLower(strings.TrimSpace(in.OwnerType))
	ownerID := strings.TrimSpace(in.OwnerID)
	if ownerType == "" {
		switch {
		case in.MerchantID != nil && strings.TrimSpace(*in.MerchantID) != "":
			ownerType = OwnerTypeMerchant
			ownerID = strings.TrimSpace(*in.MerchantID)
		case in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "":
			ownerType = OwnerTypeAgent
			ownerID = strings.TrimSpace(*in.AgentID)
		case ac.IsCityAgent():
			ownerType = OwnerTypeAgent
			ownerID = ac.AgentID
		}
	}
	if ownerType != OwnerTypeAgent && ownerType != OwnerTypeMerchant {
		fields["owner_type"] = "仅支持 agent / merchant"
	}
	if ownerID == "" {
		fields["owner_id"] = "必填"
	}
	if len(fields) > 0 {
		return nil, validationErr("培训任务参数校验失败", fields)
	}
	now := s.now()
	var cityID, merchantID *string
	platformID := ac.PlatformID
	switch ownerType {
	case OwnerTypeMerchant:
		m, err := s.repo.GetMerchantByID(ctx, ownerID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if m == nil {
			return nil, apperr.NotFound("商户不存在")
		}
		ok, err := s.merchantVisible(ctx, ac, m)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if !ok {
			return nil, apperr.NotFound("商户不存在")
		}
		merchantID = strPtr(m.ID)
		cityID = strPtr(m.CityID)
		platformID = m.PlatformID
		if in.CityID != nil && strings.TrimSpace(*in.CityID) != "" && strings.TrimSpace(*in.CityID) != m.CityID {
			return nil, validationErr("培训任务参数校验失败", map[string]string{"city_id": "与商户所属城市不一致"})
		}
	case OwnerTypeAgent:
		if ac.IsCityAgent() && ownerID != ac.AgentID {
			return nil, apperr.Forbidden("无权向其他代理分配培训任务")
		}
		agent, err := s.repo.GetAgentByID(ctx, ownerID)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if agent == nil {
			return nil, apperr.NotFound("代理不存在")
		}
		if agent.PlatformID != "" {
			platformID = agent.PlatformID
		}
		if in.CityID != nil && strings.TrimSpace(*in.CityID) != "" {
			cid := strings.TrimSpace(*in.CityID)
			if !ac.HasCity(cid) {
				return nil, apperr.Forbidden("无权访问该城市")
			}
			cityID = strPtr(cid)
		} else if ac.IsCityAgent() {
			if len(ac.CityIDs) == 1 {
				cityID = strPtr(ac.CityIDs[0])
			} else {
				return nil, validationErr("培训任务参数校验失败", map[string]string{"city_id": "代理授权多个城市时必填"})
			}
		} else {
			// 未显式指定城市时，按代理当前生效且操作者有权访问的城市推导；唯一时落库，
			// 多城市存在歧义则要求调用方显式传入 city_id。
			activeCities, err := s.repo.ListActiveAgentCityIDs(ctx, agent.ID, now)
			if err != nil {
				return nil, dberr.Map(err, "", "")
			}
			var candidates []string
			for _, cid := range activeCities {
				if ac.HasCity(cid) {
					candidates = append(candidates, cid)
				}
			}
			if len(candidates) == 1 {
				cityID = strPtr(candidates[0])
			} else {
				return nil, validationErr("培训任务参数校验失败", map[string]string{"city_id": "请指定任务所属城市"})
			}
		}
	}
	if in.MerchantID != nil && strings.TrimSpace(*in.MerchantID) != "" {
		mid := strings.TrimSpace(*in.MerchantID)
		if ownerType == OwnerTypeMerchant && mid != ownerID {
			return nil, validationErr("培训任务参数校验失败", map[string]string{"merchant_id": "与任务归属商户不一致"})
		}
		m, err := s.repo.GetMerchantByID(ctx, mid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if m == nil {
			return nil, apperr.NotFound("商户不存在")
		}
		if ok, err := s.merchantVisible(ctx, ac, m); err != nil {
			return nil, dberr.Map(err, "", "")
		} else if !ok {
			return nil, apperr.NotFound("商户不存在")
		}
		merchantID = strPtr(m.ID)
		if cityID == nil {
			cityID = strPtr(m.CityID)
		}
	}
	if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" && ownerType == OwnerTypeAgent {
		if strings.TrimSpace(*in.AgentID) != ownerID {
			return nil, validationErr("培训任务参数校验失败", map[string]string{"agent_id": "与任务归属代理不一致"})
		}
	}
	var templateID *string
	if in.TemplateID != nil && strings.TrimSpace(*in.TemplateID) != "" {
		tid := strings.TrimSpace(*in.TemplateID)
		tpl, err := s.repo.GetTemplateByID(ctx, tid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if tpl == nil {
			return nil, validationErr("培训任务参数校验失败", map[string]string{"template_id": "运营模板不存在"})
		}
		templateID = strPtr(tpl.ID)
	}
	var assignee *string
	if in.AssigneeUserID != nil && strings.TrimSpace(*in.AssigneeUserID) != "" {
		uid := strings.TrimSpace(*in.AssigneeUserID)
		u, err := s.repo.GetUserByID(ctx, uid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if u == nil {
			return nil, validationErr("培训任务参数校验失败", map[string]string{"assignee_user_id": "用户不存在"})
		}
		if u.Status != "active" {
			return nil, apperr.Conflict("执行人用户已被冻结")
		}
		assignee = strPtr(uid)
	}
	if platformID == "" {
		pid, err := s.repo.FirstPlatformID(ctx)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		platformID = pid
	}
	task := &TrainingTask{
		ID:             idgen.NewAt(now, nil),
		PlatformID:     platformID,
		CityID:         cityID,
		MerchantID:     merchantID,
		OwnerType:      ownerType,
		OwnerID:        ownerID,
		TemplateID:     templateID,
		Title:          title,
		Description:    desc,
		AssigneeUserID: assignee,
		DueAt:          in.DueAt,
		Status:         TrainingStatusPending,
		CreatedBy:      strPtrOrNil(actor.ID),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	actor = actorWithRole(actor, ac)
	scopeType, scopeID := cityAuditScope(cityID)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateTrainingTask(ctx, task); err != nil {
			return dberr.Map(err, "", "关联的城市/商户/代理不存在")
		}
		return audit.Record(ctx, tx, actor.event(scopeType, scopeID, "training_task.create", EntityTraining, task.ID, nil, trainingSnapshot(task)))
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}

// PatchTrainingTask 更新/完成/反馈培训任务。
func (s *service) PatchTrainingTask(ctx context.Context, actor Actor, id string, p TrainingTaskPatch) (*TrainingTask, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *TrainingTask
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockTrainingTaskByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("培训任务不存在")
		}
		visible, err := s.trainingVisible(ctx, ac, cur)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if !visible {
			return apperr.NotFound("培训任务不存在")
		}
		fields := map[string]string{}
		next := *cur
		if p.SetTitle {
			title := strings.TrimSpace(p.Title)
			if title == "" {
				fields["title"] = "必填"
			} else if runeLen(title) > 128 {
				fields["title"] = "长度不能超过 128 个字符"
			}
			next.Title = title
		}
		if p.SetDescription {
			next.Description = trimStrPtr(p.Description)
			if next.Description != nil && runeLen(*next.Description) > 1024 {
				fields["description"] = "长度不能超过 1024 个字符"
			}
		}
		if p.SetAssignee {
			uid := trimStrPtr(p.AssigneeUserID)
			if uid != nil {
				u, err := s.repo.GetUserByID(ctx, *uid)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if u == nil {
					fields["assignee_user_id"] = "用户不存在"
				} else if u.Status != "active" {
					fields["assignee_user_id"] = "用户已被冻结"
				}
			}
			next.AssigneeUserID = uid
		}
		if p.SetDueAt {
			next.DueAt = p.DueAt
		}
		if len(fields) > 0 {
			return validationErr("培训任务参数校验失败", fields)
		}
		now := s.now()
		targetStatus := cur.Status
		if p.SetStatus {
			st := strings.TrimSpace(p.Status)
			if !validTrainingStatus(st) {
				return validationErr("培训任务参数校验失败", map[string]string{"status": "仅支持 pending / in_progress / completed / overdue / cancelled"})
			}
			targetStatus = st
		} else if p.SetFeedback && (cur.Status == TrainingStatusPending || cur.Status == TrainingStatusInProgress || cur.Status == TrainingStatusOverdue) {
			targetStatus = TrainingStatusCompleted
		}
		if targetStatus != cur.Status {
			if !CanTransitionTrainingTask(cur.Status, targetStatus) {
				return apperr.InvalidStateTransition(cur.Status, targetStatus, "培训任务状态迁移不合法")
			}
			next.Status = targetStatus
			if targetStatus == TrainingStatusCompleted {
				next.CompletedAt = &now
			}
		}
		if p.SetFeedback {
			raw, err := json.Marshal(p.Feedback)
			if err != nil {
				return apperr.Validation("反馈内容格式非法")
			}
			next.FeedbackJSON = raw
		}
		next.UpdatedAt = now
		if err := s.repo.UpdateTrainingTask(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		before := trainingSnapshot(cur)
		actor = actorWithRole(actor, ac)
		scopeType, scopeID := cityAuditScope(next.CityID)
		if err := audit.Record(ctx, tx, actor.event(scopeType, scopeID, "training_task.update", EntityTraining, next.ID, before, trainingSnapshot(&next))); err != nil {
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

// ---- 巡检记录 ----

// ListInspections 分页查询巡检记录。
func (s *service) ListInspections(ctx context.Context, actor Actor, page Page) ([]InspectionRecord, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListInspections(ctx, InspectionFilter{
		CityIDs: ac.scopeCityIDs(),
		AgentID: agentFilter,
		UserID:  ac.UserID,
		Offset:  page.Offset(),
		Limit:   page.Limit(),
	})
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// CreateInspection 提交巡检记录。
func (s *service) CreateInspection(ctx context.Context, actor Actor, in InspectionInput) (*InspectionRecord, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	merchantID := strings.TrimSpace(in.MerchantID)
	if merchantID == "" {
		return nil, validationErr("巡检参数校验失败", map[string]string{"merchant_id": "必填"})
	}
	m, err := s.repo.GetMerchantByID(ctx, merchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	ok, err := s.merchantVisible(ctx, ac, m)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if !ok {
		return nil, apperr.NotFound("商户不存在")
	}
	now := s.now()
	inspectedAt := now
	if in.InspectedAt != nil && !in.InspectedAt.IsZero() {
		inspectedAt = in.InspectedAt.UTC()
	}
	if in.Score != nil && (*in.Score < 0 || *in.Score > 100) {
		return nil, validationErr("巡检参数校验失败", map[string]string{"score": "范围 0 到 100"})
	}
	for i, f := range in.Findings {
		if strings.TrimSpace(f.Item) == "" {
			return nil, validationErr("巡检参数校验失败", map[string]string{fmt.Sprintf("findings[%d].item", i): "必填"})
		}
	}
	var agentID *string
	if ac.IsCityAgent() {
		if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" && strings.TrimSpace(*in.AgentID) != ac.AgentID {
			return nil, apperr.Forbidden("无权以其他代理身份提交巡检")
		}
		agentID = strPtr(ac.AgentID)
	} else if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" {
		aid := strings.TrimSpace(*in.AgentID)
		agent, err := s.repo.GetAgentByID(ctx, aid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if agent == nil {
			return nil, validationErr("巡检参数校验失败", map[string]string{"agent_id": "代理不存在"})
		}
		agentID = strPtr(agent.ID)
	}
	// 组装 checklist_json：若仅传 checklist（架构口径）则直接落库；否则包装 score/findings/note。
	var checklistJSON []byte
	if in.Checklist != nil && !in.FindingsSet && in.Score == nil && in.Note == nil {
		raw, err := json.Marshal(in.Checklist)
		if err != nil {
			return nil, apperr.Validation("巡检检查项格式非法")
		}
		checklistJSON = raw
	} else if in.Checklist != nil || in.FindingsSet || in.Score != nil || in.Note != nil {
		obj := map[string]any{}
		if in.Checklist != nil {
			obj["checklist"] = in.Checklist
		}
		if in.FindingsSet {
			obj["findings"] = in.Findings
		}
		if in.Score != nil {
			obj["score"] = *in.Score
		}
		if in.Note != nil {
			obj["note"] = *in.Note
		}
		raw, err := json.Marshal(obj)
		if err != nil {
			return nil, apperr.Validation("巡检检查项格式非法")
		}
		checklistJSON = raw
	}
	result := ""
	if in.Result != nil && strings.TrimSpace(*in.Result) != "" {
		result = strings.TrimSpace(*in.Result)
		if !validInspectionResult(result) {
			return nil, validationErr("巡检参数校验失败", map[string]string{"result": "仅支持 pass / rectify / fail"})
		}
	} else if in.Score != nil {
		switch {
		case *in.Score >= 90:
			result = InspectionResultPass
		case *in.Score >= 60:
			result = InspectionResultRectify
		default:
			result = InspectionResultFail
		}
	} else {
		result = InspectionResultPass
		for _, f := range in.Findings {
			if !f.Passed {
				result = InspectionResultRectify
				break
			}
		}
	}
	var attachmentsJSON []byte
	if in.Attachments != nil {
		raw, err := json.Marshal(in.Attachments)
		if err != nil {
			return nil, apperr.Validation("巡检附件格式非法")
		}
		attachmentsJSON = raw
	} else if in.MediaURLsSet {
		raw, err := json.Marshal(in.MediaURLs)
		if err != nil {
			return nil, apperr.Validation("巡检附件格式非法")
		}
		attachmentsJSON = raw
	}
	rectNote := trimStrPtr(in.RectificationNote)
	if rectNote != nil && runeLen(*rectNote) > 1024 {
		return nil, validationErr("巡检参数校验失败", map[string]string{"rectification_note": "长度不能超过 1024 个字符"})
	}
	status := InspectionStatusSubmitted
	if in.Status != nil && strings.TrimSpace(*in.Status) != "" {
		st := strings.TrimSpace(*in.Status)
		switch st {
		case InspectionStatusSubmitted, InspectionStatusRectifying, InspectionStatusClosed:
			status = st
		default:
			return nil, validationErr("巡检参数校验失败", map[string]string{"status": "仅支持 submitted / rectifying / closed"})
		}
	}
	rec := &InspectionRecord{
		ID:                idgen.NewAt(now, nil),
		CityID:            m.CityID,
		MerchantID:        m.ID,
		AgentID:           agentID,
		InspectorUserID:   strPtrOrNil(actor.ID),
		InspectedAt:       inspectedAt,
		ChecklistJSON:     checklistJSON,
		Result:            result,
		RectificationNote: rectNote,
		Status:            status,
		AttachmentsJSON:   attachmentsJSON,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	actor = actorWithRole(actor, ac)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateInspection(ctx, rec); err != nil {
			return dberr.Map(err, "", "关联的城市/商户/代理不存在")
		}
		return audit.Record(ctx, tx, actor.event(ScopeCity, rec.CityID, "inspection_record.create", EntityInspection, rec.ID, nil, inspectionSnapshot(rec)))
	})
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// ---- 服务工单 ----

// ListServiceTickets 分页查询服务工单。
func (s *service) ListServiceTickets(ctx context.Context, actor Actor, status string, page Page) ([]ServiceTicket, int64, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, 0, err
	}
	st := strings.TrimSpace(status)
	if st != "" && !validTicketStatus(st) {
		return nil, 0, validationErr("工单状态非法", map[string]string{"status": "仅支持 open / assigned / in_progress / resolved / closed"})
	}
	agentFilter := ""
	if ac.IsCityAgent() {
		agentFilter = ac.AgentID
	}
	rows, total, err := s.repo.ListServiceTickets(ctx, TicketFilter{
		CityIDs: ac.scopeCityIDs(),
		AgentID: agentFilter,
		UserID:  ac.UserID,
		Status:  st,
		Offset:  page.Offset(),
		Limit:   page.Limit(),
	})
	if err != nil {
		return nil, 0, dberr.Map(err, "", "")
	}
	return rows, total, nil
}

// CreateServiceTicket 创建服务工单（生成全局唯一 ticket_no）。
func (s *service) CreateServiceTicket(ctx context.Context, actor Actor, in ServiceTicketInput) (*ServiceTicket, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	fields := map[string]string{}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		fields["title"] = "必填"
	} else if runeLen(title) > 128 {
		fields["title"] = "长度不能超过 128 个字符"
	}
	desc := trimStrPtr(in.Description)
	if desc != nil && runeLen(*desc) > 2048 {
		fields["description"] = "长度不能超过 2048 个字符"
	}
	merchantID := strings.TrimSpace(in.MerchantID)
	if merchantID == "" {
		fields["merchant_id"] = "必填"
	}
	ticketType := strings.ToLower(strings.TrimSpace(in.Type))
	if ticketType == "" {
		ticketType = TicketTypeSupport
	}
	if !validTicketType(ticketType) {
		fields["type"] = "仅支持 complaint / support / exception_order / inspection_followup"
	}
	priority := strings.ToLower(strings.TrimSpace(in.Priority))
	if priority == "" {
		priority = TicketPriorityNormal
	}
	if !validTicketPriority(priority) {
		fields["priority"] = "仅支持 low / normal / high / urgent"
	}
	if len(fields) > 0 {
		return nil, validationErr("工单参数校验失败", fields)
	}
	m, err := s.repo.GetMerchantByID(ctx, merchantID)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if m == nil {
		return nil, apperr.NotFound("商户不存在")
	}
	ok, err := s.merchantVisible(ctx, ac, m)
	if err != nil {
		return nil, dberr.Map(err, "", "")
	}
	if !ok {
		return nil, apperr.NotFound("商户不存在")
	}
	now := s.now()
	var agentID *string
	if ac.IsCityAgent() {
		if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" && strings.TrimSpace(*in.AgentID) != ac.AgentID {
			return nil, apperr.Forbidden("无权以其他代理身份创建工单")
		}
		agentID = strPtr(ac.AgentID)
	} else if in.AgentID != nil && strings.TrimSpace(*in.AgentID) != "" {
		aid := strings.TrimSpace(*in.AgentID)
		agent, err := s.repo.GetAgentByID(ctx, aid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if agent == nil {
			return nil, validationErr("工单参数校验失败", map[string]string{"agent_id": "代理不存在"})
		}
		agentID = strPtr(agent.ID)
	}
	var assignee *string
	if in.AssigneeUserID != nil && strings.TrimSpace(*in.AssigneeUserID) != "" {
		uid := strings.TrimSpace(*in.AssigneeUserID)
		u, err := s.repo.GetUserByID(ctx, uid)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if u == nil {
			return nil, validationErr("工单参数校验失败", map[string]string{"assignee_id": "用户不存在"})
		}
		if u.Status != "active" {
			return nil, apperr.Conflict("处理人用户已被冻结")
		}
		assignee = strPtr(uid)
	}
	var relatedBooking *string
	if in.RelatedBookingID != nil && strings.TrimSpace(*in.RelatedBookingID) != "" {
		relatedBooking = strPtr(strings.TrimSpace(*in.RelatedBookingID))
	}
	var ticketNo string
	for i := 0; i < 5; i++ {
		candidate := fmt.Sprintf("ST-%s", idgen.NewAt(now.Add(time.Duration(i)*time.Millisecond), nil))
		exists, err := s.repo.ServiceTicketNoExists(ctx, candidate)
		if err != nil {
			return nil, dberr.Map(err, "", "")
		}
		if !exists {
			ticketNo = candidate
			break
		}
	}
	if ticketNo == "" {
		return nil, apperr.Conflict("工单编号生成冲突，请重试")
	}
	t := &ServiceTicket{
		ID:               idgen.NewAt(now, nil),
		PlatformID:       m.PlatformID,
		CityID:           m.CityID,
		MerchantID:       m.ID,
		AgentID:          agentID,
		TicketNo:         ticketNo,
		Type:             ticketType,
		Priority:         priority,
		Title:            title,
		Description:      desc,
		Status:           TicketStatusOpen,
		AssigneeUserID:   assignee,
		RelatedBookingID: relatedBooking,
		CreatedBy:        strPtrOrNil(actor.ID),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	actor = actorWithRole(actor, ac)
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		if err := s.repo.CreateServiceTicket(ctx, t); err != nil {
			return dberr.Map(err, "工单编号已存在", "关联的城市/商户/代理不存在")
		}
		return audit.Record(ctx, tx, actor.event(ScopeCity, t.CityID, "service_ticket.create", EntityTicket, t.ID, nil, ticketSnapshot(t)))
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// PatchServiceTicket 指派/处理/解决/关闭服务工单（按状态机校验）。
func (s *service) PatchServiceTicket(ctx context.Context, actor Actor, id string, p ServiceTicketPatch) (*ServiceTicket, error) {
	ac, err := s.requireAgentAccess(ctx, actor)
	if err != nil {
		return nil, err
	}
	var out *ServiceTicket
	err = db.WithTx(ctx, s.gdb, func(tx *gorm.DB) error {
		ctx := db.TxContext(ctx, tx)
		cur, err := s.repo.LockServiceTicketByID(ctx, id)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if cur == nil {
			return apperr.NotFound("服务工单不存在")
		}
		visible, err := s.ticketVisible(ctx, ac, cur)
		if err != nil {
			return dberr.Map(err, "", "")
		}
		if !visible {
			return apperr.NotFound("服务工单不存在")
		}
		fields := map[string]string{}
		next := *cur
		if p.SetTitle {
			title := strings.TrimSpace(p.Title)
			if title == "" {
				fields["title"] = "必填"
			} else if runeLen(title) > 128 {
				fields["title"] = "长度不能超过 128 个字符"
			}
			next.Title = title
		}
		if p.SetDescription {
			next.Description = trimStrPtr(p.Description)
			if next.Description != nil && runeLen(*next.Description) > 2048 {
				fields["description"] = "长度不能超过 2048 个字符"
			}
		}
		if p.SetPriority {
			pr := strings.ToLower(strings.TrimSpace(p.Priority))
			if !validTicketPriority(pr) {
				fields["priority"] = "仅支持 low / normal / high / urgent"
			}
			next.Priority = pr
		}
		if p.SetAssignee {
			uid := trimStrPtr(p.AssigneeUserID)
			if uid != nil {
				u, err := s.repo.GetUserByID(ctx, *uid)
				if err != nil {
					return dberr.Map(err, "", "")
				}
				if u == nil {
					fields["assignee_id"] = "用户不存在"
				} else if u.Status != "active" {
					fields["assignee_id"] = "用户已被冻结"
				}
			}
			next.AssigneeUserID = uid
		}
		if p.SetResolution {
			next.Resolution = trimStrPtr(p.Resolution)
			if next.Resolution != nil && runeLen(*next.Resolution) > 1024 {
				fields["resolution"] = "长度不能超过 1024 个字符"
			}
		}
		if len(fields) > 0 {
			return validationErr("工单参数校验失败", fields)
		}
		now := s.now()
		targetStatus := cur.Status
		if p.SetStatus {
			st := strings.TrimSpace(p.Status)
			if !validTicketStatus(st) {
				return validationErr("工单参数校验失败", map[string]string{"status": "仅支持 open / assigned / in_progress / resolved / closed"})
			}
			targetStatus = st
		} else if p.SetAssignee && next.AssigneeUserID != nil && cur.Status == TicketStatusOpen {
			targetStatus = TicketStatusAssigned
		} else if p.SetResolution && next.Resolution != nil && cur.Status == TicketStatusInProgress {
			targetStatus = TicketStatusResolved
		}
		if targetStatus != cur.Status {
			if !CanTransitionServiceTicket(cur.Status, targetStatus) {
				return apperr.InvalidStateTransition(cur.Status, targetStatus, "工单状态迁移不合法")
			}
			next.Status = targetStatus
			switch targetStatus {
			case TicketStatusResolved:
				if next.ResolvedAt == nil {
					next.ResolvedAt = &now
				}
			case TicketStatusClosed:
				if next.ResolvedAt == nil {
					next.ResolvedAt = &now
				}
				if next.ClosedAt == nil {
					next.ClosedAt = &now
				}
			}
		}
		next.UpdatedAt = now
		if err := s.repo.UpdateServiceTicket(ctx, &next); err != nil {
			return dberr.Map(err, "", "")
		}
		before := ticketSnapshot(cur)
		actor = actorWithRole(actor, ac)
		if err := audit.Record(ctx, tx, actor.event(ScopeCity, next.CityID, "service_ticket.update", EntityTicket, next.ID, before, ticketSnapshot(&next))); err != nil {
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

// ---- 审计快照 ----

func cityAuditScope(cityID *string) (string, string) {
	if cityID != nil && strings.TrimSpace(*cityID) != "" {
		return ScopeCity, *cityID
	}
	return ScopePlatform, ""
}

func leadSnapshot(l *AgentOnboardingLead) map[string]any {
	return map[string]any{
		"id":                    l.ID,
		"platform_id":           l.PlatformID,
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
	}
}

func templateSnapshot(t *OperatingTemplate) map[string]any {
	return map[string]any{
		"id":           t.ID,
		"platform_id":  t.PlatformID,
		"city_id":      t.CityID,
		"merchant_id":  t.MerchantID,
		"scope_type":   t.ScopeType,
		"scope_id":     t.ScopeID,
		"title":        t.Title,
		"category":     t.Category,
		"status":       t.Status,
		"version":      t.Version,
		"reviewed_by":  t.ReviewedBy,
		"reviewed_at":  t.ReviewedAt,
		"published_at": t.PublishedAt,
		"created_by":   t.CreatedBy,
	}
}

func trainingSnapshot(t *TrainingTask) map[string]any {
	return map[string]any{
		"id":               t.ID,
		"platform_id":      t.PlatformID,
		"city_id":          t.CityID,
		"merchant_id":      t.MerchantID,
		"owner_type":       t.OwnerType,
		"owner_id":         t.OwnerID,
		"template_id":      t.TemplateID,
		"title":            t.Title,
		"description":      t.Description,
		"assignee_user_id": t.AssigneeUserID,
		"due_at":           t.DueAt,
		"status":           t.Status,
		"feedback_json":    rawJSONValue(t.FeedbackJSON),
		"completed_at":     t.CompletedAt,
		"created_by":       t.CreatedBy,
	}
}

func inspectionSnapshot(r *InspectionRecord) map[string]any {
	return map[string]any{
		"id":                 r.ID,
		"city_id":            r.CityID,
		"merchant_id":        r.MerchantID,
		"agent_id":           r.AgentID,
		"inspector_user_id":  r.InspectorUserID,
		"inspected_at":       r.InspectedAt,
		"checklist_json":     rawJSONValue(r.ChecklistJSON),
		"result":             r.Result,
		"rectification_note": r.RectificationNote,
		"status":             r.Status,
		"attachments_json":   rawJSONValue(r.AttachmentsJSON),
	}
}

func ticketSnapshot(t *ServiceTicket) map[string]any {
	return map[string]any{
		"id":                 t.ID,
		"platform_id":        t.PlatformID,
		"city_id":            t.CityID,
		"merchant_id":        t.MerchantID,
		"agent_id":           t.AgentID,
		"ticket_no":          t.TicketNo,
		"type":               t.Type,
		"priority":           t.Priority,
		"title":              t.Title,
		"description":        t.Description,
		"status":             t.Status,
		"assignee_user_id":   t.AssigneeUserID,
		"resolution":         t.Resolution,
		"related_booking_id": t.RelatedBookingID,
		"created_by":         t.CreatedBy,
		"resolved_at":        t.ResolvedAt,
		"closed_at":          t.ClosedAt,
	}
}

func merchantSnapshot(m *MerchantRow) map[string]any {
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
		"agent_id":      m.AgentID,
		"status":        m.Status,
		"onboarded_at":  m.OnboardedAt,
	}
}

func rawJSONValue(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return string(b)
	}
	return v
}
