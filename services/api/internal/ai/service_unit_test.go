package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
)

type fakeAccessStore struct {
	grants    map[string][]authz.GrantRow
	agentCity map[string]bool
}

func (f *fakeAccessStore) ListActiveGrants(ctx context.Context, userID string) ([]authz.GrantRow, error) {
	return f.grants[userID], nil
}

func (f *fakeAccessStore) HasActiveAgentCity(ctx context.Context, userID, cityID string, now time.Time) (bool, error) {
	return f.agentCity[userID+":"+cityID], nil
}

func newTestService(access authz.Store, opts Options) *Service {
	opts.Access = access
	return NewService(nil, nil, nil, opts)
}

func wantAppErr(t *testing.T, appErr *apperr.E, wantCode string, label string) {
	t.Helper()
	if appErr == nil {
		t.Fatalf("%s: 期望错误 %s，实际成功", label, wantCode)
	}
	if appErr.Code != wantCode {
		t.Fatalf("%s: code=%s, want %s (msg=%s)", label, appErr.Code, wantCode, appErr.Message)
	}
}

func TestServiceStatusModes(t *testing.T) {
	// 未配置 AI → 降级
	svc := newTestService(nil, Options{})
	if svc.Configured() || svc.ProviderName() != "" {
		t.Fatalf("未配置时 configured=%v name=%q", svc.Configured(), svc.ProviderName())
	}
	st := svc.Status(context.Background())
	if st.Status != httpapi.AiStatusResponseStatusDegraded {
		t.Fatalf("status=%s, want degraded", st.Status)
	}
	if st.Configured == nil || *st.Configured || st.Degraded == nil || !*st.Degraded {
		t.Fatalf("configured/degraded 标记异常: %+v", st)
	}
	if st.Reason == nil || *st.Reason != "provider_not_configured" {
		t.Fatalf("reason=%v", st.Reason)
	}
	if st.Message == nil || *st.Message != NoticeDegraded {
		t.Fatalf("message=%v", st.Message)
	}
	if st.Assistants.Material != true || st.Assistants.Business != true || st.Assistants.City != true {
		t.Fatalf("默认助手开关应全部开启: %+v", st.Assistants)
	}

	// mock → ok
	svc = newTestService(nil, Options{ProviderName: "mock"})
	if !svc.Configured() || svc.ProviderName() != "mock" {
		t.Fatalf("mock configured=%v name=%q", svc.Configured(), svc.ProviderName())
	}
	st = svc.Status(context.Background())
	if st.Status != httpapi.AiStatusResponseStatusOk || *st.Degraded || !*st.Configured {
		t.Fatalf("mock status=%+v", st)
	}
	if st.Provider == nil || *st.Provider != "mock" {
		t.Fatalf("provider=%v", st.Provider)
	}

	// openai_compatible 缺少 API_BASE → 降级 missing_api_base
	svc = newTestService(nil, Options{ProviderName: "openai_compatible"})
	st = svc.Status(context.Background())
	if st.Status != httpapi.AiStatusResponseStatusDegraded || st.Reason == nil || *st.Reason != "missing_api_base" {
		t.Fatalf("missing base status=%+v", st)
	}

	// 自定义 Provider 注入视为已配置
	svc = newTestService(nil, Options{Provider: NewMockProvider()})
	if !svc.Configured() || svc.ProviderName() != "mock" {
		t.Fatalf("override configured=%v name=%q", svc.Configured(), svc.ProviderName())
	}
}

