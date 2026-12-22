package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/adapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

// t18Env 聚合 T18 渠道矩阵/分发集成测试依赖（真实 MySQL + outbox worker + mock 适配器）。
type t18Env struct {
	*t10Env
	srv *app.Server
}

func t18Setup(t *testing.T) *t18Env {
	t.Helper()
	resetSchema(t)
	gdb := openDB(t)
	clk := &t10MutableClock{t: t09Fixed}
	f := t05Seed(t, gdb, t09Fixed)
	resolver := featureflag.NewResolver(gdb, nil)
	srv := app.NewServer(app.ServerDeps{
		DB:                  gdb,
		Clock:               clk,
		AppEnv:              "test",
		TokenSecret:         t10TokenSecret,
		FeatureFlags:        resolver,
		BlobDir:             t.TempDir(),
		PublicBaseURL:       t11PublicBase,
		MockPaymentSecret:   t10MockSecret,
		PaymentTimeout:      t10PaymentTimeout,
		WeChatPaymentConfig: payment.WechatConfig{},
	})
	f.router = httpapi.NewRouter(httpapi.Deps{
		DB:           gdb,
		Server:       srv,
		Auth:         app.NewSessionResolver(gdb),
		Authorizer:   authz.NewDBAuthorizer(gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(gdb, resolver),
		Audit:        gdb,
		BlobStore:    srv.BlobStore(),
	})
	tradeRepo := trade.NewRepo(gdb)
	tradeSvc := trade.NewService(tradeRepo, gdb, clk)
	prepo := payment.NewRepo(gdb)
	psvc := payment.NewService(prepo, tradeRepo, tradeSvc, gdb, clk, payment.Options{
		AppEnv:         "test",
		Provider:       payment.ProviderMock,
		PaymentTimeout: t10PaymentTimeout,
		MockSecret:     t10MockSecret,
		TokenSecret:    t10TokenSecret,
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := worker.NewRunner(gdb, prepo, psvc, clk, "t18-worker", logger)
	runner.SetDistributionPublisher(srv.ChannelService())
	return &t18Env{
		t10Env: &t10Env{f: f, gdb: gdb, clk: clk, svc: psvc, runner: runner},
		srv:    srv,
	}
}

func (e *t18Env) setFlag(t *testing.T, key string, enabled bool) {
	t.Helper()
	w := e.f.t05PutFlag(t, "global", "", key, enabled, "TEST_T18_开关")
	t09ExpectOK(t, w, http.StatusOK, "设置开关 "+key)
}

func (e *t18Env) createContent(t *testing.T, token, title, body string) t11ContentResp {
	t.Helper()
	w := e.f.do(t, "POST", "/v1/merchant/contents", token, t11JSON(map[string]any{
		"type": "note", "title": title, "body": body,
	}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建内容 "+title)
	return t09Decode[t11ContentResp](t, w, "创建内容 "+title)
}

func (e *t18Env) createAccount(t *testing.T, path, token string, body map[string]any) t18AccountResp {
	t.Helper()
	w := e.f.do(t, "POST", path, token, t11JSON(body), nil)
	t09ExpectOK(t, w, http.StatusCreated, "登记渠道账号 "+path)
	if strings.Contains(w.Body.String(), "credential_ref") {
		t.Fatalf("渠道账号响应不应泄露 credential_ref: %s", w.Body.String())
	}
	return t09Decode[t18AccountResp](t, w, "登记渠道账号 "+path)
}

func (e *t18Env) createTask(t *testing.T, path, token string, body map[string]any) t18TaskResp {
	t.Helper()
	w := e.f.do(t, "POST", path, token, t11JSON(body), nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建分发任务 "+path)
	return t09Decode[t18TaskResp](t, w, "创建分发任务 "+path)
}

func (e *t18Env) submitTask(t *testing.T, token, id string) t18TaskResp {
	t.Helper()
	w := e.f.do(t, "POST", "/v1/distribution-tasks/"+id+"/submit", token, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "提交分发任务")
	return t09Decode[t18TaskResp](t, w, "提交分发任务")
}

func (e *t18Env) approveTask(t *testing.T, id, body string) t18TaskResp {
	t.Helper()
	w := e.f.do(t, "POST", "/v1/admin/distribution-tasks/"+id+"/approve", e.f.tokens["admin"], body, nil)
	t09ExpectOK(t, w, http.StatusOK, "审核通过分发任务")
	return t09Decode[t18TaskResp](t, w, "审核通过分发任务")
}

func (e *t18Env) getTask(t *testing.T, token, id string) t18TaskResp {
	t.Helper()
	w := e.f.do(t, "GET", "/v1/distribution-tasks/"+id, token, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "查询分发任务")
	return t09Decode[t18TaskResp](t, w, "查询分发任务")
}

// ---- 响应投影 ----

type t18ChannelDetail struct {
	Status string  `json:"status"`
	Notes  *string `json:"notes"`
}

type t18ChannelCapability struct {
	Code              string                      `json:"code"`
	Provider          *string                     `json:"provider"`
	Name              string                      `json:"name"`
	IsExternal        *bool                       `json:"is_external"`
	Enabled           bool                        `json:"enabled"`
	Status            string                      `json:"status"`
	Note              *string                     `json:"note"`
	CapabilityDetails map[string]t18ChannelDetail `json:"capability_details"`
	Capabilities      map[string]bool             `json:"capabilities"`
}

type t18AccountResp struct {
	ID                string     `json:"id"`
	ChannelCode       string     `json:"channel_code"`
	OwnerType         string     `json:"owner_type"`
	OwnerID           string     `json:"owner_id"`
	DisplayName       string     `json:"display_name"`
	ExternalAccountID *string    `json:"external_account_id"`
	Status            string     `json:"status"`
	AuthStatus        *string    `json:"auth_status"`
	AuthorizedAt      *time.Time `json:"authorized_at"`
	RevokedAt         *time.Time `json:"revoked_at"`
}

type t18LicenseResp struct {
	ID           string     `json:"id"`
	ContentID    string     `json:"content_id"`
	LicenseeType string     `json:"licensee_type"`
	LicenseeID   string     `json:"licensee_id"`
	Scope        string     `json:"scope"`
	Status       string     `json:"status"`
	ExpiresAt    *time.Time `json:"expires_at"`
}

type t18TaskResp struct {
	ID             string         `json:"id"`
	ContentID      string         `json:"content_id"`
	LicenseID      *string        `json:"content_license_id"`
	AccountID      string         `json:"channel_account_id"`
	ChannelCode    *string        `json:"channel_code"`
	Title          *string        `json:"title"`
	Status         string         `json:"status"`
	ApprovalStatus *string        `json:"approval_status"`
	PublishRef     *string        `json:"publish_ref"`
	PublishURL     *string        `json:"publish_url"`
	PublishResult  map[string]any `json:"publish_result"`
	Attribution    map[string]any `json:"attribution"`
	RejectReason   *string        `json:"reject_reason"`
	ErrorMessage   *string        `json:"error_message"`
	RetryCount     *int           `json:"retry_count"`
	SubmittedBy    *string        `json:"submitted_by"`
	ReviewedBy     *string        `json:"reviewed_by"`
	PublishedAt    *time.Time     `json:"published_at"`
}

type t18AttributionResp struct {
	TaskID     string     `json:"task_id"`
	PublishURL *string    `json:"publish_url"`
	Views      *int       `json:"views"`
	Clicks     *int       `json:"clicks"`
	Bookings   *int       `json:"bookings"`
	GmvFen     *int       `json:"gmv_fen"`
	UpdatedAt  *time.Time `json:"updated_at"`
	Available  *bool      `json:"available"`
	Note       *string    `json:"note"`
}

// TestT18ChannelMatrixAndSwitchGates 覆盖渠道能力矩阵（公开）与 channel.external 默认关闭的入口/发布拦截。
func TestT18ChannelMatrixAndSwitchGates(t *testing.T) {
	e := t18Setup(t)
	f := e.f

	// 公开矩阵：默认 channel.external=false 仍可查询。
	w := f.do(t, "GET", "/v1/channels", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "查询渠道矩阵")
	list := t09Decode[[]t18ChannelCapability](t, w, "查询渠道矩阵")
	if len(list) != 5 {
		t.Fatalf("渠道数量 = %d, want 5", len(list))
	}
	wantOrder := []string{"mock", "wechat", "douyin", "kuaishou", "meituan"}
	for i, code := range wantOrder {
		if list[i].Code != code || t10DerefStr(list[i].Provider) != code {
			t.Fatalf("渠道顺序[%d] = %q/%v, want %q", i, list[i].Code, list[i].Provider, code)
		}
	}
	byCode := map[string]t18ChannelCapability{}
	for _, ch := range list {
		byCode[ch.Code] = ch
	}
	mock := byCode["mock"]
	if !mock.Enabled || mock.Status != "active" || mock.IsExternal == nil || *mock.IsExternal {
		t.Errorf("mock 渠道矩阵异常: %+v", mock)
	}
	if mock.CapabilityDetails["publish"].Status != "sandbox" || mock.CapabilityDetails["login"].Status != "sandbox" || !mock.Capabilities["content_publish"] {
		t.Errorf("mock 能力详情异常: %+v", mock.CapabilityDetails)
	}
	wechat := byCode["wechat"]
	if !wechat.Enabled || wechat.Status != "active" || wechat.IsExternal == nil || *wechat.IsExternal {
		t.Errorf("wechat 渠道矩阵异常: %+v", wechat)
	}
	if wechat.CapabilityDetails["login"].Status != "unauthorized" || wechat.CapabilityDetails["publish"].Status != "unsupported" ||
		wechat.CapabilityDetails["share"].Status != "sandbox" || wechat.Capabilities["login"] || wechat.Capabilities["content_publish"] || !wechat.Capabilities["distribution"] {
		t.Errorf("wechat 能力声明异常: details=%+v caps=%+v", wechat.CapabilityDetails, wechat.Capabilities)
	}
	douyin := byCode["douyin"]
	if douyin.Enabled || douyin.Status != "disabled" || douyin.IsExternal == nil || !*douyin.IsExternal {
		t.Errorf("外部渠道默认应禁用: %+v", douyin)
	}
	if douyin.Note == nil || !strings.Contains(*douyin.Note, "channel.external") {
		t.Errorf("外部渠道关闭说明缺失: %+v", douyin)
	}
	if douyin.Capabilities["content_publish"] || douyin.Capabilities["login"] {
		t.Errorf("douyin 不应声明可用能力: %+v", douyin.Capabilities)
	}
	meituan := byCode["meituan"]
	for name, d := range meituan.CapabilityDetails {
		if d.Status != "unsupported" {
			t.Errorf("meituan 能力 %s = %q, want unsupported", name, d.Status)
		}
	}
	if meituan.Enabled || meituan.Status != "disabled" {
		t.Errorf("meituan 应禁用: %+v", meituan)
	}

	// 默认关闭 channel.external：登记入口 403 FEATURE_DISABLED；查询/认证错误不误报。
	w = f.do(t, "GET", "/v1/channel-accounts", "", "", nil)
	t09ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录查询渠道账号")
	w = f.do(t, "GET", "/v1/channel-accounts", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "开关关闭时仍可查询渠道账号")
	w = f.do(t, "POST", "/v1/channel-accounts", f.tokens["owner"], `{"channel_code":"mock","display_name":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "开关关闭登记渠道账号")
	w = f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"], `{"channel_code":"mock","display_name":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "开关关闭商户登记渠道账号")
	w = f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["staff"], `{"channel_code":"mock","display_name":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工不能登记商户渠道账号")
	w = f.do(t, "GET", "/v1/merchant/channel-accounts", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能查询商户渠道账号")
	w = f.do(t, "POST", "/v1/channel-accounts", f.tokens["customer"], `{"channel_code":"douyin","display_name":"TEST_x"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "顾客外部渠道登记被开关拦截")

	// 开启 channel.external 后外部渠道矩阵更新，内部/外部账号登记可达 handler。
	e.setFlag(t, featureflag.ChannelExternal, true)
	w = f.do(t, "GET", "/v1/channels", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "开启外部开关后查询矩阵")
	list = t09Decode[[]t18ChannelCapability](t, w, "开启外部开关后查询矩阵")
	for _, ch := range list {
		if ch.Code == "douyin" {
			if ch.Enabled || ch.Status != "disabled" || ch.Note == nil || strings.Contains(*ch.Note, "channel.external") {
				t.Errorf("开启开关但无可用能力的 douyin 仍应禁用: %+v", ch)
			}
		}
	}

	// 通用入口按会话推断归属（商户）。
	acc := e.createAccount(t, "/v1/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_通用商户号",
	})
	if acc.OwnerType != "merchant" || acc.OwnerID != f.merchantID || acc.Status != "pending_auth" || t10DerefStr(acc.AuthStatus) != "unauthorized" {
		t.Fatalf("通用入口推断商户账号异常: %+v", acc)
	}
	// 商户专属入口同样按会话推断商户。
	acc2 := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_商户入口号", "external_account_id": "mock-ext-merchant-2",
		"access_token_ref": "vault://t18/merchant-token",
	})
	if acc2.OwnerType != "merchant" || acc2.OwnerID != f.merchantID || acc2.Status != "active" || t10DerefStr(acc2.AuthStatus) != "authorized" {
		t.Fatalf("商户入口账号异常: %+v", acc2)
	}
	// 城市官方账号入口受 city_agent.enabled + city_official_account.enabled 双重开关控制。
	w = f.do(t, "POST", "/v1/agent/channel-accounts", f.tokens["agent"], `{"channel_code":"mock","display_name":"TEST_城市号A"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "城市开关默认关闭登记城市渠道账号")
	e.setFlag(t, featureflag.CityAgentEnabled, true)
	w = f.do(t, "POST", "/v1/agent/channel-accounts", f.tokens["agent"], `{"channel_code":"mock","display_name":"TEST_城市号B"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "仅开 city_agent 仍被 city_official_account 拦截")
	e.setFlag(t, featureflag.CityOfficialAccountEnable, true)
	agentAcc := e.createAccount(t, "/v1/agent/channel-accounts", f.tokens["agent"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_城市号C", "external_account_id": "mock-city-agent-1",
	})
	if agentAcc.OwnerType != "city_agent" || agentAcc.OwnerID != f.cityID || agentAcc.Status != "pending_auth" {
		t.Fatalf("城市代理账号推断异常: %+v", agentAcc)
	}
	w = f.do(t, "POST", "/v1/agent/channel-accounts", f.tokens["agent"], `{"channel_code":"mock","display_name":"TEST_越权","owner_type":"city_operator"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市代理不能登记运营类型账号")
	opAcc := e.createAccount(t, "/v1/agent/channel-accounts", f.tokens["operator"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_城市运营号", "external_account_id": "mock-city-operator-1",
	})
	if opAcc.OwnerType != "city_operator" || opAcc.OwnerID != f.cityID {
		t.Fatalf("城市运营账号推断异常: %+v", opAcc)
	}
}

// TestT18ChannelAccountLifecycleAndAuthz 覆盖凭据引用、状态流转、幂等撤回与权限/Audit。
func TestT18ChannelAccountLifecycleAndAuthz(t *testing.T) {
	e := t18Setup(t)
	f := e.f
	e.setFlag(t, featureflag.ChannelExternal, true)

	// 明文凭据字段拒绝。
	for _, key := range []string{"access_token", "refresh_token", "app_secret", "password", "openid"} {
		w := f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"],
			t11JSON(map[string]any{"channel_code": "mock", "display_name": "TEST_明文", key: "secret-value"}), nil)
		t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "拒绝明文凭据 "+key)
	}

	// 登记 pending_auth 账号。
	acc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_待授权号", "external_account_id": "ext-1",
	})
	if acc.Status != "pending_auth" || t10DerefStr(acc.AuthStatus) != "unauthorized" || acc.AuthorizedAt != nil {
		t.Fatalf("初始授权状态异常: %+v", acc)
	}
	// 相同渠道/归属/外部账号唯一冲突。
	w := f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"],
		t11JSON(map[string]any{"channel_code": "mock", "display_name": "TEST_重复", "external_account_id": "ext-1"}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "CONFLICT", "重复渠道账号")
	// 未知渠道。
	w = f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"],
		t11JSON(map[string]any{"channel_code": "unknown", "display_name": "TEST_未知渠道"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "未知渠道")
	// 校验：缺字段、过期时间、明文 PATCH。
	w = f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "缺渠道编码")
	w = f.do(t, "POST", "/v1/merchant/channel-accounts", f.tokens["owner"],
		`{"channel_code":"mock","display_name":"TEST_过期","expires_at":"2026-01-31T00:00:00Z"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "过期时间必须晚于当前")
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["owner"], `{"access_token":"plain"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "PATCH 拒绝明文凭据")

	// PATCH 写入凭据引用并激活。
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["owner"],
		t11JSON(map[string]any{
			"display_name": "TEST_已授权号", "access_token_ref": "vault://t18/access-1",
			"refresh_token_ref": "vault://t18/refresh-1", "expires_at": "2026-03-01T00:00:00Z",
		}), nil)
	t09ExpectOK(t, w, http.StatusOK, "更新账号授权引用")
	if strings.Contains(w.Body.String(), "credential_ref") || strings.Contains(w.Body.String(), "vault://t18/access-1") {
		t.Fatalf("响应泄露凭据引用: %s", w.Body.String())
	}
	updated := t09Decode[t18AccountResp](t, w, "更新账号授权引用")
	if updated.Status != "active" || t10DerefStr(updated.AuthStatus) != "authorized" || updated.AuthorizedAt == nil || updated.RevokedAt != nil {
		t.Fatalf("授权后状态异常: %+v", updated)
	}
	if updated.ExternalAccountID == nil || *updated.ExternalAccountID != "ext-1" {
		t.Fatalf("外部账号 ID 丢失: %+v", updated)
	}
	if got := t09QueryStr(t, f.gdb, "SELECT credential_ref AS v FROM channel_account WHERE id = ?", acc.ID); got != "vault://t18/access-1" {
		t.Errorf("DB credential_ref = %q", got)
	}
	if got := t09QueryStr(t, f.gdb, "SELECT CAST(credential_meta_json AS CHAR) AS v FROM channel_account WHERE id = ?", acc.ID); !strings.Contains(got, "refresh_token_ref") || !strings.Contains(got, "vault://t18/refresh-1") {
		t.Errorf("DB credential_meta_json 未保存刷新令牌引用: %s", got)
	}
	// 凭据值不应出现在审计 After 中（只有 presence 标记）。
	createAudit := f.findAudit(t, "action = ? AND target_id = ?", "channel_account.create", acc.ID)
	if createAudit == nil {
		t.Fatalf("缺少 channel_account.create 审计")
	}
	createAfter := t05DecodeAuditAfter(t, createAudit)
	if createAfter["credential_ref_present"] != false {
		t.Errorf("初始创建审计 credential_ref_present = %v, want false", createAfter["credential_ref_present"])
	}
	updateAudit := f.findAudit(t, "action = ? AND target_id = ?", "channel_account.update", acc.ID)
	if updateAudit == nil {
		t.Fatalf("缺少 channel_account.update 审计")
	}
	if strings.Contains(string(updateAudit.AfterJSON), "vault://t18") {
		t.Errorf("审计 After 不应保存凭据引用明文/值: %s", string(updateAudit.AfterJSON))
	}

	// 权限矩阵：staff 不能修改/撤回；他人商户（admin 以平台管理员可管理，另建商户2 owner 测试）。
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["staff"], `{"display_name":"TEST_越权"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工不能更新渠道账号")
	w = f.do(t, "POST", "/v1/channel-accounts/"+acc.ID+"/revoke", f.tokens["staff"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工不能撤回渠道账号")
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["customer"], `{"display_name":"TEST_越权"}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能更新渠道账号")
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["owner"], `{"status":"bogus"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法状态")
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["owner"], `{"auth_status":"bogus"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法授权状态")
	w = f.do(t, "PATCH", "/v1/channel-accounts/"+acc.ID, f.tokens["owner"], `{"external_account_id":"ext-2"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "更新外部账号 ID")
	changed := t09Decode[t18AccountResp](t, w, "更新外部账号 ID")
	if changed.ExternalAccountID == nil || *changed.ExternalAccountID != "ext-2" {
		t.Fatalf("外部账号 ID 未更新: %+v", changed)
	}

	// 商户列表只看到本商户；平台管理员可按归属筛选。
	w = f.do(t, "GET", "/v1/merchant/channel-accounts", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户查询渠道账号")
	page := t09Decode[t09Page[t18AccountResp]](t, w, "商户查询渠道账号")
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != acc.ID {
		t.Fatalf("商户账号列表异常: %+v", page)
	}
	w = f.do(t, "GET", "/v1/channel-accounts?owner_type=merchant&owner_id="+f.merchantID, f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员查询渠道账号")
	page = t09Decode[t09Page[t18AccountResp]](t, w, "管理员查询渠道账号")
	if page.Total != 1 || page.Items[0].ID != acc.ID {
		t.Fatalf("管理员账号列表异常: %+v", page)
	}
	w = f.do(t, "GET", "/v1/channel-accounts?owner_type=bad", f.tokens["admin"], "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 owner_type 过滤")

	// 撤回幂等：第一次写审计与 revoked_at，第二次不重复写审计。
	w = f.do(t, "POST", "/v1/channel-accounts/"+acc.ID+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "撤回渠道账号")
	revoked := t09Decode[t18AccountResp](t, w, "撤回渠道账号")
	if revoked.Status != "revoked" || t10DerefStr(revoked.AuthStatus) != "revoked" || revoked.RevokedAt == nil {
		t.Fatalf("撤回后状态异常: %+v", revoked)
	}
	w = f.do(t, "POST", "/v1/channel-accounts/"+acc.ID+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复撤回渠道账号")
	if got := f.countAudit(t, "channel_account.revoke", ""); got != 1 {
		t.Errorf("channel_account.revoke 审计数 = %d, want 1", got)
	}
	if got := f.countAudit(t, "channel_account.create", ""); got != 1 {
		t.Errorf("channel_account.create 审计数 = %d, want 1", got)
	}
	w = f.do(t, "POST", "/v1/channel-accounts/"+t09ID(999)+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "撤回不存在账号")
}

// TestT18ContentLicensePoolAndRevokeCascade 覆盖内容授权、内容池可见范围、到期懒过期与撤回级联。
func TestT18ContentLicensePoolAndRevokeCascade(t *testing.T) {
	e := t18Setup(t)
	f := e.f
	e.setFlag(t, featureflag.ChannelExternal, true)

	content := e.createContent(t, f.tokens["owner"], "TEST_T18_内容池内容", "TEST_T18_正文")
	content2 := e.createContent(t, f.tokens["owner"], "TEST_T18_分发内容", "TEST_T18_正文2")
	content3 := e.createContent(t, f.tokens["owner"], "TEST_T18_过期内容", "TEST_T18_正文3")

	// 内容池授权 + 校验/权限/重复冲突。
	w := f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["customer"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "city_pool"}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能授予内容授权")
	w = f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "bad_scope"}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 scope")
	w = f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": t09ID(888), "scope": "city_pool"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "被授权城市不存在")
	w = f.do(t, "POST", "/v1/content/"+t09ID(999)+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "city_pool"}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "内容不存在")
	w = f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "city_pool", "expires_at": "2026-01-31T00:00:00Z"}), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "授权过期时间非法")

	w = f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "city_pool"}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "授予城市内容池授权")
	poolLic := t09Decode[t18LicenseResp](t, w, "授予城市内容池授权")
	if poolLic.ContentID != content.ID || poolLic.LicenseeType != "city_operator" || poolLic.LicenseeID != f.cityID || poolLic.Scope != "city_pool" || poolLic.Status != "active" {
		t.Fatalf("内容池授权响应异常: %+v", poolLic)
	}
	w = f.do(t, "POST", "/v1/content/"+content.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "city_operator", "licensee_id": f.cityID, "scope": "city_pool"}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "CONFLICT", "重复授予有效授权")

	// 城市内容池：运营可见本城市；跨城市过滤拒绝；开关关闭时 /v1/agent/content-pool 被拦截。
	w = f.do(t, "GET", "/v1/content-pool", f.tokens["operator"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "城市运营查询内容池")
	pool := t09Decode[t09Page[t11ContentResp]](t, w, "城市运营查询内容池")
	if pool.Total != 1 || len(pool.Items) != 1 || pool.Items[0].ID != content.ID {
		t.Fatalf("城市内容池结果异常: %+v", pool)
	}
	w = f.do(t, "GET", "/v1/content-pool?city_id="+f.city2ID, f.tokens["operator"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "运营查询未授权城市内容池")
	w = f.do(t, "GET", "/v1/agent/content-pool", f.tokens["agent"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "城市代理开关关闭查询内容池")
	e.setFlag(t, featureflag.CityAgentEnabled, true)
	w = f.do(t, "GET", "/v1/agent/content-pool", f.tokens["agent"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "城市代理查询内容池")
	agentPool := t09Decode[t09Page[t11ContentResp]](t, w, "城市代理查询内容池")
	if agentPool.Total != 1 || agentPool.Items[0].ID != content.ID {
		t.Fatalf("代理内容池结果异常: %+v", agentPool)
	}
	w = f.do(t, "GET", "/v1/content-pool?city_id="+f.city2ID, f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员按城市筛选内容池")
	adminPool := t09Decode[t09Page[t11ContentResp]](t, w, "管理员按城市筛选内容池")
	if adminPool.Total != 0 {
		t.Fatalf("city2 内容池应为空: %+v", adminPool)
	}
	w = f.do(t, "GET", "/v1/content-pool", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能查询内容池")
	// 授权列表按角色可见。
	w = f.do(t, "GET", "/v1/content-licenses", f.tokens["operator"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "运营查询授权列表")
	opLicPage := t09Decode[t09Page[t18LicenseResp]](t, w, "运营查询授权列表")
	if opLicPage.Total != 1 || opLicPage.Items[0].ID != poolLic.ID {
		t.Fatalf("运营授权列表异常: %+v", opLicPage)
	}
	w = f.do(t, "GET", "/v1/content-licenses", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能查询授权列表")

	// 撤回内容池授权 → 内容池立即排除。
	w = f.do(t, "POST", "/v1/content-licenses/"+poolLic.ID+"/revoke", f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能撤回授权")
	w = f.do(t, "POST", "/v1/content-licenses/"+poolLic.ID+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "撤回内容池授权")
	revokedLic := t09Decode[t18LicenseResp](t, w, "撤回内容池授权")
	if revokedLic.Status != "revoked" {
		t.Fatalf("撤回后授权状态异常: %+v", revokedLic)
	}
	w = f.do(t, "POST", "/v1/content-licenses/"+poolLic.ID+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复撤回授权幂等")
	if got := f.countAudit(t, "content_license.revoke", ""); got != 1 {
		t.Errorf("content_license.revoke 审计数 = %d, want 1", got)
	}
	w = f.do(t, "GET", "/v1/content-pool", f.tokens["operator"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "授权撤回后查询内容池")
	pool = t09Decode[t09Page[t11ContentResp]](t, w, "授权撤回后查询内容池")
	if pool.Total != 0 {
		t.Fatalf("授权撤回后内容池应清空: %+v", pool)
	}

	// 分发授权撤回级联：未发布任务转 withdrawn；已发布任务保持 published 并留撤回通知。
	w = f.do(t, "POST", "/v1/content/"+content2.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{"licensee_type": "merchant", "licensee_id": f.merchantID, "scope": "channel_distribution"}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "授予商户分发授权")
	distLic := t09Decode[t18LicenseResp](t, w, "授予商户分发授权")
	acc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_T18_分发号", "access_token_ref": "vault://t18/dist",
	})
	pubTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content2.ID, "channel_account_id": acc.ID, "license_id": distLic.ID, "title": "TEST_T18_将发布",
	})
	_ = e.submitTask(t, f.tokens["owner"], pubTask.ID)
	approved := e.approveTask(t, pubTask.ID, `{"resolution":"approve","note":"TEST_T18_通过"}`)
	if approved.Status != "ready" {
		t.Fatalf("审批后任务状态 = %q, want ready", approved.Status)
	}
	if res, err := e.runner.ProcessOutboxOnce(context.Background(), 20); err != nil || res.Succeeded < 1 {
		t.Fatalf("outbox 发布失败: res=%+v err=%v", res, err)
	}
	afterPublish := e.getTask(t, f.tokens["owner"], pubTask.ID)
	if afterPublish.Status != "published" {
		t.Fatalf("发布后任务状态 = %q, want published", afterPublish.Status)
	}
	draftTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content2.ID, "channel_account_id": acc.ID, "license_id": distLic.ID, "title": "TEST_T18_草稿",
	})
	w = f.do(t, "POST", "/v1/content-licenses/"+distLic.ID+"/revoke", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "撤回分发授权")
	draftAfter := e.getTask(t, f.tokens["owner"], draftTask.ID)
	if draftAfter.Status != "withdrawn" || draftAfter.PublishResult["license_revoked"] != true || draftAfter.PublishResult["previous_status"] != "draft" {
		t.Fatalf("草稿任务未按授权撤回转为 withdrawn: %+v", draftAfter)
	}
	pubAfter := e.getTask(t, f.tokens["owner"], pubTask.ID)
	if pubAfter.Status != "published" || pubAfter.PublishResult["license_revoked"] != true || pubAfter.PublishResult["notice"] == nil {
		t.Fatalf("已发布任务应保持 published 并记录通知: %+v", pubAfter)
	}
	// 撤回后原授权不能再创建任务。
	w = f.do(t, "POST", "/v1/distribution-tasks", f.tokens["owner"], t11JSON(map[string]any{
		"content_id": content2.ID, "channel_account_id": acc.ID, "license_id": distLic.ID, "title": "TEST_T18_不应成功",
	}), nil)
	t09ExpectErr(t, w, http.StatusUnprocessableEntity, "RULE_VIOLATION", "已撤回授权不能创建任务")

	// 到期懒过期：读取授权列表时把 active 且已过期的授权置为 expired。
	w = f.do(t, "POST", "/v1/content/"+content3.ID+"/license", f.tokens["owner"],
		t11JSON(map[string]any{
			"licensee_type": "merchant", "licensee_id": f.merchantID, "scope": "channel_distribution",
			"expires_at": t09Fixed.Add(time.Hour).Format(time.RFC3339),
		}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "授予将过期授权")
	expLic := t09Decode[t18LicenseResp](t, w, "授予将过期授权")
	e.clk.Advance(2 * time.Hour)
	w = f.do(t, "GET", "/v1/content-licenses", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "懒过期后查询授权列表")
	licPage := t09Decode[t09Page[t18LicenseResp]](t, w, "懒过期后查询授权列表")
	found := false
	for _, it := range licPage.Items {
		if it.ID == expLic.ID {
			found = true
			if it.Status != "expired" {
				t.Errorf("过期授权状态 = %q, want expired", it.Status)
			}
		}
	}
	if !found {
		t.Errorf("授权列表未包含过期授权")
	}
	if got := t09QueryStr(t, f.gdb, "SELECT status AS v FROM content_license WHERE id = ?", expLic.ID); got != "expired" {
		t.Errorf("DB 过期授权 status = %q, want expired", got)
	}
}

// TestT18MockDistributionWorkflowAndAttribution 覆盖 draft→pending_review→ready→published/withdrawn 全链路与归因聚合。
func TestT18MockDistributionWorkflowAndAttribution(t *testing.T) {
	e := t18Setup(t)
	f := e.f
	e.setFlag(t, featureflag.ChannelExternal, true)

	content := e.createContent(t, f.tokens["owner"], "TEST_T18_分发正文", "TEST_T18_分发内容正文")
	acc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_T18_mock号", "external_account_id": "mock-ext-1",
		"access_token_ref": "vault://t18/mock-token",
	})
	if acc.Status != "active" {
		t.Fatalf("账号未激活: %+v", acc)
	}

	// content.publish 关闭时创建/提交受限，查询仍可用；重新开启后继续。
	e.setFlag(t, featureflag.ContentPublish, false)
	w := f.do(t, "POST", "/v1/distribution-tasks", f.tokens["owner"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID, "title": "TEST_T18_开关",
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "content.publish 关闭创建任务")
	w = f.do(t, "GET", "/v1/distribution-tasks", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "content.publish 关闭查询任务列表")
	e.setFlag(t, featureflag.ContentPublish, true)

	// 校验与权限。
	w = f.do(t, "POST", "/v1/distribution-tasks", f.tokens["owner"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "创建任务缺字段")
	w = f.do(t, "POST", "/v1/distribution-tasks", f.tokens["staff"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID, "title": "TEST_staff",
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无内容权限员工不能创建任务")
	w = f.do(t, "POST", "/v1/distribution-tasks", f.tokens["customer"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID, "title": "TEST_customer",
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能创建任务")

	// 创建任务 + 幂等键 + 隐式授权 + 归因参数。
	task := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID,
		"title": "TEST_T18_mock发布", "body": "TEST_T18_mock正文", "idempotency_key": "TEST_T18_IDEM_1",
	})
	if task.Status != "draft" || t10DerefStr(task.ApprovalStatus) != "pending" || task.ContentID != content.ID || task.AccountID != acc.ID || task.ChannelCode == nil || *task.ChannelCode != "mock" {
		t.Fatalf("创建任务响应异常: %+v", task)
	}
	if task.LicenseID == nil || *task.LicenseID == "" {
		t.Fatalf("任务缺少隐式内容授权 ID: %+v", task)
	}
	if got := f.countAudit(t, "content_license.create_implicit", ""); got != 1 {
		t.Errorf("content_license.create_implicit 审计数 = %d, want 1", got)
	}
	attr := task.Attribution
	if attr == nil || attr["task_id"] != task.ID || attr["channel"] != "mock" || attr["utm_source"] != "deliciousfood" ||
		attr["utm_medium"] != "channel" || attr["utm_campaign"] != "distribution" || attr["utm_content"] != task.ID {
		t.Fatalf("归因参数异常: %+v", attr)
	}
	token, _ := attr["share_token"].(string)
	if token == "" || strings.Contains(token, f.ownerID) {
		t.Fatalf("归因 share_token 异常: %q", token)
	}
	if attr["landing_url"] != t11PublicBase+"/share/"+token {
		t.Errorf("landing_url = %v", attr["landing_url"])
	}
	sharerRef, _ := attr["sharer_ref"].(string)
	if len(sharerRef) != 64 {
		t.Errorf("sharer_ref 应为哈希: %q", sharerRef)
	}
	// 幂等重放返回同一任务，不新增审计。
	taskAgain := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID,
		"title": "TEST_T18_mock发布", "body": "TEST_T18_mock正文", "idempotency_key": "TEST_T18_IDEM_1",
	})
	if taskAgain.ID != task.ID {
		t.Fatalf("幂等重放返回不同任务: %s vs %s", taskAgain.ID, task.ID)
	}
	if got := f.countAudit(t, "distribution_task.create", ""); got != 1 {
		t.Errorf("distribution_task.create 审计数 = %d, want 1", got)
	}
	// 幂等键全局唯一：其他归属调用者（城市运营）复用同一幂等键时不可见既有任务，返回 409 CONFLICT。
	w = f.do(t, "POST", "/v1/distribution-tasks", f.tokens["operator"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": acc.ID, "idempotency_key": "TEST_T18_IDEM_1",
		"title": "TEST_T18_占用冲突",
	}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "CONFLICT", "幂等键被其他归属调用者占用")

	// 列表与跨归属读取。
	w = f.do(t, "GET", "/v1/distribution-tasks", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "商户查询任务列表")
	list := t09Decode[t09Page[t18TaskResp]](t, w, "商户查询任务列表")
	if list.Total != 1 || list.Items[0].ID != task.ID {
		t.Fatalf("任务列表异常: %+v", list)
	}
	w = f.do(t, "GET", "/v1/distribution-tasks/"+task.ID, f.tokens["customer"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能查看任务")
	w = f.do(t, "GET", "/v1/distribution-tasks/"+task.ID, f.tokens["staff"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "员工可查看本商户任务")

	// 非法状态转换与审批权限。
	w = f.do(t, "POST", "/v1/admin/distribution-tasks/"+task.ID+"/approve", f.tokens["owner"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员不能审批")
	w = f.do(t, "POST", "/v1/admin/distribution-tasks/"+task.ID+"/approve", f.tokens["admin"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "draft 直接审批")
	submitted := e.submitTask(t, f.tokens["owner"], task.ID)
	if submitted.Status != "pending_review" || submitted.SubmittedBy == nil || *submitted.SubmittedBy != f.ownerID {
		t.Fatalf("提交审核响应异常: %+v", submitted)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks/"+task.ID+"/submit", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复提交")
	// 待审核前归因查询：available=false + note，不编造数据。
	w = f.do(t, "GET", "/v1/distribution-tasks/"+task.ID+"/attribution", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "发布前查询归因")
	preAttr := t09Decode[t18AttributionResp](t, w, "发布前查询归因")
	if preAttr.TaskID != task.ID || preAttr.Available == nil || *preAttr.Available || preAttr.Note == nil || *preAttr.Note == "" ||
		t10DerefInt(preAttr.Views) != 0 || t10DerefInt(preAttr.Clicks) != 0 || t10DerefInt(preAttr.Bookings) != 0 || t10DerefInt(preAttr.GmvFen) != 0 {
		t.Fatalf("发布前归因异常: %+v", preAttr)
	}

	// 审批通过：approved → ready，自动模式生成素材并写入 outbox。
	approved := e.approveTask(t, task.ID, `{"resolution":"approve","note":"TEST_T18_审核通过"}`)
	if approved.Status != "ready" || t10DerefStr(approved.ApprovalStatus) != "approved" || t10DerefStr(approved.ReviewedBy) != f.adminID {
		t.Fatalf("审批后任务异常: %+v", approved)
	}
	if approved.PublishResult["publish_mode"] != "auto" || approved.PublishResult["manual_required"] != false || approved.PublishResult["review_note"] != "TEST_T18_审核通过" {
		t.Fatalf("审批结果元数据异常: %+v", approved.PublishResult)
	}
	material, _ := approved.PublishResult["material"].(map[string]any)
	if material == nil || material["share_token"] != token || material["channel"] != "mock" || material["title"] != "TEST_T18_mock发布" {
		t.Fatalf("审批生成素材异常: %+v", approved.PublishResult["material"])
	}
	if got := t09QueryInt(t, f.gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'distribution_publish' AND aggregate_id = ?", task.ID); got != 1 {
		t.Fatalf("outbox distribution_publish 数 = %d, want 1", got)
	}

	// Worker 消费 outbox → published，发布单号确定性。
	res, err := e.runner.ProcessOutboxOnce(context.Background(), 20)
	if err != nil {
		t.Fatalf("处理 outbox 失败: %v", err)
	}
	if res.Claimed != 1 || res.Succeeded != 1 || res.Dead != 0 {
		t.Fatalf("outbox 处理结果异常: %+v", res)
	}
	published := e.getTask(t, f.tokens["owner"], task.ID)
	wantRef := adapter.DeterministicRef("MOCK-PUB", task.ID, content.ID, "mock-ext-1", "TEST_T18_mock发布")
	if published.Status != "published" || t10DerefStr(published.PublishRef) != wantRef || t10DerefStr(published.PublishURL) != "https://mock.channel.local/publish/"+wantRef {
		t.Fatalf("发布结果异常: %+v wantRef=%s", published, wantRef)
	}
	if published.PublishedAt == nil || !published.PublishedAt.Equal(t09Fixed) {
		t.Errorf("published_at = %v, want %v", published.PublishedAt, t09Fixed)
	}
	if published.PublishResult["publish_mode"] != "auto" || published.PublishResult["simulated"] != true {
		t.Errorf("publish_result 异常: %+v", published.PublishResult)
	}
	if got := t09QueryStr(t, f.gdb, "SELECT status AS v FROM outbox_task WHERE task_type = 'distribution_publish' AND aggregate_id = ?", task.ID); got != "succeeded" {
		t.Errorf("outbox 状态 = %q, want succeeded", got)
	}
	if got := f.countAudit(t, "distribution_task.published", ""); got != 1 {
		t.Errorf("distribution_task.published 审计数 = %d, want 1", got)
	}

	// 归因事件：view/click/booking 经公开接口上报 → 按 token 聚合。
	for _, evt := range []string{"view", "click", "booking"} {
		body := t11JSON(map[string]any{
			"channel": "wechat", "event_type": evt, "share_card_token": token,
			"visitor_id": "TEST_T18_VISITOR_" + evt,
			"metadata":   map[string]any{"dedup_key": "TEST_T18_DK_" + evt},
		})
		w = f.do(t, "POST", "/v1/share-events", "", body, nil)
		t09ExpectOK(t, w, http.StatusAccepted, "上报归因事件 "+evt)
	}
	w = f.do(t, "GET", "/v1/distribution-tasks/"+task.ID+"/attribution", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "发布后查询归因")
	postAttr := t09Decode[t18AttributionResp](t, w, "发布后查询归因")
	if postAttr.TaskID != task.ID || postAttr.Available == nil || !*postAttr.Available ||
		t10DerefInt(postAttr.Views) != 1 || t10DerefInt(postAttr.Clicks) != 1 || t10DerefInt(postAttr.Bookings) != 1 || t10DerefInt(postAttr.GmvFen) != 0 {
		t.Fatalf("发布后归因统计异常: %+v", postAttr)
	}
	if postAttr.Note == nil || !strings.Contains(*postAttr.Note, "share_event") || postAttr.PublishURL == nil || *postAttr.PublishURL != published.PublishURLValue() {
		t.Errorf("归因说明/发布链接异常: %+v", postAttr)
	}

	// published → withdrawn。
	w = f.do(t, "POST", "/v1/distribution-tasks/"+task.ID+"/withdraw", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "撤回已发布任务")
	withdrawn := t09Decode[t18TaskResp](t, w, "撤回已发布任务")
	if withdrawn.Status != "withdrawn" || withdrawn.PublishResult["previous_status"] != "published" {
		t.Fatalf("撤回结果异常: %+v", withdrawn)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks/"+task.ID+"/withdraw", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复撤回任务")
}

func (t t18TaskResp) PublishURLValue() string {
	if t.PublishURL == nil {
		return ""
	}
	return *t.PublishURL
}

// TestT18RejectFailureRetryAndManualPublish 覆盖驳回重提、mock 失败重试/死信 failed、修复后重审批重试及微信人工发布。
func TestT18RejectFailureRetryAndManualPublish(t *testing.T) {
	e := t18Setup(t)
	f := e.f
	e.setFlag(t, featureflag.ChannelExternal, true)

	content := e.createContent(t, f.tokens["owner"], "TEST_T18_失败场景内容", "TEST_T18_正文")
	mockAcc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_T18_mock失败号", "external_account_id": "mock-fail-1",
		"access_token_ref": "vault://t18/mock-fail",
	})

	// 1) 驳回 → 编辑 → 重提 → 撤回。
	w := f.do(t, "POST", "/v1/distribution-tasks", f.tokens["owner"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": mockAcc.ID, "title": "TEST_T18_待驳回",
	}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建待驳回任务")
	rejectTask := t09Decode[t18TaskResp](t, w, "创建待驳回任务")
	_ = e.submitTask(t, f.tokens["owner"], rejectTask.ID)
	w = f.do(t, "POST", "/v1/admin/distribution-tasks/"+rejectTask.ID+"/reject", f.tokens["admin"], `{"resolution":"reject","note":"TEST_T18_内容不合规"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "驳回任务")
	rejected := t09Decode[t18TaskResp](t, w, "驳回任务")
	if rejected.Status != "rejected" || t10DerefStr(rejected.ApprovalStatus) != "rejected" || t10DerefStr(rejected.RejectReason) != "TEST_T18_内容不合规" {
		t.Fatalf("驳回结果异常: %+v", rejected)
	}
	w = f.do(t, "POST", "/v1/admin/distribution-tasks/"+rejectTask.ID+"/approve", f.tokens["admin"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回状态不能直接审批")
	w = f.do(t, "PATCH", "/v1/distribution-tasks/"+rejectTask.ID, f.tokens["owner"], `{"title":"TEST_T18_修改后标题"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "修改驳回任务")
	w = f.do(t, "POST", "/v1/distribution-tasks/"+rejectTask.ID+"/submit", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "驳回后重提")
	w = f.do(t, "POST", "/v1/distribution-tasks/"+rejectTask.ID+"/withdraw", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "撤回待审核任务")
	withdrawn := t09Decode[t18TaskResp](t, w, "撤回待审核任务")
	if withdrawn.Status != "withdrawn" || withdrawn.PublishResult["previous_status"] != "pending_review" {
		t.Fatalf("撤回待审核任务结果异常: %+v", withdrawn)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks/"+rejectTask.ID+"/submit", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已撤回任务不可再提交")

	// 2) mock [mock:fail] 瞬时失败：指数退避重试至 max_attempts=5 → 死信 → 任务 failed。
	failTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": mockAcc.ID, "title": "TEST_T18 [mock:fail] 会失败",
	})
	_ = e.submitTask(t, f.tokens["owner"], failTask.ID)
	ready := e.approveTask(t, failTask.ID, `{}`)
	if ready.Status != "ready" || ready.PublishResult["publish_mode"] != "auto" {
		t.Fatalf("失败用例审批异常: %+v", ready)
	}
	for i := 0; i < 5; i++ {
		res, err := e.runner.ProcessOutboxOnce(context.Background(), 20)
		if err != nil {
			t.Fatalf("第 %d 次 outbox 处理失败: %v", i+1, err)
		}
		if i < 4 {
			if res.Retried != 1 || res.Dead != 0 || res.Succeeded != 0 {
				t.Fatalf("第 %d 次应重试: %+v", i+1, res)
			}
			e.clk.Advance(worker.BackoffDelay(i + 1))
		} else if res.Dead != 1 {
			t.Fatalf("第 5 次应进入死信: %+v", res)
		}
	}
	failed := e.getTask(t, f.tokens["owner"], failTask.ID)
	if failed.Status != "failed" || failed.ErrorMessage == nil || !strings.Contains(*failed.ErrorMessage, adapter.MockFailMarker) {
		t.Fatalf("重试耗尽后任务异常: %+v", failed)
	}
	if t10DerefInt(failed.RetryCount) != 5 || failed.PublishResult["failed_reason"] == nil || failed.PublishResult["failed_at"] == nil {
		t.Errorf("失败任务 retry/result 异常: retry=%v result=%+v", failed.RetryCount, failed.PublishResult)
	}
	if got := t09QueryInt(t, f.gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'distribution_publish' AND aggregate_id = ? AND status = 'dead' AND attempts = 5", failTask.ID); got != 1 {
		t.Errorf("死信 outbox 记录异常: count=%d", got)
	}
	// failed → 重新提交/审批 → 修复后重试发布成功。
	w = f.do(t, "PATCH", "/v1/distribution-tasks/"+failTask.ID, f.tokens["owner"], `{"title":"TEST_T18_修复后标题"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "修复失败任务标题")
	_ = e.submitTask(t, f.tokens["owner"], failTask.ID)
	retried := e.approveTask(t, failTask.ID, `{}`)
	if retried.Status != "ready" {
		t.Fatalf("失败重提审批后状态异常: %+v", retried)
	}
	res, err := e.runner.ProcessOutboxOnce(context.Background(), 20)
	if err != nil || res.Succeeded != 1 {
		t.Fatalf("修复后发布失败: res=%+v err=%v", res, err)
	}
	fixed := e.getTask(t, f.tokens["owner"], failTask.ID)
	if fixed.Status != "published" || t10DerefStr(fixed.PublishRef) == "" || fixed.ErrorMessage != nil {
		t.Fatalf("修复后发布结果异常: %+v", fixed)
	}
	if fixed.ErrorMessage != nil {
		t.Errorf("发布成功后 error_message 应清空: %v", fixed.ErrorMessage)
	}

	// 3) wechat 无发布能力：审批生成人工发布素材，不写 outbox；manual-publish 回填结果。
	wxAcc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "wechat", "display_name": "TEST_T18_微信人工号", "external_account_id": "wx-1",
		"access_token_ref": "vault://t18/wechat-token",
	})
	wxTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": wxAcc.ID, "title": "TEST_T18_微信人工发布",
		"body": "TEST_T18_微信人工正文",
	})
	_ = e.submitTask(t, f.tokens["owner"], wxTask.ID)
	wxReady := e.approveTask(t, wxTask.ID, `{"resolution":"approve","note":"TEST_T18_微信人工"}`)
	if wxReady.Status != "ready" || wxReady.PublishResult["publish_mode"] != "manual" || wxReady.PublishResult["manual_required"] != true {
		t.Fatalf("微信审批应走人工模式: %+v", wxReady)
	}
	wxMaterial, _ := wxReady.PublishResult["material"].(map[string]any)
	if wxMaterial == nil || wxMaterial["channel"] != "wechat" || wxMaterial["title"] != "TEST_T18_微信人工发布" || wxMaterial["share_token"] == nil {
		t.Fatalf("微信人工素材异常: %+v", wxReady.PublishResult["material"])
	}
	if got := t09QueryInt(t, f.gdb, "SELECT COUNT(*) AS v FROM outbox_task WHERE task_type = 'distribution_publish' AND aggregate_id = ?", wxTask.ID); got != 0 {
		t.Errorf("人工模式不应写 outbox: count=%d", got)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks/"+wxTask.ID+"/manual-publish", f.tokens["owner"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "人工发布缺字段")
	w = f.do(t, "POST", "/v1/distribution-tasks/"+wxTask.ID+"/manual-publish", f.tokens["owner"], `{"publish_ref":"WX-1","publish_url":"not-a-url"}`, nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "人工发布 URL 非法")
	w = f.do(t, "POST", "/v1/distribution-tasks/"+wxTask.ID+"/manual-publish", f.tokens["owner"], t11JSON(map[string]any{
		"publish_ref": "WX-MANUAL-1", "publish_url": "https://wechat.example.com/note/1",
		"published_at": t09Fixed.Add(30 * time.Minute).Format(time.RFC3339), "result": map[string]any{"operator": "TEST_人工"},
	}), nil)
	t09ExpectOK(t, w, http.StatusOK, "人工发布回填")
	wxPublished := t09Decode[t18TaskResp](t, w, "人工发布回填")
	if wxPublished.Status != "published" || t10DerefStr(wxPublished.PublishRef) != "WX-MANUAL-1" ||
		t10DerefStr(wxPublished.PublishURL) != "https://wechat.example.com/note/1" ||
		wxPublished.PublishResult["publish_mode"] != "manual" || wxPublished.PublishResult["manual_required"] != false {
		t.Fatalf("人工发布结果异常: %+v", wxPublished)
	}
	if wxPublished.PublishedAt == nil || !wxPublished.PublishedAt.Equal(t09Fixed.Add(30*time.Minute)) {
		t.Errorf("人工发布 published_at 异常: %v", wxPublished.PublishedAt)
	}
	manual, _ := wxPublished.PublishResult["manual_publish"].(map[string]any)
	if manual == nil || manual["publish_ref"] != "WX-MANUAL-1" {
		t.Errorf("manual_publish 结果缺失: %+v", wxPublished.PublishResult)
	}
	w = f.do(t, "POST", "/v1/distribution-tasks/"+wxTask.ID+"/manual-publish", f.tokens["owner"], t11JSON(map[string]any{
		"publish_ref": "WX-MANUAL-2", "publish_url": "https://wechat.example.com/note/2",
	}), nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复人工发布")
	if got := f.countAudit(t, "distribution_task.manual_publish", ""); got != 1 {
		t.Errorf("distribution_task.manual_publish 审计数 = %d, want 1", got)
	}
}

// TestT18ExternalChannelPublishGateAndShareCardsDish 覆盖外部渠道开关对任务创建/提交/审批的拦截，以及通用分享卡 dish_id。
func TestT18ExternalChannelPublishGateAndShareCardsDish(t *testing.T) {
	e := t18Setup(t)
	f := e.f
	e.setFlag(t, featureflag.ChannelExternal, true)

	content := e.createContent(t, f.tokens["owner"], "TEST_T18_外部内容", "TEST_T18_外部正文")
	douyinAcc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "douyin", "display_name": "TEST_T18_抖音号", "access_token_ref": "vault://t18/douyin",
	})
	mockAcc := e.createAccount(t, "/v1/merchant/channel-accounts", f.tokens["owner"], map[string]any{
		"channel_code": "mock", "display_name": "TEST_T18_mock内部号", "access_token_ref": "vault://t18/mock-internal",
	})
	// 外部渠道开启时允许创建/提交。
	douyinTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": douyinAcc.ID, "title": "TEST_T18_抖音任务",
	})
	_ = e.submitTask(t, f.tokens["owner"], douyinTask.ID)

	// 关闭 channel.external：外部渠道创建/提交/审批全部 403 FEATURE_DISABLED；内部 mock 仍可继续。
	e.setFlag(t, featureflag.ChannelExternal, false)
	w := f.do(t, "POST", "/v1/distribution-tasks", f.tokens["owner"], t11JSON(map[string]any{
		"content_id": content.ID, "channel_account_id": douyinAcc.ID, "title": "TEST_T18_开关关闭创建",
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "外部渠道关闭后创建任务")
	w = f.do(t, "POST", "/v1/admin/distribution-tasks/"+douyinTask.ID+"/approve", f.tokens["admin"], `{}`, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "外部渠道关闭后审批任务")
	w = f.do(t, "GET", "/v1/distribution-tasks/"+douyinTask.ID, f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "外部渠道关闭后仍可查询任务")
	w = f.do(t, "POST", "/v1/distribution-tasks/"+douyinTask.ID+"/withdraw", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "外部渠道关闭后仍可撤回任务")

	// 内部 mock 不受 channel.external 关闭影响（创建/提交/审批/发布全链路）。
	mockTask := e.createTask(t, "/v1/distribution-tasks", f.tokens["owner"], map[string]any{
		"content_id": content.ID, "channel_account_id": mockAcc.ID, "title": "TEST_T18_内部分发",
	})
	_ = e.submitTask(t, f.tokens["owner"], mockTask.ID)
	mockReady := e.approveTask(t, mockTask.ID, `{}`)
	if mockReady.Status != "ready" {
		t.Fatalf("内部 mock 审批异常: %+v", mockReady)
	}
	if res, err := e.runner.ProcessOutboxOnce(context.Background(), 20); err != nil || res.Succeeded != 1 {
		t.Fatalf("内部 mock 发布失败: res=%+v err=%v", res, err)
	}
	if got := e.getTask(t, f.tokens["owner"], mockTask.ID); got.Status != "published" {
		t.Fatalf("内部 mock 发布状态异常: %+v", got)
	}

	// 通用分享卡入口 POST /v1/share-cards：支持 dish_id、校验归属/不存在/权限，并保留 token 解析。
	dish := t09CreateDishHTTP(t, f, f.tokens["owner"], "TEST_T18_分享菜品", 1800)
	w = f.do(t, "POST", "/v1/share-cards", f.tokens["owner"], t11JSON(map[string]any{
		"merchant_id": f.merchantID, "dish_id": dish.ID, "channel": "wechat",
	}), nil)
	t09ExpectOK(t, w, http.StatusCreated, "通用分享卡入口生成菜品分享卡")
	card := t09Decode[t18ShareCardResp](t, w, "通用分享卡入口生成菜品分享卡")
	if card.Token == "" || card.MerchantID != f.merchantID || t10DerefStr(card.DishID) != dish.ID || card.LandingURL != t11PublicBase+"/share/"+card.Token {
		t.Fatalf("菜品分享卡响应异常: %+v", card)
	}
	w = f.do(t, "POST", "/v1/share-cards/"+card.Token+"/resolve", "", "", nil)
	t09ExpectOK(t, w, http.StatusOK, "解析菜品分享卡")
	resolve := t09Decode[t11ShareResolveResp](t, w, "解析菜品分享卡")
	if !resolve.Valid || resolve.Attribution["dish_id"] != dish.ID || resolve.Attribution["merchant_id"] != f.merchantID || resolve.Attribution["source"] != "share_card" {
		t.Fatalf("菜品分享卡解析异常: %+v", resolve)
	}
	w = f.do(t, "POST", "/v1/share-cards", f.tokens["owner"], t11JSON(map[string]any{
		"merchant_id": f.merchantID, "dish_id": t09ID(777),
	}), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "分享卡菜品不存在")
	w = f.do(t, "POST", "/v1/share-cards", f.tokens["staff"], t11JSON(map[string]any{
		"merchant_id": f.merchantID, "dish_id": dish.ID,
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "无内容权限员工不能生成分享卡")
	w = f.do(t, "POST", "/v1/share-cards", f.tokens["customer"], t11JSON(map[string]any{
		"merchant_id": f.merchantID, "dish_id": dish.ID,
	}), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客不能生成分享卡")
	if got := f.countAudit(t, "share_card.create", ""); got != 1 {
		t.Errorf("share_card.create 审计数 = %d, want 1", got)
	}
}

type t18ShareCardResp struct {
	Token      string    `json:"token"`
	ExpiresAt  time.Time `json:"expires_at"`
	ImageURL   *string   `json:"image_url"`
	LandingURL string    `json:"landing_url"`
	MerchantID string    `json:"merchant_id"`
	DishID     *string   `json:"dish_id"`
}
