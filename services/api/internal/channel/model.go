package channel

import "time"

// ---- 常量：渠道归属 ----

const (
	OwnerTypePlatform = "platform"
	OwnerTypeCity     = "city"
	OwnerTypeMerchant = "merchant"

	// API owner_type（city 在 DB 中统一存 owner_type='city'，API 层区分 city_operator/city_agent）。
	APIOwnerPlatform     = "platform"
	APIOwnerCityOperator = "city_operator"
	APIOwnerCityAgent    = "city_agent"
	APIOwnerMerchant     = "merchant"
)

// ---- 常量：渠道账号状态 ----

const (
	AuthStatusUnauthorized = "unauthorized"
	AuthStatusPending      = "pending"
	AuthStatusAuthorized   = "authorized"
	AuthStatusExpired      = "expired"
	AuthStatusRevoked      = "revoked"

	AccountStatusPendingAuth = "pending_auth"
	AccountStatusActive      = "active"
	AccountStatusRevoked     = "revoked"
	AccountStatusExpired     = "expired"
)

// ---- 常量：渠道状态 ----

const (
	ChannelStatusActive   = "active"
	ChannelStatusInactive = "inactive"
	ChannelStatusDisabled = "disabled"
)

// ---- 常量：内容授权 ----

const (
	LicenseStatusActive  = "active"
	LicenseStatusExpired = "expired"
	LicenseStatusRevoked = "revoked"

	LicenseScopeCityPool            = "city_pool"
	LicenseScopeChannelDistribution = "channel_distribution"
	LicenseScopeInternal            = "internal"

	LicenseeTypePlatform     = "platform"
	LicenseeTypeCityOperator = "city_operator"
	LicenseeTypeCityAgent    = "city_agent"
	LicenseeTypeMerchant     = "merchant"

	LicensorTypeMerchant = "merchant"
	LicensorTypeUser     = "user"
)

// ---- 常量：分发任务状态机 ----

const (
	TaskStatusDraft         = "draft"
	TaskStatusPendingReview = "pending_review"
	TaskStatusApproved      = "approved"
	TaskStatusRejected      = "rejected"
	TaskStatusReady         = "ready"
	TaskStatusPublished     = "published"
	TaskStatusFailed        = "failed"
	TaskStatusWithdrawn     = "withdrawn"

	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalRejected = "rejected"

	TaskTypeDistributionPublish = "distribution_publish"

	// DistributionAttributionTTL 是分发归因令牌有效期（30 天）。
	DistributionAttributionTTL = 30 * 24 * time.Hour
	// ShareCardTTL 是通用分享卡令牌有效期（7 天，与 T11 一致）。
	ShareCardTTL = 7 * 24 * time.Hour
)

// ---- 表映射 ----

// ChannelRow 是 channel 表映射。
type ChannelRow struct {
	ID               string    `gorm:"column:id"`
	Provider         string    `gorm:"column:provider"`
	Name             string    `gorm:"column:name"`
	CapabilitiesJSON []byte    `gorm:"column:capabilities_json"`
	Status           string    `gorm:"column:status"`
	IsExternal       bool      `gorm:"column:is_external"`
	CreatedAt        time.Time `gorm:"column:created_at"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
}

// ChannelAccountRow 是 channel_account 表映射。
type ChannelAccountRow struct {
	ID                 string     `gorm:"column:id"`
	OwnerType          string     `gorm:"column:owner_type"`
	OwnerID            string     `gorm:"column:owner_id"`
	ChannelID          string     `gorm:"column:channel_id"`
	DisplayName        string     `gorm:"column:display_name"`
	ExternalID         string     `gorm:"column:external_id"`
	AuthStatus         string     `gorm:"column:auth_status"`
	CredentialRef      *string    `gorm:"column:credential_ref"`
	CredentialMetaJSON []byte     `gorm:"column:credential_meta_json"`
	Status             string     `gorm:"column:status"`
	CreatedBy          *string    `gorm:"column:created_by"`
	AuthorizedAt       *time.Time `gorm:"column:authorized_at"`
	RevokedAt          *time.Time `gorm:"column:revoked_at"`
	CreatedAt          time.Time  `gorm:"column:created_at"`
	UpdatedAt          time.Time  `gorm:"column:updated_at"`
	// 以下为联表查询投影字段（非表列）。
	ChannelCode string `gorm:"column:channel_code"`
	ChannelName string `gorm:"column:channel_name"`
}

// ContentLicenseRow 是 content_license 表映射（含 content_post 联表投影）。
type ContentLicenseRow struct {
	ID               string     `gorm:"column:id"`
	ContentID        string     `gorm:"column:content_id"`
	LicensorType     string     `gorm:"column:licensor_type"`
	LicensorID       string     `gorm:"column:licensor_id"`
	LicenseeType     string     `gorm:"column:licensee_type"`
	LicenseeID       string     `gorm:"column:licensee_id"`
	AllowedScopeJSON []byte     `gorm:"column:allowed_scope_json"`
	Status           string     `gorm:"column:status"`
	ExpiresAt        *time.Time `gorm:"column:expires_at"`
	RevokedAt        *time.Time `gorm:"column:revoked_at"`
	CreatedBy        *string    `gorm:"column:created_by"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
	// 联表投影字段。
	ContentMerchantID string `gorm:"column:content_merchant_id"`
}

