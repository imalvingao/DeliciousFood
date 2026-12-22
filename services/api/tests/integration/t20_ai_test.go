package integration

// T20（AI 统一接口、素材/经营/城市助手、知识系统与降级）集成测试。
//
// 运行方式（真实 MySQL + 全量迁移）：
//
//	TEST_DATABASE_URL='user:pass@tcp(127.0.0.1:3306)/deliciousfood_test?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true' \
//	  go test -count=1 -run 'TestT20' ./tests/integration/ -v
//
// 覆盖：
//   - 未配置 AI 时的降级链路（POST 202 → worker → generation_job=degraded → ai_advice output.degraded/notice）；
//   - mock Provider 的 11 类任务输出（证据窗口、样本量、不确定性说明、不得编造）；
//   - approve/reject/feedback 留痕与审计；AI 不修改任何业务表（快照对比）；
//   - 权限（owner/staff/operator/agent/admin/customer）与 ai.material/ai.business/ai.city 开关；
//   - 幂等键、每日配额、参数校验、作用域不存在；
//   - 知识条目生命周期 draft→in_review→published→archived 与跨商户聚合脱敏（N<5）。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/ai"
	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/authz"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/pilot"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

type t20Env struct {
	*t10Env
	aiSvc *ai.Service
}

func t20NewEnv(t *testing.T, provider string, quota int, override ai.Provider) *t20Env {
	t.Helper()
	resetSchema(t)
	gdb := openDB(t)
	clk := &t10MutableClock{t: t09Fixed}
	f := t05Seed(t, gdb, t09Fixed)
	resolver := featureflag.NewResolver(gdb, nil)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	srv := app.NewServer(app.ServerDeps{
		DB:                 gdb,
		Clock:              clk,
		AppEnv:             "test",
		PaymentProvider:    payment.ProviderMock,
		PaymentTimeout:     t10PaymentTimeout,
		MockPaymentSecret:  t10MockSecret,
		TokenSecret:        t10TokenSecret,
		FeatureFlags:       resolver,
		AIProvider:         provider,
		AIDailyQuota:       quota,
		AITimeout:          3 * time.Second,
		AIProviderOverride: override,
	})
	f.router = httpapi.NewRouter(httpapi.Deps{
		DB:           gdb,
		Server:       srv,
		Auth:         app.NewSessionResolver(gdb),
		Authorizer:   authz.NewDBAuthorizer(gdb),
		FeatureFlags: resolver,
		Pilot:        pilot.NewChecker(gdb, resolver),
		Audit:        gdb,
	})
	tradeRepo := trade.NewRepo(gdb)
	tradeSvc := trade.NewService(tradeRepo, gdb, clk)
	prepo := payment.NewRepo(gdb)
	psvc := payment.NewService(prepo, tradeRepo, tradeSvc, gdb, clk, payment.Options{
		AppEnv:         "test",
		Provider:       payment.ProviderMock,
		PaymentTimeout: t10PaymentTimeout,
		MockSecret:     t10MockSecret,
		TokenSecret:    t10TokenSecret,
	})
	runner := worker.NewRunner(gdb, prepo, psvc, clk, "t20-worker", logger)
	aiSvc := ai.NewService(ai.NewRepo(gdb), gdb, clk, ai.Options{
		Flags:           resolver,
		Provider:        override,
		ProviderName:    provider,
		DailyQuota:      quota,
		ProviderTimeout: 3 * time.Second,
		Logger:          logger,
	})
	runner.SetAIGenerator(aiSvc)
	return &t20Env{
		t10Env: &t10Env{f: f, gdb: gdb, clk: clk, svc: psvc, runner: runner},
		aiSvc:  aiSvc,
	}
}

func t20DefaultEnv(t *testing.T) *t20Env {
	return t20NewEnv(t, "mock", 100, nil)
}

// ---- 响应投影 ----

type t20Accepted struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

type t20Advice struct {
	ID              string         `json:"id"`
	AssistantType   string         `json:"assistant_type"`
	TaskType        string         `json:"task_type"`
	ScopeType       string         `json:"scope_type"`
	ScopeID         string         `json:"scope_id"`
	Status          string         `json:"status"`
	ApprovalStatus  *string        `json:"approval_status"`
	ApprovedBy      *string        `json:"approved_by"`
	Title           *string        `json:"title"`
	Summary         *string        `json:"summary"`
	ContentJSON     map[string]any `json:"content_json"`
	EvidenceWindow  map[string]any `json:"evidence_window"`
	SampleSize      *int           `json:"sample_size"`
	Confidence      *string        `json:"confidence"`
	Provider        *string        `json:"provider"`
	Feedback        map[string]any `json:"feedback"`
	UncertaintyNote *string        `json:"uncertainty_note"`
	Degraded        *bool          `json:"degraded"`
	CreatedAt       *time.Time     `json:"created_at"`
	UpdatedAt       *time.Time     `json:"updated_at"`
}

type t20Status struct {
	Status     string  `json:"status"`
	Provider   *string `json:"provider"`
	Configured *bool   `json:"configured"`
	Degraded   *bool   `json:"degraded"`
	Reason     *string `json:"reason"`
	Message    *string `json:"message"`
	Assistants struct {
		Business bool `json:"business"`
		City     bool `json:"city"`
		Material bool `json:"material"`
	} `json:"assistants"`
}

type t20Knowledge struct {
	ID          string     `json:"id"`
	Category    *string    `json:"category"`
	Title       string     `json:"title"`
	Content     *string    `json:"content"`
	Tags        *[]string  `json:"tags"`
	Status      string     `json:"status"`
	Version     *int       `json:"version"`
	ReviewedBy  *string    `json:"reviewed_by"`
	PublishedAt *time.Time `json:"published_at"`
}

