// Package social 内容与共创领域：content_post、media_asset、co_creation_idea、idea_vote、
// idea_comment、review、reaction、moderation_case、share_event、event_log。
//
// 依据：架构 v0.1 §4.4 / §2.2 C 组 / §8.1 与 I74-89 已确认口径。
package social

import "time"

// ---- 常量：媒体 ----

const (
	MediaKindImage = "image"
	MediaKindVideo = "video"

	MediaStatusUploading = "uploading"
	MediaStatusReady     = "ready"
	MediaStatusRejected  = "rejected"
	MediaStatusDeleted   = "deleted"

	MediaModerationPending  = "pending"
	MediaModerationApproved = "approved"
	MediaModerationRejected = "rejected"
)

// 上传限制（字节）。
const (
	MaxImageBytes = 10 << 20  // 10 MiB
	MaxVideoBytes = 100 << 20 // 100 MiB
)

// ---- 常量：内容 ----

const (
	ContentTypeAnnouncement = "announcement"
	ContentTypeDishStory    = "dish_story"
	ContentTypeEvent        = "event"
	ContentTypeNote         = "note"
	ContentTypeVideo        = "video"

	ContentReviewDraft    = "draft"
	ContentReviewPending  = "pending"
	ContentReviewApproved = "approved"
	ContentReviewRejected = "rejected"
	ContentReviewHidden   = "hidden"

	ContentContextMerchantFeed = "merchant_feed"
	ContentContextCityPool     = "city_pool"
)

// ---- 常量：审核工单 ----

const (
	ModerationTargetContentPost      = "content_post"
	ModerationTargetReview           = "review"
	ModerationTargetComment          = "comment"
	ModerationTargetIdea             = "idea"
	ModerationTargetMedia            = "media"
	ModerationTargetDistributionTask = "distribution_task"
	ModerationTargetUserReport       = "user_report"
	ModerationTargetMerchant         = "merchant"

	ModerationSourceUserReport = "user_report"
	ModerationSourceAuto       = "auto"
	ModerationSourceModeration = "moderation"

	ModerationStatusOpen     = "open"
	ModerationStatusUpheld   = "upheld"
	ModerationStatusRejected = "rejected"
	ModerationStatusAppealed = "appealed"
	ModerationStatusResolved = "resolved"

	ResolutionUphold  = "uphold"
	ResolutionReject  = "reject"
	ResolutionHide    = "hide"
	ResolutionRestore = "restore"
)

// ---- 常量：共创 ----

const (
	IdeaStatusSubmitted   = "submitted"
	IdeaStatusUnderReview = "under_review"
	IdeaStatusAccepted    = "accepted"
	IdeaStatusRejected    = "rejected"
	IdeaStatusTrial       = "trial"
	IdeaStatusLaunched    = "launched"
	IdeaStatusArchived    = "archived"
)

// ---- 常量：评价 ----

const (
	ReviewStatusPublished = "published"
	ReviewStatusPending   = "pending"
	ReviewStatusHidden    = "hidden"
)

// ---- 常量：反应 ----

const (
	ReactionTargetContentPost = "content_post"
	ReactionTargetReview      = "review"
	ReactionTargetIdea        = "idea"
	ReactionTargetDish        = "dish"

	ReactionTypeLike   = "like"
	ReactionTypeUseful = "useful"
	ReactionTypeHelp   = "helpful"
)

// ---- 常量：分享 ----

const (
	ShareEventCardView    = "share_card_view"
	ShareEventLanding     = "landing"
	ShareEventClick       = "click"
	ShareEventShareCreate = "share_created"
	ShareEventConvert     = "convert"

	ShareSourceCard = "share_card"
)

// ---- 表映射 ----

// MediaAssetRow 是 media_asset 表映射。
type MediaAssetRow struct {
	ID               string    `gorm:"column:id"`
	OwnerUserID      string    `gorm:"column:owner_user_id"`
	MerchantID       *string   `gorm:"column:merchant_id"`
	CityID           *string   `gorm:"column:city_id"`
	SessionID        *string   `gorm:"column:session_id"`
	Kind             string    `gorm:"column:kind"`
	StorageKey       string    `gorm:"column:storage_key"`
	Mime             string    `gorm:"column:mime"`
	SizeBytes        int64     `gorm:"column:size_bytes"`
	SHA256           *string   `gorm:"column:sha256"`
	Width            *int      `gorm:"column:width"`
	Height           *int      `gorm:"column:height"`
	Status           string    `gorm:"column:status"`
	ModerationStatus string    `gorm:"column:moderation_status"`
	CreatedAt        time.Time `gorm:"column:created_at"`
	UpdatedAt        time.Time `gorm:"column:updated_at"`
}

