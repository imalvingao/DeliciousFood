package ai

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// CreateKnowledgeInput 是创建知识条目的输入。
type CreateKnowledgeInput struct {
	Category string
	Title    string
	Content  string
	Tags     []string
}

// ReviewKnowledgeInput 是审核知识条目的输入。
type ReviewKnowledgeInput struct {
	Resolution string
	Note       string
}

// ListPublicKnowledge 返回已发布知识条目（需登录；仅 published 对外可见）。
func (s *Service) ListPublicKnowledge(ctx context.Context, actor Actor, category string, page httpapi.Page) ([]httpapi.KnowledgeEntry, int64, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return nil, 0, appErr
	}
	cat := strings.TrimSpace(category)
	if utf8.RuneCountInString(cat) > 64 {
		return nil, 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "category", Message: "长度不能超过 64"})
	}
	rows, total, err := s.repo.ListKnowledge(ctx, []string{KnowledgeStatusPublished}, cat, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	items := make([]httpapi.KnowledgeEntry, 0, len(rows))
	for i := range rows {
		items = append(items, toKnowledgeDTO(&rows[i]))
	}
	return items, total, nil
}

func mapKnowledgeStatusFilter(raw string) ([]string, *apperr.E) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "":
		return nil, nil
	case "draft":
		return []string{KnowledgeStatusDraft}, nil
	case "in_review", "pending_review":
		return []string{KnowledgeStatusPendingReview}, nil
	case "published":
		return []string{KnowledgeStatusPublished}, nil
	case "archived":
		return []string{KnowledgeStatusArchived}, nil
	default:
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "status", Message: "必须为 draft/in_review/published/archived 之一",
		})
	}
}

// AdminListKnowledge 管理端分页查询知识条目（可筛选状态）。
func (s *Service) AdminListKnowledge(ctx context.Context, actor Actor, status, category string, page httpapi.Page) ([]httpapi.KnowledgeEntry, int64, *apperr.E) {
	if _, appErr := s.requireAdmin(ctx, actor); appErr != nil {
		return nil, 0, appErr
	}
	statuses, appErr := mapKnowledgeStatusFilter(status)
	if appErr != nil {
		return nil, 0, appErr
	}
	cat := strings.TrimSpace(category)
	rows, total, err := s.repo.ListKnowledge(ctx, statuses, cat, page.Offset(), page.Limit())
	if err != nil {
		return nil, 0, dbErr(err)
	}
	items := make([]httpapi.KnowledgeEntry, 0, len(rows))
	for i := range rows {
		items = append(items, toKnowledgeDTO(&rows[i]))
	}
	return items, total, nil
}

// CreateKnowledge 创建知识条目（仅平台管理员；初始状态 draft，version=1）。
func (s *Service) CreateKnowledge(ctx context.Context, actor Actor, in CreateKnowledgeInput) (*httpapi.KnowledgeEntry, *apperr.E) {
	role, appErr := s.requireAdmin(ctx, actor)
	if appErr != nil {
		return nil, appErr
	}
	category := strings.TrimSpace(in.Category)
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if category == "" {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "category", Message: "不能为空"})
	}
	if utf8.RuneCountInString(category) > 64 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "category", Message: "长度不能超过 64"})
	}
	if title == "" {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "title", Message: "不能为空"})
	}
	if utf8.RuneCountInString(title) > 200 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "title", Message: "长度不能超过 200"})
	}
	if content == "" {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "content", Message: "不能为空"})
	}
	if utf8.RuneCountInString(content) > 20000 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "content", Message: "长度不能超过 20000"})
	}
	tags, appErr := validateTags(in.Tags)
	if appErr != nil {
		return nil, appErr
	}
	var tagsJSON []byte
	if len(tags) > 0 {
		tagsJSON, _ = json.Marshal(tags)
	}
	platformID, err := s.repo.FirstPlatformID(ctx)
	if err != nil {
		return nil, dbErr(err)
	}
	var platformPtr *string
	if platformID != "" {
		platformPtr = &platformID
	}
	now := s.now()
	entryID := idgen.NewAt(now, nil)
	createdBy := actor.UserID
	row := &KnowledgeEntryRow{
		ID:         entryID,
		PlatformID: platformPtr,
		Category:   category,
		Title:      title,
		ContentMD:  content,
		TagsJSON:   tagsJSON,
		Status:     KnowledgeStatusDraft,
		Version:    1,
		CreatedBy:  &createdBy,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	auditActor := actor
	if role != "" {
		auditActor.Role = role
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.CreateKnowledge(txCtx, row); err != nil {
			return err
		}
		scopeID := ""
		if platformPtr != nil {
			scopeID = *platformPtr
		}
		ev := s.auditEvent(auditActor, ScopePlatform, scopeID, AuditActionKnowledgeNew, "knowledge_entry", entryID, nil, map[string]any{
			"knowledge_id": entryID,
			"category":     category,
			"title":        title,
			"status":       KnowledgeStatusDraft,
			"version":      1,
		})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetKnowledge(ctx, entryID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("知识条目不存在")
	}
	dto := toKnowledgeDTO(fresh)
	return &dto, nil
}

func validateTags(tags []string) ([]string, *apperr.E) {
	if len(tags) == 0 {
		return nil, nil
	}
	if len(tags) > 20 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "tags", Message: "最多 20 个标签"})
	}
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		v := strings.TrimSpace(t)
		if v == "" {
			return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "tags", Message: "不能包含空标签"})
		}
		if utf8.RuneCountInString(v) > 32 {
			return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "tags", Message: "单个标签长度不能超过 32"})
		}
		if seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) loadKnowledgeAdmin(ctx context.Context, actor Actor, id string) (*KnowledgeEntryRow, string, *apperr.E) {
	role, appErr := s.requireAdmin(ctx, actor)
	if appErr != nil {
		return nil, "", appErr
	}
	row, err := s.repo.GetKnowledge(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, "", dbErr(err)
	}
	if row == nil {
		return nil, "", apperr.NotFound("知识条目不存在")
	}
	return row, role, nil
}

