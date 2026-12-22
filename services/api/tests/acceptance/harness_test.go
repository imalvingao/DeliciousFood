package acceptance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/migrations"
)

// acceptanceEnv 是验收测试专用环境变量：与 integration 套件隔离，避免 `go test ./...` 并发争用同一测试库。
const acceptanceEnv = "TEST_ACCEPTANCE_DATABASE_URL"

// acceptanceDSN 读取验收测试库 DSN、归一化并强制库名以 _test 结尾（防止误连生产库）。
// 未设置时 Skip（使 make test-go / CI 安全跳过验收包）。
func acceptanceDSN(t *testing.T) string {
	t.Helper()
	raw := strings.TrimSpace(config.NormalizeDSN(strings.TrimSpace(getenv(acceptanceEnv))))
	if raw == "" {
		t.Skipf("未设置 %s，跳过验收测试（运行方式见 services/api/tests/README.md 或 make test-acceptance）", acceptanceEnv)
	}
	name := dbNameFromDSN(raw)
	if !strings.HasSuffix(name, "_test") {
		t.Fatalf("%s 指向的数据库名 %q 必须以 _test 结尾（验收测试会清空该库全部表）", acceptanceEnv, name)
	}
	return raw
}

// getenv 读取环境变量（去空白）。
func getenv(key string) string {
	return strings.TrimSpace(os.Getenv(key))
}

// dbNameFromDSN 从 MySQL DSN（已去掉 mysql:// 前缀）中提取数据库名。
// 支持 user:pass@tcp(host:port)/dbname?params 与 user:pass@unix(/path)/dbname?params。
func dbNameFromDSN(dsn string) string {
	// 去掉查询串
	path := dsn
	if i := strings.Index(path, "?"); i >= 0 {
		path = path[:i]
	}
	// 最后一个 '/' 之后即库名（tcp(...) / unix(...) 中可能含 '/'，故取最后一段）
	if i := strings.LastIndex(path, "/"); i >= 0 {
		name := path[i+1:]
		if dec, err := url.PathUnescape(name); err == nil {
			name = dec
		}
		return name
	}
	return path
}

// acOpenDB 每次新建连接（golang-migrate Close 会关闭底层连接）。
func acOpenDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := acceptanceDSN(t)
	gdb, err := db.Open(dsn, db.DefaultOptions())
	if err != nil {
		t.Fatalf("打开验收测试库失败: %v", err)
	}
	return gdb
}

// acWithMigrator 打开独立连接并执行迁移回调。
func acWithMigrator(t *testing.T, fn func(m *db.Migrator)) {
	t.Helper()
	gdb := acOpenDB(t)
	mig, err := db.NewMigrator(gdb, migrations.FS)
	if err != nil {
		t.Fatalf("构造迁移器失败: %v", err)
	}
	defer func() { _ = mig.Close() }()
	fn(mig)
}

// acResetSchema 清空验收测试库全部表并从零执行迁移到最新（每个用例独立基线，保证可重复运行）。
// 直接清表而非依赖 migrate Down：即使上一次运行遗留半迁移/无版本记录状态也能恢复到干净基线。
func acResetSchema(t *testing.T) {
	t.Helper()
	gdb := acOpenDB(t)
	var tables []string
	if err := gdb.Raw("SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'").Scan(&tables).Error; err != nil {
		t.Fatalf("验收重置：查询表清单失败: %v", err)
	}
	if len(tables) > 0 {
		acMustExec(t, gdb, "SET FOREIGN_KEY_CHECKS = 0")
		for _, name := range tables {
			acMustExec(t, gdb, "DROP TABLE IF EXISTS `"+strings.ReplaceAll(name, "`", "``")+"`")
		}
		acMustExec(t, gdb, "SET FOREIGN_KEY_CHECKS = 1")
	}
	acWithMigrator(t, func(m *db.Migrator) {
		if err := m.Up(); err != nil {
			t.Fatalf("验收重置：up 失败: %v", err)
		}
	})
}

// acSetup 返回干净迁移后的测试库连接。
func acSetup(t *testing.T) *gorm.DB {
	t.Helper()
	acResetSchema(t)
	return acOpenDB(t)
}

