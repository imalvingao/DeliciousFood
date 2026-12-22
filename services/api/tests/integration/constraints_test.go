package integration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/audit"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/dberr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
)

// 夹具 ID：固定 26 位（CHAR(26)），避免随机性影响可读性。
func fixID(n int) string { return fmt.Sprintf("01CONSTRAINT%014d", n) }

func mustExec(t *testing.T, gdb *gorm.DB, sql string, args ...any) {
	t.Helper()
	if err := gdb.Exec(sql, args...).Error; err != nil {
		t.Fatalf("执行 SQL 失败: %v\nSQL: %s", err, sql)
	}
}

// mysqlErrNo 提取 *mysql.MySQLError 的错误码；非 MySQL 错误返回 0。
func mysqlErrNo(err error) uint16 {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number
	}
	return 0
}

// wantMySQLErr 断言 err 为指定错误码的 MySQL 错误。
func wantMySQLErr(t *testing.T, err error, want uint16, label string) *mysql.MySQLError {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: 期望 MySQL 错误 %d，实际插入成功", label, want)
	}
	var me *mysql.MySQLError
	if !errors.As(err, &me) {
		t.Fatalf("%s: 期望 *mysql.MySQLError(%d)，实际 %T: %v", label, want, err, err)
	}
	if me.Number != want {
		t.Fatalf("%s: MySQL 错误码 = %d（%s），期望 %d", label, me.Number, me.Message, want)
	}
	return me
}

// seedBaseFixture 在干净库中写入一组最小合法基础数据（平台/城市/用户/代理/商户）。
func seedBaseFixture(t *testing.T, gdb *gorm.DB) (platformID, cityID, userID, agentID, merchantID string) {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	platformID = fixID(1)
	cityID = fixID(2)
	userID = fixID(3)
	agentID = fixID(4)
	merchantID = fixID(5)
	mustExec(t, gdb, "INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, '测试平台', 'active', ?, ?)", platformID, now, now)
	mustExec(t, gdb, "INSERT INTO city (id, platform_id, code, name, created_at, updated_at) VALUES (?, ?, 'CITY001', '示例城市', ?, ?)", cityID, platformID, now, now)
	mustExec(t, gdb, "INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', '测试用户', ?, ?)", userID, now, now)
	mustExec(t, gdb, "INSERT INTO agent (id, platform_id, name, status, created_at, updated_at) VALUES (?, ?, '测试代理', 'active', ?, ?)", agentID, platformID, now, now)
	mustExec(t, gdb, "INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, '测试商户', 'active', ?, ?)",
		merchantID, platformID, cityID, userID, now, now)
	return
}

