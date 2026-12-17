package androidadb

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestVerifyUsesSyntheticAndroidADBProbeAndDoesNotReachProductionRunner(t *testing.T) {
	productionRunner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(productionRunner, "device-under-test")

	fixture := adapter.ConformanceTarget().(*Adapter)
	require.NotSame(t, adapter.workspaceInputs, fixture.workspaceInputs)
	require.NotSame(t, adapter.semanticChannels, fixture.semanticChannels)
	require.NotEqual(t, adapter.serial, fixture.serial)
	require.Empty(t, fixture.endpoint)
	require.Empty(t, fixture.ControllerProfile())
	report := strategy.Verify(context.Background(), adapter)

	require.Empty(t, productionRunner.calls, "Verify must not probe or capture from the selected Android device")
	require.Equal(t, strategy.StatusAvailable, report.Status)
	require.Empty(t, report.Failed)
	require.Contains(t, report.Passed, "observe-interface")
	require.Contains(t, report.Passed, "actuate-interface")
	require.Equal(t, "structural-only", report.EvidenceClass)
	require.False(t, report.Promotable)
	adapter.probes.mu.Lock()
	probeEntries := len(adapter.probes.okUntil)
	adapter.probes.mu.Unlock()
	require.Zero(t, probeEntries, "synthetic screenshot evidence must not enter the production probe cache")
}

func TestAndroidADBConformanceTargetFailsUnknownReadinessProbesClosed(t *testing.T) {
	productionRunner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(productionRunner, "device-under-test")
	declaration, err := adapter.ConformanceTarget().Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapScreenshot].Status)
	require.Equal(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapInput].Status)
	require.NotEqual(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapNativeRecording].Status,
		"the structural fixture does not claim unprobed device recording readiness")
	require.NotEqual(t, strategy.StatusAvailable, declaration.Capabilities[strategy.CapWebViewAttach].Status,
		"the structural fixture does not claim a live WebView socket")
	require.Empty(t, productionRunner.calls)
}
