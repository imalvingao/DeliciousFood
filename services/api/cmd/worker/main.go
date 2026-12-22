// Command worker 是后台任务进程入口（T01 空轮询骨架）。
//
// 后续任务在此注册 outbox task_type → handler、超时释放、账单定时任务等（架构 §6.2、§8.1）。
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/obs"
)

// pollInterval 为空轮询周期；可通过 WORKER_POLL_INTERVAL 覆盖（Go duration 字符串）。
const defaultPollInterval = 5 * time.Second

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

	interval := defaultPollInterval
	if raw := os.Getenv("WORKER_POLL_INTERVAL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			return err
		}
		interval = d
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("worker_started",
		slog.String("app_env", cfg.AppEnv),
		slog.Duration("poll_interval", interval),
	)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info("worker_stopped")
			return nil
		case <-ticker.C:
			// T01：空轮询。T10+ 在此消费 outbox_task 与定时任务。
			logger.Debug("worker_poll", slog.String("status", "idle"))
		}
	}
}
