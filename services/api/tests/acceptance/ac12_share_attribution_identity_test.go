package acceptance

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestAC12_ShareAttributionAndIdentity 对应 AC-12：分享归因与数据最小化、跨平台身份不自动合并。
//
// 可执行部分：
//   - 静态（契约/文档）：
//     ShareEventRequest 含 channel（wechat/moments/miniapp/poster/other）、event_type（view/click/booking/share）、
//     visitor_id（匿名访客标识）、occurred_at、metadata；且不含 openid/phone/provider_uid/user_ref 等身份原值字段；
//     POST /v1/share-events 为公开操作（security: []）；
//     BindIdentityRequest 含 provider（wechat_miniapp/wechat_oa/phone）、confirm_merge，且 provider 必填；
//     /v1/auth/bind、/v1/auth/identities、/v1/auth/identities/{id} 路径存在。
//   - 运行时（T04 已交付的跨平台身份显式绑定，真实 MySQL 测试库）：
//     未登录绑定 401 UNAUTHENTICATED；
//     未传 confirm_merge=true → 400 VALIDATION_FAILED details.fields 含 confirm_merge；
//     phone 为空 → 400 details.fields 含 phone；
//     不支持的 provider → 400 details.fields 含 provider；
//     微信类 provider 需 T06 授权码换取 → 501 NOT_IMPLEMENTED（BLOCKED）；
//     显式确认绑定 phone 成功：200，返回 user_id=当前用户、provider=phone、provider_uid=手机号、无 app_id；
//     审计 auth.identity.bind 记录 actor/scope/target=user_identity 及 after 快照；
//     不新建 user 行（跨平台身份合并到同一 user，不自动创建新用户）；
//     同一手机号再次绑定到同一用户 → 409 CONFLICT（已绑定到当前账号）；
//     同一手机号绑定到另一用户 → 409 CONFLICT（不会自动合并），且用户数不变；
//     解绑他人身份 → 404 NOT_FOUND；
//     解绑本人身份 → 204 且审计 auth.identity.unbind 记录 before 快照；
//     仅剩一种登录方式时解绑 → 409 CONFLICT（至少保留一种）。
//
// 阻塞部分（T06/T11 未交付）：
//
//	share_event 落库与去重/归因（booking/click/view 事件、share_card_token 归因、匿名 visitor_id 不落明文身份）、
//	真实分享链路（分享卡 resolve → 生成 token → 事件上报）、
//	两个 provider（不同 external_subject）相同昵称/头像登录产生两个独立 user（不自动合并）的端到端验证、
//	微信授权码换取 external_subject（T06）。
func TestAC12_ShareAttributionAndIdentity(t *testing.T) {
	spec := mustReadRepoFile(t, "services", "api", "openapi", "openapi.yaml")

	// ---- 1. 静态：分享事件契约与数据最小化 ----
	shareBlock := ac12SchemaBlock(t, spec, "    ShareEventRequest:")
	for _, want := range []string{"share_card_token", "channel", "event_type", "merchant_id", "session_id", "visitor_id", "occurred_at", "metadata", "- wechat", "- moments", "- miniapp", "- poster", "- other", "- view", "- click", "- booking", "- share", "匿名访客标识"} {
		if !strings.Contains(shareBlock, want) {
			t.Errorf("AC-12 ShareEventRequest 契约缺少 %q", want)
		}
	}
	// 数据最小化：分享事件契约不得含原始身份字段（openid / phone / unionid / provider_uid 等）。
	for _, forbidden := range []string{"openid", "unionid", "phone", "provider_uid", "user_ref", "wechat_user_id"} {
		if strings.Contains(strings.ToLower(shareBlock), forbidden) {
			t.Errorf("AC-12 ShareEventRequest 契约不应含身份原值字段 %q", forbidden)
		}
	}
	if !strings.Contains(shareBlock, "additionalProperties: true") {
		t.Errorf("AC-12 ShareEventRequest.metadata 应允许附加元数据（additionalProperties: true）")
	}
	// 分享事件为公开操作（匿名访客可上报，不要求登录）。
	if !ac12PathHasPublicPost(t, spec, "/v1/share-events") {
		t.Errorf("AC-12 POST /v1/share-events 应为公开操作（security: []）")
	}
	// AC-12 细化的 user_ref（64 位哈希匿名引用）在当前契约中缺失 → 记录契约差距。
	if !strings.Contains(spec, "user_ref") {
		t.Logf("GAP AC-12: OpenAPI 契约缺少 user_ref 字段（仅 visitor_id 匿名访客标识），分享事件的 64 位哈希匿名引用契约待补齐")
	}
	for _, p := range []string{"/v1/share-events:", "/v1/share-cards/{token}/resolve:", "/v1/auth/bind:", "/v1/auth/identities:", "/v1/auth/identities/{id}:"} {
		if !strings.Contains(spec, "  "+p) {
			t.Errorf("AC-12 OpenAPI 缺少路径 %s", strings.TrimSuffix(p, ":"))
		}
	}

	// ---- 2. 静态：跨平台身份绑定契约 ----
	bindBlock := ac12SchemaBlock(t, spec, "    BindIdentityRequest:")
	for _, want := range []string{"provider", "wechat_miniapp", "wechat_oa", "phone", "confirm_merge", "code", "app_id"} {
		if !strings.Contains(bindBlock, want) {
			t.Errorf("AC-12 BindIdentityRequest 契约缺少 %q", want)
		}
	}
	if !ac12BlockHasRequired(bindBlock, "provider") {
		t.Errorf("AC-12 BindIdentityRequest 应将 provider 声明为 required")
	}

	// ---- 3. 运行时：分享事件与分享卡解析（骨架 501 → BLOCKED） ----
	gdb := acSetup(t)
	f := acSeed(t, gdb)
	cust := f.tokens["customer"]
	cust2 := f.tokens["cust2"]
	usersBefore := acCountRows(t, gdb, "user", "")

	w := f.do("POST", "/v1/share-events", "", `{"channel":"wechat","event_type":"view","visitor_id":"TEST_visitor_001"}`, nil)
	expectBlockedOr(t, w, http.StatusAccepted, "AC-12 公开上报分享事件 POST /v1/share-events（T11 未交付）")
	w = f.do("POST", "/v1/share-cards/TEST_TOKEN_001/resolve", "", `{}`, nil)
	expectBlockedOr(t, w, http.StatusOK, "AC-12 解析分享卡 POST /v1/share-cards/{token}/resolve（T11 未交付）")
	t.Logf("BLOCKED AC-12: 分享事件落库/渠道归因/匿名 visitor_id 不落明文身份/share_card_token 解析 —— 依赖 T11（internal/social 当前为骨架 501）")

	// ---- 4. 运行时：显式绑定与不自动合并（T04 已交付） ----
	// 4.1 未登录 → 401
	w = f.do("POST", "/v1/auth/bind", "", `{"provider":"phone","phone":"TEST_13800000001","confirm_merge":true}`, nil)
	requireErrCode(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "AC-12 未登录绑定身份应 401")

	// 4.2 未显式确认 → 400 details.fields 含 confirm_merge
	w = f.do("POST", "/v1/auth/bind", cust2, `{"provider":"phone","phone":"TEST_13800000001"}`, nil)
	b := requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-12 未传 confirm_merge 应 400")
	ac12AssertField(t, b, "confirm_merge", "AC-12 未传 confirm_merge")

	// 4.3 phone 为空 → 400 details.fields 含 phone
	w = f.do("POST", "/v1/auth/bind", cust2, `{"provider":"phone","phone":"  ","confirm_merge":true}`, nil)
	b = requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-12 空手机号应 400")
	ac12AssertField(t, b, "phone", "AC-12 空手机号")

	// 4.4 不支持的 provider → 400 details.fields 含 provider
	w = f.do("POST", "/v1/auth/bind", cust2, `{"provider":"github","confirm_merge":true}`, nil)
	b = requireErrCode(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "AC-12 不支持的 provider 应 400")
	ac12AssertField(t, b, "provider", "AC-12 不支持的 provider")

	// 4.5 微信类 provider 需 T06 授权码换取 → 501（BLOCKED）
	for _, p := range []string{"wechat_miniapp", "wechat_oa"} {
		w = f.do("POST", "/v1/auth/bind", cust2, fmt.Sprintf(`{"provider":%q,"code":"TEST_CODE","app_id":"TEST_APPID","confirm_merge":true}`, p), nil)
		if w.Code == http.StatusNotImplemented {
			acBlockedCount++
			t.Logf("BLOCKED AC-12 微信类身份绑定 %s（T06 未交付）: body=%s", p, w.Body.String())
		} else if w.Code == http.StatusServiceUnavailable {
			if code, _ := acDecodeErr(t, w); code != "CHANNEL_UNAUTHORIZED" {
				t.Errorf("AC-12 微信类身份绑定 %s 503 code=%q，期望 CHANNEL_UNAUTHORIZED", p, code)
			}
		} else if w.Code != http.StatusBadRequest && w.Code != http.StatusUnauthorized {
			t.Errorf("AC-12 微信类身份绑定 %s 意外状态=%d body=%s", p, w.Code, w.Body.String())
		}
	}

	// 4.6 显式确认绑定 phone 成功（绑到 cust2，模拟“第二个登录方式”）
	const phone = "TEST_13800000001"
	w = f.do("POST", "/v1/auth/bind", cust2, fmt.Sprintf(`{"provider":"phone","phone":"%s","confirm_merge":true}`, phone), nil)
	requireStatus(t, w, http.StatusOK, "AC-12 显式确认绑定 phone 应 200")
	ident := acParseJSON(t, w)
	identID, _ := ident["id"].(string)
	if identID == "" {
		t.Fatalf("AC-12 绑定响应缺少 id: %s", w.Body.String())
	}
	if got, _ := ident["user_id"].(string); got != f.cust2ID {
		t.Errorf("AC-12 绑定响应 user_id=%q, want %q（绑定到当前用户，不自动合并到他人）", got, f.cust2ID)
	}
	if got, _ := ident["provider"].(string); got != "phone" {
		t.Errorf("AC-12 绑定响应 provider=%q, want phone", got)
	}
	if got, _ := ident["provider_uid"].(string); got != phone {
		t.Errorf("AC-12 绑定响应 provider_uid=%q, want %q", got, phone)
	}
	if appID, ok := ident["app_id"]; ok && appID != nil && appID != "" {
		t.Errorf("AC-12 phone 身份不应带 app_id，实际=%v", appID)
	}
	if boundAt, _ := ident["bound_at"].(string); boundAt == "" {
		t.Errorf("AC-12 绑定响应缺少 bound_at: %s", w.Body.String())
	}

	// 审计留痕：auth.identity.bind，actor=当前用户，scope=user，target=user_identity。
	audit := f.findAudit("action = ? AND target_id = ?", "auth.identity.bind", identID)
	if acStr(audit.ActorID) != f.cust2ID {
		t.Errorf("AC-12 绑定审计 actor_id=%q, want %q", acStr(audit.ActorID), f.cust2ID)
	}
	if audit.ActorType != "user" {
		t.Errorf("AC-12 绑定审计 actor_type=%q, want user", audit.ActorType)
	}
	if acStr(audit.ScopeType) != "user" || acStr(audit.ScopeID) != f.cust2ID {
		t.Errorf("AC-12 绑定审计 scope=%q/%q, want user/%q", acStr(audit.ScopeType), acStr(audit.ScopeID), f.cust2ID)
	}
	if acStr(audit.TargetType) != "user_identity" {
		t.Errorf("AC-12 绑定审计 target_type=%q, want user_identity", acStr(audit.TargetType))
	}
	after := acDecodeAuditAfter(t, audit)
	if got, _ := after["provider"].(string); got != "phone" {
		t.Errorf("AC-12 绑定审计 after.provider=%v, want phone", after["provider"])
	}

	// 跨平台身份合并到同一 user：user 行数不变（不新建用户）。
	if n := acCountRows(t, gdb, "user", ""); n != usersBefore {
		t.Errorf("AC-12 绑定后 user 行数=%d, want %d（不得因绑定新建用户）", n, usersBefore)
	}

	// 4.7 同一手机号再次绑定到同一用户 → 409 CONFLICT（已绑定到当前账号）
	w = f.do("POST", "/v1/auth/bind", cust2, fmt.Sprintf(`{"provider":"phone","phone":"%s","confirm_merge":true}`, phone), nil)
	b = requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-12 重复绑定同一手机号到当前用户应 409")
	if !strings.Contains(b.Error.Message, "已绑定到当前账号") {
		t.Errorf("AC-12 重复绑定 message=%q 应提示已绑定到当前账号", b.Error.Message)
	}

	// 4.8 同一手机号绑定到另一用户 → 409 CONFLICT（不自动合并），且用户数不变、cust 未获得该身份
	w = f.do("POST", "/v1/auth/bind", cust, fmt.Sprintf(`{"provider":"phone","phone":"%s","confirm_merge":true}`, phone), nil)
	b = requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-12 已绑定他人的身份再次绑定应 409")
	if !strings.Contains(b.Error.Message, "不会自动合并") {
		t.Errorf("AC-12 跨用户绑定 message=%q 应明确不自动合并", b.Error.Message)
	}
	custIdentities := acDecodeList(t, f.do("GET", "/v1/auth/identities", cust, "", nil))
	if acIDSet(custIdentities)[identID] {
		t.Errorf("AC-12 冲突绑定不得把身份合并到另一用户，cust 身份列表=%v", custIdentities)
	}
	if n := acCountRows(t, gdb, "user", ""); n != usersBefore {
		t.Errorf("AC-12 冲突绑定后 user 行数=%d, want %d", n, usersBefore)
	}

	// 4.9 身份列表：仅本人可见且包含刚绑定的身份
	w = f.do("GET", "/v1/auth/identities", cust2, "", nil)
	requireStatus(t, w, http.StatusOK, "AC-12 本人身份列表应 200")
	list := acDecodeList(t, w)
	if !acIDSet(list)[identID] {
		t.Errorf("AC-12 本人身份列表应包含 %s，实际=%v", identID, list)
	}
	requireErrCode(t, f.do("GET", "/v1/auth/identities", "", "", nil), http.StatusUnauthorized, "UNAUTHENTICATED", "AC-12 未登录身份列表应 401")

	// 4.10 解绑他人身份 → 404 NOT_FOUND（不泄露存在性）
	w = f.do("DELETE", "/v1/auth/identities/"+identID, cust, "", nil)
	requireErrCode(t, w, http.StatusNotFound, "NOT_FOUND", "AC-12 解绑他人身份应 404")

	// 4.11 为 cust2 追加第二个登录方式（phone TEST_13800000002），使“至少保留一种登录方式”约束可验证
	const phone2 = "TEST_13800000002"
	w = f.do("POST", "/v1/auth/bind", cust2, fmt.Sprintf(`{"provider":"phone","phone":"%s","confirm_merge":true}`, phone2), nil)
	requireStatus(t, w, http.StatusOK, "AC-12 绑定第二个 phone 身份应 200")
	ident2ID, _ := acParseJSON(t, w)["id"].(string)
	if ident2ID == "" || ident2ID == identID {
		t.Fatalf("AC-12 第二个身份 id 异常: %q (第一个 %q)", ident2ID, identID)
	}

	// 4.12 解绑本人身份 → 204，且审计 auth.identity.unbind 记录 before 快照
	w = f.do("DELETE", "/v1/auth/identities/"+identID, cust2, "", nil)
	requireStatus(t, w, http.StatusNoContent, "AC-12 解绑本人身份应 204")
	unbindAudit := f.findAudit("action = ? AND target_id = ?", "auth.identity.unbind", identID)
	if acStr(unbindAudit.ActorID) != f.cust2ID {
		t.Errorf("AC-12 解绑审计 actor_id=%q, want %q", acStr(unbindAudit.ActorID), f.cust2ID)
	}
	if acStr(unbindAudit.TargetType) != "user_identity" {
		t.Errorf("AC-12 解绑审计 target_type=%q, want user_identity", acStr(unbindAudit.TargetType))
	}
	if len(unbindAudit.BeforeJSON) == 0 {
		t.Errorf("AC-12 解绑审计 before_json 应为删除前快照")
	}
	requireErrCode(t, f.do("DELETE", "/v1/auth/identities/"+identID, cust2, "", nil), http.StatusNotFound, "NOT_FOUND", "AC-12 重复解绑应 404")

	// 4.13 仅剩一种登录方式时解绑 → 409 CONFLICT（至少保留一种登录方式）
	w = f.do("DELETE", "/v1/auth/identities/"+ident2ID, cust2, "", nil)
	b = requireErrCode(t, w, http.StatusConflict, "CONFLICT", "AC-12 仅剩一种登录方式时解绑应 409")
	if !strings.Contains(b.Error.Message, "至少需要保留一种登录方式") {
		t.Errorf("AC-12 最后一种登录方式解绑 message=%q 应提示至少保留一种登录方式", b.Error.Message)
	}
	remain := acDecodeList(t, f.do("GET", "/v1/auth/identities", cust2, "", nil))
	if !acIDSet(remain)[ident2ID] {
		t.Errorf("AC-12 409 后剩余身份应保留 %s，实际=%v", ident2ID, remain)
	}

	t.Logf("BLOCKED AC-12: 两个不同 provider 相同昵称/头像登录产生两个独立 user（不自动合并）与显式合并端到端链路、微信授权码换取 external_subject —— 依赖 T06 登录能力")
}

