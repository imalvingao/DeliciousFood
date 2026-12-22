package user

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

func uAssertAppErr(t *testing.T, err error, code string, status int, msgContains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("期望错误 %s，但得到 nil", code)
	}
	var e *apperr.E
	if !errors.As(err, &e) {
		t.Fatalf("期望 *apperr.E，得到 %T: %v", err, err)
	}
	if e.Code != code || e.HTTPStatus != status {
		t.Fatalf("期望 %s(%d)，得到 %s(%d): %s", code, status, e.Code, e.HTTPStatus, e.Message)
	}
	if msgContains != "" && !strings.Contains(e.Message, msgContains) {
		t.Fatalf("错误消息期望包含 %q，得到 %q", msgContains, e.Message)
	}
}

func uFieldMessages(t *testing.T, e *apperr.E) map[string]string {
	t.Helper()
	out := map[string]string{}
	if e == nil || e.Details == nil {
		return out
	}
	fields, ok := e.Details["fields"].([]map[string]string)
	if !ok {
		t.Fatalf("details.fields 类型不符: %#v", e.Details["fields"])
	}
	for _, f := range fields {
		out[f["field"]] = f["message"]
	}
	return out
}

func TestPhoneMasked(t *testing.T) {
	if phoneMasked(nil) != nil {
		t.Fatal("nil 应返回 nil")
	}
	empty := "   "
	if phoneMasked(&empty) != nil {
		t.Fatal("空白应返回 nil")
	}
	cases := []struct {
		in   string
		want string
	}{
		{"13812345678", "138****678"},
		{"1234567", "123****567"},
		{"123456", "1****6"},
		{"123", "1****3"},
		{"12", "****"},
		{" 13812345678 ", "138****678"},
	}
	for _, tc := range cases {
		got := phoneMasked(&tc.in)
		if got == nil || *got != tc.want {
			t.Fatalf("phoneMasked(%q) 期望 %q，得到 %v", tc.in, tc.want, got)
		}
	}
}

func TestDisplayNickname(t *testing.T) {
	if displayNickname(User{}) != nil {
		t.Fatal("空用户应返回 nil")
	}
	dn := "展示名"
	nk := ""
	if got := displayNickname(User{DisplayName: &dn, Nickname: &nk}); got == nil || *got != dn {
		t.Fatalf("空 nickname 应回退 display_name: %v", got)
	}
	nk = "昵称"
	if got := displayNickname(User{DisplayName: &dn, Nickname: &nk}); got == nil || *got != "昵称" {
		t.Fatalf("应优先 nickname: %v", got)
	}
}

