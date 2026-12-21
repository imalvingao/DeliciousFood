package db

import (
	"context"
	"testing"
	"time"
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