func TestCreateAdvicePreconditions(t *testing.T) {
	svc := newTestService(nil, Options{ProviderName: "mock"})
	ctx := context.Background()
	admin := Actor{UserID: "u-admin"}

	_, _, appErr := svc.CreateAdvice(ctx, Actor{}, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "merchant", ScopeID: "m1"}, "")
	wantAppErr(t, appErr, apperr.CodeUnauthenticated, "未认证")

	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "bad", TaskType: "x", ScopeType: "merchant", ScopeID: "m1"}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 assistant")

	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.unknown", ScopeType: "merchant", ScopeID: "m1"}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 task")

	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "city", ScopeID: "c1"}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "作用域不匹配")

	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "bad", ScopeID: "m1"}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 scope_type")

	refs := make([]string, 21)
	for i := range refs {
		refs[i] = "r"
	}
	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "merchant", ScopeID: "m1", InputRefs: refs}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "input_refs 超限")

	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "merchant", ScopeID: "m1", InputRefs: []string{"ok", "  "}}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "input_refs 空值")

	big := map[string]any{"blob": strings.Repeat("x", 17*1024)}
	_, _, appErr = svc.CreateAdvice(ctx, admin, CreateAdviceInput{AssistantType: "business", TaskType: "business.prep_forecast", ScopeType: "merchant", ScopeID: "m1", Constraints: big}, "")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "constraints 过大")

}

func TestAdviceActionValidation(t *testing.T) {
	svc := newTestService(nil, Options{ProviderName: "mock"})
	ctx := context.Background()
	admin := Actor{UserID: "u-admin"}

	_, appErr := svc.GetAdvice(ctx, admin, "  ")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "空 id")

	_, appErr = svc.ApproveAdvice(ctx, Actor{}, "a1", "")
	wantAppErr(t, appErr, apperr.CodeUnauthenticated, "approve 未认证")

	_, appErr = svc.ApproveAdvice(ctx, admin, "a1", strings.Repeat("长", 501))
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "approve note 过长")

	_, appErr = svc.RejectAdvice(ctx, admin, "a1", "   ")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "reject 缺原因")

	_, appErr = svc.RejectAdvice(ctx, admin, "a1", strings.Repeat("长", 501))
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "reject 原因过长")

	_, appErr = svc.FeedbackAdvice(ctx, admin, "a1", FeedbackInput{Adopted: true, Rating: 6})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "rating 越界")

	_, appErr = svc.FeedbackAdvice(ctx, admin, "a1", FeedbackInput{Adopted: true, EffectNote: strings.Repeat("字", 1001)})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "effect_note 过长")
}

func TestListAdviceFilterValidation(t *testing.T) {
	access := &fakeAccessStore{grants: map[string][]authz.GrantRow{
		"u-admin": {{ID: "g1", UserID: "u-admin", Role: authz.RolePlatformAdmin, ScopeType: authz.ScopePlatform}},
	}}
	svc := newTestService(access, Options{ProviderName: "mock"})
	ctx := context.Background()
	admin := Actor{UserID: "u-admin"}
	page, _ := httpapi.NewPage(nil, nil)

	_, _, appErr := svc.ListAdvice(ctx, Actor{UserID: "nobody"}, ListAdviceFilter{}, page)
	wantAppErr(t, appErr, apperr.CodeForbidden, "无授权用户列表")

	_, _, appErr = svc.ListAdvice(ctx, admin, ListAdviceFilter{ScopeType: "bad"}, page)
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 scope_type")

	_, _, appErr = svc.ListAdvice(ctx, admin, ListAdviceFilter{AssistantType: "bad"}, page)
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 assistant_type")

	_, _, appErr = svc.ListAdvice(ctx, admin, ListAdviceFilter{Status: "bad"}, page)
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 status")

	// queued/running 列表直接返回空页（不访问 DB）。
	items, total, appErr := svc.ListAdvice(ctx, admin, ListAdviceFilter{Status: "queued"}, page)
	if appErr != nil || len(items) != 0 || total != 0 {
		t.Fatalf("queued 过滤应返回空页: items=%v total=%d err=%v", items, total, appErr)
	}
}

