package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

// TestT15AgentRevenueLedger 覆盖 AC-06 代理收益账本：
//   - agent_revenue.enabled 默认关闭：账单支付不记提；开启后按 ratio_bp × 净实收记提 accrual；
//   - 已支付账单人工调整按既有 accrual 快照比例生成 adjustment 账本；
//   - 账本查询/状态过滤/代理隔离、后台 confirm/settle/冲正(reverse→void)；
//   - 结算登记接口、权限与参数校验、开关关闭行为；
//   - rule_snapshot_json 留存费率版本/比例/基数/舍入方式；审计留痕。
func TestT15AgentRevenueLedger(t *testing.T) {
	e := t15Setup(t)
	f := e.f
	gdb := e.gdb
	admin := f.tokens["admin"]
	agentTok := f.tokens["agent"]
	const (
		day1 = "2026-02-01"
		day2 = "2026-02-02"
	)

	e.bindAgent(t, f.merchantID, f.agentID, f.cityID)

	s1 := e.newSessionOnDay(t, day1, 3800, 5, 5)
	e.createAndPay(t, s1, 1, "TEST_T15_AGENT_D1")
	s2 := e.newSessionOnDay(t, day2, 3800, 5, 5)
	e.createAndPay(t, s2, 1, "TEST_T15_AGENT_D2")

	// ---- 1) 默认 agent_revenue.enabled=false：结算与支付正常，但不记提代理收益 ----
	e.setClock(t, time.Date(2026, 2, 1, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-01 应创建 1 条账单: %+v", res)
	}
	bill1, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day1)
	w := f.do(t, "POST", "/v1/admin/bills/"+bill1+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认 bill1")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill1+"/mark-paid", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "支付 bill1（开关关闭）")
	if got := len(t15LedgerRows(t, gdb, "bill_id = ?", bill1)); got != 0 {
		t.Fatalf("agent_revenue.enabled=false 时不应记提代理收益，实际 %d 条", got)
	}
	if got := f.countAudit(t, "agent_revenue.accrued", ""); got != 0 {
		t.Fatalf("开关关闭时不应有 agent_revenue.accrued 审计，实际 %d", got)
	}

	// ---- 2) 开启城市代理与代理收益开关，创建 ratio_bp=2000 的 active 费率版本 v2 ----
	e.enableFlag(t, featureflag.CityAgentEnabled, true)
	e.enableFlag(t, featureflag.AgentRevenueEnabled, true)
	w = f.do(t, "POST", "/v1/admin/tariffs", admin, `{"fee_type":"saas_day_fee","amount_fen":660,"ratio_bp":2000,"status":"active"}`, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建 20% 分成费率 v2")
	tv2 := t09Decode[t15Tariff](t, w, "创建 20% 分成费率 v2")
	if tv2.Version != 2 || tv2.Status != "active" || tv2.RatioBp == nil || *tv2.RatioBp != 2000 || tv2.AmountFen != 660 {
		t.Fatalf("费率 v2 不符: %+v", tv2)
	}

	// 结算 02-02（使用 v2：660 分、ratio 2000）并支付 → 记提 accrual。
	e.setClock(t, time.Date(2026, 2, 2, 16, 10, 0, 0, time.UTC))
	if res := e.settle(t); res.BillsCreated != 1 {
		t.Fatalf("结算 02-02 应创建 1 条账单: %+v", res)
	}
	bill2, _, _, _, _ := t15BillByDay(t, gdb, f.merchantID, day2)
	if got := t09QueryInt(t, gdb, "SELECT tariff_version AS v FROM service_day_bill WHERE id = ?", bill2); got != 2 {
		t.Fatalf("bill2 应快照 tariff_version=2，实际 %d", got)
	}
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认 bill2")
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/mark-paid", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "支付 bill2（开启代理收益）")

	accruals := t15LedgerRows(t, gdb, "bill_id = ?", bill2)
	if len(accruals) != 1 {
		t.Fatalf("bill2 支付后应生成 1 条 accrual 账本，实际 %d", len(accruals))
	}
	acc := accruals[0]
	if acc.AgentID != f.agentID || acc.CityID != f.cityID || acc.MerchantID != f.merchantID || acc.BillID == nil || *acc.BillID != bill2 {
		t.Fatalf("accrual 归属字段不符: %+v", acc)
	}
	if acc.Type != "accrual" || acc.Status != "pending" || acc.BaseAmountFen != 660 || acc.AmountFen != 132 {
		t.Fatalf("accrual 金额/类型/状态不符: %+v", acc)
	}
	if acc.SourceType != "service_day_bill" || acc.SourceID != bill2 {
		t.Fatalf("accrual 来源不符: %+v", acc)
	}
	if acc.BusinessDay == nil || acc.BusinessDay.Format("2006-01-02") != day2 {
		t.Fatalf("accrual business_day 不符: %v", acc.BusinessDay)
	}
	snap := t15Snapshot(t, acc.RuleSnapshotJSON)
	if snap.Kind != "accrual" || snap.FeeType != "saas_day_fee" || snap.TariffVersion != 2 || snap.RatioBp != 2000 ||
		snap.BaseAmountFen != 660 || snap.BillID != bill2 || snap.BillNo != "SDF-20260202-"+f.merchantID ||
		snap.BusinessDay != day2 || snap.AgentID != f.agentID || snap.CityID != f.cityID || snap.MerchantID != f.merchantID ||
		snap.RoundMode != "floor" || snap.ComputedAt.IsZero() {
		t.Fatalf("accrual rule_snapshot 不符: %+v", snap)
	}
	auditAcc := t15AssertAudit(t, f, "agent_revenue.accrued", acc.ID, "")
	if auditAcc.ActorType != "system" {
		t.Errorf("agent_revenue.accrued 应为系统审计，实际 actor_type=%s", auditAcc.ActorType)
	}
	// 幂等：重复标记已支付不重复记提。
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/mark-paid", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重复支付 bill2（幂等）")
	if got := len(t15LedgerRows(t, gdb, "bill_id = ?", bill2)); got != 1 {
		t.Fatalf("幂等支付不应重复记提，实际 %d", got)
	}

	// ---- 3) 已支付账单人工调整 -100 → 按 20% 生成 adjustment 账本 -20 ----
	w = f.do(t, "POST", "/v1/admin/bills/"+bill2+"/adjust", admin, `{"adjustment_fen":-100,"reason":"TEST_T15_代理收益调整"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "调整已支付账单 bill2")
	adjRows := t15AdjustmentRows(t, gdb, bill2)
	if len(adjRows) != 1 {
		t.Fatalf("bill2 应有 1 条人工调整单，实际 %d", len(adjRows))
	}
	adj := adjRows[0]
	ledgerBill2 := t15LedgerRows(t, gdb, "bill_id = ?", bill2)
	if len(ledgerBill2) != 2 {
		t.Fatalf("bill2 调整后应有 2 条账本（accrual+adjustment），实际 %d", len(ledgerBill2))
	}
	var adjEntry, accrualEntry *billing.AgentRevenueLedger
	for i := range ledgerBill2 {
		switch ledgerBill2[i].Type {
		case "accrual":
			accrualEntry = &ledgerBill2[i]
		case "adjustment":
			adjEntry = &ledgerBill2[i]
		}
	}
	if accrualEntry == nil || adjEntry == nil {
		t.Fatalf("账本类型组合不符: %+v", ledgerBill2)
	}
	al := *adjEntry
	if al.AgentID != f.agentID || al.Type != "adjustment" || al.Status != "pending" || al.BaseAmountFen != -100 || al.AmountFen != -20 {
		t.Fatalf("adjustment 账本金额/归属不符: %+v", al)
	}
	if al.SourceType != "billing_adjustment" || al.SourceID != adj.ID || al.BillID == nil || *al.BillID != bill2 {
		t.Fatalf("adjustment 账本来源不符: %+v", al)
	}
	adjSnap := t15Snapshot(t, al.RuleSnapshotJSON)
	if adjSnap.Kind != "adjustment" || adjSnap.RatioBp != 2000 || adjSnap.TariffVersion != 2 || adjSnap.BaseAmountFen != -100 ||
		adjSnap.AdjustmentID != adj.ID || adjSnap.BillID != bill2 || adjSnap.RoundMode != "floor" || adjSnap.AgentID != f.agentID {
		t.Fatalf("adjustment rule_snapshot 不符: %+v", adjSnap)
	}
	auditAdj := t15AssertAudit(t, f, "agent_revenue.adjusted", al.ID, f.adminID)
	if auditAdj.ActorType != "user" {
		t.Errorf("agent_revenue.adjusted 应为用户审计，实际 actor_type=%s", auditAdj.ActorType)
	}

	// ---- 4) 平台后台账本查询与权限/过滤 ----
	w = f.do(t, "GET", "/v1/admin/agent-ledger", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "非管理员查询代理账本")
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "agent_id", f.agentID), admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理员查询代理账本")
	pg := t09Decode[t15LedgerPage](t, w, "管理员查询代理账本")
	if pg.Total != 2 || len(pg.Items) != 2 {
		t.Fatalf("管理员账本列表应为 2 条，实际 total=%d", pg.Total)
	}
	seenSource := map[string]int{}
	seenAmount := map[int]bool{}
	for _, it := range pg.Items {
		if it.AgentID != f.agentID || it.Status != "pending" {
			t.Errorf("账本条目归属/状态不符: %+v", it)
		}
		if it.SourceType != nil {
			seenSource[*it.SourceType]++
		}
		seenAmount[it.AmountFen] = true
		if it.BusinessDay == nil || *it.BusinessDay != day2 {
			t.Errorf("账本 business_day=%v，期望 %s", it.BusinessDay, day2)
		}
	}
	if seenSource["saas_fee_share"] != 1 || seenSource["manual_adjustment"] != 1 || !seenAmount[132] || !seenAmount[-20] {
		t.Fatalf("账本 DTO 类型/金额映射不符: sources=%v amounts=%v", seenSource, seenAmount)
	}
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "status", "pending"), admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按 pending 过滤账本")
	if pg = t09Decode[t15LedgerPage](t, w, "按 pending 过滤账本"); pg.Total != 2 {
		t.Errorf("pending 过滤应 2 条，实际 %d", pg.Total)
	}
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "status", "settled"), admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按 settled 过滤账本")
	if pg = t09Decode[t15LedgerPage](t, w, "按 settled 过滤账本"); pg.Total != 0 {
		t.Errorf("settled 过滤应 0 条，实际 %d", pg.Total)
	}
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "status", "bad"), admin, "", nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 status 过滤")
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "agent_id", f.agent2ID), admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "查询其他代理账本")
	if pg = t09Decode[t15LedgerPage](t, w, "查询其他代理账本"); pg.Total != 0 {
		t.Errorf("其他代理账本应为空，实际 %d", pg.Total)
	}

	// ---- 5) 代理端查询与开关/角色隔离 ----
	w = f.do(t, "GET", "/v1/agent/revenue", agentTok, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "代理查询收益账本")
	apg := t09Decode[t15LedgerPage](t, w, "代理查询收益账本")
	if apg.Total != 2 || len(apg.Items) != 2 {
		t.Fatalf("代理应看到自己的 2 条账本，实际 total=%d", apg.Total)
	}
	for _, it := range apg.Items {
		if it.AgentID != f.agentID {
			t.Errorf("代理收益列表混入其他代理条目: %+v", it)
		}
	}
	// 即使显式传 agent_id 也只能返回本人条目（以令牌主体为准）。
	w = f.do(t, "GET", t15PagePath("/v1/agent/revenue", "agent_id", f.agent2ID), agentTok, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "代理查询收益账本（带其他 agent_id）")
	apg = t09Decode[t15LedgerPage](t, w, "代理查询收益账本（带其他 agent_id）")
	if apg.Total != 2 || len(apg.Items) != 2 {
		t.Fatalf("代理收益查询应忽略 agent_id 参数并限定本人，实际 total=%d", apg.Total)
	}
	// agent2 代理城市授权失效（role 授予 city1 但 agent_city 仅 city2）→ 403，不泄露数据。
	w = f.do(t, "GET", "/v1/agent/revenue", f.tokens["agent2"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "agent2 查询代理收益")
	// 城市运营非代理身份 → 403。
	w = f.do(t, "GET", "/v1/agent/revenue", f.tokens["operator"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营查询代理收益")
	// 商户/顾客 → 403。
	w = f.do(t, "GET", "/v1/agent/revenue", f.tokens["owner"], "", nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "商户查询代理收益")
	// 开关关闭：agent_revenue.enabled=false → 403 FEATURE_DISABLED；后台 ledger 查询仍可读（bypass）。
	e.enableFlag(t, featureflag.AgentRevenueEnabled, false)
	w = f.do(t, "GET", "/v1/agent/revenue", agentTok, "", nil)
	_, det := t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "agent_revenue 关闭查询代理收益")
	if det["feature_key"] != featureflag.AgentRevenueEnabled {
		t.Errorf("FEATURE_DISABLED feature_key=%v, want %s", det["feature_key"], featureflag.AgentRevenueEnabled)
	}
	w = f.do(t, "GET", "/v1/admin/agent-ledger", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "agent_revenue 关闭时后台账本可读（bypass）")
	e.enableFlag(t, featureflag.AgentRevenueEnabled, true)
	// city_agent.enabled=false → 403 FEATURE_DISABLED（city_agent.enabled）。
	e.enableFlag(t, featureflag.CityAgentEnabled, false)
	w = f.do(t, "GET", "/v1/agent/revenue", agentTok, "", nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "city_agent 关闭查询代理收益")
	if det["feature_key"] != featureflag.CityAgentEnabled {
		t.Errorf("FEATURE_DISABLED feature_key=%v, want %s", det["feature_key"], featureflag.CityAgentEnabled)
	}
	e.enableFlag(t, featureflag.CityAgentEnabled, true)

	// ---- 6) 账本确认/结算/冲正状态机 ----
	// pending 直接 settle → 409 INVALID_STATE_TRANSITION。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+al.ID+"/settle", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "pending 直接结算")
	// 确认 accrual（幂等）。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+acc.ID+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认 accrual 账本")
	dec := t09Decode[t15Ledger](t, w, "确认 accrual 账本")
	if dec.Status != "confirmed" || dec.ConfirmedAt == nil {
		t.Fatalf("确认 accrual 响应不符: %+v", dec)
	}
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+acc.ID+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "重复确认 accrual 幂等")
	if got := f.countAudit(t, "agent_revenue.confirmed", f.adminID); got != 1 {
		t.Fatalf("agent_revenue.confirmed 审计应为 1，实际 %d", got)
	}
	// 确认 adjustment 后冲正 → reversed（OpenAPI 映射为 void）。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+al.ID+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认 adjustment 账本")
	rev, err := e.billingSvc.ReverseLedgerEntry(context.Background(), e.adminActor(), al.ID, "TEST_T15_差错冲正")
	if err != nil {
		t.Fatalf("冲正 adjustment 失败: %v", err)
	}
	if rev.Status != "reversed" || rev.Note == nil || *rev.Note != "TEST_T15_差错冲正" {
		t.Fatalf("冲正后账本不符: %+v", rev)
	}
	if got := f.countAudit(t, "agent_revenue.reversed", f.adminID); got != 1 {
		t.Fatalf("agent_revenue.reversed 审计应为 1，实际 %d", got)
	}
	// 重复冲正幂等。
	if _, err := e.billingSvc.ReverseLedgerEntry(context.Background(), e.adminActor(), al.ID, "TEST_T15_差错冲正"); err != nil {
		t.Fatalf("重复冲正应幂等: %v", err)
	}
	if got := f.countAudit(t, "agent_revenue.reversed", f.adminID); got != 1 {
		t.Fatalf("重复冲正不应重复审计，实际 %d", got)
	}
	// void 过滤应返回冲正条目，DTO 状态映射为 void。
	w = f.do(t, "GET", t15PagePath("/v1/admin/agent-ledger", "status", "void"), admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按 void 过滤账本")
	pg = t09Decode[t15LedgerPage](t, w, "按 void 过滤账本")
	if pg.Total != 1 || pg.Items[0].ID != al.ID || pg.Items[0].Status != "void" || t15DerefStr(pg.Items[0].SourceType) != "manual_adjustment" {
		t.Fatalf("void 过滤结果不符: %+v", pg)
	}
	if pg.Items[0].Note == nil || *pg.Items[0].Note != "TEST_T15_差错冲正" {
		t.Errorf("void 条目 note 未保留冲正原因: %v", pg.Items[0].Note)
	}
	// 已冲正条目不可再确认/结算。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+al.ID+"/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已冲正条目确认")
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+al.ID+"/settle", admin, `{}`, nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已冲正条目结算")
	// 结算 accrual（幂等）。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+acc.ID+"/settle", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "结算 accrual 账本")
	dec = t09Decode[t15Ledger](t, w, "结算 accrual 账本")
	if dec.Status != "settled" || dec.SettledAt == nil {
		t.Fatalf("结算 accrual 响应不符: %+v", dec)
	}
	if got := f.countAudit(t, "agent_revenue.settled", f.adminID); got != 1 {
		t.Fatalf("agent_revenue.settled 审计应为 1，实际 %d", got)
	}
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+acc.ID+"/settle", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "重复结算 accrual 幂等")
	if got := f.countAudit(t, "agent_revenue.settled", f.adminID); got != 1 {
		t.Fatalf("重复结算不应重复审计，实际 %d", got)
	}
	// 已结算条目不可确认/冲正。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+acc.ID+"/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "已结算条目确认")
	_, err = e.billingSvc.ReverseLedgerEntry(context.Background(), e.adminActor(), acc.ID, "TEST_T15_已结算冲正")
	t15AssertAppErr(t, err, apperr.CodeInvalidStateTransition, "已结算条目冲正")
	// 不存在条目 → 404。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/01ARZ3NDEKTSV4RRFFQ69G5FAV/confirm", admin, "", nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "确认不存在账本条目")

	// ---- 7) 结算登记申请（POST /v1/agent/revenue/settlement-requests） ----
	reqBody := fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":100,"note":"TEST_T15_结算登记"}`, f.cityID, f.merchantID)
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok, reqBody, nil)
	t09ExpectOK(t, w, http.StatusCreated, "代理提交结算登记")
	sr := t09Decode[t15Ledger](t, w, "代理提交结算登记")
	if sr.AgentID != f.agentID || t15DerefStr(sr.CityID) != f.cityID || t15DerefStr(sr.MerchantID) != f.merchantID ||
		sr.AmountFen != 100 || sr.Status != "pending" || t15DerefStr(sr.SourceType) != "settlement" || t15DerefStr(sr.SourceID) != sr.ID ||
		t15DerefStr(sr.Note) != "TEST_T15_结算登记" || sr.BusinessDay != nil {
		t.Fatalf("结算登记响应不符: %+v", sr)
	}
	if got := t09QueryStr(t, gdb, "SELECT type AS v FROM agent_revenue_ledger WHERE id = ?", sr.ID); got != "settlement" {
		t.Fatalf("结算登记 DB type=%s，期望 settlement", got)
	}
	if got := t09QueryStr(t, gdb, "SELECT source_type AS v FROM agent_revenue_ledger WHERE id = ?", sr.ID); got != "settlement_request" {
		t.Fatalf("结算登记 DB source_type=%s，期望 settlement_request", got)
	}
	if got := t09QueryStr(t, gdb, "SELECT source_id AS v FROM agent_revenue_ledger WHERE id = ?", sr.ID); got != sr.ID {
		t.Fatalf("结算登记 source_id=%s，期望自身 id=%s", got, sr.ID)
	}
	if got := t09QueryInt(t, gdb, "SELECT base_amount_fen AS v FROM agent_revenue_ledger WHERE id = ?", sr.ID); got != 0 {
		t.Fatalf("结算登记 base_amount_fen 应为 0，实际 %d", got)
	}
	rowsSR := t15LedgerRows(t, gdb, "id = ?", sr.ID)
	if len(rowsSR) != 1 {
		t.Fatalf("应能查到结算登记账本，实际 %d", len(rowsSR))
	}
	srSnap := t15Snapshot(t, rowsSR[0].RuleSnapshotJSON)
	if srSnap.Kind != "settlement_request" || srSnap.AgentID != f.agentID || srSnap.CityID != f.cityID || srSnap.MerchantID != f.merchantID ||
		srSnap.AmountFen != 100 || srSnap.RequestedBy != f.agentID || srSnap.Note != "TEST_T15_结算登记" {
		t.Fatalf("结算登记快照不符: %+v", srSnap)
	}
	auditSR := t15AssertAudit(t, f, "agent_revenue.settlement_requested", sr.ID, f.agentID)
	if auditSR.ActorType != "user" {
		t.Errorf("agent_revenue.settlement_requested 应为用户审计，实际 %s", auditSR.ActorType)
	}
	// 平台确认并结算该登记条目。
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+sr.ID+"/confirm", admin, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "确认结算登记")
	w = f.do(t, "POST", "/v1/admin/agent-ledger/"+sr.ID+"/settle", admin, `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "结算结算登记")
	dec = t09Decode[t15Ledger](t, w, "结算结算登记")
	if dec.Status != "settled" || dec.SettledAt == nil || t15DerefStr(dec.SourceType) != "settlement" {
		t.Fatalf("结算登记完成响应不符: %+v", dec)
	}

	// ---- 8) 结算登记校验、权限与开关 ----
	beforeSR := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM agent_revenue_ledger WHERE type = 'settlement'")
	// 跨城市：agent1 仅授权 city1 → city2 403。
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":100}`, f.city2ID, f.merchant2), nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "代理登记非授权城市")
	// 非代理身份：城市运营/商户 → 403。
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", f.tokens["operator"], reqBody, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营提交结算登记")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", f.tokens["owner"], reqBody, nil)
	t09ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "商户提交结算登记")
	// 参数校验：金额为 0、缺少商户、商户不在城市、备注超长、非整数。
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":0}`, f.cityID, f.merchantID), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结算登记金额为 0")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"amount_fen":100}`, f.cityID), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结算登记缺少商户")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":100}`, f.cityID, f.merchant2), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结算登记商户不属于城市")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":100,"note":%q}`, f.cityID, f.merchantID, strings.Repeat("理", 501)), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结算登记备注超长")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":1.5}`, f.cityID, f.merchantID), nil)
	t09ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "结算登记非整数金额")
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok,
		fmt.Sprintf(`{"city_id":%q,"merchant_id":%q,"amount_fen":100}`, f.cityID, "01ARZ3NDEKTSV4RRFFQ69G5FAV"), nil)
	t09ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "结算登记不存在商户")
	// 开关关闭：agent_revenue.enabled=false → 403 FEATURE_DISABLED，且不写入新条目。
	e.enableFlag(t, featureflag.AgentRevenueEnabled, false)
	w = f.do(t, "POST", "/v1/agent/revenue/settlement-requests", agentTok, reqBody, nil)
	_, det = t09ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "agent_revenue 关闭提交结算登记")
	if det["feature_key"] != featureflag.AgentRevenueEnabled {
		t.Errorf("FEATURE_DISABLED feature_key=%v, want %s", det["feature_key"], featureflag.AgentRevenueEnabled)
	}
	if got := t09QueryInt(t, gdb, "SELECT COUNT(*) AS v FROM agent_revenue_ledger WHERE type = 'settlement'"); got != beforeSR {
		t.Fatalf("开关关闭时不应写入结算登记，before=%d after=%d", beforeSR, got)
	}
	e.enableFlag(t, featureflag.AgentRevenueEnabled, true)
}
