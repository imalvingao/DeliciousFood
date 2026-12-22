package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// t14ID 生成 T14 集成测试专用确定性 ID（CHAR(26)）。
func t14ID(n int) string { return fmt.Sprintf("01IT14OPS%017d", n) }

type t14Fixture struct {
	gdb         *gorm.DB
	router      http.Handler
	platformID  string
	city1       string
	city2       string
	adminID     string
	operatorID  string
	agent1User  string
	agent2User  string
	agent3User  string
	owner1ID    string
	agent1ID    string
	agent2ID    string
	agent3ID    string
	merchant1   string
	merchant2   string
	merchant3   string // city1 未绑定代理
	merchant4   string // city1 绑定给 agent3
	merchant5   string // city1 绑定给 agent1（迁移覆盖测试用）
	grantAgent1 string // agent1 的 city_agent city1 授权 ID
	tokens      map[string]string
}

func t14Seed(t *testing.T, gdb *gorm.DB, now time.Time) *t14Fixture {
	t.Helper()
	f := &t14Fixture{
		gdb:         gdb,
		platformID:  t14ID(1),
		city1:       t14ID(2),
		city2:       t14ID(3),
		adminID:     t14ID(11),
		operatorID:  t14ID(12),
		agent1User:  t14ID(13),
		agent2User:  t14ID(14),
		agent3User:  t14ID(15),
		owner1ID:    t14ID(16),
		agent1ID:    t14ID(21),
		agent2ID:    t14ID(22),
		agent3ID:    t14ID(23),
		merchant1:   t14ID(31),
		merchant2:   t14ID(32),
		merchant3:   t14ID(33),
		merchant4:   t14ID(34),
		merchant5:   t14ID(35),
		grantAgent1: t14ID(43),
	}
	ts := now.UTC()
	mustExec(t, gdb, `INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, 'TEST_平台', 'active', ?, ?)`, f.platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_IC1', 'TEST_城市一', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.city1, f.platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_IC2', 'TEST_城市二', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.city2, f.platformID, ts, ts)

	for _, u := range []struct{ id, name string }{
		{f.adminID, "TEST_管理员"},
		{f.operatorID, "TEST_城市运营"},
		{f.agent1User, "TEST_代理一负责人"},
		{f.agent2User, "TEST_代理二负责人"},
		{f.agent3User, "TEST_代理三负责人"},
		{f.owner1ID, "TEST_商户老板"},
	} {
		mustExec(t, gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', ?, ?, ?)`, u.id, u.name, ts, ts)
	}

	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_代理一', 'active', ?, ?)`, f.agent1ID, f.platformID, f.agent1User, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_代理二', 'active', ?, ?)`, f.agent2ID, f.platformID, f.agent2User, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_代理三', 'active', ?, ?)`, f.agent3ID, f.platformID, f.agent3User, ts, ts)

	// a1 授权 city1，a2 授权 city2，a3 授权 city1（同城不同代理隔离）。
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`, t14ID(51), f.agent1ID, f.city1, ts.Add(-time.Hour), f.adminID, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`, t14ID(52), f.agent2ID, f.city2, ts.Add(-time.Hour), f.adminID, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`, t14ID(53), f.agent3ID, f.city1, ts.Add(-time.Hour), f.adminID, ts, ts)

	// 商户：m1(c1,a1绑定)，m2(c2,a2绑定)，m3(c1,未绑定)，m4(c1,a3绑定)，m5(c1,a1绑定)。
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户一', 'active', ?, ?)`, f.merchant1, f.platformID, f.city1, f.owner1ID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户二', 'active', ?, ?)`, f.merchant2, f.platformID, f.city2, f.owner1ID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户三', 'active', ?, ?)`, f.merchant3, f.platformID, f.city1, f.owner1ID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户四', 'active', ?, ?)`, f.merchant4, f.platformID, f.city1, f.owner1ID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户五', 'active', ?, ?)`, f.merchant5, f.platformID, f.city1, f.owner1ID, ts, ts)

	mustExec(t, gdb, `INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`, t14ID(61), f.merchant1, f.agent1ID, f.city1, ts.Add(-time.Hour), ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`, t14ID(62), f.merchant2, f.agent2ID, f.city2, ts.Add(-time.Hour), ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`, t14ID(64), f.merchant4, f.agent3ID, f.city1, ts.Add(-time.Hour), ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)`, t14ID(65), f.merchant5, f.agent1ID, f.city1, ts.Add(-time.Hour), ts, ts)

	grant := func(n int, userID, role, scopeType, scopeID string) {
		mustExec(t, gdb,
			`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', NULL, ?, ?, ?, ?)`,
			t14ID(n), userID, role, scopeType, scopeID, f.adminID, ts, ts, ts)
	}
	grant(41, f.adminID, authz.RolePlatformAdmin, authz.ScopePlatform, "")
	grant(42, f.operatorID, authz.RoleCityOperator, authz.ScopeCity, f.city1)
	grant(43, f.agent1User, authz.RoleCityAgent, authz.ScopeCity, f.city1)
	grant(44, f.agent2User, authz.RoleCityAgent, authz.ScopeCity, f.city2)
	grant(45, f.agent3User, authz.RoleCityAgent, authz.ScopeCity, f.city1)
	grant(46, f.owner1ID, authz.RoleMerchantOwner, authz.ScopeMerchant, f.merchant1)

	tokens := map[string]string{
		"admin":    "TEST_T14_TOK_ADMIN",
		"operator": "TEST_T14_TOK_OPERATOR",
		"agent1":   "TEST_T14_TOK_AGENT1",
		"agent2":   "TEST_T14_TOK_AGENT2",
		"agent3":   "TEST_T14_TOK_AGENT3",
		"owner":    "TEST_T14_TOK_OWNER",
	}
	f.tokens = tokens
	t05IssueToken(t, gdb, f.adminID, tokens["admin"], "admin")
	t05IssueToken(t, gdb, f.operatorID, tokens["operator"], "admin")
	t05IssueToken(t, gdb, f.agent1User, tokens["agent1"], "admin")
	t05IssueToken(t, gdb, f.agent2User, tokens["agent2"], "admin")
	t05IssueToken(t, gdb, f.agent3User, tokens["agent3"], "admin")
	t05IssueToken(t, gdb, f.owner1ID, tokens["owner"], "merchant")

	// 关闭站点白名单开关，避免拦截运营/代理写操作。
	mustExec(t, gdb,
		`INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, updated_by, created_at, updated_at) VALUES (?, 'platform', '', ?, 0, 0, 1, ?, ?, ?)`,
		t14ID(71), featureflag.PilotWhitelistOnly, f.adminID, ts, ts)

	f.router = t05BuildRouter(t, gdb)
	return f
}

