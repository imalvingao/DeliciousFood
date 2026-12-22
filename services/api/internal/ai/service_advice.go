package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// CreateAdviceInput 是创建 AI 生成任务的输入。
type CreateAdviceInput struct {
	AssistantType string
	TaskType      string
	ScopeType     string
	ScopeID       string
	InputRefs     []string
	Constraints   map[string]any
}

// ListAdviceFilter 是建议列表过滤条件。
type ListAdviceFilter struct {
	ScopeType     string
	ScopeID       string
	AssistantType string
	Status        string
}

// FeedbackInput 是人工反馈输入。
type FeedbackInput struct {
	Adopted    bool
	EffectNote string
	Rating     int
}

const (
	promptVersionV1 = "v1"
	maxIdempotency  = 100
)

// CreateAdvice 校验请求并受理生成任务（写 generation_job + outbox + 审计），返回 job_id 与状态。
// 相同幂等键且请求一致时重放首次结果；请求不一致返回 409 IDEMPOTENCY_CONFLICT。
func (s *Service) CreateAdvice(ctx context.Context, actor Actor, in CreateAdviceInput, rawIdempotencyKey string) (string, string, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return "", "", appErr
	}
	def, appErr := ResolveTask(in.AssistantType, in.TaskType)
	if appErr != nil {
		return "", "", appErr
	}
	scopeType := strings.ToLower(strings.TrimSpace(in.ScopeType))
	if appErr := ValidateScopeForTask(def, scopeType); appErr != nil {
		return "", "", appErr
	}
	scopeID := strings.TrimSpace(in.ScopeID)
	inputRefs, appErr := validateInputRefs(in.InputRefs)
	if appErr != nil {
		return "", "", appErr
	}
	constraints := sanitizeConstraints(in.Constraints)
	constraintsJSON, err := marshalOptionalJSON(constraints)
	if err != nil {
		return "", "", httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "constraints", Message: "无法序列化"})
	}
	if len(constraintsJSON) > 16*1024 {
		return "", "", httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "constraints", Message: "约束内容过大"})
	}

	rs, appErr := s.resolveScope(ctx, scopeType, scopeID)
	if appErr != nil {
		return "", "", appErr
	}
	role, appErr := s.authorizeScope(ctx, actor, scopeType, scopeID, false)
	if appErr != nil {
		return "", "", appErr
	}
	if def.Assistant == AssistantKnowledge {
		// 知识摘要跨商户聚合，仅平台管理员可发起（不受 ai.* 助手开关控制）。
		role, appErr = s.requireAdmin(ctx, actor)
		if appErr != nil {
			return "", "", appErr
		}
	} else if appErr := s.checkScopeFeature(ctx, rs, def.Assistant); appErr != nil {
		return "", "", appErr
	}
	actor.Role = role

	inputRefsJSON, _ := json.Marshal(inputRefs)
	if inputRefs == nil {
		inputRefsJSON = []byte("[]")
	}
	hashBytes, _ := json.Marshal(map[string]any{
		"assistant_type": def.Assistant,
		"task_type":      def.Name,
		"scope_type":     scopeType,
		"scope_id":       scopeID,
		"input_refs":     inputRefs,
		"constraints":    constraints,
	})
	sum := sha256.Sum256(hashBytes)
	inputHash := hex.EncodeToString(sum[:])

	now := s.now()
	rawKey := strings.TrimSpace(rawIdempotencyKey)
	hasIdemKey := rawKey != ""
	var storedKey string
	if hasIdemKey {
		storedKey = buildIdempotencyKey(actor.UserID, rawKey)
		existing, err := s.repo.GetGenerationJobByIdempotencyKey(ctx, storedKey)
		if err != nil {
			return "", "", dbErr(err)
		}
		if existing != nil {
			return s.replayExistingJob(existing, def, scopeType, scopeID, inputHash)
		}
	}

	// 每日配额（按作用域，UTC 自然日）。
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.Add(24 * time.Hour)
	count, err := s.repo.CountJobsInWindow(ctx, scopeType, scopeID, dayStart, dayEnd)
	if err != nil {
		return "", "", dbErr(err)
	}
	if count >= int64(s.dailyQuota) {
		retryAfter := int(dayEnd.Sub(now).Seconds())
		if retryAfter <= 0 {
			retryAfter = 1
		}
		return "", "", apperr.RateLimited(retryAfter, "今日 AI 生成次数已达上限，请明日再试")
	}

	jobID := idgen.NewAt(now, nil)
	if !hasIdemKey {
		storedKey = "job:" + jobID
	}
	if len(storedKey) > 191 {
		// 极端情况下退化为哈希（列宽 191）。
		h := sha256.Sum256([]byte(storedKey))
		storedKey = "h:" + hex.EncodeToString(h[:])
	}
	promptVersion := promptVersionV1
	job := &GenerationJobRow{
		ID:              jobID,
		ScopeType:       scopeType,
		ScopeID:         scopeID,
		AssistantType:   def.Assistant,
		TaskType:        def.Name,
		InputRefsJSON:   inputRefsJSON,
		ConstraintsJSON: constraintsJSON,
		InputHash:       &inputHash,
		Status:          JobStatusQueued,
		PromptVersion:   &promptVersion,
		IdempotencyKey:  storedKey,
		RequestedBy:     &actor.UserID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	outboxPayload, _ := json.Marshal(map[string]any{"job_id": jobID})
	outboxID := idgen.NewAt(now, nil)

	var replayOf *GenerationJobRow
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.CreateGenerationJob(txCtx, job); err != nil {
			if dberr.IsDuplicate(err) && hasIdemKey {
				existing, ferr := s.repo.GetGenerationJobByIdempotencyKey(txCtx, storedKey)
				if ferr != nil {
					return ferr
				}
				if existing != nil {
					replayOf = existing
					return errReplaySignal
				}
			}
			return err
		}
		if err := s.repo.InsertOutboxTask(txCtx, outboxID, TaskAIGenerate, "generation_job", jobID, outboxPayload, TaskAIGenerate+":"+jobID, 3, now); err != nil {
			return err
		}
		ev := s.auditEvent(actor, scopeType, scopeID, AuditActionCreate, "generation_job", jobID, nil, map[string]any{
			"job_id":         jobID,
			"assistant_type": def.Assistant,
			"task_type":      def.Name,
			"status":         JobStatusQueued,
			"input_refs":     inputRefs,
		})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		if txErr == errReplaySignal && replayOf != nil {
			return s.replayExistingJob(replayOf, def, scopeType, scopeID, inputHash)
		}
		if hasIdemKey && dberr.IsDuplicate(txErr) {
			existing, err := s.repo.GetGenerationJobByIdempotencyKey(ctx, storedKey)
			if err == nil && existing != nil {
				return s.replayExistingJob(existing, def, scopeType, scopeID, inputHash)
			}
		}
		if ae, ok := txErr.(*apperr.E); ok {
			return "", "", ae
		}
		return "", "", dbErr(txErr)
	}
	return jobID, JobStatusQueued, nil
}

