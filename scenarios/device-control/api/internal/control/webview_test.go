package control

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type webViewAuditFixture struct {
	*fakes.Strategy
	attachErr error
}

func (*webViewAuditFixture) InspectWebViewForward(context.Context, strategy.WebViewEndpoint) (strategy.WebViewForwardInspection, error) {
	return strategy.WebViewForwardAbsent, nil
}

func (f *webViewAuditFixture) PrepareWebViewAttach(ctx context.Context, packageName string) (strategy.WebViewEndpoint, error) {
	return strategy.WebViewEndpoint{}, f.attachErr
}

func (*webViewAuditFixture) ActivateWebViewAttach(context.Context, strategy.WebViewEndpoint) (strategy.WebViewEndpoint, error) {
	return strategy.WebViewEndpoint{}, errors.New("unexpected activation after prepare failure")
}

func (*webViewAuditFixture) DetachWebView(context.Context, strategy.WebViewEndpoint) error {
	return nil
}

func TestWebViewAttachAuditRetainsResolvedTransportAndSanitizedFailureStage(t *testing.T) {
	db, err := sql.Open("sqlite", "file:webview-audit-"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	fixture := &webViewAuditFixture{
		Strategy:  fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach),
		attachErr: &strategy.WebViewAttachFailure{Stage: strategy.WebViewStageSocketDiscovery, Err: errors.New("raw ADB output must not be copied into the audit")},
	}
	svc, err := NewWithDB(strategyregistry.New(fixture), db)
	require.NoError(t, err)

	now := time.Now().UTC()
	capability := strategy.Capability{Name: strategy.CapWebViewAttach, Status: strategy.StatusAvailable}
	svc.devices.Upsert(devicedomain.Record{
		ID: "phone", StrategyID: fixture.ID(), Transport: "wireless", Status: strategy.StatusAvailable,
		Health: strategy.StatusAvailable, ObservedAt: now,
		Transports: []strategy.DeviceTransport{
			{Name: "usb", StrategyID: fixture.ID(), Endpoint: "serial-1", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}},
			{Name: "wireless", StrategyID: fixture.ID(), Endpoint: "192.0.2.2:5555", Health: strategy.StatusAvailable, ObservedAt: strategy.TimePtr(now), Capabilities: map[string]strategy.Capability{strategy.CapWebViewAttach: capability}},
		},
	})
	lease, err := svc.Acquire("phone", "operator", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = svc.Release(lease.ID) })

	_, err = svc.AttachWebView(context.Background(), "phone", "operator", lease.LeaseToken, "com.example.app", "usb")
	require.ErrorIs(t, err, fixture.attachErr)
	require.Empty(t, fixture.Calls())

	audits := auditRecords(t, svc)
	require.Len(t, audits, 1)
	require.Equal(t, "webview-attach", audits[0].Verb)
	require.Equal(t, "failure", audits[0].Outcome)
	require.Equal(t, "usb", audits[0].Transport)
	require.Equal(t, strategy.WebViewStageSocketDiscovery, audits[0].Details["failure_stage"])
	require.NotContains(t, audits[0].Details["failure_stage"], "raw ADB output")
}

func TestWebViewPrepareFailureDoesNotLaunchApplication(t *testing.T) {
	for _, stage := range []string{strategy.WebViewStageProcessLookup, strategy.WebViewStageSocketDiscovery, strategy.WebViewStageRequestValidation, strategy.WebViewStageSocketTableRead, strategy.WebViewStageForwardPreflight, strategy.WebViewStagePortForward} {
		t.Run(stage, func(t *testing.T) {
			db, err := sql.Open("sqlite", "file:webview-no-effect-"+t.Name()+"?mode=memory&cache=shared")
			require.NoError(t, err)
			defer db.Close()
			fixture := &webViewAuditFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapWebViewAttach), attachErr: &strategy.WebViewAttachFailure{Stage: stage, Err: errors.New("unavailable")}}
			svc, err := NewWithDB(strategyregistry.New(fixture), db)
			require.NoError(t, err)
			lease, err := svc.Acquire("android-adb", "operator", time.Minute)
			require.NoError(t, err)
			defer svc.Release(lease.ID)
			_, err = svc.AttachWebView(context.Background(), "android-adb", "operator", lease.LeaseToken, "com.example.test", "usb")
			require.ErrorContains(t, err, "unavailable")
			require.Empty(t, fixture.Calls(), "an invalid, unauthorized or unavailable attach is not a launch request")
		})
	}
}
