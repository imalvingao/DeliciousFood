// Package clock 提供可注入的时钟，便于测试确定性（营业日、超时释放等）。
package clock

import "time"

// Clock 抽象当前时间。
type Clock interface {
	Now() time.Time
}

// System 返回 UTC 系统时钟。
type System struct{}

// Now 实现 Clock。
func (System) Now() time.Time { return time.Now().UTC() }

// Fixed 是测试用固定时钟。
type Fixed struct{ T time.Time }

// Now 实现 Clock。
func (f Fixed) Now() time.Time { return f.T.UTC() }
