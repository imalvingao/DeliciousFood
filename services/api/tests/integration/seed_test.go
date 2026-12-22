package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/seed"
)

const (
	testPlatformAdminPassword = "DummyPlatform#Passw0rd"
	testMerchantAdminPassword = "DummyMerchant#Passw0rd"
)

func baseSeedOptions(mode seed.Mode, now time.Time) seed.Options {
	return seed.Options{
		Mode:                  mode,
		PlatformName:          "夜宵共创",
		CityCode:              "CITY001",
		PlatformAdminPassword: testPlatformAdminPassword,
		MerchantAdminPassword: testMerchantAdminPassword,
		Now:                   now,
	}
}

func countRows(t *testing.T, gdb *gorm.DB, table string, where string, args ...any) int64 {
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

// TestSeedProdIdempotentAndExactCounts 验证生产种子幂等（重复执行结果一致）且恰为：
// 1 平台 1 城市 1 商户 0 代理 1 平台管理员 1 商户管理员 + 6 首期开关
// + 1 条首期费率（660 分/有效营业日） + 2 条试点白名单（城市/商户）。
func TestSeedProdIdempotentAndExactCounts(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC)

	first, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeProd, now))
	if err != nil {
		t.Fatalf("首次生产种子失败: %v", err)
	}
	if first.Mode != seed.ModeProd {
		t.Fatalf("Mode = %q, want prod", first.Mode)
	}
	wantCreated := map[string]int{
		seed.EntityPlatform: 1, seed.EntityCity: 1, seed.EntityMerchant: 1,
		seed.EntityUser: 2, seed.EntityUserIdentity: 2, seed.EntityRoleGrant: 2,
		seed.EntityFeatureFlag: 6, seed.EntityTariffVersion: 1, seed.EntityPilotWhitelist: 2,
		seed.EntityAgent: 0,
	}
	for entity, want := range wantCreated {
		got := first.Entities[entity].Created
		if got != want {
			t.Errorf("首次 seed 实体 %s 新建 = %d，期望 %d", entity, got, want)
		}
		if first.Entities[entity].Existing != 0 {
			t.Errorf("首次 seed 实体 %s 已存在 = %d，期望 0", entity, first.Entities[entity].Existing)
		}
	}
	if first.CreatedTotal() != 18 {
		t.Fatalf("首次 seed 新建总数 = %d，期望 18", first.CreatedTotal())
	}
	if !first.AuditWritten {
		t.Fatalf("首次 seed 应写入审计日志")
	}
	if first.PlatformID == "" || first.CityID == "" || first.MerchantID == "" {
		t.Fatalf("seed 应返回 platform/city/merchant ID")
	}
	for _, id := range []string{first.PlatformID, first.CityID, first.MerchantID} {
		if len(id) != 26 {
			t.Fatalf("返回 ID 长度 = %d，期望 26：%q", len(id), id)
		}
	}

	// 断言落库结果。
	var platformName, platformStatus string
	if err := gdb.Raw("SELECT name, status FROM platform").Row().Scan(&platformName, &platformStatus); err != nil {
		t.Fatalf("读取 platform 失败: %v", err)
	}
	if platformName != "夜宵共创" || platformStatus != "active" {
		t.Fatalf("platform = (%q,%q)，期望 (夜宵共创, active)", platformName, platformStatus)
	}
	if countRows(t, gdb, "platform", "") != 1 {
		t.Fatalf("platform 行数 != 1")
	}

	var cityCode, cityTZ, cityStatus string
	var cutoff int
	if err := gdb.Raw("SELECT code, timezone, status, business_day_cutoff_hours FROM city WHERE id = ?", first.CityID).Row().Scan(&cityCode, &cityTZ, &cityStatus, &cutoff); err != nil {
		t.Fatalf("读取 city 失败: %v", err)
	}
	if cityCode != "CITY001" || cityTZ != "Asia/Shanghai" || cityStatus != "active" || cutoff != 6 {
		t.Fatalf("city = (%q,%q,%q,%d)，期望 (CITY001, Asia/Shanghai, active, 6)", cityCode, cityTZ, cityStatus, cutoff)
	}

	var mName, mStatus, mCity, mPlatform string
	if err := gdb.Raw("SELECT name, status, city_id, platform_id FROM merchant WHERE id = ?", first.MerchantID).Row().Scan(&mName, &mStatus, &mCity, &mPlatform); err != nil {
		t.Fatalf("读取 merchant 失败: %v", err)
	}
	if mName != seed.DefaultMerchantName || mStatus != "active" || mCity != first.CityID || mPlatform != first.PlatformID {
		t.Fatalf("merchant = (%q,%q,%q,%q) 不符合期望", mName, mStatus, mCity, mPlatform)
	}
	if countRows(t, gdb, "agent", "") != 0 {
		t.Fatalf("生产种子不得创建任何 agent")
	}

	// 用户与密码身份。
	if countRows(t, gdb, "user", "") != 2 || countRows(t, gdb, "user_identity", "provider = 'password'") != 2 {
		t.Fatalf("期望 2 个用户与 2 条 password 身份")
	}
	for _, username := range []string{seed.PlatformAdminUsername, seed.MerchantAdminUsername} {
		var userID, provider, appID, subject, credRaw string
		if err := gdb.Raw(
			"SELECT ui.user_id, ui.provider, ui.app_id, ui.external_subject, CAST(ui.credential_json AS CHAR) FROM user_identity ui WHERE ui.external_subject = ?", username,
		).Row().Scan(&userID, &provider, &appID, &subject, &credRaw); err != nil {
			t.Fatalf("读取身份 %s 失败: %v", username, err)
		}
		if provider != "password" || appID != "" || subject != username {
			t.Fatalf("身份自然键异常: provider=%q app_id=%q subject=%q", provider, appID, subject)
		}
		// 明文密码不得出现在 credential_json 中。
		pw := testPlatformAdminPassword
		if username == seed.MerchantAdminUsername {
			pw = testMerchantAdminPassword
		}
		if strings.Contains(credRaw, pw) {
			t.Fatalf("credential_json 不得包含明文密码")
		}
		var hash string
		if err := gdb.Raw("SELECT JSON_UNQUOTE(JSON_EXTRACT(credential_json, '$.password_hash')) FROM user_identity WHERE external_subject = ?", username).Row().Scan(&hash); err != nil {
			t.Fatalf("读取密码哈希失败: %v", err)
		}
		if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)); err != nil {
			t.Fatalf("身份 %s 的 bcrypt 哈希与初始密码不匹配: %v", username, err)
		}
		cost, err := bcrypt.Cost([]byte(hash))
		if err != nil || cost != 12 {
			t.Fatalf("bcrypt cost = %d（err=%v），期望 12", cost, err)
		}
	}

	// 授权：platform_admin 仅 1、merchant_owner 仅 1，且商户老板为商户管理员用户。
	if countRows(t, gdb, "role_grant", "role = 'platform_admin' AND status = 'active'") != 1 {
		t.Fatalf("期望恰有 1 条生效 platform_admin 授权")
	}
	if countRows(t, gdb, "role_grant", "role = 'merchant_owner' AND status = 'active'") != 1 {
		t.Fatalf("期望恰有 1 条生效 merchant_owner 授权")
	}
	var ownerRoleScopeType, ownerRoleScopeID, merchantOwnerUserID, ownerDisplayName string
	if err := gdb.Raw("SELECT scope_type, scope_id FROM role_grant WHERE role = 'merchant_owner' AND status = 'active'").Row().Scan(&ownerRoleScopeType, &ownerRoleScopeID); err != nil {
		t.Fatalf("读取 merchant_owner 授权失败: %v", err)
	}
	if ownerRoleScopeType != "merchant" || ownerRoleScopeID != first.MerchantID {
		t.Fatalf("merchant_owner 授权范围 = (%q,%q)，期望 (merchant,%s)", ownerRoleScopeType, ownerRoleScopeID, first.MerchantID)
	}
	if err := gdb.Raw("SELECT m.owner_user_id, u.display_name FROM merchant m JOIN user u ON u.id = m.owner_user_id WHERE m.id = ?", first.MerchantID).Row().Scan(&merchantOwnerUserID, &ownerDisplayName); err != nil {
		t.Fatalf("读取商户老板失败: %v", err)
	}
	if merchantOwnerUserID != ownerRoleScopeID {
		// 商户的 owner_user_id 应与 merchant_owner 授权指向同一用户。
		var ownerGrantUserID string
		if err := gdb.Raw("SELECT user_id FROM role_grant WHERE role = 'merchant_owner' AND status = 'active'").Row().Scan(&ownerGrantUserID); err != nil {
			t.Fatalf("读取 merchant_owner 用户失败: %v", err)
		}
		if ownerGrantUserID != merchantOwnerUserID {
			t.Fatalf("商户老板用户 %s 与 merchant_owner 授权用户 %s 不一致", merchantOwnerUserID, ownerGrantUserID)
		}
	}
	var paScopeType, paScopeID string
	if err := gdb.Raw("SELECT scope_type, scope_id FROM role_grant WHERE role = 'platform_admin' AND status = 'active'").Row().Scan(&paScopeType, &paScopeID); err != nil {
		t.Fatalf("读取 platform_admin 授权失败: %v", err)
	}
	if paScopeType != "platform" || paScopeID != "" {
		t.Fatalf("platform_admin 授权范围 = (%q,%q)，期望 (platform,'')", paScopeType, paScopeID)
	}

	// 首期开关：恰 6 条平台级开关，值与已确认口径一致。
	flags := seed.FirstPhaseFlags()
	if len(flags) != 6 {
		t.Fatalf("FirstPhaseFlags 数量 = %d，期望 6", len(flags))
	}
	if countRows(t, gdb, "feature_flag", "") != 6 {
		t.Fatalf("生产种子应恰有 6 条 feature_flag，实际 %d", countRows(t, gdb, "feature_flag", ""))
	}
	for key, wantEnabled := range flags {
		if !featureflag.IsKnown(key) {
			t.Fatalf("开关 %q 不是 canonical key", key)
		}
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
			t.Fatalf("开关 %s = (%q,%q,%d,%d,%d)，期望 (platform,'',%d,0,1)", key, scopeType, scopeID, enabled, killed, version, want)
		}
	}
	if flags[featureflag.BillingSaaSFee] != true || flags[featureflag.PilotWhitelistOnly] != true ||
		flags[featureflag.CityAgentEnabled] != false || flags[featureflag.ChannelExternal] != false ||
		flags[featureflag.CityOfficialAccountEnable] != false || flags[featureflag.AgentRevenueEnabled] != false {
		t.Fatalf("首期开关默认值不符合已确认口径: %+v", flags)
	}

	// 首期费率：恰 1 条 active v1 saas_day_fee 660 分，归属生产平台。
	if countRows(t, gdb, "tariff_version", "") != 1 {
		t.Fatalf("生产种子应恰有 1 条 tariff_version，实际 %d", countRows(t, gdb, "tariff_version", ""))
	}
	var tPlatformID, tFeeType, tStatus string
	var tVersion, tAmount, tRatioBp int
	var tEffectiveFrom string
	var tEffectiveTo *string
	if err := gdb.Raw(
		"SELECT platform_id, fee_type, version, amount_fen, ratio_bp, DATE_FORMAT(effective_from, '%Y-%m-%d %H:%i:%s'), DATE_FORMAT(effective_to, '%Y-%m-%d %H:%i:%s'), status FROM tariff_version",
	).Row().Scan(&tPlatformID, &tFeeType, &tVersion, &tAmount, &tRatioBp, &tEffectiveFrom, &tEffectiveTo, &tStatus); err != nil {
		t.Fatalf("读取 tariff_version 失败: %v", err)
	}
	if tPlatformID != first.PlatformID || tFeeType != seed.FeeTypeSaaSDayFee || tVersion != seed.DefaultTariffVersion ||
		tAmount != seed.DefaultSaaSDayFeeFen || tRatioBp != 0 || tStatus != "active" || tEffectiveTo != nil {
		t.Fatalf("tariff_version = (platform=%s,%q,v%d,%d分,bp=%d,%s,to=%v,%q)，期望首期活跃 v1 660 分",
			tPlatformID, tFeeType, tVersion, tAmount, tRatioBp, tEffectiveFrom, tEffectiveTo, tStatus)
	}
	if seed.DefaultSaaSDayFeeFen != 660 {
		t.Fatalf("DefaultSaaSDayFeeFen = %d，期望 660（6.6 元/有效营业日）", seed.DefaultSaaSDayFeeFen)
	}
	if tEffectiveFrom != "2026-06-01 02:00:00" {
		t.Fatalf("tariff_version.effective_from = %q，期望种子时间 2026-06-01 02:00:00", tEffectiveFrom)
	}

	// 首期试点白名单：恰 2 条（city + merchant），均为 active/enabled 且不过期。
	if countRows(t, gdb, "pilot_whitelist", "") != 2 {
		t.Fatalf("生产种子应恰有 2 条 pilot_whitelist，实际 %d", countRows(t, gdb, "pilot_whitelist", ""))
	}
	if countRows(t, gdb, "pilot_whitelist", "scope_type = 'city' AND scope_id = ? AND status = 'active' AND enabled = 1 AND expires_at IS NULL", first.CityID) != 1 {
		t.Fatalf("缺少首期城市试点白名单条目")
	}
	if countRows(t, gdb, "pilot_whitelist", "scope_type = 'merchant' AND scope_id = ? AND status = 'active' AND enabled = 1 AND expires_at IS NULL", first.MerchantID) != 1 {
		t.Fatalf("缺少首期商户试点白名单条目")
	}
	if countRows(t, gdb, "pilot_whitelist", "scope_type = 'user'") != 0 {
		t.Fatalf("生产种子不应预置用户级白名单")
	}

	// 首次执行写入 1 条 seed.apply 审计（system）。
	if countRows(t, gdb, "audit_log", "action = 'seed.apply'") != 1 {
		t.Fatalf("首次 seed 应写入 1 条 seed.apply 审计")
	}
	var actorType, targetType, targetID string
	if err := gdb.Raw("SELECT actor_type, target_type, target_id FROM audit_log WHERE action = 'seed.apply'").Row().Scan(&actorType, &targetType, &targetID); err != nil {
		t.Fatalf("读取 seed 审计失败: %v", err)
	}
	if actorType != "system" || targetType != "seed" || targetID != "prod" {
		t.Fatalf("seed 审计 = (%q,%q,%q)，期望 (system,seed,prod)", actorType, targetType, targetID)
	}
	if countRows(t, gdb, "audit_log", "CAST(after_json AS CHAR) LIKE ?", "%"+testPlatformAdminPassword+"%") != 0 ||
		countRows(t, gdb, "audit_log", "CAST(after_json AS CHAR) LIKE ?", "%"+testMerchantAdminPassword+"%") != 0 {
		t.Fatalf("审计日志不得包含明文密码")
	}

	// 第二次执行：全部命中已存在，不新建、不写审计、ID 不变。
	second, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeProd, now.Add(24*time.Hour)))
	if err != nil {
		t.Fatalf("二次生产种子失败: %v", err)
	}
	if second.CreatedTotal() != 0 {
		t.Fatalf("二次 seed 新建总数 = %d，期望 0", second.CreatedTotal())
	}
	if second.ExistingTotal() != 18 {
		t.Fatalf("二次 seed 已存在总数 = %d，期望 18", second.ExistingTotal())
	}
	if second.AuditWritten {
		t.Fatalf("二次 seed 无新建时不应写审计")
	}
	if second.PlatformID != first.PlatformID || second.CityID != first.CityID || second.MerchantID != first.MerchantID {
		t.Fatalf("二次 seed 返回的 ID 与首次不一致: %+v vs %+v", second, first)
	}
	for _, table := range []string{"platform", "city", "merchant", "user", "user_identity", "role_grant", "feature_flag", "tariff_version", "pilot_whitelist", "agent"} {
		var want int64
		switch table {
		case "platform", "city", "merchant":
			want = 1
		case "user", "user_identity", "role_grant":
			want = 2
		case "feature_flag":
			want = 6
		case "tariff_version":
			want = 1
		case "pilot_whitelist":
			want = 2
		}
		if got := countRows(t, gdb, table, ""); got != want {
			t.Fatalf("二次 seed 后 %s 行数 = %d，期望 %d", table, got, want)
		}
	}
	if countRows(t, gdb, "audit_log", "action = 'seed.apply'") != 1 {
		t.Fatalf("二次 seed 后 seed.apply 审计应仍为 1 条")
	}
}

