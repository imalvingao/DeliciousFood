package ops

import (
	"encoding/json"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// 本文件负责 ops 模块领域模型 → API DTO 转换。
// OpenAPI 生成的类型字段有限（如缺少 ticket_no/type/resolution、模板作用域、培训归属等），
// 因此对外返回结构在保持 OpenAPI 字段名兼容的前提下补充架构所需字段。

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func intPtr(v int) *int { return &v }

// CityDTO 转换城市。
type CityDTO struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Timezone  string     `json:"timezone"`
	Status    string     `json:"status"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

// CityFromRow 将只读城市投影转为 DTO。
func CityFromRow(c CityRow) CityDTO {
	return CityDTO{
		ID:        c.ID,
		Code:      c.Code,
		Name:      c.Name,
		Timezone:  c.Timezone,
		Status:    c.Status,
		CreatedAt: timePtr(c.CreatedAt),
		UpdatedAt: timePtr(c.UpdatedAt),
	}
}

// CityListDTO 转换城市列表（保证非 nil）。
func CityListDTO(rows []CityRow) []CityDTO {
	out := make([]CityDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, CityFromRow(r))
	}
	return out
}

// MerchantDTO 转换授权范围内商户（OpenAPI Merchant 兼容 + 入网时间）。
type MerchantDTO struct {
	ID          string     `json:"id"`
	PlatformID  string     `json:"platform_id,omitempty"`
	CityID      string     `json:"city_id"`
	Name        string     `json:"name"`
	Category    *string    `json:"category,omitempty"`
	Description *string    `json:"description,omitempty"`
	Address     *string    `json:"address,omitempty"`
	Lat         *float64   `json:"lat,omitempty"`
	Lng         *float64   `json:"lng,omitempty"`
	Phone       *string    `json:"phone,omitempty"`
	AgentID     *string    `json:"agent_id,omitempty"`
	OwnerUserID *string    `json:"owner_user_id,omitempty"`
	OnboardedAt *time.Time `json:"onboarded_at,omitempty"`
	Status      string     `json:"status"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// MerchantFromRow 转换商户投影。
func MerchantFromRow(m MerchantRow) MerchantDTO {
	return MerchantDTO{
		ID:          m.ID,
		PlatformID:  m.PlatformID,
		CityID:      m.CityID,
		Name:        m.Name,
		Category:    m.Category,
		Description: m.Description,
		Address:     m.Address,
		Lat:         m.Lat,
		Lng:         m.Lng,
		Phone:       m.Phone,
		AgentID:     m.AgentID,
		OwnerUserID: m.OwnerUserID,
		OnboardedAt: m.OnboardedAt,
		Status:      m.Status,
		CreatedAt:   timePtr(m.CreatedAt),
		UpdatedAt:   timePtr(m.UpdatedAt),
	}
}

// MerchantListDTO 转换商户列表。
func MerchantListDTO(rows []MerchantRow) []MerchantDTO {
	out := make([]MerchantDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, MerchantFromRow(r))
	}
	return out
}

// LeadDTO 转换招募线索（兼容 OpenAPI AgentLead 字段，并补充 source/notes/next_action_at/owner_user_id）。
type LeadDTO struct {
	ID                  string     `json:"id"`
	PlatformID          string     `json:"platform_id,omitempty"`
	CityID              *string    `json:"city_id,omitempty"`
	AgentID             string     `json:"agent_id"`
	MerchantName        string     `json:"merchant_name"`
	ContactName         *string    `json:"contact_name,omitempty"`
	ContactPhone        *string    `json:"contact_phone,omitempty"`
	Address             *string    `json:"address,omitempty"`
	Source              *string    `json:"source,omitempty"`
	Stage               string     `json:"stage"`
	NextFollowUpAt      *time.Time `json:"next_follow_up_at,omitempty"`
	NextActionAt        *time.Time `json:"next_action_at,omitempty"`
	Note                *string    `json:"note,omitempty"`
	Notes               *string    `json:"notes,omitempty"`
	OwnerUserID         *string    `json:"owner_user_id,omitempty"`
	ConvertedMerchantID *string    `json:"converted_merchant_id,omitempty"`
	CreatedAt           *time.Time `json:"created_at,omitempty"`
	UpdatedAt           *time.Time `json:"updated_at,omitempty"`
}

// LeadFromModel 转换线索模型。
func LeadFromModel(l AgentOnboardingLead) LeadDTO {
	agentID := ""
	if l.AgentID != nil {
		agentID = *l.AgentID
	}
	return LeadDTO{
		ID:                  l.ID,
		PlatformID:          l.PlatformID,
		CityID:              strPtr(l.CityID),
		AgentID:             agentID,
		MerchantName:        l.MerchantName,
		ContactName:         l.ContactName,
		ContactPhone:        l.ContactPhone,
		Address:             l.Address,
		Source:              l.Source,
		Stage:               l.Stage,
		NextFollowUpAt:      l.NextActionAt,
		NextActionAt:        l.NextActionAt,
		Note:                l.Notes,
		Notes:               l.Notes,
		OwnerUserID:         l.OwnerUserID,
		ConvertedMerchantID: l.ConvertedMerchantID,
		CreatedAt:           timePtr(l.CreatedAt),
		UpdatedAt:           timePtr(l.UpdatedAt),
	}
}

