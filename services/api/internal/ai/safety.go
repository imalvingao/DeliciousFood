package ai

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// forbiddenPhrases 是禁止虚构/夸大宣传的敏感措辞（不得编造产地、保健功效、价格承诺或顾客评价）。
var forbiddenPhrases = []string{
	"治疗", "治愈", "根治", "抗癌", "防癌", "降血压", "降血糖", "增强免疫", "排毒养颜",
	"药到病除", "包治百病", "100%有效", "原产地直供", "有机认证", "好评如潮", "一致好评", "亲测有效",
}

var ulidLikeRe = regexp.MustCompile(`(^|[^0-9A-Za-z])[0-9A-HJKMNP-TV-Z]{26}([^0-9A-Za-z]|$)`)

// ValidateOutput 校验生成输出是否满足任务契约：
//   - 所有任务必须包含 evidence{window_start, window_end, sample_size} 与非空 uncertainty_note；
//   - 按任务校验必需的结构字段；
//   - 禁止虚构/夸大措辞；
//   - 知识摘要样本量 N<5 时禁止出现逐条明细标识（ULID）。
func ValidateOutput(taskType string, out map[string]any) error {
	if out == nil {
		return errors.New("输出为空")
	}
	ev, ok := out["evidence"].(map[string]any)
	if !ok {
		return errors.New("缺少 evidence")
	}
	ws, _ := ev["window_start"].(string)
	we, _ := ev["window_end"].(string)
	if strings.TrimSpace(ws) == "" || strings.TrimSpace(we) == "" {
		return errors.New("evidence 缺少 window_start/window_end")
	}
	ss, ok := toInt(ev["sample_size"])
	if !ok || ss < 0 {
		return errors.New("evidence.sample_size 必须为非负整数")
	}
	note, _ := out["uncertainty_note"].(string)
	if strings.TrimSpace(note) == "" {
		return errors.New("缺少 uncertainty_note")
	}

	// 按任务校验必需字段。
	switch taskType {
	case "material.copywriting":
		if !hasNonEmptyString(out, "text") {
			return errors.New("缺少 text")
		}
		if !hasStringSlice(out, "variants", true) {
			return errors.New("variants 必须为非空字符串数组")
		}
	case "material.poster_copy":
		for _, k := range []string{"headline", "subhead", "cta"} {
			if !hasNonEmptyString(out, k) {
				return errors.New("缺少 " + k)
			}
		}
		if !hasStringSlice(out, "bullets", false) {
			return errors.New("bullets 必须为字符串数组")
		}
	case "material.short_video_script":
		if !hasNonEmptyString(out, "title") {
			return errors.New("缺少 title")
		}
		scenes, ok := out["scenes"].([]any)
		if !ok || len(scenes) == 0 {
			return errors.New("scenes 必须为非空数组")
		}
		for _, s := range scenes {
			m, ok := s.(map[string]any)
			if !ok {
				return errors.New("scenes 项必须为对象")
			}
			for _, k := range []string{"visual", "narration"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("scenes 项缺少 " + k)
				}
			}
			if _, ok := toInt(m["duration_s"]); !ok {
				return errors.New("scenes 项缺少 duration_s")
			}
		}
	case "material.live_outline":
		if !hasNonEmptyString(out, "title") {
			return errors.New("缺少 title")
		}
		sections, ok := out["sections"].([]any)
		if !ok || len(sections) == 0 {
			return errors.New("sections 必须为非空数组")
		}
		for _, s := range sections {
			m, ok := s.(map[string]any)
			if !ok {
				return errors.New("sections 项必须为对象")
			}
			if !hasNonEmptyString(m, "heading") {
				return errors.New("sections 项缺少 heading")
			}
			if !hasStringSlice(m, "points", false) {
				return errors.New("sections.points 必须为字符串数组")
			}
		}
	case "business.prep_forecast":
		items, ok := out["items"].([]any)
		if !ok {
			return errors.New("items 必须为数组")
		}
		for _, it := range items {
			m, ok := it.(map[string]any)
			if !ok {
				return errors.New("items 项必须为对象")
			}
			for _, k := range []string{"dish_id", "name", "confidence", "rationale"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("items 项缺少 " + k)
				}
			}
			for _, k := range []string{"suggested_qty", "range_low", "range_high"} {
				if _, ok := toInt(m[k]); !ok {
					return errors.New("items 项缺少 " + k)
				}
			}
		}
		if !hasStringSlice(out, "assumptions", false) {
			return errors.New("assumptions 必须为字符串数组")
		}
	case "business.publish_timing":
		times, ok := out["suggested_times"].([]any)
		if !ok || len(times) == 0 {
			return errors.New("suggested_times 必须为非空数组")
		}
		for _, t := range times {
			m, ok := t.(map[string]any)
			if !ok {
				return errors.New("suggested_times 项必须为对象")
			}
			for _, k := range []string{"time", "rationale", "confidence"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("suggested_times 项缺少 " + k)
				}
			}
		}
	case "business.trial_suggestion":
		ideas, ok := out["ideas"].([]any)
		if !ok || len(ideas) == 0 {
			return errors.New("ideas 必须为非空数组")
		}
		for _, it := range ideas {
			m, ok := it.(map[string]any)
			if !ok {
				return errors.New("ideas 项必须为对象")
			}
			for _, k := range []string{"title", "rationale"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("ideas 项缺少 " + k)
				}
			}
			if !hasStringSlice(m, "evidence_refs", false) {
				return errors.New("ideas.evidence_refs 必须为字符串数组")
			}
		}
	case "city.recommendation":
		drafts, ok := out["drafts"].([]any)
		if !ok || len(drafts) == 0 {
			return errors.New("drafts 必须为非空数组")
		}
		for _, d := range drafts {
			m, ok := d.(map[string]any)
			if !ok {
				return errors.New("drafts 项必须为对象")
			}
			for _, k := range []string{"title", "body", "reason"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("drafts 项缺少 " + k)
				}
			}
			if !hasStringSlice(m, "source_refs", false) {
				return errors.New("drafts.source_refs 必须为字符串数组")
			}
		}
	case "city.content_plan":
		days, ok := out["days"].([]any)
		if !ok || len(days) == 0 {
			return errors.New("days 必须为非空数组")
		}
		for _, d := range days {
			m, ok := d.(map[string]any)
			if !ok {
				return errors.New("days 项必须为对象")
			}
			for _, k := range []string{"date", "theme", "channel", "draft_hint"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("days 项缺少 " + k)
				}
			}
		}
	case "city.training_task":
		tasks, ok := out["tasks"].([]any)
		if !ok || len(tasks) == 0 {
			return errors.New("tasks 必须为非空数组")
		}
		for _, t := range tasks {
			m, ok := t.(map[string]any)
			if !ok {
				return errors.New("tasks 项必须为对象")
			}
			for _, k := range []string{"title", "description"} {
				if !hasNonEmptyString(m, k) {
					return errors.New("tasks 项缺少 " + k)
				}
			}
		}
	case "knowledge.summarize":
		for _, k := range []string{"title", "content_md", "applicable_scope", "evidence_summary"} {
			if !hasNonEmptyString(out, k) {
				return errors.New("缺少 " + k)
			}
		}
	default:
		// 未知任务类型（服务层已保证规范任务）仍要求通用字段。
	}

	// 敏感/夸大措辞扫描。
	var texts []string
	collectStrings(out, &texts)
	for _, t := range texts {
		for _, phrase := range forbiddenPhrases {
			if strings.Contains(t, phrase) {
				return fmt.Errorf("输出包含禁止内容: %s", phrase)
			}
		}
	}
	// 知识摘要：小样本 N<5 禁止逐条明细标识（ULID）。
	if taskType == "knowledge.summarize" && ss < 5 {
		for _, t := range texts {
			if ulidLikeRe.MatchString(t) {
				return errors.New("小样本知识摘要不得包含逐条明细标识")
			}
		}
	}
	return nil
}

func collectStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		*out = append(*out, x)
	case map[string]any:
		for _, vv := range x {
			collectStrings(vv, out)
		}
	case []any:
		for _, vv := range x {
			collectStrings(vv, out)
		}
	case []string:
		*out = append(*out, x...)
	}
}

func hasNonEmptyString(m map[string]any, key string) bool {
	v, ok := m[key].(string)
	return ok && strings.TrimSpace(v) != ""
}

func hasStringSlice(m map[string]any, key string, requireNonEmpty bool) bool {
	switch v := m[key].(type) {
	case []any:
		if requireNonEmpty && len(v) == 0 {
			return false
		}
		for _, it := range v {
			if _, ok := it.(string); !ok {
				return false
			}
		}
		return true
	case []string:
		if requireNonEmpty && len(v) == 0 {
			return false
		}
		return true
	default:
		return false
	}
}

// toInt 将 JSON 数字/字符串数字转换为 int。
func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if x != float64(int64(x)) {
			return 0, false
		}
		return int(x), true
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, false
		}
		return n, true
	default:
		return 0, false
	}
}