// TestConstraintUniqueKeys 验证 §2.2 A 组唯一约束（重复插入失败）。
func TestConstraintUniqueKeys(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	platformID, cityID, userID, agentID, merchantID := seedBaseFixture(t, gdb)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("city(platform_id,code) 唯一", func(t *testing.T) {
		err := gdb.Exec(
			"INSERT INTO city (id, platform_id, code, name, created_at, updated_at) VALUES (?, ?, 'CITY001', '重复城市', ?, ?)",
			fixID(100), platformID, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复城市编码")
		// 不同平台允许相同 code
		pid2 := fixID(101)
		mustExec(t, gdb, "INSERT INTO platform (id, name, created_at, updated_at) VALUES (?, '第二平台', ?, ?)", pid2, now, now)
		mustExec(t, gdb, "INSERT INTO city (id, platform_id, code, name, created_at, updated_at) VALUES (?, ?, 'CITY001', '另一平台城市', ?, ?)", fixID(102), pid2, now, now)
	})

	t.Run("user_identity(provider,app_id,external_subject) 唯一", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'password', '', 'alice', ?, ?)", fixID(110), userID, now, now)
		err := gdb.Exec(
			"INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'password', '', 'alice', ?, ?)",
			fixID(111), userID, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复密码身份")
		// 同 subject 不同 provider 可共存
		mustExec(t, gdb, "INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'phone', '', 'alice', ?, ?)", fixID(112), userID, now, now)
	})

	t.Run("merchant_customer(merchant_id,user_id) 唯一且 user 不唯一", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'followed', ?, ?)", fixID(120), merchantID, userID, now, now)
		err := gdb.Exec(
			"INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'none', ?, ?)",
			fixID(121), merchantID, userID, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "同商户同用户重复")
		// 同一用户可以关联多个商户（user 不唯一）
		m2 := fixID(122)
		mustExec(t, gdb, "INSERT INTO merchant (id, platform_id, city_id, name, status, created_at, updated_at) VALUES (?, ?, ?, '第二商户', 'active', ?, ?)", m2, platformID, cityID, now, now)
		mustExec(t, gdb, "INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'followed', ?, ?)", fixID(123), m2, userID, now, now)
	})

	t.Run("auth_session.token_hash 唯一且为 64 位", func(t *testing.T) {
		hash := strings.Repeat("a", 64)
		mustExec(t, gdb, "INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, 'customer', ?, ?, ?)", fixID(130), userID, hash, now.Add(time.Hour), now, now)
		err := gdb.Exec(
			"INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, 'customer', ?, ?, ?)",
			fixID(131), userID, hash, now.Add(time.Hour), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复 token_hash")
		// 超长 token_hash 被拒绝（1406 Data too long 或 1265）
		long := strings.Repeat("b", 65)
		err = gdb.Exec(
			"INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, 'customer', ?, ?, ?)",
			fixID(132), userID, long, now.Add(time.Hour), now, now,
		).Error
		if err == nil {
			t.Fatalf("token_hash 超过 64 位应被拒绝")
		}
		if no := mysqlErrNo(err); no != dberr.CodeDataTooLong && no != dberr.CodeTruncatedValue && no != dberr.CodeIncorrectValue {
			t.Fatalf("超长 token_hash 错误码 = %d（%v），期望长度类错误", no, err)
		}
	})

	t.Run("role_grant active_key 仅对生效行唯一", func(t *testing.T) {
		insertGrant := func(id, scopeType, scopeID, status string) error {
			return gdb.Exec(
				"INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'city_operator', ?, ?, ?, ?, ?)",
				id, userID, scopeType, scopeID, status, now, now,
			).Error
		}
		mustExec(t, gdb, "INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'city_operator', 'city', ?, 'active', ?, ?)", fixID(140), userID, cityID, now, now)
		err := insertGrant(fixID(141), "city", cityID, "active")
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复生效授权")
		// 先撤销旧行后可再次授予（active_key 仅对 active 行非 NULL）
		mustExec(t, gdb, "UPDATE role_grant SET status='revoked', revoked_at=?, updated_at=? WHERE id=?", now, now, fixID(140))
		mustExec(t, gdb, "INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'city_operator', 'city', ?, 'active', ?, ?)", fixID(142), userID, cityID, now, now)
		// 多条已撤销记录允许共存（active_key 为 NULL，唯一索引忽略 NULL）
		mustExec(t, gdb, "INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'city_operator', 'city', ?, 'revoked', ?, ?)", fixID(143), userID, cityID, now, now)
		// 同用户不同角色/不同范围可同时生效
		mustExec(t, gdb, "INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'city_agent', 'city', ?, 'active', ?, ?)", fixID(144), userID, cityID, now, now)
		mustExec(t, gdb, "INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, 'platform_admin', 'platform', '', 'active', ?, ?)", fixID(145), userID, now, now)
	})

	t.Run("merchant_agent_binding 同一商户仅一条 valid_to IS NULL 有效绑定", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, 'active', ?, ?)",
			fixID(150), merchantID, agentID, cityID, now, now, now)
		err := gdb.Exec(
			"INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, 'active', ?, ?)",
			fixID(151), merchantID, agentID, cityID, now, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "同商户第二条有效绑定")
		// 结束旧绑定后允许新绑定；历史记录可多条
		mustExec(t, gdb, "UPDATE merchant_agent_binding SET valid_to=?, status='ended', updated_at=? WHERE id=?", now.Add(time.Hour), now, fixID(150))
		mustExec(t, gdb, "INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, NULL, 'active', ?, ?)",
			fixID(152), merchantID, agentID, cityID, now.Add(time.Hour), now, now)
		// 已结束的历史绑定可多条共存（valid_to 非 NULL 时 active_merchant_id 为 NULL）
		mustExec(t, gdb, "INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'ended', ?, ?)",
			fixID(153), merchantID, agentID, cityID, now.Add(2*time.Hour), now.Add(3*time.Hour), now, now)
		mustExec(t, gdb, "INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'ended', ?, ?)",
			fixID(154), merchantID, agentID, cityID, now.Add(3*time.Hour), now.Add(4*time.Hour), now, now)
	})

	t.Run("feature_flag(scope_type,scope_id,feature_key) 唯一", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'platform', '', 'trade.payment', 0, 0, 1, ?, ?)", fixID(160), now, now)
		err := gdb.Exec(
			"INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'platform', '', 'trade.payment', 1, 0, 1, ?, ?)",
			fixID(161), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复平台开关")
		// 同 key 不同 scope 可共存
		mustExec(t, gdb, "INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'city', ?, 'trade.payment', 1, 0, 1, ?, ?)", fixID(162), cityID, now, now)
	})

	t.Run("pilot_whitelist(scope_type,scope_id) 唯一", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO pilot_whitelist (id, scope_type, scope_id, status, enabled, created_at, updated_at) VALUES (?, 'merchant', ?, 'active', 1, ?, ?)", fixID(170), merchantID, now, now)
		err := gdb.Exec(
			"INSERT INTO pilot_whitelist (id, scope_type, scope_id, status, enabled, created_at, updated_at) VALUES (?, 'merchant', ?, 'active', 1, ?, ?)",
			fixID(171), merchantID, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeDuplicateEntry, "重复白名单")
		mustExec(t, gdb, "INSERT INTO pilot_whitelist (id, scope_type, scope_id, status, enabled, created_at, updated_at) VALUES (?, 'user', ?, 'active', 1, ?, ?)", fixID(172), userID, now, now)
	})
}