// ac12SchemaBlock 从 OpenAPI 文本中截取某个 schema 块（缩进 4 空格的键起始，到下一个同级键之前）。
func ac12SchemaBlock(t *testing.T, spec, header string) string {
	t.Helper()
	idx := strings.Index(spec, header)
	if idx < 0 {
		t.Fatalf("AC-12 OpenAPI 缺少 schema 块 %q", strings.TrimSpace(header))
	}
	rest := spec[idx+len(header):]
	lines := strings.Split(rest, "\n")
	var b strings.Builder
	b.WriteString(header + "\n")
	for _, ln := range lines {
		// 同级 schema 键：恰好 4 空格缩进且不以空格结尾，或组件段结束。
		if strings.HasPrefix(ln, "    ") && !strings.HasPrefix(ln, "     ") && strings.HasSuffix(strings.TrimSpace(ln), ":") {
			break
		}
		if strings.HasPrefix(ln, "  ") && !strings.HasPrefix(ln, "    ") {
			break
		}
		b.WriteString(ln + "\n")
	}
	return b.String()
}

// ac12BlockHasRequired 判断 schema 块 required 列表是否含指定字段（简单行匹配，到下一个属性为止）。
func ac12BlockHasRequired(block, field string) bool {
	idx := strings.Index(block, "required:")
	if idx < 0 {
		return false
	}
	rest := block[idx:]
	for _, ln := range strings.Split(rest, "\n")[1:] {
		if !strings.HasPrefix(ln, "        - ") {
			break
		}
		if strings.TrimSpace(strings.TrimPrefix(ln, "        - ")) == field {
			return true
		}
	}
	return false
}

