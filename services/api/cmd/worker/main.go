// Command worker 是后台任务进程入口：消费 outbox_task（mock 支付回调、退款执行）、
// 扫描支付超时释放与场次爽约关闭（架构 §6.2、§8.1）。
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/ai"
	"github.com/imalvingao/DeliciousFood/services/api/internal/billing"
	"github.com/imalvingao/DeliciousFood/services/api/internal/channel"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/clock"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/obs"
	"github.com/imalvingao/DeliciousFood/services/api/internal/trade"
	"github.com/imalvingao/DeliciousFood/services/api/internal/worker"
)

// defaultPollInterval 是 outbox 轮询周期；可通过 WORKER_POLL_INTERVAL 覆盖（Go duration 字符串）。
const defaultPollInterval = 5 * time.Second

// defaultScheduledInterval 是超时释放/爽约扫描周期（10s）。
const defaultScheduledInterval = 10 * time.Second

// defaultBillingInterval 是每日账单结算扫描周期（1min）；实际按城市本地 00:10 门限执行。
const defaultBillingInterval = time.Minute

func main() {
	if err := run(); err != nil {
		slog.Error("worker_exit", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := obs.NewLogger(os.Stdout, os.Getenv("LOG_LEVEL"))
	slog.SetDefault(logger)

	if cfg.DatabaseURL == "" {
		return fmt.Errorf("worker: DATABASE_URL 必填")
	}
	interval := defaultPollInterval
	if raw := os.Getenv("WORKER_POLL_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return fmt.Errorf("worker: WORKER_POLL_INTERVAL 非法: %q", raw)
		}
		interval = d
	}

	dbOpts := db.DefaultOptions()
	dbOpts.Logger = logger
	gdb, err := db.Open(cfg.DatabaseURL, dbOpts)
	if err != nil {
		return err
	}
	if sqlDB, err := gdb.DB(); err == nil {
		defer func() { _ = sqlDB.Close() }()
	}

	clk := clock.System{}
	tradeRepo := trade.NewRepo(gdb)
	tradeSvc := trade.NewService(tradeRepo, gdb, clk)
	paymentRepo := payment.NewRepo(gdb)
	paymentSvc := payment.NewService(paymentRepo, tradeRepo, tradeSvc, gdb, clk, payment.Options{
		AppEnv:         cfg.AppEnv,
		Provider:       cfg.PaymentProvider,
		PaymentTimeout: time.Duration(cfg.BookingPaymentTimeoutMinutes) * time.Minute,
		MockSecret:     cfg.MockPaymentSecret,
		TokenSecret:    cfg.SessionSecret,
		WeChat: payment.WechatConfig{
			AppID: cfg.WeChatAppID, AppSecret: cfg.WeChatAppSecret, MchID: cfg.WeChatMchID,
			APIV3Key: cfg.WeChatAPIV3Key, CertSerial: cfg.WeChatCertSerial,
		},
	})
	host, _ := os.Hostname()
	workerID := fmt.Sprintf("%s-%d", host, os.Getpid())
	billingRepo := billing.NewRepo(gdb)
	billingSvc := billing.NewService(billingRepo, gdb, clk, nil, billing.Options{WorkerID: workerID})
	paymentSvc.SetRefundSuccessHook(func(ctx context.Context, tx *gorm.DB, ev payment.RefundSuccessEvent) error {
		return billingSvc.HandleRefundSuccess(ctx, tx, billing.RefundSuccessEvent{
			MerchantID: ev.MerchantID,
			BookingID:  ev.BookingID,
			SessionID:  ev.SessionID,
			RefundID:   ev.RefundID,
			PaymentID:  ev.PaymentID,
			AmountFen:  ev.AmountFen,
			Now:        ev.Now,
		})
	})
	runner := worker.NewRunner(gdb, paymentRepo, paymentSvc, clk, workerID, logger)
	runner.SetBillingSettler(billingSvc)
	// 渠道分发发布消费（T18）：按 outbox_task 中的 distribution_publish 调用适配器并驱动状态机。
	channelSvc := channel.NewService(channel.NewRepo(gdb), gdb, clk, channel.Options{
		Flags:       featureflag.NewResolver(gdb, nil),
		ShareSecret: cfg.SessionSecret,
		WeChatConfig: payment.WechatConfig{
			AppID: cfg.WeChatAppID, AppSecret: cfg.WeChatAppSecret, MchID: cfg.WeChatMchID,
			APIV3Key: cfg.WeChatAPIV3Key, CertSerial: cfg.WeChatCertSerial,
		},
	})
	runner.SetDistributionPublisher(channelSvc)

	aiSvc := ai.NewService(ai.NewRepo(gdb), gdb, clk, ai.Options{
		Flags:        featureflag.NewResolver(gdb, nil),
		ProviderName: cfg.AIProvider,
		APIBase:      cfg.AIAPIBase,
		APIKey:       cfg.AIAPIKey,
		Model:        cfg.AIModel,
		DailyQuota:   cfg.AIDailyQuota,
		Logger:       logger,
	})
	runner.SetAIGenerator(aiSvc)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("worker_started",
		slog.String("app_env", cfg.AppEnv),
		slog.Duration("poll_interval", interval),
		slog.String("worker_id", workerID),
	)

	outboxTicker := time.NewTicker(interval)
	defer outboxTicker.Stop()
	scheduledTicker := time.NewTicker(defaultScheduledInterval)
	defer scheduledTicker.Stop()
	billingInterval := defaultBillingInterval
	if raw := os.Getenv("WORKER_BILLING_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return fmt.Errorf("worker: WORKER_BILLING_INTERVAL 非法: %q", raw)
		}
		billingInterval = d
	}
	billingTicker := time.NewTicker(billingInterval)
	defer billingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info("worker_stopped")
			return nil
		case <-outboxTicker.C:
			res, err := runner.RunOutboxCycle(ctx)
			if err != nil {
				logger.Error("outbox_cycle_failed", slog.String("error", err.Error()))
				continue
			}
			if res.Claimed > 0 {
				logger.Info("outbox_cycle_done",
					slog.Int("claimed", res.Claimed),
					slog.Int("succeeded", res.Succeeded),
					slog.Int("retried", res.Retried),
					slog.Int("dead", res.Dead),
				)
			}
		case <-scheduledTicker.C:
			expired, noShow, err := runner.RunScheduled(ctx)
			if err != nil {
				logger.Error("scheduled_cycle_failed", slog.String("error", err.Error()))
				continue
			}
			if expired > 0 || noShow > 0 {
				logger.Info("scheduled_cycle_done", slog.Int("expired", expired), slog.Int64("no_show", noShow))
			}
		case <-billingTicker.C:
			res, err := runner.RunBillingSettlement(ctx)
			if err != nil {
				logger.Error("billing_cycle_failed", slog.String("error", err.Error()))
				continue
			}
			if res.BillsCreated > 0 {
				logger.Info("billing_cycle_done",
					slog.Int("cities_due", res.CitiesDue),
					slog.Int("merchants_evaluated", res.MerchantsEvaluated),
					slog.Int("bills_created", res.BillsCreated),
					slog.Int("bills_existing", res.BillsExisting),
				)
			}
		}
	}
}
