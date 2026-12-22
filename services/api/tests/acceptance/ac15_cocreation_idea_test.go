package acceptance

import (
	"net/http"
	"strings"
	"testing"
)

// TestAC15_CoCreationIdeaLifecycle 对应 AC-15：共创提议→回复→采纳→试做→上架→命名需同意全流程。
//
// 可执行部分：
//   - 静态（契约/文档）：
//     /v1/ideas（GET 公开/ POST 顾客提交 201）、/v1/ideas/{id}（GET 公开 200）、/v1/ideas/{id}/votes（POST 200 / DELETE 204）、
//     /v1/ideas/{id}/comments（POST 201）、/v1/merchant/ideas（GET）、
//     /v1/merchant/ideas/{id}/{reply,accept,reject,trial,launch}（POST）存在；
//     IdeaStatus 枚举含 submitted/voting/accepted/rejected/trial/launched/archived；
//     CoCreationIdea 含 merchant_reply/reply_at/launched_dish_id/consent_record/vote_count/comment_count；
//     IdeaCreateRequest（merchant_id/title/description required）、IdeaLaunchRequest（dish_id/consent_record required，“需 consent_record + dish_id”）、
//     CommentRequest（content required）字段齐全。
//   - 运行时（T05 权限/开关策略，真实 MySQL 测试库）：
//     关闭 co_creation.enabled：POST /v1/ideas、POST/DELETE /v1/ideas/{id}/votes、POST /v1/ideas/{id}/comments 被 403 FEATURE_DISABLED(co_creation.enabled) 拦截（无 bypass）；
//     提议列表/详情（公开）与 DELETE votes、商户端 ideas 列表/回复/采纳/拒绝/试做/上架 全 bypass（到达 501 骨架 → BLOCKED）；
//     开启 co_creation.enabled：顾客提交提议（含伪造 merchant_id）、投票、评论到达 501 骨架（BLOCKED，T11 未交付）；
//     未登录调用写接口 → 401 UNAUTHENTICATED；
//     商户员工(staff，无 session.edit/owner) 调用 回复/采纳/拒绝/试做/上架 → 403 FORBIDDEN（ownerOnly）；
//     顾客调用商户端提议动作 → 403 FORBIDDEN；
//     商户老板调用 回复/采纳/拒绝/试做/上架 到达 501 骨架（BLOCKED）。
//
// 阻塞部分（T11 未交付）：
//
//	提议全流程 submitted→reply→accepted→trial→launched（launched_dish_id 非空、consent_record/consent_record_json 落库）；
//	无同意记录时禁止使用昵称命名并返回 422；重复投票唯一约束（409 或幂等）；投票取消后票数回退；
//	POST /v1/ideas 不信任客户端伪造 merchant_id（路径/服务端校验为准）；
//	商户只能操作本商户提议（跨商户 404/403）；共创提议/动作审计留痕。
func TestAC15_CoCreationIdeaLifecycle(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")

	// ---- 1. 静态：契约 ----
	for _, want := range []string{
		"  /v1/ideas:",
		"  /v1/ideas/{id}:",
		"  /v1/ideas/{id}/votes:",
		"  /v1/ideas/{id}/comments:",
		"  /v1/merchant/ideas:",
		"  /v1/merchant/ideas/{id}/reply:",
		"  /v1/merchant/ideas/{id}/accept:",
		"  /v1/merchant/ideas/{id}/reject:",
		"  /v1/merchant/ideas/{id}/trial:",
		"  /v1/merchant/ideas/{id}/launch:",
		"summary: 提交共创提议（顾客）",
		"summary: 上架并关联菜品（需 consent_record + dish_id）",
	} {
		if !strings.Contains(spec, want) {
			t.Errorf("AC-15 OpenAPI 契约缺少 %q", want)
		}
	}
	ideaStatus := ac12SchemaBlock(t, spec, "    IdeaStatus:")
	for _, want := range []string{"- submitted", "- voting", "- accepted", "- rejected", "- trial", "- launched", "- archived"} {
		if !strings.Contains(ideaStatus, want) {
			t.Errorf("AC-15 IdeaStatus 枚举缺少 %q", want)
		}
	}
	idea := ac12SchemaBlock(t, spec, "    CoCreationIdea:")
	for _, want := range []string{"merchant_id", "title", "description", "status", "vote_count", "comment_count", "merchant_reply", "reply_at", "launched_dish_id", "consent_record"} {
		if !strings.Contains(idea, want) {
			t.Errorf("AC-15 CoCreationIdea 缺少字段 %q", want)
		}
	}
	create := ac12SchemaBlock(t, spec, "    IdeaCreateRequest:")
	for _, want := range []string{"merchant_id", "title", "description"} {
		if !strings.Contains(create, want) {
			t.Errorf("AC-15 IdeaCreateRequest 缺少字段 %q", want)
		}
		if !ac12BlockHasRequired(create, want) {
			t.Errorf("AC-15 IdeaCreateRequest 应将 %s 声明为 required", want)
		}
	}
	launch := ac12SchemaBlock(t, spec, "    IdeaLaunchRequest:")
	for _, want := range []string{"dish_id", "consent_record", "note"} {
		if !strings.Contains(launch, want) {
			t.Errorf("AC-15 IdeaLaunchRequest 缺少字段 %q", want)
		}
	}
	for _, req := range []string{"dish_id", "consent_record"} {
		if !ac12BlockHasRequired(launch, req) {
			t.Errorf("AC-15 IdeaLaunchRequest 应将 %s 声明为 required", req)
		}
	}
	comment := ac12SchemaBlock(t, spec, "    CommentRequest:")
	if !strings.Contains(comment, "content") || !ac12BlockHasRequired(comment, "content") {
		t.Errorf("AC-15 CommentRequest 应含 content 且为 required")
	}
	// 契约差距：同意记录字段当前为 string 的 consent_record，而 AC-15 细化口径为 consent_record_json。
	if !strings.Contains(spec, "consent_record_json") {
		t.Logf("GAP AC-15: OpenAPI 仅声明 consent_record(string)，缺少 consent_record_json 结构化同意记录；命名需同意（无同意禁止使用昵称并 422）的契约待 T11 补齐")
	}
	if !strings.Contains(spec, "422") {
		t.Errorf("AC-15 OpenAPI 应声明 422 错误响应（同意缺失/校验失败）")
	}

	// ---- 2. 运行时：权限与开关（T05 策略；T11 未交付 → 骨架 501） ----
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	owner := f.tokens["owner"]
	staff := f.tokens["staff"]
	cust := f.tokens["customer"]
	cust2 := f.tokens["cust2"]
	probe := acID(950)

	// 未登录 → 401
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/v1/ideas", `{"merchant_id":"` + f.merchantA1 + `","title":"TEST_提议","description":"TEST_说明"}`},
		{"POST", "/v1/ideas/" + probe + "/votes", `{}`},
		{"DELETE", "/v1/ideas/" + probe + "/votes", ``},
		{"POST", "/v1/ideas/" + probe + "/comments", `{"content":"TEST_评论"}`},
	} {
		w := f.do(tc.method, tc.path, "", tc.body, nil)
		requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-15 未登录 "+tc.method+" "+tc.path+" 应 401")
	}

	// 商户员工（无 session.edit / 非 owner）调用提议动作 → 403 FORBIDDEN（ownerOnly）
	for _, act := range []struct{ path, body string }{
		{"reply", `{"content":"TEST_回复"}`},
		{"accept", `{"note":"TEST_采纳"}`},
		{"reject", `{"note":"TEST_拒绝"}`},
		{"trial", `{"note":"TEST_试做"}`},
		{"launch", `{"dish_id":"` + probe + `","consent_record":"TEST_同意记录"}`},
	} {
		w := f.do("POST", "/v1/merchant/ideas/"+probe+"/"+act.path, staff, act.body, nil)
		requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-15 商户员工 "+act.path+" 提议应 403")
		w = f.do("POST", "/v1/merchant/ideas/"+probe+"/"+act.path, cust, act.body, nil)
		requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-15 顾客调用商户端 "+act.path+" 提议应 403")
	}
	// 商户员工可读 GET /v1/merchant/ideas（到达骨架）。
	w := f.do("GET", "/v1/merchant/ideas?page=1&page_size=20", staff, "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-15 商户员工查看提议列表 GET /v1/merchant/ideas")
	w = f.do("GET", "/v1/merchant/ideas?page=1&page_size=20", cust, "", nil)
	requireErrCode(t, w, http.StatusForbidden, "FORBIDDEN", "AC-15 顾客访问商户提议列表应 403")

	// 关闭 co_creation.enabled：写操作被拦截（无 bypass）
	f.setGlobalFlag("co_creation.enabled", false)
	ideaBody := `{"merchant_id":"` + f.merchantA1 + `","title":"TEST_验收提议","description":"TEST_验收说明"}`
	w = f.do("POST", "/v1/ideas", cust, ideaBody, nil)
	expectFeatureDisabled(t, w, "co_creation.enabled", "AC-15 关闭 co_creation.enabled 后 POST /v1/ideas 应 403")
	w = f.do("POST", "/v1/ideas/"+probe+"/votes", cust, `{}`, nil)
	expectFeatureDisabled(t, w, "co_creation.enabled", "AC-15 关闭 co_creation.enabled 后 POST /v1/ideas/:id/votes 应 403")
	w = f.do("POST", "/v1/ideas/"+probe+"/comments", cust, `{"content":"TEST_评论"}`, nil)
	expectFeatureDisabled(t, w, "co_creation.enabled", "AC-15 关闭 co_creation.enabled 后 POST /v1/ideas/:id/comments 应 403")
	if acTableExists(t, gdb, "co_creation_idea") {
		if n := acCountRows(t, gdb, "co_creation_idea", ""); n != 0 {
			t.Errorf("AC-15 关闭开关时提交提议不应写入 co_creation_idea，实际 %d 行", n)
		}
	}

	// 关闭开关时：公开列表/详情、取消投票、商户端动作全部 bypass（到达 501 骨架 → BLOCKED）
	w = f.do("GET", "/v1/ideas?page=1&page_size=20", "", "", nil)
	expectNotFeatureDisabled(t, w, "AC-15 关闭 co_creation.enabled 后 GET /v1/ideas 应 bypass")
	expectBlockedOr(t, w, http.StatusOK, "AC-15 关闭开关后 GET /v1/ideas bypass")
	w = f.do("GET", "/v1/ideas/"+probe, "", "", nil)
	expectNotFeatureDisabled(t, w, "AC-15 关闭 co_creation.enabled 后 GET /v1/ideas/:id 应 bypass")
	expectHandlerReached(t, w, "AC-15 关闭开关后 GET /v1/ideas/:id bypass（不存在提议）", http.StatusOK, http.StatusNotFound)
	w = f.do("DELETE", "/v1/ideas/"+probe+"/votes", cust, "", nil)
	expectNotFeatureDisabled(t, w, "AC-15 关闭 co_creation.enabled 后 DELETE /v1/ideas/:id/votes 应 bypass")
	expectHandlerReached(t, w, "AC-15 关闭开关后 DELETE /v1/ideas/:id/votes bypass（不存在提议）", http.StatusNoContent, http.StatusNotFound)
	w = f.do("GET", "/v1/merchant/ideas?page=1&page_size=20", owner, "", nil)
	expectNotFeatureDisabled(t, w, "AC-15 关闭 co_creation.enabled 后 GET /v1/merchant/ideas 应 bypass")
	expectBlockedOr(t, w, http.StatusOK, "AC-15 关闭开关后 GET /v1/merchant/ideas bypass")
	for _, act := range []struct{ path, body string }{
		{"reply", `{"content":"TEST_回复"}`},
		{"accept", `{"note":"TEST_采纳"}`},
		{"reject", `{"note":"TEST_拒绝"}`},
		{"trial", `{"note":"TEST_试做"}`},
		{"launch", `{"dish_id":"` + probe + `","consent_record":"TEST_同意记录"}`},
	} {
		w = f.do("POST", "/v1/merchant/ideas/"+probe+"/"+act.path, owner, act.body, nil)
		expectNotFeatureDisabled(t, w, "AC-15 关闭 co_creation.enabled 后 POST /v1/merchant/ideas/:id/"+act.path+" 应 bypass")
		expectHandlerReached(t, w, "AC-15 关闭开关后 POST /v1/merchant/ideas/:id/"+act.path+" bypass（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	}

	// 开启 co_creation.enabled：主流程到达 501 骨架（BLOCKED）
	f.setGlobalFlag("co_creation.enabled", true)
	w = f.do("POST", "/v1/ideas", cust, ideaBody, nil)
	expectBlockedOr(t, w, http.StatusCreated, "AC-15 顾客提交提议 POST /v1/ideas")
	// 伪造 merchant_id（指向 cityB 商户 B1）：服务端应以校验结果为准（骨架阶段仅记录 BLOCKED）。
	forged := `{"merchant_id":"` + f.merchantB1 + `","title":"TEST_伪造商户提议","description":"TEST_说明"}`
	w = f.do("POST", "/v1/ideas", cust2, forged, nil)
	expectHandlerReached(t, w, "AC-15 提交提议含他城商户 merchant_id（归属/伪造校验）", http.StatusCreated, http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusForbidden)
	w = f.do("POST", "/v1/ideas/"+probe+"/votes", cust, `{}`, nil)
	expectHandlerReached(t, w, "AC-15 投票 POST /v1/ideas/:id/votes（不存在提议）", http.StatusOK, http.StatusCreated, http.StatusNotFound)
	w = f.do("POST", "/v1/ideas/"+probe+"/comments", cust, `{"content":"TEST_提议评论"}`, nil)
	expectHandlerReached(t, w, "AC-15 评论 POST /v1/ideas/:id/comments（不存在提议）", http.StatusCreated, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("GET", "/v1/ideas?page=1&page_size=20", "", "", nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-15 公开提议列表 GET /v1/ideas")
	w = f.do("GET", "/v1/ideas/"+probe, "", "", nil)
	expectHandlerReached(t, w, "AC-15 提议详情 GET /v1/ideas/:id（不存在提议）", http.StatusOK, http.StatusNotFound)
	w = f.do("POST", "/v1/merchant/ideas/"+probe+"/reply", owner, `{"content":"TEST_感谢提议"}`, nil)
	expectHandlerReached(t, w, "AC-15 商户回复提议 POST /v1/merchant/ideas/:id/reply（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/merchant/ideas/"+probe+"/accept", owner, `{"note":"TEST_采纳"}`, nil)
	expectHandlerReached(t, w, "AC-15 商户采纳提议 POST /v1/merchant/ideas/:id/accept（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/merchant/ideas/"+probe+"/trial", owner, `{"note":"TEST_试做"}`, nil)
	expectHandlerReached(t, w, "AC-15 商户标记试做 POST /v1/merchant/ideas/:id/trial（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/merchant/ideas/"+probe+"/launch", owner, `{"dish_id":"`+probe+`","consent_record":"TEST_同意记录"}`, nil)
	expectHandlerReached(t, w, "AC-15 商户上架并关联菜品 POST /v1/merchant/ideas/:id/launch（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)
	w = f.do("POST", "/v1/merchant/ideas/"+probe+"/reject", owner, `{"note":"TEST_拒绝"}`, nil)
	expectHandlerReached(t, w, "AC-15 商户拒绝提议 POST /v1/merchant/ideas/:id/reject（不存在提议）", http.StatusOK, http.StatusNotFound, http.StatusBadRequest)

	// ---- 3. 领域表与业务断言（T11 未交付 → GAP/BLOCKED） ----
	for _, tbl := range []string{"co_creation_idea", "idea_vote", "dish"} {
		if !acTableExists(t, gdb, tbl) {
			t.Logf("GAP AC-15: 领域表 %s 尚未创建（T11 未交付）", tbl)
		}
	}
	t.Logf("BLOCKED AC-15: 提议 submitted→reply→accepted→trial→launched 全流程（launched_dish_id 非空、consent_record_json 记录同意）、无同意禁止昵称命名 422、idea_vote 唯一约束（重复投票 409/幂等）、伪造 merchant_id 服务端校验、跨商户越权 404/403、全流程审计留痕 —— 依赖 T11（internal/social 当前为骨架 501）")
}