// ac12PathHasPublicPost 检查 OpenAPI 某路径的 post 操作是否声明 security: []。
func ac12PathHasPublicPost(t *testing.T, spec, path string) bool {
	t.Helper()
	idx := strings.Index(spec, "\n  "+path+":\n")
	if idx < 0 {
		t.Fatalf("AC-12 OpenAPI 缺少路径 %s", path)
	}
	rest := spec[idx:]
	end := strings.Index(rest, "\n  /v1/")
	if end > 0 {
		rest = rest[:end]
	}
	postIdx := strings.Index(rest, "\n    post:")
	if postIdx < 0 {
		t.Fatalf("AC-12 OpenAPI 路径 %s 缺少 post 操作", path)
	}
	post := rest[postIdx:]
	g := strings.Index(post, "\n    get:")
	if g >= 0 {
		post = post[:g]
	}
	if d := strings.Index(post, "\n    delete:"); d >= 0 && (g < 0 || d < g) {
		post = post[:d]
	}
	return strings.Contains(post, "security: []")
}

// ac12AssertField 断言 VALIDATION_FAILED 的 details.fields 包含指定字段。
func ac12AssertField(t *testing.T, b acErrBody, field, label string) {
	t.Helper()
	fields, _ := b.Error.Details["fields"].([]any)
	for _, fv := range fields {
		m, _ := fv.(map[string]any)
		if m != nil && m["field"] == field {
			return
		}
	}
	t.Errorf("%s: details.fields 应包含字段 %q，实际=%v", label, field, b.Error.Details)
}
