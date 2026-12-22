package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

const (
	degradeReasonProviderError = "provider_error"
	degradeReasonInvalidOutput = "invalid_output"
	degradeReasonScopeNotFound = "scope_not_found"
	degradeReasonInvalidTask   = "invalid_task"
)

// ProcessGenerationJob 是 outbox 任务 ai.generate 的执行入口：
// 读取只读经营数据构造证据窗口，调用统一 Provider 生成建议并落库 ai_advice、更新 generation_job。
// 生成过程绝不修改库存、价格、功能开关、内容等业务数据；AI 调用失败或输出非法时降级为模板化结果。
func (s *Service) ProcessGenerationJob(ctx context.Context, jobID string) error {
	if s.repo == nil {
		return fmt.Errorf("ai: repo 未初始化")
	}
	job, err := s.repo.GetGenerationJob(ctx, jobID)
	if err != nil {
		return err
	}
	if job == nil {
		return fmt.Errorf("ai: generation_job %s 不存在", jobID)
	}
	if isJobTerminal(job.Status) {
		return nil
	}
	now := s.now()
	if err := s.repo.MarkGenerationJobRunning(ctx, job.ID, now, now); err != nil {
		return err
	}

	def, appErr := ResolveTask(job.AssistantType, job.TaskType)
	if appErr != nil {
		return s.failGenerationJob(ctx, job, degradeReasonInvalidTask, now)
	}
	windowDays := def.WindowDays
	if windowDays <= 0 {
		windowDays = 14
	}
	to := now
	from := now.Add(-time.Duration(windowDays) * 24 * time.Hour)
	ev := EvidenceWindow{
		WindowStart: from.UTC().Format(time.RFC3339),
		WindowEnd:   to.UTC().Format(time.RFC3339),
	}

	found, err := s.scopeExists(ctx, job.ScopeType, job.ScopeID)
	if err != nil {
		return err
	}
	if !found {
		return s.failGenerationJob(ctx, job, degradeReasonScopeNotFound, now)
	}

	data, sampleSize, err := s.collectEvidenceData(ctx, def, job.ScopeType, job.ScopeID, from, to)
	if err != nil {
		return err
	}
	ev.SampleSize = sampleSize

	refs := decodeJSONStrings(job.InputRefsJSON)
	constraints := sanitizeConstraints(decodeJSONMap(job.ConstraintsJSON))
	req := GenerateRequest{
		TaskType:      def.Name,
		AssistantType: def.Assistant,
		Scope:         ScopeRef{Type: job.ScopeType, ID: job.ScopeID},
		InputRefs:     refs,
		Evidence:      ev,
		Constraints:   constraints,
		Data:          data,
		PromptVersion: promptVersionV1,
	}

	out, providerName, modelRef, degraded, degradeReason, tokensIn, tokensOut, costFen, retryCount := s.generateWithFallback(ctx, job, def, req)
	// 权威证据窗口由服务端覆盖，避免模型篡改样本量与窗口。
	out["evidence"] = ev.ToMap()
	out["task_type"] = def.Name
	if err := ValidateOutput(def.Name, out); err != nil {
		// 模板输出仍未通过校验属内部实现问题，标记任务失败并返回错误由 outbox 重试。
		if ferr := s.failGenerationJob(ctx, job, "invalid_template_output", now); ferr != nil {
			return ferr
		}
		return fmt.Errorf("ai: 输出校验失败: %w", err)
	}

	now = s.now()
	adviceID := idgen.NewAt(now, nil)
	outputJSON, err := json.Marshal(out)
	if err != nil {
		return err
	}
	evidenceJSON, err := json.Marshal(ev.ToMap())
	if err != nil {
		return err
	}
	status := JobStatusSucceeded
	var errMsg *string
	if degraded {
		status = JobStatusDegraded
		if degradeReason != "" {
			r := degradeReason
			errMsg = &r
		}
	}
	provPtr := stringPtr(providerName)
	modelPtr := stringPtr(modelRef)
	advice := &AdviceRow{
		ID:                 adviceID,
		ScopeType:          job.ScopeType,
		ScopeID:            job.ScopeID,
		AssistantType:      def.Assistant,
		TaskType:           def.Name,
		InputRefsJSON:      job.InputRefsJSON,
		OutputJSON:         outputJSON,
		EvidenceWindowJSON: evidenceJSON,
		Provider:           provPtr,
		ModelRef:           modelPtr,
		Status:             AdviceStatusGenerated,
		GenerationJobID:    &job.ID,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	job.AdviceID = &adviceID
	job.Status = status
	job.Provider = provPtr
	job.ModelRef = modelPtr
	job.TokensIn = tokensIn
	job.TokensOut = tokensOut
	job.CostFen = costFen
	job.ErrorMessage = errMsg
	job.RetryCount = retryCount
	job.FinishedAt = &now
	job.UpdatedAt = now

	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		fresh, err := s.repo.GetGenerationJob(txCtx, job.ID)
		if err != nil {
			return err
		}
		if fresh == nil {
			return fmt.Errorf("ai: generation_job %s 不存在", job.ID)
		}
		if isJobTerminal(fresh.Status) {
			return nil
		}
		if err := s.repo.CreateAdvice(txCtx, advice); err != nil {
			return err
		}
		if err := s.repo.FinishGenerationJob(txCtx, job); err != nil {
			return err
		}
		evt := audit.Event{
			ActorID:    "ai-worker",
			ActorType:  audit.ActorTypeSystem,
			ActorRole:  "system",
			ScopeType:  job.ScopeType,
			ScopeID:    job.ScopeID,
			Action:     AuditActionGenerated,
			TargetType: "ai_advice",
			TargetID:   adviceID,
			After: map[string]any{
				"job_id":         job.ID,
				"advice_id":      adviceID,
				"assistant_type": def.Assistant,
				"task_type":      def.Name,
				"status":         status,
				"degraded":       degraded,
				"provider":       providerName,
				"model_ref":      modelRef,
				"sample_size":    ev.SampleSize,
				"tokens_in":      tokensIn,
				"tokens_out":     tokensOut,
			},
		}
		return audit.Record(txCtx, tx, evt)
	})
	if txErr != nil {
		return txErr
	}
	s.logger.Info("ai generation finished",
		"job_id", job.ID, "advice_id", adviceID, "task_type", def.Name,
		"status", status, "degraded", degraded, "provider", providerName, "sample_size", ev.SampleSize)
	return nil
}

