package user

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/builtin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
)

func TestVerifyPasswordCredential(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-horse"), bcryptCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	if cost, err := bcrypt.Cost(hash); err != nil || cost != 12 {
		t.Fatalf("bcrypt cost = %d err=%v, want 12", cost, err)
	}
	credJSON, _ := json.Marshal(passwordCredential{Algo: "bcrypt", Cost: 12, PasswordHash: string(hash)})

	if !verifyPasswordCredential(credJSON, "correct-horse") {
		t.Fatal("正确密码应校验通过")
	}
	if verifyPasswordCredential(credJSON, "wrong") {
		t.Fatal("错误密码不应校验通过")
	}
	if verifyPasswordCredential(credJSON, "") {
		t.Fatal("空密码不应校验通过")
	}
	if verifyPasswordCredential(credJSON, strings.Repeat("x", 73)) {
		t.Fatal("超过 72 字节的密码不应校验通过")
	}
	if verifyPasswordCredential(nil, "correct-horse") {
		t.Fatal("空凭据不应校验通过")
	}
	if verifyPasswordCredential([]byte("not-json"), "correct-horse") {
		t.Fatal("非法 JSON 不应校验通过")
	}
	for _, tc := range []struct {
		name string
		cred passwordCredential
	}{
		{"非 bcrypt 算法", passwordCredential{Algo: "sha256", Cost: 12, PasswordHash: string(hash)}},
		{"空哈希", passwordCredential{Algo: "bcrypt", Cost: 12, PasswordHash: ""}},
		{"非法哈希", passwordCredential{Algo: "bcrypt", Cost: 12, PasswordHash: "plain:correct-horse"}},
		{"明文密码字段", passwordCredential{Algo: "bcrypt", Cost: 12, PasswordHash: "correct-horse"}},
	} {
		raw, _ := json.Marshal(tc.cred)
		if verifyPasswordCredential(raw, "correct-horse") {
			t.Fatalf("%s: 不应校验通过", tc.name)
		}
	}
	// 算法字段大小写不敏感仍按 bcrypt 处理。
	upper, _ := json.Marshal(passwordCredential{Algo: "BCRYPT", Cost: 12, PasswordHash: string(hash)})
	if !verifyPasswordCredential(upper, "correct-horse") {
		t.Fatal("BCRYPT 别名应校验通过")
	}
}

func TestGenerateSessionTokenAndHash(t *testing.T) {
	tok1, err := generateSessionToken()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	tok2, err := generateSessionToken()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(tok1) != 64 {
		t.Fatalf("token 长度 = %d, want 64", len(tok1))
	}
	if tok1 == tok2 {
		t.Fatal("两次生成的令牌不应相同")
	}
	for _, r := range tok1 {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			t.Fatalf("token 应仅含小写十六进制字符: %q", tok1)
		}
	}
	hash := HashSessionToken(tok1)
	if len(hash) != 64 || hash == tok1 {
		t.Fatalf("hash 非法: %q", hash)
	}
	if hash != HashSessionToken(tok1) {
		t.Fatal("hash 应为确定值")
	}
	// 与 app.HashToken 的同口径：sha256("abc") 的标准值。
	if got := HashSessionToken("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("sha256(abc) = %q", got)
	}
}

func TestClientTypeAndPrimaryRole(t *testing.T) {
	cases := []struct {
		roles []string
		want  string
	}{
		{nil, ClientTypeCustomer},
		{[]string{RoleCustomer}, ClientTypeCustomer},
		{[]string{RoleMerchantOwner, RoleCustomer}, ClientTypeMerchant},
		{[]string{RoleMerchantStaff}, ClientTypeMerchant},
		{[]string{RoleCustomer, RolePlatformAdmin}, ClientTypeAdmin},
		{[]string{RoleMerchantOwner, RolePlatformAdmin}, ClientTypeAdmin},
	}
	for _, tc := range cases {
		if got := clientTypeForRoles(tc.roles); got != tc.want {
			t.Fatalf("clientTypeForRoles(%v) = %q, want %q", tc.roles, got, tc.want)
		}
	}
	if got := primaryRole(nil); got != RoleCustomer {
		t.Fatalf("primaryRole(nil) = %q", got)
	}
	if got := primaryRole([]string{RoleCustomer, RoleMerchantStaff}); got != RoleMerchantStaff {
		t.Fatalf("primaryRole([customer,merchant_staff]) = %q", got)
	}
	if got := primaryRole([]string{RoleCustomer, RolePlatformAdmin}); got != RolePlatformAdmin {
		t.Fatalf("primaryRole([customer,platform_admin]) = %q", got)
	}
}