func TestUserSummaryDTO(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	phone := "13812345678"
	dn := "张三"
	u := User{ID: "01U", Status: StatusActive, DisplayName: &dn, Phone: &phone, CreatedAt: ts, UpdatedAt: ts}
	dto := UserSummaryDTO(u)
	if dto.Id != "01U" || string(dto.Status) != StatusActive || dto.Nickname == nil || *dto.Nickname != "张三" {
		t.Fatalf("UserSummaryDTO 不符: %+v", dto)
	}
	if dto.PhoneMasked == nil || *dto.PhoneMasked != "138****678" {
		t.Fatalf("手机号应脱敏: %v", dto.PhoneMasked)
	}
	if dto.CreatedAt == nil || !dto.CreatedAt.Equal(ts) {
		t.Fatalf("CreatedAt 不符: %v", dto.CreatedAt)
	}
	noPhone := UserSummaryDTO(User{ID: "01U2", Status: StatusFrozen})
	if noPhone.PhoneMasked != nil || noPhone.Nickname != nil {
		t.Fatalf("无手机号/昵称时应为 nil: %+v", noPhone)
	}
	if rows := UserSummaryListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("UserSummaryListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestUserIdentityDTO(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	row := UserIdentityDTO(UserIdentity{
		ID:              "01I",
		UserID:          "01U",
		Provider:        IdentityProviderPassword,
		AppID:           "app1",
		ExternalSubject: "platform_admin",
		CreatedAt:       ts,
		UpdatedAt:       ts,
	})
	if row.Id != "01I" || row.UserId != "01U" || string(row.Provider) != "password" || row.ProviderUid != "platform_admin" || row.AppId == nil || *row.AppId != "app1" || row.BoundAt == nil || !row.BoundAt.Equal(ts) {
		t.Fatalf("UserIdentityDTO 不符: %+v", row)
	}
	if rows := UserIdentityListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("UserIdentityListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestRoleGrantDTO(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	reason := "初始化"
	platform := RoleGrantDTO(RoleGrant{ID: "01G", UserID: "01U", Role: RolePlatformAdmin, ScopeType: ScopePlatform, ScopeID: "", Status: StatusActive, Reason: &reason, CreatedAt: ts, UpdatedAt: ts})
	if platform.Id != "01G" || platform.ScopeId != nil || platform.Reason == nil || *platform.Reason != "初始化" || string(platform.Role) != RolePlatformAdmin {
		t.Fatalf("platform 范围 RoleGrantDTO 不符: %+v", platform)
	}
	revokedAt := ts.Add(time.Hour)
	revokedBy := "01ADMIN"
	scoped := RoleGrantDTO(RoleGrant{ID: "01G2", UserID: "01U", Role: RoleMerchantOwner, ScopeType: ScopeMerchant, ScopeID: "01M", Status: StatusRevoked, RevokedAt: &revokedAt, RevokedBy: &revokedBy, CreatedAt: ts, UpdatedAt: ts})
	if scoped.ScopeId == nil || *scoped.ScopeId != "01M" || scoped.RevokedAt == nil || !scoped.RevokedAt.Equal(revokedAt) || scoped.RevokedBy == nil || *scoped.RevokedBy != "01ADMIN" {
		t.Fatalf("merchant 范围 RoleGrantDTO 不符: %+v", scoped)
	}
	if rows := RoleGrantListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("RoleGrantListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestMerchantDTOFromRef(t *testing.T) {
	ts := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	owner := "01U"
	cat := "夜宵"
	ref := MerchantRef{ID: "01M", CityID: "01C", Name: "示例商户", Category: &cat, OwnerUserID: &owner, Status: StatusActive, CreatedAt: ts, UpdatedAt: ts}
	full := MerchantDTOFromRef(ref)
	if full.Id != "01M" || full.CityId != "01C" || full.Name != "示例商户" || string(full.Status) != StatusActive || full.CreatedAt == nil || !full.CreatedAt.Equal(ts) {
		t.Fatalf("MerchantDTOFromRef 不符: %+v", full)
	}
	sum := MerchantSummaryDTOFromRef(ref)
	if sum.Id != "01M" || sum.CityId == nil || *sum.CityId != "01C" || sum.Category == nil || *sum.Category != "夜宵" {
		t.Fatalf("MerchantSummaryDTOFromRef 不符: %+v", sum)
	}
	if rows := MerchantSummaryListDTO(nil); rows == nil || len(rows) != 0 {
		t.Fatal("MerchantSummaryListDTO(nil) 应返回非 nil 空切片")
	}
}

func TestAuthMeResponseDTO(t *testing.T) {
	dn := "老板"
	me := AuthMe{
		User:        User{ID: "01U", Status: StatusActive, DisplayName: &dn},
		Roles:       []string{RoleCustomer, RoleMerchantOwner},
		Permissions: []string{PermSessionEdit, PermTradeRedeem},
		MerchantContext: &MerchantContext{
			MerchantID:   "01M",
			MerchantName: "示例商户",
			Role:         RoleMerchantOwner,
			Permissions:  []string{PermSessionEdit, PermTradeRedeem, PermContentPublish},
		},
	}
	resp := AuthMeResponseDTO(me)
	if resp.User.Id != "01U" || len(resp.Roles) != 2 || resp.Permissions == nil || len(*resp.Permissions) != 2 {
		t.Fatalf("AuthMeResponseDTO 基础字段不符: %+v", resp)
	}
	if !resp.MerchantContext.IsSpecified() || resp.MerchantContext.IsNull() {
		t.Fatalf("应输出 merchant_context: %+v", resp.MerchantContext)
	}
	mc := resp.MerchantContext.MustGet()
	if mc.MerchantId != "01M" || mc.MerchantName == nil || *mc.MerchantName != "示例商户" || string(mc.Role) != RoleMerchantOwner || mc.Permissions == nil || len(*mc.Permissions) != 3 {
		t.Fatalf("MerchantContext 不符: %+v", mc)
	}

	noCtx := AuthMeResponseDTO(AuthMe{User: User{ID: "01U", Status: StatusActive}, Roles: []string{RoleCustomer}})
	if !noCtx.MerchantContext.IsSpecified() || !noCtx.MerchantContext.IsNull() {
		t.Fatalf("无商户上下文应显式输出 null: %+v", noCtx.MerchantContext)
	}
	if noCtx.Permissions != nil {
		t.Fatalf("无权限点时 permissions 应省略: %+v", noCtx.Permissions)
	}
}

func TestPermissionsHelpers(t *testing.T) {
	if permissionsJSON(nil) != nil {
		t.Fatal("空权限应返回 nil")
	}
	raw := permissionsJSON([]string{PermTradeRedeem, PermSessionEdit})
	got := parsePermissions(raw)
	if len(got) != 2 || got[0] != PermTradeRedeem || got[1] != PermSessionEdit {
		t.Fatalf("权限往返不符: %v", got)
	}
	if parsePermissions(nil) != nil || parsePermissions([]byte("")) != nil || parsePermissions([]byte("not json")) != nil || parsePermissions([]byte(`{"a":1}`)) != nil {
		t.Fatal("非法/空 JSON 应返回 nil")
	}
	if parsePermissions([]byte("null")) != nil {
		t.Fatal("JSON null 应返回 nil")
	}

	if got := effectivePermissions(RoleMerchantStaff, nil); len(got) != 1 || got[0] != PermTradeRedeem {
		t.Fatalf("员工默认权限不符: %v", got)
	}
	owner := effectivePermissions(RoleMerchantOwner, nil)
	if len(owner) != 3 || owner[0] != PermSessionEdit || owner[1] != PermTradeRedeem || owner[2] != PermContentPublish {
		t.Fatalf("老板默认权限不符: %v", owner)
	}
	owner[0] = "mutated"
	if defaultOwnerPermissions[0] != PermSessionEdit {
		t.Fatal("默认权限不应被调用方修改污染")
	}
	custom := effectivePermissions(RoleMerchantStaff, permissionsJSON([]string{PermContentPublish}))
	if len(custom) != 1 || custom[0] != PermContentPublish {
		t.Fatalf("显式权限应优先: %v", custom)
	}
}

func TestNormalizeStaffPermissions(t *testing.T) {
	got, e := normalizeStaffPermissions([]string{" trade.redeem ", PermContentPublish, PermTradeRedeem})
	if e != nil {
		t.Fatalf("合法权限应通过: %v", e)
	}
	if len(got) != 2 || got[0] != PermTradeRedeem || got[1] != PermContentPublish {
		t.Fatalf("应去空白并去重: %v", got)
	}
	if _, e := normalizeStaffPermissions(nil); e == nil || uFieldMessages(t, e)["permissions"] != "不能为空" {
		t.Fatalf("空权限应失败: %v", e)
	}
	if _, e := normalizeStaffPermissions([]string{"role.grant"}); e == nil || uFieldMessages(t, e)["permissions"] == "" {
		t.Fatalf("未知权限应失败: %v", e)
	}
}

func TestMerchantAccessIsOwner(t *testing.T) {
	if !(MerchantAccess{Role: RoleMerchantOwner}).IsOwner() {
		t.Fatal("merchant_owner 应为 owner")
	}
	if (MerchantAccess{Role: RoleMerchantStaff}).IsOwner() {
		t.Fatal("merchant_staff 不应为 owner")
	}
	if (MerchantAccess{}).IsOwner() {
		t.Fatal("空角色不应为 owner")
	}
}

func TestTextHelpers(t *testing.T) {
	if trimSpace("  a ") != "a" {
		t.Fatal("trimSpace 不符")
	}
	if runeLen("中文ab") != 4 {
		t.Fatalf("runeLen 应按字符计数，得到 %d", runeLen("中文ab"))
	}
	if normalizeText(nil) != nil {
		t.Fatal("nil 应返回 nil")
	}
	blank := "   "
	if normalizeText(&blank) != nil {
		t.Fatal("空白应归一为 nil")
	}
	v := "  文字  "
	got := normalizeText(&v)
	if got == nil || *got != "文字" {
		t.Fatalf("normalizeText 应去空白: %v", got)
	}
}

func TestPageOffsetLimit(t *testing.T) {
	p := Page{Page: 2, PageSize: 20}
	if p.Offset() != 20 || p.Limit() != 20 {
		t.Fatalf("分页计算错误: %d %d", p.Offset(), p.Limit())
	}
}

func TestActorEvent(t *testing.T) {
	a := Actor{ID: "01ADMIN", Role: RolePlatformAdmin, RequestID: "req-9", IP: "127.0.0.1"}
	ev := a.event(ScopePlatform, "", "user.freeze", "user", "01U", map[string]any{"status": "active"}, map[string]any{"status": "frozen"})
	if ev.ActorID != "01ADMIN" || ev.ActorRole != RolePlatformAdmin || ev.RequestID != "req-9" || ev.IP != "127.0.0.1" {
		t.Fatalf("事件字段不符: %+v", ev)
	}
	if ev.ScopeType != ScopePlatform || ev.Action != "user.freeze" || ev.TargetType != "user" || ev.TargetID != "01U" {
		t.Fatalf("事件范围/目标不符: %+v", ev)
	}
}

func TestMaskIdentitySubjectAndSnapshot(t *testing.T) {
	if got := maskIdentitySubject("phone", ""); got != "" {
		t.Fatalf("空手机号脱敏 = %q, want 空串", got)
	}
	if got := maskIdentitySubject("phone", "  "); got != "" {
		t.Fatalf("空白手机号脱敏 = %q, want 空串", got)
	}
	// 手机号保留掩码形式（13800138000 → 138****000）。
	if got := maskIdentitySubject("phone", "13800138000"); got != "138****000" {
		t.Fatalf("手机号脱敏 = %q, want 138****000", got)
	}
	// 极短非空手机号不应泄露原文。
	if got := maskIdentitySubject("phone", "1"); got != "****" {
		t.Fatalf("极短手机号脱敏 = %q, want ****", got)
	}
	// 渠道主体（openid/mock subject）仅保留稳定 sha256 前缀，不出现明文。
	subj := "openid-secret-123"
	got := maskIdentitySubject("wechat_miniapp", subj)
	if !strings.HasPrefix(got, "sha256:") || len(got) != len("sha256:")+12 || strings.Contains(got, subj) {
		t.Fatalf("openid 脱敏 = %q", got)
	}
	if again := maskIdentitySubject("wechat_miniapp", subj); again != got {
		t.Fatalf("同一主体两次脱敏不一致: %q vs %q", got, again)
	}
	if diff := maskIdentitySubject("wechat_miniapp", "openid-other"); diff == got {
		t.Fatalf("不同主体不应得到相同摘要: %q", diff)
	}

	snap := identitySnapshot(UserIdentity{
		ID: "01ID", UserID: "01U", Provider: "wechat_miniapp", AppID: "wx-app", ExternalSubject: subj,
	})
	if snap["external_subject"] != got || snap["external_subject_redacted"] != true {
		t.Fatalf("快照脱敏字段异常: %v", snap)
	}
	if snap["provider"] != "wechat_miniapp" || snap["app_id"] != "wx-app" || snap["user_id"] != "01U" {
		t.Fatalf("快照字段异常: %v", snap)
	}
	phoneSnap := identitySnapshot(UserIdentity{ID: "01ID2", UserID: "01U", Provider: "phone", ExternalSubject: "13800138000"})
	if phoneSnap["external_subject"] != "138****000" || phoneSnap["app_id"] != "" {
		t.Fatalf("手机号快照异常: %v", phoneSnap)
	}
}