func TestCryptoHelpers(t *testing.T) {
	statuses, empty, appErr := mapStatusParam("succeeded")
	if appErr != nil || empty || len(statuses) != 3 {
		t.Fatalf("succeeded mapStatusParam=%v empty=%v err=%v", statuses, empty, appErr)
	}
	statuses, empty, appErr = mapStatusParam("failed")
	if appErr != nil || empty || len(statuses) != 2 {
		t.Fatalf("failed mapStatusParam=%v", statuses)
	}
	_, empty, appErr = mapStatusParam("running")
	if appErr != nil || !empty {
		t.Fatalf("running 应返回空结果标记: empty=%v err=%v", empty, appErr)
	}
	_, _, appErr = mapStatusParam("weird")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 status")

	for input, want := range map[string][]string{
		"":               nil,
		"draft":          {KnowledgeStatusDraft},
		"in_review":      {KnowledgeStatusPendingReview},
		"pending_review": {KnowledgeStatusPendingReview},
		"published":      {KnowledgeStatusPublished},
		"archived":       {KnowledgeStatusArchived},
	} {
		got, appErr := mapKnowledgeStatusFilter(input)
		if appErr != nil {
			t.Fatalf("mapKnowledgeStatusFilter(%q) err=%v", input, appErr)
		}
		if len(got) != len(want) || (len(got) > 0 && got[0] != want[0]) {
			t.Errorf("mapKnowledgeStatusFilter(%q)=%v, want %v", input, got, want)
		}
	}
	_, appErr = mapKnowledgeStatusFilter("bad")
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法知识状态")

	refs, appErr := validateInputRefs(nil)
	if appErr != nil || refs != nil {
		t.Fatalf("nil refs=%v err=%v", refs, appErr)
	}
	refs, appErr = validateInputRefs([]string{" a ", "b"})
	if appErr != nil || len(refs) != 2 || refs[0] != "a" {
		t.Fatalf("refs=%v err=%v", refs, appErr)
	}
	_, appErr = validateInputRefs([]string{strings.Repeat("x", 65)})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "ref 过长")

	tags, appErr := validateTags([]string{" a ", "a", "b"})
	if appErr != nil || len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Fatalf("tags=%v err=%v", tags, appErr)
	}
	_, appErr = validateTags([]string{"  "})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "空标签")
	_, appErr = validateTags([]string{strings.Repeat("x", 33)})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "标签过长")
	many := make([]string, 21)
	for i := range many {
		many[i] = "t" + string(rune('a'+i))
	}
	_, appErr = validateTags(many)
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "标签过多")

	k1 := buildIdempotencyKey("user1", "key1")
	if k1 != "u:user1:k:key1" {
		t.Fatalf("key=%q", k1)
	}
	longKey := strings.Repeat("k", 300)
	k2 := buildIdempotencyKey("user1", longKey)
	if len(k2) > 191 || !strings.HasPrefix(k2, "u:user1:k:") {
		t.Fatalf("超长幂等键未收敛: len=%d", len(k2))
	}
	if c, _ := json.Marshal(nil); string(c) != "null" {
		t.Fatal("unexpected")
	}
	if raw, err := marshalOptionalJSON(nil); err != nil || raw != nil {
		t.Fatalf("marshalOptionalJSON(nil)=%v,%v", raw, err)
	}
}

