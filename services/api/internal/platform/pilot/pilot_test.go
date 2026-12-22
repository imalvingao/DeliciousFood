package pilot

import (
	"context"
	"testing"
	"time"

	"github.com/imalvingao/DeliciousFood/services/api/internal/platform/featureflag"
)

func TestNilCheckerIsPermissive(t *testing.T) {
	ctx := context.Background()
	var c *Checker
	if c.Enabled(ctx, featureflag.Scope{}) {
		t.Error("nil Checker 不应启用白名单限制")
	}
	if e := c.Check(ctx, featureflag.Scope{}, Subject{UserID: "u1"}); e != nil {
		t.Errorf("nil Checker Check = %v, want nil", e)
	}
	if err := c.EnsureUser(ctx, "u1", "n", "a"); err != nil {
		t.Errorf("nil Checker EnsureUser = %v", err)
	}
	if c.IsUserWhitelisted(ctx, "u1") {
		t.Error("nil Checker IsUserWhitelisted 应为 false")
	}
}

func TestNewCheckerWithNilDB(t *testing.T) {
	ctx := context.Background()
	c := NewChecker(nil, featureflag.NewResolver(nil, nil))
	if c.Enabled(ctx, featureflag.Scope{}) {
		t.Error("nil DB Checker 应放行")
	}
	if e := c.CheckUser(ctx, featureflag.Scope{}, "u1"); e != nil {
		t.Errorf("nil DB Check = %v, want nil", e)
	}
}

func TestSetClockAndHelpers(t *testing.T) {
	c := NewChecker(nil, nil)
	fixed := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c.SetClock(func() time.Time { return fixed })
	if !c.clk().Equal(fixed) {
		t.Error("SetClock 未生效")
	}
	c.SetClock(nil)
	if c.clk == nil {
		t.Error("SetClock(nil) 不应清空时钟")
	}
}
