// Package idgen 生成与解析 26 位 ULID（架构 §2.1：CHAR(26) ULID）。
package idgen

import (
	"crypto/rand"
	"io"
	"time"

	"github.com/oklog/ulid/v2"
)

// New 返回当前 UTC 时刻的 ULID 字符串（26 位大写 Crockford Base32，进程内单调递增）。
func New() string {
	return NewAt(time.Now().UTC(), rand.Reader)
}

// NewAt 返回指定时刻的 ULID 字符串；src 为熵源（生产用 crypto/rand.Reader，测试可固定）。
func NewAt(t time.Time, src io.Reader) string {
	entropy := ulid.Monotonic(src, 0)
	return ulid.MustNew(ulid.Timestamp(t.UTC()), entropy).String()
}

// Valid 校验字符串是否为合法 ULID。
func Valid(s string) bool {
	if len(s) != 26 {
		return false
	}
	_, err := ulid.ParseStrict(s)
	return err == nil
}
