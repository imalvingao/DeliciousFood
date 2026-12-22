package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
)

// t05ID 生成 T05 集成测试专用确定性 ID（CHAR(26)）。
func t05ID(n int) string { return fmt.Sprintf("01ITT05MIDDLEWARE%09d", n) }

// t05AuditRow 是 audit_log 的只读投影（audit.Event 不是 gorm 模型，不能直接用于 Find/First）。
type t05AuditRow struct {
	ID         string    `gorm:"column:id;primaryKey"`
	ActorID    *string   `gorm:"column:actor_id"`
	ActorType  string    `gorm:"column:actor_type"`
	ActorRole  *string   `gorm:"column:actor_role"`
	ScopeType  *string   `gorm:"column:scope_type"`
	ScopeID    *string   `gorm:"column:scope_id"`
	Action     string    `gorm:"column:action"`
	TargetType *string   `gorm:"column:target_type"`
	TargetID   *string   `gorm:"column:target_id"`
	BeforeJSON []byte    `gorm:"column:before_json"`
	AfterJSON  []byte    `gorm:"column:after_json"`
	RequestID  *string   `gorm:"column:request_id"`
	IP         *string   `gorm:"column:ip"`
	CreatedAt  time.Time `gorm:"column:created_at"`
	UpdatedAt  time.Time `gorm:"column:updated_at"`
}

// TableName 返回 audit_log 表名。
func (t05AuditRow) TableName() string { return "audit_log" }

type t05Fixture struct {
	gdb        *gorm.DB
	router     http.Handler
	platformID string
	cityID     string
	city2ID    string
	merchantID string
	merchant2  string
	adminID    string
	operatorID string
	agentID    string
	agent2ID   string
	ownerID    string
	staffID    string
	custID     string
	frozenID   string
	tokens     map[string]string
}

// t05IssueToken 插入 auth_session 并返回明文 token。
func t05IssueToken(t *testing.T, gdb *gorm.DB, userID, token, clientType string) {
	t.Helper()
	now := time.Now().UTC()
	mustExec(t, gdb,
		`INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ouNewID(t, gdb), userID, app.HashToken(token), clientType, now.Add(24*time.Hour), now, now)
}

func t05Seed(t *testing.T, gdb *gorm.DB, now time.Time) *t05Fixture {
	t.Helper()
	f := &t05Fixture{
		gdb:        gdb,
		platformID: t05ID(1),
		cityID:     t05ID(2),
		city2ID:    t05ID(3),
		merchantID: t05ID(4),
		merchant2:  t05ID(5),
		adminID:    t05ID(11),
		operatorID: t05ID(12),
		agentID:    t05ID(13),
		agent2ID:   t05ID(14),
		ownerID:    t05ID(15),
		staffID:    t05ID(16),
		custID:     t05ID(17),
		frozenID:   t05ID(18),
	}
	ts := now.UTC()
	mustExec(t, gdb, `INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, 'TEST_平台', 'active', ?, ?)`, f.platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_CITY1', 'TEST_城市一', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.cityID, f.platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_CITY2', 'TEST_城市二', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.city2ID, f.platformID, ts, ts)

	// frozenID 初始必须是 active：token 在冻结前应有效，才能验证冻结动作撤销其全部 session。
	for _, u := range []struct {
		id     string
		name   string
		status string
	}{
		{f.adminID, "TEST_管理员", "active"},
		{f.operatorID, "TEST_城市运营", "active"},
		{f.agentID, "TEST_城市代理", "active"},
		{f.agent2ID, "TEST_城市代理二", "active"},
		{f.ownerID, "TEST_商户老板", "active"},
		{f.staffID, "TEST_商户员工", "active"},
		{f.custID, "TEST_顾客", "active"},
		{f.frozenID, "TEST_待冻结用户", "active"},
	} {
		mustExec(t, gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`, u.id, u.status, u.name, ts, ts)
	}

	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_代理一', 'active', ?, ?)`, f.agentID, f.platformID, f.agentID, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_代理二', 'active', ?, ?)`, f.agent2ID, f.platformID, f.agent2ID, ts, ts)
	// agent_city.valid_from 早于真实当前时间，保证 HasActiveAgentCity 判定有效。
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`,
		t05ID(21), f.agentID, f.cityID, ts.Add(-time.Hour), f.adminID, ts, ts)
	// agent2 仅拥有 city2 的代理权，city1 无权（用于 agent_city_inactive 分支）。
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`,
		t05ID(22), f.agent2ID, f.city2ID, ts.Add(-time.Hour), f.adminID, ts, ts)

	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户一', 'active', ?, ?)`, f.merchantID, f.platformID, f.cityID, f.ownerID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户二', 'active', ?, ?)`, f.merchant2, f.platformID, f.city2ID, f.adminID, ts, ts)

	grant := func(n int, userID, role, scopeType, scopeID, perms string) {
		permsArg := any(nil)
		if perms != "" {
			permsArg = perms
		}
		mustExec(t, gdb,
			`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
			t05ID(n), userID, role, scopeType, scopeID, permsArg, f.adminID, ts, ts, ts)
	}
	grant(31, f.adminID, authz.RolePlatformAdmin, authz.ScopePlatform, "", "")
	grant(32, f.operatorID, authz.RoleCityOperator, authz.ScopeCity, f.cityID, "")
	grant(33, f.agentID, authz.RoleCityAgent, authz.ScopeCity, f.cityID, "")
	// agent2 仅被授予 city1 的 city_agent 角色，但其 agent_city 仅覆盖 city2 → 触发 agent_city_inactive。
	grant(34, f.agent2ID, authz.RoleCityAgent, authz.ScopeCity, f.cityID, "")
	grant(35, f.ownerID, authz.RoleMerchantOwner, authz.ScopeMerchant, f.merchantID, "")
	grant(36, f.staffID, authz.RoleMerchantStaff, authz.ScopeMerchant, f.merchantID, "")
	grant(37, f.frozenID, authz.RoleMerchantOwner, authz.ScopeMerchant, f.merchantID, "")

	tokens := map[string]string{
		"admin":    "TEST_T05_TOK_ADMIN",
		"operator": "TEST_T05_TOK_OPERATOR",
		"agent":    "TEST_T05_TOK_AGENT",
		"agent2":   "TEST_T05_TOK_AGENT2",
		"owner":    "TEST_T05_TOK_OWNER",
		"staff":    "TEST_T05_TOK_STAFF",
		"customer": "TEST_T05_TOK_CUSTOMER",
		"frozen":   "TEST_T05_TOK_FROZEN",
	}
	f.tokens = tokens
	t05IssueToken(t, gdb, f.adminID, tokens["admin"], "admin")
	t05IssueToken(t, gdb, f.operatorID, tokens["operator"], "admin")
	t05IssueToken(t, gdb, f.agentID, tokens["agent"], "admin")
	t05IssueToken(t, gdb, f.agent2ID, tokens["agent2"], "admin")
	t05IssueToken(t, gdb, f.ownerID, tokens["owner"], "merchant")
	t05IssueToken(t, gdb, f.staffID, tokens["staff"], "merchant")
	t05IssueToken(t, gdb, f.custID, tokens["customer"], "customer")
	t05IssueToken(t, gdb, f.frozenID, tokens["frozen"], "merchant")

	// 使用站点白名单关闭（默认开启会拦截顾客写操作；白名单用例单独开启验证）。
	if err := gdb.Exec(
		`INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, updated_by, created_at, updated_at) VALUES (?, 'platform', '', ?, 0, 0, 1, ?, ?, ?)`,
		ouNewID(t, gdb), featureflag.PilotWhitelistOnly, f.adminID, ts, ts).Error; err != nil {
		t.Fatalf("seed pilot.whitelist_only=false 失败: %v", err)
	}

	f.router = t05BuildRouter(t, gdb)
	return f
}

func t05BuildRouter(t *testing.T, gdb *gorm.DB) http.Handler {
	t.Helper()
	resolver := featureflag.NewResolver(gdb, nil)
	return httpapi.NewRouter(httpapi.Deps{
		DB:           gdb,
		Server:       app.NewServer(app.ServerDeps{DB: gdb}),
		Auth:         app.NewSessionResolver(gdb),
		Authorizer:   authz.NewDBAuthorizer(gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(gdb, resolver),
		Audit:        gdb,
	})
}

func (f *t05Fixture) do(t *testing.T, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req)
	return w
}

func t05DecodeErr(t *testing.T, w *httptest.ResponseRecorder) (code string, details map[string]any) {
	t.Helper()
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("解析错误响应失败: %v body=%s", err, w.Body.String())
	}
	return body.Error.Code, body.Error.Details
}

func (f *t05Fixture) countAudit(t *testing.T, action, actorID string) int64 {
	t.Helper()
	var n int64
	q := f.gdb.Model(&t05AuditRow{}).Where("action = ?", action)
	if actorID != "" {
		q = q.Where("actor_id = ?", actorID)
	}
	if err := q.Count(&n).Error; err != nil {
		t.Fatalf("统计审计日志失败: %v", err)
	}
	return n
}

// findAudit 查询满足条件的最新一条审计记录（按 id DESC，ULID 单调递增）。
func (f *t05Fixture) findAudit(t *testing.T, where string, args ...any) *t05AuditRow {
	t.Helper()
	var row t05AuditRow
	if err := f.gdb.Model(&t05AuditRow{}).Where(where, args...).Order("id DESC").Take(&row).Error; err != nil {
		t.Fatalf("查询审计日志失败 (where=%s): %v", where, err)
	}
	return &row
}

// decodeAuditAfter 将审计记录的 after_json 解析为 map。
func t05DecodeAuditAfter(t *testing.T, row *t05AuditRow) map[string]any {
	t.Helper()
	if len(row.AfterJSON) == 0 {
		t.Fatalf("audit after_json 为空: id=%s action=%s", row.ID, row.Action)
	}
	var m map[string]any
	if err := json.Unmarshal(row.AfterJSON, &m); err != nil {
		t.Fatalf("audit after_json 非法: %v (%s)", err, string(row.AfterJSON))
	}
	return m
}

func t05Str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// t05ExtractID 从 JSON 响应中提取 id。
func t05ExtractID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, w.Body.String())
	}
	id, _ := obj["id"].(string)
	if id == "" {
		t.Fatalf("响应缺少 id: %s", w.Body.String())
	}
	return id
}

// t05FlagResp 是 PUT/kill/rollback 开关响应的投影（API 用 global 表示 DB platform）。
type t05FlagResp struct {
	ID         string `json:"id"`
	ScopeType  string `json:"scope_type"`
	ScopeID    string `json:"scope_id"`
	FeatureKey string `json:"feature_key"`
	Enabled    bool   `json:"enabled"`
	Version    int    `json:"version"`
}

func t05DecodeFlag(t *testing.T, w *httptest.ResponseRecorder) t05FlagResp {
	t.Helper()
	var out t05FlagResp
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析开关响应失败: %v body=%s", err, w.Body.String())
	}
	return out
}

// t05PutFlag 通过管理接口写入功能开关（global 不带 scope_id）。
func (f *t05Fixture) t05PutFlag(t *testing.T, scopeType, scopeID, key string, enabled bool, reason string) *httptest.ResponseRecorder {
	t.Helper()
	var body string
	if scopeType == "global" {
		body = fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":%q}`, key, enabled, reason)
	} else {
		body = fmt.Sprintf(`{"scope_type":%q,"scope_id":%q,"feature_key":%q,"enabled":%v,"reason":%q}`, scopeType, scopeID, key, enabled, reason)
	}
	return f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], body, nil)
}

