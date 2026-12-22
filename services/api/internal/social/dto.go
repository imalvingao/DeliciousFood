package social

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

// ---- 枚举映射 ----

func mapMediaStatusToDTO(status string) httpapi.MediaAssetStatus {
	switch status {
	case MediaStatusReady:
		return httpapi.MediaAssetStatusReady
	case MediaStatusRejected, MediaStatusDeleted:
		return httpapi.MediaAssetStatusFailed
	default:
		return httpapi.MediaAssetStatusPending
	}
}

// mapContentReviewStatusToDTO 将 content_post.review_status 映射为 OpenAPI ReviewStatus。
// draft（草稿）尚未审核，映射为 pending；hidden 映射为 rejected。
func mapContentReviewStatusToDTO(status string) httpapi.ReviewStatus {
	switch status {
	case ContentReviewApproved:
		return httpapi.ReviewStatusApproved
	case ContentReviewRejected, ContentReviewHidden:
		return httpapi.ReviewStatusRejected
	default:
		return httpapi.ReviewStatusPending
	}
}

// mapReviewStatusToDTO 将 review.status 映射为 OpenAPI ReviewStatus。
func mapReviewStatusToDTO(status string) httpapi.ReviewStatus {
	switch status {
	case ReviewStatusPublished:
		return httpapi.ReviewStatusApproved
	case ReviewStatusHidden:
		return httpapi.ReviewStatusRejected
	default:
		return httpapi.ReviewStatusPending
	}
}

// mapModerationStatusToDTO 将 moderation_case.status 映射为 OpenAPI ModerationCaseStatus。
func mapModerationStatusToDTO(status string) httpapi.ModerationCaseStatus {
	switch status {
	case ModerationStatusOpen:
		return httpapi.ModerationCaseStatusOpen
	case ModerationStatusAppealed:
		return httpapi.ModerationCaseStatusAppealed
	default:
		return httpapi.ModerationCaseStatusResolved
	}
}

func mapModerationResolutionToDTO(res *string) *httpapi.ModerationCaseResolution {
	if res == nil || *res == "" {
		return nil
	}
	var v httpapi.ModerationCaseResolution
	switch *res {
	case ResolutionUphold:
		v = httpapi.ModerationCaseResolutionUphold
	case ResolutionHide:
		v = httpapi.ModerationCaseResolutionHide
	case ResolutionRestore:
		v = httpapi.ModerationCaseResolutionRestore
	case ResolutionReject:
		v = httpapi.ModerationCaseResolutionReject
	default:
		return nil
	}
	return &v
}

// mapModerationTargetToDTO 将数据库对象类型映射为 API 举报对象类型。
func mapModerationTargetToDTO(target string) string {
	switch target {
	case ModerationTargetContentPost:
		return "content"
	case ModerationTargetUserReport:
		return "user"
	default:
		return target
	}
}

// mapModerationTargetFromAPI 将 API 举报对象类型映射为数据库对象类型。
func mapModerationTargetFromAPI(target string) (string, bool) {
	switch target {
	case "content", "content_post":
		return "content_post", true
	case "review":
		return "review", true
	case "comment":
		return "comment", true
	case "idea":
		return "idea", true
	case "merchant":
		return "merchant", true
	case "user", "user_report":
		return "user_report", true
	case "media":
		return "media", true
	default:
		return "", false
	}
}

// mapIdeaStatusToDTO 将 co_creation_idea.status 映射为 OpenAPI CoCreationIdeaStatus。
// under_review 映射为 voting。
func mapIdeaStatusToDTO(status string) httpapi.CoCreationIdeaStatus {
	if status == IdeaStatusUnderReview {
		return httpapi.CoCreationIdeaStatusVoting
	}
	return httpapi.CoCreationIdeaStatus(status)
}

// mapIdeaStatusFilter 将查询参数 status（含 voting）转换为 DB 状态。
func mapIdeaStatusFilter(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if s == string(httpapi.CoCreationIdeaStatusVoting) {
		return IdeaStatusUnderReview, true
	}
	switch s {
	case IdeaStatusSubmitted, IdeaStatusAccepted, IdeaStatusRejected, IdeaStatusTrial, IdeaStatusLaunched, IdeaStatusArchived:
		return s, true
	default:
		return "", false
	}
}

func validContentType(t string) bool {
	switch t {
	case ContentTypeAnnouncement, ContentTypeDishStory, ContentTypeEvent, ContentTypeNote, ContentTypeVideo:
		return true
	default:
		return false
	}
}

func validReactionType(t string) bool {
	switch t {
	case "", ReactionTypeLike, ReactionTypeUseful:
		return true
	default:
		return false
	}
}

// normalizeReactionType 归一化反应类型（helpful 兼容映射为 useful）。
func normalizeReactionType(t string) (string, bool) {
	switch strings.TrimSpace(t) {
	case "", ReactionTypeLike:
		return ReactionTypeLike, true
	case ReactionTypeUseful, ReactionTypeHelp:
		return ReactionTypeUseful, true
	default:
		return "", false
	}
}

// ---- JSON 列辅助 ----

