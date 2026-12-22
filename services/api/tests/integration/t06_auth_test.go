package integration

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	channel "github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/adapters/wechat"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel/loginadapter/builtin"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
)

const (
	t06Password = "TestPass!234"
	t06WxAppID  = "wx-app-1"
	t06WxSecret = "wx-secret-1"
)

// t06Clock 是可推进的测试时钟（线程安全），同时满足 clock.Clock 与 func() time.Time。
type t06Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *t06Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t.UTC()
}

func (c *t06Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// t06Env 聚合一组 T06 集成测试依赖：种子夹具、可控时钟、数据库与访问日志缓冲。
type t06Env struct {
	f     *t05Fixture
	clk   *t06Clock
	gdb   *gorm.DB
	logs  *bytes.Buffer
	ipSeq int
}

// t06SeedPassword 为指定用户插入 password 身份（bcrypt cost 12，与 seed 口径一致）。
func t06SeedPassword(t *testing.T, gdb *gorm.DB, userID, username, password string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		t.Fatalf("生成 bcrypt 凭据失败: %v", err)
	}
	cred := fmt.Sprintf(`{"algo":"bcrypt","cost":12,"password_hash":%q}`, string(hash))
	now := time.Now().UTC()
	mustExec(t, gdb,
		`INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, union_id, credential_json, created_at, updated_at) VALUES (?, ?, 'password', '', ?, NULL, ?, ?, ?)`,
		ouNewID(t, gdb), userID, username, cred, now, now)
}

// t06BuildRouter 以可控时钟与可注入渠道注册表装配完整路由（认证、授权、功能开关、白名单、审计中间件齐全）。
func t06BuildRouter(t *testing.T, gdb *gorm.DB, clk *t06Clock, reg *channel.Registry, logw io.Writer) http.Handler {
	t.Helper()
	if reg == nil {
		reg = builtin.NewDefaultRegistry(builtin.WeChatConfig{})
	}
	if logw == nil {
		logw = io.Discard
	}
	resolver := app.NewSessionResolver(gdb)
	resolver.SetClock(clk.Now)
	flags := featureflag.NewResolver(gdb, nil)
	checker := pilot.NewChecker(gdb, flags)
	checker.SetClock(clk.Now)
	authzr := authz.NewDBAuthorizer(gdb)
	authzr.SetClock(clk.Now)
	logger := slog.New(slog.NewJSONHandler(logw, &slog.HandlerOptions{Level: slog.LevelInfo}))
	return httpapi.NewRouter(httpapi.Deps{
		DB:     gdb,
		Logger: logger,
		Server: app.NewServer(app.ServerDeps{DB: gdb, Clock: clk, ChannelRegistry: reg}),
		Auth:   resolver,
		// 授权器/开关/白名单均使用同一可控时钟。
		Authorizer:   authzr,
		FeatureFlags: flags,
		Pilot:        checker,
		Audit:        gdb,
	})
}

// t06Setup 重置 schema、写入 T05 夹具（8 个用户与 token、角色授权、商户等）并用可控时钟装配路由。
func t06Setup(t *testing.T, reg *channel.Registry) *t06Env {
	t.Helper()
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	clk := &t06Clock{t: now}
	f := t05Seed(t, gdb, now)
	logs := &bytes.Buffer{}
	f.router = t06BuildRouter(t, gdb, clk, reg, logs)
	return &t06Env{f: f, clk: clk, gdb: gdb, logs: logs}
}