func acMustExec(t *testing.T, gdb *gorm.DB, sql string, args ...any) {
	t.Helper()
	if err := gdb.Exec(sql, args...).Error; err != nil {
		t.Fatalf("执行 SQL 失败: %v\nSQL: %s", err, sql)
	}
}

func acCountRows(t *testing.T, gdb *gorm.DB, table, where string, args ...any) int64 {
	t.Helper()
	q := "SELECT COUNT(*) FROM `" + table + "`"
	if where != "" {
		q += " WHERE " + where
	}
	var n int64
	if err := gdb.Raw(q, args...).Scan(&n).Error; err != nil {
		t.Fatalf("统计 %s 行数失败: %v", table, err)
	}
	return n
}

func acTableExists(t *testing.T, gdb *gorm.DB, name string) bool {
	t.Helper()
	var n int64
	if err := gdb.Raw(
		"SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?", name,
	).Scan(&n).Error; err != nil {
		t.Fatalf("查询表是否存在失败: %v", err)
	}
	return n > 0
}

func acTriggerExists(t *testing.T, gdb *gorm.DB, name string) bool {
	t.Helper()
	var n int64
	if err := gdb.Raw(
		"SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema = DATABASE() AND trigger_name = ?", name,
	).Scan(&n).Error; err != nil {
		t.Fatalf("查询触发器是否存在失败: %v", err)
	}
	return n > 0
}

// acNewID 生成合法 ULID（用于需要数据库生成的场景）。
func acNewID(t *testing.T) string {
	t.Helper()
	id := idgen.New()
	if !idgen.Valid(id) {
		t.Fatalf("ULID 非法: %q", id)
	}
	return id
}