type t20Page[T any] struct {
	Items    []T `json:"items"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

// ---- HTTP helpers ----

func (e *t20Env) postAdvice(t *testing.T, token, body, idemKey string) *httptest.ResponseRecorder {
	t.Helper()
	headers := map[string]string{}
	if idemKey != "" {
		headers["Idempotency-Key"] = idemKey
	}
	return e.f.do(t, "POST", "/v1/ai/advice", token, body, headers)
}

func (e *t20Env) acceptAdvice(t *testing.T, token, body, idemKey string) t20Accepted {
	t.Helper()
	w := e.postAdvice(t, token, body, idemKey)
	if w.Code != http.StatusAccepted {
		t.Fatalf("创建 AI 任务: status=%d want 202 body=%s", w.Code, w.Body.String())
	}
	acc := t09Decode[t20Accepted](t, w, "创建 AI 任务")
	if acc.JobID == "" {
		t.Fatalf("未返回 job_id: %s", w.Body.String())
	}
	if acc.Status != "queued" && acc.Status != "accepted" && acc.Status != "running" {
		t.Fatalf("job status=%q", acc.Status)
	}
	return acc
}

func (e *t20Env) getAdvice(t *testing.T, token, id string) *httptest.ResponseRecorder {
	t.Helper()
	return e.f.do(t, "GET", "/v1/ai/advice/"+id, token, "", nil)
}

// generateAdvice 提交任务并执行一轮 outbox，返回 job_id 与生成后的建议 DTO。
func (e *t20Env) generateAdvice(t *testing.T, token, body, idemKey string) (string, t20Advice) {
	t.Helper()
	acc := e.acceptAdvice(t, token, body, idemKey)
	e.runOutbox(t)
	w := e.getAdvice(t, token, acc.JobID)
	if w.Code != http.StatusOK {
		t.Fatalf("查询生成后建议: status=%d body=%s", w.Code, w.Body.String())
	}
	return acc.JobID, t09Decode[t20Advice](t, w, "查询生成后建议")
}

func t20AdviceBody(assistant, task, scopeType, scopeID string) string {
	return fmt.Sprintf(`{"assistant_type":%q,"task_type":%q,"scope_type":%q,"scope_id":%q}`, assistant, task, scopeType, scopeID)
}

func t20ExpectErr(t *testing.T, w *httptest.ResponseRecorder, wantStatus int, wantCode, label string) map[string]any {
	t.Helper()
	if w.Code != wantStatus {
		t.Fatalf("%s: status=%d want=%d body=%s", label, w.Code, wantStatus, w.Body.String())
	}
	code, details := t05DecodeErr(t, w)
	if code != wantCode {
		t.Fatalf("%s: code=%q want=%q body=%s", label, code, wantCode, w.Body.String())
	}
	return details
}

func (e *t20Env) setFlag(t *testing.T, scopeType, scopeID, key string, enabled bool) {
	t.Helper()
	mustExec(t, e.gdb,
		"INSERT INTO feature_flag (id, scope_type, scope_id, feature_key, enabled, killed, config_version, updated_by, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, 0, 1, ?, ?, ?) "+
			"ON DUPLICATE KEY UPDATE enabled = VALUES(enabled), killed = 0, config_version = config_version + 1, updated_at = VALUES(updated_at)",
		ouNewID(t, e.gdb), scopeType, scopeID, key, enabled, e.f.adminID, t09Fixed, t09Fixed)
}

func (e *t20Env) deleteFlag(t *testing.T, scopeType, scopeID, key string) {
	t.Helper()
	mustExec(t, e.gdb, "DELETE FROM feature_flag WHERE scope_type = ? AND scope_id = ? AND feature_key = ?", scopeType, scopeID, key)
}

func (e *t20Env) status(t *testing.T, token string) t20Status {
	t.Helper()
	w := e.f.do(t, "GET", "/v1/ai/status", token, "", nil)
	t09ExpectOK(t, w, http.StatusOK, "GET /v1/ai/status")
	return t09Decode[t20Status](t, w, "GET /v1/ai/status")
}

// ---- 快照与数据断言 helpers ----

func t20QueryRows(t *testing.T, gdb *gorm.DB, query string) []map[string]any {
	t.Helper()
	rows, err := gdb.Raw(query).Rows()
	if err != nil {
		t.Fatalf("快照查询失败: %v\n%s", err, query)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("读取列失败: %v", err)
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("扫描快照失败: %v", err)
		}
		m := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历快照失败: %v", err)
	}
	return out
}

// businessSnapshot 捕获 AI 绝不允许改动的核心业务表内容。
func (e *t20Env) businessSnapshot(t *testing.T) string {
	t.Helper()
	queries := map[string]string{
		"dish":        "SELECT id, merchant_id, name, price_fen, status FROM dish ORDER BY id",
		"session":     "SELECT id, merchant_id, status, start_at, end_at FROM business_session ORDER BY id",
		"menu_item":   "SELECT id, session_id, dish_id, price_fen, capacity, sold_qty, status FROM session_menu_item ORDER BY id",
		"booking":     "SELECT id, status, total_amount_fen, deposit_fen FROM booking ORDER BY id",
		"content":     "SELECT id, merchant_id, title, review_status FROM content_post ORDER BY id",
		"flags":       "SELECT scope_type, scope_id, feature_key, enabled, killed FROM feature_flag ORDER BY scope_type, scope_id, feature_key",
		"merchant":    "SELECT id, name, category, status FROM merchant ORDER BY id",
		"gateway":     "SELECT COUNT(*) AS n FROM payment",
		"refund_cnt":  "SELECT COUNT(*) AS n FROM refund",
		"audit_count": "SELECT 1 AS n",
	}
	all := map[string]any{}
	for k, q := range queries {
		all[k] = t20QueryRows(t, e.gdb, q)
	}
	// audit_count 不参与比较（AI 操作会写审计），其余一致即可。
	delete(all, "audit_count")
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatalf("序列化快照失败: %v", err)
	}
	return string(raw)
}

func t20AssertEvidence(t *testing.T, task ai.TaskDef, adv t20Advice, label string) {
	t.Helper()
	if adv.Status != "succeeded" {
		t.Fatalf("%s: status=%q, want succeeded", label, adv.Status)
	}
	if adv.TaskType != task.Name {
		t.Fatalf("%s: task_type=%q, want %q", label, adv.TaskType, task.Name)
	}
	if adv.ApprovalStatus == nil || *adv.ApprovalStatus != "pending" {
		t.Fatalf("%s: approval_status=%v, want pending", label, adv.ApprovalStatus)
	}
	if adv.ContentJSON == nil {
		t.Fatalf("%s: content_json 为空", label)
	}
	ev := adv.EvidenceWindow
	if ev == nil {
		t.Fatalf("%s: evidence_window 为空", label)
	}
	ws, _ := ev["window_start"].(string)
	we, _ := ev["window_end"].(string)
	start, err1 := time.Parse(time.RFC3339, ws)
	end, err2 := time.Parse(time.RFC3339, we)
	if err1 != nil || err2 != nil || !end.After(start) {
		t.Fatalf("%s: evidence_window 时间非法: %v", label, ev)
	}
	if adv.SampleSize == nil || *adv.SampleSize < 0 {
		t.Fatalf("%s: sample_size=%v", label, adv.SampleSize)
	}
	if got, ok := ev["sample_size"].(float64); !ok || int(got) != *adv.SampleSize {
		t.Fatalf("%s: evidence_window.sample_size=%v 与 sample_size=%d 不一致", label, ev["sample_size"], *adv.SampleSize)
	}
	contentEv, ok := adv.ContentJSON["evidence"].(map[string]any)
	if !ok {
		t.Fatalf("%s: content_json.evidence 缺失: %v", label, adv.ContentJSON)
	}
	if contentEv["window_start"] != ws || contentEv["window_end"] != we {
		t.Fatalf("%s: content_json.evidence 与 evidence_window 不一致: %v vs %v", label, contentEv, ev)
	}
	if got, ok := contentEv["sample_size"].(float64); !ok || int(got) != *adv.SampleSize {
		t.Fatalf("%s: content_json.evidence.sample_size=%v", label, contentEv["sample_size"])
	}
	note, _ := adv.ContentJSON["uncertainty_note"].(string)
	if strings.TrimSpace(note) == "" || adv.UncertaintyNote == nil || *adv.UncertaintyNote == "" {
		t.Fatalf("%s: 缺少 uncertainty_note: %v", label, adv.ContentJSON)
	}
	if adv.Degraded == nil || *adv.Degraded {
		t.Fatalf("%s: degraded=%v, want false", label, adv.Degraded)
	}
	if deg, ok := adv.ContentJSON["degraded"].(bool); !ok || deg {
		t.Fatalf("%s: content_json.degraded=%v, want false", label, adv.ContentJSON["degraded"])
	}
	if _, hasNotice := adv.ContentJSON["notice"]; hasNotice {
		t.Fatalf("%s: 正常生成不应包含降级 notice: %v", label, adv.ContentJSON["notice"])
	}
	if err := ai.ValidateOutput(task.Name, adv.ContentJSON); err != nil {
		t.Fatalf("%s: 输出未通过契约校验: %v", label, err)
	}
}

// ---- 用例 ----

func TestT20DegradedWhenUnconfigured(t *testing.T) {
	e := t20NewEnv(t, "", 100, nil)
	f := e.f

	// GET /v1/ai/status：未登录 401；登录后 200 且明示降级。
	w := f.do(t, "GET", "/v1/ai/status", "", "", nil)
	t20ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录查询 AI 状态")
	st := e.status(t, f.tokens["customer"])
	if st.Status != "degraded" || st.Configured == nil || *st.Configured || st.Degraded == nil || !*st.Degraded {
		t.Fatalf("降级状态异常: %+v", st)
	}
	if st.Reason == nil || *st.Reason != "provider_not_configured" {
		t.Fatalf("reason=%v", st.Reason)
	}
	if st.Message == nil || *st.Message != ai.NoticeDegraded {
		t.Fatalf("message=%v, want %q", st.Message, ai.NoticeDegraded)
	}
	if !st.Assistants.Material || !st.Assistants.Business || !st.Assistants.City {
		t.Fatalf("默认助手开关应开启: %+v", st.Assistants)
	}
	if e.aiSvc.Configured() {
		t.Fatal("未配置 AI 时 Configured 应为 false")
	}

	// POST /v1/ai/advice → 202 {job_id, status}；写 generation_job(queued) + outbox(ai.generate) + 审计。
	body := t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)
	acc := e.acceptAdvice(t, f.tokens["owner"], body, "")
	if acc.Status != "queued" {
		t.Fatalf("受理状态=%q, want queued", acc.Status)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", acc.JobID); got != "queued" {
		t.Fatalf("generation_job.status=%q, want queued", got)
	}
	var outboxCount int64
	if err := e.gdb.Raw("SELECT COUNT(*) FROM outbox_task WHERE task_type = 'ai.generate' AND aggregate_id = ? AND status = 'pending'", acc.JobID).Scan(&outboxCount).Error; err != nil {
		t.Fatalf("查询 outbox 失败: %v", err)
	}
	if outboxCount != 1 {
		t.Fatalf("outbox ai.generate 条数=%d, want 1", outboxCount)
	}
	if got := f.countAudit(t, "ai_advice.create", f.ownerID); got != 1 {
		t.Fatalf("ai_advice.create 审计条数=%d, want 1", got)
	}

	// worker 消费 outbox → generation_job=degraded，ai_advice 落库。
	res := e.runOutbox(t)
	if res.Succeeded < 1 {
		t.Fatalf("worker 未成功处理 ai.generate: %+v", res)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", acc.JobID); got != "degraded" {
		t.Fatalf("生成后 generation_job.status=%q, want degraded", got)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT COALESCE(model_ref,'') AS v FROM generation_job WHERE id = ?", acc.JobID); got != "template" {
		t.Fatalf("model_ref=%q, want template", got)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT COALESCE(error_message,'') AS v FROM generation_job WHERE id = ?", acc.JobID); got != "provider_not_configured" {
		t.Fatalf("error_message=%q, want provider_not_configured", got)
	}
	adviceID := t09QueryStr(t, e.gdb, "SELECT COALESCE(advice_id,'') AS v FROM generation_job WHERE id = ?", acc.JobID)
	if adviceID == "" {
		t.Fatal("generation_job.advice_id 未写入")
	}

	w = e.getAdvice(t, f.tokens["owner"], adviceID)
	t09ExpectOK(t, w, http.StatusOK, "查询降级建议")
	adv := t09Decode[t20Advice](t, w, "查询降级建议")
	if adv.ID != adviceID || adv.TaskType != "business.prep_forecast" || adv.AssistantType != "business" {
		t.Fatalf("建议字段异常: %+v", adv)
	}
	if adv.Status != "succeeded" || adv.ApprovalStatus == nil || *adv.ApprovalStatus != "pending" {
		t.Fatalf("建议状态异常: %+v", adv)
	}
	if adv.Degraded == nil || !*adv.Degraded {
		t.Fatalf("advice.degraded=%v, want true", adv.Degraded)
	}
	if deg, _ := adv.ContentJSON["degraded"].(bool); !deg {
		t.Fatalf("output.degraded=%v, want true", adv.ContentJSON["degraded"])
	}
	if notice, _ := adv.ContentJSON["notice"].(string); notice != ai.NoticeDegraded {
		t.Fatalf("output.notice=%q, want %q", notice, ai.NoticeDegraded)
	}
	if reason, _ := adv.ContentJSON["degraded_reason"].(string); reason != "provider_not_configured" {
		t.Fatalf("degraded_reason=%q", reason)
	}
	if err := ai.ValidateOutput("business.prep_forecast", adv.ContentJSON); err != nil {
		t.Fatalf("降级输出必须仍含证据窗口与不确定性说明: %v", err)
	}
	if _, hasEv := adv.ContentJSON["evidence"]; !hasEv || len(adv.EvidenceWindow) == 0 || adv.SampleSize == nil {
		t.Fatalf("降级输出缺少 evidence: %v", adv.ContentJSON)
	}
	if adv.UncertaintyNote == nil || *adv.UncertaintyNote == "" {
		t.Fatal("降级输出缺少 uncertainty_note")
	}
	// 无在售菜品/订单时样本量为 0，仍不得编造数据。
	if *adv.SampleSize != 0 {
		t.Fatalf("空商户 sample_size=%d, want 0", *adv.SampleSize)
	}
	if note := *adv.UncertaintyNote; !strings.Contains(note, "样本量为 0") {
		t.Fatalf("样本量为 0 的提示缺失: %s", note)
	}

	// 审计：生成动作由 system worker 记录。
	genAudit := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "ai_advice.generated", "ai-worker", adviceID)
	if genAudit.ActorType != "system" {
		t.Fatalf("ai_advice.generated actor_type=%q, want system", genAudit.ActorType)
	}
	after := t05DecodeAuditAfter(t, genAudit)
	if after["status"] != "degraded" || after["degraded"] != true || after["model_ref"] != "template" {
		t.Fatalf("ai_advice.generated after=%v", after)
	}

	// AC-05：未配置 AI 时核心交易不受影响（仍可创建场次、下单并完成 mock 支付）。
	pub := e.newSession(t, 3800, 5, 3)
	booking := e.createAndPay(t, pub, 1, "TEST_T20_DEGRADED_TRADE")
	if booking.Booking.Status == "" {
		t.Fatalf("降级模式下核心下单返回异常: %+v", booking)
	}

	// 列表（owner 仅见自己商户）与按 job_id 查询。
	w = f.do(t, "GET", "/v1/ai/advice?scope_type=merchant&scope_id="+f.merchantID, f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "建议列表")
	page := t09Decode[t20Page[t20Advice]](t, w, "建议列表")
	if page.Total < 1 || len(page.Items) == 0 || page.Items[0].ID != adviceID {
		t.Fatalf("建议列表未包含生成记录: total=%d items=%d", page.Total, len(page.Items))
	}

	// 幂等重放（相同键 + 相同请求体）返回同一 job_id 与终态 accepted。
	acc2 := e.acceptAdvice(t, f.tokens["owner"], body, "TEST_T20_DEGRADED_IDEM")
	acc3 := e.acceptAdvice(t, f.tokens["owner"], body, "TEST_T20_DEGRADED_IDEM")
	if acc2.JobID != acc3.JobID {
		t.Fatalf("幂等重放 job_id 不一致: %s vs %s", acc2.JobID, acc3.JobID)
	}
	// 仅插入一条 generation_job（按幂等键）。
	var jobCount int64
	if err := e.gdb.Raw("SELECT COUNT(*) FROM generation_job WHERE scope_type = 'merchant' AND scope_id = ?", f.merchantID).Scan(&jobCount).Error; err != nil {
		t.Fatalf("统计 generation_job 失败: %v", err)
	}
	if jobCount != 2 {
		t.Fatalf("generation_job 条数=%d, want 2（含 1 条幂等任务）", jobCount)
	}
}

func TestT20MockAllTaskTypesEvidence(t *testing.T) {
	e := t20DefaultEnv(t)
	f := e.f

	// 真实经营数据：1 个在售菜品 + 已发布场次 + 1 笔已支付订单。
	pub := e.newSession(t, 3800, 10, 5)
	bookResp := e.createAndPay(t, pub, 2, "TEST_T20_MOCK_BOOK")
	// 业务表 created_at 使用数据库当前时间；测试将订单 created_at 对齐到固定时钟证据窗口内。
	mustExec(t, e.gdb, "UPDATE booking SET created_at = ? WHERE id = ?", t09Fixed.Add(-time.Hour), bookResp.Booking.ID)
	dishID := pub.Items[0].DishID
	dishName := pub.Items[0].Name

	st := e.status(t, f.tokens["owner"])
	if st.Status != "ok" || st.Provider == nil || *st.Provider != "mock" || st.Configured == nil || !*st.Configured || st.Degraded == nil || *st.Degraded {
		t.Fatalf("mock 状态异常: %+v", st)
	}

	tasks := []struct {
		assistant, task, scopeType, scopeID, token string
	}{
		{"material", "material.copywriting", "merchant", f.merchantID, f.tokens["owner"]},
		{"material", "material.poster_copy", "merchant", f.merchantID, f.tokens["owner"]},
		{"material", "material.short_video_script", "merchant", f.merchantID, f.tokens["owner"]},
		{"material", "material.live_outline", "merchant", f.merchantID, f.tokens["owner"]},
		{"business", "business.prep_forecast", "merchant", f.merchantID, f.tokens["owner"]},
		{"business", "business.publish_timing", "merchant", f.merchantID, f.tokens["owner"]},
		{"business", "business.trial_suggestion", "merchant", f.merchantID, f.tokens["owner"]},
		{"city", "city.recommendation", "city", f.cityID, f.tokens["operator"]},
		{"city", "city.content_plan", "city", f.cityID, f.tokens["operator"]},
		{"city", "city.training_task", "city", f.cityID, f.tokens["operator"]},
		{"knowledge", "knowledge.summarize", "city", f.cityID, f.tokens["admin"]},
		{"knowledge", "knowledge.summarize", "platform", f.platformID, f.tokens["admin"]},
	}
	defs := map[string]ai.TaskDef{}
	for _, d := range ai.AllTasks() {
		defs[d.Name] = d
	}
	for _, tc := range tasks {
		def := defs[tc.task]
		t.Run(tc.task+"/"+tc.scopeType, func(t *testing.T) {
			body := t20AdviceBody(tc.assistant, tc.task, tc.scopeType, tc.scopeID)
			jobID, adv := e.generateAdvice(t, tc.token, body, "")
			if adv.AssistantType != tc.assistant || adv.ScopeType != tc.scopeType || adv.ScopeID != tc.scopeID {
				t.Fatalf("建议归属异常: %+v", adv)
			}
			t20AssertEvidence(t, def, adv, tc.task)
			if adv.Provider == nil || *adv.Provider != "mock" {
				t.Fatalf("provider=%v, want mock", adv.Provider)
			}
			if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", jobID); got != "succeeded" {
				t.Fatalf("generation_job.status=%q, want succeeded", got)
			}

			// 详情按建议 ID 再次查询保持一致。
			w := e.getAdvice(t, tc.token, adv.ID)
			t09ExpectOK(t, w, http.StatusOK, "按建议 ID 查询")
			byID := t09Decode[t20Advice](t, w, "按建议 ID 查询")
			if byID.ID != adv.ID || byID.TaskType != tc.task {
				t.Fatalf("按建议 ID 查询不一致: %+v", byID)
			}

			switch tc.task {
			case "business.prep_forecast":
				if adv.SampleSize == nil || *adv.SampleSize != 1 {
					t.Fatalf("prep_forecast 证据样本量=%v, want 1 笔订单", adv.SampleSize)
				}
				items, ok := adv.ContentJSON["items"].([]any)
				if !ok || len(items) != 1 {
					t.Fatalf("prep_forecast items=%v", adv.ContentJSON["items"])
				}
				item, _ := items[0].(map[string]any)
				if item["dish_id"] != dishID || item["name"] != dishName {
					t.Fatalf("备货建议未引用真实菜品: %v (want %s/%s)", item, dishID, dishName)
				}
				if conf, _ := item["confidence"].(string); conf == "" {
					t.Fatalf("备货建议缺少 confidence: %v", item)
				}
				if qty, ok := item["suggested_qty"].(float64); !ok || qty <= 0 {
					t.Fatalf("备货建议数量异常: %v", item)
				}
				raw, _ := json.Marshal(adv.ContentJSON)
				for _, bad := range []string{"治疗", "根治", "抗癌", "原产地直供", "好评如潮", "包治百病"} {
					if strings.Contains(string(raw), bad) {
						t.Fatalf("输出包含禁止虚构措辞 %q: %s", bad, raw)
					}
				}
			case "business.publish_timing":
				times, ok := adv.ContentJSON["suggested_times"].([]any)
				if !ok || len(times) == 0 {
					t.Fatalf("publish_timing suggested_times=%v", adv.ContentJSON["suggested_times"])
				}
			case "material.copywriting":
				variants, ok := adv.ContentJSON["variants"].([]any)
				if !ok || len(variants) < 2 {
					t.Fatalf("copywriting variants=%v", adv.ContentJSON["variants"])
				}
			case "material.poster_copy":
				if h, _ := adv.ContentJSON["headline"].(string); h == "" {
					t.Fatalf("poster_copy 缺少 headline: %v", adv.ContentJSON)
				}
			case "material.short_video_script":
				scenes, ok := adv.ContentJSON["scenes"].([]any)
				if !ok || len(scenes) == 0 {
					t.Fatalf("short_video_script scenes=%v", adv.ContentJSON["scenes"])
				}
			case "material.live_outline":
				sections, ok := adv.ContentJSON["sections"].([]any)
				if !ok || len(sections) == 0 {
					t.Fatalf("live_outline sections=%v", adv.ContentJSON["sections"])
				}
			case "city.recommendation":
				if adv.SampleSize == nil || *adv.SampleSize != 1 {
					t.Fatalf("city 证据样本量=%v, want 1 笔订单", adv.SampleSize)
				}
				drafts, ok := adv.ContentJSON["drafts"].([]any)
				if !ok || len(drafts) == 0 {
					t.Fatalf("city.recommendation drafts=%v", adv.ContentJSON["drafts"])
				}
			case "city.content_plan":
				days, ok := adv.ContentJSON["days"].([]any)
				if !ok || len(days) != 7 {
					t.Fatalf("city.content_plan days=%v", adv.ContentJSON["days"])
				}
			case "city.training_task":
				ts, ok := adv.ContentJSON["tasks"].([]any)
				if !ok || len(ts) == 0 {
					t.Fatalf("city.training_task tasks=%v", adv.ContentJSON["tasks"])
				}
			case "knowledge.summarize":
				// 样本量=有效订单商户数=1（N<5）：必须脱敏，不得出现商户名称/ID 或逐项明细。
				if adv.SampleSize == nil || *adv.SampleSize != 1 {
					t.Fatalf("knowledge sample_size=%v, want 1", adv.SampleSize)
				}
				content, _ := adv.ContentJSON["content_md"].(string)
				if !strings.Contains(content, "N<5") && !strings.Contains(content, "样本量不足") {
					t.Fatalf("小样本知识摘要缺少脱敏说明: %s", content)
				}
				raw, _ := json.Marshal(adv.ContentJSON)
				for _, forbidden := range []string{f.merchantID, f.merchant2, "TEST_商户一", "TEST_商户二", dishID} {
					if strings.Contains(string(raw), forbidden) {
						t.Fatalf("知识摘要泄露单店信息 %q: %s", forbidden, raw)
					}
				}
				if strings.Contains(content, "热门品类") {
					t.Fatalf("小样本不得输出品类明细: %s", content)
				}
			}
		})
	}

	// 列表过滤 assistant_type/status 与分页。
	w := f.do(t, "GET", "/v1/ai/advice?assistant_type=city&status=succeeded&page=1&page_size=100", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "按助手过滤列表")
	page := t09Decode[t20Page[t20Advice]](t, w, "按助手过滤列表")
	if len(page.Items) != 3 || page.Total != 3 {
		t.Fatalf("city 建议条数=%d/%d, want 3", len(page.Items), page.Total)
	}
	for _, it := range page.Items {
		if it.AssistantType != "city" {
			t.Fatalf("过滤 assistant_type=city 返回了 %s", it.AssistantType)
		}
	}
}

func TestT20ApproveRejectFeedbackAuditNoSideEffects(t *testing.T) {
	e := t20DefaultEnv(t)
	f := e.f

	// 准备真实经营数据并建立业务表快照。
	pub := e.newSession(t, 3800, 10, 5)
	e.createAndPay(t, pub, 2, "TEST_T20_SIDE_EFFECT_BOOK")
	before := e.businessSnapshot(t)

	// 用例 1：生成 → 审批。
	body := t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)
	job1, adv1 := e.generateAdvice(t, f.tokens["owner"], body, "")
	if job1 == "" || adv1.ID == "" {
		t.Fatal("生成建议失败")
	}
	// 权限：顾客/员工无权审批；仅 owner/平台管理员可审批。
	w := f.do(t, "POST", "/v1/ai/advice/"+adv1.ID+"/approve", f.tokens["customer"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客审批")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv1.ID+"/approve", f.tokens["staff"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工审批")
	// 不存在的建议 ID → 404。
	w = f.do(t, "POST", "/v1/ai/advice/01TESTNOTEXISTAIADVICE0001/approve", f.tokens["owner"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "审批不存在建议")

	w = f.do(t, "POST", "/v1/ai/advice/"+adv1.ID+"/approve", f.tokens["owner"], `{"note":"同意执行"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "owner 审批")
	approved := t09Decode[t20Advice](t, w, "owner 审批")
	if approved.ApprovalStatus == nil || *approved.ApprovalStatus != "approved" || approved.ApprovedBy == nil || *approved.ApprovedBy != f.ownerID {
		t.Fatalf("审批响应异常: %+v", approved)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM ai_advice WHERE id = ?", adv1.ID); got != "approved" {
		t.Fatalf("ai_advice.status=%q, want approved", got)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT approved_by AS v FROM ai_advice WHERE id = ?", adv1.ID); got != f.ownerID {
		t.Fatalf("approved_by=%q, want %q", got, f.ownerID)
	}
	approveAudit := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "ai_advice.approve", f.ownerID, adv1.ID)
	after := t05DecodeAuditAfter(t, approveAudit)
	if after["status"] != "approved" || after["approved_by"] != f.ownerID || after["note"] != "同意执行" {
		t.Fatalf("ai_advice.approve after=%v", after)
	}
	if len(approveAudit.BeforeJSON) == 0 {
		t.Fatal("ai_advice.approve 缺少 before 快照")
	}
	// 重复审批 → 409。
	w = f.do(t, "POST", "/v1/ai/advice/"+adv1.ID+"/approve", f.tokens["owner"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复审批")
	// 已通过的建议不可再驳回。
	w = f.do(t, "POST", "/v1/ai/advice/"+adv1.ID+"/reject", f.tokens["owner"], `{"reason":"改主意"}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回已通过建议")

	// 用例 2：生成 → 驳回（原因必填）。
	_, adv2 := e.generateAdvice(t, f.tokens["owner"], body, "")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv2.ID+"/reject", f.tokens["owner"], `{"reason":"   "}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "驳回过期/空原因")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv2.ID+"/reject", f.tokens["staff"], `{"reason":"无权"}`, nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "员工驳回")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv2.ID+"/reject", f.tokens["owner"], `{"reason":"与当前库存不符"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "owner 驳回")
	rejected := t09Decode[t20Advice](t, w, "owner 驳回")
	if rejected.ApprovalStatus == nil || *rejected.ApprovalStatus != "rejected" {
		t.Fatalf("驳回响应异常: %+v", rejected)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT reject_reason AS v FROM ai_advice WHERE id = ?", adv2.ID); got != "与当前库存不符" {
		t.Fatalf("reject_reason=%q", got)
	}
	rejectAudit := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "ai_advice.reject", f.ownerID, adv2.ID)
	rafter := t05DecodeAuditAfter(t, rejectAudit)
	if rafter["status"] != "rejected" || rafter["reject_reason"] != "与当前库存不符" {
		t.Fatalf("ai_advice.reject after=%v", rafter)
	}
	w = f.do(t, "POST", "/v1/ai/advice/"+adv2.ID+"/approve", f.tokens["owner"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "通过已驳回建议")

	// 用例 3：生成 → 反馈（员工可提交），不改变审批状态，之后仍可审批。
	_, adv3 := e.generateAdvice(t, f.tokens["owner"], body, "")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/feedback", f.tokens["staff"], `{"adopted":true,"effect_note":"备货偏差较小","rating":5}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "员工提交反馈")
	fb := t09Decode[t20Advice](t, w, "员工提交反馈")
	if fb.Feedback == nil || fb.Feedback["adopted"] != true || fb.Feedback["effect_note"] != "备货偏差较小" || fb.Feedback["rating"] != float64(5) {
		t.Fatalf("反馈响应异常: %v", fb.Feedback)
	}
	if fb.ApprovalStatus == nil || *fb.ApprovalStatus != "pending" {
		t.Fatalf("反馈不应改变审批状态: %v", fb.ApprovalStatus)
	}
	fbAudit := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "ai_advice.feedback", f.staffID, adv3.ID)
	fbafter := t05DecodeAuditAfter(t, fbAudit)
	if fbafter["status"] != "generated" {
		t.Fatalf("ai_advice.feedback after=%v", fbafter)
	}
	fbMap, _ := fbafter["feedback"].(map[string]any)
	if fbMap["adopted"] != true || fbMap["effect_note"] != "备货偏差较小" || fbMap["rating"] != float64(5) {
		t.Fatalf("ai_advice.feedback 审计 feedback=%v", fbMap)
	}
	// 反馈校验失败分支。
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/feedback", f.tokens["staff"], `{"effect_note":"缺 adopted"}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "反馈缺 adopted")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/feedback", f.tokens["staff"], `{"adopted":true,"rating":6}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "反馈 rating 越界")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/feedback", f.tokens["staff"], `{"adopted":true,"rating":1.5}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "反馈 rating 非整数")
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/feedback", f.tokens["staff"], `{"adopted":false}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "仅 adopted 的反馈")
	// 反馈后 owner 仍可审批。
	w = f.do(t, "POST", "/v1/ai/advice/"+adv3.ID+"/approve", f.tokens["owner"], `{}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "反馈后审批")

	// 未完成任务的 job_id：详情返回 queued，审批/驳回/反馈返回 409。
	accPending := e.acceptAdvice(t, f.tokens["owner"], body, "")
	w = e.getAdvice(t, f.tokens["owner"], accPending.JobID)
	t09ExpectOK(t, w, http.StatusOK, "查询排队中任务")
	pending := t09Decode[t20Advice](t, w, "查询排队中任务")
	if pending.Status != "queued" || pending.ID != accPending.JobID {
		t.Fatalf("排队中任务详情异常: %+v", pending)
	}
	w = f.do(t, "POST", "/v1/ai/advice/"+accPending.JobID+"/approve", f.tokens["owner"], `{}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "审批未完成任务")
	w = f.do(t, "POST", "/v1/ai/advice/"+accPending.JobID+"/reject", f.tokens["owner"], `{"reason":"x"}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "驳回未完成任务")
	w = f.do(t, "POST", "/v1/ai/advice/"+accPending.JobID+"/feedback", f.tokens["owner"], `{"adopted":true}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "反馈未完成任务")
	// 不存在的 ID：详情/反馈/驳回均 404。
	w = e.getAdvice(t, f.tokens["owner"], "01TESTMISSINGAIADVICE00001")
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "查询不存在建议")
	w = f.do(t, "POST", "/v1/ai/advice/01TESTMISSINGAIADVICE00001/feedback", f.tokens["owner"], `{"adopted":true}`, nil)
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "反馈不存在建议")
	w = f.do(t, "POST", "/v1/ai/advice/01TESTMISSINGAIADVICE00001/reject", f.tokens["owner"], `{"reason":"x"}`, nil)
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "驳回不存在建议")

	// 审计总数：create×4、generated×4、approve×2、reject×1、feedback×2。
	if n := f.countAudit(t, "ai_advice.create", f.ownerID); n != 4 {
		t.Fatalf("ai_advice.create=%d, want 4", n)
	}
	if n := f.countAudit(t, "ai_advice.generated", "ai-worker"); n != 3 {
		t.Fatalf("ai_advice.generated=%d, want 3", n)
	}
	if n := f.countAudit(t, "ai_advice.approve", ""); n != 2 {
		t.Fatalf("ai_advice.approve=%d, want 2", n)
	}
	if n := f.countAudit(t, "ai_advice.reject", ""); n != 1 {
		t.Fatalf("ai_advice.reject=%d, want 1", n)
	}
	if n := f.countAudit(t, "ai_advice.feedback", ""); n != 2 {
		t.Fatalf("ai_advice.feedback=%d, want 2", n)
	}

	// AI 全流程不得超过本域三张表：核心业务快照必须完全一致。
	after2 := e.businessSnapshot(t)
	if after2 != before {
		t.Fatalf("AI 操作改动了业务数据！\nbefore=%s\nafter=%s", before, after2)
	}
}

