package ai

import (
	"testing"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func TestAllTasksCounts(t *testing.T) {
	tasks := AllTasks()
	if len(tasks) != 11 {
		t.Fatalf("任务总数=%d, want 11", len(tasks))
	}
	byAssistant := map[string]int{}
	for _, d := range tasks {
		byAssistant[d.Assistant]++
		if d.Name == "" || d.Short == "" || d.WindowDays <= 0 || len(d.AllowedScopes) == 0 {
			t.Errorf("任务定义不完整: %+v", d)
		}
	}
	want := map[string]int{AssistantMaterial: 4, AssistantBusiness: 3, AssistantCity: 3, AssistantKnowledge: 1}
	for k, v := range want {
		if byAssistant[k] != v {
			t.Errorf("assistant %s 任务数=%d, want %d", k, byAssistant[k], v)
		}
	}
	// 返回副本，修改不影响全局定义。
	tasks[0].Name = "mutated"
	if AllTasks()[0].Name == "mutated" {
		t.Error("AllTasks 应返回副本")
	}
}

func TestResolveTask(t *testing.T) {
	cases := []struct {
		assistant, task string
		wantName        string
		wantErr         bool
	}{
		{"material", "material.copywriting", "material.copywriting", false},
		{"business", "business.prep_forecast", "business.prep_forecast", false},
		{"city", "city.training_task", "city.training_task", false},
		{"knowledge", "knowledge.summarize", "knowledge.summarize", false},
		{"business", "prep_forecast", "business.prep_forecast", false},
		// 兼容验收脚本中未加前缀的任务短名（即使 assistant_type 不同也解析为对应规范任务）。
		{"material", "prep_forecast", "business.prep_forecast", false},
		{"knowledge", "summarize", "knowledge.summarize", false},
		{"BUSINESS", " BUSINESS.PREP_FORECAST ", "business.prep_forecast", false},
		{"material", "business.prep_forecast", "", true},
		{"business", "material.copywriting", "", true},
		{"material", "unknown.task", "", true},
		{"material", "nope", "", true},
		{"material", "", "", true},
		{"unknown", "material.copywriting", "", true},
		{"", "material.copywriting", "", true},
	}
	for _, tc := range cases {
		got, appErr := ResolveTask(tc.assistant, tc.task)
		if tc.wantErr {
			if appErr == nil {
				t.Errorf("ResolveTask(%q,%q) 期望错误，实际 %+v", tc.assistant, tc.task, got)
				continue
			}
			if appErr.Code != apperr.CodeValidationFailed {
				t.Errorf("ResolveTask(%q,%q) code=%s, want VALIDATION_FAILED", tc.assistant, tc.task, appErr.Code)
			}
			continue
		}
		if appErr != nil {
			t.Errorf("ResolveTask(%q,%q) 意外错误: %v", tc.assistant, tc.task, appErr)
			continue
		}
		if got.Name != tc.wantName {
			t.Errorf("ResolveTask(%q,%q)=%q, want %q", tc.assistant, tc.task, got.Name, tc.wantName)
		}
	}
}

func TestValidateScopeForTask(t *testing.T) {
	prep, _ := ResolveTask("business", "business.prep_forecast")
	if err := ValidateScopeForTask(prep, ScopeMerchant); err != nil {
		t.Errorf("merchant 应允许: %v", err)
	}
	if err := ValidateScopeForTask(prep, ScopeCity); err == nil {
		t.Error("business 任务不允许 city 作用域")
	}
	if err := ValidateScopeForTask(prep, "bad"); err == nil {
		t.Error("非法 scope_type 应报错")
	}
	sum, _ := ResolveTask("knowledge", "knowledge.summarize")
	if err := ValidateScopeForTask(sum, ScopeCity); err != nil {
		t.Errorf("knowledge 应允许 city: %v", err)
	}
	if err := ValidateScopeForTask(sum, ScopePlatform); err != nil {
		t.Errorf("knowledge 应允许 platform: %v", err)
	}
	if err := ValidateScopeForTask(sum, ScopeMerchant); err == nil {
		t.Error("knowledge 不允许 merchant")
	}
	rec, _ := ResolveTask("city", "city.recommendation")
	if err := ValidateScopeForTask(rec, ScopeCity); err != nil {
		t.Errorf("city 任务应允许 city: %v", err)
	}
}

func TestFeatureKeyForAssistant(t *testing.T) {
	cases := map[string]string{
		AssistantMaterial:  "ai.material",
		AssistantBusiness:  "ai.business",
		AssistantCity:      "ai.city",
		AssistantKnowledge: "",
		"other":            "",
	}
	for a, want := range cases {
		if got := featureKeyForAssistant(a); got != want {
			t.Errorf("featureKeyForAssistant(%q)=%q, want %q", a, got, want)
		}
	}
}