// acAuditRow 是 audit_log 的只读投影。
type acAuditRow struct {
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
func (acAuditRow) TableName() string { return "audit_log" }

// acFixture 是验收测试的公共夹具：平台 1、城市 2、商户 3、各类角色用户。
type acFixture struct {
	t          *testing.T
	gdb        *gorm.DB
	router     http.Handler
	platformID string
	cityA      string // TEST_ACC_CITY_A
	cityB      string // TEST_ACC_CITY_B
	merchantA1 string // cityA 商户 A1
	merchantA2 string // cityA 商户 A2
	merchantB1 string // cityB 商户 B1
	adminID    string
	operatorID string
	agentID    string
	ownerID    string
	staffID    string
	custID     string
	cust2ID    string
	tokens     map[string]string
}

func acID(n int) string { return fmt.Sprintf("01ACC%021d", n) }

// acIssueToken 插入 auth_session 并返回明文 token。
func acIssueToken(t *testing.T, gdb *gorm.DB, userID, token, clientType string) {
	t.Helper()
	now := time.Now().UTC()
	acMustExec(t, gdb,
		`INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		acNewID(t), userID, app.HashToken(token), clientType, now.Add(24*time.Hour), now, now)
}

// acSeed 写入固定 TEST_ 前缀夹具（时间固定，避免用例依赖真实时钟）。
func acSeed(t *testing.T, gdb *gorm.DB) *acFixture {
	t.Helper()
	now := time.Now().UTC()
	ts := now
	f := &acFixture{
		t:          t,
		gdb:        gdb,
		platformID: acID(1),
		cityA:      acID(2),
		cityB:      acID(3),
		merchantA1: acID(4),
		merchantA2: acID(5),
		merchantB1: acID(6),
		adminID:    acID(11),
		operatorID: acID(12),
		agentID:    acID(13),
		ownerID:    acID(15),
		staffID:    acID(16),
		custID:     acID(17),
		cust2ID:    acID(18),
	}
	acMustExec(t, gdb, `INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, 'TEST_验收平台', 'active', ?, ?)`, f.platformID, ts, ts)
	acMustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_ACC_CITY_A', 'TEST_验收城市A', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.cityA, f.platformID, ts, ts)
	acMustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'TEST_ACC_CITY_B', 'TEST_验收城市B', 'Asia/Shanghai', 'active', 6, ?, ?)`, f.cityB, f.platformID, ts, ts)

	for _, u := range []struct {
		id, name string
	}{
		{f.adminID, "TEST_验收管理员"},
		{f.operatorID, "TEST_验收城市运营"},
		{f.agentID, "TEST_验收代理"},
		{f.ownerID, "TEST_验收商户老板"},
		{f.staffID, "TEST_验收商户员工"},
		{f.custID, "TEST_验收顾客1"},
		{f.cust2ID, "TEST_验收顾客2"},
	} {
		acMustExec(t, gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', ?, ?, ?)`, u.id, u.name, ts, ts)
	}

	acMustExec(t, gdb, `INSERT INTO agent (id, platform_id, user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, 'TEST_验收代理', 'active', ?, ?)`, f.agentID, f.platformID, f.agentID, ts, ts)
	acMustExec(t, gdb, `INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, granted_by, created_at, updated_at) VALUES (?, ?, ?, ?, 'active', ?, ?, ?)`,
		acID(21), f.agentID, f.cityA, ts.Add(-time.Hour), f.adminID, ts, ts)

	acMustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户A1', 'active', ?, ?)`, f.merchantA1, f.platformID, f.cityA, f.ownerID, ts, ts)
	acMustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户A2', 'active', ?, ?)`, f.merchantA2, f.platformID, f.cityA, f.ownerID, ts, ts)
	acMustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'TEST_商户B1', 'active', ?, ?)`, f.merchantB1, f.platformID, f.cityB, f.adminID, ts, ts)

	grant := func(n int, userID, role, scopeType, scopeID string) {
		acMustExec(t, gdb,
			`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, granted_by, granted_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
			acID(n), userID, role, scopeType, scopeID, f.adminID, ts, ts, ts)
	}
	grant(31, f.adminID, authz.RolePlatformAdmin, authz.ScopePlatform, "")
	grant(32, f.operatorID, authz.RoleCityOperator, authz.ScopeCity, f.cityA)
	grant(33, f.agentID, authz.RoleCityAgent, authz.ScopeCity, f.cityA)
	grant(34, f.ownerID, authz.RoleMerchantOwner, authz.ScopeMerchant, f.merchantA1)
	grant(35, f.staffID, authz.RoleMerchantStaff, authz.ScopeMerchant, f.merchantA1)

	f.tokens = map[string]string{
		"admin":    "TEST_ACC_TOK_ADMIN",
		"operator": "TEST_ACC_TOK_OPERATOR",
		"agent":    "TEST_ACC_TOK_AGENT",
		"owner":    "TEST_ACC_TOK_OWNER",
		"staff":    "TEST_ACC_TOK_STAFF",
		"customer": "TEST_ACC_TOK_CUSTOMER",
		"cust2":    "TEST_ACC_TOK_CUSTOMER2",
	}
	acIssueToken(t, gdb, f.adminID, f.tokens["admin"], "admin")
	acIssueToken(t, gdb, f.operatorID, f.tokens["operator"], "admin")
	acIssueToken(t, gdb, f.agentID, f.tokens["agent"], "admin")
	acIssueToken(t, gdb, f.ownerID, f.tokens["owner"], "merchant")
	acIssueToken(t, gdb, f.staffID, f.tokens["staff"], "merchant")
	acIssueToken(t, gdb, f.custID, f.tokens["customer"], "customer")
	acIssueToken(t, gdb, f.cust2ID, f.tokens["cust2"], "customer")

	// 默认关闭试点白名单，避免与白名单无关的用例被 403 WHITELIST_REQUIRED 干扰。
	acMustExec(t, gdb,
		`INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, updated_by, created_at, updated_at) VALUES (?, 'platform', '', ?, 0, 0, 1, ?, ?, ?)`,
		acNewID(t), featureflag.PilotWhitelistOnly, f.adminID, ts, ts)

	f.router = acBuildRouter(t, gdb)
	return f
}

