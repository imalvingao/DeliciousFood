package ai

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func decodeJSONMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func decodeJSONStrings(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func stringPtr(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// mapAdviceStatus 将 ai_advice.status 映射为契约状态。
func mapAdviceStatus(dbStatus string) httpapi.AiAdviceStatus {
	switch dbStatus {
	case AdviceStatusFailed, AdviceStatusExpired:
		return httpapi.AiAdviceStatusFailed
	case AdviceStatusGenerated, AdviceStatusApproved, AdviceStatusRejected:
		return httpapi.AiAdviceStatusSucceeded
	default:
		return httpapi.AiAdviceStatusSucceeded
	}
}

func mapApprovalStatus(dbStatus string) *httpapi.AiAdviceApprovalStatus {
	var v httpapi.AiAdviceApprovalStatus
	switch dbStatus {
	case AdviceStatusGenerated:
		v = httpapi.AiAdviceApprovalStatusPending
	case AdviceStatusApproved:
		v = httpapi.AiAdviceApprovalStatusApproved
	case AdviceStatusRejected:
		v = httpapi.AiAdviceApprovalStatusRejected
	default:
		return nil
	}
	return &v
}

func extractConfidence(out map[string]any) *httpapi.AiAdviceConfidence {
	raw, ok := out["confidence"]
	if !ok {
		return nil
	}
	s, ok := raw.(string)
	if !ok {
		return nil
	}
	var v httpapi.AiAdviceConfidence
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "high":
		v = httpapi.AiAdviceConfidenceHigh
	case "medium":
		v = httpapi.AiAdviceConfidenceMedium
	case "low":
		v = httpapi.AiAdviceConfidenceLow
	default:
		return nil
	}
	return &v
}

func extractString(out map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := out[k]; ok {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func toAdviceDTO(row *AdviceRow) httpapi.AiAdvice {
	out := decodeJSONMap(row.OutputJSON)
	ev := decodeJSONMap(row.EvidenceWindowJSON)
	dto := httpapi.AiAdvice{
		Id:             row.ID,
		AssistantType:  httpapi.AiAdviceAssistantType(row.AssistantType),
		TaskType:       row.TaskType,
		ScopeType:      row.ScopeType,
		ScopeId:        row.ScopeID,
		Status:         mapAdviceStatus(row.Status),
		ApprovalStatus: mapApprovalStatus(row.Status),
		ApprovedBy:     row.ApprovedBy,
		Provider:       row.Provider,
		CreatedAt:      timePtr(row.CreatedAt),
		UpdatedAt:      timePtr(row.UpdatedAt),
	}
	if out != nil {
		m := out
		dto.ContentJson = &m
		if v := extractString(out, "title"); v != "" {
			dto.Title = stringPtr(v)
		}
		if v := extractString(out, "summary"); v != "" {
			dto.Summary = stringPtr(v)
		}
		if v := extractString(out, "uncertainty_note"); v != "" {
			dto.UncertaintyNote = stringPtr(v)
		}
		if c := extractConfidence(out); c != nil {
			dto.Confidence = c
		}
		if raw, ok := out["degraded"].(bool); ok {
			dto.Degraded = &raw
		}
	}
	if ev != nil {
		m := ev
		dto.EvidenceWindow = &m
		if n, ok := jsonInt(ev["sample_size"]); ok {
			dto.SampleSize = &n
		}
	}
	if fb := decodeJSONMap(row.FeedbackJSON); len(fb) > 0 {
		m := fb
		dto.Feedback = &m
	}
	return dto
}

func syntheticAdviceDTO(job *GenerationJobRow) httpapi.AiAdvice {
	status := httpapi.AiAdviceStatusQueued
	switch job.Status {
	case JobStatusRunning:
		status = httpapi.AiAdviceStatusRunning
	case JobStatusFailed:
		status = httpapi.AiAdviceStatusFailed
	case JobStatusDegraded, JobStatusSucceeded:
		status = httpapi.AiAdviceStatusFailed
	default:
		status = httpapi.AiAdviceStatusQueued
	}
	return httpapi.AiAdvice{
		Id:            job.ID,
		AssistantType: httpapi.AiAdviceAssistantType(job.AssistantType),
		TaskType:      job.TaskType,
		ScopeType:     job.ScopeType,
		ScopeId:       job.ScopeID,
		Status:        status,
		Provider:      job.Provider,
		CreatedAt:     timePtr(job.CreatedAt),
		UpdatedAt:     timePtr(job.UpdatedAt),
	}
}

func toKnowledgeDTO(row *KnowledgeEntryRow) httpapi.KnowledgeEntry {
	status := httpapi.KnowledgeEntryStatusDraft
	switch row.Status {
	case KnowledgeStatusPendingReview:
		status = httpapi.KnowledgeEntryStatusInReview
	case KnowledgeStatusPublished:
		status = httpapi.KnowledgeEntryStatusPublished
	case KnowledgeStatusArchived:
		status = httpapi.KnowledgeEntryStatusArchived
	}
	dto := httpapi.KnowledgeEntry{
		Id:          row.ID,
		Category:    stringPtr(row.Category),
		Content:     stringPtr(row.ContentMD),
		Status:      status,
		Title:       row.Title,
		ReviewedBy:  row.ReviewedBy,
		PublishedAt: row.PublishedAt,
		Version:     intPtr(row.Version),
		CreatedAt:   timePtr(row.CreatedAt),
		UpdatedAt:   timePtr(row.UpdatedAt),
	}
	if tags := decodeJSONStrings(row.TagsJSON); len(tags) > 0 {
		dto.Tags = &tags
	}
	return dto
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	v := t.UTC()
	return &v
}

func intPtr(v int) *int {
	return &v
}

func jsonInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
		return 0, false
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}