func TestKnowledgeValidationPreconditions(t *testing.T) {
	access := &fakeAccessStore{grants: map[string][]authz.GrantRow{
		"u-admin": {{ID: "g1", UserID: "u-admin", Role: authz.RolePlatformAdmin, ScopeType: authz.ScopePlatform}},
		"u-owner": {{ID: "g2", UserID: "u-owner", Role: authz.RoleMerchantOwner, ScopeType: authz.ScopeMerchant, ScopeID: "m1"}},
	}}
	svc := newTestService(access, Options{ProviderName: "mock"})
	ctx := context.Background()
	admin := Actor{UserID: "u-admin"}
	owner := Actor{UserID: "u-owner"}

	_, appErr := svc.CreateKnowledge(ctx, owner, CreateKnowledgeInput{Category: "c", Title: "t", Content: "body"})
	wantAppErr(t, appErr, apperr.CodeForbidden, "非管理员创建知识")

	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "", Title: "t", Content: "body"})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "缺分类")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: strings.Repeat("c", 65), Title: "t", Content: "body"})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "分类过长")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "c", Title: "", Content: "body"})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "缺标题")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "c", Title: strings.Repeat("t", 201), Content: "body"})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "标题过长")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "c", Title: "t", Content: ""})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "缺正文")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "c", Title: "t", Content: strings.Repeat("x", 20001)})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "正文过长")
	_, appErr = svc.CreateKnowledge(ctx, admin, CreateKnowledgeInput{Category: "c", Title: "t", Content: "body", Tags: []string{" "}})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法标签")

	_, appErr = svc.ReviewKnowledge(ctx, admin, "k1", ReviewKnowledgeInput{Resolution: "bad"})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "非法 resolution")
	_, appErr = svc.ReviewKnowledge(ctx, admin, "k1", ReviewKnowledgeInput{Resolution: "approve", Note: strings.Repeat("n", 501)})
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "note 过长")
	_, appErr = svc.ReviewKnowledge(ctx, owner, "k1", ReviewKnowledgeInput{Resolution: "approve"})
	// 校验顺序：resolution/note 先于权限检查，owner 传入合法 resolution 后应返回 Forbidden（无 DB 依赖之前）。
	wantAppErr(t, appErr, apperr.CodeForbidden, "非管理员审核知识")

	_, _, appErr = svc.ListPublicKnowledge(ctx, Actor{}, "", mustPage(t))
	wantAppErr(t, appErr, apperr.CodeUnauthenticated, "公开知识列表未认证")
	_, _, appErr = svc.ListPublicKnowledge(ctx, owner, strings.Repeat("c", 65), mustPage(t))
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "公开知识分类过长")
	_, _, appErr = svc.AdminListKnowledge(ctx, owner, "", "", mustPage(t))
	wantAppErr(t, appErr, apperr.CodeForbidden, "管理列表需管理员")
	_, _, appErr = svc.AdminListKnowledge(ctx, admin, "bad", "", mustPage(t))
	wantAppErr(t, appErr, apperr.CodeValidationFailed, "管理列表非法状态")
}

func mustPage(t *testing.T) httpapi.Page {
	t.Helper()
	p, appErr := httpapi.NewPage(nil, nil)
	if appErr != nil {
		t.Fatalf("分页构造失败: %v", appErr)
	}
	return p
}

