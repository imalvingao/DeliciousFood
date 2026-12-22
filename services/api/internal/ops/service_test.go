package ops

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
)

func TestCanTransitionLeadStage(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{LeadStageLead, LeadStageContacted, true},
		{LeadStageLead, LeadStageLost, true},
		{LeadStageLead, LeadStageVisited, false},
		{LeadStageLead, LeadStageLead, false},
		{LeadStageContacted, LeadStageVisited, true},
		{LeadStageContacted, LeadStageLost, true},
		{LeadStageContacted, LeadStageOnboarding, false},
		{LeadStageVisited, LeadStageOnboarding, true},
		{LeadStageVisited, LeadStageLost, true},
		{LeadStageVisited, LeadStageContractSigned, false},
		{LeadStageOnboarding, LeadStageContractSigned, true},
		{LeadStageOnboarding, LeadStageLost, true},
		{LeadStageOnboarding, LeadStageActive, false},
		{LeadStageContractSigned, LeadStageActive, true},
		{LeadStageContractSigned, LeadStageLost, true},
		{LeadStageActive, LeadStageLost, false},
		{LeadStageActive, LeadStageContractSigned, false},
		{LeadStageLost, LeadStageLead, false},
		{LeadStageLost, LeadStageActive, false},
		{"unknown", LeadStageContacted, false},
	}
	for _, tc := range cases {
		if got := CanTransitionLeadStage(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionLeadStage(%q,%q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCanConvertLeadStage(t *testing.T) {
	for _, st := range []string{LeadStageOnboarding, LeadStageContractSigned, LeadStageActive} {
		if !CanConvertLeadStage(st) {
			t.Errorf("CanConvertLeadStage(%q) = false, want true", st)
		}
	}
	for _, st := range []string{LeadStageLead, LeadStageContacted, LeadStageVisited, LeadStageLost, "", "bogus"} {
		if CanConvertLeadStage(st) {
			t.Errorf("CanConvertLeadStage(%q) = true, want false", st)
		}
	}
}

func TestTemplateStateMachine(t *testing.T) {
	publish := []struct {
		status string
		want   bool
	}{
		{TemplateStatusDraft, true},
		{TemplateStatusPendingReview, true},
		{TemplateStatusPublished, false},
		{TemplateStatusArchived, false},
	}
	for _, tc := range publish {
		if got := CanPublishTemplate(tc.status); got != tc.want {
			t.Errorf("CanPublishTemplate(%q) = %v, want %v", tc.status, got, tc.want)
		}
	}
	archive := []struct {
		status string
		want   bool
	}{
		{TemplateStatusDraft, true},
		{TemplateStatusPendingReview, true},
		{TemplateStatusPublished, true},
		{TemplateStatusArchived, false},
	}
	for _, tc := range archive {
		if got := CanArchiveTemplate(tc.status); got != tc.want {
			t.Errorf("CanArchiveTemplate(%q) = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestCanTransitionTrainingTask(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{TrainingStatusPending, TrainingStatusInProgress, true},
		{TrainingStatusPending, TrainingStatusCompleted, true},
		{TrainingStatusPending, TrainingStatusCancelled, true},
		{TrainingStatusPending, TrainingStatusOverdue, false},
		{TrainingStatusPending, TrainingStatusPending, false},
		{TrainingStatusInProgress, TrainingStatusCompleted, true},
		{TrainingStatusInProgress, TrainingStatusCancelled, true},
		{TrainingStatusInProgress, TrainingStatusPending, false},
		{TrainingStatusOverdue, TrainingStatusCompleted, true},
		{TrainingStatusOverdue, TrainingStatusCancelled, true},
		{TrainingStatusOverdue, TrainingStatusPending, false},
		{TrainingStatusCompleted, TrainingStatusCancelled, false},
		{TrainingStatusCancelled, TrainingStatusCompleted, false},
		{"", TrainingStatusPending, false},
	}
	for _, tc := range cases {
		if got := CanTransitionTrainingTask(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionTrainingTask(%q,%q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestCanTransitionServiceTicket(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{TicketStatusOpen, TicketStatusAssigned, true},
		{TicketStatusOpen, TicketStatusInProgress, true},
		{TicketStatusOpen, TicketStatusClosed, true},
		{TicketStatusOpen, TicketStatusResolved, false},
		{TicketStatusOpen, TicketStatusOpen, false},
		{TicketStatusAssigned, TicketStatusInProgress, true},
		{TicketStatusAssigned, TicketStatusClosed, true},
		{TicketStatusAssigned, TicketStatusResolved, false},
		{TicketStatusInProgress, TicketStatusResolved, true},
		{TicketStatusInProgress, TicketStatusClosed, true},
		{TicketStatusInProgress, TicketStatusOpen, false},
		{TicketStatusResolved, TicketStatusClosed, true},
		{TicketStatusResolved, TicketStatusInProgress, false},
		{TicketStatusClosed, TicketStatusOpen, false},
		{TicketStatusClosed, TicketStatusResolved, false},
	}
	for _, tc := range cases {
		if got := CanTransitionServiceTicket(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransitionServiceTicket(%q,%q) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestValidators(t *testing.T) {
	if validLeadStage("bad") || !validLeadStage(LeadStageOnboarding) {
		t.Errorf("validLeadStage 行为异常")
	}
	if validTemplateCategory("bad") || !validTemplateCategory(TemplateCategoryCoCreation) {
		t.Errorf("validTemplateCategory 行为异常")
	}
	if !validTemplateScope(ScopePlatform) || !validTemplateScope(ScopeCity) || !validTemplateScope(ScopeMerchant) || validTemplateScope("global") {
		t.Errorf("validTemplateScope 行为异常")
	}
	if validTrainingStatus("bad") || !validTrainingStatus(TrainingStatusOverdue) {
		t.Errorf("validTrainingStatus 行为异常")
	}
	if validTicketStatus("bad") || !validTicketStatus(TicketStatusAssigned) {
		t.Errorf("validTicketStatus 行为异常")
	}
	if validTicketPriority("bad") || !validTicketPriority(TicketPriorityUrgent) {
		t.Errorf("validTicketPriority 行为异常")
	}
	if validTicketType("bad") || !validTicketType(TicketTypeInspectionFollowup) {
		t.Errorf("validTicketType 行为异常")
	}
	if validInspectionResult("bad") || !validInspectionResult(InspectionResultRectify) {
		t.Errorf("validInspectionResult 行为异常")
	}
}

func TestAccessScopeAndVisibility(t *testing.T) {
	agentID := "01AGENT0000000000000000001"
	otherAgent := "01AGENT0000000000000000002"
	ac := &Access{
		UserID:  "u1",
		Role:    RoleCityAgent,
		AgentID: agentID,
		CityIDs: []string{"c1"},
		CitySet: map[string]struct{}{"c1": {}},
	}
	if !ac.HasCity("c1") || ac.HasCity("c2") {
		t.Errorf("HasCity 判定异常")
	}
	if !ac.IsCityAgent() {
		t.Errorf("IsCityAgent 应为 true")
	}
	scope := ac.scopeCityIDs()
	scope[0] = "mutated"
	if ac.CityIDs[0] != "c1" {
		t.Errorf("scopeCityIDs 不应共享底层切片")
	}
	admin := &Access{Role: RolePlatformAdmin, PlatformAdmin: true, CitySet: map[string]struct{}{}}
	if !admin.HasCity("any") {
		t.Errorf("平台管理员应可访问任意城市")
	}
	if admin.scopeCityIDs() != nil {
		t.Errorf("平台管理员 scopeCityIDs 应为 nil")
	}
	if (*Access)(nil).HasCity("c1") || (*Access)(nil).IsCityAgent() {
		t.Errorf("nil Access 判定异常")
	}

	svc := &service{}
	lead := &AgentOnboardingLead{CityID: "c1", AgentID: strPtr(agentID)}
	if !svc.leadVisible(ac, lead) {
		t.Errorf("代理应可见本人城市本人线索")
	}
	if svc.leadVisible(ac, &AgentOnboardingLead{CityID: "c2", AgentID: strPtr(agentID)}) {
		t.Errorf("代理不应可见未授权城市线索")
	}
	if svc.leadVisible(ac, &AgentOnboardingLead{CityID: "c1", AgentID: strPtr(otherAgent)}) {
		t.Errorf("代理不应可见其他代理线索")
	}
	if svc.leadVisible(ac, &AgentOnboardingLead{CityID: "c1"}) {
		t.Errorf("代理不应可见无归属线索")
	}
	if !svc.leadVisible(admin, &AgentOnboardingLead{CityID: "c2", AgentID: strPtr(otherAgent)}) {
		t.Errorf("平台管理员应可见全部线索")
	}
	op := &Access{Role: RoleCityOperator, CityIDs: []string{"c1"}, CitySet: map[string]struct{}{"c1": {}}}
	if !svc.leadVisible(op, &AgentOnboardingLead{CityID: "c1", AgentID: strPtr(otherAgent)}) {
		t.Errorf("城市运营应可见授权城市全部线索")
	}

	rec := &InspectionRecord{CityID: "c1", AgentID: strPtr(agentID)}
	if !svc.inspectionVisible(ac, rec) {
		t.Errorf("代理应可见本人巡检记录")
	}
	if svc.inspectionVisible(ac, &InspectionRecord{CityID: "c1", AgentID: strPtr(otherAgent)}) {
		t.Errorf("代理不应可见其他代理巡检记录")
	}
	if !svc.inspectionVisible(ac, &InspectionRecord{CityID: "c1", InspectorUserID: strPtr("u1")}) {
		t.Errorf("代理应可见本人提交的巡检记录")
	}
	if svc.inspectionVisible(ac, &InspectionRecord{CityID: "c2", AgentID: strPtr(agentID)}) {
		t.Errorf("代理不应可见未授权城市巡检记录")
	}
	if !svc.inspectionVisible(admin, &InspectionRecord{CityID: "c2"}) {
		t.Errorf("平台管理员应可见全部巡检记录")
	}

}

func TestDTOAndSnapshotHelpers(t *testing.T) {
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	l := AgentOnboardingLead{
		ID: "l1", CityID: "c1", PlatformID: "p1", AgentID: strPtr("a1"),
		MerchantName: "TEST_线索", Stage: LeadStageOnboarding,
		Notes: strPtr("备注"), NextActionAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	d := LeadFromModel(l)
	if d.AgentID != "a1" || d.MerchantName != "TEST_线索" || d.Stage != LeadStageOnboarding || d.Note == nil || *d.Note != "备注" || d.NextFollowUpAt == nil {
		t.Errorf("LeadFromModel 异常: %+v", d)
	}
	if LeadFromModel(AgentOnboardingLead{}).AgentID != "" {
		t.Errorf("无代理线索 agent_id 应为空字符串")
	}

	body := "模板正文"
	tpl := OperatingTemplate{ID: "t1", ScopeType: ScopePlatform, Title: "标题", Category: TemplateCategoryCoCreation, BodyMD: body, Status: TemplateStatusPublished, Version: 1, PublishedAt: &now}
	td := TemplateFromModel(tpl)
	if td.Content != body || td.BodyMD != body || td.ScopeType != ScopePlatform || td.Status != TemplateStatusPublished {
		t.Errorf("TemplateFromModel 异常: %+v", td)
	}

	fb, _ := json.Marshal(map[string]any{"summary": "done"})
	task := TrainingTask{ID: "tt1", OwnerType: OwnerTypeAgent, OwnerID: "a1", Title: "培训", Status: TrainingStatusCompleted, FeedbackJSON: fb, CompletedAt: &now}
	trd := TrainingTaskFromModel(task)
	if trd.AgentID == nil || *trd.AgentID != "a1" || trd.Result == nil || trd.Result["summary"] != "done" || trd.Feedback["summary"] != "done" || trd.AssigneeID != nil {
		t.Errorf("TrainingTaskFromModel 异常: %+v", trd)
	}
	merchantTask := TrainingTask{ID: "tt2", OwnerType: OwnerTypeMerchant, OwnerID: "m1"}
	if TrainingTaskFromModel(merchantTask).AgentID != nil {
		t.Errorf("商户归属培训任务不应有 agent_id")
	}

	checklist, _ := json.Marshal(map[string]any{
		"score":    85,
		"note":     "需整改",
		"findings": []map[string]any{{"item": "卫生", "passed": false, "note": "地面"}},
	})
	att, _ := json.Marshal([]string{"https://example.invalid/a.png"})
	rec := InspectionRecord{
		ID: "i1", CityID: "c1", MerchantID: "m1", AgentID: strPtr("a1"), InspectedAt: now,
		ChecklistJSON: checklist, AttachmentsJSON: att, Result: InspectionResultRectify, Status: InspectionStatusSubmitted,
	}
	id := InspectionFromModel(rec)
	if id.AgentID != "a1" || id.Score == nil || *id.Score != 85 || id.Note == nil || *id.Note != "需整改" || id.Findings == nil || len(*id.Findings) != 1 || (*id.Findings)[0].Passed {
		t.Errorf("InspectionFromModel 解析 checklist 异常: %+v", id)
	}
	if id.MediaURLs == nil || len(*id.MediaURLs) != 1 {
		t.Errorf("InspectionFromModel 解析 media_urls 异常: %+v", id)
	}

	ticket := ServiceTicket{ID: "st1", CityID: "c1", MerchantID: "m1", TicketNo: "ST-1", Type: TicketTypeSupport, Priority: TicketPriorityNormal, Title: "工单", Status: TicketStatusOpen, CreatedAt: now, UpdatedAt: now}
	sd := ServiceTicketFromModel(ticket)
	if sd.TicketNo != "ST-1" || sd.Type != TicketTypeSupport || sd.MerchantID == nil || *sd.MerchantID != "m1" {
		t.Errorf("ServiceTicketFromModel 异常: %+v", sd)
	}

	dash := &Dashboard{
		Access:              &Access{Role: RoleCityAgent, AgentID: "a1", CityIDs: []string{"c1"}, CitySet: map[string]struct{}{"c1": {}}, Agent: &AgentRow{ID: "a1", Name: "TEST_代理", Status: "active"}},
		MerchantCount:       3,
		ActiveMerchantCount: 2,
		PendingLeads:        1,
		OpenTickets:         4,
		LeadsByStage:        map[string]int64{"lead": 1},
		TrainingByStatus:    map[string]int64{"pending": 2},
	}
	dd := DashboardFromService(dash)
	if dd.Agent.Id != "a1" || dd.Agent.Name != "TEST_代理" || dd.MerchantCount != 3 || dd.ActiveMerchantCount != 2 || dd.PendingLeads != 1 || dd.OpenTickets != 4 {
		t.Errorf("DashboardFromService 异常: %+v", dd)
	}
	if dd.Cities == nil || len(dd.Cities) != 0 {
		// Cities 来自 Access.Cities，测试构造未提供；保证非 nil 即可。
		if dd.Cities == nil {
			t.Errorf("Cities 应为非 nil 切片")
		}
	}

	snaps := []map[string]any{
		leadSnapshot(&l),
		templateSnapshot(&tpl),
		trainingSnapshot(&task),
		inspectionSnapshot(&rec),
		ticketSnapshot(&ticket),
	}
	for i, sn := range snaps {
		if sn["id"] == nil {
			t.Errorf("snapshot[%d] 缺少 id", i)
		}
	}
	if snaps[0]["stage"] != LeadStageOnboarding || snaps[1]["status"] != TemplateStatusPublished || snaps[2]["owner_id"] != "a1" || snaps[3]["result"] != InspectionResultRectify || snaps[4]["ticket_no"] != "ST-1" {
		t.Errorf("快照内容异常")
	}
}

func TestHelpers(t *testing.T) {
	if runeLen("中文abc") != 5 {
		t.Errorf("runeLen 异常")
	}
	if trimStrPtr(strPtr("  ")) != nil || *trimStrPtr(strPtr(" x ")) != "x" {
		t.Errorf("trimStrPtr 异常")
	}
	if derefStr(nil) != "" || derefStr(strPtr("a")) != "a" {
		t.Errorf("derefStr 异常")
	}
	if strPtrOrNil(" ") != nil || *strPtrOrNil("x") != "x" {
		t.Errorf("strPtrOrNil 异常")
	}
	if strPtr("x") == nil || timePtr(time.Time{}) != nil || timePtr(time.Now()).IsZero() {
		t.Errorf("strPtr/timePtr 异常")
	}
	if intPtr(3) == nil || *intPtr(3) != 3 {
		t.Errorf("intPtr 异常")
	}
	if parseJSONObject(nil) != nil || parseJSONObject([]byte("not json")) != nil {
		t.Errorf("parseJSONObject 异常")
	}
	if m := parseJSONObject([]byte(`{"a":1}`)); m == nil || m["a"].(float64) != 1 {
		t.Errorf("parseJSONObject 正常解析失败")
	}
	p := Page{Page: 2, PageSize: 10}
	if p.Offset() != 10 || p.Limit() != 10 {
		t.Errorf("Page 计算异常")
	}
	a := Actor{ID: "u1", Role: RoleCityOperator, RequestID: "req-1", IP: "127.0.0.1"}
	ev := a.event(ScopeCity, "c1", "lead.create", EntityLead, "l1", nil, map[string]any{"a": 1})
	if ev.ActorID != "u1" || ev.ScopeType != ScopeCity || ev.Action != "lead.create" || ev.RequestID != "req-1" {
		t.Errorf("Actor.event 异常: %+v", ev)
	}
	// City/Merchant DTO 基本转换。
	cd := CityFromRow(CityRow{ID: "c1", Code: "TEST_CITY", Name: "TEST_城市", Timezone: "Asia/Shanghai", Status: "active"})
	if cd.ID != "c1" || len(CityListDTO(nil)) != 0 {
		t.Errorf("CityDTO 异常")
	}
	md := MerchantFromRow(MerchantRow{ID: "m1", CityID: "c1", Name: "TEST_商户", Status: "active"})
	if md.CityID != "c1" || len(MerchantListDTO(nil)) != 0 {
		t.Errorf("MerchantDTO 异常")
	}
	// 保证 httpapi 包在测试中被引用（ValidationFailed 签名兼容）。
	resp := httpapi.PageResponse[LeadDTO]{Items: LeadListDTO(nil)}
	if resp.Items == nil {
		t.Errorf("LeadListDTO 应返回非 nil 切片")
	}
}
