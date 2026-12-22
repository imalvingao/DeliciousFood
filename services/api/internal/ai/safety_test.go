package ai

import (
	"strings"
	"testing"
)

func validBaseOutput() map[string]any {
	return map[string]any{
		"evidence": map[string]any{
			"window_start": "2026-01-18T00:00:00Z",
			"window_end":   "2026-02-01T00:00:00Z",
			"sample_size":  12,
		},
		"uncertainty_note": "样本有限，仅供参考。",
	}
}

func TestValidateOutputEvidenceAndUncertainty(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(m map[string]any)
		wantErr string
	}{
		{"nil output handled separately", nil, ""},
		{"missing evidence", func(m map[string]any) { delete(m, "evidence") }, "evidence"},
		{"evidence wrong type", func(m map[string]any) { m["evidence"] = "x" }, "evidence"},
		{"missing window_start", func(m map[string]any) {
			m["evidence"].(map[string]any)["window_start"] = " "
		}, "window_start"},
		{"missing window_end", func(m map[string]any) { delete(m["evidence"].(map[string]any), "window_end") }, "window_start/window_end"},
		{"negative sample_size", func(m map[string]any) { m["evidence"].(map[string]any)["sample_size"] = -1 }, "sample_size"},
		{"float sample_size", func(m map[string]any) { m["evidence"].(map[string]any)["sample_size"] = 1.5 }, "sample_size"},
		{"string sample_size non-numeric", func(m map[string]any) { m["evidence"].(map[string]any)["sample_size"] = "abc" }, "sample_size"},
		{"missing uncertainty", func(m map[string]any) { delete(m, "uncertainty_note") }, "uncertainty_note"},
		{"blank uncertainty", func(m map[string]any) { m["uncertainty_note"] = "   " }, "uncertainty_note"},
		{"forbidden phrase top level", func(m map[string]any) { m["text"] = "本产品可以治疗失眠" }, "禁止内容"},
		{"forbidden phrase nested", func(m map[string]any) {
			m["variants"] = []any{"好评如潮的夜宵"}
		}, "禁止内容"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validBaseOutput()
			if tc.mutate == nil {
				if err := ValidateOutput("unknown.task", nil); err == nil || !strings.Contains(err.Error(), "输出为空") {
					t.Fatalf("nil output err=%v", err)
				}
				return
			}
			tc.mutate(m)
			err := ValidateOutput("unknown.task", m)
			if err == nil {
				t.Fatalf("期望校验失败（%s）", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err=%v, want contains %q", err, tc.wantErr)
			}
		})
	}
	if err := ValidateOutput("unknown.task", validBaseOutput()); err != nil {
		t.Fatalf("合法基础输出校验失败: %v", err)
	}
}

func TestValidateOutputTaskRequiredFields(t *testing.T) {
	cases := []struct {
		task   string
		fields map[string]any
		want   string
	}{
		{"material.copywriting", map[string]any{"text": "文案", "variants": []any{"v1"}}, ""},
		{"material.copywriting", map[string]any{"text": "文案"}, "variants"},
		{"material.poster_copy", map[string]any{"headline": "h", "subhead": "s", "cta": "c", "bullets": []any{"b"}}, ""},
		{"material.poster_copy", map[string]any{"headline": "h", "subhead": "s", "bullets": []any{}}, "cta"},
		{"material.short_video_script", map[string]any{
			"title": "t",
			"scenes": []any{
				map[string]any{"visual": "v", "narration": "n", "duration_s": 5},
			},
		}, ""},
		{"material.short_video_script", map[string]any{
			"title":  "t",
			"scenes": []any{map[string]any{"visual": "v", "duration_s": 5}},
		}, "narration"},
		{"material.live_outline", map[string]any{
			"title": "t",
			"sections": []any{
				map[string]any{"heading": "h", "points": []any{"p"}},
			},
		}, ""},
		{"material.live_outline", map[string]any{"title": "t", "sections": []any{}}, "sections"},
		{"business.prep_forecast", map[string]any{
			"items": []any{
				map[string]any{"dish_id": "D1", "name": "菜", "suggested_qty": 3, "range_low": 2, "range_high": 4, "confidence": "low", "rationale": "r"},
			},
			"assumptions": []any{"a"},
		}, ""},
		{"business.prep_forecast", map[string]any{
			"items":       []any{map[string]any{"dish_id": "D1"}},
			"assumptions": []any{},
		}, "缺少"},
		{"business.publish_timing", map[string]any{
			"suggested_times": []any{map[string]any{"time": "20:00", "rationale": "r", "confidence": "medium"}},
		}, ""},
		{"business.publish_timing", map[string]any{"suggested_times": []any{}}, "suggested_times"},
		{"business.trial_suggestion", map[string]any{
			"ideas": []any{map[string]any{"title": "t", "rationale": "r", "evidence_refs": []any{"e"}}},
		}, ""},
		{"city.recommendation", map[string]any{
			"drafts": []any{map[string]any{"title": "t", "body": "b", "reason": "r", "source_refs": []any{"s"}}},
		}, ""},
		{"city.content_plan", map[string]any{
			"days": []any{map[string]any{"date": "2026-02-02", "theme": "t", "channel": "c", "draft_hint": "d"}},
		}, ""},
		{"city.training_task", map[string]any{
			"tasks": []any{map[string]any{"title": "t", "description": "d"}},
		}, ""},
		{"knowledge.summarize", map[string]any{
			"title": "t", "content_md": "c", "applicable_scope": "city", "evidence_summary": "e",
		}, ""},
		{"knowledge.summarize", map[string]any{"title": "t", "content_md": "c", "applicable_scope": "city"}, "evidence_summary"},
	}
	for _, tc := range cases {
		m := validBaseOutput()
		for k, v := range tc.fields {
			m[k] = v
		}
		err := ValidateOutput(tc.task, m)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: 期望通过校验，实际 %v", tc.task, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err=%v, want contains %q", tc.task, err, tc.want)
		}
	}
}