// DistributionTaskRow 是 distribution_task 表映射。
type DistributionTaskRow struct {
	ID              string     `gorm:"column:id"`
	ContentID       string     `gorm:"column:content_id"`
	LicenseID       string     `gorm:"column:license_id"`
	AccountID       string     `gorm:"column:account_id"`
	ChannelID       string     `gorm:"column:channel_id"`
	OwnerType       string     `gorm:"column:owner_type"`
	OwnerID         string     `gorm:"column:owner_id"`
	CityID          *string    `gorm:"column:city_id"`
	MerchantID      *string    `gorm:"column:merchant_id"`
	Title           string     `gorm:"column:title"`
	Body            *string    `gorm:"column:body"`
	MediaIDsJSON    []byte     `gorm:"column:media_ids_json"`
	Status          string     `gorm:"column:status"`
	ApprovalStatus  string     `gorm:"column:approval_status"`
	ApprovedBy      *string    `gorm:"column:approved_by"`
	ApprovedAt      *time.Time `gorm:"column:approved_at"`
	RejectReason    *string    `gorm:"column:reject_reason"`
	PublishRef      *string    `gorm:"column:publish_ref"`
	PublishURL      *string    `gorm:"column:publish_url"`
	ResultJSON      []byte     `gorm:"column:result_json"`
	AttributionJSON []byte     `gorm:"column:attribution_json"`
	ScheduledAt     *time.Time `gorm:"column:scheduled_at"`
	PublishedAt     *time.Time `gorm:"column:published_at"`
	ErrorMessage    *string    `gorm:"column:error_message"`
	RetryCount      int        `gorm:"column:retry_count"`
	IdempotencyKey  *string    `gorm:"column:idempotency_key"`
	SubmittedBy     *string    `gorm:"column:submitted_by"`
	CreatedBy       *string    `gorm:"column:created_by"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	UpdatedAt       time.Time  `gorm:"column:updated_at"`
	// 联表投影字段。
	ChannelCode string `gorm:"column:channel_code"`
}

// ContentRow 是 content_post 投影（内容池与分发任务校验使用）。
type ContentRow struct {
	ID           string     `gorm:"column:id"`
	MerchantID   string     `gorm:"column:merchant_id"`
	CityID       *string    `gorm:"column:city_id"`
	SessionID    *string    `gorm:"column:session_id"`
	AuthorID     string     `gorm:"column:author_id"`
	Type         string     `gorm:"column:type"`
	Title        string     `gorm:"column:title"`
	Body         *string    `gorm:"column:body"`
	MediaIDsJSON []byte     `gorm:"column:media_ids_json"`
	TagsJSON     []byte     `gorm:"column:tags_json"`
	ReviewStatus string     `gorm:"column:review_status"`
	Context      string     `gorm:"column:context"`
	Pinned       bool       `gorm:"column:pinned"`
	LikeCount    int        `gorm:"column:like_count"`
	PublishedAt  *time.Time `gorm:"column:published_at"`
	DeletedAt    *time.Time `gorm:"column:deleted_at"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	UpdatedAt    time.Time  `gorm:"column:updated_at"`
}

// MerchantRow 是 merchant 投影。
type MerchantRow struct {
	ID         string `gorm:"column:id"`
	PlatformID string `gorm:"column:platform_id"`
	CityID     string `gorm:"column:city_id"`
	Name       string `gorm:"column:name"`
	Status     string `gorm:"column:status"`
}

// CityRow 是 city 投影。
type CityRow struct {
	ID         string `gorm:"column:id"`
	PlatformID string `gorm:"column:platform_id"`
	Name       string `gorm:"column:name"`
	Status     string `gorm:"column:status"`
}

// DishRow 是 dish 投影（分享卡校验与内容引用）。
type DishRow struct {
	ID         string  `gorm:"column:id"`
	MerchantID string  `gorm:"column:merchant_id"`
	Name       string  `gorm:"column:name"`
	ImageURL   *string `gorm:"column:image_url"`
	Status     string  `gorm:"column:status"`
}

// ShareEventStats 是分发归因的事件聚合结果。
type ShareEventStats struct {
	Views     int        `gorm:"column:views"`
	Clicks    int        `gorm:"column:clicks"`
	Bookings  int        `gorm:"column:bookings"`
	Total     int        `gorm:"column:total"`
	UpdatedAt *time.Time `gorm:"column:last_occurred_at"`
}
