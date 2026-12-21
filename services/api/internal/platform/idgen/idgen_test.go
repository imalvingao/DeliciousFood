package idgen

import (
	"testing"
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
