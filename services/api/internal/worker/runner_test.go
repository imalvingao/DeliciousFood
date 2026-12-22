package worker

import (
	"testing"
	"time"
)

func TestBackoffDelay(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{
		{-3, 2 * time.Second},
		{0, 2 * time.Second},
		{1, 2 * time.Second},
		{2, 4 * time.Second},
		{3, 8 * time.Second},
		{4, 16 * time.Second},
		{9, 5 * time.Minute},
		{25, 5 * time.Minute},
	}
	for _, tc := range cases {
		if got := BackoffDelay(tc.attempt); got != tc.want {
			t.Errorf("BackoffDelay(%d)=%v want %v", tc.attempt, got, tc.want)
		}
	}
	// 单调不减
	prev := time.Duration(0)
	for i := 1; i <= 12; i++ {
		d := BackoffDelay(i)
		if d < prev {
			t.Errorf("BackoffDelay not monotonic at %d: %v < %v", i, d, prev)
		}
		prev = d
	}
}

func TestTruncateErr(t *testing.T) {
	if got := truncateErr("  short  ", 20); got != "short" {
		t.Errorf("truncateErr short = %q", got)
	}
	long := make([]byte, 600)
	for i := range long {
		long[i] = 'x'
	}
	if got := truncateErr(string(long), 512); len(got) != 512 {
		t.Errorf("truncateErr long len=%d want 512", len(got))
	}
}

func TestStringFromPayload(t *testing.T) {
	if got := stringFromPayload("abc"); got != "abc" {
		t.Errorf("stringFromPayload string = %q", got)
	}
	if got := stringFromPayload(123); got != "" {
		t.Errorf("stringFromPayload non-string = %q", got)
	}
}
