// Command api 是 HTTP API 服务入口。
//
// 装配方式：internal/app.NewServer 显式构造 org/user 模块的 repo → service → handler 并组合为
// httpapi.ServerInterface；/healthz 返回 {"status":"ok"}；/readyz 检查数据库连通性。
// 尚未实现的接口由内嵌的 httpapi.Unimplemented 返回 501 NOT_IMPLEMENTED。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	"github.com/imalvingao/DeliciousFood/services/api/internal/app"
	"github.com/imalvingao/DeliciousFood/services/api/internal/httpapi"
	"github.com/imalvingao/DeliciousFood/services/api/internal/payment"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/config"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/db"
	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/obs"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api_exit", slog.String("error", err.Error()))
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

	var gdb *gorm.DB
	if cfg.DatabaseURL != "" {
		gdb, err = db.Open(cfg.DatabaseURL, db.DefaultOptions())
		if err != nil {
			// 启动时不因 DB 暂时不可用而退出：/healthz 仍可用，/readyz 返回 503。
			logger.Warn("db_open_failed", slog.String("error", err.Error()))
			gdb = nil
		}
		// Ready 检查会在每次请求时 Ping，因此这里无需额外探活。
	}

	deps := httpapi.Deps{
		DB:           gdb,
		Logger:       logger,
		ReadyTimeout: 2 * time.Second,
	}
	if gdb != nil {
		// T05：认证会话解析、路由授权、功能开关（含 FEATURE_* 环境覆盖）、试点白名单与审计。
		deps.Auth = app.NewSessionResolver(gdb)
		deps.Authorizer, deps.FeatureFlags, deps.Pilot = app.RuntimeDeps(gdb, cfg.FeatureOverrides)
		deps.Audit = gdb
		// DB 已打开时挂载 org/user/trade/payment/social 模块；DB 不可用时保留占位处理器（/healthz 可用，/readyz 503）。
		srvDeps := app.NewServer(app.ServerDeps{
			DB:                gdb,
			ReadyTimeout:      2 * time.Second,
			AppEnv:            cfg.AppEnv,
			PaymentProvider:   cfg.PaymentProvider,
			PaymentTimeout:    time.Duration(cfg.BookingPaymentTimeoutMinutes) * time.Minute,
			MockPaymentSecret: cfg.MockPaymentSecret,
			TokenSecret:       cfg.SessionSecret,
			WeChatAppID:       cfg.WeChatAppID,
			WeChatAppSecret:   cfg.WeChatAppSecret,
			WeChatPaymentConfig: payment.WechatConfig{
				AppID: cfg.WeChatAppID, AppSecret: cfg.WeChatAppSecret, MchID: cfg.WeChatMchID,
				APIV3Key: cfg.WeChatAPIV3Key, CertSerial: cfg.WeChatCertSerial,
			},
			FeatureFlags:    deps.FeatureFlags,
			BlobStore:       cfg.BlobStore,
			BlobDir:         cfg.BlobDir,
			S3Endpoint:      cfg.S3Endpoint,
			S3Bucket:        cfg.S3Bucket,
			S3AccessKey:     cfg.S3AccessKey,
			S3SecretKey:     cfg.S3SecretKey,
			PublicBaseURL:   cfg.PublicBaseURL,
			WeChatAppID:     cfg.WeChatAppID,
			WeChatAppSecret: cfg.WeChatAppSecret,
			AIProvider:      cfg.AIProvider,
			AIAPIBase:       cfg.AIAPIBase,
			AIAPIKey:        cfg.AIAPIKey,
			AIModel:         cfg.AIModel,
			AIDailyQuota:    cfg.AIDailyQuota,
		})
		deps.Server = srvDeps
		deps.BlobStore = srvDeps.BlobStore()
	}
	router := httpapi.NewRouter(deps)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api_listening",
			slog.String("addr", cfg.HTTPAddr),
			slog.String("app_env", cfg.AppEnv),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Info("api_shutting_down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	shutdownErr := make(chan error, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		shutdownErr <- srv.Shutdown(shutdownCtx)
	}()
	wg.Wait()

	if gdb != nil {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	select {
	case err := <-shutdownErr:
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	default:
	}
	logger.Info("api_stopped")
	return nil
}
