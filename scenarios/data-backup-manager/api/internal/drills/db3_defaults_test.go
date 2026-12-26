package drills

import (
	"context"
	"testing"
	"time"
)

func TestDB3LongRestoreDefaultPollTimeout(t *testing.T) {
	got := NewService(Deps{}).(*service)
	defer got.Shutdown(context.Background())
	if got.deps.PollTimeout != 4*time.Hour {
		t.Fatalf("default drill poll timeout = %s, want 4h to cover the bounded restore plus queued terminal evidence", got.deps.PollTimeout)
	}
}
