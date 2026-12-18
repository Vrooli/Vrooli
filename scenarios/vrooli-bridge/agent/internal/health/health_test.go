package health

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/platform-go/hostruntime"
	"github.com/vrooli/vrooli/packages/capabilityprobe"
)

func TestSystemSampler_ReportsHonestSignals(t *testing.T) {
	// The agent's own state dir always exists and lives on a real volume, so
	// disk headroom is measurable and non-negative there.
	s := NewSystemSampler(t.TempDir())
	snap := s.Sample()

	require.GreaterOrEqual(t, snap.DiskHeadroomBytes, int64(0), "headroom is read from a real volume")
	require.NotEmpty(t, snap.Details["go"], "the go runtime version is always reported")
	require.False(t, snap.ReportedAt.IsZero(), "every snapshot is timestamped")
	// toolchain/container presence depend on the host; they must not panic and
	// must be deterministic booleans — asserting the call is enough.
	_ = snap.ToolchainPresent
	_ = snap.ContainerRuntimeUp
}

func TestSystemSampler_DegradesOnUnreadableVolume(t *testing.T) {
	s := &SystemSampler{WorkDir: "/this/path/does/not/exist", Now: func() time.Time { return time.Unix(0, 0) }}
	snap := s.Sample()

	require.Equal(t, int64(0), snap.DiskHeadroomBytes, "an unreadable volume degrades headroom to 0")
	require.NotEmpty(t, snap.Details["disk_error"], "the failure is recorded, not swallowed")
}

// A node Bridge cannot update must say so, with every blocker, so the operator
// learns the repair before a provisioning op fails on the node.
func TestProvisioningObservation_NamesEveryBlocker(t *testing.T) {
	now := time.Unix(100, 0)

	obs := ProvisioningObservation("", t.TempDir(), now)
	require.Equal(t, ProvisioningID, obs.ID)
	require.Equal(t, capabilityprobe.Missing, obs.State)
	require.True(t, strings.HasPrefix(obs.Detail, ProvisioningHelperNotInstalled+":"), obs.Detail)
	require.Contains(t, obs.Detail, ProvisioningCheckoutNotGit+":")
	require.Contains(t, obs.Detail, "onboard connect", "the observation names the update path that still works")

	checkout := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(checkout, ".git"), 0o755))
	obs = ProvisioningObservation("", checkout, now)
	require.Equal(t, capabilityprobe.Missing, obs.State)
	require.NotContains(t, obs.Detail, ProvisioningCheckoutNotGit)

	obs = ProvisioningObservation("/run/vrooli-bridge/provision.sock", checkout, now)
	require.Equal(t, capabilityprobe.Ready, obs.State)
}

func TestSystemSampler_ReportsProvisioningOnlyWhenConfigured(t *testing.T) {
	plain := &SystemSampler{}
	plain.refresh()
	for _, item := range plain.Sample().Capabilities {
		require.NotEqual(t, ProvisioningID, item.ID)
	}

	withProvisioning := &SystemSampler{}
	WithProvisioning("", t.TempDir())(withProvisioning)
	withProvisioning.refresh()
	found := false
	for _, item := range withProvisioning.Sample().Capabilities {
		if item.ID == ProvisioningID {
			found = true
			require.Equal(t, capabilityprobe.Missing, item.State)
		}
	}
	require.True(t, found, "a configured sampler reports provisioning readiness on every heartbeat")
}

func TestFixed_ReturnsConfiguredSnapshot(t *testing.T) {
	want := Snapshot{ToolchainPresent: true, DiskHeadroomBytes: 42}
	require.Equal(t, want, Fixed{Snap: want}.Sample())
}

func TestSubstrateObservationsReportNativeAndHostSubstrates(t *testing.T) {
	observations := SubstrateObservations(time.Unix(0, 0))
	byID := make(map[string]capabilityprobe.Observation, len(observations))
	for _, observation := range observations {
		require.Equal(t, hostruntime.Capability, observation.Capability, "every substrate observation shares one capability id")
		require.Equal(t, observation.ID != "", true)
		byID[observation.ID] = observation
	}
	native, ok := byID["host-native"]
	require.True(t, ok, "every node reports a native substrate")
	require.Equal(t, capabilityprobe.Ready, native.State)
	switch runtime.GOOS {
	case "windows":
		_, ok := byID["windows-whpx"]
		require.True(t, ok)
	case "linux":
		_, ok := byID["linux-kvm"]
		require.True(t, ok, "a Linux node reports whether it can host a KVM guest")
	case "darwin":
		mac, ok := byID["macos-host"]
		require.True(t, ok, "a macOS node reports the toolchain host substrate")
		require.Equal(t, capabilityprobe.Ready, mac.State)
	}
}

func TestSystemSamplerHeartbeatCarriesSubstrates(t *testing.T) {
	s := NewSystemSampler(t.TempDir())
	s.refresh()
	found := false
	for _, item := range s.Sample().Capabilities {
		if item.Capability == hostruntime.Capability {
			found = true
		}
	}
	require.True(t, found, "the capability inventory carries substrate observations")
}