// TestConstraintForeignKeysAndChecks 验证复合归属外键、CHECK 约束与 ON DELETE RESTRICT。
func TestConstraintForeignKeysAndChecks(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	platformID, cityID, userID, agentID, merchantID := seedBaseFixture(t, gdb)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("merchant 平台一致性 CHECK/FK", func(t *testing.T) {
		pid2 := fixID(200)
		city2 := fixID(201)
		mustExec(t, gdb, "INSERT INTO platform (id, name, created_at, updated_at) VALUES (?, '第二平台', ?, ?)", pid2, now, now)
		mustExec(t, gdb, "INSERT INTO city (id, platform_id, code, name, created_at, updated_at) VALUES (?, ?, 'CITY002', '第二城', ?, ?)", city2, pid2, now, now)
		// city_id 属于 platform2 但 platform_id 填 platform1 → 复合外键失败
		err := gdb.Exec(
			"INSERT INTO merchant (id, platform_id, city_id, name, status, created_at, updated_at) VALUES (?, ?, ?, '跨平台商户', 'onboarding', ?, ?)",
			fixID(202), platformID, city2, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeForeignKeyNotFound, "商户平台与城市平台不一致")
		// city_id 不存在 → 复合外键失败
		err = gdb.Exec(
			"INSERT INTO merchant (id, platform_id, city_id, name, status, created_at, updated_at) VALUES (?, ?, ?, '无城市商户', 'onboarding', ?, ?)",
			fixID(203), platformID, fixID(204), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeForeignKeyNotFound, "商户城市不存在")
		// 平台与城市一致时成功
		m2 := fixID(205)
		mustExec(t, gdb, "INSERT INTO merchant (id, platform_id, city_id, name, status, created_at, updated_at) VALUES (?, ?, ?, '第二平台商户', 'onboarding', ?, ?)", m2, pid2, city2, now, now)
		wantMySQLErr(t, gdb.Exec(
			"INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)",
			fixID(206), m2, agentID, cityID, now, now, now,
		).Error, dberr.CodeForeignKeyNotFound, "绑定城市与商户城市不一致")
	})

	t.Run("merchant_customer 引用不存在的商户/用户失败", func(t *testing.T) {
		err := gdb.Exec(
			"INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'none', ?, ?)",
			fixID(210), fixID(211), userID, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeForeignKeyNotFound, "商户不存在")
		err = gdb.Exec(
			"INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'none', ?, ?)",
			fixID(212), merchantID, fixID(213), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeForeignKeyNotFound, "用户不存在")
	})

	t.Run("role_grant CHECK 约束", func(t *testing.T) {
		cases := []struct {
			name      string
			role      string
			scopeType string
			scopeID   string
			status    string
		}{
			{"非法角色", "super_admin", "platform", "", "active"},
			{"非法范围类型", "platform_admin", "global", "", "active"},
			{"非法状态", "platform_admin", "platform", "", "disabled"},
			{"platform 范围不得带 scope_id", "platform_admin", "platform", cityID, "active"},
			{"city 范围必须带 scope_id", "city_operator", "city", "", "active"},
			{"merchant 范围必须带 scope_id", "merchant_owner", "merchant", "", "active"},
		}
		for i, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := gdb.Exec(
					"INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
					fixID(220+i), userID, tc.role, tc.scopeType, tc.scopeID, tc.status, now, now,
				).Error
				wantMySQLErr(t, err, dberr.CodeCheckConstraint, tc.name)
			})
		}
	})

	t.Run("状态/枚举 CHECK 约束", func(t *testing.T) {
		check := func(label, sql string, args ...any) {
			t.Helper()
			wantMySQLErr(t, gdb.Exec(sql, args...).Error, dberr.CodeCheckConstraint, label)
		}
		check("platform.status 非法",
			"INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, '坏状态', 'deleted', ?, ?)", fixID(230), now, now)
		check("city.status 非法",
			"INSERT INTO city (id, platform_id, code, name, status, created_at, updated_at) VALUES (?, ?, 'CITYX', '坏状态', 'closed', ?, ?)", fixID(231), platformID, now, now)
		check("city.business_day_cutoff_hours 超过 23",
			"INSERT INTO city (id, platform_id, code, name, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'CITYY', '坏切日', 24, ?, ?)", fixID(232), platformID, now, now)
		check("user.status 非法",
			"INSERT INTO user (id, status, created_at, updated_at) VALUES (?, 'disabled', ?, ?)", fixID(233), now, now)
		check("agent.status 非法",
			"INSERT INTO agent (id, platform_id, name, status, created_at, updated_at) VALUES (?, ?, '坏状态代理', 'closed', ?, ?)", fixID(234), platformID, now, now)
		check("merchant.status 非法",
			"INSERT INTO merchant (id, platform_id, city_id, name, status, created_at, updated_at) VALUES (?, ?, ?, '坏状态商户', 'deleted', ?, ?)", fixID(235), platformID, cityID, now, now)
		check("user_identity.provider 非法",
			"INSERT INTO user_identity (id, user_id, provider, app_id, external_subject, created_at, updated_at) VALUES (?, ?, 'weibo', '', 'x', ?, ?)", fixID(236), userID, now, now)
		check("merchant_customer.follow_status 非法",
			"INSERT INTO merchant_customer (id, merchant_id, user_id, follow_status, created_at, updated_at) VALUES (?, ?, ?, 'blocked', ?, ?)", fixID(237), merchantID, userID, now, now)
		check("auth_session.client_type 非法",
			"INSERT INTO auth_session (id, user_id, token_hash, client_type, expires_at, created_at, updated_at) VALUES (?, ?, ?, 'robot', ?, ?, ?)", fixID(238), userID, strings.Repeat("c", 64), now, now, now)
		check("agent_city.status 非法",
			"INSERT INTO agent_city (id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, 'closed', ?, ?)", fixID(239), agentID, cityID, now, now, now)
		check("feature_flag.scope_type 非法",
			"INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, config_version, created_at, updated_at) VALUES (?, 'global', '', 'trade.payment', 1, ?, ?)", fixID(240), now, now)
		check("feature_flag.config_version < 1",
			"INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, config_version, created_at, updated_at) VALUES (?, 'platform', '', 'trade.payment', 0, ?, ?)", fixID(241), now, now)
		check("feature_flag_history.action 非法",
			"INSERT INTO feature_flag_history (id, flag_id, scope_type, scope_id, feature_key, action, config_version, created_at, updated_at) VALUES (?, ?, 'platform', '', 'trade.payment', 'delete', 1, ?, ?)",
			fixID(242), fixFeatureFlag(t, gdb, fixID(243), now), now, now)
		check("pilot_whitelist.scope_type 非法",
			"INSERT INTO pilot_whitelist (id, scope_type, scope_id, created_at, updated_at) VALUES (?, 'platform', ?, ?, ?)", fixID(244), platformID, now, now)
		check("audit_log.actor_type 非法",
			"INSERT INTO audit_log (id, actor_type, action, created_at, updated_at) VALUES (?, 'robot', 'x', ?, ?)", fixID(245), now, now)
	})

	t.Run("时间区间 CHECK 约束", func(t *testing.T) {
		err := gdb.Exec(
			"INSERT INTO agent_city (id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)",
			fixID(250), agentID, cityID, now, now.Add(-time.Hour), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeCheckConstraint, "agent_city valid_to 早于 valid_from")
		err = gdb.Exec(
			"INSERT INTO agent_city (id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)",
			fixID(251), agentID, cityID, now, now, now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeCheckConstraint, "agent_city valid_to 等于 valid_from")
		err = gdb.Exec(
			"INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 'ended', ?, ?)",
			fixID(252), merchantID, agentID, cityID, now, now.Add(-time.Minute), now, now,
		).Error
		wantMySQLErr(t, err, dberr.CodeCheckConstraint, "merchant_agent_binding valid_to 早于 valid_from")
		mustExec(t, gdb, "INSERT INTO agent_city (id, agent_id, city_id, valid_from, valid_to, status, created_at, updated_at) VALUES (?, ?, ?, ?, NULL, 'active', ?, ?)",
			fixID(253), agentID, cityID, now, now, now)
	})

	t.Run("ON DELETE RESTRICT 阻止删除被引用父行", func(t *testing.T) {
		mustExec(t, gdb, "INSERT INTO merchant_agent_binding (id, merchant_id, agent_id, city_id, valid_from, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)",
			fixID(260), merchantID, agentID, cityID, now, now, now)
		wantMySQLErr(t, gdb.Exec("DELETE FROM platform WHERE id = ?", platformID).Error, dberr.CodeForeignKeyParent, "删除仍有城市的平台")
		wantMySQLErr(t, gdb.Exec("DELETE FROM city WHERE id = ?", cityID).Error, dberr.CodeForeignKeyParent, "删除仍有商户的城市")
		wantMySQLErr(t, gdb.Exec("DELETE FROM user WHERE id = ?", userID).Error, dberr.CodeForeignKeyParent, "删除仍有商户的用户")
		wantMySQLErr(t, gdb.Exec("DELETE FROM merchant WHERE id = ?", merchantID).Error, dberr.CodeForeignKeyParent, "删除仍有绑定的商户")
		wantMySQLErr(t, gdb.Exec("DELETE FROM agent WHERE id = ?", agentID).Error, dberr.CodeForeignKeyParent, "删除仍有绑定的代理")
	})

	t.Run("列默认值（city 时区/切日小时）", func(t *testing.T) {
		cid := fixID(270)
		mustExec(t, gdb, "INSERT INTO city (id, platform_id, code, name, created_at, updated_at) VALUES (?, ?, 'CITYDEF', '默认值城', ?, ?)", cid, platformID, now, now)
		var tz string
		var cutoff int
		if err := gdb.Raw("SELECT timezone, business_day_cutoff_hours FROM city WHERE id = ?", cid).Row().Scan(&tz, &cutoff); err != nil {
			t.Fatalf("读取 city 默认值失败: %v", err)
		}
		if tz != "Asia/Shanghai" || cutoff != 6 {
			t.Fatalf("city 默认值 = (timezone=%q, cutoff=%d), want (Asia/Shanghai, 6)", tz, cutoff)
		}
	})
}