// TestSeedMissingPasswordRollsBack 验证缺少初始密码时拒绝创建身份且整个事务回滚。
func TestSeedMissingPasswordRollsBack(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC)

	opts := baseSeedOptions(seed.ModeProd, now)
	opts.MerchantAdminPassword = ""
	if _, err := seed.Run(ctx, gdb, opts); err == nil {
		t.Fatalf("缺少商户管理员密码时应报错")
	} else if !strings.Contains(err.Error(), seed.EnvMerchantAdminPassword) {
		t.Fatalf("错误信息应提示环境变量 %s，实际: %v", seed.EnvMerchantAdminPassword, err)
	}
	// 整个事务回滚：平台/城市/用户/身份均不得残留。
	for _, table := range []string{"platform", "city", "merchant", "user", "user_identity", "role_grant", "feature_flag", "tariff_version", "pilot_whitelist", "audit_log"} {
		if n := countRows(t, gdb, table, ""); n != 0 {
			t.Fatalf("失败后 %s 应回滚为空，实际 %d 行", table, n)
		}
	}

	opts = baseSeedOptions(seed.ModeProd, now)
	opts.PlatformAdminPassword = ""
	if _, err := seed.Run(ctx, gdb, opts); err == nil {
		t.Fatalf("缺少平台管理员密码时应报错")
	} else if !strings.Contains(err.Error(), seed.EnvPlatformAdminPassword) {
		t.Fatalf("错误信息应提示环境变量 %s，实际: %v", seed.EnvPlatformAdminPassword, err)
	}

	// 超过 bcrypt 72 字节上限同样拒绝。
	opts = baseSeedOptions(seed.ModeProd, now)
	opts.PlatformAdminPassword = strings.Repeat("x", 73)
	if _, err := seed.Run(ctx, gdb, opts); err == nil || !strings.Contains(err.Error(), "72") {
		t.Fatalf("超长密码应报 bcrypt 上限错误，实际: %v", err)
	}
}

