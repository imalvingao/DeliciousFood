package org

import "time"

// 表映射（架构 §2.2 A 组；数据库使用单数表名，因此每个模型必须显式实现 TableName）。
// 时间列统一为 UTC DATETIME(3)，由服务层显式写入 created_at/updated_at。

// Platform 是平台表映射。
type Platform struct {
	ID           string    `gorm:"column:id;primaryKey"`
	Name         string    `gorm:"column:name"`
	Status       string    `gorm:"column:status"`
	SettingsJSON []byte    `gorm:"column:settings_json"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Platform) TableName() string { return "platform" }

// City 是城市表映射。
type City struct {
	ID                     string    `gorm:"column:id;primaryKey"`
	PlatformID             string    `gorm:"column:platform_id"`
	Code                   string    `gorm:"column:code"`
	Name                   string    `gorm:"column:name"`
	Timezone               string    `gorm:"column:timezone"`
	Status                 string    `gorm:"column:status"`
	BusinessDayCutoffHours int       `gorm:"column:business_day_cutoff_hours"`
	ConfigJSON             []byte    `gorm:"column:config_json"`
	CreatedAt              time.Time `gorm:"column:created_at"`
	UpdatedAt              time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (City) TableName() string { return "city" }

// Merchant 是商户表映射。
type Merchant struct {
	ID           string     `gorm:"column:id;primaryKey"`
	PlatformID   string     `gorm:"column:platform_id"`
	CityID       string     `gorm:"column:city_id"`
	OwnerUserID  *string    `gorm:"column:owner_user_id"`
	Name         string     `gorm:"column:name"`
	Category     *string    `gorm:"column:category"`
	Description  *string    `gorm:"column:description"`
	Address      *string    `gorm:"column:address"`
	Lat          *float64   `gorm:"column:lat"`
	Lng          *float64   `gorm:"column:lng"`
	Phone        *string    `gorm:"column:phone"`
	AgentID      *string    `gorm:"column:agent_id"`
	CoverMediaID *string    `gorm:"column:cover_media_id"`
	ContactJSON  []byte     `gorm:"column:contact_json"`
	OnboardedAt  *time.Time `gorm:"column:onboarded_at"`
	Status       string     `gorm:"column:status"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	UpdatedAt    time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Merchant) TableName() string { return "merchant" }

