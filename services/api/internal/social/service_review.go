package social

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// checkReviewEnabled 校验商家作用域 review.enabled 开关。
func (s *Service) checkReviewEnabled(ctx context.Context, merchantID, cityID string) *apperr.E {
	scope := featureflag.Scope{CityID: cityID, MerchantID: merchantID}
	if merchantID != "" && cityID == "" {
		if m, _ := s.trade.GetMerchantRow(ctx, merchantID); m != nil {
			scope.CityID = m.CityID
		}
	}
	return s.checkFeature(ctx, scope, featureflag.ReviewEnabled)
}

// ---- 评价 ----

// ReviewInput 是提交评价的输入。
type ReviewInput struct {
	Rating  int
	Content *string
	Images  []string
}

// CreateReview 提交评价：仅本人已核销订单可评价，单订单唯一，低分不自动隐藏。
func (s *Service) CreateReview(ctx context.Context, actor Actor, bookingID string, in ReviewInput) (*ReviewRow, *apperr.E) {
	if in.Rating < 1 || in.Rating > 5 {
		return nil, apperr.Validation("评分需在 1-5 之间")
	}
	var body *string
	if in.Content != nil {
		trimmed := strings.TrimSpace(*in.Content)
		if len([]rune(trimmed)) > 2000 {
			return nil, apperr.Validation("评价内容不能超过 2000 字")
		}
		if trimmed != "" {
			body = &trimmed
		}
	}
	if len(in.Images) > 9 {
		return nil, apperr.Validation("评价图片不能超过 9 张")
	}
	if s.trade == nil {
		return nil, apperr.Internal("")
	}
	booking, err := s.trade.GetBookingByID(ctx, bookingID)
	if err != nil {
		return nil, dbErr(err)
	}
	if booking == nil {
		return nil, apperr.NotFound("订单不存在")
	}
	if booking.UserID != actor.UserID {
		return nil, apperr.RuleViolation("仅本人订单可评价")
	}
	if booking.Status != "redeemed" {
		return nil, apperr.RuleViolation("仅已核销订单可评价")
	}
	scope := featureflag.Scope{CityID: booking.CityID, MerchantID: booking.MerchantID}
	if appErr := s.checkFeature(ctx, scope, featureflag.ReviewEnabled); appErr != nil {
		return nil, appErr
	}
	merchant, _ := s.trade.GetMerchantRow(ctx, booking.MerchantID)

	now := s.now()
	row := &ReviewRow{
		ID:           newID(),
		BookingID:    booking.ID,
		MerchantID:   booking.MerchantID,
		UserID:       actor.UserID,
		Rating:       in.Rating,
		Body:         body,
		MediaIDsJSON: marshalJSON(nonNilStrings(in.Images)),
		// 业务规则：低分（≤2）不得仅因低分自动隐藏，一律 published。
		Status:    ReviewStatusPublished,
		CreatedAt: now,
		UpdatedAt: now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		existing, err := s.repo.GetReviewByBookingID(ctx, booking.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			return apperr.DuplicateReview("该订单已评价，不能重复评价")
		}
		if err := s.repo.CreateReview(ctx, row); err != nil {
			if dberr.IsDuplicate(err) {
				return apperr.DuplicateReview("该订单已评价，不能重复评价")
			}
			return err
		}
		ev := actor.event("merchant", booking.MerchantID, "review.create", "review", row.ID, nil, map[string]any{
			"booking_id": booking.ID, "merchant_id": booking.MerchantID, "rating": row.Rating, "status": row.Status,
		})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		var platformID, cityID string
		if merchant != nil {
			platformID, cityID = merchant.PlatformID, merchant.CityID
		} else {
			cityID = booking.CityID
		}
		props := marshalJSON(map[string]any{
			"review_id": row.ID, "booking_id": booking.ID, "merchant_id": booking.MerchantID,
			"rating": row.Rating, "user_ref": hashUserRef("user", actor.UserID),
		})
		dedup := "review_created:" + row.ID
		return s.repo.InsertEventLogIgnore(ctx, &EventLogRow{
			ID: newID(), PlatformID: nilIfEmpty(platformID), CityID: nilIfEmpty(cityID),
			MerchantID: nilIfEmpty(booking.MerchantID), UserRef: strCopy(hashUserRef("user", actor.UserID)),
			Source: "user", EventType: "review_created", PropertiesJSON: props, OccurredAt: now, DedupKey: &dedup, CreatedAt: now,
		})
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// GetBookingReview 按订单加载评价 DTO（不存在返回 nil, nil），供订单详情等聚合视图调用。
func (s *Service) GetBookingReview(ctx context.Context, bookingID string) (*httpapi.Review, error) {
	row, err := s.repo.GetReviewByBookingID(ctx, bookingID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, nil
	}
	dto := toReviewDTO(row)
	return &dto, nil
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// ListMerchantReviews 商户评价分页列表。
func (s *Service) ListMerchantReviews(ctx context.Context, access *user.MerchantAccess, page Page) ([]ReviewRow, int64, *apperr.E) {
	if access == nil || access.MerchantID == "" {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	rows, total, err := s.repo.ListReviews(ctx, access.MerchantID, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// ReplyReview 商户回复评价（仅本商户评价）。
func (s *Service) ReplyReview(ctx context.Context, actor Actor, access *user.MerchantAccess, reviewID, content string) (*ReviewRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, apperr.Validation("回复内容不能为空")
	}
	if len([]rune(content)) > 1000 {
		return nil, apperr.Validation("回复内容不能超过 1000 字")
	}
	review, err := s.repo.GetReviewByID(ctx, reviewID)
	if err != nil {
		return nil, dbErr(err)
	}
	if review == nil || review.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("评价不存在")
	}
	if appErr := s.checkReviewEnabled(ctx, review.MerchantID, ""); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateReviewReply(ctx, review.ID, content, actor.UserID, now); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "review.reply", "review", review.ID,
			map[string]any{"reply": review.ReplyBody},
			map[string]any{"reply": content, "replied_by": actor.UserID})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	review.ReplyBody = &content
	review.RepliedBy = &actor.UserID
	review.RepliedAt = &now
	review.UpdatedAt = now
	return review, nil
}

// ReplyContentPostReview 回复内容下的评价（校验内容与评价均属本商户）。
func (s *Service) ReplyContentPostReview(ctx context.Context, actor Actor, access *user.MerchantAccess, contentID, reviewID, content string) (*ReviewRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, apperr.Validation("回复内容不能为空")
	}
	if len([]rune(content)) > 1000 {
		return nil, apperr.Validation("回复内容不能超过 1000 字")
	}
	post, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if post == nil || post.MerchantID != access.MerchantID || post.DeletedAt != nil {
		return nil, apperr.NotFound("内容不存在")
	}
	review, err := s.repo.GetReviewByID(ctx, reviewID)
	if err != nil {
		return nil, dbErr(err)
	}
	if review == nil || review.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("评价不存在")
	}
	if appErr := s.checkReviewEnabled(ctx, review.MerchantID, ""); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateReviewReply(ctx, review.ID, content, actor.UserID, now); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "review.reply", "review", review.ID,
			map[string]any{"reply": review.ReplyBody},
			map[string]any{"reply": content, "replied_by": actor.UserID, "content_post_id": contentID})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	review.ReplyBody = &content
	review.RepliedBy = &actor.UserID
	review.RepliedAt = &now
	review.UpdatedAt = now
	return review, nil
}