// ContentPostRow 是 content_post 表映射。
type ContentPostRow struct {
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

// ModerationCaseRow 是 moderation_case 表映射。
type ModerationCaseRow struct {
	ID               string     `gorm:"column:id"`
	TargetType       string     `gorm:"column:target_type"`
	TargetID         string     `gorm:"column:target_id"`
	MerchantID       *string    `gorm:"column:merchant_id"`
	CityID           *string    `gorm:"column:city_id"`
	ReporterID       *string    `gorm:"column:reporter_id"`
	ReportReason     *string    `gorm:"column:report_reason"`
	EvidenceURLsJSON []byte     `gorm:"column:evidence_urls_json"`
	Source           string     `gorm:"column:source"`
	Status           string     `gorm:"column:status"`
	Resolution       *string    `gorm:"column:resolution"`
	HandlingNote     *string    `gorm:"column:handling_note"`
	HandledBy        *string    `gorm:"column:handled_by"`
	AppealOf         *string    `gorm:"column:appeal_of"`
	AppellantID      *string    `gorm:"column:appellant_id"`
	CreatedAt        time.Time  `gorm:"column:created_at"`
	ResolvedAt       *time.Time `gorm:"column:resolved_at"`
	UpdatedAt        time.Time  `gorm:"column:updated_at"`
}

// CoCreationIdeaRow 是 co_creation_idea 表映射。
type CoCreationIdeaRow struct {
	ID                      string     `gorm:"column:id"`
	MerchantID              string     `gorm:"column:merchant_id"`
	CityID                  string     `gorm:"column:city_id"`
	UserID                  string     `gorm:"column:user_id"`
	Title                   string     `gorm:"column:title"`
	Description             string     `gorm:"column:description"`
	Status                  string     `gorm:"column:status"`
	ReplyBody               *string    `gorm:"column:reply_body"`
	RepliedBy               *string    `gorm:"column:replied_by"`
	RepliedAt               *time.Time `gorm:"column:replied_at"`
	AcceptedAt              *time.Time `gorm:"column:accepted_at"`
	TrialNote               *string    `gorm:"column:trial_note"`
	DishID                  *string    `gorm:"column:dish_id"`
	NamingProposal          *string    `gorm:"column:naming_proposal"`
	NamingConsentRecordJSON []byte     `gorm:"column:naming_consent_record_json"`
	ProgressUpdatesJSON     []byte     `gorm:"column:progress_updates_json"`
	VoteCount               int        `gorm:"column:vote_count"`
	CreatedAt               time.Time  `gorm:"column:created_at"`
	UpdatedAt               time.Time  `gorm:"column:updated_at"`
}

// IdeaVoteRow 是 idea_vote 表映射。
type IdeaVoteRow struct {
	ID        string    `gorm:"column:id"`
	IdeaID    string    `gorm:"column:idea_id"`
	UserID    string    `gorm:"column:user_id"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

// IdeaCommentRow 是 idea_comment 表映射。
type IdeaCommentRow struct {
	ID        string    `gorm:"column:id"`
	IdeaID    string    `gorm:"column:idea_id"`
	UserID    string    `gorm:"column:user_id"`
	ParentID  *string   `gorm:"column:parent_id"`
	Content   string    `gorm:"column:content"`
	CreatedAt time.Time `gorm:"column:created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
}

// ReviewRow 是 review 表映射。
type ReviewRow struct {
	ID           string     `gorm:"column:id"`
	BookingID    string     `gorm:"column:booking_id"`
	MerchantID   string     `gorm:"column:merchant_id"`
	UserID       string     `gorm:"column:user_id"`
	Rating       int        `gorm:"column:rating"`
	Body         *string    `gorm:"column:body"`
	MediaIDsJSON []byte     `gorm:"column:media_ids_json"`
	Status       string     `gorm:"column:status"`
	ReplyBody    *string    `gorm:"column:reply_body"`
	RepliedBy    *string    `gorm:"column:replied_by"`
	RepliedAt    *time.Time `gorm:"column:replied_at"`
	CreatedAt    time.Time  `gorm:"column:created_at"`
	UpdatedAt    time.Time  `gorm:"column:updated_at"`
}

// ReactionRow 是 reaction 表映射。
type ReactionRow struct {
	ID         string    `gorm:"column:id"`
	TargetType string    `gorm:"column:target_type"`
	TargetID   string    `gorm:"column:target_id"`
	MerchantID string    `gorm:"column:merchant_id"`
	UserID     string    `gorm:"column:user_id"`
	Type       string    `gorm:"column:type"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

// ShareEventRow 是 share_event 表映射。
type ShareEventRow struct {
	ID         string    `gorm:"column:id"`
	PlatformID *string   `gorm:"column:platform_id"`
	CityID     *string   `gorm:"column:city_id"`
	MerchantID *string   `gorm:"column:merchant_id"`
	ChannelID  *string   `gorm:"column:channel_id"`
	SessionID  *string   `gorm:"column:session_id"`
	UserRef    string    `gorm:"column:user_ref"`
	Source     string    `gorm:"column:source"`
	EventType  string    `gorm:"column:event_type"`
	ShareToken *string   `gorm:"column:share_token"`
	TargetType *string   `gorm:"column:target_type"`
	TargetID   *string   `gorm:"column:target_id"`
	OccurredAt time.Time `gorm:"column:occurred_at"`
	DedupKey   string    `gorm:"column:dedup_key"`
	CreatedAt  time.Time `gorm:"column:created_at"`
}

// EventLogRow 是 event_log 写入行（T11 共享事件日志）。
type EventLogRow struct {
	ID             string
	PlatformID     *string
	CityID         *string
	MerchantID     *string
	ChannelID      *string
	SessionID      *string
	UserRef        *string
	Source         string
	EventType      string
	PropertiesJSON []byte
	OccurredAt     time.Time
	DedupKey       *string
	CreatedAt      time.Time
}

// IdeaWithMeta 是共创提议及其聚合信息（投票/评论/当前用户是否已投票）。
type IdeaWithMeta struct {
	Idea         CoCreationIdeaRow
	CommentCount int
	VotedByMe    bool
}

// ReactionResultData 是反应结果（服务层）。
type ReactionResultData struct {
	TargetID string
	Type     string
	Count    int
	Reacted  bool
}

// ShareCardData 是分享卡生成结果（服务层）。
type ShareCardData struct {
	Token      string
	ExpiresAt  time.Time
	LandingURL string
	ImageURL   string
	MerchantID string
	SessionID  *string
	ContentID  *string
	DishID     *string
}

// ShareResolveData 是分享 token 解析结果（服务层）。
type ShareResolveData struct {
	Valid       bool
	MerchantID  string
	SessionID   string
	ContentID   string
	SharerRef   string
	Channel     string
	Source      string
	Attribution map[string]any
}
