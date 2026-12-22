// Package worker 实现 outbox 任务消费、支付超时释放与爽约关闭等后台任务（架构 §4.7、§6.2）。
package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
)

// BackoffDelay 返回第 attempt 次失败后的退避时长（指数退避，上限 5 分钟）。
func BackoffDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	base := 2 * time.Second
	const maxDelay = 5 * time.Minute
	if attempt > 20 {
		return maxDelay
	}
	d := base << (attempt - 1)
	if d > maxDelay {
		return maxDelay
	}
	return d
}

// Result 是单轮 outbox 处理的统计结果。
type Result struct {
	Claimed   int
	Succeeded int
	Retried   int
	Dead      int
}

// BillingSettler 是每日营业日账单结算能力（由 *billing.Service 实现）。
type BillingSettler interface {
	RunDailySettlement(ctx context.Context) (billing.SettlementResult, error)
}

// DistributionPublisher 是渠道分发发布能力（由 *channel.Service 实现，T18）。
type DistributionPublisher interface {
	ProcessPublishTask(ctx context.Context, payload map[string]any) error
	HandlePublishDead(ctx context.Context, payload map[string]any, errMsg string, attempts int) error
}

// AIGenerator 是 AI 建议异步生成能力（由 *ai.Service 实现）。
type AIGenerator interface {
	ProcessGenerationJob(ctx context.Context, jobID string) error
}

// Runner 是后台任务执行器。
type Runner struct {
	gdb      *gorm.DB
	repo     *payment.Repo
	svc      *payment.Service
	billing  BillingSettler
	channel  DistributionPublisher
	aiGen    AIGenerator
	clk      clock.Clock
	workerID string
	logger   *slog.Logger
	// StaleAfter 是 running 状态租约超时时间（默认 5 分钟）。
	StaleAfter time.Duration
}

// NewRunner 构造后台任务执行器。
func NewRunner(gdb *gorm.DB, repo *payment.Repo, svc *payment.Service, clk clock.Clock, workerID string, logger *slog.Logger) *Runner {
	if clk == nil {
		clk = clock.System{}
	}
	if strings.TrimSpace(workerID) == "" {
		workerID = "worker"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		gdb:        gdb,
		repo:       repo,
		svc:        svc,
		clk:        clk,
		workerID:   workerID,
		logger:     logger,
		StaleAfter: 5 * time.Minute,
	}
}

// SetBillingSettler 注册每日营业日账单结算器（可选；由组合根注入 T15 计费服务）。
func (r *Runner) SetBillingSettler(s BillingSettler) { r.billing = s }

// SetDistributionPublisher 注册渠道分发发布器（可选；由组合根注入 T18 渠道服务）。
func (r *Runner) SetDistributionPublisher(p DistributionPublisher) { r.channel = p }

// SetAIGenerator 注册 AI 建议生成器（可选；由组合根注入 T20 AI 服务）。
func (r *Runner) SetAIGenerator(g AIGenerator) { r.aiGen = g }

func (r *Runner) now() time.Time { return r.clk.Now().UTC() }

// RunBillingSettlement 执行一轮每日账单结算扫描（服务内部按城市时区 00:10 门限与唯一键幂等）。
func (r *Runner) RunBillingSettlement(ctx context.Context) (billing.SettlementResult, error) {
	if r.billing == nil {
		return billing.SettlementResult{}, nil
	}
	return r.billing.RunDailySettlement(ctx)
}

// RequeueStaleRunning 回收租约超时的 running 任务（进程崩溃恢复）。
func (r *Runner) RequeueStaleRunning(ctx context.Context) error {
	now := r.now()
	stale := now.Add(-r.StaleAfter)
	if err := r.repo.RequeueStaleRunningOutbox(ctx, stale, now); err != nil {
		return err
	}
	return nil
}

// ProcessOutboxOnce 认领并执行一批到期的 outbox 任务，失败按指数退避重试，达到 max_attempts 进入死信。
func (r *Runner) ProcessOutboxOnce(ctx context.Context, limit int) (Result, error) {
	var res Result
	now := r.now()
	var tasks []payment.OutboxTask
	err := db.WithTx(ctx, r.gdb, func(tx *gorm.DB) error {
		txCtx := db.TxContext(ctx, tx)
		rows, err := r.repo.ClaimDueOutboxTasks(txCtx, now, r.workerID, limit)
		if err != nil {
			return err
		}
		tasks = rows
		return nil
	})
	if err != nil {
		return res, err
	}
	res.Claimed = len(tasks)
	for _, task := range tasks {
		execErr := r.executeTask(ctx, task)
		doneAt := r.now()
		if execErr == nil {
			if err := r.repo.UpdateOutboxTaskFields(ctx, task.ID, map[string]any{
				"status":     payment.OutboxStatusSucceeded,
				"locked_by":  nil,
				"locked_at":  nil,
				"last_error": nil,
				"updated_at": doneAt,
			}); err != nil {
				return res, err
			}
			res.Succeeded++
			continue
		}
		attempts := task.Attempts + 1
		maxAttempts := task.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = 5
		}
		errMsg := truncateErr(execErr.Error(), 512)
		if attempts >= maxAttempts {
			if err := r.repo.UpdateOutboxTaskFields(ctx, task.ID, map[string]any{
				"status":      payment.OutboxStatusDead,
				"attempts":    attempts,
				"last_error":  errMsg,
				"next_run_at": nil,
				"locked_by":   nil,
				"locked_at":   nil,
				"updated_at":  doneAt,
			}); err != nil {
				return res, err
			}
			res.Dead++
			r.logger.Warn("outbox_task_dead",
				slog.String("task_id", task.ID),
				slog.String("task_type", task.TaskType),
				slog.Int("attempts", attempts),
				slog.String("error", errMsg),
			)
			if task.TaskType == payment.TaskRefundExecute {
				refundID := refundIDFromTask(task)
				if refundID != "" {
					if derr := r.svc.HandleRefundExecutionDead(ctx, refundID, errMsg); derr != nil {
						r.logger.Error("refund_dead_handle_failed", slog.String("refund_id", refundID), slog.String("error", derr.Error()))
					}
				}
			}
			if task.TaskType == "distribution_publish" && r.channel != nil {
				payload := distributionPayload(task)
				if derr := r.channel.HandlePublishDead(ctx, payload, errMsg, attempts); derr != nil {
					r.logger.Error("distribution_dead_handle_failed", slog.String("task_id", task.AggregateID), slog.String("error", derr.Error()))
				}
			}
			continue
		}
		next := doneAt.Add(BackoffDelay(attempts))
		if err := r.repo.UpdateOutboxTaskFields(ctx, task.ID, map[string]any{
			"status":      payment.OutboxStatusPending,
			"attempts":    attempts,
			"last_error":  errMsg,
			"next_run_at": next,
			"locked_by":   nil,
			"locked_at":   nil,
			"updated_at":  doneAt,
		}); err != nil {
			return res, err
		}
		res.Retried++
		r.logger.Warn("outbox_task_retry",
			slog.String("task_id", task.ID),
			slog.String("task_type", task.TaskType),
			slog.Int("attempts", attempts),
			slog.Time("next_run_at", next),
		)
	}
	return res, nil
}

