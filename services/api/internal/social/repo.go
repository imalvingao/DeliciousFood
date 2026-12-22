package social

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装内容与社交域的数据库访问；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB { return db.Conn(ctx, r.db) }

func jsonArg(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func nullableStr(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// nilIfEmpty 返回空串对应的 nil 指针，否则返回字符串副本指针。
func nilIfEmpty(s string) *string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

func strPtrOrNil(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

// ---- media_asset ----

const mediaCols = "id, owner_user_id, merchant_id, city_id, session_id, kind, storage_key, mime, size_bytes, sha256, width, height, status, moderation_status, created_at, updated_at"

// CreateMedia 插入媒体资产。
func (r *Repo) CreateMedia(ctx context.Context, m *MediaAssetRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO media_asset (id, owner_user_id, merchant_id, city_id, session_id, kind, storage_key, mime, size_bytes, sha256, width, height, status, moderation_status, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		m.ID, m.OwnerUserID, strPtrOrNil(m.MerchantID), strPtrOrNil(m.CityID), strPtrOrNil(m.SessionID),
		m.Kind, m.StorageKey, m.Mime, m.SizeBytes, strPtrOrNil(m.SHA256), m.Width, m.Height,
		m.Status, m.ModerationStatus, m.CreatedAt, m.UpdatedAt,
	).Error
}

// GetMediaByID 查询媒体资产（不存在返回 nil, nil）。
func (r *Repo) GetMediaByID(ctx context.Context, id string) (*MediaAssetRow, error) {
	var rows []MediaAssetRow
	if err := r.conn(ctx).Raw("SELECT "+mediaCols+" FROM media_asset WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateMedia 更新媒体资产的状态/校验字段。
func (r *Repo) UpdateMedia(ctx context.Context, m *MediaAssetRow) error {
	return r.conn(ctx).Exec(
		"UPDATE media_asset SET status = ?, moderation_status = ?, sha256 = ?, mime = ?, size_bytes = ?, updated_at = ? WHERE id = ?",
		m.Status, m.ModerationStatus, strPtrOrNil(m.SHA256), m.Mime, m.SizeBytes, m.UpdatedAt, m.ID,
	).Error
}

// ---- content_post ----

const contentCols = "id, merchant_id, city_id, session_id, author_id, type, title, body, media_ids_json, tags_json, review_status, context, pinned, like_count, published_at, deleted_at, created_at, updated_at"

// CreateContent 插入内容。
func (r *Repo) CreateContent(ctx context.Context, c *ContentPostRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO content_post (id, merchant_id, city_id, session_id, author_id, type, title, body, media_ids_json, tags_json, review_status, context, pinned, like_count, published_at, deleted_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		c.ID, c.MerchantID, strPtrOrNil(c.CityID), strPtrOrNil(c.SessionID), c.AuthorID, c.Type, c.Title,
		strPtrOrNil(c.Body), jsonArg(c.MediaIDsJSON), jsonArg(c.TagsJSON), c.ReviewStatus, c.Context,
		c.Pinned, c.LikeCount, c.PublishedAt, c.DeletedAt, c.CreatedAt, c.UpdatedAt,
	).Error
}

// GetContentByID 查询内容（含软删除；不存在返回 nil, nil）。
func (r *Repo) GetContentByID(ctx context.Context, id string) (*ContentPostRow, error) {
	var rows []ContentPostRow
	if err := r.conn(ctx).Raw("SELECT "+contentCols+" FROM content_post WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateContent 更新内容字段。
func (r *Repo) UpdateContent(ctx context.Context, c *ContentPostRow) error {
	return r.conn(ctx).Exec(
		"UPDATE content_post SET type = ?, title = ?, body = ?, media_ids_json = ?, tags_json = ?, review_status = ?, published_at = ?, deleted_at = ?, updated_at = ? WHERE id = ?",
		c.Type, c.Title, strPtrOrNil(c.Body), jsonArg(c.MediaIDsJSON), jsonArg(c.TagsJSON), c.ReviewStatus,
		c.PublishedAt, c.DeletedAt, c.UpdatedAt, c.ID,
	).Error
}

// SoftDeleteContent 软删除内容。
func (r *Repo) SoftDeleteContent(ctx context.Context, id string, at time.Time) error {
	return r.conn(ctx).Exec("UPDATE content_post SET deleted_at = ?, updated_at = ? WHERE id = ?", at, at, id).Error
}

// ContentFilter 是内容列表筛选条件。
type ContentFilter struct {
	MerchantID     string
	Type           string
	ReviewStatuses []string
	PublicOnly     bool
	ExcludeDeleted bool
}

// ListContents 分页查询内容。
func (r *Repo) ListContents(ctx context.Context, f ContentFilter, offset, limit int) ([]ContentPostRow, int64, error) {
	where := []string{"1 = 1"}
	args := []any{}
	if f.MerchantID != "" {
		where = append(where, "merchant_id = ?")
		args = append(args, f.MerchantID)
	}
	if f.Type != "" {
		where = append(where, "type = ?")
		args = append(args, f.Type)
	}
	if len(f.ReviewStatuses) > 0 {
		ph := make([]string, len(f.ReviewStatuses))
		for i, s := range f.ReviewStatuses {
			ph[i] = "?"
			args = append(args, s)
		}
		where = append(where, "review_status IN ("+strings.Join(ph, ",")+")")
	}
	if f.PublicOnly {
		where = append(where, "review_status = ?")
		args = append(args, ContentReviewApproved)
		where = append(where, "deleted_at IS NULL")
	} else if f.ExcludeDeleted {
		where = append(where, "deleted_at IS NULL")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM content_post WHERE "+cond, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ContentPostRow
	q := "SELECT " + contentCols + " FROM content_post WHERE " + cond + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	qargs := append(append([]any{}, args...), limit, offset)
	if err := r.conn(ctx).Raw(q, qargs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CountShareEventsByTarget 统计内容对象的分享/浏览事件数。
func (r *Repo) CountShareEventsByTarget(ctx context.Context, targetType string, targetIDs []string, eventTypes []string) (map[string]int, error) {
	out := map[string]int{}
	if len(targetIDs) == 0 || len(eventTypes) == 0 {
		return out, nil
	}
	ph1 := make([]string, len(targetIDs))
	args := []any{targetType}
	for i, id := range targetIDs {
		ph1[i] = "?"
		args = append(args, id)
	}
	ph2 := make([]string, len(eventTypes))
	for i, et := range eventTypes {
		ph2[i] = "?"
		args = append(args, et)
	}
	type row struct {
		TargetID string `gorm:"column:target_id"`
		Cnt      int    `gorm:"column:cnt"`
	}
	var rows []row
	q := "SELECT target_id, COUNT(*) AS cnt FROM share_event WHERE target_type = ? AND target_id IN (" + strings.Join(ph1, ",") + ") AND event_type IN (" + strings.Join(ph2, ",") + ") GROUP BY target_id"
	if err := r.conn(ctx).Raw(q, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		out[x.TargetID] = x.Cnt
	}
	return out, nil
}

// ---- moderation_case ----

const moderationCols = "id, target_type, target_id, merchant_id, city_id, reporter_id, report_reason, evidence_urls_json, source, status, resolution, handling_note, handled_by, appeal_of, appellant_id, created_at, resolved_at, updated_at"

// CreateModerationCase 插入审核工单。
func (r *Repo) CreateModerationCase(ctx context.Context, m *ModerationCaseRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO moderation_case (id, target_type, target_id, merchant_id, city_id, reporter_id, report_reason, evidence_urls_json, source, status, resolution, handling_note, handled_by, appeal_of, appellant_id, created_at, resolved_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		m.ID, m.TargetType, m.TargetID, strPtrOrNil(m.MerchantID), strPtrOrNil(m.CityID), strPtrOrNil(m.ReporterID),
		strPtrOrNil(m.ReportReason), jsonArg(m.EvidenceURLsJSON), m.Source, m.Status, strPtrOrNil(m.Resolution),
		strPtrOrNil(m.HandlingNote), strPtrOrNil(m.HandledBy), strPtrOrNil(m.AppealOf), strPtrOrNil(m.AppellantID),
		m.CreatedAt, m.ResolvedAt, m.UpdatedAt,
	).Error
}

// GetModerationCaseByID 查询审核工单（不存在返回 nil, nil）。
func (r *Repo) GetModerationCaseByID(ctx context.Context, id string) (*ModerationCaseRow, error) {
	var rows []ModerationCaseRow
	if err := r.conn(ctx).Raw("SELECT "+moderationCols+" FROM moderation_case WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateModerationCase 更新审核工单的处理状态。
func (r *Repo) UpdateModerationCase(ctx context.Context, m *ModerationCaseRow) error {
	return r.conn(ctx).Exec(
		"UPDATE moderation_case SET status = ?, resolution = ?, handling_note = ?, handled_by = ?, resolved_at = ?, updated_at = ? WHERE id = ?",
		m.Status, strPtrOrNil(m.Resolution), strPtrOrNil(m.HandlingNote), strPtrOrNil(m.HandledBy), m.ResolvedAt, m.UpdatedAt, m.ID,
	).Error
}

// ModerationFilter 是审核工单列表筛选条件。
type ModerationFilter struct {
	UserID        string // 匹配 reporter_id 或 appellant_id
	Statuses      []string
	TargetType    string
	ExcludeAppeal bool
}

// ListModerationCases 分页查询审核工单。
func (r *Repo) ListModerationCases(ctx context.Context, f ModerationFilter, offset, limit int) ([]ModerationCaseRow, int64, error) {
	where := []string{"1 = 1"}
	args := []any{}
	if f.UserID != "" {
		where = append(where, "(reporter_id = ? OR appellant_id = ?)")
		args = append(args, f.UserID, f.UserID)
	}
	if len(f.Statuses) > 0 {
		ph := make([]string, len(f.Statuses))
		for i, s := range f.Statuses {
			ph[i] = "?"
			args = append(args, s)
		}
		where = append(where, "status IN ("+strings.Join(ph, ",")+")")
	}
	if f.TargetType != "" {
		where = append(where, "target_type = ?")
		args = append(args, f.TargetType)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM moderation_case WHERE "+cond, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ModerationCaseRow
	q := "SELECT " + moderationCols + " FROM moderation_case WHERE " + cond + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	qargs := append(append([]any{}, args...), limit, offset)
	if err := r.conn(ctx).Raw(q, qargs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// FindLatestAppealCase 查询针对原工单的最新申诉工单。
func (r *Repo) FindLatestAppealCase(ctx context.Context, originalID string) (*ModerationCaseRow, error) {
	var rows []ModerationCaseRow
	if err := r.conn(ctx).Raw("SELECT "+moderationCols+" FROM moderation_case WHERE appeal_of = ? ORDER BY created_at DESC, id DESC LIMIT 1", originalID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ---- co_creation_idea ----

const ideaCols = "id, merchant_id, city_id, user_id, title, description, status, reply_body, replied_by, replied_at, accepted_at, trial_note, dish_id, naming_proposal, naming_consent_record_json, progress_updates_json, vote_count, created_at, updated_at"

// CreateIdea 插入共创提议。
func (r *Repo) CreateIdea(ctx context.Context, i *CoCreationIdeaRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO co_creation_idea (id, merchant_id, city_id, user_id, title, description, status, reply_body, replied_by, replied_at, accepted_at, trial_note, dish_id, naming_proposal, naming_consent_record_json, progress_updates_json, vote_count, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		i.ID, i.MerchantID, i.CityID, i.UserID, i.Title, i.Description, i.Status, strPtrOrNil(i.ReplyBody),
		strPtrOrNil(i.RepliedBy), i.RepliedAt, i.AcceptedAt, strPtrOrNil(i.TrialNote), strPtrOrNil(i.DishID),
		strPtrOrNil(i.NamingProposal), jsonArg(i.NamingConsentRecordJSON), jsonArg(i.ProgressUpdatesJSON),
		i.VoteCount, i.CreatedAt, i.UpdatedAt,
	).Error
}

// GetIdeaByID 查询共创提议（不存在返回 nil, nil）。
func (r *Repo) GetIdeaByID(ctx context.Context, id string) (*CoCreationIdeaRow, error) {
	var rows []CoCreationIdeaRow
	if err := r.conn(ctx).Raw("SELECT "+ideaCols+" FROM co_creation_idea WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateIdea 更新共创提议全量业务字段（不含 vote_count 原子计数）。
func (r *Repo) UpdateIdea(ctx context.Context, i *CoCreationIdeaRow) error {
	return r.conn(ctx).Exec(
		"UPDATE co_creation_idea SET status = ?, reply_body = ?, replied_by = ?, replied_at = ?, accepted_at = ?, trial_note = ?, dish_id = ?, naming_proposal = ?, naming_consent_record_json = ?, progress_updates_json = ?, updated_at = ? WHERE id = ?",
		i.Status, strPtrOrNil(i.ReplyBody), strPtrOrNil(i.RepliedBy), i.RepliedAt, i.AcceptedAt, strPtrOrNil(i.TrialNote),
		strPtrOrNil(i.DishID), strPtrOrNil(i.NamingProposal), jsonArg(i.NamingConsentRecordJSON), jsonArg(i.ProgressUpdatesJSON),
		i.UpdatedAt, i.ID,
	).Error
}

// RecomputeIdeaVoteCount 按 idea_vote 重算并写回 vote_count。
func (r *Repo) RecomputeIdeaVoteCount(ctx context.Context, ideaID string) (int, error) {
	var n int
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM idea_vote WHERE idea_id = ?", ideaID).Scan(&n).Error; err != nil {
		return 0, err
	}
	if err := r.conn(ctx).Exec("UPDATE co_creation_idea SET vote_count = ? WHERE id = ?", n, ideaID).Error; err != nil {
		return 0, err
	}
	return n, nil
}

// IdeaFilter 是共创提议列表筛选条件。
type IdeaFilter struct {
	MerchantID string
	Statuses   []string
}

// ListIdeas 分页查询共创提议。
func (r *Repo) ListIdeas(ctx context.Context, f IdeaFilter, offset, limit int) ([]CoCreationIdeaRow, int64, error) {
	where := []string{"1 = 1"}
	args := []any{}
	if f.MerchantID != "" {
		where = append(where, "merchant_id = ?")
		args = append(args, f.MerchantID)
	}
	if len(f.Statuses) > 0 {
		ph := make([]string, len(f.Statuses))
		for i, s := range f.Statuses {
			ph[i] = "?"
			args = append(args, s)
		}
		where = append(where, "status IN ("+strings.Join(ph, ",")+")")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM co_creation_idea WHERE "+cond, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []CoCreationIdeaRow
	q := "SELECT " + ideaCols + " FROM co_creation_idea WHERE " + cond + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	qargs := append(append([]any{}, args...), limit, offset)
	if err := r.conn(ctx).Raw(q, qargs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// InsertIdeaVoteIgnore 幂等写入投票（INSERT IGNORE）；inserted 表示是否新插入。
func (r *Repo) InsertIdeaVoteIgnore(ctx context.Context, id, ideaID, userID string, at time.Time) (bool, error) {
	res := r.conn(ctx).Exec("INSERT IGNORE INTO idea_vote (id, idea_id, user_id, created_at) VALUES (?, ?, ?, ?)", id, ideaID, userID, at)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// DeleteIdeaVote 删除投票；removed 表示是否确有删除。
func (r *Repo) DeleteIdeaVote(ctx context.Context, ideaID, userID string) (bool, error) {
	res := r.conn(ctx).Exec("DELETE FROM idea_vote WHERE idea_id = ? AND user_id = ?", ideaID, userID)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// VotedIdeaIDs 查询用户是否对给定提议投过票。
func (r *Repo) VotedIdeaIDs(ctx context.Context, userID string, ideaIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if userID == "" || len(ideaIDs) == 0 {
		return out, nil
	}
	ph := make([]string, len(ideaIDs))
	args := []any{userID}
	for i, id := range ideaIDs {
		ph[i] = "?"
		args = append(args, id)
	}
	var ids []string
	if err := r.conn(ctx).Raw("SELECT idea_id FROM idea_vote WHERE user_id = ? AND idea_id IN ("+strings.Join(ph, ",")+")", args...).Scan(&ids).Error; err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// CreateIdeaComment 插入提议评论。
func (r *Repo) CreateIdeaComment(ctx context.Context, c *IdeaCommentRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO idea_comment (id, idea_id, user_id, parent_id, content, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		c.ID, c.IdeaID, c.UserID, strPtrOrNil(c.ParentID), c.Content, c.CreatedAt, c.UpdatedAt,
	).Error
}

// GetIdeaCommentByID 查询评论（不存在返回 nil, nil）。
func (r *Repo) GetIdeaCommentByID(ctx context.Context, id string) (*IdeaCommentRow, error) {
	var rows []IdeaCommentRow
	if err := r.conn(ctx).Raw("SELECT id, idea_id, user_id, parent_id, content, created_at, updated_at FROM idea_comment WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// CountIdeaComments 统计给定提议的评论数。
func (r *Repo) CountIdeaComments(ctx context.Context, ideaIDs []string) (map[string]int, error) {
	out := map[string]int{}
	if len(ideaIDs) == 0 {
		return out, nil
	}
	ph := make([]string, len(ideaIDs))
	args := make([]any, len(ideaIDs))
	for i, id := range ideaIDs {
		ph[i] = "?"
		args[i] = id
	}
	type row struct {
		IdeaID string `gorm:"column:idea_id"`
		Cnt    int    `gorm:"column:cnt"`
	}
	var rows []row
	if err := r.conn(ctx).Raw("SELECT idea_id, COUNT(*) AS cnt FROM idea_comment WHERE idea_id IN ("+strings.Join(ph, ",")+") GROUP BY idea_id", args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, x := range rows {
		out[x.IdeaID] = x.Cnt
	}
	return out, nil
}

// ---- review ----

const reviewCols = "id, booking_id, merchant_id, user_id, rating, body, media_ids_json, status, reply_body, replied_by, replied_at, created_at, updated_at"

// CreateReview 插入评价。
func (r *Repo) CreateReview(ctx context.Context, v *ReviewRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO review (id, booking_id, merchant_id, user_id, rating, body, media_ids_json, status, reply_body, replied_by, replied_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		v.ID, v.BookingID, v.MerchantID, v.UserID, v.Rating, strPtrOrNil(v.Body), jsonArg(v.MediaIDsJSON),
		v.Status, strPtrOrNil(v.ReplyBody), strPtrOrNil(v.RepliedBy), v.RepliedAt, v.CreatedAt, v.UpdatedAt,
	).Error
}

// GetReviewByID 查询评价（不存在返回 nil, nil）。
func (r *Repo) GetReviewByID(ctx context.Context, id string) (*ReviewRow, error) {
	var rows []ReviewRow
	if err := r.conn(ctx).Raw("SELECT "+reviewCols+" FROM review WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetReviewByBookingID 按订单查询评价（不存在返回 nil, nil）。
func (r *Repo) GetReviewByBookingID(ctx context.Context, bookingID string) (*ReviewRow, error) {
	var rows []ReviewRow
	if err := r.conn(ctx).Raw("SELECT "+reviewCols+" FROM review WHERE booking_id = ?", bookingID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateReviewReply 写入商户回复。
func (r *Repo) UpdateReviewReply(ctx context.Context, id, reply, by string, at time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE review SET reply_body = ?, replied_by = ?, replied_at = ?, updated_at = ? WHERE id = ?",
		reply, by, at, at, id,
	).Error
}

// UpdateReviewStatus 更新评价状态。
func (r *Repo) UpdateReviewStatus(ctx context.Context, id, status string, at time.Time) error {
	return r.conn(ctx).Exec("UPDATE review SET status = ?, updated_at = ? WHERE id = ?", status, at, id).Error
}

// ListReviews 分页查询商户评价。
func (r *Repo) ListReviews(ctx context.Context, merchantID string, offset, limit int) ([]ReviewRow, int64, error) {
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM review WHERE merchant_id = ?", merchantID).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []ReviewRow
	if err := r.conn(ctx).Raw("SELECT "+reviewCols+" FROM review WHERE merchant_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", merchantID, limit, offset).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- reaction ----

// InsertReactionIgnore 幂等写入反应（INSERT IGNORE）；inserted 表示是否新插入。
func (r *Repo) InsertReactionIgnore(ctx context.Context, x *ReactionRow) (bool, error) {
	res := r.conn(ctx).Exec(
		"INSERT IGNORE INTO reaction (id, target_type, target_id, merchant_id, user_id, type, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		x.ID, x.TargetType, x.TargetID, x.MerchantID, x.UserID, x.Type, x.CreatedAt,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// DeleteReactionsByUser 删除用户对目标的全部反应。
func (r *Repo) DeleteReactionsByUser(ctx context.Context, targetType, targetID, userID string) (int64, error) {
	res := r.conn(ctx).Exec("DELETE FROM reaction WHERE target_type = ? AND target_id = ? AND user_id = ?", targetType, targetID, userID)
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

// CountReactions 统计目标某类型反应数。
func (r *Repo) CountReactions(ctx context.Context, targetType, targetID, typ string) (int, error) {
	var n int
	if typ == "" {
		err := r.conn(ctx).Raw("SELECT COUNT(*) FROM reaction WHERE target_type = ? AND target_id = ?", targetType, targetID).Scan(&n).Error
		return n, err
	}
	err := r.conn(ctx).Raw("SELECT COUNT(*) FROM reaction WHERE target_type = ? AND target_id = ? AND type = ?", targetType, targetID, typ).Scan(&n).Error
	return n, err
}

// RecomputeContentLikeCount 重算 content_post.like_count（type=like）。
func (r *Repo) RecomputeContentLikeCount(ctx context.Context, contentID string, at time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE content_post SET like_count = (SELECT COUNT(*) FROM reaction WHERE target_type = 'content_post' AND target_id = ? AND type = 'like') WHERE id = ?",
		contentID, contentID,
	).Error
}

// ---- share_event / event_log ----

// InsertShareEventIgnore 幂等写入分享事件（dedup_key 唯一）。
func (r *Repo) InsertShareEventIgnore(ctx context.Context, e *ShareEventRow) (bool, error) {
	res := r.conn(ctx).Exec(
		"INSERT IGNORE INTO share_event (id, platform_id, city_id, merchant_id, channel_id, session_id, user_ref, source, event_type, share_token, target_type, target_id, occurred_at, dedup_key, created_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		e.ID, strPtrOrNil(e.PlatformID), strPtrOrNil(e.CityID), strPtrOrNil(e.MerchantID), strPtrOrNil(e.ChannelID),
		strPtrOrNil(e.SessionID), e.UserRef, e.Source, e.EventType, strPtrOrNil(e.ShareToken), strPtrOrNil(e.TargetType),
		strPtrOrNil(e.TargetID), e.OccurredAt, e.DedupKey, e.CreatedAt,
	)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// GetShareEventByDedup 按去重键查询分享事件。
func (r *Repo) GetShareEventByDedup(ctx context.Context, dedup string) (*ShareEventRow, error) {
	var rows []ShareEventRow
	cols := "id, platform_id, city_id, merchant_id, channel_id, session_id, user_ref, source, event_type, share_token, target_type, target_id, occurred_at, dedup_key, created_at"
	if err := r.conn(ctx).Raw("SELECT "+cols+" FROM share_event WHERE dedup_key = ?", dedup).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// InsertEventLogIgnore 幂等写入业务事件日志（dedup_key 唯一）。
func (r *Repo) InsertEventLogIgnore(ctx context.Context, e *EventLogRow) error {
	return r.conn(ctx).Exec(
		"INSERT IGNORE INTO event_log (id, platform_id, city_id, merchant_id, channel_id, session_id, user_ref, source, event_type, properties_json, occurred_at, dedup_key, created_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		e.ID, strPtrOrNil(e.PlatformID), strPtrOrNil(e.CityID), strPtrOrNil(e.MerchantID), strPtrOrNil(e.ChannelID),
		strPtrOrNil(e.SessionID), strPtrOrNil(e.UserRef), e.Source, e.EventType, jsonArg(e.PropertiesJSON), e.OccurredAt,
		strPtrOrNil(e.DedupKey), e.CreatedAt,
	).Error
}

// UserExists 判断用户是否存在。
func (r *Repo) UserExists(ctx context.Context, id string) (bool, error) {
	var n int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM user WHERE id = ?", id).Scan(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}
