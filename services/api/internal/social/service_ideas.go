package social

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// IdeaCreateInput 是提交共创提议的输入。
type IdeaCreateInput struct {
	MerchantID  string
	Title       string
	Description string
}

// IdeaLaunchInput 是提议上架的输入。
type IdeaLaunchInput struct {
	DishID        string
	ConsentRecord string
	Note          *string
}

func (s *Service) enrichIdeas(ctx context.Context, rows []CoCreationIdeaRow, optionalUserID string) ([]IdeaWithMeta, *apperr.E) {
	out := make([]IdeaWithMeta, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	comments, err := s.repo.CountIdeaComments(ctx, ids)
	if err != nil {
		return nil, dbErr(err)
	}
	voted, err := s.repo.VotedIdeaIDs(ctx, optionalUserID, ids)
	if err != nil {
		return nil, dbErr(err)
	}
	for _, r := range rows {
		out = append(out, IdeaWithMeta{Idea: r, CommentCount: comments[r.ID], VotedByMe: voted[r.ID]})
	}
	return out, nil
}

func (s *Service) enrichIdea(ctx context.Context, row *CoCreationIdeaRow, optionalUserID string) (*IdeaWithMeta, *apperr.E) {
	metas, appErr := s.enrichIdeas(ctx, []CoCreationIdeaRow{*row}, optionalUserID)
	if appErr != nil {
		return nil, appErr
	}
	return &metas[0], nil
}

// CreateIdea 顾客提交共创提议（merchant_id 服务端校验，city_id 由商户推导）。
func (s *Service) CreateIdea(ctx context.Context, actor Actor, in IdeaCreateInput) (*IdeaWithMeta, *apperr.E) {
	merchantID := strings.TrimSpace(in.MerchantID)
	if merchantID == "" {
		return nil, apperr.Validation("merchant_id 不能为空")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, apperr.Validation("提议标题不能为空")
	}
	if len([]rune(title)) > 200 {
		return nil, apperr.Validation("提议标题不能超过 200 字")
	}
	desc := strings.TrimSpace(in.Description)
	if desc == "" {
		return nil, apperr.Validation("提议描述不能为空")
	}
	m, appErr := s.merchantRow(ctx, merchantID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkFeature(ctx, merchantScope(m), featureflag.CoCreationEnabled); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	progress := appendProgress(nil, map[string]any{"status": IdeaStatusSubmitted, "at": now, "by": actor.UserID})
	row := &CoCreationIdeaRow{
		ID: newID(), MerchantID: m.ID, CityID: m.CityID, UserID: actor.UserID,
		Title: title, Description: desc, Status: IdeaStatusSubmitted,
		ProgressUpdatesJSON: progress, VoteCount: 0, CreatedAt: now, UpdatedAt: now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateIdea(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", m.ID, "idea.create", "co_creation_idea", row.ID, nil, map[string]any{
			"merchant_id": m.ID, "title": row.Title, "status": row.Status, "user_id": actor.UserID,
		})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		props := marshalJSON(map[string]any{
			"idea_id": row.ID, "merchant_id": m.ID, "user_ref": hashUserRef("user", actor.UserID),
		})
		dedup := "idea_submitted:" + row.ID
		return s.repo.InsertEventLogIgnore(ctx, &EventLogRow{
			ID: newID(), PlatformID: nilIfEmpty(m.PlatformID), CityID: nilIfEmpty(m.CityID),
			MerchantID: nilIfEmpty(m.ID), UserRef: strCopy(hashUserRef("user", actor.UserID)),
			Source: "user", EventType: "idea_submitted", PropertiesJSON: props, OccurredAt: now, DedupKey: &dedup, CreatedAt: now,
		})
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return s.enrichIdea(ctx, row, actor.UserID)
}

// ListIdeas 公开共创提议列表（默认排除归档；status 支持 OpenAPI 值 voting）。
func (s *Service) ListIdeas(ctx context.Context, optionalUserID, merchantID, status string, page Page) ([]IdeaWithMeta, int64, *apperr.E) {
	f := IdeaFilter{MerchantID: strings.TrimSpace(merchantID)}
	if strings.TrimSpace(status) != "" {
		dbStatus, ok := mapIdeaStatusFilter(status)
		if !ok {
			return nil, 0, apperr.Validation("status 非法")
		}
		f.Statuses = []string{dbStatus}
	} else {
		f.Statuses = []string{
			IdeaStatusSubmitted, IdeaStatusUnderReview, IdeaStatusAccepted,
			IdeaStatusRejected, IdeaStatusTrial, IdeaStatusLaunched,
		}
	}
	rows, total, err := s.repo.ListIdeas(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	metas, appErr := s.enrichIdeas(ctx, rows, optionalUserID)
	if appErr != nil {
		return nil, 0, appErr
	}
	return metas, total, nil
}

// GetIdea 公开提议详情（可选会话用于 voted_by_me）。
func (s *Service) GetIdea(ctx context.Context, optionalUserID, ideaID string) (*IdeaWithMeta, *apperr.E) {
	row, err := s.repo.GetIdeaByID(ctx, ideaID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("共创提议不存在")
	}
	return s.enrichIdea(ctx, row, optionalUserID)
}

// VoteIdea 对提议投票（同一用户同一提议唯一，重复投票幂等返回最新结果）。
func (s *Service) VoteIdea(ctx context.Context, actor Actor, ideaID string) (*IdeaWithMeta, *apperr.E) {
	row, err := s.repo.GetIdeaByID(ctx, ideaID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("共创提议不存在")
	}
	if row.Status == IdeaStatusArchived {
		return nil, apperr.InvalidStateTransition(row.Status, "vote", "提议已归档，不可投票")
	}
	m, appErr := s.merchantRow(ctx, row.MerchantID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkFeature(ctx, merchantScope(m), featureflag.CoCreationEnabled); appErr != nil {
		return nil, appErr
	}
	now := s.now()
	var voteCount int
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		inserted, err := s.repo.InsertIdeaVoteIgnore(ctx, newID(), row.ID, actor.UserID, now)
		if err != nil {
			return err
		}
		if inserted {
			ev := actor.event("merchant", row.MerchantID, "idea.vote", "co_creation_idea", row.ID, nil, map[string]any{
				"idea_id": row.ID, "user_id": actor.UserID,
			})
			if err := audit.Record(ctx, tx, ev); err != nil {
				return err
			}
		}
		voteCount, err = s.repo.RecomputeIdeaVoteCount(ctx, row.ID)
		return err
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	row.VoteCount = voteCount
	return s.enrichIdea(ctx, row, actor.UserID)
}

// UnvoteIdea 取消投票（幂等 204）。
func (s *Service) UnvoteIdea(ctx context.Context, actor Actor, ideaID string) *apperr.E {
	row, err := s.repo.GetIdeaByID(ctx, ideaID)
	if err != nil {
		return dbErr(err)
	}
	if row == nil {
		return apperr.NotFound("共创提议不存在")
	}
	if appErr := s.checkCoCreation(ctx, row.MerchantID); appErr != nil {
		return appErr
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		removed, err := s.repo.DeleteIdeaVote(ctx, row.ID, actor.UserID)
		if err != nil {
			return err
		}
		if _, err := s.repo.RecomputeIdeaVoteCount(ctx, row.ID); err != nil {
			return err
		}
		if removed {
			ev := actor.event("merchant", row.MerchantID, "idea.unvote", "co_creation_idea", row.ID, nil, map[string]any{
				"idea_id": row.ID, "user_id": actor.UserID,
			})
			return audit.Record(ctx, tx, ev)
		}
		return nil
	})
	if txErr != nil {
		return apperr.From(txErr)
	}
	return nil
}

// CommentIdea 顾客评论/回复共创提议。
func (s *Service) CommentIdea(ctx context.Context, actor Actor, ideaID, content string, parentID *string) (*IdeaCommentRow, *apperr.E) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, apperr.Validation("评论内容不能为空")
	}
	if len([]rune(content)) > 1000 {
		return nil, apperr.Validation("评论内容不能超过 1000 字")
	}
	row, err := s.repo.GetIdeaByID(ctx, ideaID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil {
		return nil, apperr.NotFound("共创提议不存在")
	}
	if row.Status == IdeaStatusArchived {
		return nil, apperr.InvalidStateTransition(row.Status, "comment", "提议已归档，不可评论")
	}
	m, appErr := s.merchantRow(ctx, row.MerchantID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkFeature(ctx, merchantScope(m), featureflag.CoCreationEnabled); appErr != nil {
		return nil, appErr
	}
	if parentID != nil && strings.TrimSpace(*parentID) != "" {
		pid := strings.TrimSpace(*parentID)
		parent, err := s.repo.GetIdeaCommentByID(ctx, pid)
		if err != nil {
			return nil, dbErr(err)
		}
		if parent == nil || parent.IdeaID != row.ID {
			return nil, apperr.NotFound("父评论不存在")
		}
		parentID = &pid
	} else {
		parentID = nil
	}
	now := s.now()
	comment := &IdeaCommentRow{
		ID: newID(), IdeaID: row.ID, UserID: actor.UserID, ParentID: parentID,
		Content: content, CreatedAt: now, UpdatedAt: now,
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.CreateIdeaComment(ctx, comment); err != nil {
			return err
		}
		ev := actor.event("merchant", row.MerchantID, "idea.comment", "idea_comment", comment.ID, nil, map[string]any{
			"idea_id": row.ID, "user_id": actor.UserID, "parent_id": parentID,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return comment, nil
}

// ListMerchantIdeas 商户共创提议列表。
func (s *Service) ListMerchantIdeas(ctx context.Context, access *user.MerchantAccess, status string, page Page) ([]IdeaWithMeta, int64, *apperr.E) {
	if access == nil || access.MerchantID == "" {
		return nil, 0, apperr.Forbidden("没有操作权限")
	}
	f := IdeaFilter{MerchantID: access.MerchantID}
	if strings.TrimSpace(status) != "" {
		dbStatus, ok := mapIdeaStatusFilter(status)
		if !ok {
			return nil, 0, apperr.Validation("status 非法")
		}
		f.Statuses = []string{dbStatus}
	}
	rows, total, err := s.repo.ListIdeas(ctx, f, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	metas, appErr := s.enrichIdeas(ctx, rows, access.UserID)
	if appErr != nil {
		return nil, 0, appErr
	}
	return metas, total, nil
}

// loadMerchantIdea 校验提议存在且属于当前商户。
func (s *Service) loadMerchantIdea(ctx context.Context, access *user.MerchantAccess, ideaID string) (*CoCreationIdeaRow, *apperr.E) {
	row, err := s.repo.GetIdeaByID(ctx, ideaID)
	if err != nil {
		return nil, dbErr(err)
	}
	if row == nil || row.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("共创提议不存在")
	}
	return row, nil
}

// ReplyIdea 商户回复共创提议。
func (s *Service) ReplyIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID, content string) (*IdeaWithMeta, *apperr.E) {
	if appErr := requireOwnerAccess(access); appErr != nil {
		return nil, appErr
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, apperr.Validation("回复内容不能为空")
	}
	if len([]rune(content)) > 2000 {
		return nil, apperr.Validation("回复内容不能超过 2000 字")
	}
	row, appErr := s.loadMerchantIdea(ctx, access, ideaID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkCoCreation(ctx, row.MerchantID); appErr != nil {
		return nil, appErr
	}
	if row.Status == IdeaStatusArchived {
		return nil, apperr.InvalidStateTransition(row.Status, "reply", "提议已归档，不可回复")
	}
	now := s.now()
	before := map[string]any{"reply_body": row.ReplyBody}
	row.ReplyBody = &content
	row.RepliedBy = strCopy(actor.UserID)
	row.RepliedAt = &now
	row.UpdatedAt = now
	row.ProgressUpdatesJSON = appendProgress(row.ProgressUpdatesJSON, map[string]any{
		"status": row.Status, "type": "reply", "note": content, "at": now, "by": actor.UserID,
	})
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateIdea(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "idea.reply", "co_creation_idea", row.ID, before, map[string]any{
			"reply_body": content, "replied_by": actor.UserID, "status": row.Status,
		})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return s.enrichIdea(ctx, row, "")
}

func (s *Service) transitionIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID, target, note string) (*IdeaWithMeta, *apperr.E) {
	if appErr := requireOwnerAccess(access); appErr != nil {
		return nil, appErr
	}
	row, appErr := s.loadMerchantIdea(ctx, access, ideaID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkCoCreation(ctx, row.MerchantID); appErr != nil {
		return nil, appErr
	}
	if !canTransitionIdea(row.Status, target) {
		return nil, apperr.InvalidStateTransition(row.Status, target, "当前状态不支持该操作")
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 1000 {
		return nil, apperr.Validation("备注不能超过 1000 字")
	}
	now := s.now()
	from := row.Status
	row.Status = target
	row.UpdatedAt = now
	if target == IdeaStatusAccepted {
		row.AcceptedAt = &now
	}
	if target == IdeaStatusTrial && note != "" {
		row.TrialNote = &note
	}
	if note != "" {
		row.ReplyBody = &note
		row.RepliedBy = strCopy(actor.UserID)
		row.RepliedAt = &now
	}
	row.ProgressUpdatesJSON = appendProgress(row.ProgressUpdatesJSON, map[string]any{
		"status": target, "note": note, "at": now, "by": actor.UserID,
	})
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateIdea(ctx, row); err != nil {
			return err
		}
		auditAction := "idea." + target
		ev := actor.event("merchant", access.MerchantID, auditAction, "co_creation_idea", row.ID,
			map[string]any{"status": from}, map[string]any{"status": target, "note": note, "by": actor.UserID})
		return audit.Record(ctx, tx, ev)
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return s.enrichIdea(ctx, row, "")
}

// AcceptIdea 商户采纳提议。
func (s *Service) AcceptIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID, note string) (*IdeaWithMeta, *apperr.E) {
	return s.transitionIdea(ctx, actor, access, ideaID, IdeaStatusAccepted, note)
}

// RejectIdea 商户拒绝提议。
func (s *Service) RejectIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID, note string) (*IdeaWithMeta, *apperr.E) {
	return s.transitionIdea(ctx, actor, access, ideaID, IdeaStatusRejected, note)
}

// TrialIdea 商户标记试做（记录试做说明与进度）。
func (s *Service) TrialIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID, note string) (*IdeaWithMeta, *apperr.E) {
	return s.transitionIdea(ctx, actor, access, ideaID, IdeaStatusTrial, note)
}

// LaunchIdea 商户上架提议并关联菜品：必须记录顾客同意（consent_record），否则 422 RULE_VIOLATION。
func (s *Service) LaunchIdea(ctx context.Context, actor Actor, access *user.MerchantAccess, ideaID string, in IdeaLaunchInput) (*IdeaWithMeta, *apperr.E) {
	if appErr := requireOwnerAccess(access); appErr != nil {
		return nil, appErr
	}
	row, appErr := s.loadMerchantIdea(ctx, access, ideaID)
	if appErr != nil {
		return nil, appErr
	}
	if appErr := s.checkCoCreation(ctx, row.MerchantID); appErr != nil {
		return nil, appErr
	}
	consentRecord := strings.TrimSpace(in.ConsentRecord)
	if consentRecord == "" {
		return nil, apperr.RuleViolation("上架/命名需记录顾客同意（consent_record）")
	}
	if len([]rune(consentRecord)) > 1000 {
		return nil, apperr.Validation("consent_record 不能超过 1000 字")
	}
	if !canTransitionIdea(row.Status, IdeaStatusLaunched) {
		return nil, apperr.InvalidStateTransition(row.Status, IdeaStatusLaunched, "当前状态不支持上架")
	}
	dishID := strings.TrimSpace(in.DishID)
	if dishID == "" {
		return nil, apperr.RuleViolation("上架需关联菜品（dish_id）")
	}
	if s.trade == nil {
		return nil, apperr.Internal("")
	}
	dish, err := s.trade.GetDishByID(ctx, dishID)
	if err != nil {
		return nil, dbErr(err)
	}
	if dish == nil || dish.MerchantID != access.MerchantID {
		return nil, apperr.NotFound("菜品不存在")
	}
	note := ""
	if in.Note != nil {
		note = strings.TrimSpace(*in.Note)
	}
	now := s.now()
	from := row.Status
	naming := row.Title
	consent := map[string]any{
		"user_id":               row.UserID,
		"consent_at":            now.Format(time.RFC3339),
		"consent_text_version":  "v1",
		"naming":                naming,
		"consent_record":        consentRecord,
		"recorded_by":           actor.UserID,
		"idea_id":               row.ID,
		"naming_consent_record": consentRecord,
	}
	row.Status = IdeaStatusLaunched
	row.DishID = &dishID
	row.NamingProposal = &naming
	row.NamingConsentRecordJSON = marshalJSON(consent)
	row.UpdatedAt = now
	if note != "" {
		row.ReplyBody = &note
		row.RepliedBy = strCopy(actor.UserID)
		row.RepliedAt = &now
	}
	row.ProgressUpdatesJSON = appendProgress(row.ProgressUpdatesJSON, map[string]any{
		"status": IdeaStatusLaunched, "dish_id": dishID, "note": note, "at": now, "by": actor.UserID,
		"naming": naming, "consent_record": consentRecord,
	})
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		if err := s.repo.UpdateIdea(ctx, row); err != nil {
			return err
		}
		ev := actor.event("merchant", access.MerchantID, "idea.launch", "co_creation_idea", row.ID,
			map[string]any{"status": from},
			map[string]any{
				"status": IdeaStatusLaunched, "dish_id": dishID, "naming_proposal": naming,
				"consent_record": consentRecord, "note": note, "by": actor.UserID,
			})
		if err := audit.Record(ctx, tx, ev); err != nil {
			return err
		}
		m, _ := s.trade.GetMerchantRow(ctx, access.MerchantID)
		var platformID, cityID string
		if m != nil {
			platformID, cityID = m.PlatformID, m.CityID
		}
		props := marshalJSON(map[string]any{
			"idea_id": row.ID, "merchant_id": access.MerchantID, "dish_id": dishID,
			"user_ref": hashUserRef("user", row.UserID),
		})
		dedup := "idea_launched:" + row.ID
		return s.repo.InsertEventLogIgnore(ctx, &EventLogRow{
			ID: newID(), PlatformID: nilIfEmpty(platformID), CityID: nilIfEmpty(cityID),
			MerchantID: nilIfEmpty(access.MerchantID), UserRef: strCopy(hashUserRef("user", row.UserID)),
			Source: "merchant", EventType: "idea_launched", PropertiesJSON: props, OccurredAt: now, DedupKey: &dedup, CreatedAt: now,
		})
	})
	if txErr != nil {
		return nil, apperr.From(txErr)
	}
	return s.enrichIdea(ctx, row, "")
}