func TestT20PermissionsAndAccessScopes(t *testing.T) {
	e := t20DefaultEnv(t)
	f := e.f

	// 未登录访问 AI / 知识接口 → 401。
	for _, tc := range []struct {
		method, path, body string
	}{
		{"GET", "/v1/ai/status", ""},
		{"GET", "/v1/ai/advice", ""},
		{"GET", "/v1/ai/advice/01TESTANYADVICE00000000001", ""},
		{"POST", "/v1/ai/advice", t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)},
		{"GET", "/v1/knowledge/entries", ""},
		{"GET", "/v1/admin/knowledge/entries", ""},
	} {
		w := f.do(t, tc.method, tc.path, "", tc.body, nil)
		t20ExpectErr(t, w, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录 "+tc.method+" "+tc.path)
	}

	bizBody := t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)
	cityBody := t20AdviceBody("city", "city.recommendation", "city", f.cityID)
	city2Body := t20AdviceBody("city", "city.recommendation", "city", f.city2ID)
	knowledgeCity := t20AdviceBody("knowledge", "knowledge.summarize", "city", f.cityID)
	knowledgePlatform := t20AdviceBody("knowledge", "knowledge.summarize", "platform", f.platformID)

	// 顾客不能创建 AI 建议，也不能查看列表/详情。
	w := e.postAdvice(t, f.tokens["customer"], bizBody, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客创建建议")
	w = f.do(t, "GET", "/v1/ai/advice", f.tokens["customer"], "", nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客查看建议列表")

	// owner 不能越权访问城市作用域；operator 不能越权访问商户作用域。
	w = e.postAdvice(t, f.tokens["owner"], cityBody, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "owner 创建城市建议")
	w = e.postAdvice(t, f.tokens["operator"], bizBody, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "operator 创建商户建议")

	// staff（merchant_staff）可创建/查看/反馈，但不可审批/驳回。
	jobStaff, advStaff := e.generateAdvice(t, f.tokens["staff"], bizBody, "")
	if jobStaff == "" || advStaff.ID == "" {
		t.Fatal("员工创建建议失败")
	}
	w = e.getAdvice(t, f.tokens["staff"], advStaff.ID)
	t09ExpectOK(t, w, http.StatusOK, "员工查看建议")
	w = e.getAdvice(t, f.tokens["owner"], advStaff.ID)
	t09ExpectOK(t, w, http.StatusOK, "owner 查看员工建议")
	w = e.getAdvice(t, f.tokens["customer"], advStaff.ID)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客查看建议详情")
	// 其他商户 owner（非该商户）也不能查看：f.adminID 是 merchant2 的 owner 但也是平台管理员，
	// 这里用另一个仅有 merchant_owner 的冻结前用户不可用，改用 operator（城市角色）越权查看商户建议。
	w = e.getAdvice(t, f.tokens["operator"], advStaff.ID)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "operator 查看商户建议")

	// 城市运营创建并查看城市建议；agent（active 代理城市）可创建/查看；agent2（inactive）被拒。
	jobOp, advOp := e.generateAdvice(t, f.tokens["operator"], cityBody, "")
	if jobOp == "" || advOp.ID == "" {
		t.Fatal("城市运营创建建议失败")
	}
	w = f.do(t, "POST", "/v1/ai/advice/"+advOp.ID+"/feedback", f.tokens["operator"], `{"adopted":true}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "城市运营反馈")
	w = e.getAdvice(t, f.tokens["owner"], advOp.ID)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "owner 查看城市建议")
	w = e.getAdvice(t, f.tokens["agent"], advOp.ID)
	t09ExpectOK(t, w, http.StatusOK, "active 代理查看城市建议")
	w = e.getAdvice(t, f.tokens["admin"], advOp.ID)
	t09ExpectOK(t, w, http.StatusOK, "平台管理员查看城市建议")
	w = e.getAdvice(t, f.tokens["customer"], advOp.ID)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "顾客查看城市建议")

	w = e.postAdvice(t, f.tokens["agent"], cityBody, "")
	t09ExpectOK(t, w, http.StatusAccepted, "active 代理创建城市建议")
	w = e.postAdvice(t, f.tokens["agent2"], cityBody, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "inactive 代理创建城市建议")
	w = e.postAdvice(t, f.tokens["operator"], city2Body, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "城市运营越权访问其他城市")
	// 进程遗留的 agent 任务在后续 outbox 周期处理。

	// 知识摘要仅平台管理员可发起。
	w = e.postAdvice(t, f.tokens["owner"], knowledgeCity, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "owner 发起知识摘要")
	w = e.postAdvice(t, f.tokens["staff"], knowledgeCity, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "staff 发起知识摘要")
	w = e.postAdvice(t, f.tokens["operator"], knowledgePlatform, "")
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "city_operator 发起平台知识摘要")
	w = e.postAdvice(t, f.tokens["admin"], knowledgeCity, "")
	t09ExpectOK(t, w, http.StatusAccepted, "admin 发起城市知识摘要")
	_, advKnowledge := e.generateAdvice(t, f.tokens["admin"], knowledgePlatform, "")
	if advKnowledge.AssistantType != "knowledge" {
		t.Fatalf("知识摘要 assistant_type=%q", advKnowledge.AssistantType)
	}
	w = e.getAdvice(t, f.tokens["owner"], advKnowledge.ID)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "owner 查看知识摘要")
	w = e.getAdvice(t, f.tokens["admin"], advKnowledge.ID)
	t09ExpectOK(t, w, http.StatusOK, "admin 查看知识摘要")

	// 列表作用域隔离：owner 仅见自己商户，operator 仅见自己城市，admin 见全部。
	w = f.do(t, "GET", "/v1/ai/advice?page_size=100", f.tokens["owner"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "owner 列表")
	ownerPage := t09Decode[t20Page[t20Advice]](t, w, "owner 列表")
	if ownerPage.Total < 1 {
		t.Fatal("owner 列表为空")
	}
	for _, it := range ownerPage.Items {
		if it.ScopeType != "merchant" || it.ScopeID != f.merchantID {
			t.Fatalf("owner 列表包含越权建议: %+v", it)
		}
		if it.ID == advOp.ID || it.ID == advKnowledge.ID {
			t.Fatalf("owner 列表泄露城市/知识建议: %+v", it)
		}
	}
	w = f.do(t, "GET", "/v1/ai/advice?page_size=100", f.tokens["operator"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "operator 列表")
	opPage := t09Decode[t20Page[t20Advice]](t, w, "operator 列表")
	if opPage.Total < 1 {
		t.Fatal("operator 列表为空")
	}
	for _, it := range opPage.Items {
		if it.ScopeType != "city" || it.ScopeID != f.cityID || it.AssistantType == "knowledge" {
			t.Fatalf("operator 列表包含越权建议: %+v", it)
		}
	}
	w = f.do(t, "GET", "/v1/ai/advice?page_size=100", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "admin 列表")
	adminPage := t09Decode[t20Page[t20Advice]](t, w, "admin 列表")
	if adminPage.Total < ownerPage.Total+opPage.Total {
		t.Fatalf("admin 列表未覆盖全部作用域: total=%d owner=%d operator=%d", adminPage.Total, ownerPage.Total, opPage.Total)
	}
	// 列表过滤非法参数 → 400。
	w = f.do(t, "GET", "/v1/ai/advice?status=weird", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 status 过滤")
	w = f.do(t, "GET", "/v1/ai/advice?scope_type=weird", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法 scope_type 过滤")

	// 管理端知识接口需平台管理员。
	w = f.do(t, "GET", "/v1/admin/knowledge/entries", f.tokens["owner"], "", nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "owner 访问管理端知识列表")
	w = f.do(t, "POST", "/v1/admin/knowledge/entries", f.tokens["operator"], `{"category":"c","title":"t","content":"c"}`, nil)
	t20ExpectErr(t, w, http.StatusForbidden, "FORBIDDEN", "operator 创建知识条目")
}

func TestT20FeatureSwitches(t *testing.T) {
	e := t20DefaultEnv(t)
	f := e.f
	materialBody := t20AdviceBody("material", "material.copywriting", "merchant", f.merchantID)
	businessBody := t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)
	cityBody := t20AdviceBody("city", "city.recommendation", "city", f.cityID)
	knowledgeBody := t20AdviceBody("knowledge", "knowledge.summarize", "city", f.cityID)

	// 平台级关闭 ai.material → POST material 403 FEATURE_DISABLED(ai.material)，写 feature_flag.denied 审计；其他助手不受影响。
	e.setFlag(t, "platform", "", featureflag.AIMaterial, false)
	w := e.postAdvice(t, f.tokens["owner"], materialBody, "")
	details := t20ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "关闭 ai.material 后创建素材建议")
	if details["feature_key"] != featureflag.AIMaterial {
		t.Fatalf("feature_key=%v, want ai.material", details["feature_key"])
	}
	denied := f.findAudit(t, "action = ? AND actor_id = ? AND target_id = ?", "feature_flag.denied", f.ownerID, "POST /v1/ai/advice")
	dafter := t05DecodeAuditAfter(t, denied)
	if dafter["feature_key"] != featureflag.AIMaterial {
		t.Fatalf("feature_flag.denied after=%v", dafter)
	}
	st := e.status(t, f.tokens["owner"])
	if st.Assistants.Material || !st.Assistants.Business || !st.Assistants.City || st.Status != "ok" {
		t.Fatalf("部分开关关闭时状态异常: %+v", st)
	}
	w = e.postAdvice(t, f.tokens["owner"], businessBody, "")
	t09ExpectOK(t, w, http.StatusAccepted, "关闭 ai.material 不影响 ai.business")

	// 商户级覆盖关闭 ai.material（平台默认开启）：由服务层作用域开关拦截。
	e.deleteFlag(t, "platform", "", featureflag.AIMaterial)
	e.setFlag(t, "merchant", f.merchantID, featureflag.AIMaterial, false)
	w = e.postAdvice(t, f.tokens["owner"], materialBody, "")
	details = t20ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "商户级关闭 ai.material")
	if details["feature_key"] != featureflag.AIMaterial {
		t.Fatalf("商户级 feature_key=%v", details["feature_key"])
	}
	if st = e.status(t, f.tokens["owner"]); !st.Assistants.Material {
		t.Fatalf("平台状态不应受商户级覆盖影响: %+v", st.Assistants)
	}
	e.deleteFlag(t, "merchant", f.merchantID, featureflag.AIMaterial)

	// 城市级覆盖关闭 ai.city：operator 创建城市建议被服务层拦截；恢复后可用。
	e.setFlag(t, "city", f.cityID, featureflag.AICity, false)
	w = e.postAdvice(t, f.tokens["operator"], cityBody, "")
	details = t20ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "城市级关闭 ai.city")
	if details["feature_key"] != featureflag.AICity {
		t.Fatalf("城市级 feature_key=%v", details["feature_key"])
	}
	e.deleteFlag(t, "city", f.cityID, featureflag.AICity)

	// 三个助手开关全部关闭：POST 各助手均 403；状态 disabled；AI 列表接口 anyOf 拒绝（key=ai.material）；
	// 知识摘要不受助手开关控制仍可创建并生成。
	e.setFlag(t, "platform", "", featureflag.AIMaterial, false)
	e.setFlag(t, "platform", "", featureflag.AIBusiness, false)
	e.setFlag(t, "platform", "", featureflag.AICity, false)
	for _, tc := range []struct {
		label, token, body, wantKey string
	}{
		{"material", f.tokens["owner"], materialBody, featureflag.AIMaterial},
		{"business", f.tokens["owner"], businessBody, featureflag.AIBusiness},
		{"city", f.tokens["operator"], cityBody, featureflag.AICity},
	} {
		w = e.postAdvice(t, tc.token, tc.body, "")
		details = t20ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "全部关闭后 "+tc.label)
		if details["feature_key"] != tc.wantKey {
			t.Fatalf("%s feature_key=%v, want %s", tc.label, details["feature_key"], tc.wantKey)
		}
	}
	st = e.status(t, f.tokens["owner"])
	if st.Status != "disabled" || st.Assistants.Material || st.Assistants.Business || st.Assistants.City {
		t.Fatalf("全部助手关闭时状态=%+v", st)
	}
	if st.Reason == nil || *st.Reason != "assistants_disabled" {
		t.Fatalf("全部关闭 reason=%v", st.Reason)
	}
	w = f.do(t, "GET", "/v1/ai/advice", f.tokens["admin"], "", nil)
	details = t20ExpectErr(t, w, http.StatusForbidden, "FEATURE_DISABLED", "全部关闭后列表接口")
	if details["feature_key"] != featureflag.AIMaterial {
		t.Fatalf("列表 anyOf 拒绝 key=%v", details["feature_key"])
	}
	// 知识摘要（平台管理员）不受 ai.* 助手开关控制。
	acc := e.acceptAdvice(t, f.tokens["admin"], knowledgeBody, "")
	e.runOutbox(t)
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", acc.JobID); got != "succeeded" {
		t.Fatalf("全部助手关闭时知识摘要任务状态=%q, want succeeded", got)
	}
	adviceID := t09QueryStr(t, e.gdb, "SELECT COALESCE(advice_id,'') AS v FROM generation_job WHERE id = ?", acc.JobID)
	if adviceID == "" {
		t.Fatal("知识摘要未产出 ai_advice")
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM ai_advice WHERE id = ?", adviceID); got != "generated" {
		t.Fatalf("知识摘要 ai_advice.status=%q", got)
	}
}

func TestT20ValidationQuotaAndIdempotency(t *testing.T) {
	// 配额设为 3：便于验证每日配额。
	e := t20NewEnv(t, "mock", 3, nil)
	f := e.f

	// 参数校验。
	cases := []struct {
		label, body, wantField string
	}{
		{"非法 assistant", t20AdviceBody("unknown", "business.prep_forecast", "merchant", f.merchantID), "assistant_type"},
		{"非法 task", t20AdviceBody("business", "business.nope", "merchant", f.merchantID), "task_type"},
		{"task 与 assistant 前缀不匹配", t20AdviceBody("material", "business.prep_forecast", "merchant", f.merchantID), "task_type"},
		{"任务与作用域不匹配", t20AdviceBody("business", "business.prep_forecast", "city", f.cityID), "scope_type"},
		{"非法 scope_type", t20AdviceBody("business", "business.prep_forecast", "region", f.merchantID), "scope_type"},
		{"缺少 scope_id", `{"assistant_type":"business","task_type":"business.prep_forecast","scope_type":"merchant","scope_id":""}`, "scope_id"},
		{"缺少必填字段", `{"assistant_type":"business"}`, ""},
	}
	for _, tc := range cases {
		w := e.postAdvice(t, f.tokens["owner"], tc.body, "")
		details := t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", tc.label)
		if tc.wantField != "" {
			t09AssertField(t, details, tc.wantField, "", tc.label)
		}
	}
	// 作用域不存在 → 404（使用合法 ULID 形态避免其他校验）。
	w := e.postAdvice(t, f.tokens["owner"], t20AdviceBody("business", "business.prep_forecast", "merchant", "01TESTMISSINGMERCHANT0001"), "")
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在商户")
	w = e.postAdvice(t, f.tokens["operator"], t20AdviceBody("city", "city.recommendation", "city", "01TESTMISSINGCITY00000001"), "")
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在城市")
	w = e.postAdvice(t, f.tokens["admin"], t20AdviceBody("knowledge", "knowledge.summarize", "platform", "01TESTMISSINGPLATFORM0001"), "")
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "不存在平台")
	// 验收脚本使用未加前缀的短任务名（如 prep_forecast）且 assistant_type 可能不同：兼容放行。
	w = e.postAdvice(t, f.tokens["owner"], t20AdviceBody("material", "prep_forecast", "merchant", f.merchantID), "")
	t09ExpectOK(t, w, http.StatusAccepted, "短名任务兼容")
	e.runOutbox(t)
	// 配额为 3，目前已有 1 条（短名任务）：
	// 幂等键：同键同体重放返回同一 job_id 且不重复计数；同键异体返回 409。
	body := t20AdviceBody("business", "business.publish_timing", "merchant", f.merchantID)
	acc1 := e.acceptAdvice(t, f.tokens["owner"], body, "TEST_T20_IDEM_KEY")
	accReplay := e.acceptAdvice(t, f.tokens["owner"], body, "TEST_T20_IDEM_KEY")
	if acc1.JobID != accReplay.JobID {
		t.Fatalf("幂等重放 job_id=%s, want %s", accReplay.JobID, acc1.JobID)
	}
	w = e.postAdvice(t, f.tokens["owner"], t20AdviceBody("business", "business.trial_suggestion", "merchant", f.merchantID), "TEST_T20_IDEM_KEY")
	t20ExpectErr(t, w, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "同幂等键不同请求体")
	// 不同用户使用相同原始幂等键互不影响（作用域隔离）。
	accStaff := e.acceptAdvice(t, f.tokens["staff"], body, "TEST_T20_IDEM_KEY")
	if accStaff.JobID == acc1.JobID {
		t.Fatal("不同用户的同名幂等键不应复用任务")
	}
	// 此时该商户当日已有 3 条任务（短名 + idem + staff idem？注意幂等重放不新增，共 3 条），达到配额 3：
	// 第 4 条不同请求 → 429 RATE_LIMITED。
	w = e.postAdvice(t, f.tokens["owner"], t20AdviceBody("business", "business.trial_suggestion", "merchant", f.merchantID), "")
	t20ExpectErr(t, w, http.StatusTooManyRequests, "RATE_LIMITED", "超过每日配额")
	// 另一城市作用域仍有配额（配额按作用域计数）。
	w = e.postAdvice(t, f.tokens["operator"], t20AdviceBody("city", "city.content_plan", "city", f.cityID), "")
	t09ExpectOK(t, w, http.StatusAccepted, "其他作用域配额独立")
	e.runOutbox(t)
	// 生成后同一幂等键重放仍返回同一 job_id 与幂等中间件缓存的原始 202 响应。
	accAfter := e.acceptAdvice(t, f.tokens["owner"], body, "TEST_T20_IDEM_KEY")
	if accAfter.JobID != acc1.JobID || accAfter.Status != acc1.Status {
		t.Fatalf("终态幂等重放=%+v, want job=%s status=%s jobs=%v", accAfter, acc1.JobID, acc1.Status, t20QueryRows(t, e.gdb, "SELECT id,status,task_type,scope_id,retry_count,error_message FROM generation_job ORDER BY created_at"))
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", acc1.JobID); got != "succeeded" {
		t.Fatalf("幂等任务最终状态=%q, want succeeded", got)
	}
}

func TestT20ProviderFailureFallbackAndKnowledgeLifecycle(t *testing.T) {
	// 1) Provider 返回非法输出 → 重试 1 次后降级为模板化结果，任务状态 degraded，不丢失证据窗口。
	e := t20NewEnv(t, "broken", 100, &t20InvalidProvider{})
	f := e.f
	body := t20AdviceBody("business", "business.prep_forecast", "merchant", f.merchantID)
	jobID, adv := e.generateAdvice(t, f.tokens["owner"], body, "")
	if adv.Degraded == nil || !*adv.Degraded {
		t.Fatalf("非法输出应降级: %+v", adv)
	}
	if deg, _ := adv.ContentJSON["degraded"].(bool); !deg {
		t.Fatalf("output.degraded=%v", adv.ContentJSON["degraded"])
	}
	if notice, _ := adv.ContentJSON["notice"].(string); notice != ai.NoticeDegraded {
		t.Fatalf("notice=%q", notice)
	}
	if reason, _ := adv.ContentJSON["degraded_reason"].(string); reason != "invalid_output" {
		t.Fatalf("degraded_reason=%q, want invalid_output", reason)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT status AS v FROM generation_job WHERE id = ?", jobID); got != "degraded" {
		t.Fatalf("generation_job.status=%q, want degraded", got)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT retry_count AS v FROM generation_job WHERE id = ?", jobID); got != "1" {
		t.Fatalf("retry_count=%q, want 1", got)
	}
	if got := t09QueryStr(t, e.gdb, "SELECT COALESCE(model_ref,'') AS v FROM generation_job WHERE id = ?", jobID); got != "template" {
		t.Fatalf("降级回退 model_ref=%q, want template", got)
	}
	if adv.UncertaintyNote == nil || *adv.UncertaintyNote == "" || adv.SampleSize == nil {
		t.Fatalf("降级回退缺少证据/不确定性: %+v", adv)
	}
	if err := ai.ValidateOutput("business.prep_forecast", adv.ContentJSON); err != nil {
		t.Fatalf("降级模板输出未通过校验: %v", err)
	}

	// 2) 知识条目生命周期与公开可见性。
	// 非管理员不可访问管理接口（已由权限用例覆盖），管理员创建 → draft。
	createBody := `{"category":"ops_method","title":"夜间备货指南","content":"## 备货要点\n跨商户聚合经验。","tags":["备货","夜宵"]}`
	w := f.do(t, "POST", "/v1/admin/knowledge/entries", f.tokens["admin"], createBody, nil)
	t09ExpectOK(t, w, http.StatusCreated, "创建知识条目")
	entry := t09Decode[t20Knowledge](t, w, "创建知识条目")
	if entry.ID == "" || entry.Status != "draft" || entry.Version == nil || *entry.Version != 1 || entry.Tags == nil || len(*entry.Tags) != 2 {
		t.Fatalf("创建知识条目响应异常: %+v", entry)
	}
	if got := f.countAudit(t, "ai_knowledge.create", f.adminID); got != 1 {
		t.Fatalf("ai_knowledge.create audit=%d, want 1", got)
	}
	// 校验失败分支。
	w = f.do(t, "POST", "/v1/admin/knowledge/entries", f.tokens["admin"], `{"category":"","title":"t","content":"c"}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "知识缺分类")
	w = f.do(t, "POST", "/v1/admin/knowledge/entries", f.tokens["admin"], `{"category":"c","title":"t","content":"c","tags":[""]}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "知识空标签")

	// draft 不出现在公开列表；管理列表可按状态筛选。
	w = f.do(t, "GET", "/v1/knowledge/entries", f.tokens["customer"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开知识列表")
	pubPage := t09Decode[t20Page[t20Knowledge]](t, w, "公开知识列表")
	if pubPage.Total != 0 || len(pubPage.Items) != 0 {
		t.Fatalf("draft 不应公开: %+v", pubPage)
	}
	w = f.do(t, "GET", "/v1/admin/knowledge/entries?status=draft", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "管理端 draft 列表")
	adminList := t09Decode[t20Page[t20Knowledge]](t, w, "管理端 draft 列表")
	if adminList.Total != 1 || adminList.Items[0].ID != entry.ID {
		t.Fatalf("管理端 draft 列表异常: %+v", adminList)
	}
	w = f.do(t, "GET", "/v1/admin/knowledge/entries?status=bad", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "管理端非法状态筛选")

	// 状态机：draft 不能直接 publish；review approve → pending_review(in_review)；再 approve 幂等留在 in_review；
	// publish 仅 in_review 可执行，version+1，published_at 写入；archived 终态。
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/publish", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "draft 直接发布")
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/review", f.tokens["admin"], `{"resolution":"bad"}`, nil)
	t20ExpectErr(t, w, http.StatusBadRequest, "VALIDATION_FAILED", "非法审核 resolution")

	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/review", f.tokens["admin"], `{"resolution":"approve","note":"内容合规"}`, nil)
	t09ExpectOK(t, w, http.StatusOK, "审核通过进入 in_review")
	inReview := t09Decode[t20Knowledge](t, w, "审核通过")
	if inReview.Status != "in_review" || inReview.ReviewedBy == nil || *inReview.ReviewedBy != f.adminID {
		t.Fatalf("审核后条目异常: %+v", inReview)
	}
	if got := f.countAudit(t, "ai_knowledge.review", f.adminID); got != 1 {
		t.Fatalf("ai_knowledge.review audit=%d, want 1", got)
	}
	// in_review 仍不公开。
	w = f.do(t, "GET", "/v1/knowledge/entries", f.tokens["customer"], "", nil)
	pubPage = t09Decode[t20Page[t20Knowledge]](t, w, "公开知识列表")
	if pubPage.Total != 0 {
		t.Fatalf("in_review 不应公开: %+v", pubPage)
	}
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/publish", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "发布知识条目")
	published := t09Decode[t20Knowledge](t, w, "发布知识条目")
	if published.Status != "published" || published.Version == nil || *published.Version != 2 || published.PublishedAt == nil {
		t.Fatalf("发布后条目异常: %+v", published)
	}
	if got := f.countAudit(t, "ai_knowledge.publish", f.adminID); got != 1 {
		t.Fatalf("ai_knowledge.publish audit=%d, want 1", got)
	}
	// 公开列表（需登录）可见，支持分类筛选；另一分类过滤为空。
	w = f.do(t, "GET", "/v1/knowledge/entries?category=ops_method", f.tokens["customer"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开知识列表按分类")
	pubPage = t09Decode[t20Page[t20Knowledge]](t, w, "公开知识列表按分类")
	if pubPage.Total != 1 || pubPage.Items[0].ID != entry.ID || pubPage.Items[0].Status != "published" {
		t.Fatalf("公开列表异常: %+v", pubPage)
	}
	w = f.do(t, "GET", "/v1/knowledge/entries?category=unknown_category", f.tokens["customer"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "公开知识列表空分类")
	pubPage = t09Decode[t20Page[t20Knowledge]](t, w, "公开知识列表空分类")
	if pubPage.Total != 0 {
		t.Fatalf("分类过滤失效: %+v", pubPage)
	}
	// 已发布条目可 hide 归档，或直接 archive；归档后公开列表不可见，再次归档 409。
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/archive", f.tokens["admin"], "", nil)
	t09ExpectOK(t, w, http.StatusOK, "归档知识条目")
	archived := t09Decode[t20Knowledge](t, w, "归档知识条目")
	if archived.Status != "archived" {
		t.Fatalf("归档状态=%q", archived.Status)
	}
	if got := f.countAudit(t, "ai_knowledge.archive", f.adminID); got != 1 {
		t.Fatalf("ai_knowledge.archive audit=%d, want 1", got)
	}
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/archive", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "重复归档")
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/"+entry.ID+"/review", f.tokens["admin"], `{"resolution":"restore"}`, nil)
	t20ExpectErr(t, w, http.StatusConflict, "INVALID_STATE_TRANSITION", "归档后恢复")
	w = f.do(t, "GET", "/v1/knowledge/entries", f.tokens["customer"], "", nil)
	pubPage = t09Decode[t20Page[t20Knowledge]](t, w, "公开知识列表")
	if pubPage.Total != 0 {
		t.Fatalf("归档条目不应公开: %+v", pubPage)
	}
	// 不存在的知识条目操作 → 404。
	w = f.do(t, "POST", "/v1/admin/knowledge/entries/01TESTMISSINGKNOWLEDGE01/archive", f.tokens["admin"], "", nil)
	t20ExpectErr(t, w, http.StatusNotFound, "NOT_FOUND", "归档不存在知识条目")
}

// t20InvalidProvider 始终返回不含 evidence/uncertainty_note 的非法输出，用于验证校验失败重试与降级回退。
type t20InvalidProvider struct{}

func (p *t20InvalidProvider) Name() string { return "broken" }

func (p *t20InvalidProvider) Generate(ctx context.Context, req ai.GenerateRequest) (ai.GenerateResponse, error) {
	if err := ctx.Err(); err != nil {
		return ai.GenerateResponse{}, err
	}
	return ai.GenerateResponse{
		Output:   map[string]any{"text": "缺少证据窗口和不确定性说明的输出"},
		ModelRef: "broken:model",
	}, nil
}

var _ ai.Provider = (*t20InvalidProvider)(nil)
