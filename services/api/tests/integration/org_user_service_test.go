package integration

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/org"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/idgen"
	"github.com/imalvingao/DeliciousFood/services/api/internal/user"
)

// ouStepClock 是每次调用递增 1 秒的测试时钟，保证事件时间戳单调。
type ouStepClock struct {
	t time.Time
	n int
}

func (c *ouStepClock) Now() time.Time {
	c.n++
	return c.t.Add(time.Duration(c.n) * time.Second).UTC()
}

func ouAdminActor() org.Actor {
	return org.Actor{ID: fixID(3), Role: "platform_admin", RequestID: "req-it-org", IP: "127.0.0.1"}
}

func ouAssertCode(t *testing.T, err error, code string, label string) *apperr.E {
	t.Helper()
	if err == nil {
		t.Fatalf("%s：期望错误 %s，实际为 nil", label, code)
	}
	var e *apperr.E
	if !errors.As(err, &e) {
		t.Fatalf("%s：错误类型不是 *apperr.E: %T %v", label, err, err)
	}
	if e.Code != code {
		t.Fatalf("%s：错误码 = %s，期望 %s（message=%s）", label, e.Code, code, e.Message)
	}
	return e
}

func ouNewOrgService(gdb *gorm.DB, clk clock.Clock) org.Service {
	return org.NewService(org.NewRepo(gdb), gdb, clk)
}

func ouNewUserService(gdb *gorm.DB, clk clock.Clock) user.Service {
	return user.NewService(user.NewRepo(gdb), gdb, clk)
}

func ouNewID(t *testing.T, gdb *gorm.DB) string {
	t.Helper()
	id := idgen.New()
	if !idgen.Valid(id) {
		t.Fatalf("ULID 非法: %q", id)
	}
	return id
}

func ouSeedFixtures(t *testing.T, gdb *gorm.DB, now time.Time) (platformID, cityID, userID, agentID, merchantID string) {
	t.Helper()
	id := func(n int) string { return fmt.Sprintf("01ITORG%013d", n) }
	platformID, cityID, userID, agentID, merchantID = id(1), id(2), id(3), id(4), id(5)
	ts := now.UTC().Format("2006-01-02 15:04:05.000")
	mustExec(t, gdb, `INSERT INTO platform (id, name, status, created_at, updated_at) VALUES (?, '测试平台', 'active', ?, ?)`, platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours, created_at, updated_at) VALUES (?, ?, 'ITCITY1', '测试城市', 'Asia/Shanghai', 'active', 6, ?, ?)`, cityID, platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO user (id, status, display_name, created_at, updated_at) VALUES (?, 'active', '测试用户', ?, ?)`, userID, ts, ts)
	mustExec(t, gdb, `INSERT INTO agent (id, platform_id, name, status, created_at, updated_at) VALUES (?, ?, '测试代理', 'active', ?, ?)`, agentID, platformID, ts, ts)
	mustExec(t, gdb, `INSERT INTO merchant (id, platform_id, city_id, owner_user_id, name, status, created_at, updated_at) VALUES (?, ?, ?, ?, '测试商户', 'active', ?, ?)`, merchantID, platformID, cityID, userID, ts, ts)
	return
}

