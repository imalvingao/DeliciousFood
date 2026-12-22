package acceptance

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/seed"
)

// TestAC07_ProdSeedExactShapeAndTestSeedIsolation 对应 AC-07：
// `make seed-prod` 幂等产出 1 平台 / 1 城市 / 1 商户 / 0 代理 / 1 平台管理员 / 1 商户管理员；
// 验收脚本使用的城市/商户一律 TEST_ 前缀（或独立 test seed），不得污染生产种子。
//
// 可执行部分（运行时，真实 MySQL 测试库 + 迁移后空库）：
//   - 生产种子首次执行：实体计数恰为 1/1/1/0 + 2 用户/2 身份/2 授权/6 首期开关，写 1 条 seed.apply(system) 审计；
//     实体名称/编码不含 TEST_ 前缀；商户老板与 merchant_owner 授权指向同一用户；密码以 bcrypt cost=12 哈希且不明文落库/审计；
//   - 生产种子重复执行：幂等（CreatedTotal=0、ExistingTotal=15、AuditWritten=false、行数与 ID 不变、不重复写审计）；
//   - 生产种子拒绝 TEST_ 前缀城市编码（参数校验失败，不写任何行）；
//   - 在已执行生产种子的同一库上执行测试种子：仅新增 TEST_ 前缀平台/城市/商户/账号（TEST_CITY / TEST_MERCHANT /
//     TEST_platform_admin / TEST_merchant_owner），不新增 feature_flag，不改变生产种子任何行；
//   - 验收夹具（harness acSeed）写入的城市/商户/用户名称全部为 TEST_ 前缀，且验收 DSN 强制 _test 库名。
//
// 说明：本测试用 seed.Run 直接验证种子语义（等价于 `make seed-prod`/`make seed-test` 的底层调用）；
// 未在真实干净机器上执行 `make seed-prod` 的 docker compose 流程（环境无 Docker），该项在报告中作为 BLOCKED 记录。
func TestAC07_ProdSeedExactShapeAndTestSeedIsolation(t *testing.T) {
	gdb := acSetup(t)
	ctx := context.Background()
	now := time.Date(2026, 7, 1, 2, 0, 0, 0, time.UTC)

	const testPassword = "TEST_Seed#Passw0rd123"
	prodOpts := seed.Options{
		Mode:                  seed.ModeProd,
		PlatformName:          "夜宵共创",
		CityCode:              "CITY001",
		PlatformAdminPassword: testPassword,
		MerchantAdminPassword: testPassword,
		Now:                   now,
	}

	// ---- 1. 参数校验：生产种子禁止 TEST_ 前缀城市编码（防止测试数据混入生产 seed） ----
	bad := prodOpts
	bad.CityCode = "TEST_CITY"
	if _, err := seed.Run(ctx, gdb, bad); err == nil {
		t.Fatalf("生产种子不应接受 TEST_ 前缀城市编码")
	}
	for _, table := range []string{"platform", "city", "merchant", "user", "feature_flag"} {
		if n := acCountRows(t, gdb, table, ""); n != 0 {
			t.Fatalf("校验失败的生产种子不应写入任何行，%s=%d", table, n)
		}
	}

	// ---- 2. 生产种子首次执行：精确实体计数 + 审计 + 无 TEST_ 前缀 ----
	first, err := seed.Run(ctx, gdb, prodOpts)
	if err != nil {
		t.Fatalf("首次生产种子失败: %v", err)
	}
	if first.Mode != seed.ModeProd {
		t.Fatalf("Result.Mode=%q，期望 prod", first.Mode)
	}
	wantCreated := map[string]int{
		seed.EntityPlatform: 1, seed.EntityCity: 1, seed.EntityMerchant: 1,
		seed.EntityUser: 2, seed.EntityUserIdentity: 2, seed.EntityRoleGrant: 2,
		seed.EntityFeatureFlag: 6, seed.EntityTariffVersion: 1, seed.EntityPilotWhitelist: 2, seed.EntityAgent: 0,
	}
	for entity, want := range wantCreated {
		if got := first.Entities[entity].Created; got != want {
			t.Errorf("首次生产种子实体 %s 新建=%d，期望 %d", entity, got, want)
		}
		if got := first.Entities[entity].Existing; got != 0 {
			t.Errorf("首次生产种子实体 %s 已存在=%d，期望 0", entity, got)
		}
	}
	if first.CreatedTotal() != 18 {
		t.Fatalf("首次生产种子新建总数=%d，期望 18", first.CreatedTotal())
	}
	if !first.AuditWritten {
		t.Fatalf("首次生产种子应写审计日志")
	}
	if first.PlatformID == "" || first.CityID == "" || first.MerchantID == "" {
		t.Fatalf("生产种子应返回 platform/city/merchant ID")
	}

	for _, tc := range []struct {
		table string
		want  int64
	}{
		{"platform", 1}, {"city", 1}, {"merchant", 1}, {"agent", 0},
		{"user", 2}, {"user_identity", 2}, {"role_grant", 2}, {"feature_flag", 6},
		{"tariff_version", 1}, {"pilot_whitelist", 2},
	} {
		if got := acCountRows(t, gdb, tc.table, ""); got != tc.want {
			t.Errorf("生产种子后 %s 行数=%d，期望 %d", tc.table, got, tc.want)
		}
	}

	// 无 TEST_ 前缀污染：所有业务名称/编码/账号均为生产占位名。
	var platformName, cityCode, cityName, merchantName string
	if err := gdb.Raw("SELECT name FROM platform WHERE id = ?", first.PlatformID).Row().Scan(&platformName); err != nil {
		t.Fatalf("读取 platform 失败: %v", err)
	}
	if err := gdb.Raw("SELECT code, name FROM city WHERE id = ?", first.CityID).Row().Scan(&cityCode, &cityName); err != nil {
		t.Fatalf("读取 city 失败: %v", err)
	}
	if err := gdb.Raw("SELECT name FROM merchant WHERE id = ?", first.MerchantID).Row().Scan(&merchantName); err != nil {
		t.Fatalf("读取 merchant 失败: %v", err)
	}
	for label, v := range map[string]string{
		"platform.name": platformName, "city.code": cityCode, "city.name": cityName, "merchant.name": merchantName,
	} {
		if strings.HasPrefix(v, seed.TestPrefix) {
			t.Errorf("生产种子 %s=%q 不应带 TEST_ 前缀", label, v)
		}
	}
	if platformName != "夜宵共创" {
		t.Errorf("platform.name=%q，期望产品占位名“夜宵共创”", platformName)
	}
	if cityCode != "CITY001" || cityName != seed.DefaultCityName {
		t.Errorf("city=(%q,%q)，期望 (CITY001,%q)", cityCode, cityName, seed.DefaultCityName)
	}
	if merchantName != seed.DefaultMerchantName {
		t.Errorf("merchant.name=%q，期望 %q", merchantName, seed.DefaultMerchantName)
	}

	var subjects []string
	if err := gdb.Raw("SELECT external_subject FROM user_identity WHERE provider = 'password' ORDER BY external_subject").Scan(&subjects).Error; err != nil {
		t.Fatalf("读取 password 身份失败: %v", err)
	}
	if len(subjects) != 2 || subjects[0] != seed.MerchantAdminUsername || subjects[1] != seed.PlatformAdminUsername {
		t.Errorf("生产种子管理员账号=%v，期望 [%s %s]", subjects, seed.MerchantAdminUsername, seed.PlatformAdminUsername)
	}
	for _, s := range subjects {
		if strings.HasPrefix(s, seed.TestPrefix) {
			t.Errorf("生产种子管理员账号 %q 不应带 TEST_ 前缀", s)
		}
	}

	// 每个管理员恰 1 条 active 授权；商户老板（merchant.owner_user_id）与 merchant_owner 授权同一用户。
	var ownerUserID, ownerGrantUserID, ownerScopeID string
	_ = gdb.Raw("SELECT owner_user_id FROM merchant WHERE id = ?", first.MerchantID).Row().Scan(&ownerUserID)
	_ = gdb.Raw("SELECT user_id, scope_id FROM role_grant WHERE role = 'merchant_owner' AND status = 'active'").Row().Scan(&ownerGrantUserID, &ownerScopeID)
	if ownerUserID == "" || ownerUserID != ownerGrantUserID || ownerScopeID != first.MerchantID {
		t.Errorf("商户老板=%q，merchant_owner 授权=(%q,%q)，应一致且指向商户 %s", ownerUserID, ownerGrantUserID, ownerScopeID, first.MerchantID)
	}
	if n := acCountRows(t, gdb, "role_grant", "role = 'platform_admin' AND status = 'active' AND scope_type = 'platform' AND scope_id = ''"); n != 1 {
		t.Errorf("生效 platform_admin 授权数=%d，期望 1", n)
	}
	if n := acCountRows(t, gdb, "role_grant", "role = 'merchant_owner' AND status = 'active' AND scope_type = 'merchant'"); n != 1 {
		t.Errorf("生效 merchant_owner 授权数=%d，期望 1", n)
	}

	// 首期开关与 FirstPhaseFlags 完全一致。
	flags := seed.FirstPhaseFlags()
	if len(flags) != 6 {
		t.Fatalf("FirstPhaseFlags 数量=%d，期望 6", len(flags))
	}
	for key, wantEnabled := range flags {
		var enabled, killed, version int
		var scopeType, scopeID string
		if err := gdb.Raw("SELECT scope_type, scope_id, enabled, killed, config_version FROM feature_flag WHERE feature_key = ?", key).Row().Scan(&scopeType, &scopeID, &enabled, &killed, &version); err != nil {
			t.Fatalf("读取开关 %s 失败: %v", key, err)
		}
		want := 0
		if wantEnabled {
			want = 1
		}
		if scopeType != "platform" || scopeID != "" || enabled != want || killed != 0 || version != 1 {
			t.Errorf("生产种子开关 %s=(%q,%q,%d,%d,%d)，期望 (platform,'',%d,0,1)", key, scopeType, scopeID, enabled, killed, version, want)
		}
	}
	if !flags[featureflag.BillingSaaSFee] || !flags[featureflag.PilotWhitelistOnly] ||
		flags[featureflag.CityAgentEnabled] || flags[featureflag.ChannelExternal] ||
		flags[featureflag.CityOfficialAccountEnable] || flags[featureflag.AgentRevenueEnabled] {
		t.Errorf("首期开关默认值不符合已确认口径: %+v", flags)
	}

	// 审计：1 条 seed.apply，actor_type=system，target=seed/prod，不含明文密码。
	if n := acCountRows(t, gdb, "audit_log", "action = 'seed.apply'"); n != 1 {
		t.Errorf("首次生产种子 seed.apply 审计数=%d，期望 1", n)
	}
	var actorType, targetType, targetID string
	if err := gdb.Raw("SELECT actor_type, target_type, target_id FROM audit_log WHERE action = 'seed.apply'").Row().Scan(&actorType, &targetType, &targetID); err != nil {
		t.Fatalf("读取 seed.apply 审计失败: %v", err)
	}
	if actorType != "system" || targetType != "seed" || targetID != "prod" {
		t.Errorf("seed.apply 审计=(%q,%q,%q)，期望 (system,seed,prod)", actorType, targetType, targetID)
	}
	if n := acCountRows(t, gdb, "audit_log", "CAST(after_json AS CHAR) LIKE ?", "%"+testPassword+"%"); n != 0 {
		t.Errorf("审计日志不得包含明文密码")
	}

	// 密码哈希 bcrypt cost=12 且不落明文。
	var credRaw string
	if err := gdb.Raw("SELECT CAST(credential_json AS CHAR) FROM user_identity WHERE external_subject = ?", seed.PlatformAdminUsername).Row().Scan(&credRaw); err != nil {
		t.Fatalf("读取 credential_json 失败: %v", err)
	}
	if strings.Contains(credRaw, testPassword) {
		t.Errorf("credential_json 不得包含明文密码")
	}
	if !strings.Contains(credRaw, `"algo": "bcrypt"`) || !strings.Contains(credRaw, `"cost": 12`) {
		t.Errorf("credential_json 应为 bcrypt cost=12 哈希，实际: %s", credRaw)
	}

	// ---- 3. 重复执行幂等：无新建、无新审计、行数与 ID 不变 ----
	second, err := seed.Run(ctx, gdb, prodOpts)
	if err != nil {
		t.Fatalf("第二次生产种子失败: %v", err)
	}
	if second.CreatedTotal() != 0 {
		t.Errorf("第二次生产种子 CreatedTotal=%d，期望 0", second.CreatedTotal())
	}
	if second.ExistingTotal() != 18 {
		t.Errorf("第二次生产种子 ExistingTotal=%d，期望 18", second.ExistingTotal())
	}
	if second.AuditWritten {
		t.Errorf("第二次生产种子不应重复写审计")
	}
	if second.PlatformID != first.PlatformID || second.CityID != first.CityID || second.MerchantID != first.MerchantID {
		t.Errorf("幂等重跑 ID 变化：first=(%s,%s,%s) second=(%s,%s,%s)",
			first.PlatformID, first.CityID, first.MerchantID, second.PlatformID, second.CityID, second.MerchantID)
	}
	if n := acCountRows(t, gdb, "audit_log", "action = 'seed.apply'"); n != 1 {
		t.Errorf("幂等重跑后 seed.apply 审计数=%d，期望仍为 1", n)
	}
	for _, tc := range []struct {
		table string
		want  int64
	}{
		{"platform", 1}, {"city", 1}, {"merchant", 1}, {"agent", 0},
		{"user", 2}, {"user_identity", 2}, {"role_grant", 2}, {"feature_flag", 6},
		{"tariff_version", 1}, {"pilot_whitelist", 2},
	} {
		if got := acCountRows(t, gdb, tc.table, ""); got != tc.want {
			t.Errorf("幂等重跑后 %s 行数=%d，期望 %d", tc.table, got, tc.want)
		}
	}

	// ---- 4. 测试种子（独立 test seed）：仅 TEST_ 前缀数据，不污染生产种子 ----
	testOpts := seed.Options{
		Mode:                  seed.ModeTest,
		PlatformName:          "验收专用平台",
		CityCode:              "SHOULD_BE_OVERRIDDEN",
		PlatformAdminPassword: testPassword,
		MerchantAdminPassword: testPassword,
		Now:                   now,
	}
	testRes, err := seed.Run(ctx, gdb, testOpts)
	if err != nil {
		t.Fatalf("测试种子失败: %v", err)
	}
	if testRes.Mode != seed.ModeTest {
		t.Fatalf("测试种子 Result.Mode=%q，期望 test", testRes.Mode)
	}
	if testRes.PlatformID == first.PlatformID || testRes.CityID == first.CityID || testRes.MerchantID == first.MerchantID {
		t.Errorf("测试种子不得复用生产种子实体：prod=(%s,%s,%s) test=(%s,%s,%s)",
			first.PlatformID, first.CityID, first.MerchantID, testRes.PlatformID, testRes.CityID, testRes.MerchantID)
	}
	var testPlatformName, testCityCode, testCityName, testMerchantName string
	_ = gdb.Raw("SELECT name FROM platform WHERE id = ?", testRes.PlatformID).Row().Scan(&testPlatformName)
	_ = gdb.Raw("SELECT code, name FROM city WHERE id = ?", testRes.CityID).Row().Scan(&testCityCode, &testCityName)
	_ = gdb.Raw("SELECT name FROM merchant WHERE id = ?", testRes.MerchantID).Row().Scan(&testMerchantName)
	for label, v := range map[string]string{
		"platform.name": testPlatformName, "city.code": testCityCode, "merchant.name": testMerchantName,
	} {
		if !strings.HasPrefix(v, seed.TestPrefix) {
			t.Errorf("测试种子 %s=%q 必须带 TEST_ 前缀", label, v)
		}
	}
	// 城市名称按 seed 约定为“测试城市”（TEST_CITY 编码已隔离），不仅依赖名称前缀。
	if testCityName != seed.TestCityName {
		t.Errorf("测试种子 city.name=%q，期望 %q", testCityName, seed.TestCityName)
	}
	if testCityCode != seed.TestCityCode || testCityName != seed.TestCityName || testMerchantName != seed.TestMerchantName {
		t.Errorf("测试种子 city=(%q,%q) merchant=%q，期望 (%q,%q,%q)",
			testCityCode, testCityName, testMerchantName, seed.TestCityCode, seed.TestCityName, seed.TestMerchantName)
	}
	var testSubjects []string
	if err := gdb.Raw("SELECT external_subject FROM user_identity WHERE provider = 'password' AND external_subject LIKE 'TEST\\_%' ORDER BY external_subject").Scan(&testSubjects).Error; err != nil {
		t.Fatalf("读取测试种子账号失败: %v", err)
	}
	if len(testSubjects) != 2 || testSubjects[0] != seed.TestMerchantAdminUsername || testSubjects[1] != seed.TestPlatformAdminUsername {
		t.Errorf("测试种子管理员账号=%v，期望 [%s %s]", testSubjects, seed.TestMerchantAdminUsername, seed.TestPlatformAdminUsername)
	}
	// 测试种子不写 feature_flag，生产种子 6 条开关保持原样。
	if got := acCountRows(t, gdb, "feature_flag", ""); got != 6 {
		t.Errorf("测试种子后 feature_flag=%d，期望仍为 6（测试种子不得写开关）", got)
	}
	if got := acCountRows(t, gdb, "feature_flag", "scope_type = 'platform' AND scope_id = '' AND enabled = 0 AND killed = 0 AND config_version = 1"); got != 4 {
		t.Errorf("生产种子关闭态开关数=%d，期望 4（city_agent/channel.external/city_official_account/agent_revenue）", got)
	}
	// 生产种子实体未被修改。
	if got := acCountRows(t, gdb, "platform", "id = ? AND name = ?", first.PlatformID, "夜宵共创"); got != 1 {
		t.Errorf("测试种子后生产平台被修改")
	}
	if got := acCountRows(t, gdb, "city", "id = ? AND code = ?", first.CityID, "CITY001"); got != 1 {
		t.Errorf("测试种子后生产城市被修改")
	}
	// 测试种子重复执行幂等。
	testSecond, err := seed.Run(ctx, gdb, testOpts)
	if err != nil {
		t.Fatalf("第二次测试种子失败: %v", err)
	}
	if testSecond.CreatedTotal() != 0 || testSecond.ExistingTotal() != 9 || testSecond.AuditWritten {
		t.Errorf("测试种子重跑应幂等：created=%d existing=%d audit=%v，期望 0/9/false",
			testSecond.CreatedTotal(), testSecond.ExistingTotal(), testSecond.AuditWritten)
	}

	// ---- 5. 验收夹具（harness acSeed）全部使用 TEST_ 前缀；验收 DSN 强制 _test 库 ----
	gdb = acSetup(t)
	f := acSeed(t, gdb)
	for _, q := range []struct{ table, col, id string }{
		{"platform", "name", f.platformID},
		{"city", "code", f.cityA},
		{"city", "code", f.cityB},
		{"merchant", "name", f.merchantA1},
		{"merchant", "name", f.merchantA2},
		{"merchant", "name", f.merchantB1},
	} {
		var v string
		if err := gdb.Raw("SELECT `"+q.col+"` FROM `"+q.table+"` WHERE id = ?", q.id).Row().Scan(&v); err != nil {
			t.Fatalf("读取验收夹具 %s.%s 失败: %v", q.table, q.col, err)
		}
		if !strings.HasPrefix(v, seed.TestPrefix) {
			t.Errorf("验收夹具 %s.%s=%q 必须带 TEST_ 前缀", q.table, q.col, v)
		}
	}
	for _, id := range []string{f.adminID, f.operatorID, f.agentID, f.ownerID, f.staffID, f.custID, f.cust2ID} {
		var dn string
		if err := gdb.Raw("SELECT display_name FROM user WHERE id = ?", id).Row().Scan(&dn); err != nil {
			t.Fatalf("读取夹具用户失败: %v", err)
		}
		if !strings.HasPrefix(dn, seed.TestPrefix) {
			t.Errorf("验收夹具用户 display_name=%q 必须带 TEST_ 前缀", dn)
		}
	}
	for _, tok := range f.tokens {
		if !strings.HasPrefix(tok, seed.TestPrefix) {
			t.Errorf("验收夹具 token=%q 必须带 TEST_ 前缀", tok)
		}
	}
	// acceptanceDSN 对非 _test 库直接 Fatal（此处验证其守卫逻辑：非 _test 名字被识别）。
	if name := dbNameFromDSN("deliciousfood:deliciousfood@tcp(127.0.0.1:3306)/deliciousfood?charset=utf8mb4"); strings.HasSuffix(name, "_test") {
		t.Errorf("生产库名 %q 不应被识别为 _test 验收库", name)
	}
	// 验收测试源码不得引用生产种子占位名作为写入数据（允许 ac07 自身断言生产占位名；其余文件不得出现）。
	for _, path := range []string{"ac01_org_isolation_test.go", "ac02_city_agent_test.go", "ac03_channel_account_test.go", "ac04_frontend_same_api_test.go", "ac05_ai_degraded_test.go", "ac06_bypass_idempotency_pilot_test.go", "ac06_migrations_authz_flags_test.go"} {
		src := mustReadRepoFile(t, "services", "api", "tests", "acceptance", path)
		for _, banned := range []string{"'示例城市'", "'示例商户'", `"示例城市"`, `"示例商户"`} {
			if strings.Contains(src, banned) {
				t.Errorf("验收脚本 %s 不得写入生产占位名 %s", path, banned)
			}
		}
	}
}