// LeadListDTO 转换线索列表。
func LeadListDTO(rows []AgentOnboardingLead) []LeadDTO {
	out := make([]LeadDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, LeadFromModel(r))
	}
	return out
}

// TemplateDTO 转换运营模板（兼容 OpenAPI 的 content/category/status，并补充作用域与审核字段）。
type TemplateDTO struct {
	ID          string     `json:"id"`
	PlatformID  string     `json:"platform_id,omitempty"`
	CityID      *string    `json:"city_id,omitempty"`
	MerchantID  *string    `json:"merchant_id,omitempty"`
	ScopeType   string     `json:"scope_type"`
	ScopeID     *string    `json:"scope_id,omitempty"`
	Title       string     `json:"title"`
	Category    string     `json:"category"`
	Content     string     `json:"content"`
	BodyMD      string     `json:"body_md"`
	Status      string     `json:"status"`
	Version     int        `json:"version"`
	ReviewedBy  *string    `json:"reviewed_by,omitempty"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	PublishedAt *time.Time `json:"published_at,omitempty"`
	CreatedBy   *string    `json:"created_by,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
}

// TemplateFromModel 转换运营模板模型。
func TemplateFromModel(t OperatingTemplate) TemplateDTO {
	return TemplateDTO{
		ID:          t.ID,
		PlatformID:  t.PlatformID,
		CityID:      t.CityID,
		MerchantID:  t.MerchantID,
		ScopeType:   t.ScopeType,
		ScopeID:     t.ScopeID,
		Title:       t.Title,
		Category:    t.Category,
		Content:     t.BodyMD,
		BodyMD:      t.BodyMD,
		Status:      t.Status,
		Version:     t.Version,
		ReviewedBy:  t.ReviewedBy,
		ReviewedAt:  t.ReviewedAt,
		PublishedAt: t.PublishedAt,
		CreatedBy:   t.CreatedBy,
		CreatedAt:   timePtr(t.CreatedAt),
		UpdatedAt:   timePtr(t.UpdatedAt),
	}
}

// TemplateListDTO 转换模板列表。
func TemplateListDTO(rows []OperatingTemplate) []TemplateDTO {
	out := make([]TemplateDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, TemplateFromModel(r))
	}
	return out
}

// TrainingTaskDTO 转换培训任务（兼容 OpenAPI 的 result/agent_id/merchant_id，并补充归属与反馈字段）。
type TrainingTaskDTO struct {
	ID             string         `json:"id"`
	PlatformID     string         `json:"platform_id,omitempty"`
	CityID         *string        `json:"city_id,omitempty"`
	MerchantID     *string        `json:"merchant_id,omitempty"`
	AgentID        *string        `json:"agent_id,omitempty"`
	OwnerType      string         `json:"owner_type"`
	OwnerID        string         `json:"owner_id"`
	TemplateID     *string        `json:"template_id,omitempty"`
	Title          string         `json:"title"`
	Description    *string        `json:"description,omitempty"`
	AssigneeID     *string        `json:"assignee_id,omitempty"`
	AssigneeUserID *string        `json:"assignee_user_id,omitempty"`
	DueAt          *time.Time     `json:"due_at,omitempty"`
	Status         string         `json:"status"`
	Result         map[string]any `json:"result,omitempty"`
	Feedback       map[string]any `json:"feedback,omitempty"`
	CompletedAt    *time.Time     `json:"completed_at,omitempty"`
	CreatedBy      *string        `json:"created_by,omitempty"`
	CreatedAt      *time.Time     `json:"created_at,omitempty"`
	UpdatedAt      *time.Time     `json:"updated_at,omitempty"`
}

func parseJSONObject(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return m
}

// TrainingTaskFromModel 转换培训任务模型。
func TrainingTaskFromModel(t TrainingTask) TrainingTaskDTO {
	var agentID *string
	if t.OwnerType == OwnerTypeAgent {
		v := t.OwnerID
		agentID = &v
	}
	fb := parseJSONObject(t.FeedbackJSON)
	return TrainingTaskDTO{
		ID:             t.ID,
		PlatformID:     t.PlatformID,
		CityID:         t.CityID,
		MerchantID:     t.MerchantID,
		AgentID:        agentID,
		OwnerType:      t.OwnerType,
		OwnerID:        t.OwnerID,
		TemplateID:     t.TemplateID,
		Title:          t.Title,
		Description:    t.Description,
		AssigneeID:     t.AssigneeUserID,
		AssigneeUserID: t.AssigneeUserID,
		DueAt:          t.DueAt,
		Status:         t.Status,
		Result:         fb,
		Feedback:       fb,
		CompletedAt:    t.CompletedAt,
		CreatedBy:      t.CreatedBy,
		CreatedAt:      timePtr(t.CreatedAt),
		UpdatedAt:      timePtr(t.UpdatedAt),
	}
}

