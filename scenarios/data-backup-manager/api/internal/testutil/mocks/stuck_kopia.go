package mocks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"data-backup-manager/internal/engine"
)

// StuckKopia restores without end: it writes into the target folder until its
// context ends, and a while longer, as a process does that the disk still
// holds. Like the real engine it returns only when nothing writes any more.
type StuckKopia struct {
	FakeKopiaEngine
	mu      sync.Mutex
	running map[string]bool
}

var _ engine.KopiaEngine = (*StuckKopia)(nil)

func NewStuckKopia() *StuckKopia { return &StuckKopia{running: map[string]bool{}} }

// SnapshotRestore replaces the embedded one, which lets one call in at a time.
func (k *StuckKopia) SnapshotRestore(ctx context.Context, _, snapshotID, target string) error {
	k.set(snapshotID, true)
	defer k.set(snapshotID, false)
	var end <-chan time.Time
	stopped := ctx.Done()
	for i := 0; ; i++ {
		if err := os.WriteFile(filepath.Join(target, fmt.Sprintf("part-%d", i)), []byte("x"), 0o600); err != nil {
			return err
		}
		select {
		case <-stopped:
			stopped, end = nil, time.After(100*time.Millisecond)
		case <-end:
			return fmt.Errorf("resource-kopia: signal: killed (%w)", context.Cause(ctx))
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (k *StuckKopia) set(snapshotID string, running bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.running[snapshotID] = running
}

// Runs reports whether the restore of a snapshot still writes.
func (k *StuckKopia) Runs(snapshotID string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running[snapshotID]
}