// ---- 反应 ----

// ReactContent 对内容点赞/有用（幂等）。
func (s *Service) ReactContent(ctx context.Context, actor Actor, contentID, typ string) (*ReactionResultData, *apperr.E) {
	rtype, ok := normalizeReactionType(typ)
	if !ok {
		return nil, apperr.Validation("反应类型非法")
	}
	post, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return nil, dbErr(err)
	}
	if post == nil || post.DeletedAt != nil || post.ReviewStatus != ContentReviewApproved {
		return nil, apperr.NotFound("内容不存在")
	}
	now := s.now()
	var count int
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		inserted, err := s.repo.InsertReactionIgnore(ctx, &ReactionRow{
			ID: newID(), TargetType: ReactionTargetContentPost, TargetID: contentID,
			MerchantID: post.MerchantID, UserID: actor.UserID, Type: rtype, CreatedAt: now,
		})
		if err != nil {
			return err
		}
		if inserted {
			ev := actor.event("merchant", post.MerchantID, "reaction.create", "reaction", truncateTarget(contentID+"|"+rtype),
				nil, map[string]any{"target_type": ReactionTargetContentPost, "target_id": contentID, "type": rtype})
			if err := audit.Record(ctx, tx, ev); err != nil {
				return err
			}
		}
		if err := s.repo.RecomputeContentLikeCount(ctx, contentID, now); err != nil {
			return err
		}
		count, err = s.repo.CountReactions(ctx, ReactionTargetContentPost, contentID, rtype)
		return err
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return &ReactionResultData{TargetID: contentID, Type: rtype, Count: count, Reacted: true}, nil
}

