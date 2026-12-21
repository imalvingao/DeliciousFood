package idgen

import (
	"testing"
	"time"
)

func TestNewIsValidULID(t *testing.T) {
	id := New()
	if len(id) != 26 {
		t.Fatalf("len = %d, want 26; id=%q", len(id), id)
	}
	if !Valid(id) {
		t.Fatalf("Valid(%q) = false", id)
	}
	if Valid("not-a-ulid") || Valid("") {
		t.Fatalf("expected invalid ULIDs rejected")
	}
}

func TestNewAtNilSourceFallsBackToCryptoRand(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := NewAt(now, nil)
	b := NewAt(now, nil)
	if !Valid(a) || !Valid(b) {
		t.Fatalf("NewAt(nil) 生成非法 ULID: %q %q", a, b)
	}
	if a == b {
		t.Fatalf("同一毫秒两次生成不应相同: %q", a)
	}
}
