package db

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestOpenRejectsEmptyDSN(t *testing.T) {
	if _, err := Open("", DefaultOptions()); err == nil {
		t.Fatal("expected error for empty dsn")
	}
}

func TestPingNilDB(t *testing.T) {
	if err := Ping(context.Background(), nil, time.Second); err == nil {
		t.Fatal("expected error for nil db")
	}
}

func TestTxFromEmptyContext(t *testing.T) {
	if tx := TxFrom(context.Background()); tx != nil {
		t.Fatalf("TxFrom(background) = %v, want nil", tx)
	}
	if tx := TxFrom(nil); tx != nil {
		t.Fatalf("TxFrom(nil) = %v, want nil", tx)
	}
}

func TestConnNilDB(t *testing.T) {
	if c := Conn(context.Background(), nil); c != nil {
		t.Fatalf("Conn(nil) = %v, want nil", c)
	}
}

func TestGORMLoggerEmitsStructuredJSONWithoutANSI(t *testing.T) {
	var buf bytes.Buffer
	lg := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	gl := newGORMLogger(lg)
	ctx := context.Background()

	// record not found 走错误分支；慢查询走 warn 分支。
	gl.Trace(ctx, time.Now(), func() (string, int64) {
		return "SELECT * FROM user_identity WHERE provider = ?", 0
	}, gorm.ErrRecordNotFound)
	gl.Trace(ctx, time.Now().Add(-time.Second), func() (string, int64) {
		return "SELECT * FROM bookings WHERE id = ?", 1
	}, nil)
	gl.Warn(ctx, "db_warn %s", "detail")
	gl.Error(ctx, "db_error %s", "detail")

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) < 4 {
		t.Fatalf("expected at least 4 JSON log lines, got %d: %q", len(lines), buf.String())
	}
	for i, line := range lines {
		if strings.ContainsRune(line, '\x1b') {
			t.Fatalf("line %d contains ANSI escape: %q", i, line)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("line %d is not valid JSON: %v: %q", i, err, line)
		}
		if _, ok := obj["msg"]; !ok {
			t.Fatalf("line %d missing msg: %q", i, line)
		}
	}
	if !strings.Contains(lines[0], "record not found") {
		t.Fatalf("first line should contain structured record-not-found error, got: %q", lines[0])
	}

	// 日志必须使用参数化 SQL，不把参数值写入日志（避免 PII/令牌泄漏）。
	pf, ok := gl.(interface {
		ParamsFilter(context.Context, string, ...interface{}) (string, []interface{})
	})
	if !ok {
		t.Fatal("gorm logger does not implement ParamsFilter")
	}
	sql, params := pf.ParamsFilter(ctx, "SELECT * FROM t WHERE secret = ?", "super-secret")
	if sql != "SELECT * FROM t WHERE secret = ?" || len(params) != 0 {
		t.Fatalf("ParamsFilter = (%q, %v), want parameterized sql and no params", sql, params)
	}
}
