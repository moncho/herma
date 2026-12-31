package webhook

import (
	"context"
	"testing"
	"time"
)

func TestSuccess(t *testing.T) {
	calls := 0
	err := Dispatch(context.Background(), func() error { calls++; return nil }, func(context.Context, time.Duration) error { t.Fatal("unexpected wait"); return nil })
	if calls != 1 || err != nil {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