// fixFeatureFlag 在 fixture 中插入一个平台级开关并返回 ID。
func fixFeatureFlag(t *testing.T, gdb *gorm.DB, id string, now time.Time) string {
	t.Helper()
	mustExec(t, gdb, "INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, created_at, updated_at) VALUES (?, 'platform', '', 'trade.payment', 0, 0, 1, ?, ?)", id, now, now)
	return id
}

// TestAuditLogAppendOnly 验证 audit_log 仅追加（触发器拒绝 UPDATE/DELETE），且 dberr 映射为冲突。
func TestAuditLogAppendOnly(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	id := fixID(300)
	mustExec(t, gdb, "INSERT INTO audit_log (id, actor_type, action, created_at, updated_at) VALUES (?, 'system', 'seed.apply', ?, ?)", id, now, now)

	err := gdb.Exec("UPDATE audit_log SET action = 'tampered' WHERE id = ?", id).Error
	me := wantMySQLErr(t, err, dberr.CodeSignal, "更新审计日志")
	if !strings.Contains(me.Message, "append-only") {
		t.Fatalf("触发器消息应包含 append-only，实际: %q", me.Message)
	}
	if mapped := dberr.Map(err, "", ""); mapped.Code != apperr.CodeConflict {
		t.Fatalf("dberr.Map(UPDATE audit_log).Code = %q, want CONFLICT", mapped.Code)
	}

	err = gdb.Exec("DELETE FROM audit_log WHERE id = ?", id).Error
	me = wantMySQLErr(t, err, dberr.CodeSignal, "删除审计日志")
	if !strings.Contains(me.Message, "append-only") {
		t.Fatalf("触发器消息应包含 append-only，实际: %q", me.Message)
	}
	if mapped := dberr.Map(err, "", ""); mapped.Code != apperr.CodeConflict {
		t.Fatalf("dberr.Map(DELETE audit_log).Code = %q, want CONFLICT", mapped.Code)
	}

	// 记录仍存在且未被修改（追加写入本身成功）。
	var action string
	if err := gdb.Raw("SELECT action FROM audit_log WHERE id = ?", id).Row().Scan(&action); err != nil {
		t.Fatalf("读取审计日志失败: %v", err)
	}
	if action != "seed.apply" {
		t.Fatalf("action = %q, want seed.apply", action)
	}
}

