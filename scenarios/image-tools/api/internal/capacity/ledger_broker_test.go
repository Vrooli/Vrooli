package capacity

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// A refusal is an evaluated answer: the job may run on CPU and the verdict's
// reason travels with the lease. A device this host does not have is refused
// whatever GPU the host under test carries.
func TestLedgerBrokerRefusalDegradesToCPUWithTheVerdictReason(t *testing.T) {
	b := NewLedgerBroker(&sharedcapacity.HostBroker{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
	t.Cleanup(func() { _ = b.Close() })
	ctx := context.Background()
	lease, err := b.Claim(ctx, "image-tools:job", 1<<30, ClaimOptions{GPUUUID: "GPU-not-on-this-host"})
	if err != nil || !lease.DegradeToCPU || lease.ClaimID != "" {
		t.Fatalf("refusal = %+v, %v; want a CPU-degrade lease and no claim", lease, err)
	}
	if len(lease.Warnings) != 1 || !strings.Contains(lease.Warnings[0], "GPU") {
		t.Fatalf("warnings = %q, want the verdict reason", lease.Warnings)
	}
	if err := b.Release(ctx, lease); err != nil {
		t.Fatalf("releasing a degraded lease: %v", err)
	}
	if _, err := b.Heartbeat(ctx, lease); err == nil {
		t.Fatal("a degraded lease has no claim to renew")
	}
}

// A ledger that cannot be opened is not a refusal: it must never start GPU
// work without admission, and never read as a CPU fallback.
func TestLedgerBrokerUnavailableLedgerIsAnErrorNotACPUFallback(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string]*LedgerBroker{
		"unopenable ledger":   NewLedgerBroker(&sharedcapacity.HostBroker{DBPath: filepath.Join(blocker, "capacity.db")}),
		"no ledger connected": {},
	} {
		t.Run(name, func(t *testing.T) {
			lease, err := b.Claim(context.Background(), "image-tools:job", 1<<30, ClaimOptions{GPUUUID: "GPU-x"})
			if err == nil || lease.DegradeToCPU || lease.ClaimID != "" {
				t.Fatalf("claim = %+v, %v; want an error and no fallback", lease, err)
			}
		})
	}
}