// TestSeedTestModeIsolated 验证 test 种子使用 TEST_ 前缀并与生产数据隔离，且同样幂等。
func TestSeedTestModeIsolated(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC)

	prod, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeProd, now))
	if err != nil {
		t.Fatalf("生产种子失败: %v", err)
	}
	testRes, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeTest, now))
	if err != nil {
		t.Fatalf("测试种子失败: %v", err)
	}
	if testRes.Mode != seed.ModeTest {
		t.Fatalf("Mode = %q, want test", testRes.Mode)
	}
	if testRes.PlatformID == prod.PlatformID || testRes.CityID == prod.CityID || testRes.MerchantID == prod.MerchantID {
		t.Fatalf("测试种子不得复用生产记录 ID")
	}
	if testRes.CreatedTotal() != 9 {
		t.Fatalf("测试种子新建总数 = %d，期望 9", testRes.CreatedTotal())
	}
	if testRes.Entities[seed.EntityFeatureFlag].Created != 0 {
		t.Fatalf("测试种子不得写 feature_flag（scope_id 为空无法按平台隔离）")
	}
	if testRes.Entities[seed.EntityAgent].Created != 0 {
		t.Fatalf("测试种子不得创建 agent")
	}
	if testRes.Entities[seed.EntityTariffVersion].Created != 0 || testRes.Entities[seed.EntityPilotWhitelist].Created != 0 {
		t.Fatalf("测试种子不得创建 tariff_version / pilot_whitelist")
	}

	// 生产数据保持原样，且仍恰为 1 条。
	if countRows(t, gdb, "platform", "name = ?", "夜宵共创") != 1 {
		t.Fatalf("生产平台被破坏")
	}
	if countRows(t, gdb, "city", "platform_id = ? AND code = 'CITY001'", prod.PlatformID) != 1 {
		t.Fatalf("生产城市被破坏")
	}
	if countRows(t, gdb, "feature_flag", "") != 6 {
		t.Fatalf("测试种子不应改动生产开关数量")
	}
	if countRows(t, gdb, "tariff_version", "") != 1 || countRows(t, gdb, "pilot_whitelist", "") != 2 {
		t.Fatalf("测试种子不应改动生产费率/白名单数量")
	}
	if countRows(t, gdb, "user_identity", "provider = 'password' AND external_subject IN (?, ?)", seed.PlatformAdminUsername, seed.MerchantAdminUsername) != 2 {
		t.Fatalf("生产管理员身份被破坏")
	}

	// 测试数据均带 TEST_ 前缀。
	var testPlatformName, testCityCode, testCityName, testMerchantName string
	_ = gdb.Raw("SELECT name FROM platform WHERE id = ?", testRes.PlatformID).Row().Scan(&testPlatformName)
	_ = gdb.Raw("SELECT code, name FROM city WHERE id = ?", testRes.CityID).Row().Scan(&testCityCode, &testCityName)
	_ = gdb.Raw("SELECT name FROM merchant WHERE id = ?", testRes.MerchantID).Row().Scan(&testMerchantName)
	if testPlatformName != "TEST_夜宵共创" || testCityCode != seed.TestCityCode || testCityName != seed.TestCityName || testMerchantName != seed.TestMerchantName {
		t.Fatalf("测试数据命名异常: platform=%q city=(%q,%q) merchant=%q", testPlatformName, testCityCode, testCityName, testMerchantName)
	}
	for _, username := range []string{seed.TestPlatformAdminUsername, seed.TestMerchantAdminUsername} {
		if !strings.HasPrefix(username, seed.TestPrefix) {
			t.Fatalf("测试账号应带 TEST_ 前缀: %s", username)
		}
		if countRows(t, gdb, "user_identity", "provider = 'password' AND external_subject = ?", username) != 1 {
			t.Fatalf("缺少测试账号身份 %s", username)
		}
	}
	if countRows(t, gdb, "role_grant", "status = 'active'") != 4 {
		t.Fatalf("生产+测试应共 4 条生效授权，实际 %d", countRows(t, gdb, "role_grant", "status = 'active'"))
	}

	// 测试种子二次执行幂等。
	again, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeTest, now.Add(time.Hour)))
	if err != nil {
		t.Fatalf("二次测试种子失败: %v", err)
	}
	if again.CreatedTotal() != 0 || again.ExistingTotal() != 9 || again.AuditWritten {
		t.Fatalf("二次测试种子 = created %d, existing %d, audit %v；期望 0/9/false", again.CreatedTotal(), again.ExistingTotal(), again.AuditWritten)
	}
	if again.PlatformID != testRes.PlatformID || again.CityID != testRes.CityID || again.MerchantID != testRes.MerchantID {
		t.Fatalf("二次测试种子 ID 不一致")
	}

	// 测试种子在干净库单独执行也只产生 TEST_ 数据，无生产数据。
	resetSchema(t)
	gdb = openDB(t)
	only, err := seed.Run(ctx, gdb, baseSeedOptions(seed.ModeTest, now))
	if err != nil {
		t.Fatalf("干净库测试种子失败: %v", err)
	}
	if countRows(t, gdb, "platform", "") != 1 || countRows(t, gdb, "platform", "name LIKE 'TEST\\_%'") != 1 {
		t.Fatalf("干净库测试种子应仅创建 TEST_ 平台")
	}
	if countRows(t, gdb, "city", "code = ?", "CITY001") != 0 {
		t.Fatalf("测试种子不得创建生产城市 CITY001")
	}
	if only.Entities[seed.EntityFeatureFlag].Created != 0 {
		t.Fatalf("测试种子不得创建 feature_flag")
	}
	if countRows(t, gdb, "tariff_version", "") != 0 || countRows(t, gdb, "pilot_whitelist", "") != 0 {
		t.Fatalf("测试种子不得创建 tariff_version / pilot_whitelist")
	}
}