func TestDTOMappings(t *testing.T) {
	if mapAdviceStatus(AdviceStatusGenerated) != httpapi.AiAdviceStatusSucceeded ||
		mapAdviceStatus(AdviceStatusApproved) != httpapi.AiAdviceStatusSucceeded ||
		mapAdviceStatus(AdviceStatusRejected) != httpapi.AiAdviceStatusSucceeded ||
		mapAdviceStatus(AdviceStatusFailed) != httpapi.AiAdviceStatusFailed ||
		mapAdviceStatus(AdviceStatusExpired) != httpapi.AiAdviceStatusFailed {
		t.Fatal("mapAdviceStatus 映射异常")
	}
	if v := mapApprovalStatus(AdviceStatusGenerated); v == nil || *v != httpapi.AiAdviceApprovalStatusPending {
		t.Fatalf("generated approval=%v", v)
	}
	if v := mapApprovalStatus(AdviceStatusApproved); v == nil || *v != httpapi.AiAdviceApprovalStatusApproved {
		t.Fatalf("approved approval=%v", v)
	}
	if v := mapApprovalStatus(AdviceStatusRejected); v == nil || *v != httpapi.AiAdviceApprovalStatusRejected {
		t.Fatalf("rejected approval=%v", v)
	}
	if mapApprovalStatus(AdviceStatusFailed) != nil {
		t.Fatal("failed 不应有 approval_status")
	}

	now := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	prov := "mock"
	approvedBy := "u-admin"
	row := &AdviceRow{
		ID:                 "adv1",
		ScopeType:          ScopeMerchant,
		ScopeID:            "m1",
		AssistantType:      AssistantBusiness,
		TaskType:           "business.prep_forecast",
		OutputJSON:         []byte(`{"title":"备货建议","summary":"摘要","uncertainty_note":"不确定","confidence":"medium","degraded":false,"notice":"x"}`),
		EvidenceWindowJSON: []byte(`{"window_start":"a","window_end":"b","sample_size":7}`),
		Provider:           &prov,
		Status:             AdviceStatusApproved,
		ApprovedBy:         &approvedBy,
		FeedbackJSON:       []byte(`{"adopted":true}`),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	dto := toAdviceDTO(row)
	if dto.Id != "adv1" || dto.Status != httpapi.AiAdviceStatusSucceeded || dto.ApprovalStatus == nil || *dto.ApprovalStatus != httpapi.AiAdviceApprovalStatusApproved {
		t.Fatalf("dto=%+v", dto)
	}
	if dto.Title == nil || *dto.Title != "备货建议" || dto.Summary == nil || *dto.Summary != "摘要" || dto.UncertaintyNote == nil || *dto.UncertaintyNote != "不确定" {
		t.Fatalf("标题/摘要/不确定性映射失败: %+v", dto)
	}
	if dto.Confidence == nil || *dto.Confidence != httpapi.AiAdviceConfidenceMedium {
		t.Fatalf("confidence=%v", dto.Confidence)
	}
	if dto.SampleSize == nil || *dto.SampleSize != 7 || dto.EvidenceWindow == nil {
		t.Fatalf("evidence 映射失败: %+v", dto)
	}
	if dto.Feedback == nil || (*dto.Feedback)["adopted"] != true || dto.Provider == nil || *dto.Provider != "mock" {
		t.Fatalf("feedback/provider 映射失败: %+v", dto)
	}
	if dto.Degraded == nil || *dto.Degraded {
		t.Fatalf("degraded=%v", dto.Degraded)
	}
	if dto.ApprovedBy == nil || *dto.ApprovedBy != "u-admin" {
		t.Fatalf("approved_by=%v", dto.ApprovedBy)
	}

	// synthetic job DTO
	job := &GenerationJobRow{ID: "job1", AssistantType: AssistantCity, TaskType: "city.recommendation", ScopeType: ScopeCity, ScopeID: "c1", Status: JobStatusRunning, CreatedAt: now, UpdatedAt: now}
	syn := syntheticAdviceDTO(job)
	if syn.Id != "job1" || syn.Status != httpapi.AiAdviceStatusRunning {
		t.Fatalf("syn running=%+v", syn)
	}
	job.Status = JobStatusQueued
	if syn = syntheticAdviceDTO(job); syn.Status != httpapi.AiAdviceStatusQueued {
		t.Fatalf("syn queued=%+v", syn)
	}
	job.Status = JobStatusFailed
	if syn = syntheticAdviceDTO(job); syn.Status != httpapi.AiAdviceStatusFailed {
		t.Fatalf("syn failed=%+v", syn)
	}

	// knowledge DTO
	reviewedBy := "u-admin"
	pub := now
	krow := &KnowledgeEntryRow{
		ID:          "k1",
		Category:    "运营",
		Title:       "标题",
		ContentMD:   "正文",
		TagsJSON:    []byte(`["a","b"]`),
		Status:      KnowledgeStatusPendingReview,
		ReviewedBy:  &reviewedBy,
		PublishedAt: &pub,
		Version:     3,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	kd := toKnowledgeDTO(krow)
	if kd.Status != httpapi.KnowledgeEntryStatusInReview || kd.Version == nil || *kd.Version != 3 || kd.Tags == nil || len(*kd.Tags) != 2 {
		t.Fatalf("knowledge dto=%+v", kd)
	}
	if kd.Category == nil || *kd.Category != "运营" || kd.Content == nil || *kd.Content != "正文" {
		t.Fatalf("knowledge dto 字段=%+v", kd)
	}
	krow.Status = KnowledgeStatusPublished
	if kd = toKnowledgeDTO(krow); kd.Status != httpapi.KnowledgeEntryStatusPublished {
		t.Fatalf("published status=%s", kd.Status)
	}
	krow.Status = KnowledgeStatusArchived
	if kd = toKnowledgeDTO(krow); kd.Status != httpapi.KnowledgeEntryStatusArchived {
		t.Fatalf("archived status=%s", kd.Status)
	}
	krow.Status = KnowledgeStatusDraft
	if kd = toKnowledgeDTO(krow); kd.Status != httpapi.KnowledgeEntryStatusDraft {
		t.Fatalf("draft status=%s", kd.Status)
	}
}