func TestNormalizeIdentityProviderAndDisplayName(t *testing.T) {
	if got := normalizeIdentityProvider("wechat_mini"); got != IdentityProviderWeChatMini {
		t.Fatalf("wechat_mini → %q", got)
	}
	if got := normalizeIdentityProvider(" wechat_oa "); got != IdentityProviderWeChatOA {
		t.Fatalf("wechat_oa → %q", got)
	}
	if got := normalizeIdentityProvider("mock"); got != IdentityProviderMock {
		t.Fatalf("mock → %q", got)
	}
	if got := providerAuditName("wechat_mini"); got != "wechat_miniapp" {
		t.Fatalf("providerAuditName = %q", got)
	}
	if normalizeDisplayName("   ") != nil {
		t.Fatal("空白展示名应为 nil")
	}
	if got := normalizeDisplayName("  张三  "); got == nil || *got != "张三" {
		t.Fatalf("normalizeDisplayName = %v", got)
	}
	long := strings.Repeat("名", maxNameLen+10)
	if got := normalizeDisplayName(long); got == nil || runeLen(*got) != maxNameLen {
		t.Fatalf("超长展示名应截断到 %d: %v", maxNameLen, got)
	}
}

func TestMapChannelError(t *testing.T) {
	if mapChannelError(nil, "x") != nil {
		t.Fatal("nil 应返回 nil")
	}
	uAssertAppErr(t, mapChannelError(channel.ErrUnauthorized, "登录失败"), apperr.CodeChannelUnauthorized, 503, "登录失败")
	uAssertAppErr(t, mapChannelError(channel.ErrUnsupported, "登录失败"), apperr.CodeValidationFailed, 400, "不支持的登录方式")
	uAssertAppErr(t, mapChannelError(apperr.DependencyUnavailable("下游不可用"), "登录失败"), apperr.CodeDependencyUnavailable, 503, "下游不可用")
	uAssertAppErr(t, mapChannelError(errors.New("boom"), "登录失败"), apperr.CodeDependencyUnavailable, 503, "渠道服务不可用")
	// 原始错误文本不泄漏。
	err := mapChannelError(errors.New("secret-detail"), "登录失败")
	if strings.Contains(err.Error(), "secret-detail") {
		t.Fatalf("不应泄漏底层错误: %v", err)
	}
}

func TestLoginResponseDTO(t *testing.T) {
	now := time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC)
	name := "夜宵店"
	res := LoginResult{
		AccessToken: "tok-abc",
		ExpiresAt:   now.Add(SessionTTL),
		Me: AuthMe{
			User:        User{ID: "01USER", Status: StatusActive, CreatedAt: now, UpdatedAt: now},
			Roles:       []string{RoleMerchantOwner, RoleCustomer},
			Permissions: []string{"merchant.profile.read"},
			MerchantContext: &MerchantContext{
				MerchantID: "01M", MerchantName: name, Role: RoleMerchantOwner, Permissions: []string{"session.edit"},
			},
		},
	}
	out := LoginResponseDTO(res)
	if out.AccessToken != "tok-abc" || !out.ExpiresAt.Equal(now.Add(SessionTTL)) {
		t.Fatalf("token/expires mismatch: %+v", out)
	}
	if out.User.Id != "01USER" || len(out.Roles) != 2 || out.Roles[0] != "merchant_owner" || out.Roles[1] != "customer" {
		t.Fatalf("user/roles mismatch: %+v", out)
	}
	mc, err := out.MerchantContext.Get()
	if err != nil || mc.MerchantId != "01M" || mc.Role != "merchant_owner" || mc.MerchantName == nil || *mc.MerchantName != name {
		t.Fatalf("merchant_context = %+v err=%v", mc, err)
	}

	// 顾客：无商户上下文时为显式 null。
	cust := LoginResponseDTO(LoginResult{
		AccessToken: "tok-c",
		ExpiresAt:   now,
		Me:          AuthMe{User: User{ID: "01C", Status: StatusActive}, Roles: []string{RoleCustomer}},
	})
	if !cust.MerchantContext.IsNull() {
		t.Fatalf("顾客 merchant_context 应为 null: %v", cust.MerchantContext)
	}
	if cust.Roles == nil || len(cust.Roles) != 1 || cust.Roles[0] != "customer" {
		t.Fatalf("顾客角色 = %v", cust.Roles)
	}
}

