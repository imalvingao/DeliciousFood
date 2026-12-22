package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// TestAC14_ReviewModerationAndAppeal 对应 AC-14：评价仅认证消费、低分不可仅因低分删除、举报/申诉留痕。
//
// 可执行部分：
//   - 静态（契约/文档）：
//     POST /v1/bookings/{id}/review（摘要“仅 redeemed”）与 CreateReviewRequest（rating 1-5 required）存在；
//     OpenAPI 错误码表含 RULE_VIOLATION(422) 与 ALREADY_REDEEMED(409)；
//     /v1/moderation/reports(201)、/v1/moderation/cases/{id}/appeal(201)、/v1/moderation/mine(200)、
//     /v1/admin/moderation-cases(200)、/:id/resolve(200)、/:id/appeals/decide(200) 存在；
//     ReportRequest（target_type 枚举含 review、target_id/reason required）、AppealRequest（reason required）、
//     ModerationResolveRequest（resolution 枚举含 uphold/reject/hide/restore、required）字段齐全；
//     /v1/merchant/reviews、/:id/reply、/:id/report 存在。
//   - 运行时（T05 权限/开关策略，真实 MySQL 测试库）：
//     关闭 review.enabled：顾客提交评价 POST /v1/bookings/{id}/review 被 403 FEATURE_DISABLED(review.enabled) 拦截（无 bypass）；
//     商户评价列表/回复/举报、评价点赞（POST /v1/reviews/{id}/reactions）仍 bypass 开关（到达 501 骨架 → BLOCKED）；
//     开启 review.enabled：顾客提交评价到达 501 骨架（BLOCKED，T11 未交付）；
//     商户员工(staff，无 content.publish) 回复/举报评价 → 403 FORBIDDEN；顾客调用商户端回复/举报 → 403 FORBIDDEN；
//     未登录访问审核与评价接口 → 401 UNAUTHENTICATED；
//     顾客提交举报 / 申诉 / 查我的记录到达 501 骨架（BLOCKED，T11 未交付）；
//     管理员查看审核工单列表 / 处理 / 裁决申诉到达 501 骨架（BLOCKED）；普通顾客调用管理端审核接口 → 403 FORBIDDEN；
//     管理端审核接口不受 review.enabled 开关影响（关闭时不被 FEATURE_DISABLED 拒绝）。
//
// 阻塞部分（T11 未交付）：
//
//	未核销订单评价 → 422 RULE_VIOLATION；核销后可评；同一订单重复评价唯一约束；
//	1 星低分评价 status=published 不因低分隐藏；被举报并经 resolve uphold 后 hidden 且 moderation_case 记录处置说明/处理人；
//	申诉生成新 case 并可由平台复核裁决；举报/申诉/裁决全程留痕（moderation_case）。
func TestAC14_ReviewModerationAndAppeal(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")

	// ---- 1. 静态：契约 ----
	for _, want := range []string{
		"  /v1/bookings/{id}/review:",
		"summary: 提交评价（仅 redeemed）",
		"  /v1/moderation/reports:",
		"  /v1/moderation/cases/{id}/appeal:",
		"  /v1/moderation/mine:",
		"  /v1/admin/moderation-cases:",
		"  /v1/admin/moderation-cases/{id}/resolve:",
		"  /v1/admin/moderation-cases/{id}/appeals/decide:",
		"  /v1/merchant/reviews:",
		"  /v1/merchant/reviews/{id}/reply:",
		"  /v1/merchant/reviews/{id}/report:",
		"  /v1/reviews/{id}/reactions:",
		"RULE_VIOLATION",
		"ALREADY_REDEEMED",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("AC-14 OpenAPI 契约缺少 %q", want)
		}
	}
	createReview := ac12SchemaBlock(t, spec, "    CreateReviewRequest:")
	for _, want := range []string{"rating", "1-5", "minimum: 1", "maximum: 5", "content", "images"} {
		if !strings.Contains(createReview, want) {
			t.Errorf("AC-14 CreateReviewRequest 缺少 %q", want)
		}
	}
	if !ac12BlockHasRequired(createReview, "rating") {
		t.Errorf("AC-14 CreateReviewRequest 应将 rating 声明为 required")
	}

	report := ac12SchemaBlock(t, spec, "    ReportRequest:")
	for _, want := range []string{"target_type", "- review", "target_id", "reason", "detail", "evidence_urls"} {
		if !strings.Contains(report, want) {
			t.Errorf("AC-14 ReportRequest 缺少 %q", want)
		}
	}
	for _, req := range []string{"target_type", "target_id", "reason"} {
		if !ac12BlockHasRequired(report, req) {
			t.Errorf("AC-14 ReportRequest 应将 %s 声明为 required", req)
		}
	}
	appeal := ac12SchemaBlock(t, spec, "    AppealRequest:")
	if !strings.Contains(appeal, "reason") || !ac12BlockHasRequired(appeal, "reason") {
		t.Errorf("AC-14 AppealRequest 应含 reason 且为 required")
	}
	resolve := ac12SchemaBlock(t, spec, "    ModerationResolveRequest:")
	for _, want := range []string{"resolution", "- uphold", "- reject", "- hide", "- restore", "note"} {
		if !strings.Contains(resolve, want) {
			t.Errorf("AC-14 ModerationResolveRequest 缺少 %q", want)
		}
	}
	if !ac12BlockHasRequired(resolve, "resolution") {
		t.Errorf("AC-14 ModerationResolveRequest 应将 resolution 声明为 required")
	}

	// 契约差距：ReviewStatus 枚举缺少 published/hidden；ModerationCase 缺少 handling_note/handled_by。
	reviewStatus := ac12SchemaBlock(t, spec, "    ReviewStatus:")
	for _, want := range []string{"published", "hidden"} {
		if !strings.Contains(reviewStatus, "- "+want) {
			t.Logf("GAP AC-14: ReviewStatus 枚举缺少 %q（当前仅 pending/approved/rejected），低分评价发布/被处置隐藏的对外状态契约待 T11 与 OpenAPI 对齐", want)
		}
	}
	modCase := ac12SchemaBlock(t, spec, "    ModerationCase:")
	for _, want := range []string{"handling_note", "handled_by"} {
		if !strings.Contains(modCase, want) {
			t.Logf("GAP AC-14: ModerationCase 契约缺少 %q（当前为 resolution_note/resolved_by），举报/申诉处置留痕字段命名待与 AC-14 细化口径对齐", want)
		}
	}

	// ---- 2. 运行时：权限与开关（T05 策略；T11 未交付 → 骨架 501） ----
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	admin := f.tokens["admin"]
	operator := f.tokens["operator"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["cust2"]
	probe := acID(940)

	// 未登录 → 401
	for _, tc := range []struct{ method, path string }{
		{"POST", "/v1/bookings/" + probe + "/review"},
		{"POST", "/v1/moderation/reports"},
		{"POST", "/v1/moderation/cases/" + probe + "/appeal"},
		{"GET", "/v1/moderation/mine"},
	} {
		w := f.do(tc.method, tc.path, "", `{}`, nil)
		requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-14 未登录 "+tc.method+" "+tc.path+" 应 401")
	}
	// 非管理员调用管理端审核接口 → 403 FORBIDDEN
	w := f.do("GET", "/v1/admin/moderation-cases", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 顾客访问管理端审核工单应 403")
	w = f.do("POST", "/v1/admin/moderation-cases/"+probe+"/resolve", owner, `{"resolution":"uphold","note":"TEST_越权"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 商户老板处理审核工单应 403")
	w = f.do("GET", "/v1/admin/moderation-cases", operator, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 城市运营访问管理端审核工单应 403")

	// 商户员工（无 content.publish）回复/举报评价 → 403 FORBIDDEN；顾客调用商户端 → 403 FORBIDDEN
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/reply", staff, `{"content":"TEST_员工回复"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 商户员工回复评价应 403（需 content.publish）")
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/report", staff, `{"target_type":"review","target_id":"`+probe+`","reason":"TEST_员工举报"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 商户员工举报评价应 403（需 content.publish）")
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/reply", cust, `{"content":"TEST_顾客越权回复"}`, nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 顾客调用商户回复评价应 403")
	w = f.do("GET", "/v1/merchant/reviews", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-14 顾客访问商户评价列表应 403")

	// 关闭 review.enabled：顾客提交评价被拦截（无 bypass）
	f.setGlobalFlag("review.enabled", false)
	w = f.do("POST", "/v1/bookings/"+probe+"/review", cust, `{"rating":5,"content":"TEST_验收评价"}`, nil)
	expectFeatureDisabled(t, w, "review.enabled", "AC-14 关闭 review.enabled 后 POST /v1/bookings/{id}/review 应 403")
	if acTableExists(t, gdb, "review") {
		if n := acCountRows(t, gdb, "review", ""); n != 0 {
			t.Errorf("AC-14 关闭开关时提交评价不应写入 review，实际 %d 行", n)
		}
	}
	// 关闭 review.enabled：商户评价列表/回复/举报、评价 reaction 均 bypass（到达 501 骨架 → BLOCKED）
	w = f.do("GET", "/v1/merchant/reviews?page=1&page_size=20", owner, "", nil)
	expectNotFeatureDisabled(t, w, "AC-14 关闭 review.enabled 后 GET /v1/merchant/reviews 应 bypass")
	expectBlockedOr(t, w, http.StatusOK, "AC-14 关闭开关后 GET /v1/merchant/reviews bypass")
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/reply", owner, `{"content":"TEST_商户回复"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-14 关闭 review.enabled 后 POST /v1/merchant/reviews/:id/reply 应 bypass")
	expectHandlerReached(t, w, "AC-14 关闭开关后 POST /v1/merchant/reviews/:id/reply bypass", http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/report", owner, `{"target_type":"review","target_id":"`+probe+`","reason":"TEST_商户举报"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-14 关闭 review.enabled 后 POST /v1/merchant/reviews/:id/report 应 bypass")
	expectHandlerReached(t, w, "AC-14 关闭开关后 POST /v1/merchant/reviews/:id/report bypass", http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/reviews/"+probe+"/reactions", cust, `{"type":"like"}`, nil)
	expectNotFeatureDisabled(t, w, "AC-14 关闭 review.enabled 后 POST /v1/reviews/:id/reactions 应 bypass")
	expectHandlerReached(t, w, "AC-14 关闭开关后 POST /v1/reviews/:id/reactions bypass", http.StatusNotFound, http.StatusBadRequest)

	// 关闭 review.enabled 时管理端审核接口不受影响（不因 review.enabled 被拒绝）
	w = f.do("GET", "/v1/admin/moderation-cases?page=1&page_size=20", admin, "", nil)
	expectNotFeatureDisabled(t, w, "AC-14 关闭 review.enabled 时 GET /v1/admin/moderation-cases 不应被开关拒绝")
	expectBlockedOr(t, w, http.StatusOK, "AC-14 GET /v1/admin/moderation-cases")

	// 重新开启 review.enabled：评价提交到达 501 骨架（BLOCKED）
	f.setGlobalFlag("review.enabled", true)
	w = f.do("POST", "/v1/bookings/"+probe+"/review", cust, `{"rating":5,"content":"TEST_验收评价"}`, nil)
	expectHandlerReached(t, w, "AC-14 开启 review.enabled 顾客提交评价（不存在订单）", http.StatusCreated, http.StatusNotFound, http.StatusBadRequest, http.StatusUnprocessableEntity)
	w = f.do("GET", "/v1/merchant/reviews?page=1&page_size=20", owner, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-14 开启 review.enabled 商户评价列表")
	w = f.do("POST", "/v1/merchant/reviews/"+probe+"/reply", owner, `{"content":"TEST_商户回复"}`, nil)
	expectHandlerReached(t, w, "AC-14 开启 review.enabled 商户回复评价（不存在评价）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)

	// 审核链路骨架 → BLOCKED（T11 未交付）
	reportBody := `{"target_type":"review","target_id":"` + probe + `","reason":"TEST_举报低分评价","detail":"TEST_验收举报"}`
	w = f.do("POST", "/v1/moderation/reports", cust, reportBody, nil)
	expectHandlerReached(t, w, "AC-14 顾客提交举报（不存在目标）", http.StatusCreated, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/moderation/cases/"+probe+"/appeal", cust2, `{"reason":"TEST_申诉理由"}`, nil)
	expectHandlerReached(t, w, "AC-14 提交申诉（不存在工单）", http.StatusCreated, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("GET", "/v1/moderation/mine?page=1&page_size=20", cust, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-14 我的举报/申诉记录 GET /v1/moderation/mine")
	w = f.do("POST", "/v1/admin/moderation-cases/"+probe+"/resolve", admin, `{"resolution":"uphold","note":"TEST_处置说明"}`, nil)
	expectHandlerReached(t, w, "AC-14 管理员处理审核工单（不存在工单）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/admin/moderation-cases/"+probe+"/appeals/decide", admin, `{"decision":"uphold","note":"TEST_复核裁决"}`, nil)
	expectHandlerReached(t, w, "AC-14 管理员裁决申诉（不存在工单）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)

	// ---- 3. 领域表与业务断言（T11 未交付 → GAP/BLOCKED） ----
	for _, tbl := range []string{"review", "moderation_case", "booking"} {
		if !acTableExists(t, gdb, tbl) {
			t.Logf("GAP AC-14: 领域表 %s 尚未创建（T11 未交付）", tbl)
		}
	}
	t.Logf("BLOCKED AC-14: 未核销订单评价 422 RULE_VIOLATION、核销后可评与每单唯一、1 星低分不被隐藏（published）、举报 uphold 后 hidden 且工单留痕（handling_note/handled_by）、申诉生成新 case 与平台复核、评价/举报/申诉/裁决审计留痕 —— 依赖 T11（internal/social 当前为骨架 501）")
}