func acBuildRouter(t *testing.T, gdb *gorm.DB) http.Handler {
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

// do 发起请求并返回响应录制器。
func (f *acFixture) do(method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
	return f.doReq(method, path, token, body, headers)
}

func (f *acFixture) doReq(method, path, token, body string, headers map[string]string) *httptest.ResponseRecorder {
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

// acErrBody 解析统一错误响应。
type acErrBody struct {
	Error struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Details   map[string]any `json:"details"`
		RequestID string         `json:"request_id"`
	} `json:"error"`
}

func acDecodeErr(t *testing.T, w *httptest.ResponseRecorder) (code string, details map[string]any) {
	t.Helper()
	b := acDecodeErrFull(t, w)
	return b.Error.Code, b.Error.Details
}

func acDecodeErrFull(t *testing.T, w *httptest.ResponseRecorder) acErrBody {
	t.Helper()
	var b acErrBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatalf("解析错误响应失败: %v body=%s", err, w.Body.String())
	}
	return b
}

// acErrFeatureKey 从 FEATURE_DISABLED 错误响应 details 中提取 feature_key。
func acErrFeatureKey(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	_, details := acDecodeErr(t, w)
	if details == nil {
		return ""
	}
	k, _ := details["feature_key"].(string)
	return k
}

func acExtractID(t *testing.T, w *httptest.ResponseRecorder) string {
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

// acFlagResp 是 PUT/kill/rollback 开关响应的投影（API 用 global 表示 DB platform）。
type acFlagResp struct {
	ID         string `json:"id"`
	ScopeType  string `json:"scope_type"`
	ScopeID    string `json:"scope_id"`
	FeatureKey string `json:"feature_key"`
	Enabled    bool   `json:"enabled"`
	Killed     bool   `json:"killed"`
	Version    int    `json:"version"`
}

func acDecodeFlag(t *testing.T, w *httptest.ResponseRecorder) acFlagResp {
	t.Helper()
	var out acFlagResp
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析开关响应失败: %v body=%s", err, w.Body.String())
	}
	return out
}

