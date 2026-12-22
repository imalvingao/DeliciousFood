package ai

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultUncertaintyNote = "本建议基于证据窗口内的有限历史样本生成，实际效果可能受天气、节假日、客流与竞争环境变化影响，请结合现场情况判断。"

// BuildTemplate 生成任务的模板化输出（mock Provider 与降级模式共用）。
// 输出严格包含 evidence{window_start, window_end, sample_size} 与 uncertainty_note，
// 不编造产地、保健功效、价格承诺或顾客评价。
func BuildTemplate(req GenerateRequest) map[string]any {
	out := map[string]any{
		"task_type":        req.TaskType,
		"evidence":         req.Evidence.ToMap(),
		"uncertainty_note": uncertaintyNoteFor(req.Evidence.SampleSize),
	}
	switch req.TaskType {
	case "material.copywriting":
		out["text"] = materialCopywriting(req)
		out["variants"] = []any{materialCopywriting(req), materialCopywritingB(req), materialCopywritingC(req)}
	case "material.poster_copy":
		out["headline"] = materialPosterHeadline(req)
		out["subhead"] = "夜宵时段限定 · 以门店实际供应为准"
		out["bullets"] = []any{"当日新鲜备料", "线上下单到店核销", "场次与库存以页面实时展示为准"}
		out["cta"] = "立即查看今日场次"
	case "material.short_video_script":
		out["title"] = materialVideoTitle(req)
		out["scenes"] = []any{
			map[string]any{"seq": 1, "duration_s": 5, "visual": "门店夜间招牌与热气腾腾的档口全景", "narration": materialCopywriting(req)},
			map[string]any{"seq": 2, "duration_s": 12, "visual": "招牌菜品特写与制作过程实拍", "narration": "今天带大家看看店里的招牌搭配，具体供应以当日场次菜单为准。"},
			map[string]any{"seq": 3, "duration_s": 8, "visual": "手机下单与到店核销画面", "narration": "想来的朋友可以提前线上下单，选好时间到店核销。"},
		}
	case "material.live_outline":
		out["title"] = "夜宵档口直播提纲"
		out["sections"] = []any{
			map[string]any{"heading": "开场暖场（介绍门店与人气单品）", "points": []any{"门店位置与营业时段说明", "当日场次菜单与备货说明"}, "duration_min": 5},
			map[string]any{"heading": "菜品展示与搭配建议", "points": []any{"招牌菜品制作过程", "双人/多人搭配思路"}, "duration_min": 15},
			map[string]any{"heading": "互动答疑与引导下单", "points": []any{"回答常见问题（以页面信息为准）", "引导查看今日场次并下单"}, "duration_min": 10},
		}
	case "business.prep_forecast":
		items, assumptions := prepForecast(req)
		out["items"] = items
		out["assumptions"] = assumptions
	case "business.publish_timing":
		out["suggested_times"] = publishTiming(req)
	case "business.trial_suggestion":
		out["ideas"] = trialSuggestions(req)
	case "city.recommendation":
		out["drafts"] = cityRecommendations(req)
	case "city.content_plan":
		out["days"] = cityContentPlan(req)
	case "city.training_task":
		out["tasks"] = cityTrainingTasks(req)
	case "knowledge.summarize":
		out["title"] = "城市夜间经营知识摘要"
		out["content_md"] = knowledgeSummary(req)
		out["applicable_scope"] = req.Scope.Type
		out["evidence_summary"] = fmt.Sprintf("跨商户聚合脱敏统计，证据窗口 %s 至 %s，样本量 N=%d，最小明细样本阈值 5。",
			req.Evidence.WindowStart, req.Evidence.WindowEnd, req.Evidence.SampleSize)
	default:
		out["summary"] = "模板化建议输出"
	}
	return out
}

// WithDegradedNotice 为输出附加降级标记与提示文案。
func WithDegradedNotice(out map[string]any, reason string) map[string]any {
	if out == nil {
		out = map[string]any{}
	}
	out["degraded"] = true
	out["notice"] = NoticeDegraded
	if reason != "" {
		out["degraded_reason"] = reason
	}
	return out
}

func uncertaintyNoteFor(sampleSize int) string {
	note := defaultUncertaintyNote
	if sampleSize <= 0 {
		note += "当前证据窗口内样本量为 0，结论仅作通用参考，请谨慎采纳。"
	} else if sampleSize < 5 {
		note += "当前样本量较小（N<5），个体差异较大，仅供小范围尝试。"
	}
	return note
}

