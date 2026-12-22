package ai

import (
	"strings"
	"time"
)

// 助手类型（与 ai_advice.assistant_type / generation_job.assistant_type CHECK 一致）。
const (
	AssistantMaterial  = "material"
	AssistantBusiness  = "business"
	AssistantCity      = "city"
	AssistantKnowledge = "knowledge"
)

// 作用域类型。
const (
	ScopeMerchant = "merchant"
	ScopeCity     = "city"
	ScopePlatform = "platform"
)

// 生成任务状态（generation_job.status）。
const (
	JobStatusQueued    = "queued"
	JobStatusRunning   = "running"
	JobStatusSucceeded = "succeeded"
	JobStatusFailed    = "failed"
	JobStatusDegraded  = "degraded"
)

// AI 建议状态（ai_advice.status）。
const (
	AdviceStatusGenerated = "generated"
	AdviceStatusApproved  = "approved"
	AdviceStatusRejected  = "rejected"
	AdviceStatusExpired   = "expired"
	AdviceStatusFailed    = "failed"
)

// 知识条目状态（数据库枚举）。
const (
	KnowledgeStatusDraft         = "draft"
	KnowledgeStatusPendingReview = "pending_review"
	KnowledgeStatusPublished     = "published"
	KnowledgeStatusArchived      = "archived"
)

// Outbox 任务类型（与 worker 分发一致）。
const (
	TaskAIGenerate = "ai.generate"
)

// 降级提示文案（AC-05；契约与验收用例要求逐字一致）。
const NoticeDegraded = "AI 模型未配置，以下为模板化结果"

// 审计动作。
const (
	AuditActionCreate       = "ai_advice.create"
	AuditActionGenerated    = "ai_advice.generated"
	AuditActionApprove      = "ai_advice.approve"
	AuditActionReject       = "ai_advice.reject"
	AuditActionFeedback     = "ai_advice.feedback"
	AuditActionKnowledgeNew = "ai_knowledge.create"
	AuditActionKnowledgeRev = "ai_knowledge.review"
	AuditActionKnowledgePub = "ai_knowledge.publish"
	AuditActionKnowledgeArc = "ai_knowledge.archive"
)

// GenerationJobRow 是 generation_job 表投影。
type GenerationJobRow struct {
	ID              string     `gorm:"column:id"`
	AdviceID        *string    `gorm:"column:advice_id"`
	ScopeType       string     `gorm:"column:scope_type"`
	ScopeID         string     `gorm:"column:scope_id"`
	AssistantType   string     `gorm:"column:assistant_type"`
	TaskType        string     `gorm:"column:task_type"`
	InputRefsJSON   []byte     `gorm:"column:input_refs_json"`
	ConstraintsJSON []byte     `gorm:"column:constraints_json"`
	InputHash       *string    `gorm:"column:input_hash"`
	Status          string     `gorm:"column:status"`
	Provider        *string    `gorm:"column:provider"`
	ModelRef        *string    `gorm:"column:model_ref"`
	PromptVersion   *string    `gorm:"column:prompt_version"`
	TokensIn        int        `gorm:"column:tokens_in"`
	TokensOut       int        `gorm:"column:tokens_out"`
	CostFen         int        `gorm:"column:cost_fen"`
	ErrorMessage    *string    `gorm:"column:error_message"`
	RetryCount      int        `gorm:"column:retry_count"`
	IdempotencyKey  string     `gorm:"column:idempotency_key"`
	RequestedBy     *string    `gorm:"column:requested_by"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
	StartedAt       *time.Time `gorm:"column:started_at"`
	FinishedAt      *time.Time `gorm:"column:finished_at"`
}

// AdviceRow 是 ai_advice 表投影。
type AdviceRow struct {
	ID                 string     `gorm:"column:id"`
	ScopeType          string     `gorm:"column:scope_type"`
	ScopeID            string     `gorm:"column:scope_id"`
	AssistantType      string     `gorm:"column:assistant_type"`
	TaskType           string     `gorm:"column:task_type"`
	InputRefsJSON      []byte     `gorm:"column:input_refs_json"`
	OutputJSON         []byte     `gorm:"column:output_json"`
	EvidenceWindowJSON []byte     `gorm:"column:evidence_window_json"`
	Provider           *string    `gorm:"column:provider"`
	ModelRef           *string    `gorm:"column:model_ref"`
	Status             string     `gorm:"column:status"`
	ApprovedBy         *string    `gorm:"column:approved_by"`
	ApprovedAt         *time.Time `gorm:"column:approved_at"`
	RejectReason       *string    `gorm:"column:reject_reason"`
	FeedbackJSON       []byte     `gorm:"column:feedback_json"`
	GenerationJobID    *string    `gorm:"column:generation_job_id"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
}

// KnowledgeEntryRow 是 knowledge_entry 表投影。
type KnowledgeEntryRow struct {
	ID             string     `gorm:"column:id"`
	PlatformID     *string    `gorm:"column:platform_id"`
	SourceAdviceID *string    `gorm:"column:source_advice_id"`
	Category       string     `gorm:"column:category"`
	Title          string     `gorm:"column:title"`
	ContentMD      string     `gorm:"column:content_md"`
	TagsJSON       []byte     `gorm:"column:tags_json"`
	EvidenceJSON   []byte     `gorm:"column:evidence_json"`
	Status         string     `gorm:"column:status"`
	ReviewedBy     *string    `gorm:"column:reviewed_by"`
	ReviewedAt     *time.Time `gorm:"column:reviewed_at"`
	PublishedAt    *time.Time `gorm:"column:published_at"`
	Version        int        `gorm:"column:version"`
	CreatedBy      *string    `gorm:"column:created_by"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// Actor 是执行操作的主体信息（来自认证会话）。
type Actor struct {
	UserID    string
	Role      string
	RequestID string
	IP        string
}

func normalizeAssistant(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

func normalizeTask(v string) string {
	return strings.ToLower(strings.TrimSpace(v))
}

func isAssistant(v string) bool {
	switch v {
	case AssistantMaterial, AssistantBusiness, AssistantCity, AssistantKnowledge:
		return true
	default:
		return false
	}
}

func isScopeType(v string) bool {
	switch v {
	case ScopeMerchant, ScopeCity, ScopePlatform:
		return true
	default:
		return false
	}
}