func isJobTerminal(status string) bool {
	switch status {
	case JobStatusSucceeded, JobStatusDegraded, JobStatusFailed:
		return true
	default:
		return false
	}
}

func (s *Service) failGenerationJob(ctx context.Context, job *GenerationJobRow, reason string, now time.Time) error {
	job.Status = JobStatusFailed
	r := reason
	job.ErrorMessage = &r
	job.AdviceID = nil
	job.FinishedAt = &now
	job.UpdatedAt = now
	txErr := s.withTx(ctx, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		fresh, err := s.repo.GetGenerationJob(txCtx, job.ID)
		if err != nil {
			return err
		}
		if fresh == nil || isJobTerminal(fresh.Status) {
			return nil
		}
		if err := s.repo.FinishGenerationJob(txCtx, job); err != nil {
			return err
		}
		evt := audit.Event{
			ActorID:    "ai-worker",
			ActorType:  audit.ActorTypeSystem,
			ActorRole:  "system",
			ScopeType:  job.ScopeType,
			ScopeID:    job.ScopeID,
			Action:     AuditActionGenerated,
			TargetType: "generation_job",
			TargetID:   job.ID,
			After: map[string]any{
				"job_id":        job.ID,
				"status":        JobStatusFailed,
				"error_message": reason,
			},
		}
		return audit.Record(txCtx, tx, evt)
	})
	if txErr != nil {
		return txErr
	}
	s.logger.Warn("ai generation failed", "job_id", job.ID, "reason", reason)
	return nil
}

func (s *Service) scopeExists(ctx context.Context, scopeType, scopeID string) (bool, error) {
	switch scopeType {
	case ScopeMerchant:
		_, _, found, err := s.repo.MerchantScope(ctx, scopeID)
		return found, err
	case ScopeCity:
		_, found, err := s.repo.CityPlatform(ctx, scopeID)
		return found, err
	case ScopePlatform:
		return s.repo.PlatformExists(ctx, scopeID)
	default:
		return false, nil
	}
}

// collectEvidenceData 只读采集各助手任务所需的数据；返回的 sampleSize 作为证据窗口样本量。
func (s *Service) collectEvidenceData(ctx context.Context, def TaskDef, scopeType, scopeID string, from, to time.Time) (map[string]any, int, error) {
	data := map[string]any{}
	switch def.Assistant {
	case AssistantMaterial:
		dishes, err := s.repo.ActiveDishes(ctx, scopeID)
		if err != nil {
			return nil, 0, err
		}
		sessionCount, err := s.repo.PublishedSessionCount(ctx, scopeID)
		if err != nil {
			return nil, 0, err
		}
		dishCount, err := s.repo.ActiveDishCount(ctx, scopeID)
		if err != nil {
			return nil, 0, err
		}
		data["dishes"] = dishMapList(dishes)
		data["active_session_count"] = sessionCount
		data["active_dish_count"] = dishCount
		sample := int(dishCount)
		if sample <= 0 {
			sample = int(sessionCount)
		}
		return data, sample, nil

	case AssistantBusiness:
		dishes, err := s.repo.ActiveDishes(ctx, scopeID)
		if err != nil {
			return nil, 0, err
		}
		sales, err := s.repo.MerchantDishSalesInWindow(ctx, scopeID, from, to)
		if err != nil {
			return nil, 0, err
		}
		bookings, err := s.repo.MerchantBookingsInWindow(ctx, scopeID, from, to)
		if err != nil {
			return nil, 0, err
		}
		peakHour, hasPeak, err := s.repo.MerchantPeakHour(ctx, scopeID, from, to)
		if err != nil {
			return nil, 0, err
		}
		salesMap := map[string]any{}
		for _, row := range sales {
			salesMap[row.DishID] = row.Qty
		}
		data["dishes"] = dishMapList(dishes)
		data["sales"] = salesMap
		data["booking_count"] = bookings
		if hasPeak {
			data["peak_hour"] = peakHour
		}
		return data, int(bookings), nil

	case AssistantCity:
		bookings, err := s.repo.CityBookingsInWindow(ctx, scopeID, from, to)
		if err != nil {
			return nil, 0, err
		}
		merchants, err := s.repo.CityActiveMerchants(ctx, scopeID)
		if err != nil {
			return nil, 0, err
		}
		data["city_booking_count"] = bookings
		data["city_active_merchants"] = merchants
		return data, int(bookings), nil

	case AssistantKnowledge:
		agg, err := s.repo.KnowledgeAggregatesInWindow(ctx, scopeType, scopeID, from, to)
		if err != nil {
			return nil, 0, err
		}
		sample := int(agg.MerchantsWithOrders)
		data["merchants_total"] = agg.MerchantsTotal
		data["merchants_with_orders"] = agg.MerchantsWithOrders
		data["orders_total"] = agg.OrdersTotal
		data["k_anonymity_min"] = 5
		detailSuppressed := sample < 5
		data["detail_suppressed"] = detailSuppressed
		if detailSuppressed {
			// 样本量不足阈值：不输出任何可能定位到单个商户的分类明细。
			data["detail_note"] = "样本量不足（N<5），已按跨商户聚合脱敏规则抑制逐项明细。"
		} else {
			cats := make([]any, 0, len(agg.TopCategories))
			for _, c := range agg.TopCategories {
				cats = append(cats, c)
			}
			data["top_categories"] = cats
		}
		return data, sample, nil
	}
	return data, 0, nil
}