// TestSeedCustomPlatformNameAndCityCode 验证平台名称与城市编码来自配置并可覆盖。
func TestSeedCustomPlatformNameAndCityCode(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC)

	opts := baseSeedOptions(seed.ModeProd, now)
	opts.PlatformName = "  自定义平台  "
	opts.CityCode = "SZ001"
	res, err := seed.Run(ctx, gdb, opts)
	if err != nil {
		t.Fatalf("自定义名称/编码种子失败: %v", err)
	}
	var name, code string
	_ = gdb.Raw("SELECT name FROM platform WHERE id = ?", res.PlatformID).Row().Scan(&name)
	_ = gdb.Raw("SELECT code FROM city WHERE id = ?", res.CityID).Row().Scan(&code)
	if name != "自定义平台" {
		t.Fatalf("平台名称 = %q，期望去空白后的 自定义平台", name)
	}
	if code != "SZ001" {
		t.Fatalf("城市编码 = %q，期望 SZ001", code)
	}

	// test 模式忽略自定义 CityCode，始终 TEST_CITY。
	testOpts := baseSeedOptions(seed.ModeTest, now)
	testOpts.CityCode = "OTHER"
	testRes, err := seed.Run(ctx, gdb, testOpts)
	if err != nil {
		t.Fatalf("测试种子失败: %v", err)
	}
	var testCode string
	_ = gdb.Raw("SELECT code FROM city WHERE id = ?", testRes.CityID).Row().Scan(&testCode)
	if testCode != seed.TestCityCode {
		t.Fatalf("test 模式城市编码 = %q，期望 %s", testCode, seed.TestCityCode)
	}
}

