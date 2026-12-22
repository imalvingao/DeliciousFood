package ai

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// Repo 封装 AI 域的数据库访问；事务内调用时自动复用 ctx 中的事务连接。
type Repo struct {
	db *gorm.DB
}

// NewRepo 构造仓储。
func NewRepo(gdb *gorm.DB) *Repo { return &Repo{db: gdb} }

func (r *Repo) conn(ctx context.Context) *gorm.DB { return db.Conn(ctx, r.db) }

func jsonArg(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return string(b)
}

func nullableStr(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// ---- generation_job ----

const jobCols = "id, advice_id, scope_type, scope_id, assistant_type, task_type, input_refs_json, constraints_json, input_hash, " +
	"status, provider, model_ref, prompt_version, tokens_in, tokens_out, cost_fen, error_message, retry_count, " +
	"idempotency_key, requested_by, created_at, updated_at, started_at, finished_at"

// CreateGenerationJob 插入生成任务。
func (r *Repo) CreateGenerationJob(ctx context.Context, j *GenerationJobRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO generation_job (id, advice_id, scope_type, scope_id, assistant_type, task_type, input_refs_json, constraints_json, input_hash, "+
			"status, provider, model_ref, prompt_version, tokens_in, tokens_out, cost_fen, error_message, retry_count, "+
			"idempotency_key, requested_by, created_at, updated_at, started_at, finished_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		j.ID, j.AdviceID, j.ScopeType, j.ScopeID, j.AssistantType, j.TaskType, jsonArg(j.InputRefsJSON), jsonArg(j.ConstraintsJSON), j.InputHash,
		j.Status, j.Provider, j.ModelRef, j.PromptVersion, j.TokensIn, j.TokensOut, j.CostFen, j.ErrorMessage, j.RetryCount,
		j.IdempotencyKey, j.RequestedBy, j.CreatedAt, j.UpdatedAt, j.StartedAt, j.FinishedAt,
	).Error
}

// GetGenerationJob 按 ID 查询生成任务（不存在返回 nil, nil）。
func (r *Repo) GetGenerationJob(ctx context.Context, id string) (*GenerationJobRow, error) {
	var rows []GenerationJobRow
	if err := r.conn(ctx).Raw("SELECT "+jobCols+" FROM generation_job WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetGenerationJobByIdempotencyKey 按幂等键查询生成任务（不存在返回 nil, nil）。
func (r *Repo) GetGenerationJobByIdempotencyKey(ctx context.Context, key string) (*GenerationJobRow, error) {
	var rows []GenerationJobRow
	if err := r.conn(ctx).Raw("SELECT "+jobCols+" FROM generation_job WHERE idempotency_key = ?", key).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// MarkGenerationJobRunning 将任务置为 running（仅从 queued/running 迁移）。
func (r *Repo) MarkGenerationJobRunning(ctx context.Context, id string, startedAt, updatedAt time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE generation_job SET status = ?, started_at = COALESCE(started_at, ?), updated_at = ? WHERE id = ? AND status IN (?, ?)",
		JobStatusRunning, startedAt, updatedAt, id, JobStatusQueued, JobStatusRunning,
	).Error
}

// UpdateGenerationJobProgress 更新任务重试次数（生成过程中）。
func (r *Repo) UpdateGenerationJobRetry(ctx context.Context, id string, retryCount int, updatedAt time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE generation_job SET retry_count = ?, updated_at = ? WHERE id = ?",
		retryCount, updatedAt, id,
	).Error
}

// FinishGenerationJob 写入任务终态与用量信息。
func (r *Repo) FinishGenerationJob(ctx context.Context, j *GenerationJobRow) error {
	return r.conn(ctx).Exec(
		"UPDATE generation_job SET status = ?, advice_id = ?, provider = ?, model_ref = ?, tokens_in = ?, tokens_out = ?, cost_fen = ?, "+
			"error_message = ?, retry_count = ?, finished_at = ?, updated_at = ? WHERE id = ?",
		j.Status, j.AdviceID, j.Provider, j.ModelRef, j.TokensIn, j.TokensOut, j.CostFen,
		j.ErrorMessage, j.RetryCount, j.FinishedAt, j.UpdatedAt, j.ID,
	).Error
}

// CountJobsInWindow 统计指定作用域在 [from, to) 内创建的生成任务数（每日配额）。
func (r *Repo) CountJobsInWindow(ctx context.Context, scopeType, scopeID string, from, to time.Time) (int64, error) {
	var count int64
	err := r.conn(ctx).Raw(
		"SELECT COUNT(*) FROM generation_job WHERE scope_type = ? AND scope_id = ? AND created_at >= ? AND created_at < ?",
		scopeType, scopeID, from, to,
	).Scan(&count).Error
	return count, err
}

// InsertOutboxTask 在事务内写入 ai.generate outbox 任务。
func (r *Repo) InsertOutboxTask(ctx context.Context, id, taskType, aggregateType, aggregateID string, payloadJSON []byte, idempotencyKey string, maxAttempts int, now time.Time) error {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	return r.conn(ctx).Exec(
		"INSERT INTO outbox_task (id, task_type, aggregate_type, aggregate_id, payload_json, idempotency_key, status, attempts, max_attempts, next_run_at, created_at, updated_at) "+
			"VALUES (?, ?, ?, ?, ?, ?, 'pending', 0, ?, ?, ?, ?)",
		id, taskType, aggregateType, aggregateID, jsonArg(payloadJSON), idempotencyKey, maxAttempts, now, now, now,
	).Error
}

// ---- ai_advice ----

const adviceCols = "id, scope_type, scope_id, assistant_type, task_type, input_refs_json, output_json, evidence_window_json, " +
	"provider, model_ref, status, approved_by, approved_at, reject_reason, feedback_json, generation_job_id, created_at, updated_at"

// CreateAdvice 插入 AI 建议。
func (r *Repo) CreateAdvice(ctx context.Context, a *AdviceRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO ai_advice ("+adviceCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		a.ID, a.ScopeType, a.ScopeID, a.AssistantType, a.TaskType, jsonArg(a.InputRefsJSON), jsonArg(a.OutputJSON), jsonArg(a.EvidenceWindowJSON),
		a.Provider, a.ModelRef, a.Status, a.ApprovedBy, a.ApprovedAt, a.RejectReason, jsonArg(a.FeedbackJSON), a.GenerationJobID, a.CreatedAt, a.UpdatedAt,
	).Error
}

// GetAdvice 按 ID 查询建议（不存在返回 nil, nil）。
func (r *Repo) GetAdvice(ctx context.Context, id string) (*AdviceRow, error) {
	var rows []AdviceRow
	if err := r.conn(ctx).Raw("SELECT "+adviceCols+" FROM ai_advice WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// GetAdviceByJobID 查询某生成任务产出的建议（不存在返回 nil, nil）。
func (r *Repo) GetAdviceByJobID(ctx context.Context, jobID string) (*AdviceRow, error) {
	var rows []AdviceRow
	if err := r.conn(ctx).Raw("SELECT "+adviceCols+" FROM ai_advice WHERE generation_job_id = ? ORDER BY created_at ASC, id ASC LIMIT 1", jobID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// ApproveAdvice 将建议从 generated 迁移至 approved。
func (r *Repo) ApproveAdvice(ctx context.Context, id, approvedBy string, approvedAt, updatedAt time.Time) (int64, error) {
	res := r.conn(ctx).Exec(
		"UPDATE ai_advice SET status = ?, approved_by = ?, approved_at = ?, updated_at = ? WHERE id = ? AND status = ?",
		AdviceStatusApproved, approvedBy, approvedAt, updatedAt, id, AdviceStatusGenerated,
	)
	return res.RowsAffected, res.Error
}

// RejectAdvice 将建议从 generated 迁移至 rejected。
func (r *Repo) RejectAdvice(ctx context.Context, id, reason string, updatedAt time.Time) (int64, error) {
	res := r.conn(ctx).Exec(
		"UPDATE ai_advice SET status = ?, reject_reason = ?, updated_at = ? WHERE id = ? AND status = ?",
		AdviceStatusRejected, reason, updatedAt, id, AdviceStatusGenerated,
	)
	return res.RowsAffected, res.Error
}

// UpdateAdviceFeedback 写入人工反馈。
func (r *Repo) UpdateAdviceFeedback(ctx context.Context, id string, feedbackJSON []byte, updatedAt time.Time) error {
	return r.conn(ctx).Exec(
		"UPDATE ai_advice SET feedback_json = ?, updated_at = ? WHERE id = ?",
		jsonArg(feedbackJSON), updatedAt, id,
	).Error
}

// AdviceFilter 是建议列表查询条件。
type AdviceFilter struct {
	ScopeType     string
	ScopeID       string
	AssistantType string
	Statuses      []string
	// Access 为空且 AllAccess 为 false 时表示无权访问任何范围（返回空页）；AllAccess 为 true 表示平台管理员。
	AllAccess bool
	// ExcludeKnowledge 为非平台管理员列表排除 knowledge 助手建议（知识摘要仅平台管理员可见）。
	ExcludeKnowledge bool
	Access           []ScopeRef
	Offset           int
	Limit            int
}

// ListAdvice 分页查询建议（按创建时间倒序）。
func (r *Repo) ListAdvice(ctx context.Context, f AdviceFilter) ([]AdviceRow, int64, error) {
	if !f.AllAccess && len(f.Access) == 0 {
		return []AdviceRow{}, 0, nil
	}
	conds := []string{"1 = 1"}
	args := []any{}
	if f.ScopeType != "" {
		conds = append(conds, "scope_type = ?")
		args = append(args, f.ScopeType)
	}
	if f.ScopeID != "" {
		conds = append(conds, "scope_id = ?")
		args = append(args, f.ScopeID)
	}
	if f.AssistantType != "" {
		conds = append(conds, "assistant_type = ?")
		args = append(args, f.AssistantType)
	}
	if f.ExcludeKnowledge {
		conds = append(conds, "assistant_type <> ?")
		args = append(args, AssistantKnowledge)
	}
	if len(f.Statuses) > 0 {
		ph := make([]string, len(f.Statuses))
		for i, s := range f.Statuses {
			ph[i] = "?"
			args = append(args, s)
		}
		conds = append(conds, "status IN ("+strings.Join(ph, ",")+")")
	}
	if !f.AllAccess {
		orParts := []string{}
		for _, a := range f.Access {
			orParts = append(orParts, "(scope_type = ? AND scope_id = ?)")
			args = append(args, a.Type, a.ID)
		}
		conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
	}
	where := strings.Join(conds, " AND ")
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM ai_advice WHERE "+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	q := "SELECT " + adviceCols + " FROM ai_advice WHERE " + where + " ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"
	qArgs := append(append([]any{}, args...), limit, f.Offset)
	var rows []AdviceRow
	if err := r.conn(ctx).Raw(q, qArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- knowledge_entry ----

const knowledgeCols = "id, platform_id, source_advice_id, category, title, content_md, tags_json, evidence_json, " +
	"status, reviewed_by, reviewed_at, published_at, version, created_by, created_at, updated_at"

// CreateKnowledge 插入知识条目。
func (r *Repo) CreateKnowledge(ctx context.Context, k *KnowledgeEntryRow) error {
	return r.conn(ctx).Exec(
		"INSERT INTO knowledge_entry ("+knowledgeCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		k.ID, k.PlatformID, k.SourceAdviceID, k.Category, k.Title, k.ContentMD, jsonArg(k.TagsJSON), jsonArg(k.EvidenceJSON),
		k.Status, k.ReviewedBy, k.ReviewedAt, k.PublishedAt, k.Version, k.CreatedBy, k.CreatedAt, k.UpdatedAt,
	).Error
}

// GetKnowledge 按 ID 查询知识条目（不存在返回 nil, nil）。
func (r *Repo) GetKnowledge(ctx context.Context, id string) (*KnowledgeEntryRow, error) {
	var rows []KnowledgeEntryRow
	if err := r.conn(ctx).Raw("SELECT "+knowledgeCols+" FROM knowledge_entry WHERE id = ?", id).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// UpdateKnowledge 更新知识条目全部可变字段。
func (r *Repo) UpdateKnowledge(ctx context.Context, k *KnowledgeEntryRow) error {
	return r.conn(ctx).Exec(
		"UPDATE knowledge_entry SET category = ?, title = ?, content_md = ?, tags_json = ?, evidence_json = ?, status = ?, "+
			"reviewed_by = ?, reviewed_at = ?, published_at = ?, version = ?, updated_at = ? WHERE id = ?",
		k.Category, k.Title, k.ContentMD, jsonArg(k.TagsJSON), jsonArg(k.EvidenceJSON), k.Status,
		k.ReviewedBy, k.ReviewedAt, k.PublishedAt, k.Version, k.UpdatedAt, k.ID,
	).Error
}

// ListKnowledge 分页查询知识条目。
func (r *Repo) ListKnowledge(ctx context.Context, statuses []string, category string, offset, limit int) ([]KnowledgeEntryRow, int64, error) {
	conds := []string{"1 = 1"}
	args := []any{}
	if len(statuses) > 0 {
		ph := make([]string, len(statuses))
		for i, s := range statuses {
			ph[i] = "?"
			args = append(args, s)
		}
		conds = append(conds, "status IN ("+strings.Join(ph, ",")+")")
	}
	if strings.TrimSpace(category) != "" {
		conds = append(conds, "category = ?")
		args = append(args, strings.TrimSpace(category))
	}
	where := strings.Join(conds, " AND ")
	var total int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM knowledge_entry WHERE "+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 20
	}
	q := "SELECT " + knowledgeCols + " FROM knowledge_entry WHERE " + where +
		" ORDER BY COALESCE(published_at, created_at) DESC, id DESC LIMIT ? OFFSET ?"
	qArgs := append(append([]any{}, args...), limit, offset)
	var rows []KnowledgeEntryRow
	if err := r.conn(ctx).Raw(q, qArgs...).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ---- 作用域与只读经营数据（为证据窗口采集真实数据；绝不写入业务表） ----

// MerchantScope 返回商户所属城市与平台。
func (r *Repo) MerchantScope(ctx context.Context, merchantID string) (cityID, platformID string, found bool, err error) {
	rows, err := r.conn(ctx).Raw("SELECT city_id, platform_id FROM merchant WHERE id = ?", merchantID).Rows()
	if err != nil {
		return "", "", false, err
	}
	defer rows.Close()
	if rows.Next() {
		if err := rows.Scan(&cityID, &platformID); err != nil {
			return "", "", false, err
		}
		return cityID, platformID, true, rows.Err()
	}
	return "", "", false, rows.Err()
}

// CityPlatform 返回城市所属平台。
func (r *Repo) CityPlatform(ctx context.Context, cityID string) (platformID string, found bool, err error) {
	rows, err := r.conn(ctx).Raw("SELECT platform_id FROM city WHERE id = ?", cityID).Rows()
	if err != nil {
		return "", false, err
	}
	defer rows.Close()
	if rows.Next() {
		if err := rows.Scan(&platformID); err != nil {
			return "", false, err
		}
		return platformID, true, rows.Err()
	}
	return "", false, rows.Err()
}

// PlatformExists 判断平台是否存在。
func (r *Repo) PlatformExists(ctx context.Context, platformID string) (bool, error) {
	var count int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM platform WHERE id = ?", platformID).Scan(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// FirstPlatformID 返回首个平台 ID（知识条目创建时归属平台）。
func (r *Repo) FirstPlatformID(ctx context.Context) (string, error) {
	var ids []string
	if err := r.conn(ctx).Raw("SELECT id FROM platform ORDER BY created_at ASC, id ASC LIMIT 1").Scan(&ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// DishBriefRow 是商户在售菜品只读投影。
type DishBriefRow struct {
	DishID   string `gorm:"column:dish_id"`
	Name     string `gorm:"column:name"`
	Category string `gorm:"column:category"`
}

// ActiveDishCount 统计商户在售菜品数。
func (r *Repo) ActiveDishCount(ctx context.Context, merchantID string) (int64, error) {
	var count int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM dish WHERE merchant_id = ? AND status = 'active'", merchantID).Scan(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// PublishedSessionCount 统计商户已发布场次数。
func (r *Repo) PublishedSessionCount(ctx context.Context, merchantID string) (int64, error) {
	var count int64
	if err := r.conn(ctx).Raw("SELECT COUNT(*) FROM business_session WHERE merchant_id = ? AND status = 'published'", merchantID).Scan(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// ActiveDishes 查询商户在售菜品（最多 50 个）。
func (r *Repo) ActiveDishes(ctx context.Context, merchantID string) ([]DishBriefRow, error) {
	var rows []DishBriefRow
	err := r.conn(ctx).Raw(
		"SELECT id AS dish_id, name, COALESCE(category, '') AS category FROM dish WHERE merchant_id = ? AND status = 'active' ORDER BY id ASC LIMIT 50",
		merchantID,
	).Scan(&rows).Error
	return rows, err
}

// DishSalesRow 是窗口内菜品销量聚合。
type DishSalesRow struct {
	DishID string `gorm:"column:dish_id"`
	Qty    int    `gorm:"column:qty"`
}

// MerchantBookingsInWindow 统计商户在 [from, to) 内创建的订单数。
func (r *Repo) MerchantBookingsInWindow(ctx context.Context, merchantID string, from, to time.Time) (int64, error) {
	var count int64
	err := r.conn(ctx).Raw(
		"SELECT COUNT(*) FROM booking WHERE merchant_id = ? AND created_at >= ? AND created_at < ?",
		merchantID, from, to,
	).Scan(&count).Error
	return count, err
}

// MerchantDishSalesInWindow 统计商户窗口内各菜品销量（按菜品汇总）。
func (r *Repo) MerchantDishSalesInWindow(ctx context.Context, merchantID string, from, to time.Time) ([]DishSalesRow, error) {
	var rows []DishSalesRow
	err := r.conn(ctx).Raw(
		"SELECT bi.dish_id AS dish_id, SUM(bi.qty) AS qty FROM booking b JOIN booking_item bi ON bi.booking_id = b.id "+
			"WHERE b.merchant_id = ? AND b.created_at >= ? AND b.created_at < ? GROUP BY bi.dish_id ORDER BY qty DESC, bi.dish_id ASC LIMIT 100",
		merchantID, from, to,
	).Scan(&rows).Error
	return rows, err
}

// MerchantPeakHour 返回商户窗口内下单量最高的本地小时（UTC+8），无数据返回 0, false。
func (r *Repo) MerchantPeakHour(ctx context.Context, merchantID string, from, to time.Time) (int, bool, error) {
	var rows []struct {
		H int `gorm:"column:h"`
		C int `gorm:"column:c"`
	}
	err := r.conn(ctx).Raw(
		"SELECT HOUR(DATE_ADD(created_at, INTERVAL 8 HOUR)) AS h, COUNT(*) AS c FROM booking "+
			"WHERE merchant_id = ? AND created_at >= ? AND created_at < ? GROUP BY h ORDER BY c DESC, h ASC LIMIT 1",
		merchantID, from, to,
	).Scan(&rows).Error
	if err != nil {
		return 0, false, err
	}
	if len(rows) == 0 {
		return 0, false, nil
	}
	return rows[0].H, true, nil
}

// CityActiveMerchants 统计城市内 active 商户数。
func (r *Repo) CityActiveMerchants(ctx context.Context, cityID string) (int64, error) {
	var count int64
	err := r.conn(ctx).Raw("SELECT COUNT(*) FROM merchant WHERE city_id = ? AND status = 'active'", cityID).Scan(&count).Error
	return count, err
}

// CityBookingsInWindow 统计城市在窗口内创建的订单数。
func (r *Repo) CityBookingsInWindow(ctx context.Context, cityID string, from, to time.Time) (int64, error) {
	var count int64
	err := r.conn(ctx).Raw(
		"SELECT COUNT(*) FROM booking WHERE city_id = ? AND created_at >= ? AND created_at < ?",
		cityID, from, to,
	).Scan(&count).Error
	return count, err
}

// KnowledgeAggregates 是跨商户聚合脱敏统计数据。
type KnowledgeAggregates struct {
	MerchantsTotal      int64
	MerchantsWithOrders int64
	OrdersTotal         int64
	TopCategories       []string
}

// KnowledgeAggregatesInWindow 按城市或平台口径统计跨商户聚合指标（仅聚合计数，无单店明细）。
// 有效订单口径：status IN ('paid','confirmed','redeemed','closed_no_show')。
func (r *Repo) KnowledgeAggregatesInWindow(ctx context.Context, scopeType, scopeID string, from, to time.Time) (KnowledgeAggregates, error) {
	var agg KnowledgeAggregates
	scopeCol := "city_id"
	if scopeType == ScopePlatform {
		scopeCol = "platform_id"
	}
	if err := r.conn(ctx).Raw(
		"SELECT COUNT(*) FROM merchant m WHERE m."+scopeCol+" = ? AND m.status = 'active'", scopeID,
	).Scan(&agg.MerchantsTotal).Error; err != nil {
		return agg, err
	}
	err := r.conn(ctx).Raw(
		"SELECT COUNT(DISTINCT b.merchant_id) AS merchants_with_orders, COUNT(*) AS orders_total "+
			"FROM booking b JOIN merchant m ON m.id = b.merchant_id "+
			"WHERE m."+scopeCol+" = ? AND b.created_at >= ? AND b.created_at < ? "+
			"AND b.status IN ('paid','confirmed','redeemed','closed_no_show')",
		scopeID, from, to,
	).Scan(&agg).Error
	if err != nil {
		return agg, err
	}
	var cats []struct {
		Category string `gorm:"column:category"`
	}
	if err := r.conn(ctx).Raw(
		"SELECT m.category AS category, COUNT(*) AS c FROM booking b JOIN merchant m ON m.id = b.merchant_id "+
			"WHERE m."+scopeCol+" = ? AND b.created_at >= ? AND b.created_at < ? "+
			"AND b.status IN ('paid','confirmed','redeemed','closed_no_show') "+
			"AND m.category IS NOT NULL AND m.category <> '' GROUP BY m.category ORDER BY c DESC, m.category ASC LIMIT 5",
		scopeID, from, to,
	).Scan(&cats).Error; err != nil {
		return agg, err
	}
	for _, c := range cats {
		agg.TopCategories = append(agg.TopCategories, c.Category)
	}
	return agg, nil
}