// t05ExpectNotFeatureDisabled 断言响应不是 403 FEATURE_DISABLED（bypass 路由应继续到达 handler）。
func t05ExpectNotFeatureDisabled(t *testing.T, w *httptest.ResponseRecorder, label string) {
	t.Helper()
	if w.Code == http.StatusForbidden {
		if c, _ := t05DecodeErr(t, w); c == "FEATURE_DISABLED" {
			t.Errorf("%s 不应被功能开关拒绝: %s", label, w.Body.String())
		}
	}
	if w.Code >= 500 && w.Code != http.StatusNotImplemented {
		t.Errorf("%s 出现意外 5xx: status=%d body=%s", label, w.Code, w.Body.String())
	}
}

// TestT05IntegrationAuthzMatrixAndAudit 覆盖权限矩阵、越权审计、冻结用户撤销 session 的端到端链路。
func TestT05IntegrationAuthzMatrixAndAudit(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	type step struct {
		name        string
		method      string
		path        string
		token       string
		body        string
		wantStatus  int
		wantCode    string
		wantReason  string
		auditRoute  string // 路由模板（参数化路径审计记录的是路由模板；默认等于 path）
		actorID     string
		actorRole   string
		permission  string
		roles       []string
		expectAudit string
	}
	steps := []step{
		{name: "admin lists flags allowed", method: "GET", path: "/v1/admin/feature-flags", token: f.tokens["admin"], wantStatus: 200},
		{
			name: "customer forbidden on admin flags", method: "GET", path: "/v1/admin/feature-flags", token: f.tokens["customer"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.custID, actorRole: authz.RoleCustomer,
			permission: authz.PermFlagManage, roles: []string{authz.RolePlatformAdmin}, expectAudit: "authz.denied",
		},
		{
			name: "owner forbidden on admin dashboard", method: "GET", path: "/v1/admin/dashboard", token: f.tokens["owner"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.ownerID, actorRole: authz.RoleMerchantOwner,
			roles: []string{authz.RolePlatformAdmin}, expectAudit: "authz.denied",
		},
		{
			name: "operator forbidden on admin users", method: "GET", path: "/v1/admin/users", token: f.tokens["operator"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.operatorID, actorRole: authz.RoleCityOperator,
			roles: []string{authz.RolePlatformAdmin}, expectAudit: "authz.denied",
		},
		{
			name: "agent forbidden on admin agents", method: "GET", path: "/v1/admin/agents", token: f.tokens["agent"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.agentID, actorRole: authz.RoleCityAgent,
			roles: []string{authz.RolePlatformAdmin}, expectAudit: "authz.denied",
		},
		{
			name: "staff forbidden on session create (permission missing)", method: "POST", path: "/v1/merchant/sessions", token: f.tokens["staff"], body: `{}`,
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "permission_missing", actorID: f.staffID, actorRole: authz.RoleMerchantStaff,
			permission: authz.PermSessionEdit, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, expectAudit: "authz.denied",
		},
		{
			name: "owner forbidden on agent dashboard", method: "GET", path: "/v1/agent/dashboard", token: f.tokens["owner"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.ownerID, actorRole: authz.RoleMerchantOwner,
			roles: []string{authz.RoleCityOperator, authz.RoleCityAgent}, expectAudit: "authz.denied",
		},
		{
			name: "agent2 inactive city forbidden on agent dashboard", method: "GET", path: "/v1/agent/dashboard", token: f.tokens["agent2"],
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "agent_city_inactive", actorID: f.agent2ID, actorRole: authz.RoleCityAgent,
			roles: []string{authz.RoleCityOperator, authz.RoleCityAgent}, expectAudit: "authz.denied",
		},
		{name: "no token on merchant route 401", method: "GET", path: "/v1/merchant/sessions", wantStatus: 401, wantCode: "UNAUTHENTICATED"},
		{name: "owner profile patch succeeds", method: "PATCH", path: "/v1/merchant/profile", token: f.tokens["owner"], body: `{"name":"TEST_新名字"}`, wantStatus: 200},
		{name: "owner list sessions reaches handler 200", method: "GET", path: "/v1/merchant/sessions", token: f.tokens["owner"], wantStatus: 200},
		{name: "staff list sessions reaches handler 200", method: "GET", path: "/v1/merchant/sessions", token: f.tokens["staff"], wantStatus: 200},
		{name: "staff redemption uses default trade.redeem permission", method: "POST", path: "/v1/merchant/redemptions", token: f.tokens["staff"], body: `{}`, wantStatus: 400, wantCode: "VALIDATION_FAILED"},
		{
			name: "staff forbidden on merchant profile patch (owner only)", method: "PATCH", path: "/v1/merchant/profile", token: f.tokens["staff"], body: `{"name":"TEST_x"}`,
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "no_grant", actorID: f.staffID, actorRole: authz.RoleMerchantStaff,
			roles: []string{authz.RoleMerchantOwner}, expectAudit: "authz.denied",
		},
		{
			name: "staff forbidden on content edit (permission missing)", method: "PATCH", path: "/v1/merchant/contents/" + t05ID(900), token: f.tokens["staff"], body: `{}`,
			wantStatus: 403, wantCode: "FORBIDDEN", wantReason: "permission_missing", auditRoute: "/v1/merchant/contents/:id", actorID: f.staffID, actorRole: authz.RoleMerchantStaff,
			permission: authz.PermContentPublish, roles: []string{authz.RoleMerchantOwner, authz.RoleMerchantStaff}, expectAudit: "authz.denied",
		},
		{name: "customer list bookings reaches handler 200", method: "GET", path: "/v1/bookings", token: f.tokens["customer"], wantStatus: 200},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			before := int64(0)
			if s.expectAudit != "" {
				before = f.countAudit(t, s.expectAudit, s.actorID)
			}
			w := f.do(t, s.method, s.path, s.token, s.body, nil)
			if w.Code != s.wantStatus {
				t.Fatalf("status=%d body=%s, want %d", w.Code, w.Body.String(), s.wantStatus)
			}
			if s.wantCode != "" {
				code, _ := t05DecodeErr(t, w)
				if code != s.wantCode {
					t.Errorf("code=%q, want %q", code, s.wantCode)
				}
			}
			if s.expectAudit == "" {
				return
			}
			after := f.countAudit(t, s.expectAudit, s.actorID)
			if after <= before {
				t.Fatalf("越权尝试未写入审计: action=%s actor=%s", s.expectAudit, s.actorID)
			}
			auditRoute := s.auditRoute
			if auditRoute == "" {
				auditRoute = s.path
			}
			ev := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", s.expectAudit, s.actorID, s.method+" "+auditRoute)
			if got := t05Str(ev.ActorRole); got != s.actorRole {
				t.Errorf("actor_role=%q, want %q", got, s.actorRole)
			}
			if got := t05Str(ev.TargetType); got != "route" {
				t.Errorf("target_type=%q, want route", got)
			}
			if got, want := t05Str(ev.TargetID), s.method+" "+auditRoute; got != want {
				t.Errorf("target_id=%q, want %q", got, want)
			}
			if ev.CreatedAt.IsZero() {
				t.Errorf("created_at 缺失")
			}
			if t05Str(ev.RequestID) == "" {
				t.Errorf("request_id 缺失")
			}
			if t05Str(ev.ScopeType) != "" || ev.ScopeID != nil {
				t.Errorf("路由级 authz.denied 不应带 scope: type=%q id=%v", t05Str(ev.ScopeType), ev.ScopeID)
			}
			afterMap := t05DecodeAuditAfter(t, ev)
			if afterMap["reason"] != s.wantReason {
				t.Errorf("after.reason=%v, want %q", afterMap["reason"], s.wantReason)
			}
			if afterMap["method"] != s.method || afterMap["route"] != auditRoute {
				t.Errorf("after method/route=%v/%v, want %s/%s", afterMap["method"], afterMap["route"], s.method, auditRoute)
			}
			if afterMap["permission"] != s.permission {
				t.Errorf("after.permission=%v, want %q", afterMap["permission"], s.permission)
			}
			gotRoles, _ := afterMap["roles"].([]any)
			if len(gotRoles) != len(s.roles) {
				t.Errorf("after.roles=%v, want %v", afterMap["roles"], s.roles)
			} else {
				for i, r := range s.roles {
					if gotRoles[i] != r {
						t.Errorf("after.roles[%d]=%v, want %q", i, gotRoles[i], r)
					}
				}
			}
		})
	}

	// admin 列表响应：包含 seeded pilot.whitelist_only（global -> DB platform，version 1，enabled=false）。
	wList := f.do(t, "GET", "/v1/admin/feature-flags", f.tokens["admin"], "", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("admin list flags status=%d body=%s", wList.Code, wList.Body.String())
	}
	var listed []t05FlagResp
	if err := json.Unmarshal(wList.Body.Bytes(), &listed); err != nil {
		t.Fatalf("解析开关列表失败: %v", err)
	}
	foundSeed := false
	for _, fl := range listed {
		if fl.FeatureKey == featureflag.PilotWhitelistOnly && fl.ScopeType == "global" && fl.ScopeID == "" && !fl.Enabled && fl.Version == 1 {
			foundSeed = true
		}
	}
	if !foundSeed {
		t.Errorf("admin 开关列表未包含 seeded pilot.whitelist_only (global/platform): %s", wList.Body.String())
	}

	// 被拒绝的请求不得写入业务 HTTP 访问审计（仅 authz.denied）。
	if n := f.countAudit(t, "http.post", f.staffID); n != 0 {
		t.Errorf("被拒绝的 staff POST 不应写入 http.post 审计，实际 %d 条", n)
	}
	if n := f.countAudit(t, "http.get", f.custID); n != 0 {
		t.Errorf("被拒绝的顾客 GET 不应写入 http.get 审计，实际 %d 条", n)
	}
	// 未认证请求也不得写 authz.denied（401 在 Auth 中间件阶段返回）。
	var unauthDenied int64
	if err := gdb.Model(&t05AuditRow{}).Where("action = ? AND target_id = ?", "authz.denied", "GET /v1/merchant/sessions").Count(&unauthDenied).Error; err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if unauthDenied != 0 {
		t.Errorf("无 token 401 不应写 authz.denied，实际 %d 条", unauthDenied)
	}

	// owner PATCH /v1/merchant/profile 成功：DB 商户名更新 + 写 http.patch 与 merchant.update 审计。
	var merchantName string
	if err := gdb.Raw("SELECT name FROM merchant WHERE id = ?", f.merchantID).Scan(&merchantName).Error; err != nil {
		t.Fatalf("查询商户名失败: %v", err)
	}
	if merchantName != "TEST_新名字" {
		t.Errorf("merchant.name=%q, want TEST_新名字", merchantName)
	}

	// 冻结用户：撤销其全部 session，旧 token 立即 401。
	wFreeze := f.do(t, "POST", "/v1/admin/users/"+f.frozenID+"/freeze", f.tokens["admin"], `{"reason":"TEST_风控冻结"}`, nil)
	if wFreeze.Code != http.StatusOK {
		t.Fatalf("冻结用户失败: status=%d body=%s", wFreeze.Code, wFreeze.Body.String())
	}
	var active int64
	if err := gdb.Table("auth_session").Where("user_id = ? AND revoked_at IS NULL", f.frozenID).Count(&active).Error; err != nil {
		t.Fatalf("查询会话失败: %v", err)
	}
	if active != 0 {
		t.Errorf("冻结后仍有 %d 个活跃 session，期望 0（撤销全部 session）", active)
	}
	wFrozen := f.do(t, "GET", "/v1/merchant/sessions", f.tokens["frozen"], "", nil)
	if wFrozen.Code != http.StatusUnauthorized {
		t.Fatalf("冻结用户旧 token status=%d body=%s, want 401", wFrozen.Code, wFrozen.Body.String())
	}
	if code, _ := t05DecodeErr(t, wFrozen); code != "UNAUTHENTICATED" {
		t.Errorf("冻结用户 code=%q, want UNAUTHENTICATED", code)
	}
	if n := f.countAudit(t, "user.freeze", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 user.freeze")
	}

	// 解冻后旧 token 仍无效（session 已撤销，不可复活）。
	wUnfreeze := f.do(t, "POST", "/v1/admin/users/"+f.frozenID+"/unfreeze", f.tokens["admin"], `{}`, nil)
	if wUnfreeze.Code != http.StatusOK {
		t.Fatalf("解冻失败: %d %s", wUnfreeze.Code, wUnfreeze.Body.String())
	}
	wAfterUnfreeze := f.do(t, "GET", "/v1/merchant/sessions", f.tokens["frozen"], "", nil)
	if wAfterUnfreeze.Code != http.StatusUnauthorized {
		t.Fatalf("解冻后旧 token 仍应 401，实际 %d body=%s", wAfterUnfreeze.Code, wAfterUnfreeze.Body.String())
	}
}

// TestT05IntegrationRevokeGrantImmediate 验证撤销授权即时生效（无需重新登录，下一次请求即 403）。
func TestT05IntegrationRevokeGrantImmediate(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	// 撤销前 owner 拥有商户角色，可通过授权进入 handler（T09 已实现 → 200 空分页）。
	w := f.do(t, "GET", "/v1/merchant/sessions", f.tokens["owner"], "", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("撤销前 owner status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	// 通过管理接口撤销 owner 的 role_grant。
	wRevoke := f.do(t, "POST", "/v1/admin/role-grants/"+t05ID(35)+"/revoke", f.tokens["admin"], `{"reason":"TEST_撤销授权"}`, nil)
	if wRevoke.Code != http.StatusOK {
		t.Fatalf("撤销授权失败: status=%d body=%s", wRevoke.Code, wRevoke.Body.String())
	}
	var status string
	if err := gdb.Raw("SELECT status FROM role_grant WHERE id = ?", t05ID(35)).Scan(&status).Error; err != nil {
		t.Fatalf("查询授权状态失败: %v", err)
	}
	if status != "revoked" {
		t.Errorf("role_grant.status=%q, want revoked", status)
	}
	// 旧 token 立即失去商户权限（session 仍有效 → 角色回落到默认 customer → no_grant）。
	wDenied := f.do(t, "GET", "/v1/merchant/sessions", f.tokens["owner"], "", nil)
	if wDenied.Code != http.StatusForbidden {
		t.Fatalf("撤销后 owner status=%d body=%s, want 403 FORBIDDEN", wDenied.Code, wDenied.Body.String())
	}
	if code, _ := t05DecodeErr(t, wDenied); code != "FORBIDDEN" {
		t.Errorf("撤销后 code=%q, want FORBIDDEN", code)
	}
	denied := f.findAudit(t, "action = ? AND actor_id = ?", "authz.denied", f.ownerID)
	if got := t05Str(denied.ActorRole); got != authz.RoleCustomer {
		t.Errorf("撤销后 authz.denied actor_role=%q, want customer", got)
	}
	if after := t05DecodeAuditAfter(t, denied); after["reason"] != "no_grant" {
		t.Errorf("撤销后 authz.denied reason=%v, want no_grant", after["reason"])
	}
	if n := f.countAudit(t, "role_grant.revoke", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 role_grant.revoke")
	}
	revokeAudit := f.findAudit(t, "action = ? AND actor_id = ?", "role_grant.revoke", f.adminID)
	if got := t05Str(revokeAudit.TargetID); got != t05ID(35) {
		t.Errorf("role_grant.revoke target_id=%q, want %q", got, t05ID(35))
	}
}

// TestT05IntegrationFeaturePriorityKillBypass 覆盖开关优先级 merchant>city>platform、killed 最高优先、
// bypass_on_disable、回滚/历史与参数校验。
func TestT05IntegrationFeaturePriorityKillBypass(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	// ---------- (a) 平台关闭 trade.payment：创建被拒、权利保留路由放行、无款试预约例外 ----------
	wPayOff := f.t05PutFlag(t, "global", "", featureflag.TradePayment, false, "TEST_关闭支付")
	if wPayOff.Code != http.StatusOK {
		t.Fatalf("PUT global trade.payment=false status=%d body=%s", wPayOff.Code, wPayOff.Body.String())
	}
	payFlag := t05DecodeFlag(t, wPayOff)
	if payFlag.FeatureKey != featureflag.TradePayment || payFlag.ScopeType != "global" || payFlag.ScopeID != "" || payFlag.Enabled || payFlag.Version != 1 || payFlag.ID == "" {
		t.Fatalf("platform trade.payment 响应异常: %+v", payFlag)
	}

	// 顾客新建下单 → 403 FEATURE_DISABLED(trade.payment) + feature_flag.denied 审计。
	wBookDeny := f.do(t, "POST", "/v1/bookings", f.tokens["customer"], `{"merchant_id":"`+f.merchantID+`","session_id":"`+t05ID(999)+`"}`, nil)
	if wBookDeny.Code != http.StatusForbidden {
		t.Fatalf("关闭 trade.payment 后下单 status=%d body=%s, want 403", wBookDeny.Code, wBookDeny.Body.String())
	}
	code, details := t05DecodeErr(t, wBookDeny)
	if code != "FEATURE_DISABLED" || details["feature_key"] != featureflag.TradePayment {
		t.Fatalf("code=%q details=%v, want FEATURE_DISABLED trade.payment", code, details)
	}
	ffDenied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.custID, "POST /v1/bookings")
	if got := t05Str(ffDenied.ActorRole); got != authz.RoleCustomer {
		t.Errorf("feature_flag.denied actor_role=%q, want customer", got)
	}
	if got := t05Str(ffDenied.TargetType); got != "route" {
		t.Errorf("feature_flag.denied target_type=%q, want route", got)
	}
	deniedAfter := t05DecodeAuditAfter(t, ffDenied)
	if deniedAfter["feature_key"] != featureflag.TradePayment || deniedAfter["killed"] != false ||
		deniedAfter["method"] != "POST" || deniedAfter["route"] != "/v1/bookings" || deniedAfter["action"] != "write" {
		t.Errorf("feature_flag.denied after 异常: %v", deniedAfter)
	}

	// bypass_on_disable：trade.payment 关闭时已有订单查询/取消/退款/核销/改期确认仍放行。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"GET", "/v1/bookings"},
		{"GET", "/v1/bookings/" + t05ID(998)},
		{"POST", "/v1/bookings/" + t05ID(998) + "/cancel"},
		{"POST", "/v1/bookings/" + t05ID(998) + "/redeem"},
		{"POST", "/v1/bookings/" + t05ID(998) + "/redeem-token"},
		{"POST", "/v1/bookings/" + t05ID(998) + "/refund"},
		{"POST", "/v1/bookings/" + t05ID(998) + "/acknowledge-change"},
	} {
		body := ""
		if tc.method == "POST" {
			body = `{}`
		}
		w := f.do(t, tc.method, tc.path, f.tokens["customer"], body, nil)
		t05ExpectNotFeatureDisabled(t, w, "trade.payment bypass "+tc.method+" "+tc.path)
	}

	// 无款试预约例外：trade.payment=false + booking.trial_no_payment=true → POST /v1/bookings 放行到 handler。
	wTrial := f.t05PutFlag(t, "global", "", featureflag.BookingTrialNoPayment, true, "TEST_开启无款试预约")
	if wTrial.Code != http.StatusOK {
		t.Fatalf("PUT booking.trial_no_payment=true status=%d body=%s", wTrial.Code, wTrial.Body.String())
	}
	wTrialBook := f.do(t, "POST", "/v1/bookings", f.tokens["customer"], `{}`, nil)
	if wTrialBook.Code != http.StatusBadRequest {
		t.Fatalf("无款试预约例外后下单 status=%d body=%s, want 400", wTrialBook.Code, wTrialBook.Body.String())
	}
	if c, _ := t05DecodeErr(t, wTrialBook); c != "VALIDATION_FAILED" {
		t.Errorf("无款试预约例外后下单 code=%q, want VALIDATION_FAILED", c)
	}

	// ---------- (b) 优先级 merchant > city > platform 与 killed 最高优先（city_agent.enabled） ----------
	// 默认 city_agent.enabled=false：agent1（有效 agent_city）与 operator 访问 /v1/agent/dashboard 均 403。
	wAgentDeny := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["agent"], "", nil)
	if wAgentDeny.Code != http.StatusForbidden {
		t.Fatalf("关闭 city_agent.enabled 后 agent dashboard status=%d body=%s, want 403", wAgentDeny.Code, wAgentDeny.Body.String())
	}
	if c, d := t05DecodeErr(t, wAgentDeny); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.CityAgentEnabled {
		t.Fatalf("agent dashboard code=%q details=%v, want FEATURE_DISABLED city_agent.enabled", c, d)
	}
	agentDenied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.agentID, "GET /v1/agent/dashboard")
	if got := t05Str(agentDenied.ActorRole); got != authz.RoleCityAgent {
		t.Errorf("agent feature_flag.denied actor_role=%q, want city_agent", got)
	}
	if got := t05Str(agentDenied.ScopeType); got != "city" || t05Str(agentDenied.ScopeID) != f.cityID {
		t.Errorf("agent feature_flag.denied scope=%q/%q, want city/%s", t05Str(agentDenied.ScopeType), t05Str(agentDenied.ScopeID), f.cityID)
	}

	wOpDeny := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil)
	if wOpDeny.Code != http.StatusForbidden {
		t.Fatalf("operator dashboard status=%d body=%s, want 403", wOpDeny.Code, wOpDeny.Body.String())
	}
	opDenied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.operatorID, "GET /v1/agent/dashboard")
	if got := t05Str(opDenied.ActorRole); got != authz.RoleCityOperator {
		t.Errorf("operator feature_flag.denied actor_role=%q, want city_operator", got)
	}
	if got := t05Str(opDenied.ScopeType); got != "city" || t05Str(opDenied.ScopeID) != f.cityID {
		t.Errorf("operator feature_flag.denied scope=%q/%q, want city/%s", t05Str(opDenied.ScopeType), t05Str(opDenied.ScopeID), f.cityID)
	}
	if after := t05DecodeAuditAfter(t, opDenied); after["feature_key"] != featureflag.CityAgentEnabled {
		t.Errorf("operator feature_flag.denied feature_key=%v, want city_agent.enabled", after["feature_key"])
	}

	// city 开启覆盖 platform 默认 false → 放行。
	wCityOn := f.t05PutFlag(t, "city", f.cityID, featureflag.CityAgentEnabled, true, "TEST_城市开启代理")
	if wCityOn.Code != http.StatusOK {
		t.Fatalf("PUT city city_agent.enabled=true status=%d body=%s", wCityOn.Code, wCityOn.Body.String())
	}
	if cf := t05DecodeFlag(t, wCityOn); cf.ScopeType != "city" || cf.ScopeID != f.cityID || !cf.Enabled || cf.Version != 1 {
		t.Fatalf("city flag 响应异常: %+v", cf)
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("city 开启后 operator dashboard status=%d body=%s, want 501", w.Code, w.Body.String())
	}

	// platform 显式 false 不覆盖 city 的 true（更细粒度优先）。
	wPlatOff := f.t05PutFlag(t, "global", "", featureflag.CityAgentEnabled, false, "TEST_平台关闭代理")
	if wPlatOff.Code != http.StatusOK {
		t.Fatalf("PUT global city_agent.enabled=false status=%d body=%s", wPlatOff.Code, wPlatOff.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("city 覆盖 platform 后 operator dashboard status=%d body=%s, want 501", w.Code, w.Body.String())
	}

	// city false → 403；city true → 501（v3）。
	if w := f.t05PutFlag(t, "city", f.cityID, featureflag.CityAgentEnabled, false, "TEST_城市关闭代理"); w.Code != http.StatusOK {
		t.Fatalf("PUT city false: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("city false 后 operator dashboard status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	wCityOn3 := f.t05PutFlag(t, "city", f.cityID, featureflag.CityAgentEnabled, true, "TEST_城市再次开启代理")
	if wCityOn3.Code != http.StatusOK {
		t.Fatalf("PUT city true v3: %d %s", wCityOn3.Code, wCityOn3.Body.String())
	}
	if cf := t05DecodeFlag(t, wCityOn3); cf.Version != 3 {
		t.Errorf("city city_agent.enabled version=%d, want 3", cf.Version)
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("city v3 true 后 operator dashboard status=%d body=%s, want 501", w.Code, w.Body.String())
	}

	// merchant 覆盖：/v1/agent/merchants/:id 的 scope 为 {CityID: city1, MerchantID: merchant1}。
	agentMerchantPath := "/v1/agent/merchants/" + f.merchantID
	if w := f.do(t, "GET", agentMerchantPath, f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("merchant 未覆盖时 operator 访问 agent merchants status=%d body=%s, want 501", w.Code, w.Body.String())
	}
	wMerOff := f.t05PutFlag(t, "merchant", f.merchantID, featureflag.CityAgentEnabled, false, "TEST_商户关闭代理")
	if wMerOff.Code != http.StatusOK {
		t.Fatalf("PUT merchant city_agent.enabled=false status=%d body=%s", wMerOff.Code, wMerOff.Body.String())
	}
	if mf := t05DecodeFlag(t, wMerOff); mf.ScopeType != "merchant" || mf.ScopeID != f.merchantID || mf.Enabled || mf.Version != 1 {
		t.Fatalf("merchant flag 响应异常: %+v", mf)
	}
	// operator 与 agent1 访问特定商户均 403，审计 scope 为 merchant/merchant1。
	for _, actor := range []struct {
		name  string
		token string
		id    string
		role  string
	}{
		{"operator", f.tokens["operator"], f.operatorID, authz.RoleCityOperator},
		{"agent", f.tokens["agent"], f.agentID, authz.RoleCityAgent},
	} {
		w := f.do(t, "GET", agentMerchantPath, actor.token, "", nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s agent merchants status=%d body=%s, want 403", actor.name, w.Code, w.Body.String())
		}
		if c, d := t05DecodeErr(t, w); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.CityAgentEnabled {
			t.Errorf("%s code=%q details=%v, want FEATURE_DISABLED city_agent.enabled", actor.name, c, d)
		}
		ev := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", actor.id, "GET /v1/agent/merchants/:id")
		if got := t05Str(ev.ScopeType); got != "merchant" || t05Str(ev.ScopeID) != f.merchantID {
			t.Errorf("%s feature_flag.denied scope=%q/%q, want merchant/%s", actor.name, got, t05Str(ev.ScopeID), f.merchantID)
		}
	}
	// 无商户路径参数的 dashboard 仍由 city 覆盖生效（501）。
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("merchant 覆盖不影响 dashboard status=%d body=%s, want 501", w.Code, w.Body.String())
	}
	// merchant true → 放行到 handler。
	if w := f.t05PutFlag(t, "merchant", f.merchantID, featureflag.CityAgentEnabled, true, "TEST_商户开启代理"); w.Code != http.StatusOK {
		t.Fatalf("PUT merchant true: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", agentMerchantPath, f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("merchant true 后 agent merchants status=%d body=%s, want 501", w.Code, w.Body.String())
	}
	// 即使 city=false，merchant=true 仍覆盖 city（merchant 最细）。
	if w := f.t05PutFlag(t, "city", f.cityID, featureflag.CityAgentEnabled, false, "TEST_城市关闭代理二"); w.Code != http.StatusOK {
		t.Fatalf("PUT city false: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", agentMerchantPath, f.tokens["operator"], "", nil); w.Code != http.StatusOK {
		t.Fatalf("merchant 覆盖 city=false 后 agent merchants status=%d body=%s, want 501", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("city=false 后 dashboard status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	// merchant=false → 403（即使 city=true 也覆盖）。
	if w := f.t05PutFlag(t, "city", f.cityID, featureflag.CityAgentEnabled, true, "TEST_城市开启代理三"); w.Code != http.StatusOK {
		t.Fatalf("PUT city true: %d %s", w.Code, w.Body.String())
	}
	if w := f.t05PutFlag(t, "merchant", f.merchantID, featureflag.CityAgentEnabled, false, "TEST_商户关闭代理二"); w.Code != http.StatusOK {
		t.Fatalf("PUT merchant false: %d %s", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", agentMerchantPath, f.tokens["operator"], "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("merchant=false 后 agent merchants status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	// 恢复 merchant=true 与 city=true，再开启 platform=true，随后 kill。
	if w := f.t05PutFlag(t, "merchant", f.merchantID, featureflag.CityAgentEnabled, true, "TEST_商户开启代理二"); w.Code != http.StatusOK {
		t.Fatalf("PUT merchant true: %d %s", w.Code, w.Body.String())
	}
	// 先关闭 city，验证 kill 前 agent1 依赖 city 关闭而 403；再开启。
	wPlatOn := f.t05PutFlag(t, "global", "", featureflag.CityAgentEnabled, true, "TEST_平台开启代理")
	if wPlatOn.Code != http.StatusOK {
		t.Fatalf("PUT global city_agent.enabled=true status=%d body=%s", wPlatOn.Code, wPlatOn.Body.String())
	}
	if pf := t05DecodeFlag(t, wPlatOn); pf.Version != 2 || !pf.Enabled {
		t.Errorf("platform city_agent.enabled v2 响应异常: %+v", pf)
	}

	// killed=true 最高优先：platform kill 后，即使 city/merchant 均 enabled=true 仍 403。
	wKillCA := f.do(t, "POST", "/v1/admin/feature-flags/kill", f.tokens["admin"], fmt.Sprintf(`{"feature_key":%q,"reason":"TEST_紧急关闭"}`, featureflag.CityAgentEnabled), nil)
	if wKillCA.Code != http.StatusOK {
		t.Fatalf("kill city_agent.enabled status=%d body=%s", wKillCA.Code, wKillCA.Body.String())
	}
	wKillDash := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["operator"], "", nil)
	if wKillDash.Code != http.StatusForbidden {
		t.Fatalf("kill 后 dashboard status=%d body=%s, want 403", wKillDash.Code, wKillDash.Body.String())
	}
	if c, d := t05DecodeErr(t, wKillDash); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.CityAgentEnabled {
		t.Errorf("kill 后 dashboard code=%q details=%v", c, d)
	}
	wKillMer := f.do(t, "GET", agentMerchantPath, f.tokens["operator"], "", nil)
	if wKillMer.Code != http.StatusForbidden {
		t.Fatalf("kill 后 agent merchants（merchant enabled=true）status=%d body=%s, want 403", wKillMer.Code, wKillMer.Body.String())
	}
	killDenied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.operatorID, "GET /v1/agent/merchants/:id")
	if after := t05DecodeAuditAfter(t, killDenied); after["killed"] != true {
		t.Errorf("kill 后 feature_flag.denied after.killed=%v, want true (%v)", after["killed"], after)
	}
	if n := f.countAudit(t, "feature_flag.kill", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 feature_flag.kill")
	}
	if n := f.countAudit(t, "feature_flag.update", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 feature_flag.update")
	}
	var killHist int64
	if err := gdb.Table("feature_flag_history").Where("feature_key = ? AND action = 'kill'", featureflag.CityAgentEnabled).Count(&killHist).Error; err != nil {
		t.Fatalf("统计 kill 历史失败: %v", err)
	}
	if killHist == 0 {
		t.Errorf("feature_flag_history 缺少 action=kill 记录")
	}

	// ---------- (c) 回滚 / 历史 / 参数校验（global review.enabled） ----------
	wRevOff := f.t05PutFlag(t, "global", "", featureflag.ReviewEnabled, false, "TEST_关闭评价")
	if wRevOff.Code != http.StatusOK {
		t.Fatalf("PUT global review.enabled=false status=%d body=%s", wRevOff.Code, wRevOff.Body.String())
	}
	revFlag := t05DecodeFlag(t, wRevOff)
	if revFlag.Version != 1 || revFlag.Enabled || revFlag.ID == "" {
		t.Fatalf("review.enabled v1 响应异常: %+v", revFlag)
	}
	wRevOn := f.t05PutFlag(t, "global", "", featureflag.ReviewEnabled, true, "TEST_开启评价")
	if wRevOn.Code != http.StatusOK {
		t.Fatalf("PUT global review.enabled=true status=%d body=%s", wRevOn.Code, wRevOn.Body.String())
	}
	if rf := t05DecodeFlag(t, wRevOn); rf.Version != 2 || !rf.Enabled {
		t.Fatalf("review.enabled v2 响应异常: %+v", rf)
	}
	// 回滚到 v2（恢复 v2 之前的状态 enabled=false）→ 写入新版本 v3。
	wRollback := f.do(t, "POST", "/v1/admin/feature-flags/"+revFlag.ID+"/rollback", f.tokens["admin"], `{"version":2,"reason":"TEST_回滚评价"}`, nil)
	if wRollback.Code != http.StatusOK {
		t.Fatalf("回滚失败: status=%d body=%s", wRollback.Code, wRollback.Body.String())
	}
	rb := t05DecodeFlag(t, wRollback)
	if rb.ID != revFlag.ID || rb.Enabled || rb.Version != 3 {
		t.Errorf("回滚响应异常: %+v, want id=%s enabled=false version=3", rb, revFlag.ID)
	}
	var curFlag struct {
		Enabled       bool
		ConfigVersion int
	}
	if err := gdb.Table("feature_flag").Where("id = ?", revFlag.ID).First(&curFlag).Error; err != nil {
		t.Fatalf("查询回滚后 flag 失败: %v", err)
	}
	if curFlag.Enabled || curFlag.ConfigVersion != 3 {
		t.Errorf("回滚后 DB flag enabled=%v version=%d, want false/3", curFlag.Enabled, curFlag.ConfigVersion)
	}
	type histRow struct {
		Action        string
		ConfigVersion int
		ActorID       *string
		Reason        *string
		BeforeJSON    []byte
		AfterJSON     []byte
	}
	var hists []histRow
	if err := gdb.Table("feature_flag_history").Where("flag_id = ?", revFlag.ID).Order("config_version ASC").Find(&hists).Error; err != nil {
		t.Fatalf("查询开关历史失败: %v", err)
	}
	if len(hists) != 3 {
		t.Fatalf("review.enabled 历史条数=%d, want 3: %+v", len(hists), hists)
	}
	// 历史按 config_version 排序后动作依次为 update / update / rollback。
	wantActions := []string{"update", "update", "rollback"}
	for i, h := range hists {
		if h.ConfigVersion != i+1 || h.Action != wantActions[i] {
			t.Errorf("history[%d] version=%d action=%q, want %d/%q", i, h.ConfigVersion, h.Action, i+1, wantActions[i])
		}
	}
	if len(hists[0].BeforeJSON) != 0 {
		t.Errorf("首版历史 before_json 应为空，实际 %s", string(hists[0].BeforeJSON))
	}
	if t05Str(hists[2].ActorID) != f.adminID || t05Str(hists[2].Reason) != "TEST_回滚评价" {
		t.Errorf("rollback 历史 actor/reason=%q/%q, want %s/TEST_回滚评价", t05Str(hists[2].ActorID), t05Str(hists[2].Reason), f.adminID)
	}
	var rbBefore, rbAfter map[string]any
	if err := json.Unmarshal(hists[2].BeforeJSON, &rbBefore); err != nil {
		t.Fatalf("rollback before_json 非法: %v", err)
	}
	if err := json.Unmarshal(hists[2].AfterJSON, &rbAfter); err != nil {
		t.Fatalf("rollback after_json 非法: %v", err)
	}
	if rbBefore["enabled"] != true || rbAfter["enabled"] != false {
		t.Errorf("rollback 历史快照 before.enabled=%v after.enabled=%v, want true/false", rbBefore["enabled"], rbAfter["enabled"])
	}
	if n := f.countAudit(t, "feature_flag.rollback", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 feature_flag.rollback")
	}
	// 历史查询接口（scope_type=global 映射到 DB platform，API 输出 scope_type=global）。
	wHist := f.do(t, "GET", "/v1/admin/feature-flags/history?scope_type=global&feature_key="+featureflag.ReviewEnabled+"&page_size=50", f.tokens["admin"], "", nil)
	if wHist.Code != http.StatusOK {
		t.Fatalf("历史查询 status=%d body=%s", wHist.Code, wHist.Body.String())
	}
	var histPage struct {
		Items []struct {
			Action        string `json:"action"`
			Version       int    `json:"version"`
			FeatureKey    string `json:"feature_key"`
			ScopeType     string `json:"scope_type"`
			ChangedBy     string `json:"changed_by"`
			FeatureFlagID string `json:"feature_flag_id"`
			Reason        string `json:"reason"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(wHist.Body.Bytes(), &histPage); err != nil {
		t.Fatalf("解析历史分页失败: %v body=%s", err, wHist.Body.String())
	}
	if histPage.Total != 3 || len(histPage.Items) != 3 {
		t.Errorf("历史接口 total/items=%d/%d, want 3/3", histPage.Total, len(histPage.Items))
	}
	for _, it := range histPage.Items {
		if it.ScopeType != "global" || it.FeatureKey != featureflag.ReviewEnabled || it.FeatureFlagID != revFlag.ID || it.ChangedBy != f.adminID {
			t.Errorf("历史项字段异常: %+v", it)
		}
	}

	// 错误分支。
	if w := f.do(t, "POST", "/v1/admin/feature-flags/"+revFlag.ID+"/rollback", f.tokens["admin"], `{"version":0,"reason":"TEST_x"}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("rollback version=0 status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/admin/feature-flags/"+t05ID(777)+"/rollback", f.tokens["admin"], `{"version":2,"reason":"TEST_x"}`, nil); w.Code != http.StatusNotFound {
		t.Errorf("rollback 不存在 flag status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/admin/feature-flags/"+revFlag.ID+"/rollback", f.tokens["admin"], `{"version":99,"reason":"TEST_x"}`, nil); w.Code != http.StatusNotFound {
		t.Errorf("rollback 不存在 version status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	// 首版历史 before_json 为 NULL，没有可回滚的快照 → 409。
	if w := f.do(t, "POST", "/v1/admin/feature-flags/"+revFlag.ID+"/rollback", f.tokens["admin"], `{"version":1,"reason":"TEST_x"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("rollback v1（无 before 快照）status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	if w := f.t05PutFlag(t, "global", "", "TEST_unknown", true, "TEST_x"); w.Code != http.StatusBadRequest {
		t.Errorf("PUT 未知 key status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], fmt.Sprintf(`{"scope_type":"global","scope_id":%q,"feature_key":%q,"enabled":true}`, f.cityID, featureflag.ReviewEnabled), nil); w.Code != http.StatusBadRequest {
		t.Errorf("PUT global 带 scope_id status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], fmt.Sprintf(`{"scope_type":"city","feature_key":%q,"enabled":true}`, featureflag.ReviewEnabled), nil); w.Code != http.StatusBadRequest {
		t.Errorf("PUT city 缺 scope_id status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], fmt.Sprintf(`{"scope_type":"bad","scope_id":"x","feature_key":%q,"enabled":true}`, featureflag.ReviewEnabled), nil); w.Code != http.StatusBadRequest {
		t.Errorf("PUT 非法 scope_type status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.t05PutFlag(t, "city", t05ID(888), featureflag.ReviewEnabled, true, "TEST_x"); w.Code != http.StatusBadRequest {
		t.Errorf("PUT 不存在城市 status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.t05PutFlag(t, "merchant", t05ID(888), featureflag.ReviewEnabled, true, "TEST_x"); w.Code != http.StatusBadRequest {
		t.Errorf("PUT 不存在商户 status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/admin/feature-flags/history?scope_type=bad", f.tokens["admin"], "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("GET history scope_type=bad status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/admin/feature-flags?scope_type=bad", f.tokens["admin"], "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("GET flags scope_type=bad status=%d body=%s, want 400", w.Code, w.Body.String())
	}

	// ---------- (d) kill trade.booking：非 bypass 拒绝，已有场次查看/修改/取消等放行 ----------
	wKillTB := f.do(t, "POST", "/v1/admin/feature-flags/kill", f.tokens["admin"], fmt.Sprintf(`{"feature_key":%q,"reason":"TEST_紧急关闭订场"}`, featureflag.TradeBooking), nil)
	if wKillTB.Code != http.StatusOK {
		t.Fatalf("kill trade.booking status=%d body=%s", wKillTB.Code, wKillTB.Body.String())
	}
	// 商户级 enabled=true 覆盖尝试不能解除 kill。
	if w := f.t05PutFlag(t, "merchant", f.merchantID, featureflag.TradeBooking, true, "TEST_商户尝试开启订场"); w.Code != http.StatusOK {
		t.Fatalf("PUT merchant trade.booking=true: %d %s", w.Code, w.Body.String())
	}
	// 非 bypass：商户新建/复制/发布场次 403 FEATURE_DISABLED(trade.booking)。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"POST", "/v1/merchant/sessions"},
		{"POST", "/v1/merchant/sessions/copy"},
		{"POST", "/v1/merchant/sessions/" + t05ID(900) + "/publish"},
	} {
		w := f.do(t, tc.method, tc.path, f.tokens["owner"], `{}`, nil)
		if w.Code != http.StatusForbidden {
			t.Errorf("kill trade.booking 后 %s %s status=%d body=%s, want 403", tc.method, tc.path, w.Code, w.Body.String())
			continue
		}
		if c, d := t05DecodeErr(t, w); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.TradeBooking {
			t.Errorf("%s %s code=%q details=%v, want FEATURE_DISABLED trade.booking", tc.method, tc.path, c, d)
		}
	}
	// 顾客 POST /v1/bookings：trade.payment=false 且 trial_no_payment=true 放行 primary 后，ExtraKeys [trade.booking] 被 kill → 403 trade.booking。
	wBookKill := f.do(t, "POST", "/v1/bookings", f.tokens["customer"], `{}`, nil)
	if wBookKill.Code != http.StatusForbidden {
		t.Fatalf("kill trade.booking 后顾客下单 status=%d body=%s, want 403", wBookKill.Code, wBookKill.Body.String())
	}
	if c, d := t05DecodeErr(t, wBookKill); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.TradeBooking {
		t.Errorf("kill trade.booking 后顾客下单 code=%q details=%v, want FEATURE_DISABLED trade.booking", c, d)
	}
	// bypass：已有场次查看/修改/取消/改址/备餐摘要、时段/菜单项维护仍放行到 handler。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"GET", "/v1/merchant/sessions"},
		{"GET", "/v1/merchant/sessions/" + t05ID(900)},
		{"PATCH", "/v1/merchant/sessions/" + t05ID(900)},
		{"POST", "/v1/merchant/sessions/" + t05ID(900) + "/cancel"},
		{"PATCH", "/v1/merchant/sessions/" + t05ID(900) + "/location"},
		{"GET", "/v1/merchant/sessions/" + t05ID(900) + "/prep-summary"},
		{"GET", "/v1/merchant/time-slots"},
		{"PATCH", "/v1/merchant/time-slots"},
		{"PATCH", "/v1/merchant/session-menu-items/" + t05ID(900)},
	} {
		body := ""
		if tc.method != "GET" {
			body = `{}`
		}
		w := f.do(t, tc.method, tc.path, f.tokens["owner"], body, nil)
		t05ExpectNotFeatureDisabled(t, w, "trade.booking bypass "+tc.method+" "+tc.path)
	}

	// ---------- (e) content.publish：关闭后查看/撤回/人工回填结果等放行，发布/提交拒绝 ----------
	wCPOff := f.t05PutFlag(t, "global", "", featureflag.ContentPublish, false, "TEST_关闭内容发布")
	if wCPOff.Code != http.StatusOK {
		t.Fatalf("PUT global content.publish=false status=%d body=%s", wCPOff.Code, wCPOff.Body.String())
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"GET", "/v1/distribution-tasks"},
		{"GET", "/v1/distribution-tasks/" + t05ID(901)},
		{"PATCH", "/v1/distribution-tasks/" + t05ID(901)},
		{"GET", "/v1/distribution-tasks/" + t05ID(901) + "/attribution"},
		{"POST", "/v1/distribution-tasks/" + t05ID(901) + "/manual-publish"},
		{"POST", "/v1/distribution-tasks/" + t05ID(901) + "/withdraw"},
	} {
		body := ""
		if tc.method != "GET" {
			body = `{}`
		}
		w := f.do(t, tc.method, tc.path, f.tokens["customer"], body, nil)
		t05ExpectNotFeatureDisabled(t, w, "content.publish bypass "+tc.method+" "+tc.path)
	}
	// 管理端审批/查询同样 bypass。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"GET", "/v1/admin/distribution-tasks"},
		{"POST", "/v1/admin/distribution-tasks/" + t05ID(901) + "/approve"},
		{"POST", "/v1/admin/distribution-tasks/" + t05ID(901) + "/reject"},
	} {
		body := ""
		if tc.method == "POST" {
			body = `{}`
		}
		w := f.do(t, tc.method, tc.path, f.tokens["admin"], body, nil)
		t05ExpectNotFeatureDisabled(t, w, "content.publish admin bypass "+tc.method+" "+tc.path)
	}
	// 非 bypass：创建任务与提交仍被拒绝。
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"POST", "/v1/distribution-tasks"},
		{"POST", "/v1/distribution-tasks/" + t05ID(901) + "/submit"},
	} {
		w := f.do(t, tc.method, tc.path, f.tokens["customer"], `{}`, nil)
		if w.Code != http.StatusForbidden {
			t.Errorf("关闭 content.publish 后 %s %s status=%d body=%s, want 403", tc.method, tc.path, w.Code, w.Body.String())
			continue
		}
		if c, d := t05DecodeErr(t, w); c != "FEATURE_DISABLED" || d["feature_key"] != featureflag.ContentPublish {
			t.Errorf("%s %s code=%q details=%v, want FEATURE_DISABLED content.publish", tc.method, tc.path, c, d)
		}
	}
}

// TestT05IntegrationWhitelistAndExternalLogin 覆盖白名单 403、管理接口维护、分享入口自动加入与外部登录开关。
func TestT05IntegrationWhitelistAndExternalLogin(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	// 开启 pilot.whitelist_only=true（seed 中为 false v1 → 此处生成 v2）。
	wOn := f.t05PutFlag(t, "global", "", featureflag.PilotWhitelistOnly, true, "TEST_开启白名单")
	if wOn.Code != http.StatusOK {
		t.Fatalf("开启白名单失败: %d %s", wOn.Code, wOn.Body.String())
	}
	if pf := t05DecodeFlag(t, wOn); !pf.Enabled || pf.Version != 2 {
		t.Errorf("pilot.whitelist_only 开启响应异常: %+v", pf)
	}

	// 未在白名单的顾客尝试下单 → 403 WHITELIST_REQUIRED（无 details），并写 pilot_whitelist.denied 审计。
	wDeny := f.do(t, "POST", "/v1/bookings", f.tokens["customer"], `{"merchant_id":"`+f.merchantID+`","session_id":"`+t05ID(999)+`"}`, nil)
	if wDeny.Code != http.StatusForbidden {
		t.Fatalf("白名单外顾客 status=%d body=%s, want 403", wDeny.Code, wDeny.Body.String())
	}
	code, details := t05DecodeErr(t, wDeny)
	if code != "WHITELIST_REQUIRED" {
		t.Fatalf("code=%q, want WHITELIST_REQUIRED", code)
	}
	if len(details) != 0 {
		t.Errorf("WHITELIST_REQUIRED 不应带 details，实际 %v", details)
	}
	ev := f.findAudit(t, "action = ? AND actor_id = ?", "pilot_whitelist.denied", f.custID)
	if got := t05Str(ev.ActorRole); got != authz.RoleCustomer {
		t.Errorf("pilot_whitelist.denied actor_role=%q, want customer", got)
	}
	if got := t05Str(ev.TargetType); got != "route" {
		t.Errorf("pilot_whitelist.denied target_type=%q, want route", got)
	}
	if got := t05Str(ev.TargetID); got != "POST /v1/bookings" {
		t.Errorf("pilot_whitelist.denied target_id=%q, want POST /v1/bookings", got)
	}
	if ev.ScopeType != nil || ev.ScopeID != nil {
		t.Errorf("pilot_whitelist.denied 不应带 scope: type=%v id=%v", ev.ScopeType, ev.ScopeID)
	}
	if after := t05DecodeAuditAfter(t, ev); after["reason"] != "whitelist_required" || after["method"] != "POST" || after["route"] != "/v1/bookings" {
		t.Errorf("pilot_whitelist.denied after 异常: %v", after)
	}
	// GET /v1/bookings 同样被白名单拦截。
	wDenyGet := f.do(t, "GET", "/v1/bookings", f.tokens["customer"], "", nil)
	if wDenyGet.Code != http.StatusForbidden {
		t.Fatalf("白名单外顾客 GET bookings status=%d body=%s, want 403", wDenyGet.Code, wDenyGet.Body.String())
	}
	if c, _ := t05DecodeErr(t, wDenyGet); c != "WHITELIST_REQUIRED" {
		t.Errorf("GET bookings code=%q, want WHITELIST_REQUIRED", c)
	}
	getDenied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "pilot_whitelist.denied", f.custID, "GET /v1/bookings")
	if got := t05Str(getDenied.TargetID); got != "GET /v1/bookings" {
		t.Errorf("GET bookings denied target_id=%q", got)
	}

	// 管理员通过管理接口添加顾客到白名单 → 201；下单不再被白名单拦截。
	wAdd := f.do(t, "POST", "/v1/admin/pilot-whitelist", f.tokens["admin"], fmt.Sprintf(`{"scope_type":"user","scope_id":%q,"note":"TEST_试点顾客"}`, f.custID), nil)
	if wAdd.Code != http.StatusCreated {
		t.Fatalf("添加白名单 status=%d body=%s, want 201", wAdd.Code, wAdd.Body.String())
	}
	var wlRow struct {
		ID        string
		ScopeType string
		ScopeID   string
		Status    string
		Enabled   bool
		Note      *string
		AddedBy   *string
	}
	if err := gdb.Table("pilot_whitelist").Where("scope_type='user' AND scope_id = ?", f.custID).First(&wlRow).Error; err != nil {
		t.Fatalf("查询白名单失败: %v", err)
	}
	if wlRow.Status != "active" || !wlRow.Enabled || t05Str(wlRow.Note) != "TEST_试点顾客" || t05Str(wlRow.AddedBy) != f.adminID {
		t.Errorf("白名单行状态异常: %+v", wlRow)
	}
	wAfter := f.do(t, "POST", "/v1/bookings", f.tokens["customer"], `{}`, nil)
	t05ExpectNotWhitelistDenied(t, wAfter, "白名单内顾客 POST /v1/bookings")
	if wAfter.Code != http.StatusBadRequest {
		t.Errorf("白名单内顾客 POST /v1/bookings status=%d body=%s, want 400", wAfter.Code, wAfter.Body.String())
	}
	if n := f.countAudit(t, "pilot_whitelist.upsert", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 pilot_whitelist.upsert")
	}
	upAudit := f.findAudit(t, "action = ? AND actor_id = ?", "pilot_whitelist.upsert", f.adminID)
	if got := t05Str(upAudit.ScopeType); got != "user" || t05Str(upAudit.ScopeID) != f.custID {
		t.Errorf("pilot_whitelist.upsert scope=%q/%q, want user/%s", got, t05Str(upAudit.ScopeID), f.custID)
	}
	if got := t05Str(upAudit.TargetType); got != "pilot_whitelist" {
		t.Errorf("pilot_whitelist.upsert target_type=%q, want pilot_whitelist", got)
	}

	// 列表接口可读取（支持 scope_type 过滤；不支持 scope_id 参数）。
	wList := f.do(t, "GET", "/v1/admin/pilot-whitelist?scope_type=user&page_size=50", f.tokens["admin"], "", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("白名单列表 status=%d body=%s", wList.Code, wList.Body.String())
	}
	var wlPage struct {
		Items []struct {
			ID        string `json:"id"`
			ScopeType string `json:"scope_type"`
			ScopeID   string `json:"scope_id"`
			Enabled   bool   `json:"enabled"`
			Note      string `json:"note"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &wlPage); err != nil {
		t.Fatalf("解析白名单分页失败: %v body=%s", err, wList.Body.String())
	}
	foundCust := false
	for _, it := range wlPage.Items {
		if it.ScopeType == "user" && it.ScopeID == f.custID && it.Enabled && it.Note == "TEST_试点顾客" {
			foundCust = true
		}
	}
	if !foundCust || wlPage.Total < 1 {
		t.Errorf("白名单列表未包含顾客条目: total=%d items=%+v", wlPage.Total, wlPage.Items)
	}

	// 白名单管理接口错误分支。
	if w := f.do(t, "GET", "/v1/admin/pilot-whitelist?scope_type=bad", f.tokens["admin"], "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("GET pilot-whitelist scope_type=bad status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/admin/pilot-whitelist", f.tokens["admin"], `{"scope_type":"platform","scope_id":"x"}`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("POST pilot-whitelist scope_type=platform status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/admin/pilot-whitelist", f.tokens["admin"], fmt.Sprintf(`{"scope_type":"user","scope_id":%q}`, t05ID(888)), nil); w.Code != http.StatusBadRequest {
		t.Errorf("POST pilot-whitelist 不存在用户 status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+t05ID(889), f.tokens["admin"], "", nil); w.Code != http.StatusNotFound {
		t.Errorf("DELETE 不存在白名单 status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	if w := f.do(t, "DELETE", "/v1/admin/pilot-whitelist?scope_type=bad&scope_id=x", f.tokens["admin"], "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("DELETE scope_type=bad status=%d body=%s, want 400", w.Code, w.Body.String())
	}
	if w := f.do(t, "DELETE", "/v1/admin/pilot-whitelist?scope_type=user", f.tokens["admin"], "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("DELETE 缺 scope_id status=%d body=%s, want 400", w.Code, w.Body.String())
	} else if c, _ := t05DecodeErr(t, w); c != "VALIDATION_FAILED" {
		t.Errorf("DELETE 缺 scope_id code=%q, want VALIDATION_FAILED", c)
	}

	// 移除白名单 → 204；再次 403。
	wDel := f.do(t, "DELETE", "/v1/admin/pilot-whitelist?scope_type=user&scope_id="+f.custID, f.tokens["admin"], "", nil)
	if wDel.Code != http.StatusNoContent {
		t.Fatalf("移除白名单 status=%d body=%s, want 204", wDel.Code, wDel.Body.String())
	}
	if n := countRows(t, gdb, "pilot_whitelist", "scope_type = ? AND scope_id = ?", "user", f.custID); n != 0 {
		t.Errorf("移除后 pilot_whitelist 仍有 %d 行", n)
	}
	if n := f.countAudit(t, "pilot_whitelist.remove", f.adminID); n == 0 {
		t.Errorf("audit_log 缺少 pilot_whitelist.remove")
	}
	wDeny2 := f.do(t, "GET", "/v1/bookings", f.tokens["customer"], "", nil)
	if wDeny2.Code != http.StatusForbidden {
		t.Fatalf("移除白名单后 status=%d body=%s, want 403", wDeny2.Code, wDeny2.Body.String())
	}
	if code, _ := t05DecodeErr(t, wDeny2); code != "WHITELIST_REQUIRED" {
		t.Errorf("移除后 code=%q, want WHITELIST_REQUIRED", code)
	}

	// 分享 token 入口：带有效登录态自动加入白名单（note=share_token_entry），随后放行下单。
	wShare := f.do(t, "POST", "/v1/share-cards/TEST_TOKEN/resolve", f.tokens["customer"], `{}`, nil)
	if wShare.Code != http.StatusOK {
		t.Fatalf("分享入口 status=%d body=%s, want 200", wShare.Code, wShare.Body.String())
	}
	var shareResolve struct {
		Valid bool `json:"valid"`
	}
	if err := json.Unmarshal(wShare.Body.Bytes(), &shareResolve); err != nil || shareResolve.Valid {
		t.Fatalf("非法分享 token 应返回 valid=false: body=%s err=%v", wShare.Body.String(), err)
	}
	var autoRow struct {
		Status  string
		Enabled bool
		Note    *string
	}
	if err := gdb.Table("pilot_whitelist").Where("scope_type='user' AND scope_id = ?", f.custID).First(&autoRow).Error; err != nil {
		t.Fatalf("查询自动加入白名单失败: %v", err)
	}
	if autoRow.Status != "active" || !autoRow.Enabled || t05Str(autoRow.Note) != "share_token_entry" {
		t.Errorf("分享入口自动白名单异常: %+v", autoRow)
	}
	if n := f.countAudit(t, "pilot_whitelist.auto_add", f.custID); n == 0 {
		t.Errorf("audit_log 缺少 pilot_whitelist.auto_add")
	}
	autoAudit := f.findAudit(t, "action = ? AND actor_id = ?", "pilot_whitelist.auto_add", f.custID)
	if got := t05Str(autoAudit.TargetType); got != "pilot_whitelist" || t05Str(autoAudit.TargetID) != f.custID {
		t.Errorf("auto_add target=%q/%q, want pilot_whitelist/%s", got, t05Str(autoAudit.TargetID), f.custID)
	}
	if autoAudit.ScopeType != nil || autoAudit.ScopeID != nil {
		t.Errorf("auto_add 不应带 scope: type=%v id=%v", autoAudit.ScopeType, autoAudit.ScopeID)
	}
	if after := t05DecodeAuditAfter(t, autoAudit); after["note"] != "share_token_entry" || after["scope_type"] != "user" || after["scope_id"] != f.custID {
		t.Errorf("auto_add after 异常: %v", after)
	}
	wAfterShare := f.do(t, "GET", "/v1/bookings", f.tokens["customer"], "", nil)
	if wAfterShare.Code != http.StatusOK {
		t.Fatalf("分享入口自动加入后 GET bookings status=%d body=%s, want 200", wAfterShare.Code, wAfterShare.Body.String())
	}

	// 外部登录渠道开关：channel.external 默认关闭。
	// 内置 provider（password）不受 channel.external 限制，进入 T06 登录处理器；未知账号统一 401（不泄露账号是否存在）。
	wBuiltin := f.do(t, "POST", "/v1/auth/login", "", `{"provider":"password","username":"TEST_u","password":"TEST_p"}`, nil)
	if wBuiltin.Code != http.StatusUnauthorized {
		t.Fatalf("内置 provider 登录 status=%d body=%s, want 401", wBuiltin.Code, wBuiltin.Body.String())
	}
	// 抖音（外部 provider）→ 403 FEATURE_DISABLED(channel.external)，并写 feature_flag.denied（无登录态）。
	wExternal := f.do(t, "POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_DOUYIN"}`, nil)
	if wExternal.Code != http.StatusForbidden {
		t.Fatalf("抖音登录 status=%d body=%s, want 403", wExternal.Code, wExternal.Body.String())
	}
	ec, ed := t05DecodeErr(t, wExternal)
	if ec != "FEATURE_DISABLED" || ed["feature_key"] != featureflag.ChannelExternal {
		t.Errorf("抖音登录 code=%q details=%v, want FEATURE_DISABLED channel.external", ec, ed)
	}
	extDenied := f.findAudit(t, "action = ? AND target_id = ?", "feature_flag.denied", "POST /v1/auth/login")
	if extDenied.ActorID != nil || extDenied.ActorRole != nil {
		t.Errorf("未登录请求的 feature_flag.denied 不应带 actor: id=%v role=%v", extDenied.ActorID, extDenied.ActorRole)
	}
	if extDenied.ScopeType != nil || extDenied.ScopeID != nil {
		t.Errorf("未登录请求的 feature_flag.denied 不应带 scope: type=%v id=%v", extDenied.ScopeType, extDenied.ScopeID)
	}
	if after := t05DecodeAuditAfter(t, extDenied); after["feature_key"] != featureflag.ChannelExternal || after["killed"] != false ||
		after["method"] != "POST" || after["route"] != "/v1/auth/login" {
		t.Errorf("外部登录 denied after 异常: %v", after)
	}
	// 开启 channel.external=true → 抖音登录进入 handler；外部渠道登录尚未接入，明确 400（不静默降级为其他 provider）。
	wOnExt := f.t05PutFlag(t, "global", "", featureflag.ChannelExternal, true, "TEST_开启外部渠道")
	if wOnExt.Code != http.StatusOK {
		t.Fatalf("开启 channel.external 失败: %d %s", wOnExt.Code, wOnExt.Body.String())
	}
	wExternal2 := f.do(t, "POST", "/v1/auth/login", "", `{"provider":"douyin","code":"TEST_DOUYIN"}`, nil)
	if wExternal2.Code != http.StatusBadRequest {
		t.Fatalf("开启后抖音登录 status=%d body=%s, want 400", wExternal2.Code, wExternal2.Body.String())
	}
	if code2, _ := t05DecodeErr(t, wExternal2); code2 != "VALIDATION_FAILED" {
		t.Errorf("开启后抖音登录 code=%q, want VALIDATION_FAILED", code2)
	}
	// 登录为公开操作：不写统一访问审计 http.post。
	var loginHTTPAudit int64
	if err := gdb.Model(&t05AuditRow{}).Where("action = ? AND target_id = ?", "http.post", "POST /v1/auth/login").Count(&loginHTTPAudit).Error; err != nil {
		t.Fatalf("统计登录审计失败: %v", err)
	}
	if loginHTTPAudit != 0 {
		t.Errorf("公开登录接口不应写 http.post 审计，实际 %d 条", loginHTTPAudit)
	}
}

// t05ExpectNotWhitelistDenied 断言响应不是 403 WHITELIST_REQUIRED。
func t05ExpectNotWhitelistDenied(t *testing.T, w *httptest.ResponseRecorder, label string) {
	t.Helper()
	if w.Code == http.StatusForbidden {
		if c, _ := t05DecodeErr(t, w); c == "WHITELIST_REQUIRED" {
			t.Fatalf("%s 仍被白名单拒绝: %s", label, w.Body.String())
		}
	}
}

// TestT05IntegrationConcurrentFlagToggle 验证并发切换开关不产生中间态错误（读写事务一致性）。
func TestT05IntegrationConcurrentFlagToggle(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	const writers = 4
	const writesPerWriter = 8
	const readers = 4

	var writeWG sync.WaitGroup
	var readWG sync.WaitGroup
	stop := make(chan struct{})
	errCh := make(chan string, 64)
	report := func(msg string) {
		select {
		case errCh <- msg:
		default:
		}
	}

	// 写者：并发 PUT global trade.payment，交替 enabled，响应必须是完整 flag JSON。
	for i := 0; i < writers; i++ {
		writeWG.Add(1)
		go func(i int) {
			defer writeWG.Done()
			for j := 0; j < writesPerWriter; j++ {
				enabled := (i+j)%2 == 0
				body := fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":"TEST_并发切换"}`, featureflag.TradePayment, enabled)
				req := httptest.NewRequest("PUT", "/v1/admin/feature-flags", bytes.NewBufferString(body))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+f.tokens["admin"])
				w := httptest.NewRecorder()
				f.router.ServeHTTP(w, req)
				if w.Code != http.StatusOK {
					report(fmt.Sprintf("PUT 失败 status=%d body=%s", w.Code, w.Body.String()))
					return
				}
				var obj t05FlagResp
				if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil || obj.ID == "" || obj.FeatureKey != featureflag.TradePayment || obj.Version < 1 {
					report(fmt.Sprintf("响应不完整: %s", w.Body.String()))
					return
				}
			}
		}(i)
	}

	// 读者：并发 POST /v1/bookings，只允许两种终态：放行到 handler（501 等非 403）或 403 FEATURE_DISABLED(trade.payment)，不得出现 5xx / 其他 feature / 空错误体。
	for i := 0; i < readers; i++ {
		readWG.Add(1)
		go func() {
			defer readWG.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				req := httptest.NewRequest("POST", "/v1/bookings", bytes.NewBufferString(`{}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+f.tokens["customer"])
				w := httptest.NewRecorder()
				f.router.ServeHTTP(w, req)
				switch w.Code {
				case http.StatusForbidden:
					var body struct {
						Error struct {
							Code    string         `json:"code"`
							Details map[string]any `json:"details"`
						} `json:"error"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != "FEATURE_DISABLED" || body.Error.Details["feature_key"] != featureflag.TradePayment {
						report(fmt.Sprintf("并发读得到非预期 403: %s", w.Body.String()))
						return
					}
				case http.StatusOK, http.StatusBadRequest, http.StatusNotFound, http.StatusNotImplemented:
					// 放行到 handler 的终态（占位或校验错误）。
				default:
					report(fmt.Sprintf("并发读出现中间态 status=%d body=%s", w.Code, w.Body.String()))
					return
				}
			}
		}()
	}

	writeWG.Wait()
	close(stop)
	readWG.Wait()
	close(errCh)
	for msg := range errCh {
		t.Error(msg)
	}

	// 并发后不变量：platform 层该开关仅 1 行；历史版本从 1 连续无重复；当前版本 >= 历史条数。
	if n := countRows(t, gdb, "feature_flag", "scope_type = ? AND feature_key = ?", "platform", featureflag.TradePayment); n != 1 {
		t.Fatalf("platform trade.payment 行数=%d, want 1", n)
	}
	var row struct {
		ConfigVersion int
	}
	if err := gdb.Table("feature_flag").Where("scope_type='platform' AND feature_key = ?", featureflag.TradePayment).First(&row).Error; err != nil {
		t.Fatalf("查询并发后 flag 失败: %v", err)
	}
	var versions []int
	if err := gdb.Table("feature_flag_history").Where("feature_key = ? AND scope_type = 'platform'", featureflag.TradePayment).
		Order("config_version ASC").Pluck("config_version", &versions).Error; err != nil {
		t.Fatalf("查询历史版本失败: %v", err)
	}
	if len(versions) != writers*writesPerWriter {
		t.Errorf("历史条数=%d, want %d", len(versions), writers*writesPerWriter)
	}
	for i := 1; i < len(versions); i++ {
		if versions[i] != versions[i-1]+1 {
			t.Errorf("历史版本不连续/重复: %v", versions)
			break
		}
	}
	if row.ConfigVersion != len(versions) {
		t.Errorf("当前 config_version=%d, want %d", row.ConfigVersion, len(versions))
	}
}

// TestT05IntegrationUnifiedAuditMiddleware 验证统一审计中间件对写操作留存 actor/scope/action/target/time/request_id/ip。
func TestT05IntegrationUnifiedAuditMiddleware(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	f := t05Seed(t, gdb, now)

	// 管理员 PUT global feature flag（真实可成功的写操作）。
	w := f.t05PutFlagWithHeaders(t, "global", "", featureflag.ReviewEnabled, false, "TEST_审计中间件", map[string]string{"X-Request-Id": "TEST-REQ-UNIFIED-AUDIT"})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT flag status=%d body=%s", w.Code, w.Body.String())
	}
	flagID := t05ExtractID(t, w)

	// 统一访问审计 http.put：actor/scope/action/target/request_id/ip/created_at/time 完整。
	ev := f.findAudit(t, "action = ? AND actor_id = ?", "http.put", f.adminID)
	if ev.ActorType != audit.ActorTypeUser {
		t.Errorf("actor_type=%q, want user", ev.ActorType)
	}
	if got := t05Str(ev.ActorRole); got != authz.RolePlatformAdmin {
		t.Errorf("actor_role=%q, want platform_admin", got)
	}
	if got := t05Str(ev.ScopeType); got != "platform" {
		t.Errorf("scope_type=%q, want platform", got)
	}
	if ev.ScopeID != nil {
		t.Errorf("platform scope_id 应为 NULL，实际 %v", *ev.ScopeID)
	}
	if got := t05Str(ev.TargetType); got != "route" {
		t.Errorf("target_type=%q, want route", got)
	}
	if got := t05Str(ev.TargetID); got != "PUT /v1/admin/feature-flags" {
		t.Errorf("target_id=%q, want PUT /v1/admin/feature-flags", got)
	}
	if got := t05Str(ev.RequestID); got != "TEST-REQ-UNIFIED-AUDIT" {
		t.Errorf("request_id=%q, want TEST-REQ-UNIFIED-AUDIT", got)
	}
	if t05Str(ev.IP) == "" {
		t.Errorf("ip 缺失")
	}
	if ev.CreatedAt.IsZero() {
		t.Errorf("created_at 缺失")
	}
	after := t05DecodeAuditAfter(t, ev)
	if after["method"] != "PUT" || after["route"] != "/v1/admin/feature-flags" || after["status"] != float64(http.StatusOK) {
		t.Errorf("http.put after_json 异常: %v", after)
	}

	// 业务审计 feature_flag.update：scope=platform/""、target=feature_flag/<flagID>、request_id 同请求。
	biz := f.findAudit(t, "action = ? AND actor_id = ?", "feature_flag.update", f.adminID)
	if got := t05Str(biz.ScopeType); got != "platform" {
		t.Errorf("feature_flag.update scope_type=%q, want platform", got)
	}
	if biz.ScopeID != nil {
		t.Errorf("feature_flag.update platform scope_id 应为 NULL，实际 %v", *biz.ScopeID)
	}
	if got := t05Str(biz.TargetType); got != "feature_flag" {
		t.Errorf("feature_flag.update target_type=%q, want feature_flag", got)
	}
	if got := t05Str(biz.TargetID); got != flagID {
		t.Errorf("feature_flag.update target_id=%q, want %q", got, flagID)
	}
	if got := t05Str(biz.RequestID); got != "TEST-REQ-UNIFIED-AUDIT" {
		t.Errorf("feature_flag.update request_id=%q, want TEST-REQ-UNIFIED-AUDIT", got)
	}
	if len(biz.BeforeJSON) != 0 {
		t.Errorf("首版 feature_flag.update before_json 应为空，实际 %s", string(biz.BeforeJSON))
	}
	bizAfter := t05DecodeAuditAfter(t, biz)
	if bizAfter["enabled"] != false || bizAfter["version"] != float64(1) {
		t.Errorf("feature_flag.update after_json 异常: %v", bizAfter)
	}

	// audit_log 触发器禁止 UPDATE/DELETE：审计不可篡改（MySQL 1644 + append-only 消息）。
	errUpdate := gdb.Exec("UPDATE audit_log SET action = 'tampered' WHERE id = ?", ev.ID).Error
	meUp := wantMySQLErr(t, errUpdate, 1644, "audit_log UPDATE")
	if !strings.Contains(meUp.Message, "append-only") {
		t.Errorf("UPDATE 错误消息未包含 append-only: %s", meUp.Message)
	}
	errDelete := gdb.Exec("DELETE FROM audit_log WHERE id = ?", ev.ID).Error
	meDel := wantMySQLErr(t, errDelete, 1644, "audit_log DELETE")
	if !strings.Contains(meDel.Message, "append-only") {
		t.Errorf("DELETE 错误消息未包含 append-only: %s", meDel.Message)
	}

	// 审计日志管理查询接口可返回该记录（分页 + action 过滤）。
	wList := f.do(t, "GET", "/v1/admin/audit-logs?action=http.put&page_size=50", f.tokens["admin"], "", nil)
	if wList.Code != http.StatusOK {
		t.Fatalf("查询审计日志 status=%d body=%s", wList.Code, wList.Body.String())
	}
	var auditPage struct {
		Items []struct {
			ID         string `json:"id"`
			ActorID    string `json:"actor_id"`
			ActorRole  string `json:"actor_role"`
			Action     string `json:"action"`
			ScopeType  string `json:"scope_type"`
			TargetType string `json:"target_type"`
			TargetID   string `json:"target_id"`
			RequestID  string `json:"request_id"`
			AfterJSON  *struct {
				Method string  `json:"method"`
				Route  string  `json:"route"`
				Status float64 `json:"status"`
			} `json:"after_json"`
		} `json:"items"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(wList.Body.Bytes(), &auditPage); err != nil {
		t.Fatalf("解析审计分页失败: %v body=%s", err, wList.Body.String())
	}
	if auditPage.Total == 0 || len(auditPage.Items) == 0 {
		t.Fatalf("审计日志查询为空: %s", wList.Body.String())
	}
	found := false
	for _, it := range auditPage.Items {
		if it.ID == ev.ID {
			found = true
			if it.ActorID != f.adminID || it.ActorRole != authz.RolePlatformAdmin || it.Action != "http.put" ||
				it.ScopeType != "platform" || it.TargetType != "route" || it.TargetID != "PUT /v1/admin/feature-flags" ||
				it.RequestID != "TEST-REQ-UNIFIED-AUDIT" {
				t.Errorf("审计日志项字段异常: %+v", it)
			}
			if it.AfterJSON == nil || it.AfterJSON.Method != "PUT" || it.AfterJSON.Route != "/v1/admin/feature-flags" || it.AfterJSON.Status != 200 {
				t.Errorf("审计日志项 after_json 异常: %+v", it.AfterJSON)
			}
		}
	}
	if !found {
		t.Errorf("审计日志查询未返回 http.put 记录 id=%s", ev.ID)
	}

	// GET 请求不写 http.get 审计。
	if n := f.countAudit(t, "http.get", f.adminID); n != 0 {
		t.Errorf("GET 请求不应写 http.get 审计，实际 %d 条", n)
	}
}

// t05PutFlagWithHeaders 与 t05PutFlag 相同，但允许附加请求头。
func (f *t05Fixture) t05PutFlagWithHeaders(t *testing.T, scopeType, scopeID, key string, enabled bool, reason string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body string
	if scopeType == "global" {
		body = fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":%q}`, key, enabled, reason)
	} else {
		body = fmt.Sprintf(`{"scope_type":%q,"scope_id":%q,"feature_key":%q,"enabled":%v,"reason":%q}`, scopeType, scopeID, key, enabled, reason)
	}
	return f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], body, headers)
}