func parseStringArray(raw []byte) []string {
	if len(raw) == 0 {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func marshalJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func timePtrIf(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func strCopy(s string) *string { return &s }
func strPtrCopy(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

// ---- DTO 转换 ----

// ContentStats 是内容统计聚合（点赞/分享/浏览）。
type ContentStats struct {
	Likes  int
	Shares int
	Views  int
}

func toMediaDTO(row *MediaAssetRow, publicURL string) httpapi.MediaAsset {
	dto := httpapi.MediaAsset{
		Id:          row.ID,
		MediaType:   httpapi.MediaAssetMediaType(row.Kind),
		Url:         publicURL,
		Status:      mapMediaStatusToDTO(row.Status),
		CreatedAt:   timePtr(row.CreatedAt),
		UpdatedAt:   timePtr(row.UpdatedAt),
		MerchantId:  strPtrCopy(row.MerchantID),
		OwnerUserId: strCopy(row.OwnerUserID),
		MimeType:    strCopy(row.Mime),
		SizeBytes:   intPtr(int(row.SizeBytes)),
		Width:       row.Width,
		Height:      row.Height,
	}
	return dto
}

func intPtr(v int) *int { return &v }

func toContentDTO(row *ContentPostRow, stats ContentStats) httpapi.ContentPost {
	dto := httpapi.ContentPost{
		Id:           row.ID,
		MerchantId:   row.MerchantID,
		AuthorUserId: row.AuthorID,
		Type:         httpapi.ContentPostType(row.Type),
		Title:        row.Title,
		Body:         strPtrCopy(row.Body),
		ReviewStatus: mapContentReviewStatusToDTO(row.ReviewStatus),
		PublishedAt:  timePtrIf(row.PublishedAt),
		CreatedAt:    timePtr(row.CreatedAt),
		UpdatedAt:    timePtr(row.UpdatedAt),
	}
	media := parseStringArray(row.MediaIDsJSON)
	dto.MediaUrls = &media
	tags := parseStringArray(row.TagsJSON)
	dto.Tags = &tags
	dto.Stats = &struct {
		Likes  *int `json:"likes,omitempty"`
		Shares *int `json:"shares,omitempty"`
		Views  *int `json:"views,omitempty"`
	}{
		Likes:  intPtr(stats.Likes),
		Shares: intPtr(stats.Shares),
		Views:  intPtr(stats.Views),
	}
	return dto
}

func toModerationDTO(row *ModerationCaseRow) httpapi.ModerationCase {
	return httpapi.ModerationCase{
		Id:             row.ID,
		TargetType:     mapModerationTargetToDTO(row.TargetType),
		TargetId:       row.TargetID,
		ReporterId:     strPtrCopy(row.ReporterID),
		Reason:         strPtrCopy(row.ReportReason),
		Status:         mapModerationStatusToDTO(row.Status),
		Resolution:     mapModerationResolutionToDTO(row.Resolution),
		ResolutionNote: strPtrCopy(row.HandlingNote),
		ResolvedBy:     strPtrCopy(row.HandledBy),
		ResolvedAt:     timePtrIf(row.ResolvedAt),
		CreatedAt:      timePtr(row.CreatedAt),
		UpdatedAt:      timePtr(row.UpdatedAt),
	}
}

func toIdeaDTO(meta IdeaWithMeta) httpapi.CoCreationIdea {
	row := meta.Idea
	dto := httpapi.CoCreationIdea{
		Id:             row.ID,
		MerchantId:     row.MerchantID,
		AuthorUserId:   row.UserID,
		Title:          row.Title,
		Description:    strCopy(row.Description),
		Status:         mapIdeaStatusToDTO(row.Status),
		MerchantReply:  strPtrCopy(row.ReplyBody),
		ReplyAt:        timePtrIf(row.RepliedAt),
		LaunchedDishId: strPtrCopy(row.DishID),
		VoteCount:      intPtr(row.VoteCount),
		CommentCount:   intPtr(meta.CommentCount),
		VotedByMe:      boolPtr(meta.VotedByMe),
		CreatedAt:      timePtr(row.CreatedAt),
		UpdatedAt:      timePtr(row.UpdatedAt),
	}
	if len(row.NamingConsentRecordJSON) > 0 {
		s := string(row.NamingConsentRecordJSON)
		dto.ConsentRecord = &s
	}
	return dto
}

func boolPtr(v bool) *bool { return &v }

func toIdeaCommentDTO(row *IdeaCommentRow) httpapi.IdeaComment {
	return httpapi.IdeaComment{
		Id:        row.ID,
		IdeaId:    row.IdeaID,
		UserId:    row.UserID,
		ParentId:  strPtrCopy(row.ParentID),
		Content:   row.Content,
		CreatedAt: timePtr(row.CreatedAt),
		UpdatedAt: timePtr(row.UpdatedAt),
	}
}

func toReviewDTO(row *ReviewRow) httpapi.Review {
	images := parseStringArray(row.MediaIDsJSON)
	return httpapi.Review{
		Id:         row.ID,
		BookingId:  row.BookingID,
		MerchantId: row.MerchantID,
		UserId:     row.UserID,
		Rating:     row.Rating,
		Content:    strPtrCopy(row.Body),
		Images:     &images,
		Status:     mapReviewStatusToDTO(row.Status),
		Reply:      strPtrCopy(row.ReplyBody),
		RepliedAt:  timePtrIf(row.RepliedAt),
		CreatedAt:  timePtr(row.CreatedAt),
		UpdatedAt:  timePtr(row.UpdatedAt),
	}
}