// TestSeedProdRejectsTestPrefixAndInvalidOptions 验证参数校验（生产禁止 TEST_ 前缀等）。
func TestSeedProdRejectsTestPrefixAndInvalidOptions(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 2, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		opts seed.Options
		want string
	}{
		{"非法模式", seed.Options{Mode: "dev", PlatformName: "夜宵共创", CityCode: "CITY001", Now: now}, "运行模式非法"},
		{"空平台名", seed.Options{Mode: seed.ModeProd, PlatformName: "  ", CityCode: "CITY001", Now: now}, "平台名称"},
		{"过长平台名", seed.Options{Mode: seed.ModeProd, PlatformName: strings.Repeat("长", 129), CityCode: "CITY001", Now: now}, "平台名称长度"},
		{"生产空城市编码", seed.Options{Mode: seed.ModeProd, PlatformName: "夜宵共创", CityCode: "", Now: now}, "城市编码"},
		{"生产 TEST_ 前缀", seed.Options{Mode: seed.ModeProd, PlatformName: "夜宵共创", CityCode: "TEST_CITY", Now: now}, "TEST_"},
		{"非法城市编码字符", seed.Options{Mode: seed.ModeProd, PlatformName: "夜宵共创", CityCode: "CITY 001", Now: now}, "城市编码"},
		{"过长城市编码", seed.Options{Mode: seed.ModeProd, PlatformName: "夜宵共创", CityCode: strings.Repeat("A", 33), Now: now}, "城市编码"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := seed.Run(ctx, gdb, tc.opts)
			if err == nil {
				t.Fatalf("期望参数校验失败")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误信息 = %q，期望包含 %q", err.Error(), tc.want)
			}
		})
	}
	if n := countRows(t, gdb, "platform", ""); n != 0 {
		t.Fatalf("非法参数不得写入任何数据，platform 行数 = %d", n)
	}

	if _, err := seed.Run(ctx, nil, baseSeedOptions(seed.ModeProd, now)); err == nil {
		t.Fatalf("gdb 为 nil 应报错")
	}
}