// TestAuditInTxAtomicity 验证审计写入与业务变更同事务：成功同落库，业务回滚审计一并回滚。
func TestAuditInTxAtomicity(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	platformID := fixID(400)

	// 1) 业务失败回滚：城市插入 + 审计均不落库。
	rollbackErr := errors.New("模拟业务失败")
	err := db.WithTx(context.Background(), gdb, func(tx *gorm.DB) error {
		tctx := db.TxContext(context.Background(), tx)
		if err := db.Conn(tctx, gdb).Exec(
			"INSERT INTO platform (id, name, created_at, updated_at) VALUES (?, '将回滚平台', ?, ?)", platformID, now, now,
		).Error; err != nil {
			return err
		}
		if err := audit.Record(tctx, tx, audit.Event{
			ActorType:  audit.ActorTypeSystem,
			Action:     "platform.create",
			TargetType: "platform",
			TargetID:   platformID,
			After:      map[string]any{"name": "将回滚平台"},
		}); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("期望返回模拟错误，实际: %v", err)
	}
	var n int64
	if err := gdb.Raw("SELECT COUNT(*) FROM platform WHERE id = ?", platformID).Scan(&n).Error; err != nil || n != 0 {
		t.Fatalf("回滚后 platform 行数 = %d（err=%v），期望 0", n, err)
	}
	if err := gdb.Raw("SELECT COUNT(*) FROM audit_log WHERE target_id = ?", platformID).Scan(&n).Error; err != nil || n != 0 {
		t.Fatalf("回滚后 audit_log 行数 = %d（err=%v），期望 0", n, err)
	}

	// 2) 业务成功：业务行与审计均落库，且可通过 ctx 中事务写入（tx 传 nil）。
	var auditID string
	err = db.WithTx(context.Background(), gdb, func(tx *gorm.DB) error {
		tctx := db.TxContext(context.Background(), tx)
		if err := db.Conn(tctx, gdb).Exec(
			"INSERT INTO platform (id, name, created_at, updated_at) VALUES (?, '提交平台', ?, ?)", platformID, now, now,
		).Error; err != nil {
			return err
		}
		if err := audit.Record(tctx, nil, audit.Event{
			ActorType:  audit.ActorTypeUser,
			ActorID:    fixID(401),
			ActorRole:  "platform_admin",
			ScopeType:  "platform",
			Action:     "platform.create",
			TargetType: "platform",
			TargetID:   platformID,
			After:      map[string]any{"name": "提交平台"},
		}); err != nil {
			return err
		}
		return tx.Raw("SELECT id FROM audit_log WHERE target_id = ? LIMIT 1", platformID).Scan(&auditID).Error
	})
	if err != nil {
		t.Fatalf("提交事务失败: %v", err)
	}
	if err := gdb.Raw("SELECT COUNT(*) FROM platform WHERE id = ?", platformID).Scan(&n).Error; err != nil || n != 1 {
		t.Fatalf("提交后 platform 行数 = %d（err=%v），期望 1", n, err)
	}
	if err := gdb.Raw("SELECT COUNT(*) FROM audit_log WHERE id = ?", auditID).Scan(&n).Error; err != nil || n != 1 {
		t.Fatalf("提交后 audit_log 行数 = %d（err=%v），期望 1", n, err)
	}
	var actorType, action string
	var afterJSON string
	if err := gdb.Raw("SELECT actor_type, action, JSON_UNQUOTE(JSON_EXTRACT(after_json, '$.name')) FROM audit_log WHERE id = ?", auditID).Row().Scan(&actorType, &action, &afterJSON); err != nil {
		t.Fatalf("读取审计字段失败: %v", err)
	}
	if actorType != "user" || action != "platform.create" || afterJSON != "提交平台" {
		t.Fatalf("审计字段 = (%q,%q,%q), want (user, platform.create, 提交平台)", actorType, action, afterJSON)
	}

	// 3) 事务外写审计（既无 tx 也无 ctx 事务）必须报错。
	if err := audit.Record(context.Background(), nil, audit.Event{Action: "platform.create"}); err == nil || !strings.Contains(err.Error(), "缺少数据库事务连接") {
		t.Fatalf("事务外写审计应报缺少事务连接，实际: %v", err)
	}
}

// TestULIDPrimaryKeys 验证主键为 CHAR(26) 且生成器产生合法 ULID。
func TestULIDPrimaryKeys(t *testing.T) {
	resetSchema(t)
	gdb := openDB(t)
	var dt, colType string
	if err := gdb.Raw(
		"SELECT data_type, column_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'platform' AND column_name = 'id'",
	).Row().Scan(&dt, &colType); err != nil {
		t.Fatalf("读取 platform.id 列定义失败: %v", err)
	}
	if dt != "char" || colType != "char(26)" {
		t.Fatalf("platform.id 列类型 = %s(%s), want char(26)", dt, colType)
	}
	if storeTypeOf(t, gdb, "merchant", "lat") != "decimal(10,7)" {
		t.Fatalf("merchant.lat 列类型异常")
	}
	if storeTypeOf(t, gdb, "audit_log", "created_at") != "datetime(3)" {
		t.Fatalf("audit_log.created_at 列类型异常")
	}
	now := time.Now().UTC()
	id := idgen.NewAt(now, nil)
	if len(id) != 26 {
		t.Fatalf("ULID 长度 = %d, want 26", len(id))
	}
	if err := gdb.Exec("INSERT INTO platform (id, name, created_at, updated_at) VALUES (?, 'ULID 平台', ?, ?)", id, now, now).Error; err != nil {
		t.Fatalf("插入 ULID 主键失败: %v", err)
	}
}

func storeTypeOf(t *testing.T, gdb *gorm.DB, table, column string) string {
	t.Helper()
	var colType string
	if err := gdb.Raw(
		"SELECT column_type FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?",
		table, column,
	).Row().Scan(&colType); err != nil {
		t.Fatalf("读取 %s.%s 列定义失败: %v", table, column, err)
	}
	return colType
}