// t06WeChatRegistry 构造带 code2session 桩服务的微信适配器注册表。
func t06WeChatRegistry(t *testing.T) *channel.Registry {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("secret") != t06WxSecret || q.Get("appid") != t06WxAppID || q.Get("grant_type") != "authorization_code" {
			http.Error(w, "bad request params", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch q.Get("js_code") {
		case "c1":
			_, _ = w.Write([]byte(`{"openid":"openid-1","unionid":"union-1","session_key":"sk-1"}`))
		case "c2":
			_, _ = w.Write([]byte(`{"openid":"openid-2"}`))
		case "c3":
			_, _ = w.Write([]byte(`{"openid":"openid-3"}`))
		case "bad":
			_, _ = w.Write([]byte(`{"errcode":40029,"errmsg":"invalid code"}`))
		case "err500":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "garbage":
			_, _ = w.Write([]byte(`not-json`))
		default:
			_, _ = w.Write([]byte(`{"errcode":40029,"errmsg":"invalid code"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return builtin.NewRegistryWithWeChat(wechat.Config{
		AppID:           t06WxAppID,
		AppSecret:       t06WxSecret,
		Code2SessionURL: srv.URL,
		HTTPClient:      srv.Client(),
	})
}

// freshIP 返回本测试内未使用过的客户端 IP，避免跨用例触发单 IP 登录限流。
func (e *t06Env) freshIP() string {
	e.ipSeq++
	return fmt.Sprintf("10.77.%d.%d", e.ipSeq/200, e.ipSeq%200+1)
}

// login 以指定客户端 IP 调用公开登录接口。
func (e *t06Env) login(t *testing.T, ip string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("编码登录请求失败: %v", err)
	}
	var headers map[string]string
	if ip != "" {
		headers = map[string]string{"X-Forwarded-For": ip}
	}
	return e.f.do(t, "POST", "/v1/auth/login", "", string(raw), headers)
}

// loginOK 登录并断言 200，返回明文令牌与响应 JSON。
func (e *t06Env) loginOK(t *testing.T, body map[string]any) (string, map[string]any) {
	t.Helper()
	return e.loginOKFromIP(t, e.freshIP(), body)
}

func (e *t06Env) loginOKFromIP(t *testing.T, ip string, body map[string]any) (string, map[string]any) {
	t.Helper()
	w := e.login(t, ip, body)
	if w.Code != http.StatusOK {
		t.Fatalf("登录应成功，实际 status=%d body=%s", w.Code, w.Body.String())
	}
	m := t06DecodeMap(t, w)
	token, _ := m["access_token"].(string)
	if token == "" {
		t.Fatalf("登录响应缺少 access_token: %s", w.Body.String())
	}
	return token, m
}

func t06PasswordBody(username, password string) map[string]any {
	return map[string]any{"provider": "password", "username": username, "password": password}
}

func t06DecodeMap(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("解析 JSON 响应失败: %v body=%s", err, w.Body.String())
	}
	return m
}

// t06Err 解析统一错误体，返回 code、message 与 details。
func t06Err(t *testing.T, w *httptest.ResponseRecorder) (code, message string, details map[string]any) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误响应失败: %v body=%s", err, w.Body.String())
	}
	return body.Error.Code, body.Error.Message, body.Error.Details
}

func t06ExpectStatus(t *testing.T, w *httptest.ResponseRecorder, want int, label string) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("%s: status=%d, want %d, body=%s", label, w.Code, want, w.Body.String())
	}
}

func t06ExpectErr(t *testing.T, w *httptest.ResponseRecorder, status int, code, label string) (message string, details map[string]any) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("%s: status=%d, want %d, body=%s", label, w.Code, status, w.Body.String())
	}
	gotCode, gotMsg, gotDetails := t06Err(t, w)
	if gotCode != code {
		t.Fatalf("%s: error.code=%q, want %q, body=%s", label, gotCode, code, w.Body.String())
	}
	return gotMsg, gotDetails
}

func t06Strings(t *testing.T, v any) []string {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		if ss, ok2 := v.([]string); ok2 {
			return ss
		}
		t.Fatalf("期望字符串数组，实际 %T (%v)", v, v)
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		s, ok := it.(string)
		if !ok {
			t.Fatalf("数组元素非字符串: %T (%v)", it, it)
		}
		out = append(out, s)
	}
	return out
}

func t06HasString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func t06SortedCopy(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func t06StringsEqual(t *testing.T, got, want []string, label string) {
	t.Helper()
	g, w := t06SortedCopy(got), t06SortedCopy(want)
	if strings.Join(g, ",") != strings.Join(w, ",") {
		t.Errorf("%s: got=%v, want=%v", label, got, want)
	}
}

// t06ParseTime 解析响应中的 RFC3339 时间。
func t06ParseTime(t *testing.T, v any, label string) time.Time {
	t.Helper()
	s, ok := v.(string)
	if !ok || s == "" {
		t.Fatalf("%s: 缺少时间字符串 (%v)", label, v)
	}
	tm, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("%s: 解析时间 %q 失败: %v", label, s, err)
	}
	return tm.UTC()
}

// t06SessionRow 是 auth_session 的只读投影。
type t06SessionRow struct {
	ID         string     `gorm:"column:id;primaryKey"`
	UserID     string     `gorm:"column:user_id"`
	TokenHash  string     `gorm:"column:token_hash"`
	ClientType string     `gorm:"column:client_type"`
	ExpiresAt  time.Time  `gorm:"column:expires_at"`
	RevokedAt  *time.Time `gorm:"column:revoked_at"`
	LastSeenAt *time.Time `gorm:"column:last_seen_at"`
}

func (t06SessionRow) TableName() string { return "auth_session" }

func t06GetSessionByHash(t *testing.T, gdb *gorm.DB, hash string) *t06SessionRow {
	t.Helper()
	var row t06SessionRow
	if err := gdb.Where("token_hash = ?", hash).Take(&row).Error; err != nil {
		t.Fatalf("查询 auth_session 失败 (hash=%s): %v", hash, err)
	}
	return &row
}

func t06CountTokensMatching(t *testing.T, gdb *gorm.DB, rawToken string) int64 {
	t.Helper()
	var n int64
	if err := gdb.Model(&t06SessionRow{}).Where("token_hash = ?", rawToken).Count(&n).Error; err != nil {
		t.Fatalf("统计 token 明文失败: %v", err)
	}
	return n
}

// t06IsHex64 判断字符串是否为 64 位小写十六进制（256bit 令牌十六进制表示）。
func t06IsHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

// TestT06IntegrationPasswordLoginSession 覆盖密码登录、会话签发/校验/吊销、响应契约与审计。
func TestT06IntegrationPasswordLoginSession(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb, clk := e.f, e.gdb, e.clk
	t06SeedPassword(t, gdb, f.adminID, "admin_t06", t06Password)
	t06SeedPassword(t, gdb, f.ownerID, "owner_t06", t06Password)
	t06SeedPassword(t, gdb, f.custID, "cust_t06", t06Password)
	mustExec(t, gdb, `UPDATE user SET phone = ? WHERE id = ?`, "13912345678", f.custID)

	// ---- 管理员登录 ----
	raw, _ := json.Marshal(t06PasswordBody("admin_t06", t06Password))
	w := f.do(t, "POST", "/v1/auth/login", "", string(raw), map[string]string{
		"X-Forwarded-For": "10.0.0.1",
		"X-Request-Id":    "REQ-T06-LOGIN-1",
	})
	t06ExpectStatus(t, w, http.StatusOK, "管理员密码登录")
	body := t06DecodeMap(t, w)
	adminToken, _ := body["access_token"].(string)
	if !t06IsHex64(adminToken) {
		t.Fatalf("access_token 应为 64 位小写十六进制，实际 %q", adminToken)
	}
	if _, exists := body["permissions"]; exists {
		t.Errorf("登录响应不应包含 permissions 字段: %s", w.Body.String())
	}
	mc, present := body["merchant_context"]
	if !present || mc != nil {
		t.Errorf("管理员 merchant_context 应为显式 null，实际 present=%v value=%v", present, mc)
	}
	adminRoles := t06Strings(t, body["roles"])
	t06StringsEqual(t, adminRoles, []string{"platform_admin", "customer"}, "管理员 roles")
	userMap, _ := body["user"].(map[string]any)
	if userMap["id"] != f.adminID || userMap["status"] != "active" {
		t.Errorf("管理员 user 摘要异常: %v", userMap)
	}
	expiresAt := t06ParseTime(t, body["expires_at"], "expires_at")
	if !expiresAt.Equal(clk.Now().Add(30 * 24 * time.Hour)) {
		t.Errorf("expires_at=%s, want %s", expiresAt, clk.Now().Add(30*24*time.Hour))
	}

	// token 明文绝不落库：DB 仅存 SHA-256 摘要。
	hash := app.HashToken(adminToken)
	sess := t06GetSessionByHash(t, gdb, hash)
	if sess.UserID != f.adminID || sess.ClientType != "admin" {
		t.Errorf("auth_session 行异常: %+v", sess)
	}
	if !sess.ExpiresAt.Equal(expiresAt) {
		t.Errorf("auth_session.expires_at=%s, want %s", sess.ExpiresAt, expiresAt)
	}
	if sess.RevokedAt != nil {
		t.Errorf("新签发会话不应已吊销: %v", sess.RevokedAt)
	}
	if sess.LastSeenAt == nil || !sess.LastSeenAt.Equal(clk.Now()) {
		t.Errorf("auth_session.last_seen_at=%v, want %s", sess.LastSeenAt, clk.Now())
	}
	if n := t06CountTokensMatching(t, gdb, adminToken); n != 0 {
		t.Errorf("auth_session.token_hash 不应存储令牌明文，命中 %d 行", n)
	}
	if n := countRows(t, gdb, "auth_session", "token_hash = ?", adminToken); n != 0 {
		t.Errorf("auth_session 不应出现明文 token，命中 %d 行", n)
	}

	// 审计 auth.login：含 provider/client_type/session_id/request_id/ip，不含令牌明文。
	ev := f.findAudit(t, "action = ? AND actor_id = ?", "auth.login", f.adminID)
	if t05Str(ev.ActorRole) != "platform_admin" || t05Str(ev.TargetType) != "user" || t05Str(ev.TargetID) != f.adminID {
		t.Errorf("auth.login 主体/目标异常: role=%q target=%q/%q", t05Str(ev.ActorRole), t05Str(ev.TargetType), t05Str(ev.TargetID))
	}
	if t05Str(ev.RequestID) != "REQ-T06-LOGIN-1" || t05Str(ev.IP) != "10.0.0.1" {
		t.Errorf("auth.login request_id/ip 异常: %q/%q", t05Str(ev.RequestID), t05Str(ev.IP))
	}
	after := t05DecodeAuditAfter(t, ev)
	if after["provider"] != "password" || after["client_type"] != "admin" || after["session_id"] != sess.ID {
		t.Errorf("auth.login after 异常: %v", after)
	}
	if strings.Contains(string(ev.AfterJSON), adminToken) {
		t.Errorf("auth.login 审计不得包含令牌明文")
	}
	if n := countRows(t, gdb, "audit_log", "target_id = ? AND action = ?", "POST /v1/auth/login", "http.post"); n != 0 {
		t.Errorf("公开登录接口不应写 http.post 审计，实际 %d 条", n)
	}

	// ---- /v1/auth/me 与登出 ----
	wMe := f.do(t, "GET", "/v1/auth/me", adminToken, "", nil)
	t06ExpectStatus(t, wMe, http.StatusOK, "管理员 /v1/auth/me")
	me := t06DecodeMap(t, wMe)
	if u, _ := me["user"].(map[string]any); u["id"] != f.adminID {
		t.Errorf("/me user.id=%v, want %s", u["id"], f.adminID)
	}
	t06StringsEqual(t, t06Strings(t, me["roles"]), []string{"platform_admin", "customer"}, "/me 管理员 roles")
	if _, exists := me["permissions"]; exists {
		t.Errorf("管理员无权限点，/me 不应包含 permissions: %s", wMe.Body.String())
	}
	if mc, ok := me["merchant_context"]; !ok || mc != nil {
		t.Errorf("/me 管理员 merchant_context 应为 null: ok=%v value=%v", ok, mc)
	}

	wLogout := f.do(t, "POST", "/v1/auth/logout", adminToken, "", nil)
	t06ExpectStatus(t, wLogout, http.StatusNoContent, "登出")
	if wLogout.Body.Len() != 0 {
		t.Errorf("登出应返回空响应体，实际 %q", wLogout.Body.String())
	}
	revoked := t06GetSessionByHash(t, gdb, hash)
	if revoked.RevokedAt == nil || !revoked.RevokedAt.Equal(clk.Now()) {
		t.Errorf("登出后 revoked_at 应为当前时间，实际 %v", revoked.RevokedAt)
	}
	wMe2 := f.do(t, "GET", "/v1/auth/me", adminToken, "", nil)
	t06ExpectErr(t, wMe2, http.StatusUnauthorized, "UNAUTHENTICATED", "登出后 /me")
	if _, _, details := t06Err(t, wMe2); details != nil {
		t.Errorf("401 不应携带 details: %v", details)
	}

	// ---- 认证中间件边界 ----
	wNoTok := f.do(t, "GET", "/v1/auth/me", "", "", nil)
	t06ExpectErr(t, wNoTok, http.StatusUnauthorized, "UNAUTHENTICATED", "无令牌访问 /me")
	wBasic := f.do(t, "GET", "/v1/auth/me", "", "", map[string]string{"Authorization": "Basic xyz"})
	t06ExpectErr(t, wBasic, http.StatusUnauthorized, "UNAUTHENTICATED", "非 Bearer 方案")
	wBadBearer := f.do(t, "GET", "/v1/auth/me", "", "", map[string]string{"Authorization": "Bearer"})
	t06ExpectErr(t, wBadBearer, http.StatusUnauthorized, "UNAUTHENTICATED", "空 Bearer 令牌")
	wUnknown := f.do(t, "GET", "/v1/auth/me", "TEST_T06_UNKNOWN_TOKEN", "", nil)
	msg, _ := t06ExpectErr(t, wUnknown, http.StatusUnauthorized, "UNAUTHENTICATED", "未知令牌")
	if msg != "令牌无效或已过期" {
		t.Errorf("未知令牌 message=%q", msg)
	}

	// ---- 商户老板登录：角色、商户上下文与权限点 ----
	ownerToken, ownerBody := e.loginOK(t, t06PasswordBody("owner_t06", t06Password))
	t06StringsEqual(t, t06Strings(t, ownerBody["roles"]), []string{"merchant_owner", "customer"}, "老板 roles")
	omc, ok := ownerBody["merchant_context"].(map[string]any)
	if !ok {
		t.Fatalf("老板 merchant_context 应为对象: %v", ownerBody["merchant_context"])
	}
	if omc["merchant_id"] != f.merchantID || omc["merchant_name"] != "TEST_商户一" || omc["role"] != "merchant_owner" {
		t.Errorf("老板 merchant_context 异常: %v", omc)
	}
	ownerPerms := []string{"session.edit", "trade.redeem", "content.publish"}
	t06StringsEqual(t, t06Strings(t, omc["permissions"]), ownerPerms, "merchant_context.permissions")
	ownerSess := t06GetSessionByHash(t, gdb, app.HashToken(ownerToken))
	if ownerSess.ClientType != "merchant" {
		t.Errorf("老板 client_type=%q, want merchant", ownerSess.ClientType)
	}
	wOwnerMe := f.do(t, "GET", "/v1/auth/me", ownerToken, "", nil)
	t06ExpectStatus(t, wOwnerMe, http.StatusOK, "老板 /me")
	ownerMe := t06DecodeMap(t, wOwnerMe)
	t06StringsEqual(t, t06Strings(t, ownerMe["permissions"]), ownerPerms, "/me 老板 permissions")

	// ---- 顾客登录：仅 customer 角色、无商户上下文、手机号脱敏 ----
	custToken, custBody := e.loginOK(t, t06PasswordBody("cust_t06", t06Password))
	t06StringsEqual(t, t06Strings(t, custBody["roles"]), []string{"customer"}, "顾客 roles")
	if cmc, ok := custBody["merchant_context"]; !ok || cmc != nil {
		t.Errorf("顾客 merchant_context 应为 null: ok=%v value=%v", ok, cmc)
	}
	custUser, _ := custBody["user"].(map[string]any)
	if custUser["phone_masked"] != "139****678" {
		t.Errorf("顾客 phone_masked=%v, want 139****678", custUser["phone_masked"])
	}
	if strings.Contains(custBody["user"].(map[string]any)["phone_masked"].(string), "13912345678") {
		t.Errorf("顾客手机号未脱敏")
	}
	custSess := t06GetSessionByHash(t, gdb, app.HashToken(custToken))
	if custSess.ClientType != "customer" {
		t.Errorf("顾客 client_type=%q, want customer", custSess.ClientType)
	}

	// 错误密码 / 不存在账号均返回同一错误（不泄露账号是否存在）。
	wWrong := e.login(t, e.freshIP(), t06PasswordBody("cust_t06", "WrongPass!"))
	if msg, _ := t06ExpectErr(t, wWrong, http.StatusUnauthorized, "UNAUTHENTICATED", "错误密码登录"); msg != "账号或密码错误" {
		t.Errorf("错误密码 message=%q", msg)
	}
	wNoUser := e.login(t, e.freshIP(), t06PasswordBody("no_such_user_t06", t06Password))
	if msg, _ := t06ExpectErr(t, wNoUser, http.StatusUnauthorized, "UNAUTHENTICATED", "不存在账号登录"); msg != "账号或密码错误" {
		t.Errorf("不存在账号 message=%q", msg)
	}
	wMissing := e.login(t, e.freshIP(), map[string]any{"provider": "password", "username": "cust_t06"})
	if msg, _ := t06ExpectErr(t, wMissing, http.StatusBadRequest, "VALIDATION_FAILED", "缺少密码"); msg != "账号和密码不能为空" {
		t.Errorf("缺少密码 message=%q", msg)
	}
}

// TestT06IntegrationMockLoginIdempotent 覆盖 mock 登录：首次建用户、重复登录复用、不同 code/app_id 各自独立。
func TestT06IntegrationMockLoginIdempotent(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb := e.f, e.gdb

	token1, body1 := e.loginOK(t, map[string]any{"provider": "mock", "code": "mock-code-1"})
	user1, _ := body1["user"].(map[string]any)
	user1ID, _ := user1["id"].(string)
	if user1ID == "" {
		t.Fatalf("mock 登录响应缺少 user.id: %v", body1)
	}
	t06StringsEqual(t, t06Strings(t, body1["roles"]), []string{"customer"}, "mock 用户 roles")
	if mc, ok := body1["merchant_context"]; !ok || mc != nil {
		t.Errorf("mock 用户 merchant_context 应为 null")
	}

	// 首次登录创建的 user + user_identity。
	var identity struct {
		ID              string
		UserID          string
		Provider        string
		AppID           string
		ExternalSubject string
		UnionID         *string
	}
	if err := gdb.Raw(`SELECT id, user_id, provider, app_id, external_subject, union_id FROM user_identity WHERE user_id = ?`, user1ID).Scan(&identity).Error; err != nil {
		t.Fatalf("查询 mock 身份失败: %v", err)
	}
	if identity.Provider != "mock" || identity.AppID != "" || !strings.HasPrefix(identity.ExternalSubject, "mock_") || len(identity.ExternalSubject) != 29 {
		t.Errorf("mock user_identity 异常: %+v", identity)
	}
	var urow struct {
		Status      string
		DisplayName *string
	}
	if err := gdb.Raw(`SELECT status, display_name FROM user WHERE id = ?`, user1ID).Scan(&urow).Error; err != nil {
		t.Fatalf("查询 mock 用户失败: %v", err)
	}
	if urow.Status != "active" || t05Str(urow.DisplayName) != "Mock 用户" {
		t.Errorf("mock 用户行异常: %+v", urow)
	}
	// auth.register 审计：仅首次建用户写一次，不含 PII。
	reg := f.findAudit(t, "action = ? AND actor_id = ?", "auth.register", user1ID)
	if t05Str(reg.ActorRole) != "customer" || t05Str(reg.TargetType) != "user" || t05Str(reg.TargetID) != user1ID {
		t.Errorf("auth.register 主体/目标异常: role=%q target=%q/%q", t05Str(reg.ActorRole), t05Str(reg.TargetType), t05Str(reg.TargetID))
	}
	if reg.ScopeType != nil || reg.ScopeID != nil || reg.RequestID != nil || reg.IP != nil {
		t.Errorf("auth.register 不应带 scope/request_id/ip: scope=%v/%v req=%v ip=%v", reg.ScopeType, reg.ScopeID, reg.RequestID, reg.IP)
	}
	regAfter := t05DecodeAuditAfter(t, reg)
	if regAfter["provider"] != "mock" || regAfter["identity_id"] != identity.ID || regAfter["created_by_login"] != true {
		t.Errorf("auth.register after 异常: %v", regAfter)
	}
	if strings.Contains(string(reg.AfterJSON), identity.ExternalSubject) {
		t.Errorf("auth.register 审计不应包含 external_subject 明文")
	}
	loginAudit := f.findAudit(t, "action = ? AND actor_id = ?", "auth.login", user1ID)
	la := t05DecodeAuditAfter(t, loginAudit)
	if la["provider"] != "mock" || la["client_type"] != "customer" || t05Str(loginAudit.ActorRole) != "customer" {
		t.Errorf("auth.login after 异常: %v", la)
	}

	// 重复登录同一 (provider, app_id, external_subject) → 复用同一用户，不重复建用户。
	token2, body2 := e.loginOK(t, map[string]any{"provider": "mock", "code": "mock-code-1"})
	if u2, _ := body2["user"].(map[string]any); u2["id"] != user1ID {
		t.Errorf("重复 mock 登录应复用用户 %s，实际 %v", user1ID, u2["id"])
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'mock' AND external_subject = ?", identity.ExternalSubject); n != 1 {
		t.Errorf("同一 external_subject 应只有 1 条身份，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.register", user1ID); n != 1 {
		t.Errorf("重复登录不应重复写 auth.register，实际 %d 条", n)
	}
	if n := f.countAudit(t, "auth.login", user1ID); n != 2 {
		t.Errorf("两次登录应写 2 条 auth.login，实际 %d", n)
	}
	if token2 == token1 {
		t.Errorf("每次登录应签发新的随机令牌")
	}
	// 两个令牌均有效（多端会话）。
	for i, tok := range []string{token1, token2} {
		if w := f.do(t, "GET", "/v1/auth/me", tok, "", nil); w.Code != http.StatusOK {
			t.Errorf("mock 会话 %d /me status=%d body=%s", i, w.Code, w.Body.String())
		}
	}

	// 不同 code → 不同 external_subject → 独立新用户。
	_, body3 := e.loginOK(t, map[string]any{"provider": "mock", "code": "mock-code-2"})
	user3, _ := body3["user"].(map[string]any)
	if user3["id"] == user1ID {
		t.Errorf("不同 code 的 mock 登录不应复用同一用户")
	}
	// 相同 code + 不同 app_id → 不同 external_subject（app_id 参与身份键）。
	_, body4 := e.loginOK(t, map[string]any{"provider": "mock", "app_id": "app-a", "code": "mock-code-1"})
	user4, _ := body4["user"].(map[string]any)
	if user4["id"] == user1ID || user4["id"] == user3["id"] {
		t.Errorf("不同 app_id 的 mock 登录应创建独立用户，实际 %v", user4["id"])
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'mock'"); n != 3 {
		t.Errorf("三次独立 mock 登录应有 3 条 mock 身份，实际 %d", n)
	}

	// 参数校验。
	wEmpty := e.login(t, e.freshIP(), map[string]any{"provider": "mock"})
	if msg, _ := t06ExpectErr(t, wEmpty, http.StatusBadRequest, "VALIDATION_FAILED", "mock 缺 code"); msg != "授权码不能为空" {
		t.Errorf("mock 缺 code message=%q", msg)
	}
	wBlank := e.login(t, e.freshIP(), map[string]any{"provider": "mock", "code": "   "})
	if msg, _ := t06ExpectErr(t, wBlank, http.StatusBadRequest, "VALIDATION_FAILED", "mock 空白 code"); msg != "授权码不能为空" {
		t.Errorf("mock 空白 code message=%q", msg)
	}
	wNoProvider := e.login(t, e.freshIP(), map[string]any{"code": "mock-code-1"})
	if msg, _ := t06ExpectErr(t, wNoProvider, http.StatusBadRequest, "VALIDATION_FAILED", "缺 provider"); msg != "provider 不能为空" {
		t.Errorf("缺 provider message=%q", msg)
	}
}

// TestT06IntegrationWeChatLogin 覆盖微信小程序登录（真实 HTTP 桩）、别名、缺配置与 flag 门控。
func TestT06IntegrationWeChatLogin(t *testing.T) {
	reg := t06WeChatRegistry(t)
	e := t06Setup(t, reg)
	f, gdb, clk := e.f, e.gdb, e.clk

	// ---- 正常登录（首次建用户） ----
	wxBody := map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"}
	raw, _ := json.Marshal(wxBody)
	w := f.do(t, "POST", "/v1/auth/login", "", string(raw), map[string]string{
		"X-Forwarded-For": e.freshIP(),
		"X-Request-Id":    "REQ-T06-WX-1",
	})
	t06ExpectStatus(t, w, http.StatusOK, "微信小程序登录")
	if strings.Contains(w.Body.String(), "openid-1") || strings.Contains(w.Body.String(), t06WxSecret) || strings.Contains(w.Body.String(), "sk-1") {
		t.Errorf("登录响应泄露微信敏感字段: %s", w.Body.String())
	}
	body := t06DecodeMap(t, w)
	user1, _ := body["user"].(map[string]any)
	user1ID, _ := user1["id"].(string)
	if user1ID == "" {
		t.Fatalf("微信登录响应缺少 user.id: %v", body)
	}
	t06StringsEqual(t, t06Strings(t, body["roles"]), []string{"customer"}, "微信用户 roles")
	token1, _ := body["access_token"].(string)
	if !t06IsHex64(token1) {
		t.Errorf("微信登录 token 非法: %q", token1)
	}
	var wxIdent struct {
		ID              string
		UserID          string
		Provider        string
		AppID           string
		ExternalSubject string
		UnionID         *string
	}
	if err := gdb.Raw(`SELECT id, user_id, provider, app_id, external_subject, union_id FROM user_identity WHERE user_id = ?`, user1ID).Scan(&wxIdent).Error; err != nil {
		t.Fatalf("查询微信身份失败: %v", err)
	}
	if wxIdent.Provider != "wechat_miniapp" || wxIdent.AppID != t06WxAppID || wxIdent.ExternalSubject != "openid-1" || t05Str(wxIdent.UnionID) != "union-1" {
		t.Errorf("微信 user_identity 异常: %+v", wxIdent)
	}
	loginEv := f.findAudit(t, "action = ? AND actor_id = ?", "auth.login", user1ID)
	if t05Str(loginEv.RequestID) != "REQ-T06-WX-1" {
		t.Errorf("微信登录审计 request_id=%q", t05Str(loginEv.RequestID))
	}
	if la := t05DecodeAuditAfter(t, loginEv); la["provider"] != "wechat_miniapp" || la["client_type"] != "customer" {
		t.Errorf("微信登录 after 异常: %v", la)
	}
	regEv := f.findAudit(t, "action = ? AND actor_id = ?", "auth.register", user1ID)
	if ra := t05DecodeAuditAfter(t, regEv); ra["provider"] != "wechat_miniapp" || ra["identity_id"] != wxIdent.ID {
		t.Errorf("微信注册 after 异常: %v", ra)
	}
	// 审计绝不包含 openid/unionid/secret/code 明文。
	for _, needle := range []string{"openid-1", "union-1", "sk-1", t06WxSecret} {
		if strings.Contains(string(loginEv.AfterJSON)+string(loginEv.BeforeJSON), needle) ||
			strings.Contains(string(regEv.AfterJSON)+string(regEv.BeforeJSON), needle) {
			t.Errorf("微信登录审计泄露 %q", needle)
		}
	}

	// 架构 §3.1 别名 wechat_mini → 归一为 wechat_miniapp，复用同一身份与用户。
	_, aliasBody := e.loginOK(t, map[string]any{"provider": "wechat_mini", "app_id": t06WxAppID, "code": "c1"})
	if u, _ := aliasBody["user"].(map[string]any); u["id"] != user1ID {
		t.Errorf("wechat_mini 别名应复用用户 %s，实际 %v", user1ID, u["id"])
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'wechat_miniapp' AND external_subject = 'openid-1'"); n != 1 {
		t.Errorf("wechat_mini 别名不应新建身份，实际 %d 条", n)
	}
	aliasEv := f.findAudit(t, "action = ? AND actor_id = ?", "auth.login", user1ID)
	if la := t05DecodeAuditAfter(t, aliasEv); la["provider"] != "wechat_miniapp" {
		t.Errorf("wechat_mini 别名审计 provider 应归一为 wechat_miniapp，实际 %v", la["provider"])
	}
	if n := f.countAudit(t, "auth.register", user1ID); n != 1 {
		t.Errorf("wechat_mini 别名登录不应重复注册，auth.register=%d", n)
	}

	// 无 unionid 的返回也正常。
	_, body2 := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2"})
	user2, _ := body2["user"].(map[string]any)
	if user2["id"] == user1ID {
		t.Errorf("不同 openid 应创建独立用户")
	}
	var union2 *string
	if err := gdb.Raw(`SELECT union_id FROM user_identity WHERE external_subject = 'openid-2' AND provider = 'wechat_miniapp'`).Scan(&union2).Error; err != nil {
		t.Fatalf("查询 openid-2 身份失败: %v", err)
	}
	if union2 != nil {
		t.Errorf("无 unionid 时应存储 NULL，实际 %q", *union2)
	}

	// ---- 参数校验 ----
	wNoCode := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID})
	if msg, _ := t06ExpectErr(t, wNoCode, http.StatusBadRequest, "VALIDATION_FAILED", "微信缺 code"); msg != "微信登录参数不完整" {
		t.Errorf("微信缺 code message=%q", msg)
	}
	wNoApp := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "code": "c1"})
	if msg, _ := t06ExpectErr(t, wNoApp, http.StatusBadRequest, "VALIDATION_FAILED", "微信缺 app_id"); msg != "微信登录参数不完整" {
		t.Errorf("微信缺 app_id message=%q", msg)
	}
	wMismatch := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": "wx-other", "code": "c1"})
	if msg, details := t06ExpectErr(t, wMismatch, http.StatusBadRequest, "VALIDATION_FAILED", "app_id 与配置不一致"); msg != "app_id 与配置不一致" {
		t.Errorf("app_id 不一致 message=%q", msg)
	} else if !t06HasFieldError(details, "app_id") {
		t.Errorf("app_id 不一致应带 fields.app_id: %v", details)
	}

	// ---- 渠道异常映射 ----
	wBad := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "bad"})
	if msg, _ := t06ExpectErr(t, wBad, http.StatusServiceUnavailable, "CHANNEL_UNAUTHORIZED", "微信拒绝 code"); msg != "登录失败" {
		t.Errorf("微信拒绝 code message=%q", msg)
	}
	if strings.Contains(wBad.Body.String(), "40029") || strings.Contains(wBad.Body.String(), t06WxSecret) {
		t.Errorf("渠道错误响应不应泄露上游错误细节: %s", wBad.Body.String())
	}
	w500 := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "err500"})
	if msg, _ := t06ExpectErr(t, w500, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "微信 HTTP 500"); msg != "微信登录服务不可用" {
		t.Errorf("微信 HTTP 500 message=%q", msg)
	}
	wGarbage := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "garbage"})
	if msg, _ := t06ExpectErr(t, wGarbage, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "微信返回非法 JSON"); msg != "微信登录服务返回异常" {
		t.Errorf("微信非法 JSON message=%q", msg)
	}
	wEmptyOpenID := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "default"})
	t06ExpectErr(t, wEmptyOpenID, http.StatusServiceUnavailable, "CHANNEL_UNAUTHORIZED", "微信未授权 code")
	// 失败尝试不得创建用户或身份。
	if n := countRows(t, gdb, "user_identity", "provider = 'wechat_miniapp'"); n != 2 {
		t.Errorf("失败的微信登录不应创建身份，wechat_miniapp 身份数=%d", n)
	}

	// ---- 未配置 WECHAT_APP_ID/SECRET → 503 CHANNEL_UNAUTHORIZED（显式错误，不静默降级） ----
	f.router = t06BuildRouter(t, gdb, clk, builtin.NewDefaultRegistry(builtin.WeChatConfig{}), e.logs)
	wUnconf := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"})
	if msg, _ := t06ExpectErr(t, wUnconf, http.StatusServiceUnavailable, "CHANNEL_UNAUTHORIZED", "微信未配置"); msg != "登录失败" {
		t.Errorf("微信未配置 message=%q", msg)
	}
	f.router = t06BuildRouter(t, gdb, clk, reg, e.logs)

	// ---- wechat_oa 属非内置渠道：受 channel.external 门控（默认关闭 → 403 FEATURE_DISABLED） ----
	wOAOff := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_oa", "app_id": t06WxAppID, "code": "c3"})
	code, details := t05DecodeErr(t, wOAOff)
	if wOAOff.Code != http.StatusForbidden || code != "FEATURE_DISABLED" || details["feature_key"] != featureflag.ChannelExternal {
		t.Fatalf("channel.external 关闭时 wechat_oa 登录应 403 FEATURE_DISABLED: status=%d code=%q details=%v", wOAOff.Code, code, details)
	}
	wOn := f.t05PutFlag(t, "global", "", featureflag.ChannelExternal, true, "TEST_开启外部渠道")
	t06ExpectStatus(t, wOn, http.StatusOK, "开启 channel.external")
	_, oaBody := e.loginOK(t, map[string]any{"provider": "wechat_oa", "app_id": t06WxAppID, "code": "c3"})
	oaUser, _ := oaBody["user"].(map[string]any)
	oaUserID, _ := oaUser["id"].(string)
	if oaUserID == "" || oaUserID == user1ID || oaUserID == user2["id"] {
		t.Errorf("wechat_oa 应创建独立用户，实际 %v", oaUserID)
	}
	var oaIdent struct {
		Provider        string
		AppID           string
		ExternalSubject string
	}
	if err := gdb.Raw(`SELECT provider, app_id, external_subject FROM user_identity WHERE user_id = ?`, oaUserID).Scan(&oaIdent).Error; err != nil {
		t.Fatalf("查询 wechat_oa 身份失败: %v", err)
	}
	if oaIdent.Provider != "wechat_oa" || oaIdent.AppID != t06WxAppID || oaIdent.ExternalSubject != "openid-3" {
		t.Errorf("wechat_oa 身份异常: %+v", oaIdent)
	}
	oaEv := f.findAudit(t, "action = ? AND actor_id = ?", "auth.login", oaUserID)
	if la := t05DecodeAuditAfter(t, oaEv); la["provider"] != "wechat_oa" {
		t.Errorf("wechat_oa 登录审计 provider=%v", la["provider"])
	}

	// 开启 channel.external 后，未知/未接入 provider 明确 400（不静默降级为其他 provider）。
	wUnknown := e.login(t, e.freshIP(), map[string]any{"provider": "wechat_unknown", "code": "c1"})
	if msg, _ := t06ExpectErr(t, wUnknown, http.StatusBadRequest, "VALIDATION_FAILED", "未知 provider"); msg != "不支持的登录方式" {
		t.Errorf("未知 provider message=%q", msg)
	}
	wDouyin := e.login(t, e.freshIP(), map[string]any{"provider": "douyin", "code": "d1"})
	if msg, _ := t06ExpectErr(t, wDouyin, http.StatusBadRequest, "VALIDATION_FAILED", "douyin 未接入"); msg != "不支持的登录方式" {
		t.Errorf("douyin message=%q", msg)
	}
}

// t06HasFieldError 判断 VALIDATION_FAILED details.fields 是否包含指定字段（顺序无关）。
func t06HasFieldError(details map[string]any, field string) bool {
	if details == nil {
		return false
	}
	raw, ok := details["fields"]
	if !ok {
		return false
	}
	arr, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if m["field"] == field {
			return true
		}
	}
	return false
}

// TestT06IntegrationCrossProviderNoAutoMerge 验证 AC-12：不同 provider 的相同昵称/头像创建两个独立用户，绝不自动合并。
func TestT06IntegrationCrossProviderNoAutoMerge(t *testing.T) {
	e := t06Setup(t, t06WeChatRegistry(t))
	f, gdb := e.f, e.gdb

	_, wxBody := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"})
	wxUser, _ := wxBody["user"].(map[string]any)
	wxID, _ := wxUser["id"].(string)
	_, mockBody := e.loginOK(t, map[string]any{"provider": "mock", "code": "same-nick-1"})
	mockUser, _ := mockBody["user"].(map[string]any)
	mockID, _ := mockUser["id"].(string)
	if wxID == "" || mockID == "" || wxID == mockID {
		t.Fatalf("不同 provider 首次登录应创建不同用户: wx=%q mock=%q", wxID, mockID)
	}

	// 人为将两个用户的昵称与头像改成完全相同（模拟「同名同头像」）。
	mustExec(t, gdb, `UPDATE user SET nickname = ?, display_name = ?, avatar_url = ? WHERE id = ?`,
		"同名昵称", "同名昵称", "https://example.test/avatar.png", wxID)
	mustExec(t, gdb, `UPDATE user SET nickname = ?, display_name = ?, avatar_url = ? WHERE id = ?`,
		"同名昵称", "同名昵称", "https://example.test/avatar.png", mockID)
	if n := countRows(t, gdb, "user", "nickname = ?", "同名昵称"); n != 2 {
		t.Fatalf("同名用户应保持两个独立账号，实际 %d", n)
	}

	// 再次登录仍各自复用原用户，绝不因昵称/头像相同而合并。
	_, wxAgain := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"})
	if u, _ := wxAgain["user"].(map[string]any); u["id"] != wxID {
		t.Errorf("微信重复登录应复用 %s，实际 %v", wxID, u["id"])
	}
	_, mockAgain := e.loginOK(t, map[string]any{"provider": "mock", "code": "same-nick-1"})
	if u, _ := mockAgain["user"].(map[string]any); u["id"] != mockID {
		t.Errorf("mock 重复登录应复用 %s，实际 %v", mockID, u["id"])
	}
	if n := countRows(t, gdb, "user", "nickname = ?", "同名昵称"); n != 2 {
		t.Errorf("重复登录后同名账号数应仍为 2，实际 %d", n)
	}
	// 每个用户各自只有 1 条身份，身份不跨用户共享。
	for _, uid := range []string{wxID, mockID} {
		if n := countRows(t, gdb, "user_identity", "user_id = ?", uid); n != 1 {
			t.Errorf("用户 %s 应仅有 1 条身份，实际 %d", uid, n)
		}
	}
	// mock 用户的身份列表不包含微信 openid（身份边界独立）。
	wList := f.do(t, "GET", "/v1/auth/identities", mockBody["access_token"].(string), "", nil)
	t06ExpectStatus(t, wList, http.StatusOK, "mock 用户身份列表")
	var idents []map[string]any
	if err := json.Unmarshal(wList.Body.Bytes(), &idents); err != nil {
		t.Fatalf("解析身份列表失败: %v body=%s", err, wList.Body.String())
	}
	if len(idents) != 1 || idents[0]["provider"] != "mock" {
		t.Errorf("mock 用户身份列表异常: %v", idents)
	}
	for _, it := range idents {
		if strings.Contains(fmt.Sprint(it), "openid-1") {
			t.Errorf("mock 用户不应自动获得微信身份: %v", it)
		}
	}
}

// t06IdentityList 读取当前用户身份列表（GET /v1/auth/identities，裸数组）。
func t06IdentityList(t *testing.T, f *t05Fixture, token string) []map[string]any {
	t.Helper()
	w := f.do(t, "GET", "/v1/auth/identities", token, "", nil)
	t06ExpectStatus(t, w, http.StatusOK, "身份列表")
	var idents []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &idents); err != nil {
		t.Fatalf("解析身份列表失败: %v body=%s", err, w.Body.String())
	}
	return idents
}

// t06IdentityByProvider 在身份列表中按 provider 查找（每个 provider 在用例中唯一）。
func t06IdentityByProvider(t *testing.T, idents []map[string]any, provider string) map[string]any {
	t.Helper()
	for _, it := range idents {
		if it["provider"] == provider {
			return it
		}
	}
	t.Fatalf("身份列表缺少 provider=%s: %v", provider, idents)
	return nil
}

// t06PostJSON 以 JSON 请求体调用受保护写接口（可选附加响应/请求头）。
func t06PostJSON(t *testing.T, f *t05Fixture, method, path, token string, body map[string]any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("编码请求体失败: %v", err)
	}
	return f.do(t, method, path, token, string(raw), headers)
}

// t06ExpectedRedactedSubject 复算身份快照中的脱敏/哈希 external_subject（与实现口径一致，独立计算）。
func t06ExpectedRedactedSubject(provider, subject string) string {
	if provider == "phone" {
		r := []rune(strings.TrimSpace(subject))
		switch {
		case len(r) >= 7:
			return string(r[:3]) + "****" + string(r[len(r)-3:])
		case len(r) >= 3:
			return string(r[:1]) + "****" + string(r[len(r)-1:])
		default:
			return "****"
		}
	}
	sum := sha256.Sum256([]byte(subject))
	return "sha256:" + hex.EncodeToString(sum[:])[:12]
}

// t06UserIDFromLoginBody 从登录响应中提取 user.id。
func t06UserIDFromLoginBody(t *testing.T, body map[string]any) string {
	t.Helper()
	u, _ := body["user"].(map[string]any)
	id, _ := u["id"].(string)
	if id == "" {
		t.Fatalf("登录响应缺少 user.id: %v", body)
	}
	return id
}

// TestT06IntegrationBindIdentity 验证 AC-12/§4.7：跨平台绑定必须已登录且显式同意；
// 未确认 400、已绑他人 409 不自动合并、手机号/微信绑定成功并留脱敏审计、身份列表契约。
func TestT06IntegrationBindIdentity(t *testing.T) {
	reg := t06WeChatRegistry(t)
	e := t06Setup(t, reg)
	f, gdb, clk := e.f, e.gdb, e.clk

	u1Token, u1Body := e.loginOK(t, map[string]any{"provider": "mock", "code": "bind-u1"})
	u1ID := t06UserIDFromLoginBody(t, u1Body)
	u2Token, u2Body := e.loginOK(t, map[string]any{"provider": "mock", "code": "bind-u2"})
	u2ID := t06UserIDFromLoginBody(t, u2Body)
	const phone = "13912345678"
	phoneBody := map[string]any{"provider": "phone", "phone": phone, "confirm_merge": true}

	// 未登录访问绑定与身份列表 → 401；未登录不得绑定成功。
	wNoAuth := t06PostJSON(t, f, "POST", "/v1/auth/bind", "", phoneBody, nil)
	if msg, _ := t06ExpectErr(t, wNoAuth, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录绑定"); msg != "缺少认证令牌" {
		t.Errorf("未登录绑定 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'phone'"); n != 0 {
		t.Errorf("未登录绑定不应写入身份，实际 %d", n)
	}
	wNoAuthList := f.do(t, "GET", "/v1/auth/identities", "", "", nil)
	if msg, _ := t06ExpectErr(t, wNoAuthList, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录身份列表"); msg != "缺少认证令牌" {
		t.Errorf("未登录身份列表 message=%q", msg)
	}

	// 未显式确认（缺省 / false）→ 400，且不落库、不写绑定审计。
	wNoConfirm := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "phone", "phone": phone}, nil)
	if msg, details := t06ExpectErr(t, wNoConfirm, http.StatusBadRequest, "VALIDATION_FAILED", "缺 confirm_merge"); msg != "绑定身份需用户显式确认" || !t06HasFieldError(details, "confirm_merge") {
		t.Errorf("缺 confirm_merge 校验异常: msg=%q details=%v", msg, details)
	}
	wFalseConfirm := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "phone", "phone": phone, "confirm_merge": false}, nil)
	if msg, details := t06ExpectErr(t, wFalseConfirm, http.StatusBadRequest, "VALIDATION_FAILED", "confirm_merge=false"); msg != "绑定身份需用户显式确认" || !t06HasFieldError(details, "confirm_merge") {
		t.Errorf("confirm_merge=false 校验异常: msg=%q details=%v", msg, details)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'phone'"); n != 0 {
		t.Errorf("未确认绑定不应写入身份，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.bind", ""); n != 0 {
		t.Errorf("未确认绑定不应写审计，实际 %d", n)
	}

	// 参数校验。
	wBlankPhone := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "phone", "phone": "   ", "confirm_merge": true}, nil)
	if msg, details := t06ExpectErr(t, wBlankPhone, http.StatusBadRequest, "VALIDATION_FAILED", "空白手机号"); msg != "手机号不能为空" || !t06HasFieldError(details, "phone") {
		t.Errorf("空白手机号校验异常: msg=%q details=%v", msg, details)
	}
	for _, badProvider := range []string{"mock", "wechat_mini", "unknown"} {
		wBad := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": badProvider, "confirm_merge": true}, nil)
		if msg, details := t06ExpectErr(t, wBad, http.StatusBadRequest, "VALIDATION_FAILED", "不支持绑定 provider "+badProvider); msg != "不支持的身份提供方" || !t06HasFieldError(details, "provider") {
			t.Errorf("provider=%s 校验异常: msg=%q details=%v", badProvider, msg, details)
		}
	}
	wWxMissing := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "confirm_merge": true}, nil)
	if msg, details := t06ExpectErr(t, wWxMissing, http.StatusBadRequest, "VALIDATION_FAILED", "微信绑定缺参数"); msg != "绑定参数不完整" || !t06HasFieldError(details, "app_id") || !t06HasFieldError(details, "code") {
		t.Errorf("微信绑定缺参数校验异常: msg=%q details=%v", msg, details)
	}
	wWxNoCode := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "confirm_merge": true}, nil)
	if msg, details := t06ExpectErr(t, wWxNoCode, http.StatusBadRequest, "VALIDATION_FAILED", "微信绑定缺 code"); msg != "绑定参数不完整" || !t06HasFieldError(details, "code") {
		t.Errorf("微信绑定缺 code 校验异常: msg=%q details=%v", msg, details)
	}
	wWxMismatch := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": "wx-other", "code": "c2", "confirm_merge": true}, nil)
	if msg, details := t06ExpectErr(t, wWxMismatch, http.StatusBadRequest, "VALIDATION_FAILED", "微信绑定 app_id 不一致"); msg != "app_id 与配置不一致" || !t06HasFieldError(details, "app_id") {
		t.Errorf("微信绑定 app_id 不一致异常: msg=%q details=%v", msg, details)
	}
	if n := countRows(t, gdb, "user_identity", "provider IN ('phone','wechat_miniapp')"); n != 0 {
		t.Errorf("失败绑定不应写入身份，实际 %d", n)
	}

	// 微信绑定：渠道拒绝/故障/未配置均显式报错且不落库。
	wBadCode := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "bad", "confirm_merge": true}, nil)
	if msg, _ := t06ExpectErr(t, wBadCode, http.StatusServiceUnavailable, "CHANNEL_UNAUTHORIZED", "绑定微信拒绝 code"); msg != "身份验证失败" {
		t.Errorf("绑定微信拒绝 code message=%q", msg)
	}
	wGarbage := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "garbage", "confirm_merge": true}, nil)
	if msg, _ := t06ExpectErr(t, wGarbage, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "绑定微信非法 JSON"); msg != "微信登录服务返回异常" {
		t.Errorf("绑定微信非法 JSON message=%q", msg)
	}
	wErr500 := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "err500", "confirm_merge": true}, nil)
	if msg, _ := t06ExpectErr(t, wErr500, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "绑定微信 HTTP 500"); msg != "微信登录服务不可用" {
		t.Errorf("绑定微信 HTTP 500 message=%q", msg)
	}
	f.router = t06BuildRouter(t, gdb, clk, builtin.NewDefaultRegistry(builtin.WeChatConfig{}), e.logs)
	wUnconf := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2", "confirm_merge": true}, nil)
	if msg, _ := t06ExpectErr(t, wUnconf, http.StatusServiceUnavailable, "CHANNEL_UNAUTHORIZED", "绑定微信未配置"); msg != "身份验证失败" {
		t.Errorf("绑定微信未配置 message=%q", msg)
	}
	f.router = t06BuildRouter(t, gdb, clk, reg, e.logs)
	if n := countRows(t, gdb, "user_identity", "provider IN ('phone','wechat_miniapp')"); n != 0 {
		t.Errorf("渠道失败不应写入身份，实际 %d", n)
	}

	// ---- 手机号绑定成功（显式同意）----
	wBind := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, phoneBody, map[string]string{
		"X-Request-Id":    "REQ-T06-BIND-PHONE",
		"X-Forwarded-For": "10.88.0.11",
	})
	t06ExpectStatus(t, wBind, http.StatusOK, "绑定手机号")
	if strings.Contains(wBind.Body.String(), "confirm_merge") {
		t.Errorf("绑定响应不应回显 confirm_merge: %s", wBind.Body.String())
	}
	bound := t06DecodeMap(t, wBind)
	if bound["provider"] != "phone" || bound["provider_uid"] != phone || bound["user_id"] != u1ID {
		t.Errorf("手机号绑定响应异常: %v", bound)
	}
	phoneIdentID, _ := bound["id"].(string)
	if phoneIdentID == "" {
		t.Fatalf("手机号绑定响应缺少 id: %s", wBind.Body.String())
	}
	if _, exists := bound["app_id"]; exists {
		t.Errorf("phone 身份不应包含 app_id 字段: %v", bound)
	}
	if bt := t06ParseTime(t, bound["bound_at"], "bound_at"); !bt.Equal(clk.Now()) {
		t.Errorf("bound_at=%s, want %s", bt, clk.Now())
	}
	if ct := t06ParseTime(t, bound["created_at"], "created_at"); !ct.Equal(clk.Now()) {
		t.Errorf("created_at=%s, want %s", ct, clk.Now())
	}
	var phoneRow struct {
		ID              string
		UserID          string
		Provider        string
		AppID           string
		ExternalSubject string
	}
	if err := gdb.Raw(`SELECT id, user_id, provider, app_id, external_subject FROM user_identity WHERE id = ?`, phoneIdentID).Scan(&phoneRow).Error; err != nil {
		t.Fatalf("查询手机号身份失败: %v", err)
	}
	if phoneRow.UserID != u1ID || phoneRow.Provider != "phone" || phoneRow.AppID != "" || phoneRow.ExternalSubject != phone {
		t.Errorf("手机号身份行异常: %+v", phoneRow)
	}
	// 绑定审计：主体=当前用户，scope=user/u1ID，target=user_identity/ID，before 为空，after 脱敏快照。
	bindEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.bind", phoneIdentID)
	if t05Str(bindEv.ActorID) != u1ID || t05Str(bindEv.ActorRole) != "customer" {
		t.Errorf("绑定审计主体异常: actor=%q role=%q", t05Str(bindEv.ActorID), t05Str(bindEv.ActorRole))
	}
	if t05Str(bindEv.ScopeType) != "user" || t05Str(bindEv.ScopeID) != u1ID || t05Str(bindEv.TargetType) != "user_identity" {
		t.Errorf("绑定审计 scope/target 异常: %q/%q %q", t05Str(bindEv.ScopeType), t05Str(bindEv.ScopeID), t05Str(bindEv.TargetType))
	}
	if len(bindEv.BeforeJSON) != 0 {
		t.Errorf("绑定审计 before_json 应为空，实际 %s", string(bindEv.BeforeJSON))
	}
	if t05Str(bindEv.RequestID) != "REQ-T06-BIND-PHONE" || t05Str(bindEv.IP) != "10.88.0.11" {
		t.Errorf("绑定审计 request_id/ip 异常: %q/%q", t05Str(bindEv.RequestID), t05Str(bindEv.IP))
	}
	if strings.Contains(string(bindEv.AfterJSON), phone) {
		t.Errorf("绑定审计不得包含手机号明文: %s", string(bindEv.AfterJSON))
	}
	bindAfter := t05DecodeAuditAfter(t, bindEv)
	if bindAfter["id"] != phoneIdentID || bindAfter["user_id"] != u1ID || bindAfter["provider"] != "phone" ||
		bindAfter["app_id"] != "" || bindAfter["external_subject"] != "139****678" || bindAfter["external_subject_redacted"] != true {
		t.Errorf("绑定审计 after 异常: %v", bindAfter)
	}

	// http.post 访问审计：动作 http.post，actor=u1，target=路由模板。
	httpEv := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "http.post", u1ID, "POST /v1/auth/bind")
	if t05Str(httpEv.ActorRole) != "customer" || t05Str(httpEv.TargetType) != "route" || t05Str(httpEv.RequestID) != "REQ-T06-BIND-PHONE" {
		t.Errorf("http.post 审计异常: role=%q target_type=%q req=%q", t05Str(httpEv.ActorRole), t05Str(httpEv.TargetType), t05Str(httpEv.RequestID))
	}
	httpAfter := t05DecodeAuditAfter(t, httpEv)
	if httpAfter["method"] != "POST" || httpAfter["route"] != "/v1/auth/bind" || httpAfter["status"] != float64(http.StatusOK) {
		t.Errorf("http.post after 异常: %v", httpAfter)
	}

	// 重复绑定同一手机号：当前账号 409；其他账号 409 且绝不自动合并。
	wDupSame := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, phoneBody, nil)
	if msg, _ := t06ExpectErr(t, wDupSame, http.StatusConflict, "CONFLICT", "重复绑定自身手机号"); msg != "该登录方式已绑定到当前账号" {
		t.Errorf("重复绑定自身 message=%q", msg)
	}
	wDupOther := t06PostJSON(t, f, "POST", "/v1/auth/bind", u2Token, phoneBody, nil)
	if msg, _ := t06ExpectErr(t, wDupOther, http.StatusConflict, "CONFLICT", "绑定他人手机号"); msg != "该身份已绑定到其他账号，不会自动合并；请由用户显式操作" {
		t.Errorf("绑定他人 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "user_id = ?", u2ID); n != 1 {
		t.Errorf("u2 不应因 409 获得新身份，实际身份数 %d", n)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'phone' AND user_id = ?", u1ID); n != 1 {
		t.Errorf("手机号身份应仍归属 u1，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.bind", u2ID); n != 0 {
		t.Errorf("u2 绑定失败不应写绑定审计，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.bind", u1ID); n != 1 {
		t.Errorf("u1 绑定审计应仅 1 条，实际 %d", n)
	}

	// ---- 微信绑定成功（u2 绑定 openid-2）----
	wWxBind := t06PostJSON(t, f, "POST", "/v1/auth/bind", u2Token, map[string]any{
		"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2", "confirm_merge": true,
	}, map[string]string{"X-Request-Id": "REQ-T06-BIND-WX", "X-Forwarded-For": "10.88.0.12"})
	t06ExpectStatus(t, wWxBind, http.StatusOK, "绑定微信小程序身份")
	wxBound := t06DecodeMap(t, wWxBind)
	wxIdentID, _ := wxBound["id"].(string)
	if wxIdentID == "" || wxBound["provider"] != "wechat_miniapp" || wxBound["provider_uid"] != "openid-2" ||
		wxBound["app_id"] != t06WxAppID || wxBound["user_id"] != u2ID {
		t.Errorf("微信绑定响应异常: %v", wxBound)
	}
	wxEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.bind", wxIdentID)
	if t05Str(wxEv.ActorID) != u2ID || t05Str(wxEv.ScopeType) != "user" || t05Str(wxEv.ScopeID) != u2ID {
		t.Errorf("微信绑定审计主体/范围异常: actor=%q scope=%q/%q", t05Str(wxEv.ActorID), t05Str(wxEv.ScopeType), t05Str(wxEv.ScopeID))
	}
	if strings.Contains(string(wxEv.AfterJSON), "openid-2") {
		t.Errorf("微信绑定审计不得包含 openid 明文: %s", string(wxEv.AfterJSON))
	}
	wxAfter := t05DecodeAuditAfter(t, wxEv)
	wantHash := t06ExpectedRedactedSubject("wechat_miniapp", "openid-2")
	if wxAfter["external_subject"] != wantHash || wxAfter["external_subject_redacted"] != true ||
		wxAfter["app_id"] != t06WxAppID || wxAfter["provider"] != "wechat_miniapp" {
		t.Errorf("微信绑定审计 after 异常: %v (want external_subject=%s)", wxAfter, wantHash)
	}

	// 已绑定他人的微信身份再绑到 u1 → 409，不自动合并。
	wWxDup := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{
		"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2", "confirm_merge": true,
	}, nil)
	if msg, _ := t06ExpectErr(t, wWxDup, http.StatusConflict, "CONFLICT", "绑定他人微信身份"); msg != "该身份已绑定到其他账号，不会自动合并；请由用户显式操作" {
		t.Errorf("绑定他人微信 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'wechat_miniapp' AND external_subject = 'openid-2' AND user_id = ?", u2ID); n != 1 {
		t.Errorf("openid-2 身份应仍唯一归属 u2，实际 %d", n)
	}

	// 绑定后可用该微信身份直接登录同一用户（不再新建用户）。
	_, wxLogin := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2"})
	if got := t06UserIDFromLoginBody(t, wxLogin); got != u2ID {
		t.Errorf("绑定后用微信首次登录应复用 u2=%s，实际 %s", u2ID, got)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'wechat_miniapp' AND external_subject = 'openid-2'"); n != 1 {
		t.Errorf("绑定后微信登录不应新建身份，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.register", u2ID); n != 1 {
		t.Errorf("u2 仅首次 mock 登录应注册 1 次，实际 %d", n)
	}

	// ---- 身份列表契约（裸数组，按创建顺序）----
	u1Idents := t06IdentityList(t, f, u1Token)
	if len(u1Idents) != 2 {
		t.Fatalf("u1 应有 2 条身份，实际 %v", u1Idents)
	}
	u1Providers := make([]string, 0, len(u1Idents))
	for _, it := range u1Idents {
		p, _ := it["provider"].(string)
		u1Providers = append(u1Providers, p)
		if it["user_id"] != u1ID {
			t.Errorf("u1 身份列表含他人身份: %v", it)
		}
	}
	t06StringsEqual(t, u1Providers, []string{"mock", "phone"}, "u1 身份 provider 集合")
	u1Phone := t06IdentityByProvider(t, u1Idents, "phone")
	if u1Phone["id"] != phoneIdentID || u1Phone["provider_uid"] != phone || u1Phone["user_id"] != u1ID {
		t.Errorf("u1 phone 身份条目异常: %v", u1Phone)
	}
	if _, exists := u1Phone["app_id"]; exists {
		t.Errorf("phone 身份条目不应含 app_id 键: %v", u1Phone)
	}
	if _, err := t06ParseTime(t, u1Phone["bound_at"], "identity.bound_at").MarshalText(); err != nil {
		t.Errorf("bound_at 非法: %v", err)
	}
	u2Idents := t06IdentityList(t, f, u2Token)
	if len(u2Idents) != 2 {
		t.Fatalf("u2 应有 2 条身份，实际 %v", u2Idents)
	}
	u2Wx := t06IdentityByProvider(t, u2Idents, "wechat_miniapp")
	if u2Wx["app_id"] != t06WxAppID || u2Wx["provider_uid"] != "openid-2" || u2Wx["id"] != wxIdentID {
		t.Errorf("u2 微信身份条目异常: %v", u2Wx)
	}

	// ---- wechat_oa 绑定：不属登录类外部渠道，不受 channel.external 门控（默认关闭仍可绑定）----
	wOABind := t06PostJSON(t, f, "POST", "/v1/auth/bind", u1Token, map[string]any{
		"provider": "wechat_oa", "app_id": t06WxAppID, "code": "c3", "confirm_merge": true,
	}, nil)
	t06ExpectStatus(t, wOABind, http.StatusOK, "绑定公众号身份")
	oaBound := t06DecodeMap(t, wOABind)
	if oaBound["provider"] != "wechat_oa" || oaBound["provider_uid"] != "openid-3" || oaBound["app_id"] != t06WxAppID || oaBound["user_id"] != u1ID {
		t.Errorf("公众号绑定响应异常: %v", oaBound)
	}
	if n := countRows(t, gdb, "user_identity", "user_id = ?", u1ID); n != 3 {
		t.Errorf("u1 绑定公众号后应有 3 条身份，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.bind", u1ID); n != 2 {
		t.Errorf("u1 应写 2 条绑定审计，实际 %d", n)
	}
}

// TestT06IntegrationUnbindIdentity 验证 §4.7 解绑：至少保留一种登录方式；只能解绑本人身份；
// 解绑后该 identity 可被其他账号重新绑定/登录，且写入脱敏 before 快照审计。
func TestT06IntegrationUnbindIdentity(t *testing.T) {
	e := t06Setup(t, t06WeChatRegistry(t))
	f, gdb := e.f, e.gdb

	w1Token, w1Body := e.loginOK(t, map[string]any{"provider": "mock", "code": "unbind-w1"})
	w1ID := t06UserIDFromLoginBody(t, w1Body)
	w1Idents := t06IdentityList(t, f, w1Token)
	if len(w1Idents) != 1 || w1Idents[0]["provider"] != "mock" {
		t.Fatalf("w1 初始应仅 1 条 mock 身份: %v", w1Idents)
	}
	mockIdentID, _ := w1Idents[0]["id"].(string)
	if mockIdentID == "" {
		t.Fatalf("mock 身份缺少 id: %v", w1Idents[0])
	}

	// 未登录解绑 → 401，身份保留。
	wNoAuth := f.do(t, "DELETE", "/v1/auth/identities/"+mockIdentID, "", "", nil)
	if msg, _ := t06ExpectErr(t, wNoAuth, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录解绑"); msg != "缺少认证令牌" {
		t.Errorf("未登录解绑 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "id = ?", mockIdentID); n != 1 {
		t.Errorf("未登录解绑不应删除身份，实际 %d", n)
	}

	// 仅剩一种登录方式 → 409。
	wLast := f.do(t, "DELETE", "/v1/auth/identities/"+mockIdentID, w1Token, "", nil)
	if msg, _ := t06ExpectErr(t, wLast, http.StatusConflict, "CONFLICT", "解绑唯一身份"); msg != "至少需要保留一种登录方式" {
		t.Errorf("解绑唯一身份 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "id = ?", mockIdentID); n != 1 {
		t.Errorf("409 时身份不应被删除，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.unbind", w1ID); n != 0 {
		t.Errorf("失败解绑不应写审计，实际 %d", n)
	}

	// 绑定微信身份后共 2 种登录方式。
	wBind := t06PostJSON(t, f, "POST", "/v1/auth/bind", w1Token, map[string]any{
		"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1", "confirm_merge": true,
	}, nil)
	t06ExpectStatus(t, wBind, http.StatusOK, "w1 绑定微信")
	bound := t06DecodeMap(t, wBind)
	wxIdentID, _ := bound["id"].(string)
	if wxIdentID == "" {
		t.Fatalf("微信绑定缺少 id: %v", bound)
	}

	// 不存在的身份 id → 404。
	wMissing := f.do(t, "DELETE", "/v1/auth/identities/01BNX000000000000000000000", w1Token, "", nil)
	if msg, _ := t06ExpectErr(t, wMissing, http.StatusNotFound, "NOT_FOUND", "解绑不存在身份"); msg != "登录身份不存在" {
		t.Errorf("解绑不存在身份 message=%q", msg)
	}

	// 其他用户解绑 w1 的身份 → 404（不泄露存在性），身份保留，不写审计。
	w2Token, w2Body := e.loginOK(t, map[string]any{"provider": "mock", "code": "unbind-w2"})
	w2ID := t06UserIDFromLoginBody(t, w2Body)
	wOther := f.do(t, "DELETE", "/v1/auth/identities/"+wxIdentID, w2Token, "", nil)
	if msg, _ := t06ExpectErr(t, wOther, http.StatusNotFound, "NOT_FOUND", "越权解绑他人身份"); msg != "登录身份不存在" {
		t.Errorf("越权解绑 message=%q", msg)
	}
	if n := countRows(t, gdb, "user_identity", "id = ? AND user_id = ?", wxIdentID, w1ID); n != 1 {
		t.Errorf("越权解绑不应删除身份，实际 %d", n)
	}
	if n := f.countAudit(t, "auth.identity.unbind", w2ID); n != 0 {
		t.Errorf("越权解绑不应写解绑审计，实际 %d", n)
	}
	if n := countRows(t, gdb, "audit_log", "action = ? AND actor_id = ?", "http.delete", w2ID); n != 0 {
		t.Errorf("404 越权解绑不应写 http.delete 审计，实际 %d", n)
	}

	// 本人解绑微信身份：204 空体、删除行、写脱敏 before 快照审计、会话不失效。
	wDel := f.do(t, "DELETE", "/v1/auth/identities/"+wxIdentID, w1Token, "", map[string]string{
		"X-Request-Id":    "REQ-T06-UNBIND-1",
		"X-Forwarded-For": "10.88.1.10",
	})
	t06ExpectStatus(t, wDel, http.StatusNoContent, "解绑微信身份")
	if wDel.Body.Len() != 0 {
		t.Errorf("解绑应返回空响应体，实际 %q", wDel.Body.String())
	}
	if n := countRows(t, gdb, "user_identity", "id = ?", wxIdentID); n != 0 {
		t.Errorf("解绑后身份行应已删除，实际 %d", n)
	}
	if n := countRows(t, gdb, "user_identity", "user_id = ?", w1ID); n != 1 {
		t.Errorf("解绑后 w1 应剩 1 条身份，实际 %d", n)
	}
	unbindEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.unbind", wxIdentID)
	if t05Str(unbindEv.ActorID) != w1ID || t05Str(unbindEv.ActorRole) != "customer" ||
		t05Str(unbindEv.ScopeType) != "user" || t05Str(unbindEv.ScopeID) != w1ID || t05Str(unbindEv.TargetType) != "user_identity" {
		t.Errorf("解绑审计主体/范围异常: actor=%q role=%q scope=%q/%q target=%q",
			t05Str(unbindEv.ActorID), t05Str(unbindEv.ActorRole), t05Str(unbindEv.ScopeType), t05Str(unbindEv.ScopeID), t05Str(unbindEv.TargetType))
	}
	if len(unbindEv.AfterJSON) != 0 {
		t.Errorf("解绑审计 after_json 应为空，实际 %s", string(unbindEv.AfterJSON))
	}
	if t05Str(unbindEv.RequestID) != "REQ-T06-UNBIND-1" || t05Str(unbindEv.IP) != "10.88.1.10" {
		t.Errorf("解绑审计 request_id/ip 异常: %q/%q", t05Str(unbindEv.RequestID), t05Str(unbindEv.IP))
	}
	if strings.Contains(string(unbindEv.BeforeJSON), "openid-1") {
		t.Errorf("解绑审计不得包含 openid 明文: %s", string(unbindEv.BeforeJSON))
	}
	var unbindBefore map[string]any
	if err := json.Unmarshal(unbindEv.BeforeJSON, &unbindBefore); err != nil {
		t.Fatalf("解绑审计 before_json 非法: %v (%s)", err, string(unbindEv.BeforeJSON))
	}
	wantHash := t06ExpectedRedactedSubject("wechat_miniapp", "openid-1")
	if unbindBefore["id"] != wxIdentID || unbindBefore["user_id"] != w1ID || unbindBefore["provider"] != "wechat_miniapp" ||
		unbindBefore["app_id"] != t06WxAppID || unbindBefore["external_subject"] != wantHash || unbindBefore["external_subject_redacted"] != true {
		t.Errorf("解绑审计 before 异常: %v (want external_subject=%s)", unbindBefore, wantHash)
	}
	httpDelEv := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "http.delete", w1ID, "DELETE /v1/auth/identities/:id")
	if t05Str(httpDelEv.TargetType) != "route" || t05Str(httpDelEv.RequestID) != "REQ-T06-UNBIND-1" {
		t.Errorf("http.delete 审计异常: target_type=%q req=%q", t05Str(httpDelEv.TargetType), t05Str(httpDelEv.RequestID))
	}
	delAfter := t05DecodeAuditAfter(t, httpDelEv)
	if delAfter["method"] != "DELETE" || delAfter["route"] != "/v1/auth/identities/:id" || delAfter["status"] != float64(http.StatusNoContent) {
		t.Errorf("http.delete after 异常: %v", delAfter)
	}
	// 解绑不吊销当前会话。
	wStill := f.do(t, "GET", "/v1/auth/me", w1Token, "", nil)
	t06ExpectStatus(t, wStill, http.StatusOK, "解绑后会话仍有效")

	// 解绑后该微信身份可被首次登录重新绑定到新用户（不自动关联 w1）。
	_, reLogin := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"})
	wxNewID := t06UserIDFromLoginBody(t, reLogin)
	if wxNewID == w1ID || wxNewID == w2ID {
		t.Errorf("解绑后微信登录应创建新用户，实际复用 %s", wxNewID)
	}
	if n := countRows(t, gdb, "user_identity", "provider = 'wechat_miniapp' AND external_subject = 'openid-1' AND user_id = ?", wxNewID); n != 1 {
		t.Errorf("openid-1 应以新用户重新绑定，实际 %d", n)
	}

	// w1 解绑 mock 身份（剩 phone 一种）后仍可用 phone 重新绑定其他用户。
	wBindPhone := t06PostJSON(t, f, "POST", "/v1/auth/bind", w1Token, map[string]any{
		"provider": "phone", "phone": "13800001111", "confirm_merge": true,
	}, nil)
	t06ExpectStatus(t, wBindPhone, http.StatusOK, "w1 绑定手机号")
	phoneIdentID, _ := t06DecodeMap(t, wBindPhone)["id"].(string)
	wDelMock := f.do(t, "DELETE", "/v1/auth/identities/"+mockIdentID, w1Token, "", nil)
	t06ExpectStatus(t, wDelMock, http.StatusNoContent, "解绑 mock 身份")
	wDelLastPhone := f.do(t, "DELETE", "/v1/auth/identities/"+phoneIdentID, w1Token, "", nil)
	if msg, _ := t06ExpectErr(t, wDelLastPhone, http.StatusConflict, "CONFLICT", "解绑唯一 phone 身份"); msg != "至少需要保留一种登录方式" {
		t.Errorf("解绑最后 phone 身份 message=%q", msg)
	}
	// 其他用户现在可以绑定 13800001111（w1 保有该身份期间不行）。
	_, w3Body := e.loginOK(t, map[string]any{"provider": "mock", "code": "unbind-w3"})
	w3Token, _ := w3Body["access_token"].(string)
	w3ID := t06UserIDFromLoginBody(t, w3Body)
	w3Phone := t06PostJSON(t, f, "POST", "/v1/auth/bind", w3Token, map[string]any{
		"provider": "phone", "phone": "13800001111", "confirm_merge": true,
	}, nil)
	if msg, _ := t06ExpectErr(t, w3Phone, http.StatusConflict, "CONFLICT", "绑定 w1 仍持有的手机号"); msg != "该身份已绑定到其他账号，不会自动合并；请由用户显式操作" {
		t.Errorf("绑定仍被持有的手机号 message=%q", msg)
	}
	// w1 解绑该手机号后，w3 可成功绑定。
	// （w1 只剩 phone 一种，先绑微信 c3 才能解绑 phone。）
	w1Wx := t06PostJSON(t, f, "POST", "/v1/auth/bind", w1Token, map[string]any{
		"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c3", "confirm_merge": true,
	}, nil)
	t06ExpectStatus(t, w1Wx, http.StatusOK, "w1 绑定微信 c3")
	wDelPhone := f.do(t, "DELETE", "/v1/auth/identities/"+phoneIdentID, w1Token, "", nil)
	t06ExpectStatus(t, wDelPhone, http.StatusNoContent, "w1 解绑手机号")
	w3Phone2 := t06PostJSON(t, f, "POST", "/v1/auth/bind", w3Token, map[string]any{
		"provider": "phone", "phone": "13800001111", "confirm_merge": true,
	}, nil)
	t06ExpectStatus(t, w3Phone2, http.StatusOK, "w3 绑定已释放手机号")
	if got := t06DecodeMap(t, w3Phone2)["user_id"]; got != w3ID {
		t.Errorf("w3 绑定响应 user_id=%v, want %s", got, w3ID)
	}
}

// TestT06IntegrationSlidingRenewal 验证 §3.1 滑动续期：每次有效会话解析都将 expires_at 顺延 30 天并更新 last_seen_at；
// 超过 30 天未使用则过期失效；登出后吊销即失效。
func TestT06IntegrationSlidingRenewal(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb, clk := e.f, e.gdb, e.clk

	tokenA, bodyA := e.loginOK(t, map[string]any{"provider": "mock", "code": "slide-u1"})
	userID := t06UserIDFromLoginBody(t, bodyA)
	issueAt := clk.Now()
	sessA := t06GetSessionByHash(t, gdb, app.HashToken(tokenA))
	if !sessA.ExpiresAt.Equal(issueAt.Add(30 * 24 * time.Hour)) {
		t.Errorf("签发时 expires_at=%s, want %s", sessA.ExpiresAt, issueAt.Add(30*24*time.Hour))
	}
	if sessA.LastSeenAt == nil || !sessA.LastSeenAt.Equal(issueAt) {
		t.Errorf("签发时 last_seen_at=%v, want %s", sessA.LastSeenAt, issueAt)
	}

	// 第 5 天使用一次：expires_at 顺延到第 35 天，last_seen_at 更新。
	clk.Advance(5 * 24 * time.Hour)
	at5 := clk.Now()
	wMe1 := f.do(t, "GET", "/v1/auth/me", tokenA, "", nil)
	t06ExpectStatus(t, wMe1, http.StatusOK, "第 5 天 /me")
	sessA = t06GetSessionByHash(t, gdb, app.HashToken(tokenA))
	if !sessA.ExpiresAt.Equal(at5.Add(30 * 24 * time.Hour)) {
		t.Errorf("第 5 天后 expires_at=%s, want %s", sessA.ExpiresAt, at5.Add(30*24*time.Hour))
	}
	if sessA.LastSeenAt == nil || !sessA.LastSeenAt.Equal(at5) {
		t.Errorf("第 5 天后 last_seen_at=%v, want %s", sessA.LastSeenAt, at5)
	}

	// 再过 29 天（已超出最初 30 天有效期）：因已滑动续期，仍有效，并再次顺延。
	clk.Advance(29 * 24 * time.Hour)
	at34 := clk.Now()
	if !at34.After(issueAt.Add(30 * 24 * time.Hour)) {
		t.Fatalf("测试时钟应已超过最初 30 天有效期: at34=%s", at34)
	}
	wMe2 := f.do(t, "GET", "/v1/auth/me", tokenA, "", nil)
	t06ExpectStatus(t, wMe2, http.StatusOK, "第 34 天 /me（滑动续期）")
	me2 := t06DecodeMap(t, wMe2)
	if u, _ := me2["user"].(map[string]any); u["id"] != userID {
		t.Errorf("/me user.id=%v, want %s", u["id"], userID)
	}
	sessA = t06GetSessionByHash(t, gdb, app.HashToken(tokenA))
	if !sessA.ExpiresAt.Equal(at34.Add(30 * 24 * time.Hour)) {
		t.Errorf("第 34 天后 expires_at=%s, want %s", sessA.ExpiresAt, at34.Add(30*24*time.Hour))
	}
	if sessA.LastSeenAt == nil || !sessA.LastSeenAt.Equal(at34) {
		t.Errorf("第 34 天后 last_seen_at=%v, want %s", sessA.LastSeenAt, at34)
	}

	// 会话 A 在第 34 天登出：立即吊销并失效。
	wLogoutA := f.do(t, "POST", "/v1/auth/logout", tokenA, "", nil)
	t06ExpectStatus(t, wLogoutA, http.StatusNoContent, "第 34 天登出 A")
	sessA = t06GetSessionByHash(t, gdb, app.HashToken(tokenA))
	if sessA.RevokedAt == nil || !sessA.RevokedAt.Equal(at34) {
		t.Errorf("登出后 revoked_at=%v, want %s", sessA.RevokedAt, at34)
	}
	wAfterLogout := f.do(t, "GET", "/v1/auth/me", tokenA, "", nil)
	t06ExpectErr(t, wAfterLogout, http.StatusUnauthorized, "UNAUTHENTICATED", "登出后 /me")

	// 新会话 B：超过 30 天未使用 → 401 且不更新 last_seen_at/expires_at。
	tokenB, _ := e.loginOK(t, map[string]any{"provider": "mock", "code": "slide-u1"})
	sessB0 := t06GetSessionByHash(t, gdb, app.HashToken(tokenB))
	if sessB0.TokenHash == sessA.TokenHash {
		t.Fatalf("同一用户两次登录应各自签发独立会话")
	}
	clk.Advance(30*24*time.Hour + time.Second)
	wExpired := f.do(t, "GET", "/v1/auth/me", tokenB, "", nil)
	if msg, details := t06ExpectErr(t, wExpired, http.StatusUnauthorized, "UNAUTHENTICATED", "过期会话 /me"); msg != "令牌无效或已过期" || details != nil {
		t.Errorf("过期会话响应异常: msg=%q details=%v", msg, details)
	}
	sessB1 := t06GetSessionByHash(t, gdb, app.HashToken(tokenB))
	if !sessB1.ExpiresAt.Equal(sessB0.ExpiresAt) {
		t.Errorf("过期会话的 expires_at 不应被续期: %s -> %s", sessB0.ExpiresAt, sessB1.ExpiresAt)
	}
	if sessB1.LastSeenAt == nil || sessB0.LastSeenAt == nil || !sessB1.LastSeenAt.Equal(*sessB0.LastSeenAt) {
		t.Errorf("过期会话的 last_seen_at 不应被更新: %v -> %v", sessB0.LastSeenAt, sessB1.LastSeenAt)
	}
	if sessB1.RevokedAt != nil {
		t.Errorf("自然过期不应写 revoked_at: %v", sessB1.RevokedAt)
	}

	// 已登出的会话 A 在更晚时间仍保持失效。
	wAfterLogout2 := f.do(t, "GET", "/v1/auth/me", tokenA, "", nil)
	t06ExpectErr(t, wAfterLogout2, http.StatusUnauthorized, "UNAUTHENTICATED", "登出并推进时钟后 /me")
}

// TestT06IntegrationFreezeRevokesSessions 验证冻结用户即时失效：冻结同时吊销其全部会话，
// 之后凭旧令牌访问任意受保护接口、凭冻结账号再次登录（mock/密码）均被拒绝，且不留新会话/登录审计；
// 解冻后旧令牌仍无效、重新登录恢复；冻结/解冻审计与权限校验符合契约。
func TestT06IntegrationFreezeRevokesSessions(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb, clk := e.f, e.gdb, e.clk
	t06SeedPassword(t, gdb, f.adminID, "admin_t06", t06Password)

	// 目标用户 X：用 mock 登录两次，得到同用户的 2 个会话。
	xTokenA, xBodyA := e.loginOK(t, map[string]any{"provider": "mock", "code": "freeze-u1"})
	xID := t06UserIDFromLoginBody(t, xBodyA)
	xTokenB, _ := e.loginOK(t, map[string]any{"provider": "mock", "code": "freeze-u1"})
	if xTokenA == xTokenB {
		t.Fatalf("同一用户两次登录应签发不同令牌")
	}
	// 为 X 增加密码身份，用于验证冻结后密码登录同样被拒。
	t06SeedPassword(t, gdb, xID, "frozen_t06", t06Password)
	xIdents := t06IdentityList(t, f, xTokenA)
	if len(xIdents) != 2 {
		t.Fatalf("X 应有 mock+password 2 条身份: %v", xIdents)
	}
	var xMockIdentID string
	for _, it := range xIdents {
		if it["provider"] == "mock" {
			xMockIdentID, _ = it["id"].(string)
		}
	}
	if xMockIdentID == "" {
		t.Fatalf("X 缺少 mock 身份: %v", xIdents)
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ? AND revoked_at IS NULL", xID); n != 2 {
		t.Fatalf("冻结前 X 应有 2 个活跃会话，实际 %d", n)
	}
	adminToken, _ := e.loginOK(t, t06PasswordBody("admin_t06", t06Password))
	ownerToken := f.tokens["owner"]
	beforeSessions := countRows(t, gdb, "auth_session", "user_id = ? AND revoked_at IS NULL", f.ownerID)

	// ---- 冻结鉴权：未登录 401、非平台管理员 403（并写 authz.denied）----
	freezeBody := `{"reason":"TEST_风控冻结"}`
	wNoAuth := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", "", freezeBody, nil)
	if msg, _ := t06ExpectErr(t, wNoAuth, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录冻结"); msg != "缺少认证令牌" {
		t.Errorf("未登录冻结 message=%q", msg)
	}
	wCust := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", f.tokens["customer"], freezeBody, nil)
	t06ExpectErr(t, wCust, http.StatusForbidden, "FORBIDDEN", "顾客冻结用户")
	denyEv := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "authz.denied", f.custID, "POST /v1/admin/users/:id/freeze")
	if t05Str(denyEv.TargetType) != "route" {
		t.Errorf("authz.denied target_type=%q", t05Str(denyEv.TargetType))
	}
	wOwner := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", ownerToken, freezeBody, nil)
	t06ExpectErr(t, wOwner, http.StatusForbidden, "FORBIDDEN", "商户老板冻结用户")
	if n := countRows(t, gdb, "user", "id = ? AND status = 'active'", xID); n != 1 {
		t.Fatalf("越权冻结不应改变 X 状态")
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ? AND revoked_at IS NULL", xID); n != 2 {
		t.Fatalf("越权冻结不应吊销会话，实际活跃 %d", n)
	}

	// ---- 冻结参数校验：不存在 404；原因为空/空白 400；非法 JSON 400 ----
	wNotFound := f.do(t, "POST", "/v1/admin/users/01MISSINGUSER0000000000000/freeze", adminToken, freezeBody, nil)
	if msg, _ := t06ExpectErr(t, wNotFound, http.StatusNotFound, "NOT_FOUND", "冻结不存在用户"); msg != "用户不存在" {
		t.Errorf("冻结不存在用户 message=%q", msg)
	}
	for _, bad := range []string{`{}`, `{"reason":""}`, `{"reason":"   "}`} {
		wBad := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", adminToken, bad, nil)
		if msg, details := t06ExpectErr(t, wBad, http.StatusBadRequest, "VALIDATION_FAILED", "冻结原因为空 "+bad); msg != "冻结原因必填" || !t06HasFieldError(details, "reason") {
			t.Errorf("冻结原因为空(%s) 校验异常: msg=%q details=%v", bad, msg, details)
		}
	}
	wBadJSON := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", adminToken, `{`, nil)
	if msg, _ := t06ExpectErr(t, wBadJSON, http.StatusBadRequest, "VALIDATION_FAILED", "冻结非法 JSON"); msg != "请求体不是合法 JSON" {
		t.Errorf("冻结非法 JSON message=%q", msg)
	}
	if n := countRows(t, gdb, "user", "id = ? AND status = 'active'", xID); n != 1 {
		t.Fatalf("校验失败不应改变 X 状态")
	}

	// ---- 冻结成功：X 立即失效，会话全部吊销 ----
	wFreeze := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", adminToken, `{"reason":"  TEST_风控冻结  "}`, map[string]string{
		"X-Request-Id":    "REQ-T06-FREEZE-1",
		"X-Forwarded-For": "10.88.2.20",
	})
	t06ExpectStatus(t, wFreeze, http.StatusOK, "冻结用户")
	frozenUser := t06DecodeMap(t, wFreeze)
	if frozenUser["id"] != xID || frozenUser["status"] != "frozen" {
		t.Errorf("冻结响应异常: %v", frozenUser)
	}
	if n := countRows(t, gdb, "user", "id = ? AND status = 'frozen'", xID); n != 1 {
		t.Errorf("user.status 应为 frozen")
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ? AND revoked_at IS NULL", xID); n != 0 {
		t.Errorf("冻结后 X 不应有活跃会话，实际 %d", n)
	}
	for _, tok := range []string{xTokenA, xTokenB} {
		sess := t06GetSessionByHash(t, gdb, app.HashToken(tok))
		if sess.RevokedAt == nil || !sess.RevokedAt.Equal(clk.Now()) {
			t.Errorf("冻结后会话 revoked_at=%v, want %s", sess.RevokedAt, clk.Now())
		}
	}
	// 冻结审计：主体=平台管理员，scope=platform（scope_id 为空），target=user/X，before/after 完整。
	freezeEv := f.findAudit(t, "action = ? AND target_id = ?", "user.freeze", xID)
	if t05Str(freezeEv.ActorID) != f.adminID || t05Str(freezeEv.ActorRole) != "platform_admin" || t05Str(freezeEv.TargetType) != "user" {
		t.Errorf("user.freeze 审计主体/目标异常: actor=%q role=%q target=%q/%q",
			t05Str(freezeEv.ActorID), t05Str(freezeEv.ActorRole), t05Str(freezeEv.TargetType), t05Str(freezeEv.TargetID))
	}
	if t05Str(freezeEv.ScopeType) != "platform" || t05Str(freezeEv.ScopeID) != "" {
		t.Errorf("user.freeze 审计 scope 异常: %q/%q", t05Str(freezeEv.ScopeType), t05Str(freezeEv.ScopeID))
	}
	if t05Str(freezeEv.RequestID) != "REQ-T06-FREEZE-1" || t05Str(freezeEv.IP) != "10.88.2.20" {
		t.Errorf("user.freeze request_id/ip 异常: %q/%q", t05Str(freezeEv.RequestID), t05Str(freezeEv.IP))
	}
	var freezeBefore map[string]any
	if err := json.Unmarshal(freezeEv.BeforeJSON, &freezeBefore); err != nil {
		t.Fatalf("user.freeze before_json 非法: %v (%s)", err, string(freezeEv.BeforeJSON))
	}
	if freezeBefore["status"] != "active" {
		t.Errorf("user.freeze before=%v, want status=active", freezeBefore)
	}
	freezeAfter := t05DecodeAuditAfter(t, freezeEv)
	if freezeAfter["status"] != "frozen" || freezeAfter["revoked_sessions"] != float64(2) || freezeAfter["reason"] != "TEST_风控冻结" {
		t.Errorf("user.freeze after 异常: %v", freezeAfter)
	}

	// 旧令牌访问任意受保护接口均 401；其他用户会话不受影响。
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/v1/auth/me", ""},
		{"GET", "/v1/auth/identities", ""},
		{"POST", "/v1/auth/bind", `{"provider":"phone","phone":"13800002222","confirm_merge":true}`},
		{"DELETE", "/v1/auth/identities/" + xMockIdentID, ""},
		{"POST", "/v1/auth/logout", ""},
	} {
		w := f.do(t, tc.method, tc.path, xTokenA, tc.body, nil)
		if msg, _ := t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "冻结后 "+tc.method+" "+tc.path); msg != "令牌无效或已过期" {
			t.Errorf("冻结后 %s %s message=%q", tc.method, tc.path, msg)
		}
		if tc.method != "POST" || tc.path != "/v1/auth/logout" {
			wB := f.do(t, tc.method, tc.path, xTokenB, tc.body, nil)
			t06ExpectErr(t, wB, http.StatusUnauthorized, "UNAUTHENTICATED", "冻结后 tokenB "+tc.method+" "+tc.path)
		}
	}
	if n := countRows(t, gdb, "user_identity", "user_id = ?", xID); n != 2 {
		t.Errorf("冻结后的解绑/绑定请求不应改动身份，实际 %d", n)
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ? AND revoked_at IS NULL", f.ownerID); n != beforeSessions || n == 0 {
		t.Errorf("冻结 X 不应影响其他用户会话，owner 活跃 %d", n)
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", adminToken, "", nil), http.StatusOK, "冻结 X 后管理员会话仍有效")

	// 冻结后无法再次登录：mock 与密码均 401，且不产生新会话/登录审计/注册审计。
	xSessionBefore := countRows(t, gdb, "auth_session", "user_id = ?", xID)
	xLoginBefore := f.countAudit(t, "auth.login", xID)
	xRegisterBefore := f.countAudit(t, "auth.register", xID)
	wMockLogin := e.login(t, e.freshIP(), map[string]any{"provider": "mock", "code": "freeze-u1"})
	if msg, _ := t06ExpectErr(t, wMockLogin, http.StatusUnauthorized, "UNAUTHENTICATED", "冻结用户 mock 登录"); msg != "登录状态已失效" {
		t.Errorf("冻结用户 mock 登录 message=%q", msg)
	}
	wPwdLogin := e.login(t, e.freshIP(), t06PasswordBody("frozen_t06", t06Password))
	if msg, _ := t06ExpectErr(t, wPwdLogin, http.StatusUnauthorized, "UNAUTHENTICATED", "冻结用户密码登录"); msg != "登录状态已失效" {
		t.Errorf("冻结用户密码登录 message=%q", msg)
	}
	if got := countRows(t, gdb, "auth_session", "user_id = ?", xID); got != xSessionBefore {
		t.Errorf("冻结用户登录失败不应签发会话: %d -> %d", xSessionBefore, got)
	}
	if got := f.countAudit(t, "auth.login", xID); got != xLoginBefore {
		t.Errorf("冻结用户登录失败不应写 auth.login: %d -> %d", xLoginBefore, got)
	}
	if got := f.countAudit(t, "auth.register", xID); got != xRegisterBefore {
		t.Errorf("冻结用户登录失败不应写 auth.register: %d -> %d", xRegisterBefore, got)
	}

	// 重复冻结 → 409。
	wAgain := f.do(t, "POST", "/v1/admin/users/"+xID+"/freeze", adminToken, freezeBody, nil)
	if msg, _ := t06ExpectErr(t, wAgain, http.StatusConflict, "CONFLICT", "重复冻结"); msg != "用户已处于冻结状态" {
		t.Errorf("重复冻结 message=%q", msg)
	}

	// ---- 解冻：权限校验与参数校验 ----
	wUnfNoAuth := f.do(t, "POST", "/v1/admin/users/"+xID+"/unfreeze", "", "{}", nil)
	if msg, _ := t06ExpectErr(t, wUnfNoAuth, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录解冻"); msg != "缺少认证令牌" {
		t.Errorf("未登录解冻 message=%q", msg)
	}
	wUnfCust := f.do(t, "POST", "/v1/admin/users/"+xID+"/unfreeze", f.tokens["customer"], "{}", nil)
	t06ExpectErr(t, wUnfCust, http.StatusForbidden, "FORBIDDEN", "顾客解冻用户")
	wUnfOwner := f.do(t, "POST", "/v1/admin/users/"+xID+"/unfreeze", ownerToken, "{}", nil)
	t06ExpectErr(t, wUnfOwner, http.StatusForbidden, "FORBIDDEN", "商户老板解冻用户")
	wUnfMissing := f.do(t, "POST", "/v1/admin/users/01MISSINGUSER0000000000000/unfreeze", adminToken, "{}", nil)
	if msg, _ := t06ExpectErr(t, wUnfMissing, http.StatusNotFound, "NOT_FOUND", "解冻不存在用户"); msg != "用户不存在" {
		t.Errorf("解冻不存在用户 message=%q", msg)
	}
	if n := countRows(t, gdb, "user", "id = ? AND status = 'frozen'", xID); n != 1 {
		t.Fatalf("解冻失败不应改变 X 状态")
	}

	// 解冻成功：状态恢复 active，旧令牌仍失效，重新登录可用。
	wUnfreeze := f.do(t, "POST", "/v1/admin/users/"+xID+"/unfreeze", adminToken, "{}", map[string]string{
		"X-Request-Id":    "REQ-T06-UNFREEZE-1",
		"X-Forwarded-For": "10.88.2.21",
	})
	t06ExpectStatus(t, wUnfreeze, http.StatusOK, "解冻用户")
	unfrozen := t06DecodeMap(t, wUnfreeze)
	if unfrozen["id"] != xID || unfrozen["status"] != "active" {
		t.Errorf("解冻响应异常: %v", unfrozen)
	}
	if n := countRows(t, gdb, "user", "id = ? AND status = 'active'", xID); n != 1 {
		t.Errorf("user.status 应恢复 active")
	}
	unfreezeEv := f.findAudit(t, "action = ? AND target_id = ?", "user.unfreeze", xID)
	if t05Str(unfreezeEv.ActorID) != f.adminID || t05Str(unfreezeEv.ActorRole) != "platform_admin" ||
		t05Str(unfreezeEv.ScopeType) != "platform" || t05Str(unfreezeEv.ScopeID) != "" ||
		t05Str(unfreezeEv.TargetType) != "user" || t05Str(unfreezeEv.RequestID) != "REQ-T06-UNFREEZE-1" || t05Str(unfreezeEv.IP) != "10.88.2.21" {
		t.Errorf("user.unfreeze 审计异常: actor=%q role=%q scope=%q/%q req=%q ip=%q",
			t05Str(unfreezeEv.ActorID), t05Str(unfreezeEv.ActorRole), t05Str(unfreezeEv.ScopeType), t05Str(unfreezeEv.ScopeID),
			t05Str(unfreezeEv.RequestID), t05Str(unfreezeEv.IP))
	}
	var unfreezeBefore map[string]any
	if err := json.Unmarshal(unfreezeEv.BeforeJSON, &unfreezeBefore); err != nil {
		t.Fatalf("user.unfreeze before_json 非法: %v (%s)", err, string(unfreezeEv.BeforeJSON))
	}
	unfreezeAfter := t05DecodeAuditAfter(t, unfreezeEv)
	if unfreezeBefore["status"] != "frozen" || unfreezeAfter["status"] != "active" {
		t.Errorf("user.unfreeze before/after 异常: before=%v after=%v", unfreezeBefore, unfreezeAfter)
	}
	// 旧令牌不会因解冻而恢复。
	for _, tok := range []string{xTokenA, xTokenB} {
		w := f.do(t, "GET", "/v1/auth/me", tok, "", nil)
		t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "解冻后旧令牌 /me")
	}
	// 重新登录成功，新会话可用。
	xNewToken, xNewBody := e.loginOK(t, map[string]any{"provider": "mock", "code": "freeze-u1"})
	if got := t06UserIDFromLoginBody(t, xNewBody); got != xID {
		t.Errorf("解冻后 mock 登录应复用 X=%s，实际 %s", xID, got)
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", xNewToken, "", nil), http.StatusOK, "解冻后重新登录 /me")
	xPwdToken, xPwdBody := e.loginOK(t, t06PasswordBody("frozen_t06", t06Password))
	if got := t06UserIDFromLoginBody(t, xPwdBody); got != xID {
		t.Errorf("解冻后密码登录应复用 X=%s，实际 %s", xID, got)
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", xPwdToken, "", nil), http.StatusOK, "解冻后密码登录 /me")

	// 再次解冻 → 409。
	wUnfAgain := f.do(t, "POST", "/v1/admin/users/"+xID+"/unfreeze", adminToken, "{}", nil)
	if msg, _ := t06ExpectErr(t, wUnfAgain, http.StatusConflict, "CONFLICT", "重复解冻"); msg != "用户未被冻结" {
		t.Errorf("重复解冻 message=%q", msg)
	}

	// 成功的冻结/解冻均写统一访问审计 http.post。
	qFreeze := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "http.post", f.adminID, "POST /v1/admin/users/:id/freeze")
	if qFreeze == nil || t05Str(qFreeze.TargetType) != "route" {
		t.Errorf("缺少 freeze 的 http.post 审计")
	}
	qFreezeAfter := t05DecodeAuditAfter(t, qFreeze)
	if qFreezeAfter["status"] != float64(http.StatusOK) || qFreezeAfter["route"] != "/v1/admin/users/:id/freeze" {
		t.Errorf("freeze http.post after 异常: %v", qFreezeAfter)
	}
	qUnfreeze := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "http.post", f.adminID, "POST /v1/admin/users/:id/unfreeze")
	if qUnfreeze == nil || t05Str(qUnfreeze.TargetType) != "route" {
		t.Errorf("缺少 unfreeze 的 http.post 审计")
	}
	qUnfreezeAfter := t05DecodeAuditAfter(t, qUnfreeze)
	if qUnfreezeAfter["status"] != float64(http.StatusOK) || qUnfreezeAfter["route"] != "/v1/admin/users/:id/unfreeze" {
		t.Errorf("unfreeze http.post after 异常: %v", qUnfreezeAfter)
	}
}

// TestT06IntegrationAccountFailureLimit 验证同账号连续失败 5 次 / 5 分钟触发 429 RATE_LIMITED：
// 第 6 次即使密码正确也被拒（且带 retry_after_seconds 与 Retry-After），不签发会话、不写登录审计；
// 不影响其他账号；窗口过后恢复；成功登录清零失败计数；不存在的账号同样受限不泄露账号存在性。
func TestT06IntegrationAccountFailureLimit(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb, clk := e.f, e.gdb, e.clk
	t06SeedPassword(t, gdb, f.custID, "fail_t06", t06Password)
	t06SeedPassword(t, gdb, f.ownerID, "other_t06", t06Password)

	const wrongPassword = "WrongPass!999"
	// st05Seed 预置了夹具用户的会话；以下比较的是失败尝试前后的增量。
	baseSessions := countRows(t, gdb, "auth_session", "user_id = ?", f.custID)
	baseLoginAudit := f.countAudit(t, "auth.login", f.custID)
	// ---- 连续 5 次错误密码（每次不同 IP，隔离单 IP 限流）→ 401 ----
	for i := 0; i < 5; i++ {
		w := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", wrongPassword))
		if msg, _ := t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("第 %d 次错误密码", i+1)); msg != "账号或密码错误" {
			t.Errorf("第 %d 次错误密码 message=%q", i+1, msg)
		}
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ?", f.custID); n != baseSessions {
		t.Fatalf("连续失败不应签发会话: %d -> %d", baseSessions, n)
	}
	if n := f.countAudit(t, "auth.login", f.custID); n != baseLoginAudit {
		t.Errorf("连续失败不应写 auth.login: %d -> %d", baseLoginAudit, n)
	}

	// ---- 第 6 次即使密码正确（新 IP）也 429 RATE_LIMITED，retry_after_seconds=300，Retry-After=300 ----
	wLimited := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", t06Password))
	msg, details := t06ExpectErr(t, wLimited, http.StatusTooManyRequests, "RATE_LIMITED", "账号失败超限后正确密码")
	if msg != "操作过于频繁，请稍后再试" {
		t.Errorf("账号限流 message=%q", msg)
	}
	if details == nil || details["retry_after_seconds"] != float64(300) {
		t.Errorf("账号限流 details=%v, want retry_after_seconds=300", details)
	}
	if got := wLimited.Header().Get("Retry-After"); got != "300" {
		t.Errorf("账号限流 Retry-After=%q, want 300", got)
	}
	if n := countRows(t, gdb, "auth_session", "user_id = ?", f.custID); n != baseSessions {
		t.Fatalf("限流期间不应签发会话（即使密码正确）: %d -> %d", baseSessions, n)
	}
	if n := f.countAudit(t, "auth.login", f.custID); n != baseLoginAudit {
		t.Errorf("限流期间不应写 auth.login: %d -> %d", baseLoginAudit, n)
	}

	// 其他账号不受影响。
	otherToken, otherBody := e.loginOK(t, t06PasswordBody("other_t06", t06Password))
	if got := t06UserIDFromLoginBody(t, otherBody); got != f.ownerID {
		t.Errorf("other_t06 应登录到 owner=%s，实际 %s", f.ownerID, got)
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", otherToken, "", nil), http.StatusOK, "其他账号会话可用")

	// ---- 推进到窗口之后（+5m+1s）→ 恢复正常 ----
	clk.Advance(5*time.Minute + time.Second)
	tokAfter, bodyAfter := e.loginOK(t, t06PasswordBody("fail_t06", t06Password))
	if got := t06UserIDFromLoginBody(t, bodyAfter); got != f.custID {
		t.Errorf("窗口过后应登录到 cust=%s，实际 %s", f.custID, got)
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", tokAfter, "", nil), http.StatusOK, "窗口过后会话可用")

	// ---- 成功登录清零失败计数：4 次失败 → 成功 → 再 4 次失败（仍可成功）→ 第 5 次失败后进入限流 ----
	for i := 0; i < 4; i++ {
		w := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", wrongPassword))
		t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("清零组第 %d 次失败", i+1))
	}
	// 4 次失败后正确密码仍可登录，并清零计数。
	e.loginOK(t, t06PasswordBody("fail_t06", t06Password))
	for i := 0; i < 4; i++ {
		w := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", wrongPassword))
		t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("清零后第 %d 次失败", i+1))
	}
	// 清零后 4 次失败仍未达阈值 → 正确密码可登录（再次清零）。
	e.loginOK(t, t06PasswordBody("fail_t06", t06Password))
	// 再来 5 次失败，触发限流。
	for i := 0; i < 5; i++ {
		w := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", wrongPassword))
		t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("触发组第 %d 次失败", i+1))
	}
	wLimited2 := e.login(t, e.freshIP(), t06PasswordBody("fail_t06", t06Password))
	if msg2, _ := t06ExpectErr(t, wLimited2, http.StatusTooManyRequests, "RATE_LIMITED", "清零组 5 次失败后"); msg2 != "操作过于频繁，请稍后再试" {
		t.Errorf("清零组限流 message=%q", msg2)
	}

	// ---- 不存在的账号：同样 5 次后 429（防止通过行为差异枚举账号） ----
	clk.Advance(5*time.Minute + time.Second)
	for i := 0; i < 5; i++ {
		w := e.login(t, e.freshIP(), t06PasswordBody("no_such_t06", wrongPassword))
		if msg3, _ := t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("不存在账号第 %d 次", i+1)); msg3 != "账号或密码错误" {
			t.Errorf("不存在账号第 %d 次 message=%q", i+1, msg3)
		}
	}
	wNoSuchLimited := e.login(t, e.freshIP(), t06PasswordBody("no_such_t06", wrongPassword))
	_, noSuchDetails := t06ExpectErr(t, wNoSuchLimited, http.StatusTooManyRequests, "RATE_LIMITED", "不存在账号第 6 次")
	if noSuchDetails == nil || noSuchDetails["retry_after_seconds"] != float64(300) {
		t.Errorf("不存在账号限流 details=%v, want 300", noSuchDetails)
	}
}

// TestT06IntegrationIPRateLimit 验证单 IP 登录限流 10 次 / 分钟：
// 第 11 次（即使凭据/授权码正确）返回 429 RATE_LIMITED + retry_after_seconds=60 + Retry-After=60，
// 且不签发会话、不建用户；其他 IP 不受影响；窗口过后恢复；
// provider 为空的请求在计入 IP 限流之前即被参数校验拒绝，不消耗配额。
func TestT06IntegrationIPRateLimit(t *testing.T) {
	e := t06Setup(t, nil)
	f, gdb, clk := e.f, e.gdb, e.clk
	const blockedIP = "10.99.0.7"

	// ---- 同一 IP 连续 10 次登录尝试（每次使用不同且不存在的账号，隔离账号失败限流，均为 401）----
	for i := 0; i < 10; i++ {
		w := e.login(t, blockedIP, t06PasswordBody(fmt.Sprintf("no_such_ip_t06_%d", i), "WrongPass!123"))
		if msg, _ := t06ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", fmt.Sprintf("IP 第 %d 次尝试", i+1)); msg != "账号或密码错误" {
			t.Errorf("IP 第 %d 次尝试 message=%q", i+1, msg)
		}
		if got := w.Header().Get("Retry-After"); got != "" {
			t.Errorf("IP 第 %d 次尝试不应带 Retry-After=%q", i+1, got)
		}
	}

	// ---- 第 11 次：使用可成功登录的 mock 授权码，仍被 IP 限流拦截 ----
	usersBefore := countRows(t, gdb, "user", "1 = 1")
	sessionsBefore := countRows(t, gdb, "auth_session", "1 = 1")
	registerBefore := f.countAudit(t, "auth.register", "")
	loginBefore := f.countAudit(t, "auth.login", "")
	wBlocked := e.login(t, blockedIP, map[string]any{"provider": "mock", "code": "ip-limit-user"})
	msg, details := t06ExpectErr(t, wBlocked, http.StatusTooManyRequests, "RATE_LIMITED", "IP 第 11 次尝试")
	if msg != "操作过于频繁，请稍后再试" {
		t.Errorf("IP 限流 message=%q", msg)
	}
	if details == nil || details["retry_after_seconds"] != float64(60) {
		t.Errorf("IP 限流 details=%v, want retry_after_seconds=60", details)
	}
	if got := wBlocked.Header().Get("Retry-After"); got != "60" {
		t.Errorf("IP 限流 Retry-After=%q, want 60", got)
	}
	if got := countRows(t, gdb, "user", "1 = 1"); got != usersBefore {
		t.Errorf("IP 限流不应创建用户: %d -> %d", usersBefore, got)
	}
	if got := countRows(t, gdb, "auth_session", "1 = 1"); got != sessionsBefore {
		t.Errorf("IP 限流不应签发会话: %d -> %d", sessionsBefore, got)
	}
	if got := f.countAudit(t, "auth.register", ""); got != registerBefore {
		t.Errorf("IP 限流不应写 auth.register: %d -> %d", registerBefore, got)
	}
	if got := f.countAudit(t, "auth.login", ""); got != loginBefore {
		t.Errorf("IP 限流不应写 auth.login: %d -> %d", loginBefore, got)
	}

	// 被限流 IP 的后续请求（包括已登录用户的刷新/登出路径不经过登录限流；此处仅验证登录）仍 429。
	wBlocked2 := e.login(t, blockedIP, map[string]any{"provider": "mock", "code": "ip-limit-user"})
	t06ExpectErr(t, wBlocked2, http.StatusTooManyRequests, "RATE_LIMITED", "被限流 IP 第 12 次尝试")

	// ---- 其他 IP 不受影响：同一 mock 授权码在新 IP 上正常登录 ----
	otherIP := e.freshIP()
	tokOther, bodyOther := e.loginOKFromIP(t, otherIP, map[string]any{"provider": "mock", "code": "ip-limit-user"})
	if t06UserIDFromLoginBody(t, bodyOther) == "" {
		t.Fatalf("新 IP 登录响应缺少 user.id")
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", tokOther, "", nil), http.StatusOK, "新 IP 会话可用")
	t06ExpectStatus(t, f.do(t, "POST", "/v1/auth/logout", tokOther, "", nil), http.StatusNoContent, "新 IP 会话登出")

	// ---- 窗口过后（+61s）同一 IP 恢复 ----
	clk.Advance(61 * time.Second)
	tokRecovered, bodyRecovered := e.loginOKFromIP(t, blockedIP, map[string]any{"provider": "mock", "code": "ip-limit-user"})
	if t06UserIDFromLoginBody(t, bodyRecovered) != t06UserIDFromLoginBody(t, bodyOther) {
		t.Errorf("窗口过后同一授权码应复用同一用户")
	}
	t06ExpectStatus(t, f.do(t, "GET", "/v1/auth/me", tokRecovered, "", nil), http.StatusOK, "恢复后会话可用")

	// ---- provider 为空：10 次 400 校验失败不消耗 IP 配额，随后合法登录成功 ----
	const validateIP = "10.99.0.8"
	for i := 0; i < 12; i++ {
		w := e.login(t, validateIP, map[string]any{"code": "x"})
		if msgV, detV := t06ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", fmt.Sprintf("空 provider 第 %d 次", i+1)); msgV != "provider 不能为空" || !t06HasFieldError(detV, "provider") {
			t.Errorf("空 provider 第 %d 次校验异常: msg=%q details=%v", i+1, msgV, detV)
		}
	}
	_, bodyValid := e.loginOKFromIP(t, validateIP, map[string]any{"provider": "mock", "code": "ip-limit-user"})
	if t06UserIDFromLoginBody(t, bodyValid) == "" {
		t.Fatalf("空 provider 后合法登录响应缺少 user.id")
	}
}

// TestT06IntegrationPIIHygiene 验证凭据与个人敏感信息不落库、不入审计、不进日志：
//   - auth_session 只存 token 的 SHA-256（64 位小写十六进制），不存在与明文令牌相等的哈希值；
//   - audit_log 全表任意字段均不含明文令牌、密码、手机号、openid/unionid/session_key、AppSecret、bcrypt 哈希；
//   - 身份绑定/解绑的 before/after 快照对 external_subject 脱敏（phone 掩码、其余为 sha256 短摘要）；
//   - 登录响应不回显 password_hash/明文密码/未掩码手机号，expires_at 为 RFC3339 UTC；
//   - 结构化访问日志每行合法 JSON，含 msg=http_request，user_id 为用户 ID 的不可逆短哈希而非原始 ID，
//     不含任何令牌、密码、手机号、openid/unionid/session_key、AppSecret 或 bcrypt 哈希。
func TestT06IntegrationPIIHygiene(t *testing.T) {
	reg := t06WeChatRegistry(t)
	e := t06Setup(t, reg)
	f, gdb, clk := e.f, e.gdb, e.clk
	t06SeedPassword(t, gdb, f.adminID, "admin_t06", t06Password)
	t06SeedPassword(t, gdb, f.custID, "hygiene_pwd_t06", t06Password)

	const (
		rawPhone = "13912345678"
		wrongPwd = "WrongPass!777"
	)

	// ---- 执行一组混合操作，覆盖登录/注册/绑定/解绑/冻结/解冻/失败尝试 ----
	tokens := map[string]string{}
	addToken := func(label, tok string) {
		if tok == "" {
			t.Fatalf("%s 令牌为空", label)
		}
		tokens[label] = tok
	}
	// 密码登录失败（401）
	wWrong := e.login(t, e.freshIP(), t06PasswordBody("hygiene_pwd_t06", wrongPwd))
	t06ExpectErr(t, wWrong, http.StatusUnauthorized, "UNAUTHENTICATED", "错误密码登录")
	// 管理员密码登录
	adminTok, adminBody := e.loginOK(t, t06PasswordBody("admin_t06", t06Password))
	addToken("admin", adminTok)
	// mock 首次登录（建用户 + auth.register + auth.login）
	mockTok, mockBody := e.loginOK(t, map[string]any{"provider": "mock", "code": "hygiene-mock-u1"})
	addToken("mock", mockTok)
	mockUserID := t06UserIDFromLoginBody(t, mockBody)
	// 微信首次登录（openid-1 / unionid-1 / session_key-1）
	wxTok, wxBody := e.loginOK(t, map[string]any{"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c1"})
	addToken("wechat", wxTok)
	wxUserID := t06UserIDFromLoginBody(t, wxBody)
	// 绑定手机号
	wBindPhone := t06PostJSON(t, f, "POST", "/v1/auth/bind", mockTok, map[string]any{
		"provider": "phone", "phone": rawPhone, "confirm_merge": true,
	}, map[string]string{"X-Request-Id": "REQ-T06-PII-1", "X-Forwarded-For": "10.88.9.9"})
	t06ExpectStatus(t, wBindPhone, http.StatusOK, "绑定手机号")
	phoneIdent, _ := t06DecodeMap(t, wBindPhone)["id"].(string)
	if phoneIdent == "" {
		t.Fatalf("绑定手机号响应缺少 id")
	}
	// 绑定微信 c2（openid-2）
	wBindWx := t06PostJSON(t, f, "POST", "/v1/auth/bind", mockTok, map[string]any{
		"provider": "wechat_miniapp", "app_id": t06WxAppID, "code": "c2", "confirm_merge": true,
	}, map[string]string{"X-Request-Id": "REQ-T06-PII-2", "X-Forwarded-For": "10.88.9.10"})
	t06ExpectStatus(t, wBindWx, http.StatusOK, "绑定微信身份")
	wxBindIdent, _ := t06DecodeMap(t, wBindWx)["id"].(string)
	if wxBindIdent == "" {
		t.Fatalf("绑定微信响应缺少 id")
	}
	// 解绑微信身份
	wUnbind := t06PostJSON(t, f, "DELETE", "/v1/auth/identities/"+wxBindIdent, mockTok, nil, map[string]string{
		"X-Request-Id": "REQ-T06-PII-3", "X-Forwarded-For": "10.88.9.11",
	})
	t06ExpectStatus(t, wUnbind, http.StatusNoContent, "解绑微信身份")
	// 冻结并解冻 mock 用户
	wFreeze := t06PostJSON(t, f, "POST", "/v1/admin/users/"+mockUserID+"/freeze", adminTok, map[string]any{"reason": "PII 检查"}, map[string]string{
		"X-Request-Id": "REQ-T06-PII-4", "X-Forwarded-For": "10.88.9.12",
	})
	t06ExpectStatus(t, wFreeze, http.StatusOK, "冻结用户")
	wUnfreeze := t06PostJSON(t, f, "POST", "/v1/admin/users/"+mockUserID+"/unfreeze", adminTok, map[string]any{}, map[string]string{
		"X-Request-Id": "REQ-T06-PII-5", "X-Forwarded-For": "10.88.9.13",
	})
	t06ExpectStatus(t, wUnfreeze, http.StatusOK, "解冻用户")
	// 解冻后重新登录并验证 /me（手机号为掩码），再登出 mock 用户
	mockTok2, _ := e.loginOK(t, map[string]any{"provider": "mock", "code": "hygiene-mock-u1"})
	addToken("mock2", mockTok2)
	wMe := f.do(t, "GET", "/v1/auth/me", mockTok2, "", nil)
	t06ExpectStatus(t, wMe, http.StatusOK, "解冻后 /me")
	var meResp struct {
		User map[string]any `json:"user"`
	}
	if err := json.Unmarshal(wMe.Body.Bytes(), &meResp); err != nil {
		t.Fatalf("解析 /me 失败: %v", err)
	}
	if pm, has := meResp.User["phone_masked"]; has && pm != nil && pm != "139****678" {
		t.Errorf("/me phone_masked 应为掩码: %v", pm)
	}
	if strings.Contains(wMe.Body.String(), rawPhone) {
		t.Errorf("/me 响应含原始手机号")
	}
	t06ExpectStatus(t, f.do(t, "POST", "/v1/auth/logout", mockTok2, "", nil), http.StatusNoContent, "登出 mock2")
	addToken("customer", f.tokens["customer"])

	// 敏感字面量清单（均不得出现在审计与日志中）。
	sensitive := []string{
		"13912345678", "openid-1", "union-1", "sk-1", "openid-2",
		t06WxSecret, t06Password, wrongPwd, "$2a$", "$2b$",
	}
	for _, tok := range tokens {
		sensitive = append(sensitive, tok)
	}
	// 夹具预置令牌同样不得出现在审计/日志中。
	for _, tok := range f.tokens {
		sensitive = append(sensitive, tok)
	}
	assertNoSensitive := func(scope, text string, extra ...string) {
		t.Helper()
		all := append(append([]string{}, sensitive...), extra...)
		for _, s := range all {
			if s == "" {
				continue
			}
			if strings.Contains(text, s) {
				t.Errorf("%s 出现敏感信息 %q: %s", scope, s, truncateForTest(text, 400))
			}
		}
	}

	// ---- 1. auth_session：token_hash 均为 64 位小写十六进制，且没有任何哈希等于明文令牌 ----
	var sessRows []t06SessionRow
	if err := gdb.Find(&sessRows).Error; err != nil {
		t.Fatalf("查询 auth_session 失败: %v", err)
	}
	if len(sessRows) == 0 {
		t.Fatalf("应存在 auth_session 记录")
	}
	for _, row := range sessRows {
		if !t06IsHex64(row.TokenHash) {
			t.Errorf("auth_session.token_hash 非 SHA-256 十六进制: %q (user=%s)", row.TokenHash, row.UserID)
		}
		if t06CountTokensMatching(t, gdb, row.TokenHash) != 1 {
			t.Errorf("token_hash 应唯一: %q", row.TokenHash)
		}
	}
	for label, tok := range tokens {
		if n := t06CountTokensMatching(t, gdb, tok); n != 0 {
			t.Errorf("auth_session 存在明文令牌 (%s)", label)
		}
		row := t06GetSessionByHash(t, gdb, app.HashToken(tok))
		if row.TokenHash == tok {
			t.Errorf("令牌 %s 的 token_hash 不得等于明文", label)
		}
	}
	// mock2 已登出：revoked_at 非空；其哈希仍只是摘要。
	mock2Row := t06GetSessionByHash(t, gdb, app.HashToken(mockTok2))
	if mock2Row.RevokedAt == nil {
		t.Errorf("登出后 mock2 会话应已吊销")
	}

	// ---- 2. audit_log：全表扫描任意字段 ----
	var audits []t05AuditRow
	if err := gdb.Order("id ASC").Find(&audits).Error; err != nil {
		t.Fatalf("查询 audit_log 失败: %v", err)
	}
	if len(audits) == 0 {
		t.Fatalf("应存在 audit_log 记录")
	}
	actions := map[string]int{}
	for _, a := range audits {
		actions[a.Action]++
		joined := strings.Join([]string{
			a.ID, a.ActorType, a.Action,
			t05Str(a.ActorID), t05Str(a.ActorRole), t05Str(a.ScopeType), t05Str(a.ScopeID),
			t05Str(a.TargetType), t05Str(a.TargetID), string(a.BeforeJSON), string(a.AfterJSON),
			t05Str(a.RequestID), t05Str(a.IP),
		}, "\n")
		assertNoSensitive("audit_log("+a.Action+")", joined)
	}
	for _, want := range []string{"auth.login", "auth.register", "auth.identity.bind", "auth.identity.unbind", "user.freeze", "user.unfreeze"} {
		if actions[want] == 0 {
			t.Errorf("audit_log 缺少 %s 记录", want)
		}
	}
	// 身份绑定/解绑快照：external_subject 已脱敏；before/after 中不得出现原始 subject。
	bindEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.bind", phoneIdent)
	bindAfter := t05DecodeAuditAfter(t, bindEv)
	if bindAfter["external_subject"] != t06ExpectedRedactedSubject("phone", rawPhone) || bindAfter["external_subject_redacted"] != true {
		t.Errorf("phone 绑定审计快照未脱敏: %v", bindAfter)
	}
	if strings.Contains(string(bindEv.AfterJSON), rawPhone) {
		t.Errorf("phone 绑定审计 after_json 含原始手机号")
	}
	wxBindEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.bind", wxBindIdent)
	wxBindAfter := t05DecodeAuditAfter(t, wxBindEv)
	if wxBindAfter["external_subject"] != t06ExpectedRedactedSubject("wechat_miniapp", "openid-2") || wxBindAfter["external_subject_redacted"] != true {
		t.Errorf("微信绑定审计快照未脱敏: %v", wxBindAfter)
	}
	if strings.Contains(string(wxBindEv.AfterJSON), "openid-2") {
		t.Errorf("微信绑定审计 after_json 含原始 openid")
	}
	unbindEv := f.findAudit(t, "action = ? AND target_id = ?", "auth.identity.unbind", wxBindIdent)
	if len(unbindEv.BeforeJSON) == 0 || len(unbindEv.AfterJSON) != 0 {
		t.Errorf("解绑审计 before/after 异常: before=%q after=%q", string(unbindEv.BeforeJSON), string(unbindEv.AfterJSON))
	}
	var unbindBefore map[string]any
	if err := json.Unmarshal(unbindEv.BeforeJSON, &unbindBefore); err != nil {
		t.Fatalf("解绑审计 before_json 非法: %v", err)
	}
	if unbindBefore["external_subject"] != t06ExpectedRedactedSubject("wechat_miniapp", "openid-2") || unbindBefore["external_subject_redacted"] != true {
		t.Errorf("解绑审计 before 快照未脱敏: %v", unbindBefore)
	}
	if strings.Contains(string(unbindEv.BeforeJSON), "openid-2") {
		t.Errorf("解绑审计 before_json 含原始 openid")
	}
	// 首次微信登录的 auth.register 与 auth.login 均不含 openid/unionid/昵称以外的原始身份标识。
	regEv := f.findAudit(t, "action = ? AND actor_id = ?", "auth.register", wxUserID)
	regAfter := t05DecodeAuditAfter(t, regEv)
	if _, has := regAfter["external_subject"]; has {
		t.Errorf("auth.register after 不应含 external_subject: %v", regAfter)
	}
	if _, has := regAfter["union_id"]; has {
		t.Errorf("auth.register after 不应含 union_id: %v", regAfter)
	}
	// 密码相关：用户/身份表仅存 bcrypt 哈希（cost 12），不得存明文密码。
	var credRows []struct {
		Provider       string
		CredentialJSON *string
	}
	if err := gdb.Raw("SELECT provider, credential_json FROM user_identity WHERE provider = 'password'").Scan(&credRows).Error; err != nil {
		t.Fatalf("查询 password 身份失败: %v", err)
	}
	if len(credRows) == 0 {
		t.Fatalf("应存在 password 身份")
	}
	for _, cr := range credRows {
		cred := ""
		if cr.CredentialJSON != nil {
			cred = *cr.CredentialJSON
		}
		if !strings.Contains(cred, "$2a$12$") && !strings.Contains(cred, "$2b$12$") {
			t.Errorf("password 身份凭据不是 bcrypt cost 12: %s", cred)
		}
		if strings.Contains(cred, t06Password) || strings.Contains(cred, wrongPwd) {
			t.Errorf("password 身份凭据含明文密码")
		}
	}
	// user_identity 中 phone 身份存手机号（业务必需）但审计/日志中不出现；wechat 身份的 openid 仅存于身份表。
	if n := countRows(t, gdb, "user_identity", "provider = 'phone' AND external_subject = ?", rawPhone); n != 1 {
		t.Errorf("phone 身份应保存原始手机号用于登录识别，实际 %d", n)
	}

	// ---- 3. 登录响应：不回显凭据/原始手机号；expires_at 为 RFC3339 UTC ----
	loginSensitive := []string{"13912345678", "openid-1", "union-1", "sk-1", "openid-2", t06WxSecret, t06Password, wrongPwd, "$2a$", "$2b$", "password_hash", "credential_json"}
	for label, body := range map[string]map[string]any{"admin": adminBody, "mock": mockBody, "wechat": wxBody} {
		raw, _ := json.Marshal(body)
		for _, s := range loginSensitive {
			if strings.Contains(string(raw), s) {
				t.Errorf("登录响应 %s 出现敏感信息 %q: %s", label, s, truncateForTest(string(raw), 300))
			}
		}
		if _, has := body["password_hash"]; has {
			t.Errorf("登录响应 %s 不应含 password_hash", label)
		}
		exp, _ := body["expires_at"].(string)
		parsed, err := time.Parse(time.RFC3339, exp)
		if err != nil || !strings.HasSuffix(exp, "Z") || !parsed.Equal(clk.Now().Add(30*24*time.Hour)) {
			t.Errorf("登录响应 %s expires_at 异常: %q (err=%v)", label, exp, err)
		}
	}

	// ---- 4. 结构化访问日志 ----
	lines := strings.Split(strings.TrimSpace(e.logs.String()), "\n")
	if len(lines) == 0 || (len(lines) == 1 && lines[0] == "") {
		t.Fatalf("应产生访问日志")
	}
	httpRequestLines := 0
	sawHashedUser := false
	userIDs := map[string]string{"admin": f.adminID, "mock": mockUserID, "wechat": wxUserID}
	hashedIDs := map[string]string{}
	for lbl, id := range userIDs {
		hashedIDs[httpapi.HashUserID(id)] = lbl
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("日志第 %d 行不是合法 JSON: %v (%s)", i+1, err, truncateForTest(line, 200))
		}
		if rec["msg"] != "http_request" {
			t.Errorf("日志第 %d 行 msg=%v，应为 http_request", i+1, rec["msg"])
		}
		httpRequestLines++
		assertNoSensitive("访问日志", line, mockUserID, wxUserID, f.adminID, f.custID)
		// 允许出现 user_id 的短哈希。
		for h := range hashedIDs {
			if rec["user_id"] == h {
				sawHashedUser = true
			}
		}
		// 绝不能出现原始用户 ID。
		for _, rawID := range append([]string{f.adminID, f.custID}, mockUserID, wxUserID) {
			if strings.Contains(line, rawID) {
				t.Errorf("访问日志第 %d 行含原始用户 ID: %s", i+1, truncateForTest(line, 200))
			}
		}
		if uid, ok := rec["user_id"].(string); ok && uid != "" {
			if !t06IsHex64(uid + strings.Repeat("0", 52)) {
				t.Errorf("日志第 %d 行 user_id 非十六进制短哈希: %q", i+1, uid)
			}
			if len(uid) != 12 {
				t.Errorf("日志第 %d 行 user_id 长度=%d，应为 12 位短哈希", i+1, len(uid))
			}
		}
	}
	if httpRequestLines == 0 {
		t.Errorf("日志中无 http_request 记录")
	}
	if !sawHashedUser {
		t.Errorf("访问日志中应出现已认证用户的 user_id 短哈希")
	}
	// 日志不得包含任何 Authorization 头/请求体字段名值。
	for _, forbidden := range []string{"Authorization", "Bearer ", "access_token\"", "password\":", "password_hash"} {
		if strings.Contains(e.logs.String(), forbidden) {
			t.Errorf("访问日志含凭据相关内容 %q", forbidden)
		}
	}
}

// truncateForTest 截断长文本用于错误输出。
func truncateForTest(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
