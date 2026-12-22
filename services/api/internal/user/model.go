package user

import "time"

// 表映射（架构 §2.2 A 组；数据库使用单数表名，因此每个模型必须显式实现 TableName）。
// 时间列统一为 UTC DATETIME(3)，由服务层显式写入 created_at/updated_at。
// 本包只映射 user/user_identity/merchant_customer/auth_session/role_grant 五张身份域表；
// 组织域表（platform/city/merchant/agent/...）由 internal/org 负责，本包仅以只读投影 MerchantRef
// 及存在性查询做跨模块引用校验（不建立对 org 的代码依赖，避免循环依赖）。

// User 是用户表映射（全局统一账号，不含任何商户归属列）。
type User struct {
	ID          string    `gorm:"column:id;primaryKey"`
	Status      string    `gorm:"column:status"`
	DisplayName *string   `gorm:"column:display_name"`
	Nickname    *string   `gorm:"column:nickname"`
	Phone       *string   `gorm:"column:phone"`
	AvatarURL   *string   `gorm:"column:avatar_url"`
	CreatedAt   time.Time `gorm:"column:created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (User) TableName() string { return "user" }

// UserIdentity 是用户身份表映射（(provider, app_id, external_subject) 全局唯一）。
type UserIdentity struct {
	ID              string    `gorm:"column:id;primaryKey"`
	UserID          string    `gorm:"column:user_id"`
	Provider        string    `gorm:"column:provider"`
	AppID           string    `gorm:"column:app_id"`
	ExternalSubject string    `gorm:"column:external_subject"`
	UnionID         *string   `gorm:"column:union_id"`
	CredentialJSON  []byte    `gorm:"column:credential_json"`
	CreatedAt       time.Time `gorm:"column:created_at"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (UserIdentity) TableName() string { return "user_identity" }

// MerchantCustomer 是商户-顾客关系表映射（UNIQUE(merchant_id, user_id)，user 不唯一）。
type MerchantCustomer struct {
	ID              string     `gorm:"column:id;primaryKey"`
	MerchantID      string     `gorm:"column:merchant_id"`
	UserID          string     `gorm:"column:user_id"`
	FollowStatus    string     `gorm:"column:follow_status"`
	FirstSeenAt     time.Time  `gorm:"column:first_seen_at"`
	LastOrderAt     *time.Time `gorm:"column:last_order_at"`
	SourceChannelID *string    `gorm:"column:source_channel_id"`
	Remark          *string    `gorm:"column:remark"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (MerchantCustomer) TableName() string { return "merchant_customer" }

// AuthSession 是认证会话表映射（仅存令牌 SHA-256 十六进制摘要，不存明文）。
type AuthSession struct {
	ID         string     `gorm:"column:id;primaryKey"`
	UserID     string     `gorm:"column:user_id"`
	TokenHash  string     `gorm:"column:token_hash"`
	ClientType string     `gorm:"column:client_type"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	RevokedAt  *time.Time `gorm:"column:revoked_at"`
	LastSeenAt *time.Time `gorm:"column:last_seen_at"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
	UpdatedAt  time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (AuthSession) TableName() string { return "auth_session" }

// RoleGrant 是角色授权表映射。
// ActiveKey 为数据库生成列（仅 status='active' 时非 NULL = user:role:scope_type:scope_id），只读。
type RoleGrant struct {
	ID              string     `gorm:"column:id;primaryKey"`
	UserID          string     `gorm:"column:user_id"`
	Role            string     `gorm:"column:role"`
	ScopeType       string     `gorm:"column:scope_type"`
	ScopeID         string     `gorm:"column:scope_id"`
	Status          string     `gorm:"column:status"`
	PermissionsJSON []byte     `gorm:"column:permissions_json"`
	Reason          *string    `gorm:"column:reason"`
	GrantedBy       *string    `gorm:"column:granted_by"`
	GrantedAt       time.Time  `gorm:"column:granted_at"`
	RevokedAt       *time.Time `gorm:"column:revoked_at"`
	RevokedBy       *string    `gorm:"column:revoked_by"`
	RevokeReason    *string    `gorm:"column:revoke_reason"`
	ActiveKey       *string    `gorm:"column:active_key;->"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
}

// TableName 返回数据库表名。
func (RoleGrant) TableName() string { return "role_grant" }

// MerchantRef 是 merchant 表的只读投影：用于商户资料维护、关注列表与 /v1/auth/me 的商户上下文。
type MerchantRef struct {
	ID          string    `gorm:"column:id;primaryKey"`
	PlatformID  string    `gorm:"column:platform_id"`
	CityID      string    `gorm:"column:city_id"`
	OwnerUserID *string   `gorm:"column:owner_user_id"`
	Name        string    `gorm:"column:name"`
	Category    *string   `gorm:"column:category"`
	Description *string   `gorm:"column:description"`
	Address     *string   `gorm:"column:address"`
	Lat         *float64  `gorm:"column:lat"`
	Lng         *float64  `gorm:"column:lng"`
	Phone       *string   `gorm:"column:phone"`
	AgentID     *string   `gorm:"column:agent_id"`
	Status      string    `gorm:"column:status"`
	CreatedAt   time.Time `gorm:"column:created_at"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

// TableName 返回数据库表名（只读引用 org 域的 merchant 表）。
func (MerchantRef) TableName() string { return "merchant" }