var errReplaySignal = fmt.Errorf("ai: replay existing job")

func buildIdempotencyKey(userID, rawKey string) string {
	if len(rawKey) > maxIdempotency {
		h := sha256.Sum256([]byte(rawKey))
		rawKey = hex.EncodeToString(h[:])
	}
	return "u:" + userID + ":k:" + rawKey
}

func (s *Service) replayExistingJob(existing *GenerationJobRow, def TaskDef, scopeType, scopeID, inputHash string) (string, string, *apperr.E) {
	if existing.InputHash == nil || *existing.InputHash != inputHash ||
		existing.ScopeType != scopeType || existing.ScopeID != scopeID ||
		existing.AssistantType != def.Assistant || existing.TaskType != def.Name {
		return "", "", apperr.IdempotencyConflict("")
	}
	return existing.ID, mapJobStatusToAccepted(existing.Status), nil
}

func mapJobStatusToAccepted(status string) string {
	switch status {
	case JobStatusQueued:
		return "queued"
	case JobStatusRunning:
		return "running"
	default:
		return "accepted"
	}
}

func validateInputRefs(refs []string) ([]string, *apperr.E) {
	if len(refs) == 0 {
		return nil, nil
	}
	if len(refs) > 20 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "input_refs", Message: "最多 20 项"})
	}
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		v := strings.TrimSpace(r)
		if v == "" {
			return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "input_refs", Message: "不能包含空值"})
		}
		if len(v) > 64 {
			return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "input_refs", Message: "单项长度不能超过 64"})
		}
		out = append(out, v)
	}
	return out, nil
}