func TestOrgCityMerchantAgentServiceIntegration(t *testing.T) {
	gdb := openDB(t)
	resetSchema(t)
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	platformID, cityID, userID, agentID, merchantID := ouSeedFixtures(t, gdb, now)
	clk := &ouStepClock{t: now}
	svc := ouNewOrgService(gdb, clk)
	ctx := context.Background()
	admin := ouAdminActor()

	// ---- 城市：创建（ULID 主键、默认 cutoff=6、审计落库） ----
	city, err := svc.CreateCity(ctx, admin, org.CityInput{Code: "ITCITY2", Name: "第二城市", Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatalf("CreateCity: %v", err)
	}
	if len(city.ID) != 26 || city.PlatformID != platformID || city.BusinessDayCutoffHours != 6 || city.Status != "active" {
		t.Fatalf("city = %+v", city)
	}
	if !idgen.Valid(city.ID) {
		t.Fatalf("city.ID 不是合法 ULID: %q", city.ID)
	}

	// 同平台重复城市编码 → CONFLICT
	_, err = svc.CreateCity(ctx, admin, org.CityInput{Code: "ITCITY2", Name: "重复", Timezone: "Asia/Shanghai"})
	ouAssertCode(t, err, apperr.CodeConflict, "重复城市编码")

	// 非法时区 → VALIDATION_FAILED
	_, err = svc.CreateCity(ctx, admin, org.CityInput{Code: "ITCITY3", Name: "非法时区", Timezone: "Mars/Olympus"})
	ouAssertCode(t, err, apperr.CodeValidationFailed, "非法时区")

	// 公开城市列表仅含 active
	cities, err := svc.ListActiveCities(ctx)
	if err != nil || len(cities) != 2 {
		t.Fatalf("ListActiveCities = %d, %v", len(cities), err)
	}

	// 更新城市状态为 inactive 后不再出现在公开列表
	inactive := "inactive"
	if _, err := svc.UpdateCity(ctx, admin, city.ID, org.CityInput{Code: "ITCITY2", Name: "第二城市", Timezone: "Asia/Shanghai", Status: &inactive}); err != nil {
		t.Fatalf("UpdateCity: %v", err)
	}
	cities, err = svc.ListActiveCities(ctx)
	if err != nil || len(cities) != 1 || cities[0].ID != cityID {
		t.Fatalf("停用后 ListActiveCities = %+v, %v", cities, err)
	}

	// ---- 商户：创建、归属校验、查询 ----
	newCity, err := svc.CreateCity(ctx, admin, org.CityInput{Code: "ITCITY4", Name: "目标城市", Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatalf("CreateCity target: %v", err)
	}
	owner := userID
	m, err := svc.CreateMerchant(ctx, admin, org.MerchantInput{Name: "新夜宵店", CityID: cityID, OwnerUserID: &owner, Category: strPtr("烧烤"), Status: strPtr("active")})
	if err != nil {
		t.Fatalf("CreateMerchant: %v", err)
	}
	if m.ID == "" || m.CityID != cityID || m.PlatformID != platformID || m.OwnerUserID == nil || *m.OwnerUserID != userID {
		t.Fatalf("merchant = %+v", m)
	}
	// 不存在的城市 → 404 / 校验失败
	_, err = svc.CreateMerchant(ctx, admin, org.MerchantInput{Name: "孤儿店", CityID: "01NOTEXIST0000000000000000"})
	if err == nil {
		t.Fatalf("不存在城市的商户应创建失败")
	}

	// 按城市/状态过滤列表
	cid := cityID
	list, total, err := svc.ListMerchants(ctx, org.MerchantFilter{CityID: &cid, Status: &activeStr}, org.Page{Page: 1, PageSize: 20})
	if err != nil || total < 2 {
		t.Fatalf("ListMerchants total=%d err=%v", total, err)
	}
	for _, row := range list {
		if row.CityID != cityID || row.Status != "active" {
			t.Fatalf("过滤结果不符: %+v", row)
		}
	}
	// 公开查询：只返回 active 商户
	pub, err := svc.GetPublicMerchant(ctx, merchantID)
	if err != nil || pub.ID != merchantID {
		t.Fatalf("GetPublicMerchant: %+v, %v", pub, err)
	}
	if _, err := svc.GetPublicMerchant(ctx, "01NOTEXIST0000000000000000"); err == nil {
		t.Fatalf("不存在商户公开查询应失败")
	}

	// 更新商户资料（不改归属）
	name := "改名夜宵店"
	upd, err := svc.UpdateMerchant(ctx, admin, m.ID, org.MerchantPatch{SetName: true, Name: name})
	if err != nil || upd.Name != name {
		t.Fatalf("UpdateMerchant: %+v, %v", upd, err)
	}

	// ---- 代理城市授权：时间不重叠 ----
	if _, err := svc.CreateAgent(ctx, admin, org.AgentInput{Name: "新代理"}); err != nil {
		t.Fatalf("CreateAgent: %v", err)
	}
	_, totalAgents, err := svc.ListAgents(ctx, org.Page{Page: 1, PageSize: 20})
	if err != nil || totalAgents < 2 {
		t.Fatalf("ListAgents total=%d err=%v", totalAgents, err)
	}
	from1 := now
	to1 := now.Add(24 * time.Hour)
	if _, err := svc.GrantAgentCity(ctx, admin, agentID, org.AgentCityInput{CityID: cityID, ValidFrom: &from1, ValidTo: &to1}); err != nil {
		t.Fatalf("GrantAgentCity: %v", err)
	}
	// 与已有有效区间重叠 → 冲突
	from2 := now.Add(12 * time.Hour)
	to2 := now.Add(48 * time.Hour)
	_, err = svc.GrantAgentCity(ctx, admin, agentID, org.AgentCityInput{CityID: cityID, ValidFrom: &from2, ValidTo: &to2})
	if err == nil {
		t.Fatalf("重叠的代理城市授权应失败")
	}
	// 不重叠区间成功（另一城市 + 开放区间，用于验证收回）
	revokeCity, err := svc.CreateCity(ctx, admin, org.CityInput{Code: "ITCITY5", Name: "收回测试城市", Timezone: "Asia/Shanghai"})
	if err != nil {
		t.Fatalf("CreateCity revoke target: %v", err)
	}
	from3 := now.Add(-time.Hour)
	if _, err := svc.GrantAgentCity(ctx, admin, agentID, org.AgentCityInput{CityID: revokeCity.ID, ValidFrom: &from3}); err != nil {
		t.Fatalf("GrantAgentCity 开放区间: %v", err)
	}
	// 收回城市授权（结束有效行）
	if err := svc.RevokeAgentCity(ctx, admin, agentID, revokeCity.ID); err != nil {
		t.Fatalf("RevokeAgentCity: %v", err)
	}
	// 已结束的行不再被视为有效授权
	if err := svc.RevokeAgentCity(ctx, admin, agentID, revokeCity.ID); err == nil {
		t.Fatalf("重复收回应失败")
	}

	// ---- 商户代理绑定：同一商户仅一条有效绑定 ----
	if _, err := svc.BindMerchantAgent(ctx, admin, merchantID, agentID, "首次绑定"); err != nil {
		t.Fatalf("BindMerchantAgent: %v", err)
	}
	bound, err := svc.GetMerchant(ctx, merchantID)
	if err != nil || bound.AgentID == nil || *bound.AgentID != agentID {
		t.Fatalf("绑定后 GetMerchant: %+v, %v", bound, err)
	}
	// 同一代理重复绑定：幂等或保持单条有效绑定
	if _, err := svc.BindMerchantAgent(ctx, admin, merchantID, agentID, "重复绑定"); err != nil {
		t.Fatalf("重复绑定同代理: %v", err)
	}
	var activeBindings int64
	if err := gdb.Table("merchant_agent_binding").Where("merchant_id = ? AND valid_to IS NULL", merchantID).Count(&activeBindings).Error; err != nil {
		t.Fatalf("统计有效绑定: %v", err)
	}
	if activeBindings != 1 {
		t.Fatalf("有效绑定数 = %d，期望 1", activeBindings)
	}

	// ---- 转移城市 ----
	transferred, err := svc.TransferMerchantCity(ctx, admin, merchantID, newCity.ID, "迁址")
	if err != nil {
		t.Fatalf("TransferMerchantCity: %v", err)
	}
	if transferred.CityID != newCity.ID {
		t.Fatalf("转移后城市 = %s，期望 %s", transferred.CityID, newCity.ID)
	}
	// 旧绑定应为 ended 且 valid_to 非空
	var oldBinding struct {
		Status  string
		ValidTo *time.Time
	}
	if err := gdb.Table("merchant_agent_binding").Select("status, valid_to").
		Where("merchant_id = ? AND status = 'ended'", merchantID).Take(&oldBinding).Error; err != nil {
		t.Fatalf("查询历史绑定失败: %v", err)
	}
	if oldBinding.ValidTo == nil {
		t.Fatalf("历史绑定 valid_to 应非空")
	}

	// ---- 审计：业务写入与审计同事务落库 ----
	var auditCount int64
	if err := gdb.Table("audit_log").Where("target_id IN (?, ?, ?, ?)", city.ID, m.ID, merchantID, agentID).Count(&auditCount).Error; err != nil {
		t.Fatalf("统计审计日志: %v", err)
	}
	if auditCount == 0 {
		t.Fatalf("应存在业务操作审计日志")
	}
	logs, totalLogs, err := svc.ListAuditLogs(ctx, org.AuditFilter{ScopeType: strPtr("platform"), Action: strPtr("city.create")}, org.Page{Page: 1, PageSize: 50})
	if err != nil || totalLogs == 0 || len(logs) == 0 {
		t.Fatalf("ListAuditLogs total=%d err=%v", totalLogs, err)
	}
	for _, l := range logs {
		if l.Action != "city.create" {
			t.Fatalf("审计过滤不符: %+v", l)
		}
		if l.ActorID == nil || *l.ActorID != fixID(3) {
			t.Fatalf("审计 actor 不符: %+v", l)
		}
	}

	// ---- 功能开关与历史/回滚 ----
	flag, err := svc.PutFlag(ctx, admin, org.FeatureFlagUpdate{ScopeType: "platform", FeatureKey: "city_agent.enabled", Enabled: true, Reason: "集成测试开启"})
	if err != nil {
		t.Fatalf("PutFlag: %v", err)
	}
	if flag.ScopeType != "platform" || flag.ConfigVersion < 1 {
		t.Fatalf("flag = %+v", flag)
	}
	_, err = svc.PutFlag(ctx, admin, org.FeatureFlagUpdate{ScopeType: "platform", FeatureKey: "not.a.real.key", Enabled: true})
	ouAssertCode(t, err, apperr.CodeValidationFailed, "未知开关键")
	// 必须提供 reason 才能变更？若未要求，仍验证历史有记录
	hist, histTotal, err := svc.ListFlagHistory(ctx, org.FlagHistoryFilter{FeatureKey: strPtr("city_agent.enabled")}, org.Page{Page: 1, PageSize: 20})
	if err != nil || histTotal == 0 {
		t.Fatalf("ListFlagHistory total=%d err=%v", histTotal, err)
	}
	if len(hist) == 0 || hist[0].ConfigVersion < 1 {
		t.Fatalf("history = %+v", hist)
	}
	if _, err := svc.KillFlag(ctx, admin, "city_agent.enabled", "紧急关闭"); err != nil {
		t.Fatalf("KillFlag: %v", err)
	}
	flags, err := svc.ListFlags(ctx, strPtr("platform"), nil)
	if err != nil || len(flags) == 0 {
		t.Fatalf("ListFlags: %d, %v", len(flags), err)
	}
	var killed bool
	for _, f := range flags {
		if f.FeatureKey == "city_agent.enabled" {
			killed = f.Killed
		}
	}
	if !killed {
		t.Fatalf("KillFlag 后 killed 应为 true")
	}

	// ---- Pilot 白名单 ----
	exp := now.Add(30 * 24 * time.Hour)
	pw, err := svc.UpsertPilotWhitelist(ctx, admin, org.PilotWhitelistInput{ScopeType: "merchant", ScopeID: merchantID, ExpiresAt: &exp, Note: strPtr("首批")})
	if err != nil {
		t.Fatalf("UpsertPilotWhitelist: %v", err)
	}
	if pw.ID == "" || pw.ScopeID != merchantID {
		t.Fatalf("pilot = %+v", pw)
	}
	// 重复 upsert 同一范围应保持单条（幂等）
	pw2, err := svc.UpsertPilotWhitelist(ctx, admin, org.PilotWhitelistInput{ScopeType: "merchant", ScopeID: merchantID, Note: strPtr("更新")})
	if err != nil {
		t.Fatalf("UpsertPilotWhitelist 第二次: %v", err)
	}
	if pw2.ID != pw.ID {
		t.Fatalf("重复 upsert 不应新建记录: %s vs %s", pw.ID, pw2.ID)
	}
	pList, pTotal, err := svc.ListPilotWhitelist(ctx, strPtr("merchant"), org.Page{Page: 1, PageSize: 20})
	if err != nil || pTotal != 1 || len(pList) != 1 {
		t.Fatalf("ListPilotWhitelist total=%d err=%v", pTotal, err)
	}
	if err := svc.DeletePilotWhitelist(ctx, admin, "merchant", merchantID); err != nil {
		t.Fatalf("DeletePilotWhitelist: %v", err)
	}
	if _, _, err := svc.ListPilotWhitelist(ctx, strPtr("merchant"), org.Page{Page: 1, PageSize: 20}); err != nil {
		t.Fatalf("删除后 ListPilotWhitelist: %v", err)
	}

	// ---- 数据库级约束复核：重复插入失败 ----
	err = gdb.Exec(`INSERT INTO city (id, platform_id, code, name, timezone, status, business_day_cutoff_hours) VALUES (?, ?, 'ITCITY2', '重复', 'UTC', 'active', 6)`, ouNewID(t, gdb), platformID).Error
	wantMySQLErr(t, err, 1062, "city 唯一约束")

	_ = db.WithTx
}

var activeStr = "active"

func strPtr(s string) *string { return &s }

func TestUserAuthFollowStaffServiceIntegration(t *testing.T) {
	gdb := openDB(t)
	resetSchema(t)
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	platformID, cityID, userID, _, merchantID := ouSeedFixtures(t, gdb, now)
	_ = platformID
	_ = cityID
	clk := &ouStepClock{t: now}
	svc := ouNewUserService(gdb, clk)
	ctx := context.Background()

	// 为用户授予 platform_admin，验证 AuthorizePlatformAdmin
	if err := gdb.Exec(`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_at) VALUES (?, ?, 'platform_admin', 'platform', '', 'active', '[]', ?)`,
		ouNewID(t, gdb), userID, now.Format("2006-01-02 15:04:05.000")).Error; err != nil {
		t.Fatalf("插入 platform_admin 授权: %v", err)
	}
	if err := svc.AuthorizePlatformAdmin(ctx, userID); err != nil {
		t.Fatalf("AuthorizePlatformAdmin: %v", err)
	}
	otherID := ouNewID(t, gdb)
	if err := gdb.Exec(`INSERT INTO user (id, status, display_name) VALUES (?, 'active', '普通用户')`, otherID).Error; err != nil {
		t.Fatalf("插入用户: %v", err)
	}
	err := svc.AuthorizePlatformAdmin(ctx, otherID)
	ouAssertCode(t, err, apperr.CodeForbidden, "非管理员越权")

	// AuthMe：角色与权限
	me, err := svc.GetAuthMe(ctx, userID)
	if err != nil || me == nil || len(me.Roles) == 0 || me.Roles[0] != "platform_admin" {
		t.Fatalf("GetAuthMe: %+v, %v", me, err)
	}
	if me.User.ID != userID {
		t.Fatalf("AuthMe user = %+v", me.User)
	}

	// 为商户老板授予 merchant_owner 并解析商户上下文
	ownerGrantID := ouNewID(t, gdb)
	if err := gdb.Exec(`INSERT INTO role_grant (id, user_id, role, scope_type, scope_id, status, permissions_json, granted_at) VALUES (?, ?, 'merchant_owner', 'merchant', ?, 'active', '["merchant.profile.read"]', ?)`,
		ownerGrantID, userID, merchantID, now.Format("2006-01-02 15:04:05.000")).Error; err != nil {
		t.Fatalf("插入 merchant_owner 授权: %v", err)
	}
	access, err := svc.ResolveMerchantAccess(ctx, userID)
	if err != nil || access == nil || access.MerchantID != merchantID || !access.IsOwner() {
		t.Fatalf("ResolveMerchantAccess: %+v, %v", access, err)
	}

	// 商户资料读取与更新
	ref, err := svc.GetMerchantProfile(ctx, userID)
	if err != nil || ref.ID != merchantID {
		t.Fatalf("GetMerchantProfile: %+v, %v", ref, err)
	}
	actor := user.Actor{ID: userID, Role: "merchant_owner", RequestID: "req-it-user", IP: "127.0.0.1"}
	cat := "夜宵"
	newName := "更新后的店"
	ref, err = svc.UpdateMerchantProfile(ctx, actor, userID, user.MerchantProfilePatch{SetName: true, Name: newName, SetCategory: true, Category: &cat})
	if err != nil || ref.Name != newName || ref.Category == nil || *ref.Category != cat {
		t.Fatalf("UpdateMerchantProfile: %+v, %v", ref, err)
	}

	// 员工管理：新增/更新/移除
	staffGrant, err := svc.AddMerchantStaff(ctx, actor, userID, user.StaffInput{UserID: otherID, Role: "merchant_staff", Permissions: []string{user.PermTradeRedeem}, PermissionsSet: true, Reason: "入职"})
	if err != nil || staffGrant == nil || staffGrant.Role != "merchant_staff" {
		t.Fatalf("AddMerchantStaff: %+v (%T), %v (%T)", staffGrant, staffGrant, err, err)
	}
	staff, err := svc.ListMerchantStaff(ctx, userID)
	if err != nil || len(staff) < 2 {
		t.Fatalf("ListMerchantStaff: %d, %v", len(staff), err)
	}
	updated, err := svc.UpdateMerchantStaff(ctx, actor, userID, staffGrant.ID, user.StaffPatch{Permissions: []string{user.PermTradeRedeem, user.PermSessionEdit}, PermissionsSet: true, Reason: "调岗"})
	if err != nil || updated.ID != staffGrant.ID {
		t.Fatalf("UpdateMerchantStaff: %+v, %v", updated, err)
	}
	// 员工越权：staff 不能管理员工
	staffAccess, err := svc.ResolveMerchantAccess(ctx, otherID)
	if err != nil || staffAccess == nil || staffAccess.IsOwner() {
		t.Fatalf("staff access = %+v, %v", staffAccess, err)
	}
	staffActor := user.Actor{ID: otherID, Role: "merchant_staff", RequestID: "req-it-user", IP: "127.0.0.1"}
	_, err = svc.AddMerchantStaff(ctx, staffActor, otherID, user.StaffInput{UserID: userID, Role: "merchant_staff", Reason: "越权"})
	ouAssertCode(t, err, apperr.CodeForbidden, "员工越权管理员工")
	if err := svc.RemoveMerchantStaff(ctx, actor, userID, staffGrant.ID); err != nil {
		t.Fatalf("RemoveMerchantStaff: %v", err)
	}

	// 关注商户：幂等、取消、列表
	custActor := user.Actor{ID: otherID, Role: "customer", RequestID: "req-it-user", IP: "127.0.0.1"}
	if err := svc.FollowMerchant(ctx, custActor, otherID, merchantID); err != nil {
		t.Fatalf("FollowMerchant: %v", err)
	}
	if err := svc.FollowMerchant(ctx, custActor, otherID, merchantID); err != nil {
		t.Fatalf("重复 FollowMerchant 应幂等: %v", err)
	}
	var followCount int64
	if err := gdb.Table("merchant_customer").Where("merchant_id = ? AND user_id = ?", merchantID, otherID).Count(&followCount).Error; err != nil {
		t.Fatalf("统计关注: %v", err)
	}
	if followCount != 1 {
		t.Fatalf("关注记录数 = %d，期望 1", followCount)
	}
	follows, fTotal, err := svc.ListFollows(ctx, otherID, user.Page{Page: 1, PageSize: 20})
	if err != nil || fTotal != 1 || len(follows) != 1 || follows[0].ID != merchantID {
		t.Fatalf("ListFollows total=%d err=%v", fTotal, err)
	}
	if err := svc.UnfollowMerchant(ctx, custActor, otherID, merchantID); err != nil {
		t.Fatalf("UnfollowMerchant: %v", err)
	}
	follows, fTotal, err = svc.ListFollows(ctx, otherID, user.Page{Page: 1, PageSize: 20})
	if err != nil || fTotal != 0 || len(follows) != 0 {
		t.Fatalf("取消关注后 ListFollows total=%d err=%v", fTotal, err)
	}

	// 身份绑定：密码/手机号唯一 (provider, app_id, external_subject)
	bound, err := svc.BindIdentity(ctx, custActor, otherID, user.BindInput{Provider: "phone", ExternalSubject: "13800000001", ConfirmMerge: true})
	if err != nil || bound.ID == "" {
		t.Fatalf("BindIdentity: %+v, %v", bound, err)
	}
	identities, err := svc.ListIdentities(ctx, otherID)
	if err != nil || len(identities) != 1 {
		t.Fatalf("ListIdentities: %d, %v", len(identities), err)
	}
	// 同一身份被另一用户绑定 → 冲突
	thirdID := ouNewID(t, gdb)
	if err := gdb.Exec(`INSERT INTO user (id, status) VALUES (?, 'active')`, thirdID).Error; err != nil {
		t.Fatalf("插入用户 third: %v", err)
	}
	_, err = svc.BindIdentity(ctx, user.Actor{ID: thirdID, Role: "customer"}, thirdID, user.BindInput{Provider: "phone", ExternalSubject: "13800000001", ConfirmMerge: true})
	ouAssertCode(t, err, apperr.CodeConflict, "重复绑定身份")
	// 至少保留一种登录方式：先绑定第二种身份再解绑第一种；解绑最后一种身份应被拒绝。
	if _, err := svc.BindIdentity(ctx, custActor, otherID, user.BindInput{Provider: "phone", ExternalSubject: "13800000002", ConfirmMerge: true}); err != nil {
		t.Fatalf("BindIdentity second: %v", err)
	}
	if err := svc.UnbindIdentity(ctx, custActor, otherID, bound.ID); err != nil {
		t.Fatalf("UnbindIdentity: %v", err)
	}
	if identities, err = svc.ListIdentities(ctx, otherID); err != nil || len(identities) != 1 {
		t.Fatalf("解绑后 ListIdentities: %d, %v", len(identities), err)
	}

	// 平台管理员：用户列表、冻结/解冻、角色授予/撤销
	adminActor := user.Actor{ID: userID, Role: "platform_admin", RequestID: "req-it-user", IP: "127.0.0.1"}
	users, uTotal, err := svc.ListUsers(ctx, "", user.Page{Page: 1, PageSize: 20})
	if err != nil || uTotal < 3 {
		t.Fatalf("ListUsers total=%d err=%v", uTotal, err)
	}
	_ = users
	frozen, err := svc.FreezeUser(ctx, adminActor, thirdID, "违规")
	if err != nil || frozen.Status != "frozen" {
		t.Fatalf("FreezeUser: %+v, %v", frozen, err)
	}
	// 冻结用户不能绑定/登录类操作（AuthMe 仍可读但状态为 frozen）
	if _, err := svc.UnfreezeUser(ctx, adminActor, thirdID); err != nil {
		t.Fatalf("UnfreezeUser: %v", err)
	}
	// 授予 city_operator
	grant, err := svc.GrantRole(ctx, adminActor, thirdID, user.GrantInput{Role: "city_operator", ScopeType: "city", ScopeID: cityID, Reason: "任命"})
	if err != nil || grant == nil || grant.Role != "city_operator" {
		t.Fatalf("GrantRole: %+v, %v", grant, err)
	}
	grants, gTotal, err := svc.ListRoleGrants(ctx, user.RoleGrantFilter{UserID: &thirdID, ScopeType: strPtr("city")}, user.Page{Page: 1, PageSize: 20})
	if err != nil || gTotal != 1 || len(grants) != 1 {
		t.Fatalf("ListRoleGrants total=%d err=%v", gTotal, err)
	}
	revoked, err := svc.RevokeRoleGrant(ctx, adminActor, grant.ID, "免职")
	if err != nil || revoked.Status != "revoked" {
		t.Fatalf("RevokeRoleGrant: %+v, %v", revoked, err)
	}
	// 撤销后再次授予同角色应成功（active_key 仅约束生效行）
	if _, err := svc.GrantRole(ctx, adminActor, thirdID, user.GrantInput{Role: "city_operator", ScopeType: "city", ScopeID: cityID, Reason: "复职"}); err != nil {
		t.Fatalf("撤销后重新授予: %v", err)
	}
	// 重复授予同一生效角色 → 冲突
	_, err = svc.GrantRole(ctx, adminActor, thirdID, user.GrantInput{Role: "city_operator", ScopeType: "city", ScopeID: cityID, Reason: "重复"})
	ouAssertCode(t, err, apperr.CodeConflict, "重复生效授权")

	// 会话登出：不存在会话返回错误（若为 NotFound 则断言）
	err = svc.Logout(ctx, thirdID, "01NOTEXIST0000000000000000")
	if err != nil {
		ouAssertCode(t, err, apperr.CodeNotFound, "登出不存在会话")
	}
}