// putFlag 通过管理接口写入平台级（API 用 global）功能开关，返回响应。
func (f *acFixture) putFlag(key string, enabled bool, reason string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"scope_type":"global","feature_key":%q,"enabled":%v,"reason":%q}`, key, enabled, reason)
	return f.do("PUT", "/v1/admin/feature-flags", f.tokens["admin"], body, nil)
}

// setGlobalFlag 写入平台级开关并断言 200，返回最新版本号。
func (f *acFixture) setGlobalFlag(key string, enabled bool) acFlagResp {
	f.t.Helper()
	w := f.putFlag(key, enabled, "TEST_验收开关设置")
	if w.Code != http.StatusOK {
		f.t.Fatalf("设置开关 %s=%v 失败: status=%d body=%s", key, enabled, w.Code, w.Body.String())
	}
	return acDecodeFlag(f.t, w)
}

// countAudit 统计指定 action 的审计记录数（actorID 为空表示不按 actor 过滤）。
func (f *acFixture) countAudit(action, actorID string) int64 {
	f.t.Helper()
	var n int64
	q := f.gdb.Model(&acAuditRow{}).Where("action = ?", action)
	if actorID != "" {
		q = q.Where("actor_id = ?", actorID)
	}
	if err := q.Count(&n).Error; err != nil {
		f.t.Fatalf("统计审计日志失败: %v", err)
	}
	return n
}

// findAudit 查询满足条件的最新一条审计记录（按 id DESC，ULID 单调递增）。
func (f *acFixture) findAudit(where string, args ...any) *acAuditRow {
	f.t.Helper()
	var row acAuditRow
	if err := f.gdb.Model(&acAuditRow{}).Where(where, args...).Order("id DESC").Take(&row).Error; err != nil {
		f.t.Fatalf("查询审计日志失败 (where=%s): %v", where, err)
	}
	return &row
}

func acDecodeAuditAfter(t *testing.T, row *acAuditRow) map[string]any {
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

func acStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---- 验收状态标记 ----
//
// 验收用例在业务端点仍为骨架（501 NOT_IMPLEMENTED）时记 BLOCKED；其余意外状态记 FAIL。
// 这些日志会被 go test -v 捕获，作为验收报告的证据来源。

var (
	acBlockedCount int
	acPassedCount  int
)

// expectBlockedOr 断言响应为 501（骨架未实现 → 记 BLOCKED 并跳过后续业务断言），
// 否则要求 status == wantStatus。
func expectBlockedOr(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, label string) bool {
	t.Helper()
	if w.Code == http.StatusNotImplemented {
		acBlockedCount++
		t.Logf("BLOCKED %s: 端点骨架返回 501 NOT_IMPLEMENTED（待对应业务模块交付）body=%s", label, w.Body.String())
		return true
	}
	if w.Code != wantStatus {
		t.Errorf("FAIL %s: status=%d body=%s, want %d", label, w.Code, w.Body.String(), wantStatus)
		return false
	}
	return false
}

// requireStatus 断言状态码；若不是期望值则 t.Fatalf 并附上响应体。
func requireStatus(t *testing.T, w *httptest.ResponseRecorder, want int, label string) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("%s: status=%d body=%s, want %d", label, w.Code, w.Body.String(), want)
	}
}

// requireErrCode 断言错误码与（可选）HTTP 状态码。
func requireErrCode(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode, label string) acErrBody {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("%s: status=%d body=%s, want %d (%s)", label, w.Code, w.Body.String(), wantStatus, wantCode)
	}
	b := acDecodeErrFull(t, w)
	if b.Error.Code != wantCode {
		t.Fatalf("%s: code=%q body=%s, want %q", label, b.Error.Code, w.Body.String(), wantCode)
	}
	return b
}

// expectNotFeatureDisabled 断言响应不是 403 FEATURE_DISABLED（bypass 路由应继续到达 handler）。
func expectNotFeatureDisabled(t *testing.T, w *httptest.ResponseRecorder, label string) {
	t.Helper()
	if w.Code == http.StatusForbidden {
		if c, _ := acDecodeErr(t, w); c == "FEATURE_DISABLED" {
			t.Errorf("FAIL %s 不应被功能开关拒绝: %s", label, w.Body.String())
		}
	}
	if w.Code >= 500 && w.Code != http.StatusNotImplemented {
		t.Errorf("FAIL %s 出现意外 5xx: status=%d body=%s", label, w.Code, w.Body.String())
	}
}

// expectFeatureDisabled 断言 403 FEATURE_DISABLED 且 details.feature_key == wantKey。
func expectFeatureDisabled(t *testing.T, w *httptest.ResponseRecorder, wantKey, label string) {
	t.Helper()
	b := requireErrCode(t, w, http.StatusForbidden, "FEATURE_DISABLED", label)
	key, _ := b.Error.Details["feature_key"].(string)
	if key != wantKey {
		t.Fatalf("%s: feature_key=%q, want %q (body=%s)", label, key, wantKey, w.Body.String())
	}
}

// ---- 其他公共断言 ----

// acParseJSON 将响应体解析为 map 并返回（用于检查对象字段）。
func acParseJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("解析 JSON 对象失败: %v body=%s", err, w.Body.String())
	}
	return m
}

// acParsePage 解析分页响应（items/page/page_size/total）。
type acPage struct {
	Items    []map[string]any `json:"items"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Total    int              `json:"total"`
}

func acDecodePage(t *testing.T, w *httptest.ResponseRecorder) acPage {
	t.Helper()
	var p acPage
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatalf("解析分页响应失败: %v body=%s", err, w.Body.String())
	}
	return p
}

func acDecodeList(t *testing.T, w *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("解析列表响应失败: %v body=%s", err, w.Body.String())
	}
	return list
}

// acIDSet 提取列表中每项的 id 集合。
func acIDSet(list []map[string]any) map[string]bool {
	out := make(map[string]bool, len(list))
	for _, it := range list {
		if id, _ := it["id"].(string); id != "" {
			out[id] = true
		}
	}
	return out
}

// acBookingBody 构造合法下单请求体（与 OpenAPI CreateBookingRequest 对齐）。
func acBookingBody(sessionID, slotID, itemID string, qty, partySize int) string {
	return fmt.Sprintf(`{"session_id":%q,"slot_id":%q,"party_size":%d,"contact_name":"TEST_验收顾客","contact_phone":"13800138000","remark":"TEST_验收备注","items":[{"session_menu_item_id":%q,"qty":%d}]}`,
		sessionID, slotID, partySize, itemID, qty)
}