func marshalOptionalJSON(v map[string]any) ([]byte, error) {
	if len(v) == 0 {
		return nil, nil
	}
	return json.Marshal(v)
}

// ListAdvice 返回当前主体可见的 AI 建议分页列表。
func (s *Service) ListAdvice(ctx context.Context, actor Actor, filter ListAdviceFilter, page httpapi.Page) ([]httpapi.AiAdvice, int64, *apperr.E) {
	allAccess, access, _, appErr := s.listAccess(ctx, actor)
	if appErr != nil {
		return nil, 0, appErr
	}
	st := strings.ToLower(strings.TrimSpace(filter.ScopeType))
	if st != "" && !isScopeType(st) {
		return nil, 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "scope_type", Message: "必须为 merchant/city/platform 之一"})
	}
	at := normalizeAssistant(filter.AssistantType)
	if at != "" && !isAssistant(at) {
		return nil, 0, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "assistant_type", Message: "必须为 material/business/city/knowledge 之一"})
	}
	statuses, emptyResult, appErr := mapStatusParam(filter.Status)
	if appErr != nil {
		return nil, 0, appErr
	}
	if emptyResult {
		return []httpapi.AiAdvice{}, 0, nil
	}
	rows, total, err := s.repo.ListAdvice(ctx, AdviceFilter{
		ScopeType:        st,
		ScopeID:          strings.TrimSpace(filter.ScopeID),
		AssistantType:    at,
		Statuses:         statuses,
		AllAccess:        allAccess,
		ExcludeKnowledge: !allAccess,
		Access:           access,
		Offset:           page.Offset(),
		Limit:            page.PageSize,
	})
	if err != nil {
		return nil, 0, dbErr(err)
	}
	items := make([]httpapi.AiAdvice, 0, len(rows))
	for i := range rows {
		items = append(items, toAdviceDTO(&rows[i]))
	}
	return items, total, nil
}

func mapStatusParam(raw string) (statuses []string, emptyResult bool, appErr *apperr.E) {
	st := strings.ToLower(strings.TrimSpace(raw))
	switch st {
	case "":
		return nil, false, nil
	case AdviceStatusGenerated, AdviceStatusApproved, AdviceStatusRejected, AdviceStatusExpired:
		return []string{st}, false, nil
	case "succeeded":
		return []string{AdviceStatusGenerated, AdviceStatusApproved, AdviceStatusRejected}, false, nil
	case "failed":
		return []string{AdviceStatusFailed, AdviceStatusExpired}, false, nil
	case "queued", "running":
		// 建议列表仅返回已生成记录，未完成任务通过任务 ID 查询详情。
		return nil, true, nil
	case "pending":
		return []string{AdviceStatusGenerated}, false, nil
	default:
		return nil, false, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "status", Message: "不支持的状态过滤值"})
	}
}

// GetAdvice 返回 AI 建议详情：支持建议 ID，也支持 generation_job ID（未完成时返回 queued/running/failed）。
func (s *Service) GetAdvice(ctx context.Context, actor Actor, id string) (*httpapi.AiAdvice, *apperr.E) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "id", Message: "不能为空"})
	}
	if advice, err := s.repo.GetAdvice(ctx, id); err != nil {
		return nil, dbErr(err)
	} else if advice != nil {
		if _, appErr := s.authorizeAdvice(ctx, actor, advice.AssistantType, advice.ScopeType, advice.ScopeID, false); appErr != nil {
			return nil, appErr
		}
		dto := toAdviceDTO(advice)
		return &dto, nil
	}
	job, err := s.repo.GetGenerationJob(ctx, id)
	if err != nil {
		return nil, dbErr(err)
	}
	if job == nil {
		return nil, apperr.NotFound("AI 建议不存在")
	}
	if _, appErr := s.authorizeAdvice(ctx, actor, job.AssistantType, job.ScopeType, job.ScopeID, false); appErr != nil {
		return nil, appErr
	}
	if job.AdviceID != nil && *job.AdviceID != "" {
		if advice, err := s.repo.GetAdvice(ctx, *job.AdviceID); err != nil {
			return nil, dbErr(err)
		} else if advice != nil {
			dto := toAdviceDTO(advice)
			return &dto, nil
		}
	}
	dto := syntheticAdviceDTO(job)
	return &dto, nil
}

