package user

import (
	"math"
	"sync"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/apperr"
)

// 登录限流阈值（架构 §6.1 / §6.2）：
//   - 同一账号连续失败 5 次 / 5 分钟；
//   - 登录尝试 10 次 / 分钟 / IP。
//
// 生产环境可用 Redis 实现同口径计数（REDIS_URL 未配置时使用本进程内实现）。
const (
	LoginIPLimit           = 10
	LoginIPWindow          = time.Minute
	LoginAccountFailLimit  = 5
	LoginAccountFailWindow = 5 * time.Minute
)

// RateLimiter 是进程内滑动窗口限流器（线程安全，时钟可注入）。
// 超限统一返回 apperr.RateLimited(retryAfterSeconds, "")（429 RATE_LIMITED + retry_after_seconds）。
type RateLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	ipHits  map[string][]time.Time
	accFail map[string][]time.Time
}

// NewRateLimiter 构造限流器；now 为空时使用系统时钟（UTC）。
func NewRateLimiter(now func() time.Time) *RateLimiter {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &RateLimiter{
		now:     now,
		ipHits:  map[string][]time.Time{},
		accFail: map[string][]time.Time{},
	}
}

// AllowIP 记录一次登录尝试并检查单 IP 限流（10 次 / 分钟）。超限返回 429 RATE_LIMITED。
func (l *RateLimiter) AllowIP(ip string) error {
	if l == nil {
		return nil
	}
	key := ip
	if key == "" {
		key = "unknown"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().UTC()
	hits := pruneWindow(l.ipHits[key], now, LoginIPWindow)
	if len(hits) >= LoginIPLimit {
		l.ipHits[key] = hits
		return apperr.RateLimited(retryAfterSeconds(hits[0], now, LoginIPWindow), "")
	}
	l.ipHits[key] = append(hits, now)
	return nil
}

// CheckAccount 检查同一账号连续失败是否达到阈值（5 次 / 5 分钟），不记录失败。
func (l *RateLimiter) CheckAccount(key string) error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().UTC()
	fails := pruneWindow(l.accFail[key], now, LoginAccountFailWindow)
	if len(fails) == 0 {
		delete(l.accFail, key)
	} else {
		l.accFail[key] = fails
	}
	if len(fails) >= LoginAccountFailLimit {
		return apperr.RateLimited(retryAfterSeconds(fails[0], now, LoginAccountFailWindow), "")
	}
	return nil
}

// RecordAccountFailure 记录一次账号登录失败（达到上限后由 CheckAccount 拒绝）。
func (l *RateLimiter) RecordAccountFailure(key string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().UTC()
	fails := pruneWindow(l.accFail[key], now, LoginAccountFailWindow)
	l.accFail[key] = append(fails, now)
}

// ResetAccount 登录成功后清空该账号的失败计数。
func (l *RateLimiter) ResetAccount(key string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.accFail, key)
}

// pruneWindow 保留窗口内（cutoff 之后）的记录。
func pruneWindow(ts []time.Time, now time.Time, window time.Duration) []time.Time {
	cutoff := now.Add(-window)
	out := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

// retryAfterSeconds 计算距最早记录滑出窗口还需等待的秒数（向上取整，至少 1 秒）。
func retryAfterSeconds(oldest, now time.Time, window time.Duration) int {
	secs := int(math.Ceil(oldest.Add(window).Sub(now).Seconds()))
	if secs < 1 {
		secs = 1
	}
	return secs
}