func knowledgeScopeID(row *KnowledgeEntryRow) string {
	if row.PlatformID != nil {
		return *row.PlatformID
	}
	return ""
}

// ReviewKnowledge 审核知识条目（draft/pending_review 之间流转，不直接发布）。
func (s *Service) ReviewKnowledge(ctx context.Context, actor Actor, id string, in ReviewKnowledgeInput) (*httpapi.KnowledgeEntry, *apperr.E) {
	resolution := strings.ToLower(strings.TrimSpace(in.Resolution))
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 500 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "note", Message: "长度不能超过 500"})
	}
	var target string
	switch resolution {
	case "approve", "restore":
		target = KnowledgeStatusPendingReview
	case "reject", "reject_content", "uphold":
		target = KnowledgeStatusDraft
	case "hide":
		target = KnowledgeStatusArchived
	default:
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "resolution", Message: "必须为 approve/hide/reject/reject_content/restore/uphold 之一",
		})
	}
	row, role, appErr := s.loadKnowledgeAdmin(ctx, actor, id)
	if appErr != nil {
		return nil, appErr
	}
	from := row.Status
	if from == KnowledgeStatusArchived {
		return nil, apperr.InvalidStateTransition(from, target, "")
	}
	switch resolution {
	case "approve", "restore":
		if from != KnowledgeStatusDraft && from != KnowledgeStatusPendingReview {
			return nil, apperr.InvalidStateTransition(from, target, "")
		}
	case "reject", "reject_content", "uphold":
		if from != KnowledgeStatusDraft && from != KnowledgeStatusPendingReview {
			return nil, apperr.InvalidStateTransition(from, target, "")
		}
	case "hide":
		if from != KnowledgeStatusDraft && from != KnowledgeStatusPendingReview && from != KnowledgeStatusPublished {
			return nil, apperr.InvalidStateTransition(from, target, "")
		}
	}
	now := s.now()
	reviewer := actor.UserID
	row.Status = target
	row.ReviewedBy = &reviewer
	row.ReviewedAt = &now
	row.UpdatedAt = now
	auditActor := actor
	if role != "" {
		auditActor.Role = role
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.UpdateKnowledge(txCtx, row); err != nil {
			return err
		}
		after := map[string]any{
			"knowledge_id": row.ID,
			"status":       target,
			"resolution":   resolution,
			"reviewed_by":  reviewer,
		}
		if note != "" {
			after["note"] = note
		}
		ev := s.auditEvent(auditActor, ScopePlatform, knowledgeScopeID(row), AuditActionKnowledgeRev, "knowledge_entry", row.ID, map[string]any{
			"status": from,
		}, after)
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetKnowledge(ctx, row.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("知识条目不存在")
	}
	dto := toKnowledgeDTO(fresh)
	return &dto, nil
}

// PublishKnowledge 发布知识条目（仅 pending_review 可发布；version+1）。
func (s *Service) PublishKnowledge(ctx context.Context, actor Actor, id string) (*httpapi.KnowledgeEntry, *apperr.E) {
	row, role, appErr := s.loadKnowledgeAdmin(ctx, actor, id)
	if appErr != nil {
		return nil, appErr
	}
	if row.Status != KnowledgeStatusPendingReview {
		return nil, apperr.InvalidStateTransition(row.Status, KnowledgeStatusPublished, "仅待审核知识条目可发布")
	}
	now := s.now()
	from := row.Status
	row.Status = KnowledgeStatusPublished
	row.PublishedAt = &now
	row.Version = row.Version + 1
	row.UpdatedAt = now
	auditActor := actor
	if role != "" {
		auditActor.Role = role
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.UpdateKnowledge(txCtx, row); err != nil {
			return err
		}
		ev := s.auditEvent(auditActor, ScopePlatform, knowledgeScopeID(row), AuditActionKnowledgePub, "knowledge_entry", row.ID,
			map[string]any{"status": from, "version": row.Version - 1},
			map[string]any{"knowledge_id": row.ID, "status": KnowledgeStatusPublished, "version": row.Version})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetKnowledge(ctx, row.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("知识条目不存在")
	}
	dto := toKnowledgeDTO(fresh)
	return &dto, nil
}

// ArchiveKnowledge 归档知识条目。
func (s *Service) ArchiveKnowledge(ctx context.Context, actor Actor, id string) (*httpapi.KnowledgeEntry, *apperr.E) {
	row, role, appErr := s.loadKnowledgeAdmin(ctx, actor, id)
	if appErr != nil {
		return nil, appErr
	}
	from := row.Status
	if from == KnowledgeStatusArchived {
		return nil, apperr.InvalidStateTransition(from, KnowledgeStatusArchived, "")
	}
	now := s.now()
	row.Status = KnowledgeStatusArchived
	row.UpdatedAt = now
	auditActor := actor
	if role != "" {
		auditActor.Role = role
	}
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.UpdateKnowledge(txCtx, row); err != nil {
			return err
		}
		ev := s.auditEvent(auditActor, ScopePlatform, knowledgeScopeID(row), AuditActionKnowledgeArc, "knowledge_entry", row.ID,
			map[string]any{"status": from},
			map[string]any{"knowledge_id": row.ID, "status": KnowledgeStatusArchived})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetKnowledge(ctx, row.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("知识条目不存在")
	}
	dto := toKnowledgeDTO(fresh)
	return &dto, nil
}