func (s *Service) authorizeAdvice(ctx context.Context, actor Actor, assistant, scopeType, scopeID string, needOwner bool) (string, *apperr.E) {
	if assistant == AssistantKnowledge {
		return s.requireAdmin(ctx, actor)
	}
	return s.authorizeScope(ctx, actor, scopeType, scopeID, needOwner)
}

// resolveAdviceForAction 定位待操作的建议并完成权限校验；支持传入生成任务 ID。
func (s *Service) resolveAdviceForAction(ctx context.Context, actor Actor, id, action string, needOwner bool) (*AdviceRow, string, *apperr.E) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "", httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "id", Message: "不能为空"})
	}
	advice, err := s.repo.GetAdvice(ctx, id)
	if err != nil {
		return nil, "", dbErr(err)
	}
	if advice == nil {
		job, jerr := s.repo.GetGenerationJob(ctx, id)
		if jerr != nil {
			return nil, "", dbErr(jerr)
		}
		if job == nil {
			return nil, "", apperr.NotFound("AI 建议不存在")
		}
		role, appErr := s.authorizeAdvice(ctx, actor, job.AssistantType, job.ScopeType, job.ScopeID, needOwner)
		if appErr != nil {
			return nil, "", appErr
		}
		actor.Role = role
		if job.AdviceID != nil && *job.AdviceID != "" {
			advice, err = s.repo.GetAdvice(ctx, *job.AdviceID)
			if err != nil {
				return nil, "", dbErr(err)
			}
		}
		if advice == nil {
			return nil, job.Status, apperr.InvalidStateTransition(job.Status, action, "生成任务尚未完成，无法执行该操作")
		}
	}
	role, appErr := s.authorizeAdvice(ctx, actor, advice.AssistantType, advice.ScopeType, advice.ScopeID, needOwner)
	if appErr != nil {
		return nil, "", appErr
	}
	actor.Role = role
	return advice, advice.Status, nil
}

// ApproveAdvice 人工审批通过（仅 generated → approved），写 approved_by 与审计；不触碰任何业务表。
func (s *Service) ApproveAdvice(ctx context.Context, actor Actor, id, note string) (*httpapi.AiAdvice, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return nil, appErr
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 500 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "note", Message: "长度不能超过 500"})
	}
	advice, current, appErr := s.resolveAdviceForAction(ctx, actor, id, AdviceStatusApproved, true)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	actor.Role = s.roleForAdvice(actor, advice)
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		affected, err := s.repo.ApproveAdvice(txCtx, advice.ID, actor.UserID, now, now)
		if err != nil {
			return err
		}
		if affected == 0 {
			return apperr.InvalidStateTransition(current, AdviceStatusApproved, "")
		}
		after := map[string]any{"status": AdviceStatusApproved, "approved_by": actor.UserID}
		if note != "" {
			after["note"] = note
		}
		ev := s.auditEvent(actor, advice.ScopeType, advice.ScopeID, AuditActionApprove, "ai_advice", advice.ID, map[string]any{
			"status": current,
		}, after)
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		if ae, ok := txErr.(*apperr.E); ok {
			return nil, ae
		}
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetAdvice(ctx, advice.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("AI 建议不存在")
	}
	dto := toAdviceDTO(fresh)
	return &dto, nil
}

