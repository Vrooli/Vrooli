package codex

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

// A process that ignores both the handshake and stdin EOF used to hold the
// entire startup recovery queue until it exited of its own accord.
func TestManagedHandshakeUnresponsiveProcess(t *testing.T) {
	if os.Getenv("WC_STALLED_PROVIDER_FIXTURE") == "1" {
		time.Sleep(10 * time.Second)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	started := time.Now()
	owner, err := ResumeManagedInDirWithEnv(ctx, exe, t.TempDir(), "owner", "test", "1", "thread", []string{"WC_STALLED_PROVIDER_FIXTURE=1"}, "-test.run=^TestManagedHandshakeUnresponsiveProcess$")
	if owner != nil || !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 4*time.Second {
		t.Fatalf("stalled resume returned owner=%v err=%v after %s", owner != nil, err, time.Since(started))
	}
}
