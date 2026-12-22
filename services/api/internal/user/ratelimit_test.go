package user

import (
	"errors"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

type rlClock struct{ t time.Time }

func (c *rlClock) now() time.Time          { return c.t }
func (c *rlClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestRateLimiterIPLimit(t *testing.T) {
	clk := &rlClock{t: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	l := NewRateLimiter(clk.now)
	for i := 0; i < LoginIPLimit; i++ {
		if err := l.AllowIP("10.0.0.1"); err != nil {
			t.Fatalf("第 %d 次尝试不应限流: %v", i+1, err)
		}
	}
	err := l.AllowIP("10.0.0.1")
	uAssertAppErr(t, err, apperr.CodeRateLimited, 429, "")
	var e *apperr.E
	if !errors.As(err, &e) || e.Details == nil {
		t.Fatalf("限流错误应带 details: %#v", err)
	}
	secs, ok := e.Details["retry_after_seconds"].(int)
	if !ok || secs < 1 || secs > 60 {
		t.Fatalf("retry_after_seconds = %v", e.Details["retry_after_seconds"])
	}
	// 其它 IP 不受影响。
	if err := l.AllowIP("10.0.0.2"); err != nil {
		t.Fatalf("其它 IP 不应被限流: %v", err)
	}
	// 窗口内推进 30 秒：仍被限流且 retry_after 递减。
	clk.advance(30 * time.Second)
	err = l.AllowIP("10.0.0.1")
	uAssertAppErr(t, err, apperr.CodeRateLimited, 429, "")
	if !errors.As(err, &e) {
		t.Fatalf("期望 *apperr.E: %v", err)
	}
	if got := e.Details["retry_after_seconds"]; got != 30 {
		t.Fatalf("retry_after_seconds = %v, want 30", got)
	}
	// 窗口滑过后恢复。
	clk.advance(31 * time.Second)
	if err := l.AllowIP("10.0.0.1"); err != nil {
		t.Fatalf("窗口滑过后应允许: %v", err)
	}
	// 空 IP 归入 unknown 桶，同样受限。
	for i := 0; i < LoginIPLimit; i++ {
		if err := l.AllowIP(""); err != nil {
			t.Fatalf("unknown 第 %d 次尝试不应限流: %v", i+1, err)
		}
	}
	uAssertAppErr(t, l.AllowIP(""), apperr.CodeRateLimited, 429, "")
}

func TestRateLimiterAccountFailures(t *testing.T) {
	clk := &rlClock{t: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	l := NewRateLimiter(clk.now)
	key := loginAccountKey(IdentityProviderPassword, "admin")
	for i := 0; i < LoginAccountFailLimit; i++ {
		if err := l.CheckAccount(key); err != nil {
			t.Fatalf("第 %d 次失败前不应限流: %v", i+1, err)
		}
		l.RecordAccountFailure(key)
	}
	err := l.CheckAccount(key)
	uAssertAppErr(t, err, apperr.CodeRateLimited, 429, "")
	var e *apperr.E
	if !errors.As(err, &e) || e.Details == nil {
		t.Fatalf("限流错误应带 details: %#v", err)
	}
	if secs, ok := e.Details["retry_after_seconds"].(int); !ok || secs != 300 {
		t.Fatalf("retry_after_seconds = %v, want 300", e.Details["retry_after_seconds"])
	}
	// 其它账号不受影响。
	if err := l.CheckAccount(loginAccountKey(IdentityProviderPassword, "other")); err != nil {
		t.Fatalf("其它账号不应限流: %v", err)
	}
	// 窗口内推进：仍限流。
	clk.advance(4 * time.Minute)
	err = l.CheckAccount(key)
	uAssertAppErr(t, err, apperr.CodeRateLimited, 429, "")
	if !errors.As(err, &e) {
		t.Fatalf("期望 *apperr.E: %v", err)
	}
	if got := e.Details["retry_after_seconds"]; got != 60 {
		t.Fatalf("retry_after_seconds = %v, want 60", got)
	}
	// 5 分钟窗口过后恢复。
	clk.advance(time.Minute)
	if err := l.CheckAccount(key); err != nil {
		t.Fatalf("窗口过后应恢复: %v", err)
	}
}

func TestRateLimiterResetClearsFailures(t *testing.T) {
	clk := &rlClock{t: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)}
	l := NewRateLimiter(clk.now)
	key := "password:admin"
	for i := 0; i < LoginAccountFailLimit-1; i++ {
		l.RecordAccountFailure(key)
	}
	l.ResetAccount(key)
	for i := 0; i < LoginAccountFailLimit-1; i++ {
		l.RecordAccountFailure(key)
	}
	if err := l.CheckAccount(key); err != nil {
		t.Fatalf("成功后重置，再次 4 次失败不应限流: %v", err)
	}
	l.RecordAccountFailure(key)
	uAssertAppErr(t, l.CheckAccount(key), apperr.CodeRateLimited, 429, "")
}

func TestRateLimiterNilAndDefaultClock(t *testing.T) {
	var nilL *RateLimiter
	if err := nilL.AllowIP("1.1.1.1"); err != nil {
		t.Fatalf("nil limiter AllowIP: %v", err)
	}
	if err := nilL.CheckAccount("k"); err != nil {
		t.Fatalf("nil limiter CheckAccount: %v", err)
	}
	nilL.RecordAccountFailure("k") // 不应 panic
	nilL.ResetAccount("k")

	l := NewRateLimiter(nil)
	if err := l.AllowIP("1.1.1.1"); err != nil {
		t.Fatalf("default clock AllowIP: %v", err)
	}
	if err := l.CheckAccount("k"); err != nil {
		t.Fatalf("default clock CheckAccount: %v", err)
	}
}

func TestRetryAfterSecondsMinOne(t *testing.T) {
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	if got := retryAfterSeconds(now, now, time.Minute); got != 60 {
		t.Fatalf("retryAfterSeconds = %d, want 60", got)
	}
	if got := retryAfterSeconds(now.Add(-2*time.Minute), now, time.Minute); got != 1 {
		t.Fatalf("过期窗口 retryAfterSeconds = %d, want 1", got)
	}
	if got := retryAfterSeconds(now.Add(-5900*time.Millisecond), now, time.Minute); got != 55 {
		t.Fatalf("向上取整 retryAfterSeconds = %d, want 55", got)
	}
}