func (f *t14Fixture) do(t *testing.T, method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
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

func (f *t14Fixture) enableCityAgent(t *testing.T, enabled bool) {
	t.Helper()
	body := fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":"TEST_T14_切换代理开关"}`, featureflag.CityAgentEnabled, enabled)
	w := f.do(t, "PUT", "/v1/admin/feature-flags", f.tokens["admin"], body, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("切换 city_agent.enabled 失败: status=%d body=%s", w.Code, w.Body.String())
	}
}

func t14ExtractID(t *testing.T, w *httptest.ResponseRecorder) string {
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

func t14DecodeObj(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &obj); err != nil {
		t.Fatalf("解析响应失败: %v body=%s", err, w.Body.String())
	}
	return obj
}

func t14ListIDs(t *testing.T, w *httptest.ResponseRecorder) []string {
	t.Helper()
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatalf("解析分页响应失败: %v body=%s", err, w.Body.String())
	}
	if page.Items == nil {
		t.Fatalf("分页响应 items 为 null: %s", w.Body.String())
	}
	ids := make([]string, 0, len(page.Items))
	for _, it := range page.Items {
		if id, ok := it["id"].(string); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func t14IDsEqual(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	set := map[string]struct{}{}
	for _, id := range got {
		set[id] = struct{}{}
	}
	for _, id := range want {
		if _, ok := set[id]; !ok {
			return false
		}
	}
	return true
}

func (f *t14Fixture) findAudit(t *testing.T, where string, args ...any) *t05AuditRow {
	t.Helper()
	var row t05AuditRow
	if err := f.gdb.Model(&t05AuditRow{}).Where(where, args...).Order("id DESC").Take(&row).Error; err != nil {
		t.Fatalf("查询审计日志失败 (where=%s): %v", where, err)
	}
	return &row
}

// TestT14FeatureFlagAndIsolation 覆盖 AC-01/AC-16：开关关闭 403 FEATURE_DISABLED，
// 开启后城市/商户/线索/巡检/工单跨城市与同城跨代理隔离，撤销授权即时 403。
func TestT14FeatureFlagAndIsolation(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	f := t14Seed(t, gdb, now)

	// 1) 开关关闭（默认 false）：代理与运营访问 /v1/agent/* 均 403 FEATURE_DISABLED。
	for _, tok := range []string{f.tokens["agent1"], f.tokens["operator"]} {
		w := f.do(t, "GET", "/v1/agent/dashboard", tok, "", nil)
		if w.Code != http.StatusForbidden {
			t.Fatalf("开关关闭 dashboard status=%d body=%s, want 403", w.Code, w.Body.String())
		}
		code, details := t05DecodeErr(t, w)
		if code != "FEATURE_DISABLED" || details["feature_key"] != featureflag.CityAgentEnabled {
			t.Errorf("开关关闭 code=%q details=%v, want FEATURE_DISABLED city_agent.enabled", code, details)
		}
	}
	wLeadOff := f.do(t, "POST", "/v1/agent/leads", f.tokens["agent1"], `{"name":"TEST_关闭期线索"}`, nil)
	if wLeadOff.Code != http.StatusForbidden {
		t.Fatalf("开关关闭创建线索 status=%d body=%s, want 403", wLeadOff.Code, wLeadOff.Body.String())
	}

	// 2) 开启开关（全局）：平台管理员代管可访问；非运营角色（商户老板）仍 403 FORBIDDEN。
	f.enableCityAgent(t, true)
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["owner"], "", nil); w.Code != http.StatusForbidden {
		t.Fatalf("商户老板访问 agent dashboard status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	for name, tok := range map[string]string{"admin": f.tokens["admin"], "operator": f.tokens["operator"], "agent1": f.tokens["agent1"]} {
		w := f.do(t, "GET", "/v1/agent/dashboard", tok, "", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s dashboard status=%d body=%s, want 200", name, w.Code, w.Body.String())
		}
	}
	// 城市列表范围：agent1 仅 city1；operator 仅 city1；admin 全部城市。
	for _, tc := range []struct {
		name string
		tok  string
		want []string
	}{
		{"agent1", f.tokens["agent1"], []string{f.city1}},
		{"agent2", f.tokens["agent2"], []string{f.city2}},
		{"operator", f.tokens["operator"], []string{f.city1}},
		{"admin", f.tokens["admin"], []string{f.city1, f.city2}},
	} {
		w := f.do(t, "GET", "/v1/agent/cities", tc.tok, "", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s cities status=%d body=%s", tc.name, w.Code, w.Body.String())
		}
		var cities []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &cities); err != nil {
			t.Fatalf("解析城市列表失败: %v body=%s", err, w.Body.String())
		}
		got := make([]string, 0, len(cities))
		for _, c := range cities {
			got = append(got, c["id"].(string))
		}
		if !t14IDsEqual(got, tc.want...) {
			t.Errorf("%s cities=%v, want %v", tc.name, got, tc.want)
		}
	}

	// 3) 商户隔离：
	//    agent1（city1，绑定 m1/m5，未绑定 m3 可见）→ m1,m3,m5；不可见 m2(其他城市)、m4(同城绑定 a3)。
	//    agent3（city1，绑定 m4 + 未绑定 m3 可见）→ m3,m4；不可见 m1/m5(同城绑定 a1)、m2。
	//    agent2（city2）→ m2。
	wM1 := f.do(t, "GET", "/v1/agent/merchants", f.tokens["agent1"], "", nil)
	if wM1.Code != http.StatusOK {
		t.Fatalf("agent1 merchants status=%d body=%s", wM1.Code, wM1.Body.String())
	}
	if got := t14ListIDs(t, wM1); !t14IDsEqual(got, f.merchant1, f.merchant3, f.merchant5) {
		t.Errorf("agent1 merchants=%v, want m1,m3,m5", got)
	}
	wM3 := f.do(t, "GET", "/v1/agent/merchants", f.tokens["agent3"], "", nil)
	if got := t14ListIDs(t, wM3); !t14IDsEqual(got, f.merchant3, f.merchant4) {
		t.Errorf("agent3 merchants=%v, want m3,m4", got)
	}
	wM2 := f.do(t, "GET", "/v1/agent/merchants", f.tokens["agent2"], "", nil)
	if got := t14ListIDs(t, wM2); !t14IDsEqual(got, f.merchant2) {
		t.Errorf("agent2 merchants=%v, want m2", got)
	}
	wOp := f.do(t, "GET", "/v1/agent/merchants", f.tokens["operator"], "", nil)
	if got := t14ListIDs(t, wOp); !t14IDsEqual(got, f.merchant1, f.merchant3, f.merchant4, f.merchant5) {
		t.Errorf("operator merchants=%v, want city1 all", got)
	}
	wAdmin := f.do(t, "GET", "/v1/agent/merchants", f.tokens["admin"], "", nil)
	if got := t14ListIDs(t, wAdmin); !t14IDsEqual(got, f.merchant1, f.merchant2, f.merchant3, f.merchant4, f.merchant5) {
		t.Errorf("admin merchants=%v, want all", got)
	}
	for _, tc := range []struct {
		name string
		tok  string
		id   string
		want int
	}{
		{"agent1 own bound", f.tokens["agent1"], f.merchant1, 200},
		{"agent1 unbound same city", f.tokens["agent1"], f.merchant3, 200},
		{"agent1 other city", f.tokens["agent1"], f.merchant2, 404},
		{"agent1 other agent binding", f.tokens["agent1"], f.merchant4, 404},
		{"agent3 other agent binding", f.tokens["agent3"], f.merchant1, 404},
		{"agent3 own bound", f.tokens["agent3"], f.merchant4, 200},
		{"operator own city", f.tokens["operator"], f.merchant1, 200},
		{"operator other city", f.tokens["operator"], f.merchant2, 404},
		{"admin any merchant", f.tokens["admin"], f.merchant2, 200},
	} {
		w := f.do(t, "GET", "/v1/agent/merchants/"+tc.id, tc.tok, "", nil)
		if w.Code != tc.want {
			t.Errorf("%s GET merchant status=%d body=%s, want %d", tc.name, w.Code, w.Body.String(), tc.want)
		}
	}

	// 4) 线索隔离：agent2 在 city2 建线索，agent1/operator 不可见；agent1 越权城市/代理被拒绝。
	wLead2 := f.do(t, "POST", "/v1/agent/leads", f.tokens["agent2"], `{"name":"TEST_城市二线索"}`, nil)
	if wLead2.Code != http.StatusCreated {
		t.Fatalf("agent2 创建线索 status=%d body=%s", wLead2.Code, wLead2.Body.String())
	}
	lead2ID := t14ExtractID(t, wLead2)
	if got := t14DecodeObj(t, wLead2); got["city_id"] != f.city2 || got["agent_id"] != f.agent2ID || got["stage"] != "lead" {
		t.Errorf("agent2 线索默认字段异常: %v", got)
	}
	if w := f.do(t, "GET", "/v1/agent/leads/"+lead2ID, f.tokens["agent1"], "", nil); w.Code != http.StatusNotFound {
		t.Errorf("agent1 读取 city2 线索 status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/leads/"+lead2ID, f.tokens["operator"], "", nil); w.Code != http.StatusNotFound {
		t.Errorf("operator 读取未授权城市线索 status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/leads/"+lead2ID, f.tokens["admin"], "", nil); w.Code != http.StatusOK {
		t.Errorf("admin 读取线索 status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	wLeadList1 := f.do(t, "GET", "/v1/agent/leads", f.tokens["agent1"], "", nil)
	if ids := t14ListIDs(t, wLeadList1); len(ids) != 0 {
		t.Errorf("agent1 leads=%v, want 空", ids)
	}
	wLeadList2 := f.do(t, "GET", "/v1/agent/leads", f.tokens["agent2"], "", nil)
	if ids := t14ListIDs(t, wLeadList2); !t14IDsEqual(ids, lead2ID) {
		t.Errorf("agent2 leads=%v, want [%s]", ids, lead2ID)
	}
	if w := f.do(t, "POST", "/v1/agent/leads", f.tokens["agent1"], `{"name":"TEST_越权城市","city_id":"`+f.city2+`"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("agent1 越权城市创建线索 status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/agent/leads", f.tokens["agent1"], `{"name":"TEST_越权代理","agent_id":"`+f.agent2ID+`"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("agent1 指定其他代理创建线索 status=%d body=%s, want 403", w.Code, w.Body.String())
	}

	// 5) 巡检与工单隔离：agent1 建巡检/工单后 agent3 列表不可见且跨代理写被拒。
	wInsp := f.do(t, "POST", "/v1/agent/inspections", f.tokens["agent1"], `{"merchant_id":"`+f.merchant1+`","score":92}`, nil)
	if wInsp.Code != http.StatusCreated {
		t.Fatalf("agent1 创建巡检 status=%d body=%s", wInsp.Code, wInsp.Body.String())
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/inspections", f.tokens["agent3"], "", nil)); len(ids) != 0 {
		t.Errorf("agent3 inspections=%v, want 空", ids)
	}
	wTicket := f.do(t, "POST", "/v1/agent/service-tickets", f.tokens["agent1"], `{"merchant_id":"`+f.merchant1+`","title":"TEST_工单隔离"}`, nil)
	if wTicket.Code != http.StatusCreated {
		t.Fatalf("agent1 创建工单 status=%d body=%s", wTicket.Code, wTicket.Body.String())
	}
	ticketID := t14ExtractID(t, wTicket)
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/service-tickets", f.tokens["agent3"], "", nil)); len(ids) != 0 {
		t.Errorf("agent3 service tickets=%v, want 空", ids)
	}
	if w := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent3"], `{"status":"closed"}`, nil); w.Code != http.StatusNotFound {
		t.Errorf("agent3 更新他人代理工单 status=%d body=%s, want 404", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/agent/inspections", f.tokens["agent3"], `{"merchant_id":"`+f.merchant1+`","score":80}`, nil); w.Code != http.StatusNotFound {
		t.Errorf("agent3 对他人代理商户巡检 status=%d body=%s, want 404", w.Code, w.Body.String())
	}

	// 6) 撤销 agent1 授权后旧 token 立即 403。
	wRevoke := f.do(t, "POST", "/v1/admin/role-grants/"+f.grantAgent1+"/revoke", f.tokens["admin"], `{"reason":"TEST_撤销代理授权"}`, nil)
	if wRevoke.Code != http.StatusOK {
		t.Fatalf("撤销代理授权失败: status=%d body=%s", wRevoke.Code, wRevoke.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["agent1"], "", nil); w.Code != http.StatusForbidden {
		t.Errorf("撤销授权后 agent1 dashboard status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	if w := f.do(t, "GET", "/v1/agent/leads", f.tokens["agent1"], "", nil); w.Code != http.StatusForbidden {
		t.Errorf("撤销授权后 agent1 leads status=%d body=%s, want 403", w.Code, w.Body.String())
	}
}

// TestT14LeadConversionAndOpsFlow 覆盖 AC-02：线索 CRUD/阶段流转→转化开通商户闭环，
// 运营模板审核发布、培训任务分配反馈、巡检记录、服务工单状态机与看板聚合。
func TestT14LeadConversionAndOpsFlow(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	f := t14Seed(t, gdb, now)
	f.enableCityAgent(t, true)

	// ---- 线索创建 → 阶段推进 → 转化闭环 ----
	wCreate := f.do(t, "POST", "/v1/agent/leads", f.tokens["agent1"],
		`{"name":"TEST_转化线索","contact_name":"张三","contact_phone":"TEST_13800000001","address":"TEST_路1号","source":"walkin","note":"首次沟通"}`, nil)
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("创建线索 status=%d body=%s", wCreate.Code, wCreate.Body.String())
	}
	leadObj := t14DecodeObj(t, wCreate)
	leadID := t14ExtractID(t, wCreate)
	if leadObj["stage"] != "lead" || leadObj["city_id"] != f.city1 || leadObj["agent_id"] != f.agent1ID || leadObj["note"] != "首次沟通" {
		t.Fatalf("创建线索响应异常: %v", leadObj)
	}
	if n := f.findAudit(t, "action = 'lead.create' AND target_id = ?", leadID); n == nil {
		t.Fatalf("缺少 lead.create 审计")
	}

	// 非法跨阶段迁移（lead → onboarding）应 409，且阶段不变。
	wBad := f.do(t, "POST", "/v1/agent/leads/"+leadID+"/stage", f.tokens["agent1"], `{"stage":"onboarding"}`, nil)
	if wBad.Code != http.StatusConflict {
		t.Fatalf("非法阶段迁移 status=%d body=%s, want 409", wBad.Code, wBad.Body.String())
	}
	for _, st := range []string{"contacted", "visited", "onboarding"} {
		w := f.do(t, "POST", "/v1/agent/leads/"+leadID+"/stage", f.tokens["agent1"], fmt.Sprintf(`{"stage":%q,"note":"TEST_推进到%s"}`, st, st), nil)
		if w.Code != http.StatusOK {
			t.Fatalf("推进阶段 %s status=%d body=%s", st, w.Code, w.Body.String())
		}
		if got := t14DecodeObj(t, w)["stage"]; got != st {
			t.Errorf("推进后 stage=%v, want %s", got, st)
		}
	}
	// PATCH 更新字段（别名 contact_phone/notes）。
	wPatch := f.do(t, "PATCH", "/v1/agent/leads/"+leadID, f.tokens["agent1"], `{"notes":"更新备注","next_follow_up_at":"2026-03-02T08:00:00Z"}`, nil)
	if wPatch.Code != http.StatusOK {
		t.Fatalf("更新线索 status=%d body=%s", wPatch.Code, wPatch.Body.String())
	}
	if got := t14DecodeObj(t, wPatch); got["notes"] != "更新备注" || got["next_follow_up_at"] == nil {
		t.Errorf("更新线索响应异常: %v", got)
	}

	// 转化：默认按线索联系电话自动开通商户管理员账号（user + phone identity + merchant_owner role_grant），
	// 同事务创建 active 商户、代理绑定并记录审计。
	wConv := f.do(t, "POST", "/v1/agent/leads/"+leadID+"/convert", f.tokens["agent1"], `{"category":"夜宵","description":"TEST_简介"}`, nil)
	if wConv.Code != http.StatusOK {
		t.Fatalf("线索转化 status=%d body=%s", wConv.Code, wConv.Body.String())
	}
	convObj := t14DecodeObj(t, wConv)
	merchantID, _ := convObj["converted_merchant_id"].(string)
	if convObj["stage"] != "active" || merchantID == "" {
		t.Fatalf("转化响应异常: %v", convObj)
	}
	var mRow struct {
		CityID      string     `gorm:"column:city_id"`
		AgentID     *string    `gorm:"column:agent_id"`
		OwnerUserID *string    `gorm:"column:owner_user_id"`
		Status      string     `gorm:"column:status"`
		OnboardedAt *time.Time `gorm:"column:onboarded_at"`
		Name        string     `gorm:"column:name"`
	}
	if err := gdb.Raw("SELECT city_id, agent_id, owner_user_id, status, onboarded_at, name FROM merchant WHERE id = ?", merchantID).Scan(&mRow).Error; err != nil {
		t.Fatalf("查询转化商户失败: %v", err)
	}
	if mRow.CityID != f.city1 || mRow.Status != "active" || mRow.OnboardedAt == nil || mRow.Name != "TEST_转化线索" {
		t.Errorf("转化商户字段异常: %+v", mRow)
	}
	if mRow.AgentID == nil || *mRow.AgentID != f.agent1ID || mRow.OwnerUserID == nil || *mRow.OwnerUserID == "" {
		t.Fatalf("转化商户应绑定 agent1 并开通负责人账号: %+v", mRow)
	}
	ownerUserID := *mRow.OwnerUserID
	var bindCount int64
	if err := gdb.Raw("SELECT COUNT(*) FROM merchant_agent_binding WHERE merchant_id = ? AND agent_id = ? AND city_id = ? AND valid_to IS NULL AND status = 'active'", merchantID, f.agent1ID, f.city1).Scan(&bindCount).Error; err != nil {
		t.Fatalf("查询转化绑定失败: %v", err)
	}
	if bindCount != 1 {
		t.Errorf("转化后有效绑定数=%d, want 1", bindCount)
	}
	var grantCount int64
	if err := gdb.Raw("SELECT COUNT(*) FROM role_grant WHERE user_id = ? AND role = 'merchant_owner' AND scope_type = 'merchant' AND scope_id = ? AND status = 'active'", ownerUserID, merchantID).Scan(&grantCount).Error; err != nil {
		t.Fatalf("查询商户授权失败: %v", err)
	}
	if grantCount != 1 {
		t.Errorf("转化后 merchant_owner 授权数=%d, want 1", grantCount)
	}
	var identCount int64
	if err := gdb.Raw("SELECT COUNT(*) FROM user_identity WHERE user_id = ? AND provider = 'phone' AND external_subject = 'TEST_13800000001'", ownerUserID).Scan(&identCount).Error; err != nil {
		t.Fatalf("查询用户身份失败: %v", err)
	}
	if identCount != 1 {
		t.Errorf("转化后 phone identity 数=%d, want 1", identCount)
	}
	convAudit := f.findAudit(t, "action = 'lead.convert' AND target_id = ?", leadID)
	convAfter := t05DecodeAuditAfter(t, convAudit)
	if convAfter["merchant"] == nil || convAfter["owner_user_id"] != ownerUserID {
		t.Errorf("lead.convert 审计快照异常: %v", convAfter)
	}
	for _, action := range []string{"merchant.create", "merchant.bind_agent", "role_grant.grant", "user.create"} {
		if n := f.findAudit(t, "action = ?", action); n == nil {
			t.Errorf("缺少审计动作 %s", action)
		}
	}
	if w := f.do(t, "POST", "/v1/agent/leads/"+leadID+"/convert", f.tokens["agent1"], `{}`, nil); w.Code != http.StatusConflict {
		t.Errorf("重复转化 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	if w := f.do(t, "POST", "/v1/agent/leads/"+leadID+"/stage", f.tokens["agent1"], `{"stage":"lost"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("已转化线索再改阶段 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	// 转化后新商户对 agent1 可见。
	if w := f.do(t, "GET", "/v1/agent/merchants/"+merchantID, f.tokens["agent1"], "", nil); w.Code != http.StatusOK {
		t.Errorf("agent1 查看转化商户 status=%d body=%s, want 200", w.Code, w.Body.String())
	}

	// ---- 运营模板：平台创建/审核发布/归档；代理仅见已发布 ----
	if w := f.do(t, "POST", "/v1/admin/operating-templates", f.tokens["agent1"], `{"title":"TEST_越权模板","category":"prep","content":"x"}`, nil); w.Code != http.StatusForbidden {
		t.Errorf("非平台管理员创建模板 status=%d body=%s, want 403", w.Code, w.Body.String())
	}
	wTpl := f.do(t, "POST", "/v1/admin/operating-templates", f.tokens["admin"],
		`{"title":"TEST_夜宵共创模板","category":"co_creation","content":"# 共创指引","scope_type":"platform","status":"pending_review"}`, nil)
	if wTpl.Code != http.StatusCreated {
		t.Fatalf("创建运营模板 status=%d body=%s", wTpl.Code, wTpl.Body.String())
	}
	tplObj := t14DecodeObj(t, wTpl)
	tplID := t14ExtractID(t, wTpl)
	if tplObj["status"] != "pending_review" || tplObj["content"] != "# 共创指引" || tplObj["scope_type"] != "platform" {
		t.Fatalf("创建模板响应异常: %v", tplObj)
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/templates", f.tokens["agent1"], "", nil)); len(ids) != 0 {
		t.Errorf("未发布模板不应被代理看到: %v", ids)
	}
	wPub := f.do(t, "POST", "/v1/admin/operating-templates/"+tplID+"/publish", f.tokens["admin"], `{}`, nil)
	if wPub.Code != http.StatusOK {
		t.Fatalf("发布模板 status=%d body=%s", wPub.Code, wPub.Body.String())
	}
	pubObj := t14DecodeObj(t, wPub)
	if pubObj["status"] != "published" || pubObj["reviewed_by"] != f.adminID || pubObj["published_at"] == nil {
		t.Errorf("发布模板响应异常: %v", pubObj)
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/templates", f.tokens["agent1"], "", nil)); !t14IDsEqual(ids, tplID) {
		t.Errorf("已发布模板对代理可见性异常: %v", ids)
	}
	if w := f.do(t, "POST", "/v1/admin/operating-templates/"+tplID+"/publish", f.tokens["admin"], `{}`, nil); w.Code != http.StatusConflict {
		t.Errorf("重复发布模板 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	wArch := f.do(t, "POST", "/v1/admin/operating-templates/"+tplID+"/archive", f.tokens["admin"], `{}`, nil)
	if wArch.Code != http.StatusOK || t14DecodeObj(t, wArch)["status"] != "archived" {
		t.Fatalf("归档模板 status=%d body=%s", wArch.Code, wArch.Body.String())
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/templates", f.tokens["agent1"], "", nil)); len(ids) != 0 {
		t.Errorf("归档模板不应被代理看到: %v", ids)
	}
	if w := f.do(t, "POST", "/v1/admin/operating-templates/"+tplID+"/publish", f.tokens["admin"], `{}`, nil); w.Code != http.StatusConflict {
		t.Errorf("归档模板再发布 status=%d body=%s, want 409", w.Code, w.Body.String())
	}

	// ---- 培训任务：分配 → 进行中 → 反馈完成（自动 completed），非法流转 409 ----
	wTask := f.do(t, "POST", "/v1/agent/training-tasks", f.tokens["operator"],
		fmt.Sprintf(`{"title":"TEST_共创培训","description":"学习模板","owner_type":"agent","owner_id":%q,"template_id":%q,"assignee_user_id":%q,"due_at":"2026-03-10T08:00:00Z"}`, f.agent1ID, tplID, f.agent1User), nil)
	if wTask.Code != http.StatusCreated {
		t.Fatalf("创建培训任务 status=%d body=%s", wTask.Code, wTask.Body.String())
	}
	taskObj := t14DecodeObj(t, wTask)
	taskID := t14ExtractID(t, wTask)
	if taskObj["status"] != "pending" || taskObj["owner_type"] != "agent" || taskObj["owner_id"] != f.agent1ID || taskObj["assignee_user_id"] != f.agent1User {
		t.Fatalf("创建培训任务响应异常: %v", taskObj)
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/training-tasks", f.tokens["agent1"], "", nil)); !t14IDsEqual(ids, taskID) {
		t.Errorf("agent1 应可见本人培训任务: %v", ids)
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/training-tasks", f.tokens["agent3"], "", nil)); len(ids) != 0 {
		t.Errorf("agent3 不应可见 agent1 培训任务: %v", ids)
	}
	if w := f.do(t, "PATCH", "/v1/agent/training-tasks/"+taskID, f.tokens["agent1"], `{"status":"in_progress"}`, nil); w.Code != http.StatusOK || t14DecodeObj(t, w)["status"] != "in_progress" {
		t.Fatalf("培训任务开始 status=%d body=%s", w.Code, w.Body.String())
	}
	wDone := f.do(t, "PATCH", "/v1/agent/training-tasks/"+taskID, f.tokens["agent1"], `{"feedback":{"summary":"已完成学习"}}`, nil)
	if wDone.Code != http.StatusOK {
		t.Fatalf("培训任务反馈 status=%d body=%s", wDone.Code, wDone.Body.String())
	}
	doneObj := t14DecodeObj(t, wDone)
	if doneObj["status"] != "completed" || doneObj["completed_at"] == nil || doneObj["result"] == nil {
		t.Errorf("培训任务反馈后应 completed 且含 result/completed_at: %v", doneObj)
	}
	if w := f.do(t, "PATCH", "/v1/agent/training-tasks/"+taskID, f.tokens["agent1"], `{"status":"cancelled"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("已完成培训任务再取消 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	// 商户归属培训任务：agent1 可见 m1 任务，agent3 不可见。
	wMTask := f.do(t, "POST", "/v1/agent/training-tasks", f.tokens["operator"], fmt.Sprintf(`{"title":"TEST_商户培训","owner_type":"merchant","owner_id":%q}`, f.merchant1), nil)
	if wMTask.Code != http.StatusCreated {
		t.Fatalf("创建商户培训任务 status=%d body=%s", wMTask.Code, wMTask.Body.String())
	}
	mtID := t14ExtractID(t, wMTask)
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/training-tasks", f.tokens["agent1"], "", nil)); !t14IDsEqual(ids, taskID, mtID) {
		t.Errorf("agent1 培训任务列表=%v, want 两条", ids)
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/training-tasks", f.tokens["agent3"], "", nil)); len(ids) != 0 {
		t.Errorf("agent3 不应可见 m1 培训任务: %v", ids)
	}

	// ---- 巡检记录：按 score/findings 推导结果并落库 checklist_json ----
	wInsp := f.do(t, "POST", "/v1/agent/inspections", f.tokens["agent1"],
		fmt.Sprintf(`{"merchant_id":%q,"score":85,"findings":[{"item":"卫生","passed":false,"note":"地面需清洁"}],"note":"需整改","media_urls":["https://example.invalid/a.png"]}`, f.merchant1), nil)
	if wInsp.Code != http.StatusCreated {
		t.Fatalf("创建巡检 status=%d body=%s", wInsp.Code, wInsp.Body.String())
	}
	inspObj := t14DecodeObj(t, wInsp)
	inspID := t14ExtractID(t, wInsp)
	if inspObj["result"] != "rectify" || inspObj["agent_id"] != f.agent1ID || inspObj["status"] != "submitted" || inspObj["score"].(float64) != 85 {
		t.Fatalf("巡检响应异常: %v", inspObj)
	}
	if inspObj["findings"] == nil || inspObj["media_urls"] == nil {
		t.Errorf("巡检响应应回显 findings/media_urls: %v", inspObj)
	}
	wInspPass := f.do(t, "POST", "/v1/agent/inspections", f.tokens["admin"],
		fmt.Sprintf(`{"merchant_id":%q,"checklist":[{"item":"证照","ok":true}],"result":"pass"}`, f.merchant2), nil)
	if wInspPass.Code != http.StatusCreated || t14DecodeObj(t, wInspPass)["result"] != "pass" {
		t.Fatalf("admin 提交巡检 status=%d body=%s", wInspPass.Code, wInspPass.Body.String())
	}
	if ids := t14ListIDs(t, f.do(t, "GET", "/v1/agent/inspections", f.tokens["agent1"], "", nil)); !t14IDsEqual(ids, inspID) {
		t.Errorf("agent1 巡检列表=%v, want [%s]", ids, inspID)
	}

	// ---- 服务工单：创建（ticket_no 唯一）→ 指派 → 处理中 → 解决 → 关闭 ----
	wTicket := f.do(t, "POST", "/v1/agent/service-tickets", f.tokens["agent1"],
		fmt.Sprintf(`{"merchant_id":%q,"type":"support","priority":"high","title":"TEST_扫码故障","description":"无法核销","related_booking_id":"TEST_BOOKING_1"}`, f.merchant1), nil)
	if wTicket.Code != http.StatusCreated {
		t.Fatalf("创建工单 status=%d body=%s", wTicket.Code, wTicket.Body.String())
	}
	ticketObj := t14DecodeObj(t, wTicket)
	ticketID := t14ExtractID(t, wTicket)
	ticketNo, _ := ticketObj["ticket_no"].(string)
	if !strings.HasPrefix(ticketNo, "ST-") || ticketObj["status"] != "open" || ticketObj["type"] != "support" || ticketObj["priority"] != "high" {
		t.Fatalf("工单响应异常: %v", ticketObj)
	}
	// 数据库唯一约束：直接插入重复 ticket_no 必须失败（1062）。
	errDup := gdb.Exec(
		`INSERT INTO service_ticket (id, platform_id, city_id, merchant_id, ticket_no, type, priority, title, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'support', 'normal', 'TEST_重复工单', 'open', ?, ?)`,
		t14ID(99), f.platformID, f.city1, f.merchant1, ticketNo, now, now).Error
	if errDup == nil {
		t.Fatalf("重复 ticket_no 插入应触发唯一约束失败")
	}
	if mysqlErrNo(errDup) != 1062 {
		t.Errorf("重复 ticket_no 错误码=%d, want 1062 (err=%v)", mysqlErrNo(errDup), errDup)
	}
	if w := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], fmt.Sprintf(`{"assignee_user_id":%q}`, f.agent1User), nil); w.Code != http.StatusOK {
		t.Fatalf("指派工单 status=%d body=%s", w.Code, w.Body.String())
	} else if o := t14DecodeObj(t, w); o["status"] != "assigned" || o["assignee_id"] != f.agent1User {
		t.Errorf("指派后工单异常: %v", o)
	}
	if w := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], `{"status":"in_progress"}`, nil); w.Code != http.StatusOK || t14DecodeObj(t, w)["status"] != "in_progress" {
		t.Fatalf("工单处理中 status=%d body=%s", w.Code, w.Body.String())
	}
	if w := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], `{"status":"open"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("工单非法回退 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	wResolved := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], `{"resolution":"已远程恢复"}`, nil)
	if wResolved.Code != http.StatusOK {
		t.Fatalf("工单解决 status=%d body=%s", wResolved.Code, wResolved.Body.String())
	}
	resObj := t14DecodeObj(t, wResolved)
	if resObj["status"] != "resolved" || resObj["resolved_at"] == nil || resObj["resolution"] != "已远程恢复" {
		t.Errorf("工单解决响应异常: %v", resObj)
	}
	wClosed := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], `{"status":"closed"}`, nil)
	if wClosed.Code != http.StatusOK {
		t.Fatalf("工单关闭 status=%d body=%s", wClosed.Code, wClosed.Body.String())
	}
	closedObj := t14DecodeObj(t, wClosed)
	if closedObj["status"] != "closed" || closedObj["closed_at"] == nil {
		t.Errorf("工单关闭响应异常: %v", closedObj)
	}
	if w := f.do(t, "PATCH", "/v1/agent/service-tickets/"+ticketID, f.tokens["agent1"], `{"status":"open"}`, nil); w.Code != http.StatusConflict {
		t.Errorf("已关闭工单再打开 status=%d body=%s, want 409", w.Code, w.Body.String())
	}
	// 再建一个未关闭工单用于看板计数。
	wOpenTicket := f.do(t, "POST", "/v1/agent/service-tickets", f.tokens["agent1"], fmt.Sprintf(`{"merchant_id":%q,"title":"TEST_待处理工单"}`, f.merchant1), nil)
	if wOpenTicket.Code != http.StatusCreated {
		t.Fatalf("创建第二个工单 status=%d body=%s", wOpenTicket.Code, wOpenTicket.Body.String())
	}

	// ---- 看板聚合 ----
	wDash := f.do(t, "GET", "/v1/agent/dashboard", f.tokens["agent1"], "", nil)
	if wDash.Code != http.StatusOK {
		t.Fatalf("dashboard status=%d body=%s", wDash.Code, wDash.Body.String())
	}
	dash := t14DecodeObj(t, wDash)
	// agent1 可见商户：m1、m3(未绑定)、m5、转化新商户 = 4；均 active。
	if got := int(dash["merchant_count"].(float64)); got != 4 {
		t.Errorf("dashboard merchant_count=%d, want 4", got)
	}
	if got := int(dash["active_merchant_count"].(float64)); got != 4 {
		t.Errorf("dashboard active_merchant_count=%d, want 4", got)
	}
	if got := int(dash["open_tickets"].(float64)); got != 1 {
		t.Errorf("dashboard open_tickets=%d, want 1", got)
	}
	if got := int(dash["pending_leads"].(float64)); got != 0 {
		t.Errorf("dashboard pending_leads=%d, want 0", got)
	}
	if dash["agent"].(map[string]any)["id"] != f.agent1ID {
		t.Errorf("dashboard agent=%v, want %s", dash["agent"], f.agent1ID)
	}
	if stages, ok := dash["leads_by_stage"].(map[string]any); !ok || stages["active"] == nil {
		t.Errorf("dashboard 缺少 leads_by_stage.active: %v", dash["leads_by_stage"])
	}
	if tr, ok := dash["training_by_status"].(map[string]any); !ok || tr["completed"] == nil {
		t.Errorf("dashboard 缺少 training_by_status.completed: %v", dash["training_by_status"])
	}

	// 审计证据：工单与巡检创建/更新、模板发布归档、培训更新。
	for _, action := range []string{"inspection_record.create", "service_ticket.create", "service_ticket.update", "operating_template.create", "operating_template.publish", "operating_template.archive", "training_task.create", "training_task.update"} {
		if n := f.findAudit(t, "action = ?", action); n == nil {
			t.Errorf("缺少审计动作 %s", action)
		}
	}
}

// TestT14TransferCityPreservesHistory 覆盖商户城市归属迁移：审批记录 + 审计 + 快照（无独立实体表），
// 旧绑定保留历史城市，已发生业务场次保留发生时 city_id，不随商户迁移改写。
func TestT14TransferCityPreservesHistory(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	f := t14Seed(t, gdb, now)

	// 为 m1 建立一条已发生营业场次（city_id=c1），跨城迁移后应保持 c1。
	sessionID := t14ID(81)
	mustExec(t, gdb,
		`INSERT INTO business_session (id, merchant_id, city_id, day, title, start_at, end_at, status, version, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_历史场次', ?, ?, 'draft', 0, ?, ?)`,
		sessionID, f.merchant1, f.city1, "2026-03-01", now.Add(time.Hour), now.Add(2*time.Hour), now, now)
	// 历史场次与迁移后商户城市不一致是预期结果；测试结束后清理该行，避免影响后续 resetSchema 回滚 0004。
	t.Cleanup(func() {
		_ = gdb.Exec("DELETE FROM business_session WHERE id = ?", sessionID).Error
	})

	// 1) 目标城市 c2 不在 agent1 授权范围：迁移后结束旧绑定、清空 agent_id、不建新绑定。
	w := f.do(t, "POST", "/v1/admin/merchants/"+f.merchant1+"/transfer-city", f.tokens["admin"],
		fmt.Sprintf(`{"city_id":%q,"reason":"TEST_跨城迁移未覆盖"}`, f.city2), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("transfer-city status=%d body=%s", w.Code, w.Body.String())
	}
	var mRow struct {
		CityID  string  `gorm:"column:city_id"`
		AgentID *string `gorm:"column:agent_id"`
	}
	if err := gdb.Raw("SELECT city_id, agent_id FROM merchant WHERE id = ?", f.merchant1).Scan(&mRow).Error; err != nil {
		t.Fatalf("查询迁移后商户失败: %v", err)
	}
	if mRow.CityID != f.city2 {
		t.Errorf("迁移后 merchant.city_id=%q, want %q", mRow.CityID, f.city2)
	}
	if mRow.AgentID != nil {
		t.Errorf("代理未覆盖新城市时 merchant.agent_id 应清空，实际=%v", *mRow.AgentID)
	}
	// 旧绑定保留发生发生时城市 c1，并已结束（valid_to 非空、status=ended）。
	var oldBind struct {
		CityID  string     `gorm:"column:city_id"`
		Status  string     `gorm:"column:status"`
		ValidTo *time.Time `gorm:"column:valid_to"`
	}
	if err := gdb.Raw("SELECT city_id, status, valid_to FROM merchant_agent_binding WHERE id = ?", t14ID(61)).Scan(&oldBind).Error; err != nil {
		t.Fatalf("查询旧绑定失败: %v", err)
	}
	if oldBind.CityID != f.city1 || oldBind.Status != "ended" || oldBind.ValidTo == nil {
		t.Errorf("旧绑定历史归属异常: %+v", oldBind)
	}
	var newBindCount int64
	if err := gdb.Raw("SELECT COUNT(*) FROM merchant_agent_binding WHERE merchant_id = ? AND valid_to IS NULL", f.merchant1).Scan(&newBindCount).Error; err != nil {
		t.Fatalf("查询有效绑定失败: %v", err)
	}
	if newBindCount != 0 {
		t.Errorf("未覆盖新城市时不应建立新绑定，实际=%d", newBindCount)
	}
	// 已发生营业场次仍保留 c1，未被迁移改写。
	var sessCity string
	if err := gdb.Raw("SELECT city_id FROM business_session WHERE id = ?", sessionID).Scan(&sessCity).Error; err != nil {
		t.Fatalf("查询历史场次失败: %v", err)
	}
	if sessCity != f.city1 {
		t.Errorf("历史场次 city_id=%q, want %q（不得改写历史）", sessCity, f.city1)
	}
	// 审计快照：before/after 城市、审批记录（审批人/时间/原因/请求 ID）与前后绑定快照。
	ev := f.findAudit(t, "action = 'merchant.transfer_city' AND target_id = ?", f.merchant1)
	after := t05DecodeAuditAfter(t, ev)
	var before map[string]any
	if err := json.Unmarshal(ev.BeforeJSON, &before); err != nil {
		t.Fatalf("解析 transfer_city before_json 失败: %v", err)
	}
	if before["city_id"] != f.city1 || after["city_id"] != f.city2 {
		t.Errorf("迁移审计快照 city before=%v after=%v, want c1→c2", before["city_id"], after["city_id"])
	}
	approval, ok := after["approval"].(map[string]any)
	if !ok {
		t.Fatalf("迁移审计缺少 approval 审批记录: %v", after)
	}
	if approval["approved_by"] != f.adminID || approval["reason"] != "TEST_跨城迁移未覆盖" || approval["approved_at"] == nil || approval["request_id"] == nil {
		t.Errorf("审批记录字段异常: %v", approval)
	}
	prevBind, ok := after["previous_binding"].(map[string]any)
	if !ok || prevBind["id"] != t14ID(61) || prevBind["city_id"] != f.city1 || prevBind["agent_id"] != f.agent1ID {
		t.Errorf("previous_binding 快照异常: %v", after["previous_binding"])
	}
	if after["new_binding"] != nil {
		t.Errorf("未覆盖新城市时 new_binding 应为 null，实际=%v", after["new_binding"])
	}
	if after["agent_covered_new_city"] != false || after["historical_city_preserved"] != true {
		t.Errorf("迁移审计标记异常: covered=%v preserved=%v", after["agent_covered_new_city"], after["historical_city_preserved"])
	}

	// 2) 目标城市在新代理授权范围内：迁移后结束旧绑定并按 valid_from=now 新建绑定。
	mustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`,
		t14ID(54), f.agent1ID, f.city2, now.Add(-time.Hour).Format("2006-01-02 15:04:05.000"), f.adminID, now, now)
	// agent1 也需要 city2 的 city_agent role_grant 才可解析多城市？迁移校验只看 agent_city，不依赖 role_grant。
	w2 := f.do(t, "POST", "/v1/admin/merchants/"+f.merchant5+"/transfer-city", f.tokens["admin"],
		fmt.Sprintf(`{"city_id":%q,"reason":"TEST_跨城迁移覆盖"}`, f.city2), nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("transfer-city(覆盖) status=%d body=%s", w2.Code, w2.Body.String())
	}
	var m5 struct {
		CityID  string  `gorm:"column:city_id"`
		AgentID *string `gorm:"column:agent_id"`
	}
	if err := gdb.Raw("SELECT city_id, agent_id FROM merchant WHERE id = ?", f.merchant5).Scan(&m5).Error; err != nil {
		t.Fatalf("查询迁移后商户失败: %v", err)
	}
	if m5.CityID != f.city2 || m5.AgentID == nil || *m5.AgentID != f.agent1ID {
		t.Errorf("覆盖新城市迁移后商户异常: %+v", m5)
	}
	var activeNew struct {
		ID     string `gorm:"column:id"`
		CityID string `gorm:"column:city_id"`
		Agent  string `gorm:"column:agent_id"`
	}
	if err := gdb.Raw("SELECT id, city_id, agent_id FROM merchant_agent_binding WHERE merchant_id = ? AND valid_to IS NULL", f.merchant5).Scan(&activeNew).Error; err != nil {
		t.Fatalf("查询新绑定失败: %v", err)
	}
	if activeNew.ID == "" || activeNew.CityID != f.city2 || activeNew.Agent != f.agent1ID || activeNew.ID == t14ID(65) {
		t.Errorf("新绑定异常: %+v", activeNew)
	}
	var oldM5 struct {
		CityID  string     `gorm:"column:city_id"`
		Status  string     `gorm:"column:status"`
		ValidTo *time.Time `gorm:"column:valid_to"`
	}
	if err := gdb.Raw("SELECT city_id, status, valid_to FROM merchant_agent_binding WHERE id = ?", t14ID(65)).Scan(&oldM5).Error; err != nil {
		t.Fatalf("查询 m5 旧绑定失败: %v", err)
	}
	if oldM5.CityID != f.city1 || oldM5.Status != "ended" || oldM5.ValidTo == nil {
		t.Errorf("m5 旧绑定历史异常: %+v", oldM5)
	}
	ev2 := f.findAudit(t, "action = 'merchant.transfer_city' AND target_id = ?", f.merchant5)
	after2 := t05DecodeAuditAfter(t, ev2)
	newBind, ok := after2["new_binding"].(map[string]any)
	if !ok || newBind["city_id"] != f.city2 || newBind["agent_id"] != f.agent1ID || newBind["id"] != activeNew.ID {
		t.Errorf("new_binding 快照异常: %v", after2["new_binding"])
	}
	if after2["agent_covered_new_city"] != true {
		t.Errorf("covered 标记应为 true: %v", after2["agent_covered_new_city"])
	}
}
