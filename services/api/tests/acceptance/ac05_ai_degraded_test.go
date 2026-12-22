package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// TestAC05_AIAssistantContractAndFeatureGates 对应 AC-05：
// AI 生成、有依据建议、人工审批、反馈留痕可演示；配置缺失明确降级。
//
// 可执行部分：
//   - 静态（OpenAPI 契约）：AI 状态含 degraded 枚举与“未配置→degraded”语义；
//     AiAdvice 含 evidence_window / sample_size / approval_status / approved_by / feedback 字段；
//     AiFeedbackRequest 含 adopted；AiAdviceRequest.assistant_type 枚举 material/business/city；
//     契约未把降级定义为 5xx（202 受理 + 状态模型）。
//     注：架构草案中的 uncertainty_note / generation_job / output.degraded 未出现在 OpenAPI 契约中，作为契约差距记录日志。
//   - 运行时（T05 开关策略）：默认 ai.material / ai.business / ai.city 均为开启；
//     POST /v1/ai/advice 按 body 中 assistant_type 动态选择开关（关闭对应键 → 403 FEATURE_DISABLED）；
//     GET /v1/ai/advice、GET /v1/ai/advice/:id、approve/feedback/reject 为 anyOf（三者全关 → 403 且 key=ai.material，
//     任一开启即放行到 handler）；GET /v1/ai/status 不受 AI 开关拦截；未登录 401。
//
// 阻塞部分（T20 业务模块未交付，internal/ai 为骨架）：AI_PROVIDER 为空时 202/200 降级返回、
// mock 生成 business.prep_forecast 的 evidence_window/sample_size/uncertainty_note、审批写 approved_by + 审计、
// feedback 写 adopted、AI 建议不改变 session_menu_item.price_fen/capacity 的前后断言 —— 端点 501，记 BLOCKED。
func TestAC05_AIAssistantContractAndFeatureGates(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")

	// ---- 1. 静态：OpenAPI 契约覆盖降级与人工审批/反馈留痕 ----
	for _, want := range []string{
		"AiStatusResponse",
		"未配置→degraded",
		"- degraded",
		"evidence_window",
		"sample_size",
		"approval_status",
		"approved_by",
		"AiFeedbackRequest",
		"adopted",
		"AiAdviceRequest",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("AC-05 OpenAPI 契约缺少 %q", want)
		}
	}
	// 降级以 200/202 + 状态字段表达，而不是 5xx：POST /v1/ai/advice 仅声明 202 受理。
	if !strings.Contains(spec, "创建 AI 建议生成任务（202 {job_id,status}）") {
		t.Errorf("AC-05 OpenAPI 应声明 POST /v1/ai/advice 返回 202 受理")
	}
	// 契约差距：架构草案引用的字段/表名未进入 OpenAPI，记录为遗留差距（待 T20 交付时补齐契约）。
	for _, gap := range []string{"uncertainty_note", "generation_job", "output.degraded"} {
		if !strings.Contains(spec, gap) {
			t.Logf("GAP AC-05: OpenAPI 契约尚未定义 %q（架构草案 AC-05 细化要求，待 T20 契约补齐后断言）", gap)
		}
	}

	// ---- 2. 运行时：开关策略与动态 AI 助手键 ----
	gdb := acSetup(t)
	f := acSeed(t, gdb)

	// 默认开启（无任何覆盖行）：POST /v1/ai/advice 不应被 FEATURE_DISABLED 拦截，应到达 501 骨架。
	for _, at := range []string{"material", "business", "city"} {
		w := f.do("POST", "/v1/ai/advice", f.tokens["admin"],
			`{"assistant_type":"`+at+`","task_type":"prep_forecast","scope_type":"merchant","scope_id":"`+f.merchantA1+`"}`, nil)
		if !expectBlockedOr(t, w, http.StatusAccepted, "AC-05 默认开启时 POST /v1/ai/advice assistant_type="+at+"（T20 未交付）") {
			if w.Code == http.StatusForbidden {
				t.Fatalf("AC-05 默认应开启 ai.* 开关，assistant_type=%s 却被 403: %s", at, w.Body.String())
			}
		}
	}
	// 未登录 → 401（不泄露开关状态）。
	w := f.do("POST", "/v1/ai/advice", "", `{"assistant_type":"business","task_type":"prep_forecast","scope_type":"merchant","scope_id":"`+f.merchantA1+`"}`, nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-05 未登录创建 AI 建议应 401")

	// 逐一关闭 ai.* 键：动态映射 assistant_type → feature_key，并写 feature_flag.denied 审计。
	cases := []struct {
		assistantType string
		key           string
	}{
		{"material", "ai.material"},
		{"business", "ai.business"},
		{"city", "ai.city"},
	}
	for _, tc := range cases {
		f.setGlobalFlag(tc.key, false)
		w = f.do("POST", "/v1/ai/advice", f.tokens["admin"],
			`{"assistant_type":"`+tc.assistantType+`","task_type":"prep_forecast","scope_type":"merchant","scope_id":"`+f.merchantA1+`"}`, nil)
		expectFeatureDisabled(t, w, tc.key, "AC-05 关闭 "+tc.key+" 后 assistant_type="+tc.assistantType+" 应 403")
		row := f.findAudit("action = ? AND target_id = ?", "feature_flag.denied", "POST /v1/ai/advice")
		after := acDecodeAuditAfter(t, row)
		if after["feature_key"] != tc.key {
			t.Fatalf("AC-05 feature_flag.denied feature_key=%v, want %s", after["feature_key"], tc.key)
		}
		f.setGlobalFlag(tc.key, true)
	}

	// 未知 / 缺失 assistant_type：不命中任何 ai.* 键，交由 handler 校验（501 → BLOCKED，非 403 FEATURE_DISABLED）。
	w = f.do("POST", "/v1/ai/advice", f.tokens["admin"],
		`{"assistant_type":"unknown","task_type":"x","scope_type":"merchant","scope_id":"`+f.merchantA1+`"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-05 未知 assistant_type 不应被功能开关拒绝")
	expectBlockedOr(t, w, http.StatusBadRequest, "AC-05 未知 assistant_type 校验（T20 未交付）")

	// 三者全关：GET /v1/ai/advice、GET /v1/ai/advice/:id 与 approve/feedback/reject（anyOf）均 403 且 key=firstKey ai.material。
	for _, key := range []string{"ai.material", "ai.business", "ai.city"} {
		f.setGlobalFlag(key, false)
	}
	probeID := acID(901)
	w = f.do("GET", "/v1/ai/advice", f.tokens["admin"], "", nil)
	expectFeatureDisabled(t, w, "ai.material", "AC-05 ai.* 全关时 GET /v1/ai/advice 应 403（anyOf 首键）")
	w = f.do("GET", "/v1/ai/advice/"+probeID, f.tokens["admin"], "", nil)
	expectFeatureDisabled(t, w, "ai.material", "AC-05 ai.* 全关时 GET /v1/ai/advice/:id 应 403")
	for _, action := range []string{"approve", "reject"} {
		w = f.do("POST", "/v1/ai/advice/"+probeID+"/"+action, f.tokens["admin"], `{"note":"TEST_验收"}`, nil)
		expectFeatureDisabled(t, w, "ai.material", "AC-05 ai.* 全关时 POST /v1/ai/advice/:id/"+action+" 应 403")
	}
	w = f.do("POST", "/v1/ai/advice/"+probeID+"/feedback", f.tokens["admin"], `{"adopted":true,"effect_note":"TEST_验收"}`, nil)
	expectFeatureDisabled(t, w, "ai.material", "AC-05 ai.* 全关时 POST /v1/ai/advice/:id/feedback 应 403")

	// 仅开启 ai.business：anyOf 放行（首个非关闭键命中），到达 501 骨架。
	f.setGlobalFlag("ai.business", true)
	w = f.do("GET", "/v1/ai/advice", f.tokens["admin"], "", nil)
	expectNotFeatureDisabled(t, w, "AC-05 仅 ai.business 开启时 GET /v1/ai/advice 应放行")
	expectBlockedOr(t, w, http.StatusOK, "AC-05 GET /v1/ai/advice（T20 未交付）")
	w = f.do("GET", "/v1/ai/advice/"+probeID, f.tokens["admin"], "", nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-05 GET /v1/ai/advice/:id（T20 已交付：不存在建议 404）")
	w = f.do("POST", "/v1/ai/advice/"+probeID+"/approve", f.tokens["admin"], `{"note":"TEST_验收"}`, nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-05 POST /v1/ai/advice/:id/approve（T20 已交付：不存在建议 404）")
	w = f.do("POST", "/v1/ai/advice/"+probeID+"/feedback", f.tokens["admin"], `{"adopted":true,"effect_note":"TEST_验收"}`, nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-05 POST /v1/ai/advice/:id/feedback（T20 已交付：不存在建议 404）")

	// GET /v1/ai/status 不接受 AI 开关控制：三者全关时仍应到达 handler（501 BLOCKED，非 403）。
	w = f.do("GET", "/v1/ai/status", f.tokens["admin"], "", nil)
	expectNotFeatureDisabled(t, w, "AC-05 GET /v1/ai/status 不受 ai.* 开关拦截")
	if expectBlockedOr(t, w, http.StatusOK, "AC-05 GET /v1/ai/status（T20 未交付）") {
		t.Logf("BLOCKED AC-05: AI_PROVIDER 为空时应返回 status=degraded 且非 5xx；mock 生成 evidence/审批 approved_by/feedback adopted/不修改菜单价格与容量 —— 依赖 T20（internal/ai 当前为骨架 501）")
	}

	// ---- 3. 触发开关拒绝的审计已落库（验证审计字段完整性） ----
	if f.countAudit("feature_flag.denied", f.adminID) < 8 {
		t.Fatalf("AC-05 开关拒绝审计条数不足: %d", f.countAudit("feature_flag.denied", f.adminID))
	}
}