// TrainingTaskListDTO 转换培训任务列表。
func TrainingTaskListDTO(rows []TrainingTask) []TrainingTaskDTO {
	out := make([]TrainingTaskDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, TrainingTaskFromModel(r))
	}
	return out
}

// FindingDTO 是巡检检查项。
type FindingDTO struct {
	Item   string  `json:"item"`
	Passed bool    `json:"passed"`
	Note   *string `json:"note,omitempty"`
}

// InspectionDTO 转换巡检记录（兼容 OpenAPI 的 score/findings/media_urls/note，并补充架构字段）。
type InspectionDTO struct {
	ID                string        `json:"id"`
	CityID            string        `json:"city_id"`
	MerchantID        string        `json:"merchant_id"`
	AgentID           string        `json:"agent_id"`
	InspectorUserID   *string       `json:"inspector_user_id,omitempty"`
	InspectedAt       time.Time     `json:"inspected_at"`
	Findings          *[]FindingDTO `json:"findings,omitempty"`
	MediaURLs         *[]string     `json:"media_urls,omitempty"`
	Note              *string       `json:"note,omitempty"`
	Score             *int          `json:"score,omitempty"`
	Checklist         any           `json:"checklist,omitempty"`
	Result            string        `json:"result"`
	RectificationNote *string       `json:"rectification_note,omitempty"`
	Status            string        `json:"status"`
	Attachments       any           `json:"attachments,omitempty"`
	CreatedAt         *time.Time    `json:"created_at,omitempty"`
	UpdatedAt         *time.Time    `json:"updated_at,omitempty"`
}

// InspectionFromModel 转换巡检记录模型，并从 checklist_json 还原 score/findings/note。
func InspectionFromModel(r InspectionRecord) InspectionDTO {
	dto := InspectionDTO{
		ID:                r.ID,
		CityID:            r.CityID,
		MerchantID:        r.MerchantID,
		InspectorUserID:   r.InspectorUserID,
		InspectedAt:       r.InspectedAt.UTC(),
		Result:            r.Result,
		RectificationNote: r.RectificationNote,
		Status:            r.Status,
		CreatedAt:         timePtr(r.CreatedAt),
		UpdatedAt:         timePtr(r.UpdatedAt),
	}
	if r.AgentID != nil {
		dto.AgentID = *r.AgentID
	}
	if len(r.ChecklistJSON) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(r.ChecklistJSON, &obj); err == nil {
			dto.Checklist = obj
			if v, ok := obj["score"].(float64); ok {
				sc := int(v)
				dto.Score = &sc
			}
			if v, ok := obj["note"].(string); ok {
				dto.Note = &v
			}
			if raw, ok := obj["findings"]; ok {
				if b, err := json.Marshal(raw); err == nil {
					var fs []FindingDTO
					if err := json.Unmarshal(b, &fs); err == nil {
						dto.Findings = &fs
					}
				}
			}
		} else {
			var arr []any
			if err := json.Unmarshal(r.ChecklistJSON, &arr); err == nil {
				dto.Checklist = arr
			} else {
				var s string
				if err := json.Unmarshal(r.ChecklistJSON, &s); err == nil {
					dto.Checklist = s
				}
			}
		}
	}
	if len(r.AttachmentsJSON) > 0 {
		var att any
		if err := json.Unmarshal(r.AttachmentsJSON, &att); err == nil {
			dto.Attachments = att
			if arr, ok := att.([]any); ok {
				urls := make([]string, 0, len(arr))
				allStr := true
				for _, it := range arr {
					s, ok := it.(string)
					if !ok {
						allStr = false
						break
					}
					urls = append(urls, s)
				}
				if allStr {
					dto.MediaURLs = &urls
				}
			}
		}
	}
	return dto
}

// InspectionListDTO 转换巡检记录列表。
func InspectionListDTO(rows []InspectionRecord) []InspectionDTO {
	out := make([]InspectionDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, InspectionFromModel(r))
	}
	return out
}

