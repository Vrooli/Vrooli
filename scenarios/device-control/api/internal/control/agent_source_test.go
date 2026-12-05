package control

import (
	"context"
	"testing"

	devicedomain "device-control/internal/devices"
	internalflows "device-control/internal/flows"
	"device-control/strategy"
	"device-control/strategy/fakes"
	strategyregistry "device-control/strategy/registry"
	"github.com/stretchr/testify/require"
)

func TestAgentRunRecordsSelectedInferenceSourceWhenTypedRouteSkipsInference(t *testing.T) {
	fixture := &directRouteSemanticFixture{directSettingsAgentFixture: &directSettingsAgentFixture{
		Strategy:   fakes.New("android-adb", strategy.StatusAvailable, strategy.CapAppLifecycle, strategy.CapSemanticTree),
		foreground: "com.google.android.apps.tv.launcherx",
		expected:   "com.android.tv.settings",
	}}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: fixture.ID(), StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	ctx, err := internalflows.WithInferenceRouting(context.Background(), internalflows.InferenceRouting{
		Source: internalflows.InferenceSourceOwnKey, Authorization: "Bearer caller-token", ConsentGrant: "source-scoped-consent",
	})
	require.NoError(t, err)

	run, err := svc.StartAgentWithPlanningMode(ctx, "open_network_settings", fixture.ID(), "operator", true, false, internalflows.DefaultAgentPolicy(), false, AgentOutcomeAssertions{ForegroundPackage: fixture.expected}, AgentPlanningDecision)
	require.NoError(t, err)
	require.Equal(t, "passed", run.Result.Disposition)
	require.Equal(t, internalflows.InferenceSourceOwnKey, run.InferenceSource)
	require.Empty(t, run.InferenceCalls, "the exact typed route bypasses inference but must preserve the selected source for audit")
}