// RejectAdvice 人工拒绝（仅 generated → rejected），要求原因说明，写审计。
func (s *Service) RejectAdvice(ctx context.Context, actor Actor, id, reason string) (*httpapi.AiAdvice, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return nil, appErr
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "reason", Message: "不能为空"})
	}
	if utf8.RuneCountInString(reason) > 500 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "reason", Message: "长度不能超过 500"})
	}
	advice, current, appErr := s.resolveAdviceForAction(ctx, actor, id, AdviceStatusRejected, true)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now()
	actor.Role = s.roleForAdvice(actor, advice)
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		affected, err := s.repo.RejectAdvice(txCtx, advice.ID, reason, now)
		if err != nil {
			return err
		}
		if affected == 0 {
			return apperr.InvalidStateTransition(current, AdviceStatusRejected, "")
		}
		ev := s.auditEvent(actor, advice.ScopeType, advice.ScopeID, AuditActionReject, "ai_advice", advice.ID, map[string]any{
			"status": current,
		}, map[string]any{"status": AdviceStatusRejected, "reject_reason": reason})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		if ae, ok := txErr.(*apperr.E); ok {
			return nil, ae
		}
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetAdvice(ctx, advice.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("AI 建议不存在")
	}
	dto := toAdviceDTO(fresh)
	return &dto, nil
}

// FeedbackAdvice 记录人工采纳与实际效果反馈（不改变建议状态），写审计。
func (s *Service) FeedbackAdvice(ctx context.Context, actor Actor, id string, in FeedbackInput) (*httpapi.AiAdvice, *apperr.E) {
	if appErr := s.requireUser(actor); appErr != nil {
		return nil, appErr
	}
	note := strings.TrimSpace(in.EffectNote)
	if utf8.RuneCountInString(note) > 1000 {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "effect_note", Message: "长度不能超过 1000"})
	}
	if in.Rating != 0 && (in.Rating < 1 || in.Rating > 5) {
		return nil, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{Field: "rating", Message: "评分必须在 1-5 之间"})
	}
	advice, _, appErr := s.resolveAdviceForAction(ctx, actor, id, "feedback", false)
	if appErr != nil {
		return nil, appErr
	}
	if advice.Status == AdviceStatusFailed || advice.Status == AdviceStatusExpired {
		return nil, apperr.InvalidStateTransition(advice.Status, "feedback", "")
	}
	now := s.now()
	feedback := map[string]any{
		"adopted":      in.Adopted,
		"effect_note":  note,
		"submitted_by": actor.UserID,
		"submitted_at": now.Format(time.RFC3339),
	}
	if in.Rating > 0 {
		feedback["rating"] = in.Rating
	}
	feedbackJSON, err := json.Marshal(feedback)
	if err != nil {
		return nil, apperr.Internal("")
	}
	actor.Role = s.roleForAdvice(actor, advice)
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		if err := s.repo.UpdateAdviceFeedback(txCtx, advice.ID, feedbackJSON, now); err != nil {
			return err
		}
		before := map[string]any{"status": advice.Status}
		if len(advice.FeedbackJSON) > 0 {
			var old map[string]any
			if json.Unmarshal(advice.FeedbackJSON, &old) == nil && old != nil {
				before["feedback"] = old
			}
		}
		ev := s.auditEvent(actor, advice.ScopeType, advice.ScopeID, AuditActionFeedback, "ai_advice", advice.ID, before, map[string]any{
			"status":   advice.Status,
			"feedback": feedback,
		})
		return audit.Record(txCtx, tx, ev)
	})
	if txErr != nil {
		if ae, ok := txErr.(*apperr.E); ok {
			return nil, ae
		}
		return nil, dbErr(txErr)
	}
	fresh, err := s.repo.GetAdvice(ctx, advice.ID)
	if err != nil {
		return nil, dbErr(err)
	}
	if fresh == nil {
		return nil, apperr.NotFound("AI 建议不存在")
	}
	dto := toAdviceDTO(fresh)
	return &dto, nil
}

// roleForAdvice 解析用于审计的角色（保留 resolveAdviceForAction 设置的角色，否则用会话主角色）。
func (s *Service) roleForAdvice(actor Actor, advice *AdviceRow) string {
	if strings.TrimSpace(actor.Role) != "" {
		return actor.Role
	}
	if advice != nil && advice.AssistantType == AssistantKnowledge {
		return "platform_admin"
	}
	return "user"
}