func constraintString(req GenerateRequest, key, def string) string {
	if req.Constraints != nil {
		if v, ok := req.Constraints[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	if req.Data != nil {
		if v, ok := req.Data[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return def
}

func materialCopywriting(req GenerateRequest) string {
	tone := constraintString(req, "tone", "亲切自然")
	return fmt.Sprintf("夜深了，来一份热乎的夜宵犒劳自己。门店今日场次已上线，菜品与库存以页面实时展示为准，欢迎提前下单到店核销。（风格：%s）", tone)
}

func materialCopywritingB(req GenerateRequest) string {
	return "约上朋友，今晚一起吃点热乎的。查看今日场次与菜单，选好时间到店核销，具体供应以页面实时信息为准。"
}

func materialCopywritingC(req GenerateRequest) string {
	return "不知道夜宵吃什么？先看看门店今日场次菜单，按需选择、提前下单，到店出示核销码即可。"
}

func materialPosterHeadline(req GenerateRequest) string {
	topic := constraintString(req, "topic", "夜宵时光")
	return topic + " · 今日场次上线"
}

func materialVideoTitle(req GenerateRequest) string {
	return constraintString(req, "topic", "深夜食堂") + "：今晚吃什么"
}

type dishBrief struct {
	ID       string
	Name     string
	Category string
}

func extractDishes(req GenerateRequest) []dishBrief {
	var raw []any
	if req.Data != nil {
		if v, ok := req.Data["dishes"].([]any); ok {
			raw = v
		} else if v, ok := req.Data["dishes"].([]map[string]any); ok {
			for _, m := range v {
				raw = append(raw, m)
			}
		}
	}
	if len(raw) == 0 && req.Constraints != nil {
		if v, ok := req.Constraints["dishes"].([]any); ok {
			raw = v
		}
	}
	out := make([]dishBrief, 0, len(raw))
	for _, it := range raw {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id, _ := m["dish_id"].(string)
		name, _ := m["name"].(string)
		cat, _ := m["category"].(string)
		if strings.TrimSpace(id) == "" || strings.TrimSpace(name) == "" {
			continue
		}
		out = append(out, dishBrief{ID: id, Name: name, Category: cat})
	}
	return out
}

func dishSales(req GenerateRequest) map[string]int {
	out := map[string]int{}
	if req.Data == nil {
		return out
	}
	switch m := req.Data["sales"].(type) {
	case map[string]any:
		for k, v := range m {
			if n, ok := toInt(v); ok {
				out[k] = n
			}
		}
	case map[string]int:
		for k, v := range m {
			out[k] = v
		}
	case []any:
		for _, it := range m {
			mm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			id, _ := mm["dish_id"].(string)
			if n, ok := toInt(mm["qty"]); ok && id != "" {
				out[id] = n
			}
		}
	}
	return out
}

func prepForecast(req GenerateRequest) ([]any, []any) {
	dishes := extractDishes(req)
	sales := dishSales(req)
	assumptions := []any{
		fmt.Sprintf("预测基于证据窗口 %s 至 %s 内历史销量，样本量 N=%d。", req.Evidence.WindowStart, req.Evidence.WindowEnd, req.Evidence.SampleSize),
		"未考虑突发天气、临时活动与竞品变化，请结合当日预订进度调整备货。",
	}
	items := make([]any, 0, len(dishes))
	if len(dishes) == 0 {
		assumptions = append(assumptions, "当前商户暂无在售菜品数据，建议先完善菜品库后再生成备货建议。")
		return items, assumptions
	}
	conf := "medium"
	if req.Evidence.SampleSize < 5 {
		conf = "low"
	}
	for i, d := range dishes {
		if i >= 20 {
			break
		}
		sold := sales[d.ID]
		low := sold
		high := sold + sold/2 + 1
		if low < 1 && sold == 0 {
			low = 1
			high = 3
		}
		suggested := (low + high + 1) / 2
		if suggested > high {
			suggested = high
		}
		items = append(items, map[string]any{
			"dish_id":       d.ID,
			"name":          d.Name,
			"suggested_qty": suggested,
			"range_low":     low,
			"range_high":    high,
			"confidence":    conf,
			"rationale":     fmt.Sprintf("近窗口销量 %d 份，按保守区间估算并留出波动余量。", sold),
		})
	}
	return items, assumptions
}

func publishTiming(req GenerateRequest) []any {
	peak := 18
	if req.Data != nil {
		if n, ok := toInt(req.Data["peak_hour"]); ok && n >= 0 && n <= 23 {
			peak = n
		}
	}
	conf := "medium"
	if req.Evidence.SampleSize < 5 {
		conf = "low"
	}
	slot := func(offset int) string {
		h := (peak + offset + 24) % 24
		return fmt.Sprintf("%02d:00", h)
	}
	return []any{
		map[string]any{"time": slot(-2), "rationale": "提前预热发布，给顾客留出规划时间。", "confidence": conf},
		map[string]any{"time": slot(0), "rationale": fmt.Sprintf("结合历史下单高峰时段（约 %02d:00）发布。", peak), "confidence": conf},
		map[string]any{"time": slot(2), "rationale": "晚市补推，覆盖临时决定就餐的顾客。", "confidence": conf},
	}
}

func trialSuggestions(req GenerateRequest) []any {
	topic := constraintString(req, "topic", "时段经营")
	refs := []any{
		fmt.Sprintf("证据窗口 %s ~ %s", req.Evidence.WindowStart, req.Evidence.WindowEnd),
		fmt.Sprintf("样本量 N=%d", req.Evidence.SampleSize),
	}
	return []any{
		map[string]any{
			"title":         topic + "小份试吃组合",
			"rationale":     "以较小分量降低首次尝试门槛，观察顾客反馈后再决定是否固定上线。",
			"evidence_refs": refs,
		},
		map[string]any{
			"title":         "闲时时段限定搭配",
			"rationale":     "在客流较低的时段推出限定搭配，测试价格带与出品效率。",
			"evidence_refs": refs,
		},
		map[string]any{
			"title":         "老客回访尝新邀请",
			"rationale":     "面向近期到店顾客收集新品意见，注意仅作试吃邀请，不做夸大宣传。",
			"evidence_refs": refs,
		},
	}
}

func cityRecommendations(req GenerateRequest) []any {
	refs := []any{
		fmt.Sprintf("城市样本量 N=%d", req.Evidence.SampleSize),
		fmt.Sprintf("证据窗口 %s ~ %s", req.Evidence.WindowStart, req.Evidence.WindowEnd),
	}
	return []any{
		map[string]any{
			"title":       "夜间美食地图推荐思路",
			"body":        "按商圈与营业时段整理城市夜间餐饮去处，内容以商户公开信息为准，不虚构评分与人气排名。",
			"reason":      "帮助顾客按位置和时段快速决策。",
			"source_refs": refs,
		},
		map[string]any{
			"title":       "本地夜宵搭配指南",
			"body":        "围绕主食、小吃与饮品的通用搭配思路输出选题建议，具体菜品以各商户页面为准。",
			"reason":      "通用选题适合跨商户复用，避免单店依赖。",
			"source_refs": refs,
		},
		map[string]any{
			"title":       "商户经营小贴士合集",
			"body":        "汇总备货、发布时段与顾客沟通的通用方法，栏目化连载。",
			"reason":      "面向商户侧的知识型内容有助于提升城市运营活跃度。",
			"source_refs": refs,
		},
	}
}

func cityContentPlan(req GenerateRequest) []any {
	base := time.Now().UTC()
	if t, err := time.Parse(time.RFC3339, req.Evidence.WindowEnd); err == nil {
		base = t.UTC()
	} else if t, err := time.Parse("2006-01-02", req.Evidence.WindowEnd); err == nil {
		base = t.UTC()
	}
	themes := []string{"夜间美食地图", "商户备货小贴士", "顾客互动话题", "本地夜宵搭配", "周末场次预告", "经营复盘方法", "下周活动预热"}
	channels := []string{"official_account", "short_video", "official_account", "community", "short_video", "official_account", "community"}
	days := make([]any, 0, 7)
	for i := 0; i < 7; i++ {
		d := base.AddDate(0, 0, i+1).Format("2006-01-02")
		days = append(days, map[string]any{
			"date":       d,
			"theme":      themes[i],
			"channel":    channels[i],
			"draft_hint": fmt.Sprintf("围绕「%s」输出 1 条通用内容，引用公开信息，不承诺具体价格。", themes[i]),
		})
	}
	return days
}

func cityTrainingTasks(req GenerateRequest) []any {
	return []any{
		map[string]any{"title": "新商户入驻首周运营清单", "description": "梳理门店资料、场次发布、核销流程与顾客回复要点。"},
		map[string]any{"title": "AI 建议人工确认规范", "description": "说明 AI 建议仅供辅助，批准前需核对价格、库存与宣传措辞。"},
		map[string]any{"title": "夜间场次备货方法", "description": "讲解如何结合历史销量与证据窗口设定备货区间。"},
	}
}

func knowledgeSummary(req GenerateRequest) string {
	n := req.Evidence.SampleSize
	var b strings.Builder
	b.WriteString("## 城市夜间经营摘要\n\n")
	b.WriteString(fmt.Sprintf("统计窗口：%s 至 %s；样本量 N=%d。\n\n", req.Evidence.WindowStart, req.Evidence.WindowEnd, n))
	if req.Data == nil {
		req.Data = map[string]any{}
	}
	if n < 5 {
		b.WriteString("样本量不足（N<5），按跨商户聚合脱敏规则不展示逐条明细，仅保留汇总口径。\n\n")
	} else {
		b.WriteString("以下内容为跨商户聚合统计，不包含任何单店明细与身份信息：\n\n")
	}
	writeAgg := func(label, key string) {
		if v, ok := req.Data[key]; ok {
			if n, ok := toInt(v); ok {
				b.WriteString(fmt.Sprintf("- %s：%d\n", label, n))
			}
		}
	}
	writeAgg("覆盖商户总数", "merchants_total")
	writeAgg("窗口内有有效订单的商户数", "merchants_with_orders")
	writeAgg("有效订单总数", "orders_total")
	if cats := knowledgeCategories(req.Data); len(cats) > 0 {
		b.WriteString("- 热门品类：" + strings.Join(cats, "、") + "\n")
	}
	b.WriteString("\n> 说明：以上为聚合口径，仅用于经营参考，不替代门店实际判断。")
	return b.String()
}

func knowledgeCategories(data map[string]any) []string {
	var out []string
	switch v := data["top_categories"].(type) {
	case []any:
		for _, it := range v {
			if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, v...)
	}
	sort.Strings(out)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// normalizeNumber 把模板/JSON 中的数值统一为 int（用于写入证据窗口）。
func normalizeNumber(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}
