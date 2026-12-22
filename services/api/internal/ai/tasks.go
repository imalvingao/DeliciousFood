package ai

import (
	"strings"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// TaskDef 描述一个规范 AI 任务。
type TaskDef struct {
	// Name 是规范全名（如 business.prep_forecast）。
	Name string
	// Assistant 是规范助手类型。
	Assistant string
	// Short 是短名（如 prep_forecast），仅用于兼容验收/调用方缩写。
	Short string
	// AllowedScopes 是该任务允许的作用域类型。
	AllowedScopes []string
	// WindowDays 是证据窗口默认回溯天数。
	WindowDays int
}

var taskDefs = []TaskDef{
	{Name: "material.copywriting", Assistant: AssistantMaterial, Short: "copywriting", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},
	{Name: "material.poster_copy", Assistant: AssistantMaterial, Short: "poster_copy", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},
	{Name: "material.short_video_script", Assistant: AssistantMaterial, Short: "short_video_script", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},
	{Name: "material.live_outline", Assistant: AssistantMaterial, Short: "live_outline", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},

	{Name: "business.prep_forecast", Assistant: AssistantBusiness, Short: "prep_forecast", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},
	{Name: "business.publish_timing", Assistant: AssistantBusiness, Short: "publish_timing", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},
	{Name: "business.trial_suggestion", Assistant: AssistantBusiness, Short: "trial_suggestion", AllowedScopes: []string{ScopeMerchant}, WindowDays: 14},

	{Name: "city.recommendation", Assistant: AssistantCity, Short: "recommendation", AllowedScopes: []string{ScopeCity}, WindowDays: 14},
	{Name: "city.content_plan", Assistant: AssistantCity, Short: "content_plan", AllowedScopes: []string{ScopeCity}, WindowDays: 14},
	{Name: "city.training_task", Assistant: AssistantCity, Short: "training_task", AllowedScopes: []string{ScopeCity}, WindowDays: 14},

	{Name: "knowledge.summarize", Assistant: AssistantKnowledge, Short: "summarize", AllowedScopes: []string{ScopeCity, ScopePlatform}, WindowDays: 30},
}

// AllTasks 返回全部规范任务定义副本。
func AllTasks() []TaskDef {
	out := make([]TaskDef, len(taskDefs))
	copy(out, taskDefs)
	return out
}

// ResolveTask 解析并校验请求的 assistant_type 与 task_type。
//   - assistant_type 必须为 material/business/city/knowledge；
//   - task_type 支持规范全名（必须与 assistant_type 前缀一致）或短名（如 prep_forecast）；
//   - 未知或缺失统一返回 400 VALIDATION_FAILED。
func ResolveTask(assistantType, taskType string) (TaskDef, *apperr.E) {
	assistant := normalizeAssistant(assistantType)
	if !isAssistant(assistant) {
		return TaskDef{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "assistant_type", Message: "必须为 material/business/city/knowledge 之一",
		})
	}
	task := normalizeTask(taskType)
	if task == "" {
		return TaskDef{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "task_type", Message: "不能为空",
		})
	}
	if strings.Contains(task, ".") {
		for _, d := range taskDefs {
			if d.Name == task {
				if d.Assistant != assistant {
					return TaskDef{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
						Field: "task_type", Message: "任务类型与 assistant_type 不匹配",
					})
				}
				return d, nil
			}
		}
		return TaskDef{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "task_type", Message: "不支持的任务类型",
		})
	}
	for _, d := range taskDefs {
		if d.Short == task {
			return d, nil
		}
	}
	return TaskDef{}, httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
		Field: "task_type", Message: "不支持的任务类型",
	})
}

// ValidateScopeForTask 校验作用域类型是否满足任务要求。
func ValidateScopeForTask(def TaskDef, scopeType string) *apperr.E {
	st := strings.ToLower(strings.TrimSpace(scopeType))
	if !isScopeType(st) {
		return httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
			Field: "scope_type", Message: "必须为 merchant/city/platform 之一",
		})
	}
	for _, allowed := range def.AllowedScopes {
		if allowed == st {
			return nil
		}
	}
	return httpapi.ValidationFailed("请求参数校验失败", httpapi.FieldError{
		Field: "scope_type", Message: "任务 " + def.Name + " 不支持该作用域类型",
	})
}

// featureKeyForAssistant 返回助手对应的功能开关键（knowledge 无开关，返回空串）。
func featureKeyForAssistant(assistant string) string {
	switch assistant {
	case AssistantMaterial:
		return "ai.material"
	case AssistantBusiness:
		return "ai.business"
	case AssistantCity:
		return "ai.city"
	default:
		return ""
	}
}