func (r *Runner) executeTask(ctx context.Context, task payment.OutboxTask) error {
	payload := map[string]any{}
	if task.PayloadJSON != nil && strings.TrimSpace(*task.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(*task.PayloadJSON), &payload); err != nil {
			if task.TaskType == payment.TaskRefundExecute {
				payload = map[string]any{}
			} else if task.TaskType == "notify_session_cancelled" || task.TaskType == "notify_session_changed" {
				return nil
			} else {
				return fmt.Errorf("invalid task payload: %w", err)
			}
		}
	}
	switch task.TaskType {
	case payment.TaskMockPaymentCallback:
		return r.svc.ProcessMockPaymentForTask(ctx, payload)
	case payment.TaskRefundExecute:
		refundID := strings.TrimSpace(stringFromPayload(payload["refund_id"]))
		if refundID == "" {
			refundID = task.AggregateID
		}
		return r.svc.ExecuteRefund(ctx, refundID)
	case "ai.generate":
		if r.aiGen == nil {
			return fmt.Errorf("ai generator not configured")
		}
		jobID := strings.TrimSpace(stringFromPayload(payload["job_id"]))
		if jobID == "" {
			jobID = task.AggregateID
		}
		if jobID == "" {
			return fmt.Errorf("ai.generate missing job_id")
		}
		return r.aiGen.ProcessGenerationJob(ctx, jobID)
	case "notify_session_cancelled", "notify_session_changed":
		// 通知类任务由后续通知模块实现；T10 仅消费且视为成功（幂等）。
		return nil
	case "distribution_publish":
		if r.channel == nil {
			return fmt.Errorf("distribution publisher not configured")
		}
		return r.channel.ProcessPublishTask(ctx, payload)
	default:
		return fmt.Errorf("unsupported outbox task type: %s", task.TaskType)
	}
}

func distributionPayload(task payment.OutboxTask) map[string]any {
	payload := map[string]any{}
	if task.PayloadJSON != nil && strings.TrimSpace(*task.PayloadJSON) != "" {
		if err := json.Unmarshal([]byte(*task.PayloadJSON), &payload); err != nil {
			payload = map[string]any{}
		}
	}
	if strings.TrimSpace(stringFromPayload(payload["task_id"])) == "" && task.AggregateID != "" {
		payload["task_id"] = task.AggregateID
	}
	return payload
}

func refundIDFromTask(task payment.OutboxTask) string {
	if task.PayloadJSON != nil && strings.TrimSpace(*task.PayloadJSON) != "" {
		payload := map[string]any{}
		if err := json.Unmarshal([]byte(*task.PayloadJSON), &payload); err == nil {
			if id := strings.TrimSpace(stringFromPayload(payload["refund_id"])); id != "" {
				return id
			}
		}
	}
	return task.AggregateID
}

func stringFromPayload(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func truncateErr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// RunOutboxCycle 执行一轮 outbox 消费。
func (r *Runner) RunOutboxCycle(ctx context.Context) (Result, error) {
	_ = r.RequeueStaleRunning(ctx)
	return r.ProcessOutboxOnce(ctx, 20)
}

// ExpireDueBookings 扫描并释放所有已到支付截止时间的 pending_payment 订单。
func (r *Runner) ExpireDueBookings(ctx context.Context) (int, error) {
	return r.svc.ExpireDueBookings(ctx)
}

// MarkNoShows 将已结束场次仍未核销的有效订单标记为爽约。
func (r *Runner) MarkNoShows(ctx context.Context) (int64, error) {
	return r.svc.MarkNoShows(ctx)
}

// RunScheduled 执行一轮定时扫描（支付超时释放 + 爽约关闭）。
func (r *Runner) RunScheduled(ctx context.Context) (expired int, noShow int64, err error) {
	expired, err = r.ExpireDueBookings(ctx)
	if err != nil {
		return expired, 0, err
	}
	noShow, err = r.MarkNoShows(ctx)
	if err != nil {
		return expired, 0, err
	}
	return expired, noShow, nil
}