func dishMapList(rows []DishBriefRow) []any {
	out := make([]any, 0, len(rows))
	for _, d := range rows {
		out = append(out, map[string]any{
			"dish_id":  d.DishID,
			"name":     d.Name,
			"category": d.Category,
		})
	}
	return out
}

// generateWithFallback 调用 Provider（失败重试 1 次），并在失败/非法输出时回退模板化降级结果。
func (s *Service) generateWithFallback(ctx context.Context, job *GenerationJobRow, def TaskDef, req GenerateRequest) (
	out map[string]any, providerName, modelRef string, degraded bool, degradeReason string,
	tokensIn, tokensOut, costFen, retryCount int,
) {
	providerName = s.providerName
	if providerName == "" && s.provider != nil {
		providerName = s.provider.Name()
	}
	const maxAttempts = 2
	var lastErr error
	var lastValidationErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			retryCount++
			_ = s.repo.UpdateGenerationJobRetry(ctx, job.ID, retryCount, s.now())
		}
		callCtx := ctx
		var cancel context.CancelFunc
		if s.providerTimeout > 0 {
			callCtx, cancel = context.WithTimeout(ctx, s.providerTimeout)
		}
		var resp GenerateResponse
		var err error
		if s.provider == nil {
			err = fmt.Errorf("provider 未初始化")
		} else {
			resp, err = s.provider.Generate(callCtx, req)
		}
		if cancel != nil {
			cancel()
		}
		if err == nil {
			if resp.Output == nil {
				err = fmt.Errorf("provider 返回空输出")
			} else if verr := ValidateOutput(def.Name, resp.Output); verr != nil {
				err = fmt.Errorf("provider 输出校验失败: %w", verr)
				lastValidationErr = verr
			}
		}
		if err != nil {
			lastErr = err
			s.logger.Warn("ai provider attempt failed", "job_id", job.ID, "task_type", def.Name, "attempt", attempt+1, "error", err)
			continue
		}
		tokensIn += resp.TokensIn
		tokensOut += resp.TokensOut
		costFen += resp.CostFen
		out = resp.Output
		modelRef = resp.ModelRef
		if modelRef == "" {
			modelRef = "unknown"
		}
		if s.provider != nil && s.providerName == "" {
			providerName = s.provider.Name()
		}
		if resp.Degraded {
			reason := resp.DegradedReason
			if reason == "" && s.degradedReason != "" {
				reason = s.degradedReason
			}
			if reason == "" {
				reason = degradeReasonProviderError
			}
			out = WithDegradedNotice(out, reason)
			degradeReason = reason
			degraded = true
		} else {
			out["degraded"] = false
		}
		return out, providerName, modelRef, degraded, degradeReason, tokensIn, tokensOut, costFen, retryCount
	}
	// Provider 失败或输出校验失败：回退模板化结果并标记降级。
	reason := degradeReasonProviderError
	if lastValidationErr != nil {
		reason = degradeReasonInvalidOutput
	}
	if s.degradedReason != "" && !s.configured {
		reason = s.degradedReason
	}
	out = WithDegradedNotice(BuildTemplate(req), reason)
	if lastErr != nil {
		s.logger.Warn("ai provider degraded fallback", "job_id", job.ID, "task_type", def.Name, "reason", reason, "error", lastErr)
	}
	return out, providerName, "template", true, reason, tokensIn, tokensOut, costFen, retryCount
}

func trimReason(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 190 {
		s = s[:190]
	}
	return s
}