// UnreactContent 取消当前用户对内容的反应（幂等 204）。
func (s *Service) UnreactContent(ctx context.Context, actor Actor, contentID string) *apperr.E {
	post, err := s.repo.GetContentByID(ctx, contentID)
	if err != nil {
		return dbErr(err)
	}
	if post == nil || post.DeletedAt != nil {
		return apperr.NotFound("内容不存在")
	}
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		removed, err := s.repo.DeleteReactionsByUser(ctx, ReactionTargetContentPost, contentID, actor.UserID)
		if err != nil {
			return err
		}
		if err := s.repo.RecomputeContentLikeCount(ctx, contentID, now); err != nil {
			return err
		}
		if removed > 0 {
			ev := actor.event("merchant", post.MerchantID, "reaction.delete", "reaction", truncateTarget(contentID),
				nil, map[string]any{"target_type": ReactionTargetContentPost, "target_id": contentID, "removed": removed})
			if err := audit.Record(ctx, tx, ev); err != nil {
				return err
			}
		}
		return nil
	})
	if txErr != nil {
		return apperr.From(txErr)
	}
	return nil
}

// ReactReview 对评价点赞/有用（幂等）。
func (s *Service) ReactReview(ctx context.Context, actor Actor, reviewID, typ string) (*ReactionResultData, *apperr.E) {
	rtype, ok := normalizeReactionType(typ)
	if !ok {
		return nil, apperr.Validation("反应类型非法")
	}
	review, err := s.repo.GetReviewByID(ctx, reviewID)
	if err != nil {
		return nil, dbErr(err)
	}
	if review == nil || review.Status == ReviewStatusHidden {
		return nil, apperr.NotFound("评价不存在")
	}
	if appErr := s.checkReviewEnabled(ctx, review.MerchantID, ""); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	var count int
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		inserted, err := s.repo.InsertReactionIgnore(ctx, &ReactionRow{
			ID: newID(), TargetType: ReactionTargetReview, TargetID: reviewID,
			MerchantID: review.MerchantID, UserID: actor.UserID, Type: rtype, CreatedAt: now,
		})
		if err != nil {
			return err
		}
		if inserted {
			ev := actor.event("merchant", review.MerchantID, "reaction.create", "reaction", truncateTarget(reviewID+"|"+rtype),
				nil, map[string]any{"target_type": ReactionTargetReview, "target_id": reviewID, "type": rtype})
			if err := audit.Record(ctx, tx, ev); err != nil {
				return err
			}
		}
		count, err = s.repo.CountReactions(ctx, ReactionTargetReview, reviewID, rtype)
		return err
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return &ReactionResultData{TargetID: reviewID, Type: rtype, Count: count, Reacted: true}, nil
}

// ---- 举报、审核、申诉 ----

// ReportInput 是举报输入。
type ReportInput struct {
	TargetType   string
	TargetID     string
	Reason       string
	Detail       string
	EvidenceURLs []string
}

// AppealInput 是申诉输入。
type AppealInput struct {
	Reason       string
	EvidenceURLs []string
}