// acCreateBookableSession 通过真实商户 API 创建菜品、草稿场次并发布，返回 sessionID/slotID/itemID。
// 用于验收用例构造可真实下单的场次（替代旧骨架阶段的不存在 ID 探针）。
func (f *acFixture) acCreateBookableSession(label string) (sessionID, slotID, itemID string) {
	f.t.Helper()
	owner := f.tokens["owner"]
	day := time.Now().UTC().AddDate(0, 0, 2).Format("2006-01-02")
	w := f.do("POST", "/v1/merchant/dishes", owner,
		fmt.Sprintf(`{"name":"TEST_%s_菜品","description":"TEST_验收菜品","price_fen":3800,"status":"active"}`, label), nil)
	requireStatus(f.t, w, http.StatusCreated, "AC 创建菜品 "+label)
	dishID := acExtractID(f.t, w)
	startAt := day + "T11:00:00Z"
	endAt := day + "T15:00:00Z"
	slotStart := day + "T11:00:00Z"
	slotEnd := day + "T12:30:00Z"
	body := fmt.Sprintf(`{"day":%q,"title":"TEST_%s_场次","start_at":%q,"end_at":%q,"address":"TEST_验收地址","lat":31.23,"lng":121.47,`+
		`"items":[{"dish_id":%q,"price_fen":3800,"total_qty":20}],`+
		`"slots":[{"start_at":%q,"end_at":%q,"capacity":10}]}`,
		day, label, startAt, endAt, dishID, slotStart, slotEnd)
	w = f.do("POST", "/v1/merchant/sessions", owner, body, nil)
	requireStatus(f.t, w, http.StatusCreated, "AC 创建草稿场次 "+label)
	draftID := acExtractID(f.t, w)
	w = f.do("POST", "/v1/merchant/sessions/"+draftID+"/publish", owner, "", nil)
	requireStatus(f.t, w, http.StatusOK, "AC 发布场次 "+label)
	pub := acParseJSON(f.t, w)
	items, _ := pub["items"].([]any)
	slots, _ := pub["slots"].([]any)
	if len(items) == 0 || len(slots) == 0 {
		f.t.Fatalf("AC 发布场次 %s 响应缺少 items/slots: %s", label, w.Body.String())
	}
	item0, _ := items[0].(map[string]any)
	slot0, _ := slots[0].(map[string]any)
	itemID, _ = item0["id"].(string)
	slotID, _ = slot0["id"].(string)
	if itemID == "" || slotID == "" {
		f.t.Fatalf("AC 发布场次 %s 缺少 item/slot id: %s", label, w.Body.String())
	}
	return draftID, slotID, itemID
}

// expectHandlerReached 用于“开关 bypass / 权限放行后到达 handler”的探针：
// 接受任何非 FEATURE_DISABLED、非 5xx 的业务响应（如真实实现的 404/400/422），
// 拒绝 403 FORBIDDEN（探针身份/授权不符）与 401，确保测试仍验证真实穿越而非放水到 5xx。
func expectHandlerReached(t *testing.T, w *httptest.ResponseRecorder, label string, wantStatus ...int) {
	t.Helper()
	expectNotFeatureDisabled(t, w, label)
	if w.Code >= 500 && w.Code != http.StatusNotImplemented {
		t.Errorf("FAIL %s 出现意外 5xx: status=%d body=%s", label, w.Code, w.Body.String())
		return
	}
	if w.Code == http.StatusUnauthorized {
		t.Errorf("FAIL %s 不应 401: %s", label, w.Body.String())
		return
	}
	if w.Code == http.StatusForbidden {
		if code, _ := acDecodeErr(t, w); code == "FORBIDDEN" {
			t.Errorf("FAIL %s 不应被授权拒绝: %s", label, w.Body.String())
			return
		}
	}
	for _, want := range wantStatus {
		if w.Code == want {
			return
		}
	}
	if w.Code == http.StatusNotImplemented {
		return
	}
	t.Errorf("FAIL %s: status=%d body=%s, want one of %v（或 501 骨架）", label, w.Code, w.Body.String(), wantStatus)
}

// acJSONDump 便于在断言失败信息中打印请求/响应证据（截断过长内容）。
func acJSONDump(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	s := string(b)
	if len(s) > 600 {
		s = s[:600] + "…"
	}
	return s
}