func TestValidateOutputKnowledgeAnonymity(t *testing.T) {
	m := validBaseOutput()
	m["evidence"].(map[string]any)["sample_size"] = 4
	m["title"] = "摘要"
	m["content_md"] = "商户 01J9Z3K7M2QX8V4T6R5N0A1B2C 表现突出"
	m["applicable_scope"] = "city"
	m["evidence_summary"] = "聚合"
	if err := ValidateOutput("knowledge.summarize", m); err == nil {
		t.Fatal("N<5 包含 ULID 逐条明细应被拒绝")
	}
	m["evidence"].(map[string]any)["sample_size"] = 5
	if err := ValidateOutput("knowledge.summarize", m); err != nil {
		t.Fatalf("N>=5 应允许聚合明细标识: %v", err)
	}
}

func TestBuildTemplateAllTasksAndDegradedNotice(t *testing.T) {
	for _, def := range AllTasks() {
		req := sampleGenRequest(def.Name)
		req.AssistantType = def.Assistant
		out := BuildTemplate(req)
		if err := ValidateOutput(def.Name, out); err != nil {
			t.Fatalf("%s: 模板输出未通过校验: %v", def.Name, err)
		}
		ev, ok := out["evidence"].(map[string]any)
		if !ok || ev["window_start"] != req.Evidence.WindowStart || ev["window_end"] != req.Evidence.WindowEnd || ev["sample_size"] != req.Evidence.SampleSize {
			t.Fatalf("%s: evidence=%v", def.Name, out["evidence"])
		}
		note, _ := out["uncertainty_note"].(string)
		if strings.TrimSpace(note) == "" {
			t.Fatalf("%s: 缺少 uncertainty_note", def.Name)
		}
		deg := WithDegradedNotice(out, "provider_error")
		if deg["degraded"] != true || deg["notice"] != NoticeDegraded || deg["degraded_reason"] != "provider_error" {
			t.Fatalf("%s: 降级标记异常: %v/%v/%v", def.Name, deg["degraded"], deg["notice"], deg["degraded_reason"])
		}
		if err := ValidateOutput(def.Name, deg); err != nil {
			t.Fatalf("%s: 降级模板输出未通过校验: %v", def.Name, err)
		}
	}
	var nilOut map[string]any
	if got := WithDegradedNotice(nilOut, ""); got["degraded"] != true || got["notice"] != NoticeDegraded {
		t.Fatalf("nil 输出降级标记异常: %v", got)
	}
}

func TestTemplateUncertaintyAndSampleWarnings(t *testing.T) {
	if !strings.Contains(uncertaintyNoteFor(0), "样本量为 0") {
		t.Errorf("sample=0 提示缺失: %s", uncertaintyNoteFor(0))
	}
	if !strings.Contains(uncertaintyNoteFor(3), "N<5") {
		t.Errorf("sample<5 提示缺失: %s", uncertaintyNoteFor(3))
	}
	if strings.Contains(uncertaintyNoteFor(10), "样本量为 0") || strings.Contains(uncertaintyNoteFor(10), "N<5") {
		t.Errorf("sample>=5 不应包含小样本提示: %s", uncertaintyNoteFor(10))
	}
}

func TestTemplatePrepForecastUsesRealDishes(t *testing.T) {
	req := sampleGenRequest("business.prep_forecast")
	req.Evidence.SampleSize = 2
	out := BuildTemplate(req)
	items, _ := out["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items=%v", items)
	}
	first := items[0].(map[string]any)
	if first["dish_id"] != "DISH1" || first["name"] != "TEST_招牌菜" {
		t.Fatalf("item=%v", first)
	}
	if first["confidence"] != "low" {
		t.Fatalf("小样本 confidence=%v, want low", first["confidence"])
	}
	if first["suggested_qty"] != 4 || first["range_low"] != 3 || first["range_high"] != 5 {
		t.Fatalf("销量=3 时区间估算异常: %v", first)
	}
	// 无在售菜品时输出空数组与假设说明，不编造菜品。
	req.Data = map[string]any{}
	out = BuildTemplate(req)
	if items, ok := out["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("无菜品时 items 应为空数组: %v", out["items"])
	}
}

func TestTemplateKnowledgeSummaryDesensitized(t *testing.T) {
	req := sampleGenRequest("knowledge.summarize")
	req.Scope = ScopeRef{Type: ScopeCity, ID: "CITY1"}
	req.Data = map[string]any{
		"merchants_total":       2,
		"merchants_with_orders": 2,
		"orders_total":          6,
		"detail_suppressed":     true,
		"detail_note":           "样本量不足（N<5），已按跨商户聚合脱敏规则抑制逐项明细。",
	}
	req.Evidence.SampleSize = 2
	out := BuildTemplate(req)
	content, _ := out["content_md"].(string)
	if !strings.Contains(content, "N<5") {
		t.Fatalf("小样本摘要缺少脱敏说明: %s", content)
	}
	if !strings.Contains(content, "有效订单总数：6") {
		t.Fatalf("摘要缺少聚合统计: %s", content)
	}
	// 大样本仅输出聚合与品类名单。
	req.Evidence.SampleSize = 8
	req.Data["top_categories"] = []any{"小吃", "饮品"}
	out = BuildTemplate(req)
	content, _ = out["content_md"].(string)
	if !strings.Contains(content, "热门品类：小吃、饮品") {
		t.Fatalf("大样本摘要缺少品类: %s", content)
	}
}
