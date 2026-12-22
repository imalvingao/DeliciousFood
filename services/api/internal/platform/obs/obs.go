// Package obs 提供结构化日志（slog JSON）初始化与脱敏辅助（架构 §8.1）。
package obs

import (
	"io"
	"log/slog"
	"os"
)

// NewLogger 创建 JSON 格式 slog.Logger；level 取 "debug"|"info"|"warn"|"error"。
func NewLogger(w io.Writer, level string) *slog.Logger {
	if w == nil {
		w = os.Stdout
	}
	var lv slog.Level
	switch level {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: lv})
	return slog.New(h)
}

// Redact 返回脱敏后的字符串（手机号/凭据类字段日志输出前使用）；T01 提供最小实现，后续任务完善。
func Redact(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "***"
	}
	return s[:2] + "***" + s[len(s)-2:]
}
