package ops

import "time"

// 表映射（架构 §2.2 D 组；0004_ops_city_agent 迁移）。
// 时间列统一为 UTC DATETIME(3)；跨域表（agent/agent_city/merchant/role_grant 等）仅做只读投影，
// 不建立对 org/user 包的反向依赖，保证模块边界清晰。

// AgentOnboardingLead 是代理招募线索/入驻进度表映射。
type AgentOnboardingLead struct {
	ID                  string     `gorm:"column:id;primaryKey"`
	CityID              string     `gorm:"column:city_id"`
	PlatformID          string     `gorm:"column:platform_id"`
	AgentID             *string    `gorm:"column:agent_id"`
	MerchantName        string     `gorm:"column:merchant_name"`
	ContactName         *string    `gorm:"column:contact_name"`
	ContactPhone        *string    `gorm:"column:contact_phone"`
	Address             *string    `gorm:"column:address"`
	Source              *string    `gorm:"column:source"`
	Stage               string     `gorm:"column:stage"`
	NextActionAt        *time.Time `gorm:"column:next_action_at"`
	OwnerUserID         *string    `gorm:"column:owner_user_id"`
	Notes               *string    `gorm:"column:notes"`
	ConvertedMerchantID *string    `gorm:"column:converted_merchant_id"`
	CreatedAt           time.Time  `gorm:"column:created_at"`
	UpdatedAt           time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (AgentOnboardingLead) TableName() string { return "agent_onboarding_lead" }

// OperatingTemplate 是运营模板表映射。
type OperatingTemplate struct {
	ID          string     `gorm:"column:id;primaryKey"`
	PlatformID  string     `gorm:"column:platform_id"`
	CityID      *string    `gorm:"column:city_id"`
	MerchantID  *string    `gorm:"column:merchant_id"`
	ScopeType   string     `gorm:"column:scope_type"`
	ScopeID     *string    `gorm:"column:scope_id"`
	Title       string     `gorm:"column:title"`
	Category    string     `gorm:"column:category"`
	BodyMD      string     `gorm:"column:body_md"`
	Status      string     `gorm:"column:status"`
	Version     int        `gorm:"column:version"`
	ReviewedBy  *string    `gorm:"column:reviewed_by"`
	ReviewedAt  *time.Time `gorm:"column:reviewed_at"`
	PublishedAt *time.Time `gorm:"column:published_at"`
	CreatedBy   *string    `gorm:"column:created_by"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (OperatingTemplate) TableName() string { return "operating_template" }

// TrainingTask 是培训任务表映射。
type TrainingTask struct {
	ID             string     `gorm:"column:id;primaryKey"`
	PlatformID     string     `gorm:"column:platform_id"`
	CityID         *string    `gorm:"column:city_id"`
	MerchantID     *string    `gorm:"column:merchant_id"`
	OwnerType      string     `gorm:"column:owner_type"`
	OwnerID        string     `gorm:"column:owner_id"`
	TemplateID     *string    `gorm:"column:template_id"`
	Title          string     `gorm:"column:title"`
	Description    *string    `gorm:"column:description"`
	AssigneeUserID *string    `gorm:"column:assignee_user_id"`
	DueAt          *time.Time `gorm:"column:due_at"`
	Status         string     `gorm:"column:status"`
	FeedbackJSON   []byte     `gorm:"column:feedback_json"`
	CompletedAt    *time.Time `gorm:"column:completed_at"`
	CreatedBy      *string    `gorm:"column:created_by"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (TrainingTask) TableName() string { return "training_task" }

// InspectionRecord 是巡检记录表映射。
type InspectionRecord struct {
	ID                string    `gorm:"column:id;primaryKey"`
	CityID            string    `gorm:"column:city_id"`
	MerchantID        string    `gorm:"column:merchant_id"`
	AgentID           *string   `gorm:"column:agent_id"`
	InspectorUserID   *string   `gorm:"column:inspector_user_id"`
	InspectedAt       time.Time `gorm:"column:inspected_at"`
	ChecklistJSON     []byte    `gorm:"column:checklist_json"`
	Result            string    `gorm:"column:result"`
	RectificationNote *string   `gorm:"column:rectification_note"`
	Status            string    `gorm:"column:status"`
	AttachmentsJSON   []byte    `gorm:"column:attachments_json"`
	CreatedAt         time.Time `gorm:"column:created_at"`
	UpdatedAt         time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (InspectionRecord) TableName() string { return "inspection_record" }

// ServiceTicket 是服务工单表映射。
type ServiceTicket struct {
	ID               string     `gorm:"column:id;primaryKey"`
	PlatformID       string     `gorm:"column:platform_id"`
	CityID           string     `gorm:"column:city_id"`
	MerchantID       string     `gorm:"column:merchant_id"`
	AgentID          *string    `gorm:"column:agent_id"`
	TicketNo         string     `gorm:"column:ticket_no"`
	Type             string     `gorm:"column:type"`
	Priority         string     `gorm:"column:priority"`
	Title            string     `gorm:"column:title"`
	Description      *string    `gorm:"column:description"`
	Status           string     `gorm:"column:status"`
	AssigneeUserID   *string    `gorm:"column:assignee_user_id"`
	Resolution       *string    `gorm:"column:resolution"`
	RelatedBookingID *string    `gorm:"column:related_booking_id"`
	CreatedBy        *string    `gorm:"column:created_by"`
	ResolvedAt       *time.Time `gorm:"column:resolved_at"`
	ClosedAt         *time.Time `gorm:"column:closed_at"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (ServiceTicket) TableName() string { return "service_ticket" }

// ---- 跨域只读投影 ----

// AgentRow 是 agent 表只读投影。
type AgentRow struct {
	ID           string    `gorm:"column:id;primaryKey"`
	PlatformID   string    `gorm:"column:platform_id"`
	UserID       *string   `gorm:"column:user_id"`
	Name         string    `gorm:"column:name"`
	Status       string    `gorm:"column:status"`
	ContactName  *string   `gorm:"column:contact_name"`
	ContactPhone *string   `gorm:"column:contact_phone"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (AgentRow) TableName() string { return "agent" }

// CityRow 是 city 表只读投影。
type CityRow struct {
	ID                     string    `gorm:"column:id;primaryKey"`
	PlatformID             string    `gorm:"column:platform_id"`
	Code                   string    `gorm:"column:code"`
	Name                   string    `gorm:"column:name"`
	Timezone               string    `gorm:"column:timezone"`
	Status                 string    `gorm:"column:status"`
	BusinessDayCutoffHours int       `gorm:"column:business_day_cutoff_hours"`
	CreatedAt              time.Time `gorm:"column:created_at"`
	UpdatedAt              time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (CityRow) TableName() string { return "city" }

// MerchantRow 是 merchant 表只读投影。
type MerchantRow struct {
	ID          string     `gorm:"column:id;primaryKey"`
	PlatformID  string     `gorm:"column:platform_id"`
	CityID      string     `gorm:"column:city_id"`
	OwnerUserID *string    `gorm:"column:owner_user_id"`
	Name        string     `gorm:"column:name"`
	Category    *string    `gorm:"column:category"`
	Description *string    `gorm:"column:description"`
	Address     *string    `gorm:"column:address"`
	Lat         *float64   `gorm:"column:lat"`
	Lng         *float64   `gorm:"column:lng"`
	Phone       *string    `gorm:"column:phone"`
	AgentID     *string    `gorm:"column:agent_id"`
	OnboardedAt *time.Time `gorm:"column:onboarded_at"`
	Status      string     `gorm:"column:status"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (MerchantRow) TableName() string { return "merchant" }

// RoleGrantRow 是 role_grant 表只读投影（仅授权判定所需列）。
type RoleGrantRow struct {
	ID        string    `gorm:"column:id"`
	UserID    string    `gorm:"column:user_id"`
	Role      string    `gorm:"column:role"`
	ScopeType string    `gorm:"column:scope_type"`
	ScopeID   string    `gorm:"column:scope_id"`
	Status    string    `gorm:"column:status"`
	GrantedAt time.Time `gorm:"column:granted_at"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

// TableName 返回数据库表名。
func (RoleGrantRow) TableName() string { return "role_grant" }

// AgentCityRow 是 agent_city 表只读投影。
type AgentCityRow struct {
	ID        string     `gorm:"column:id"`
	AgentID   string     `gorm:"column:agent_id"`
	CityID    string     `gorm:"column:city_id"`
	Status    string     `gorm:"column:status"`
	ValidFrom time.Time  `gorm:"column:valid_from"`
	ValidTo   *time.Time `gorm:"column:valid_to"`
}

// TableName 返回数据库表名。
func (AgentCityRow) TableName() string { return "agent_city" }

// UserRow 是 user 表只读投影。
type UserRow struct {
	ID          string  `gorm:"column:id"`
	Status      string  `gorm:"column:status"`
	DisplayName *string `gorm:"column:display_name"`
	Phone       *string `gorm:"column:phone"`
}

// TableName 返回数据库表名。
func (UserRow) TableName() string { return "user" }

// BindingRow 是 merchant_agent_binding 只读投影。
type BindingRow struct {
	ID         string     `gorm:"column:id"`
	MerchantID string     `gorm:"column:merchant_id"`
	AgentID    string     `gorm:"column:agent_id"`
	CityID     string     `gorm:"column:city_id"`
	ValidFrom  time.Time  `gorm:"column:valid_from"`
	ValidTo    *time.Time `gorm:"column:valid_to"`
	Status     string     `gorm:"column:status"`
}

// TableName 返回数据库表名。
func (BindingRow) TableName() string { return "merchant_agent_binding" }