// ServiceTicketDTO 转换服务工单（兼容 OpenAPI 字段，并补充 ticket_no/type/resolution/closed_at 等）。
type ServiceTicketDTO struct {
	ID               string     `json:"id"`
	PlatformID       string     `json:"platform_id,omitempty"`
	CityID           string     `json:"city_id"`
	MerchantID       *string    `json:"merchant_id,omitempty"`
	AgentID          *string    `json:"agent_id,omitempty"`
	TicketNo         string     `json:"ticket_no"`
	Type             string     `json:"type"`
	Priority         string     `json:"priority"`
	Title            string     `json:"title"`
	Description      *string    `json:"description,omitempty"`
	Status           string     `json:"status"`
	AssigneeID       *string    `json:"assignee_id,omitempty"`
	AssigneeUserID   *string    `json:"assignee_user_id,omitempty"`
	Resolution       *string    `json:"resolution,omitempty"`
	RelatedBookingID *string    `json:"related_booking_id,omitempty"`
	CreatedBy        *string    `json:"created_by,omitempty"`
	ResolvedAt       *time.Time `json:"resolved_at,omitempty"`
	ClosedAt         *time.Time `json:"closed_at,omitempty"`
	CreatedAt        *time.Time `json:"created_at,omitempty"`
	UpdatedAt        *time.Time `json:"updated_at,omitempty"`
}

// ServiceTicketFromModel 转换服务工单模型。
func ServiceTicketFromModel(t ServiceTicket) ServiceTicketDTO {
	return ServiceTicketDTO{
		ID:               t.ID,
		PlatformID:       t.PlatformID,
		CityID:           t.CityID,
		MerchantID:       strPtr(t.MerchantID),
		AgentID:          t.AgentID,
		TicketNo:         t.TicketNo,
		Type:             t.Type,
		Priority:         t.Priority,
		Title:            t.Title,
		Description:      t.Description,
		Status:           t.Status,
		AssigneeID:       t.AssigneeUserID,
		AssigneeUserID:   t.AssigneeUserID,
		Resolution:       t.Resolution,
		RelatedBookingID: t.RelatedBookingID,
		CreatedBy:        t.CreatedBy,
		ResolvedAt:       t.ResolvedAt,
		ClosedAt:         t.ClosedAt,
		CreatedAt:        timePtr(t.CreatedAt),
		UpdatedAt:        timePtr(t.UpdatedAt),
	}
}

// ServiceTicketListDTO 转换服务工单列表。
func ServiceTicketListDTO(rows []ServiceTicket) []ServiceTicketDTO {
	out := make([]ServiceTicketDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, ServiceTicketFromModel(r))
	}
	return out
}

// RevenueSummaryDTO 是看板收益汇总占位（T14 不含分账结算，统一为 0）。
type RevenueSummaryDTO struct {
	ConfirmedFen int `json:"confirmed_fen"`
	PendingFen   int `json:"pending_fen"`
	SettledFen   int `json:"settled_fen"`
}

// DashboardDTO 是代理/运营看板响应。
type DashboardDTO struct {
	Agent               httpapi.Agent     `json:"agent"`
	Cities              []CityDTO         `json:"cities"`
	MerchantCount       int               `json:"merchant_count"`
	ActiveMerchantCount int               `json:"active_merchant_count"`
	PendingLeads        int               `json:"pending_leads"`
	OpenTickets         int               `json:"open_tickets"`
	RevenueSummary      RevenueSummaryDTO `json:"revenue_summary"`
	LeadsByStage        map[string]int64  `json:"leads_by_stage,omitempty"`
	TrainingByStatus    map[string]int64  `json:"training_by_status,omitempty"`
}

// DashboardFromService 构造看板 DTO；城市代理返回本人主体，运营/平台管理员使用占位主体信息。
func DashboardFromService(d *Dashboard) DashboardDTO {
	ac := d.Access
	cities := CityListDTO(ac.Cities)
	agent := httpapi.Agent{
		Id:      ac.AgentID,
		Name:    "城市运营",
		Status:  "active",
		CityIds: &ac.CityIDs,
	}
	if ac.Agent != nil {
		name := ac.Agent.Name
		agent.Name = name
		agent.UserId = ac.Agent.UserID
		agent.ContactName = ac.Agent.ContactName
		agent.ContactPhone = ac.Agent.ContactPhone
		agent.Status = httpapi.AgentStatus(ac.Agent.Status)
		agent.CreatedAt = timePtr(ac.Agent.CreatedAt)
		agent.UpdatedAt = timePtr(ac.Agent.UpdatedAt)
	}
	if ac.PlatformAdmin {
		agent.Name = "平台运营"
	}
	return DashboardDTO{
		Agent:               agent,
		Cities:              cities,
		MerchantCount:       int(d.MerchantCount),
		ActiveMerchantCount: int(d.ActiveMerchantCount),
		PendingLeads:        int(d.PendingLeads),
		OpenTickets:         int(d.OpenTickets),
		RevenueSummary:      RevenueSummaryDTO{},
		LeadsByStage:        d.LeadsByStage,
		TrainingByStatus:    d.TrainingByStatus,
	}
}
