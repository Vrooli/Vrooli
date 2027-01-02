package capacity

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/testenv"
)

// TestSampleObservedUsagePersistsNativeResourceWorker verifies the periodic
// claim sampler carries an exact native systemd-scope attribution through to
// the persisted observation. This guards against a mapped worker being
// recorded as an idle zero-byte sample.
func TestSampleObservedUsagePersistsNativeResourceWorker(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 21, 30, 0, 0, time.UTC)
	clk := testenv.NewClock(now)
	store := testenv.NewSQLiteStore(t, "capacity.db", func(path string) (*SQLiteStore, error) {
		return NewSQLiteStore(context.Background(), Config{DBPath: path, Clock: clk})
	})
	claim := sampleClaim()
	claim.OwnerID = "nemotron-stt"
	created, err := store.CreateClaim(ctx, claim, time.Hour)
	if err != nil {
		t.Fatalf("create claim: %v", err)
	}

	const pid = 4104407
	procRoot := t.TempDir()
	pidDir := filepath.Join(procRoot, strconv.Itoa(pid))
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cgroup := "0::/user.slice/user-1000.slice/user@1000.service/vrooli.slice/vrooli-services.slice/vrooli-service-resource-nemotron-stt-service-80c6be1d20ef43e6.scope\n"
	if err := os.WriteFile(filepath.Join(pidDir, "cgroup"), []byte(cgroup), 0o644); err != nil {
		t.Fatal(err)
	}
	attr := DockerAttributor{
		Cgroup:         procCgroupSource{procRoot: procRoot},
		NativeResource: procSystemdResourceSource{procRoot: procRoot},
	}
	const usedBytes = uint64(998244352)
	snapshot := snapshotWithProcs(hostinventory.GPUProcess{
		GPUIndex: 0, PID: pid, ProcessName: "nemo-speech", UsedBytes: usedBytes,
	})

	if sampled := SampleObservedUsage(ctx, store, []CapacityClaim{created}, snapshot, attr, DefaultPolicy(), now); sampled != 1 {
		t.Fatalf("sampled %d claims, want 1", sampled)
	}
	got, err := store.GetClaim(ctx, created.ClaimID)
	if err != nil {
		t.Fatalf("read sampled claim: %v", err)
	}
	if got.ObservedBytes != int64(usedBytes) || got.ObservedPeakBytes != int64(usedBytes) {
		t.Fatalf("persisted observed=%d peak=%d, want %d/%d", got.ObservedBytes, got.ObservedPeakBytes, usedBytes, usedBytes)
	}
}