// Agent 是代理表映射。
type Agent struct {
	ID           string    `gorm:"column:id;primaryKey"`
	PlatformID   string    `gorm:"column:platform_id"`
	UserID       *string   `gorm:"column:user_id"`
	Name         string    `gorm:"column:name"`
	Status       string    `gorm:"column:status"`
	ContactName  *string   `gorm:"column:contact_name"`
	ContactPhone *string   `gorm:"column:contact_phone"`
	ContactJSON  []byte    `gorm:"column:contact_json"`
	CreatedAt    time.Time `gorm:"column:created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (Agent) TableName() string { return "agent" }

// AgentCity 是代理-城市授权表映射（有效时间窗不重叠由服务层事务 + 表级校验保证）。
type AgentCity struct {
	ID             string     `gorm:"column:id;primaryKey"`
	AgentID        string     `gorm:"column:agent_id"`
	CityID         string     `gorm:"column:city_id"`
	ValidFrom      time.Time  `gorm:"column:valid_from"`
	ValidTo        *time.Time `gorm:"column:valid_to"`
	Status         string     `gorm:"column:status"`
	GrantedBy      *string    `gorm:"column:granted_by"`
	GrantScopeJSON []byte     `gorm:"column:grant_scope_json"`
	CreatedAt      time.Time  `gorm:"column:created_at"`
	UpdatedAt      time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (AgentCity) TableName() string { return "agent_city" }

// MerchantAgentBinding 是商户-代理绑定表映射。
// ActiveMerchantID 为数据库生成列（valid_to IS NULL 时等于 merchant_id），只读。
type MerchantAgentBinding struct {
	ID               string     `gorm:"column:id;primaryKey"`
	MerchantID       string     `gorm:"column:merchant_id"`
	AgentID          string     `gorm:"column:agent_id"`
	CityID           string     `gorm:"column:city_id"`
	ValidFrom        time.Time  `gorm:"column:valid_from"`
	ValidTo          *time.Time `gorm:"column:valid_to"`
	Status           string     `gorm:"column:status"`
	Reason           *string    `gorm:"column:reason"`
	ActiveMerchantID *string    `gorm:"column:active_merchant_id;->"`
	ActiveCityID     *string    `gorm:"column:active_city_id;->"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (MerchantAgentBinding) TableName() string { return "merchant_agent_binding" }

// FeatureFlag 是功能开关表映射。
type FeatureFlag struct {
	ID            string    `gorm:"column:id;primaryKey"`
	ScopeType     string    `gorm:"column:scope_type"`
	ScopeID       string    `gorm:"column:scope_id"`
	FeatureKey    string    `gorm:"column:feature_key"`
	Enabled       bool      `gorm:"column:enabled"`
	Killed        bool      `gorm:"column:killed"`
	ConfigJSON    []byte    `gorm:"column:config_json"`
	ConfigVersion int       `gorm:"column:config_version"`
	UpdatedBy     *string   `gorm:"column:updated_by"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (FeatureFlag) TableName() string { return "feature_flag" }

// FeatureFlagHistory 是功能开关变更历史表映射。
type FeatureFlagHistory struct {
	ID            string    `gorm:"column:id;primaryKey"`
	FlagID        string    `gorm:"column:flag_id"`
	ScopeType     string    `gorm:"column:scope_type"`
	ScopeID       string    `gorm:"column:scope_id"`
	FeatureKey    string    `gorm:"column:feature_key"`
	Action        string    `gorm:"column:action"`
	BeforeJSON    []byte    `gorm:"column:before_json"`
	AfterJSON     []byte    `gorm:"column:after_json"`
	ConfigVersion int       `gorm:"column:config_version"`
	ActorID       *string   `gorm:"column:actor_id"`
	Reason        *string   `gorm:"column:reason"`
	CreatedAt     time.Time `gorm:"column:created_at"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (FeatureFlagHistory) TableName() string { return "feature_flag_history" }

// PilotWhitelist 是试点白名单表映射。
type PilotWhitelist struct {
	ID        string     `gorm:"column:id;primaryKey"`
	ScopeType string     `gorm:"column:scope_type"`
	ScopeID   string     `gorm:"column:scope_id"`
	Status    string     `gorm:"column:status"`
	Enabled   bool       `gorm:"column:enabled"`
	ExpiresAt *time.Time `gorm:"column:expires_at"`
	Note      *string    `gorm:"column:note"`
	AddedBy   *string    `gorm:"column:added_by"`
	CreatedAt time.Time  `gorm:"column:created_at"`
	UpdatedAt time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (PilotWhitelist) TableName() string { return "pilot_whitelist" }

// AuditLogRow 是 audit_log 的只读查询映射（写入统一走 platform/audit.Record）。
type AuditLogRow struct {
	ID         string    `gorm:"column:id;primaryKey"`
	ActorID    *string   `gorm:"column:actor_id"`
	ActorType  string    `gorm:"column:actor_type"`
	ActorRole  *string   `gorm:"column:actor_role"`
	ScopeType  *string   `gorm:"column:scope_type"`
	ScopeID    *string   `gorm:"column:scope_id"`
	Action     string    `gorm:"column:action"`
	TargetType *string   `gorm:"column:target_type"`
	TargetID   *string   `gorm:"column:target_id"`
	BeforeJSON []byte    `gorm:"column:before_json"`
	AfterJSON  []byte    `gorm:"column:after_json"`
	RequestID  *string   `gorm:"column:request_id"`
	IP         *string   `gorm:"column:ip"`
	CreatedAt  time.Time `gorm:"column:created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (AuditLogRow) TableName() string { return "audit_log" }