// resolveReportTarget 校验举报对象存在并推导商户/城市归属（不信任客户端传入的归属）。
func (s *Service) resolveReportTarget(ctx context.Context, dbTargetType, targetID string) (*string, *string, *apperr.E) {
	switch dbTargetType {
	case ModerationTargetContentPost:
		post, err := s.repo.GetContentByID(ctx, targetID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if post == nil || post.DeletedAt != nil {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		merchantID := post.MerchantID
		return &merchantID, post.CityID, nil
	case ModerationTargetReview:
		review, err := s.repo.GetReviewByID(ctx, targetID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if review == nil {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		merchantID := review.MerchantID
		var cityID *string
		if m, _ := s.trade.GetMerchantRow(ctx, review.MerchantID); m != nil {
			c := m.CityID
			cityID = &c
		}
		return &merchantID, cityID, nil
	case ModerationTargetComment:
		c, err := s.repo.GetIdeaCommentByID(ctx, targetID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if c == nil {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		idea, err := s.repo.GetIdeaByID(ctx, c.IdeaID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if idea == nil {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		merchantID := idea.MerchantID
		cityID := idea.CityID
		return &merchantID, &cityID, nil
	case ModerationTargetIdea:
		idea, err := s.repo.GetIdeaByID(ctx, targetID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if idea == nil {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		merchantID := idea.MerchantID
		cityID := idea.CityID
		return &merchantID, &cityID, nil
	case ModerationTargetMerchant:
		m, appErr := s.merchantRow(ctx, targetID)
		if appErr != nil {
			if appErr.Code == apperr.CodeNotFound {
				return nil, nil, apperr.NotFound("举报对象不存在")
			}
			return nil, nil, appErr
		}
		mid, cid := m.ID, m.CityID
		return &mid, &cid, nil
	case ModerationTargetUserReport:
		exists, err := s.repo.UserExists(ctx, targetID)
		if err != nil {
			return nil, nil, dbErr(err)
		}
		if !exists {
			return nil, nil, apperr.NotFound("举报对象不存在")
		}
		return nil, nil, nil
	default:
		return nil, nil, apperr.Validation("举报对象类型非法")
	}
}

// CreateReport 创建举报工单（open，source=user_report）。
func (s *Service) CreateReport(ctx context.Context, actor Actor, in ReportInput) (*ModerationCaseRow, *apperr.E) {
	dbTargetType, ok := mapModerationTargetFromAPI(strings.TrimSpace(in.TargetType))
	if !ok {
		return nil, apperr.Validation("举报对象类型非法")
	}
	targetID := strings.TrimSpace(in.TargetID)
	if targetID == "" {
		return nil, apperr.Validation("举报对象 ID 不能为空")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, apperr.Validation("举报原因不能为空")
	}
	if len([]rune(reason)) > 512 {
		return nil, apperr.Validation("举报原因不能超过 512 字")
	}
	if d := strings.TrimSpace(in.Detail); d != "" {
		reason = reason + "：" + d
	}
	reason = truncateStr(reason, 512)
	if len(in.EvidenceURLs) > 20 {
		return nil, apperr.Validation("证据链接数量过多")
	}
	merchantID, cityID, appErr := s.resolveReportTarget(ctx, dbTargetType, targetID)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	row := &ModerationCaseRow{
		ID:               newID(),
		TargetType:       dbTargetType,
		TargetID:         targetID,
		MerchantID:       merchantID,
		CityID:           cityID,
		ReporterID:       strCopy(actor.UserID),
		ReportReason:     &reason,
		EvidenceURLsJSON: marshalJSON(nonNilStrings(in.EvidenceURLs)),
		Source:           ModerationSourceUserReport,
		Status:           ModerationStatusOpen,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateModerationCase(ctx, row); err != nil {
			return err
		}
		scopeType, scopeID := "", ""
		if merchantID != nil && *merchantID != "" {
			scopeType, scopeID = "merchant", *merchantID
		} else if cityID != nil && *cityID != "" {
			scopeType, scopeID = "city", *cityID
		}
		ev := actor.event(scopeType, scopeID, "moderation.case.create", "moderation_case", row.ID, nil, map[string]any{
			"target_type": dbTargetType, "target_id": targetID, "reason": reason, "source": ModerationSourceUserReport,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// ReportReview 商户举报本商户评价（以路径 reviewId 为准）。
func (s *Service) ReportReview(ctx context.Context, actor Actor, access *user.MerchantAccess, reviewID string, in ReportInput) (*ModerationCaseRow, *apperr.E) {
	if appErr := requireContentPermission(access); appErr != nil {
		return nil, appErr
	}
	review, err := s.repo.GetReviewByID(ctx, reviewID)
	if err != nil {
		return nil, dbErr(err)
	}
	if review == nil || review.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("评价不存在")
	}
	in.TargetType = ModerationTargetReview
	in.TargetID = reviewID
	actor.Role = access.Role
	return s.CreateReport(ctx, actor, in)
}

// Appeal 对已处理工单发起申诉：生成新 moderation_case（appeal_of=原 case），原工单置 appealed。
func (s *Service) Appeal(ctx context.Context, actor Actor, caseID string, in AppealInput) (*ModerationCaseRow, *apperr.E) {
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, apperr.Validation("申诉理由不能为空")
	}
	if len([]rune(reason)) > 512 {
		return nil, apperr.Validation("申诉理由不能超过 512 字")
	}
	if len(in.EvidenceURLs) > 20 {
		return nil, apperr.Validation("证据链接数量过多")
	}
	orig, err := s.repo.GetModerationCaseByID(ctx, caseID)
	if err != nil {
		return nil, dbErr(err)
	}
	if orig == nil {
		return nil, apperr.NotFound("审核工单不存在")
	}
	if orig.Status == ModerationStatusOpen {
		return nil, apperr.InvalidStateTransition(orig.Status, ModerationStatusAppealed, "工单尚未处理，无法申诉")
	}
	if orig.AppealOf != nil {
		return nil, apperr.InvalidStateTransition(orig.Status, ModerationStatusAppealed, "申诉工单不可再次申诉")
	}
	if orig.Status == ModerationStatusAppealed {
		return nil, apperr.InvalidStateTransition(orig.Status, ModerationStatusAppealed, "工单已进入申诉流程，不可重复申诉")
	}
	allowed, appErr := s.canAppeal(ctx, actor.UserID, orig)
	if appErr != nil {
		return nil, appErr
	}
	if !allowed {
		return nil, apperr.Forbidden("无权申诉该工单")
	}
	now := s.now()
	appealCase := &ModerationCaseRow{
		ID:               newID(),
		TargetType:       orig.TargetType,
		TargetID:         orig.TargetID,
		MerchantID:       orig.MerchantID,
		CityID:           orig.CityID,
		ReporterID:       strCopy(actor.UserID),
		ReportReason:     &reason,
		EvidenceURLsJSON: marshalJSON(nonNilStrings(in.EvidenceURLs)),
		Source:           ModerationSourceModeration,
		Status:           ModerationStatusOpen,
		AppealOf:         strCopy(orig.ID),
		AppellantID:      strCopy(actor.UserID),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateModerationCase(ctx, appealCase); err != nil {
			return err
		}
		before := map[string]any{"status": orig.Status}
		orig.Status = ModerationStatusAppealed
		orig.UpdatedAt = now
		if err := s.repo.UpdateModerationCase(ctx, orig); err != nil {
			return err
		}
		ev1 := actor.event("", "", "moderation.case.appeal", "moderation_case", orig.ID, before, map[string]any{
			"status": orig.Status, "appeal_case_id": appealCase.ID, "appellant_id": actor.UserID,
		})
		if err := audit.Record(ctx, tx, ev1); err != nil {
			return err
		}
		ev2 := actor.event("", "", "moderation.case.create", "moderation_case", appealCase.ID, nil, map[string]any{
			"target_type": appealCase.TargetType, "target_id": appealCase.TargetID,
			"appeal_of": orig.ID, "reason": reason, "source": appealCase.Source,
		})
		return audit.Record(ctx, tx, ev2)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return appealCase, nil
}

// canAppeal 判断用户是否为原工单举报人/目标对象所有人。
func (s *Service) canAppeal(ctx context.Context, userID string, c *ModerationCaseRow) (bool, *apperr.E) {
	if c.ReporterID != nil && *c.ReporterID == userID {
		return true, nil
	}
	if c.AppellantID != nil && *c.AppellantID == userID {
		return true, nil
	}
	switch c.TargetType {
	case ModerationTargetReview:
		review, err := s.repo.GetReviewByID(ctx, c.TargetID)
		if err != nil {
			return false, dbErr(err)
		}
		return review != nil && review.UserID == userID, nil
	case ModerationTargetContentPost:
		post, err := s.repo.GetContentByID(ctx, c.TargetID)
		if err != nil {
			return false, dbErr(err)
		}
		return post != nil && post.AuthorID == userID, nil
	case ModerationTargetIdea:
		idea, err := s.repo.GetIdeaByID(ctx, c.TargetID)
		if err != nil {
			return false, dbErr(err)
		}
		return idea != nil && idea.UserID == userID, nil
	case ModerationTargetComment:
		comment, err := s.repo.GetIdeaCommentByID(ctx, c.TargetID)
		if err != nil {
			return false, dbErr(err)
		}
		return comment != nil && comment.UserID == userID, nil
	case ModerationTargetMedia:
		media, err := s.repo.GetMediaByID(ctx, c.TargetID)
		if err != nil {
			return false, dbErr(err)
		}
		return media != nil && media.OwnerUserID == userID, nil
	case ModerationTargetUserReport:
		return c.TargetID == userID, nil
	case ModerationTargetMerchant:
		access, appErr := s.resolveMerchantAccess(ctx, userID)
		if appErr == nil && access != nil && access.MerchantID == c.TargetID {
			return true, nil
		}
		return false, nil
	default:
		return false, nil
	}
}

// Page 是服务层分页参数（已校验）。
type Page struct {
	Page     int
	PageSize int
}

// Offset 返回 SQL OFFSET。
func (p Page) Offset() int { return (p.Page - 1) * p.PageSize }

// Limit 返回 SQL LIMIT。
func (p Page) Limit() int { return p.PageSize }

// ListMyModerationCases 查询当前用户提交的举报/申诉工单。
func (s *Service) ListMyModerationCases(ctx context.Context, actor Actor, page Page) ([]ModerationCaseRow, int64, *apperr.E) {
	rows, total, err := s.repo.ListModerationCases(ctx, ModerationFilter{UserID: actor.UserID}, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

func mapModerationStatusFilter(status string) ([]string, bool) {
	status = strings.TrimSpace(status)
	if status == "" {
		return nil, true
	}
	switch status {
	case "open":
		return []string{ModerationStatusOpen}, true
	case "appealed":
		return []string{ModerationStatusAppealed}, true
	case "closed":
		return []string{ModerationStatusUpheld, ModerationStatusRejected, ModerationStatusResolved}, true
	case "upheld", "rejected", "resolved":
		return []string{status}, true
	default:
		return nil, false
	}
}

// ListAdminModerationCases 审核工单列表（平台管理员）。
func (s *Service) ListAdminModerationCases(ctx context.Context, actor Actor, status, targetType string, page Page) ([]ModerationCaseRow, int64, *apperr.E) {
	if appErr := s.requireAdmin(ctx, actor.UserID); appErr != nil {
		return nil, 0, appErr
	}
	statuses, ok := mapModerationStatusFilter(status)
	if !ok {
		return nil, 0, apperr.Validation("status 非法")
	}
	filter := ModerationFilter{Statuses: statuses}
	if strings.TrimSpace(targetType) != "" {
		dbType, ok := mapModerationTargetFromAPI(strings.TrimSpace(targetType))
		if !ok {
			return nil, 0, apperr.Validation("target_type 非法")
		}
		filter.TargetType = dbType
	}
	rows, total, err := s.repo.ListModerationCases(ctx, filter, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	return rows, total, nil
}

// applyTargetEffect 按审核结论对目标对象执行可见性处置。
func (s *Service) applyTargetEffect(ctx context.Context, targetType, targetID, effect string, now time.Time) error {
	if effect == "" || effect == "none" {
		return nil
	}
	switch targetType {
	case ModerationTargetContentPost:
		post, err := s.repo.GetContentByID(ctx, targetID)
		if err != nil || post == nil {
			return err
		}
		switch effect {
		case "hide":
			post.ReviewStatus = ContentReviewHidden
		case "reject_content":
			post.ReviewStatus = ContentReviewRejected
		case "restore":
			post.ReviewStatus = ContentReviewApproved
			if post.PublishedAt == nil {
				post.PublishedAt = &now
			}
			post.DeletedAt = nil
		}
		post.UpdatedAt = now
		return s.repo.UpdateContent(ctx, post)
	case ModerationTargetReview:
		if effect == "restore" {
			return s.repo.UpdateReviewStatus(ctx, targetID, ReviewStatusPublished, now)
		}
		return s.repo.UpdateReviewStatus(ctx, targetID, ReviewStatusHidden, now)
	case ModerationTargetMedia:
		media, err := s.repo.GetMediaByID(ctx, targetID)
		if err != nil || media == nil {
			return err
		}
		if effect == "restore" {
			media.ModerationStatus = MediaModerationApproved
		} else {
			media.ModerationStatus = MediaModerationRejected
			media.Status = MediaStatusRejected
		}
		media.UpdatedAt = now
		return s.repo.UpdateMedia(ctx, media)
	case ModerationTargetIdea:
		if effect == "restore" {
			return nil
		}
		idea, err := s.repo.GetIdeaByID(ctx, targetID)
		if err != nil || idea == nil {
			return err
		}
		if effect == "reject_content" {
			idea.Status = IdeaStatusRejected
		} else {
			idea.Status = IdeaStatusArchived
		}
		idea.UpdatedAt = now
		return s.repo.UpdateIdea(ctx, idea)
	default:
		return nil
	}
}

// ResolveModerationCase 处理审核工单（uphold|reject|hide|restore|approve|reject_content）。
func (s *Service) ResolveModerationCase(ctx context.Context, actor Actor, caseID, resolution, note string) (*ModerationCaseRow, *apperr.E) {
	if appErr := s.requireAdmin(ctx, actor.UserID); appErr != nil {
		return nil, appErr
	}
	outcome, ok := normalizeModerationResolution(resolution)
	if !ok {
		return nil, apperr.Validation("处理结论非法")
	}
	row, err := s.repo.GetModerationCaseByID(ctx, caseID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("审核工单不存在")
	}
	if row.Status != ModerationStatusOpen && row.Status != ModerationStatusAppealed {
		return nil, apperr.InvalidStateTransition(row.Status, "resolved", "当前工单状态不可处理")
	}
	noteText := strings.TrimSpace(note)
	if noteText == "" {
		noteText = "审核处置：" + strings.TrimSpace(resolution)
	}
	noteText = truncateStr(noteText, 1000)
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.applyTargetEffect(ctx, row.TargetType, row.TargetID, outcome.TargetEffect, now); err != nil {
			return err
		}
		before := map[string]any{"status": row.Status, "resolution": row.Resolution, "handling_note": row.HandlingNote}
		row.Status = outcome.DBStatus
		row.Resolution = strCopy(outcome.Resolution)
		row.HandlingNote = &noteText
		row.HandledBy = strCopy(actor.UserID)
		row.ResolvedAt = &now
		row.UpdatedAt = now
		if err := s.repo.UpdateModerationCase(ctx, row); err != nil {
			return err
		}
		ev := actor.event("", "", "moderation.case.resolve", "moderation_case", row.ID, before, map[string]any{
			"status": row.Status, "resolution": outcome.Resolution, "handling_note": noteText,
			"handled_by": actor.UserID, "target_type": row.TargetType, "target_id": row.TargetID,
			"target_effect": outcome.TargetEffect,
		})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		// 若处理的是申诉工单，同步原工单最终状态。
		if row.AppealOf != nil {
			orig, err := s.repo.GetModerationCaseByID(ctx, *row.AppealOf)
			if err != nil {
				return err
			}
			if orig != nil {
				ob := map[string]any{"status": orig.Status, "resolution": orig.Resolution}
				orig.Status = ModerationStatusResolved
				orig.Resolution = strCopy(outcome.Resolution)
				orig.HandlingNote = &noteText
				orig.HandledBy = strCopy(actor.UserID)
				orig.ResolvedAt = &now
				orig.UpdatedAt = now
				if err := s.repo.UpdateModerationCase(ctx, orig); err != nil {
					return err
				}
				ev2 := actor.event("", "", "moderation.case.resolve", "moderation_case", orig.ID, ob, map[string]any{
					"status": orig.Status, "resolution": outcome.Resolution, "handling_note": noteText,
					"handled_by": actor.UserID, "via_appeal_case_id": row.ID,
				})
				if err := audit.Record(ctx, tx, ev2); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return row, nil
}

// normalizeAppealDecision 归一化申诉裁决（纯函数）。
//   - restore/approve/overturn/grant：申诉成立，恢复目标；
//   - hide/reject_content：下架/驳回内容；
//   - uphold：维持对举报的处理（目标保持隐藏/下架）；
//   - reject/deny/dismiss：驳回申诉，维持原工单处置效果。
func normalizeAppealDecision(decision, originalResolution string) (moderationOutcome, bool) {
	switch strings.TrimSpace(decision) {
	case "restore", "approve", "overturn", "grant":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionRestore, TargetEffect: "restore"}, true
	case "hide":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionHide, TargetEffect: "hide"}, true
	case "reject_content":
		return moderationOutcome{DBStatus: ModerationStatusResolved, Resolution: ResolutionHide, TargetEffect: "reject_content"}, true
	case "uphold":
		return moderationOutcome{DBStatus: ModerationStatusUpheld, Resolution: ResolutionUphold, TargetEffect: "hide"}, true
	case "reject", "deny", "dismiss":
		effect := "hide"
		switch strings.TrimSpace(originalResolution) {
		case ResolutionReject, ResolutionRestore, "approve":
			effect = "restore"
		default:
			effect = "hide"
		}
		return moderationOutcome{DBStatus: ModerationStatusRejected, Resolution: ResolutionReject, TargetEffect: effect}, true
	default:
		return moderationOutcome{}, false
	}
}

// DecideAppeal 平台复核申诉（path id 可为申诉工单或原工单）。
func (s *Service) DecideAppeal(ctx context.Context, actor Actor, caseID, decision, note string) (*ModerationCaseRow, *apperr.E) {
	if appErr := s.requireAdmin(ctx, actor.UserID); appErr != nil {
		return nil, appErr
	}
	noteText := strings.TrimSpace(note)
	now := s.now()
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		row, err := s.repo.GetModerationCaseByID(ctx, caseID)
		if err != nil {
			return err
		}
		if row == nil {
			return apperr.NotFound("审核工单不存在")
		}
		var appealCase, origCase *ModerationCaseRow
		if row.AppealOf != nil {
			appealCase = row
			orig, err := s.repo.GetModerationCaseByID(ctx, *row.AppealOf)
			if err != nil {
				return err
			}
			if orig == nil {
				return apperr.NotFound("原审核工单不存在")
			}
			origCase = orig
		} else {
			origCase = row
			appeal, err := s.repo.FindLatestAppealCase(ctx, row.ID)
			if err != nil {
				return err
			}
			if appeal == nil {
				return apperr.NotFound("申诉工单不存在")
			}
			appealCase = appeal
		}
		if appealCase.Status != ModerationStatusOpen && appealCase.Status != ModerationStatusAppealed {
			return apperr.InvalidStateTransition(appealCase.Status, "resolved", "申诉已裁决")
		}
		origResolution := ""
		if origCase.Resolution != nil {
			origResolution = *origCase.Resolution
		}
		outcome, ok := normalizeAppealDecision(decision, origResolution)
		if !ok {
			return apperr.Validation("裁决结论非法")
		}
		if noteText == "" {
			noteText = "申诉裁决：" + strings.TrimSpace(decision)
		}
		noteText = truncateStr(noteText, 1000)

		if err := s.applyTargetEffect(ctx, appealCase.TargetType, appealCase.TargetID, outcome.TargetEffect, now); err != nil {
			return err
		}
		before := map[string]any{"status": appealCase.Status, "resolution": appealCase.Resolution}
		appealCase.Status = outcome.DBStatus
		appealCase.Resolution = strCopy(outcome.Resolution)
		appealCase.HandlingNote = &noteText
		appealCase.HandledBy = strCopy(actor.UserID)
		appealCase.ResolvedAt = &now
		appealCase.UpdatedAt = now
		if err := s.repo.UpdateModerationCase(ctx, appealCase); err != nil {
			return err
		}
		ev := actor.event("", "", "moderation.case.appeal_decide", "moderation_case", appealCase.ID, before, map[string]any{
			"status": appealCase.Status, "resolution": outcome.Resolution, "decision": strings.TrimSpace(decision),
			"handling_note": noteText, "handled_by": actor.UserID, "target_effect": outcome.TargetEffect,
			"original_case_id": origCase.ID,
		})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}

		// 同步原工单最终状态。
		origBefore := map[string]any{"status": origCase.Status, "resolution": origCase.Resolution}
		origCase.Status = ModerationStatusResolved
		origCase.Resolution = strCopy(outcome.Resolution)
		origCase.HandlingNote = &noteText
		origCase.HandledBy = strCopy(actor.UserID)
		origCase.ResolvedAt = &now
		origCase.UpdatedAt = now
		if err := s.repo.UpdateModerationCase(ctx, origCase); err != nil {
			return err
		}
		ev2 := actor.event("", "", "moderation.case.appeal_decide", "moderation_case", origCase.ID, origBefore, map[string]any{
			"status": origCase.Status, "resolution": outcome.Resolution, "decision": strings.TrimSpace(decision),
			"handling_note": noteText, "handled_by": actor.UserID, "appeal_case_id": appealCase.ID,
		})
		return audit.Record(ctx, tx, ev2)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	out, err := s.repo.GetModerationCaseByID(ctx, caseID)
	if err != nil {
		return nil, dbErr(err)
	}
	return out, nil
}