func TestLoginInputValidationWithoutDeps(t *testing.T) {
	fixed := clock.Fixed{T: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	// repo/gdb 为 nil：仅覆盖在访问数据库之前返回的校验与限流分支。
	svc := NewServiceWithOptions(nil, nil, fixed, ServiceOptions{
		Registry: builtin.NewDefaultRegistry(builtin.WeChatConfig{}),
		Limiter:  NewRateLimiter(func() time.Time { return fixed.T }),
	})
	ctx := context.Background()

	_, err := svc.Login(ctx, LoginInput{Provider: "", IP: "10.0.0.1"})
	var ae *apperr.E
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("空 provider 应 400: %v", err)
	}
	if fields := uFieldMessages(t, ae); fields["provider"] == "" {
		t.Fatalf("fields = %v", fields)
	}

	_, err = svc.Login(ctx, LoginInput{Provider: "password", Username: "", Password: "", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("缺账号密码应 400: %v", err)
	}
	if fields := uFieldMessages(t, ae); fields["username"] == "" || fields["password"] == "" {
		t.Fatalf("fields = %v", fields)
	}

	_, err = svc.Login(ctx, LoginInput{Provider: "douyin", Code: "x", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed || !strings.Contains(ae.Message, "不支持的登录方式") {
		t.Fatalf("未知 provider 应 400: %v", err)
	}

	_, err = svc.Login(ctx, LoginInput{Provider: "wechat_miniapp", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed || !strings.Contains(ae.Message, "参数不完整") {
		t.Fatalf("微信缺参应 400: %v", err)
	}

	// 架构 §8.1 T06 的 wechat_mini 别名：与 wechat_miniapp 同一登录路径（参数校验 + 缺配置 503），不降级为未知 provider 400。
	_, err = svc.Login(ctx, LoginInput{Provider: LoginProviderWeChatMiniAlias, IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed || !strings.Contains(ae.Message, "参数不完整") {
		t.Fatalf("wechat_mini 缺参应 400: %v", err)
	}
	_, err = svc.Login(ctx, LoginInput{Provider: LoginProviderWeChatMiniAlias, AppID: "wx-app", Code: "c1", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeChannelUnauthorized || ae.HTTPStatus != 503 {
		t.Fatalf("wechat_mini 未配置应 503 CHANNEL_UNAUTHORIZED: %v", err)
	}

	_, err = svc.Login(ctx, LoginInput{Provider: "mock", Code: "  ", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("mock 空 code 应 400: %v", err)
	}

	// 微信未配置 → 503 CHANNEL_UNAUTHORIZED（缺配置降级为明确错误）。
	_, err = svc.Login(ctx, LoginInput{Provider: "wechat_miniapp", AppID: "wx-app", Code: "c1", IP: "10.0.0.1"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeChannelUnauthorized || ae.HTTPStatus != 503 {
		t.Fatalf("微信未配置应 503 CHANNEL_UNAUTHORIZED: %v", err)
	}

	// IP 限流：前 6 次尝试已计入（1 次空 provider + 5 次以上……按 IP 10 次 / 分钟），再打满。
	for i := 0; i < 10; i++ {
		_, err = svc.Login(ctx, LoginInput{Provider: "unknown", IP: "10.0.0.9"})
		if err != nil {
			if e, ok := err.(*apperr.E); ok && e.Code == apperr.CodeRateLimited {
				t.Fatalf("第 %d 次尝试不应限流", i+1)
			}
		}
	}
	_, err = svc.Login(ctx, LoginInput{Provider: "unknown", IP: "10.0.0.9"})
	if !errors.As(err, &ae) || ae.Code != apperr.CodeRateLimited || ae.HTTPStatus != 429 {
		t.Fatalf("第 11 次尝试应 429: %v", err)
	}
	if secs, ok := ae.Details["retry_after_seconds"].(int); !ok || secs < 1 {
		t.Fatalf("retry_after_seconds = %v", ae.Details)
	}

	// ExchangeLoginCode 校验分支。
	if _, err := svc.ExchangeLoginCode(ctx, "mock", "", ""); err == nil {
		t.Fatal("ExchangeLoginCode 不支持 mock")
	}
	_, err = svc.ExchangeLoginCode(ctx, "wechat_miniapp", "", "")
	if !errors.As(err, &ae) || ae.Code != apperr.CodeValidationFailed {
		t.Fatalf("ExchangeLoginCode 缺参应 400: %v", err)
	}
	_, err = svc.ExchangeLoginCode(ctx, "wechat_oa", "wx-app", "code")
	if !errors.As(err, &ae) || ae.Code != apperr.CodeChannelUnauthorized {
		t.Fatalf("ExchangeLoginCode 未配置应 503: %v", err)
	}
}
