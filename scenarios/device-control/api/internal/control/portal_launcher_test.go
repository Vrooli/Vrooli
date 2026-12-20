package control

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestPortalLauncherHealthIsTruthfulAndActionable(t *testing.T) {
	fallback := PortalLauncherStatus{Installed: true, Override: &PortalLauncherOverride{}}
	portalLauncherHealth(&fallback)
	require.Equal(t, "fallback", fallback.Health)
	require.True(t, fallback.CanEnable)
	require.False(t, fallback.CanDisable)

	healthy := PortalLauncherStatus{
		Installed: true, Selected: true,
		HomeComponent: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity",
		Override:      &PortalLauncherOverride{Requested: true, Allowed: true, Connected: true},
	}
	portalLauncherHealth(&healthy)
	require.Equal(t, "healthy", healthy.Health)
	require.Empty(t, healthy.Warning)
	require.True(t, healthy.CanDisable)
	require.False(t, healthy.CanEnable)

	override := PortalLauncherStatus{Installed: true, Override: &PortalLauncherOverride{Requested: true, Allowed: true, Connected: true}}
	portalLauncherHealth(&override)
	require.Equal(t, "override", override.Health)
	require.False(t, override.CanEnable)
	require.True(t, override.CanDisable)
	require.False(t, override.CanRepair)

	blocked := PortalLauncherStatus{Installed: true, Override: &PortalLauncherOverride{Requested: true, Allowed: false}}
	portalLauncherHealth(&blocked)
	require.Equal(t, "permission_needed", blocked.Health)
	require.True(t, blocked.CanRepair)

	paused := PortalLauncherStatus{Installed: true, Override: &PortalLauncherOverride{Requested: true, Allowed: true, Connected: true, PauseReason: "routing-burst"}}
	portalLauncherHealth(&paused)
	require.Equal(t, "paused", paused.Health)
	require.True(t, paused.CanRepair)

	recovered := PortalLauncherStatus{
		Installed: true, Selected: true,
		HomeComponent: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity",
		Crash:         &PortalLauncherCrash{Reason: "crash", TimestampMS: time.Now().Add(-time.Minute).UnixMilli()},
	}
	portalLauncherHealth(&recovered)
	require.Contains(t, recovered.Warning, "crash")

	missing := PortalLauncherStatus{Installed: false, Selected: true}
	portalLauncherHealth(&missing)
	require.Equal(t, "missing", missing.Health)
	require.True(t, missing.CanDisable)
}

func TestPortalLauncherFallbackPrefersGoogleTVThenPreviousHome(t *testing.T) {
	status := PortalLauncherStatus{
		HomeCandidates: []strategy.HomeCandidate{
			{Component: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity"},
			{Component: "com.example.other/.HomeActivity"},
			{Component: "com.google.android.apps.tv.launcherx/com.google.android.apps.tv.launcherx.home.HomeActivity"},
		},
	}
	require.Equal(t, "com.google.android.apps.tv.launcherx", portalLauncherFallbackPackage(status))
	noGoogle := PortalLauncherStatus{
		Override:       &PortalLauncherOverride{PreviousHome: "com.example.stock/.HomeActivity"},
		HomeCandidates: []strategy.HomeCandidate{{Component: "com.example.other/.HomeActivity"}},
	}
	require.Equal(t, "com.example.stock", portalLauncherFallbackPackage(noGoogle))
	require.Empty(t, portalLauncherFallbackPackage(PortalLauncherStatus{HomeCandidates: []strategy.HomeCandidate{{Component: "com.vrooli.portal.tv.home/.HomeActivity"}}}))
}

type portalLauncherFixture struct {
	*fakes.Strategy
	selected             bool
	homeSetIgnored       bool
	accessibilityEnabled bool
	accessibilityFails   bool
	requested            bool
	roleHolder           string
	appHealth            string
	appAlert             bool
	bootSeen             int
	bootSet              bool
	broadcastState       string
	calls                []strategy.AppLifecycleRequest
	state                strategy.DeviceState
}

func (f *portalLauncherFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	if f.state.ScreenState == "" {
		return strategy.DeviceState{ScreenState: "on", LockState: "unlocked"}, nil
	}
	return f.state, nil
}

func (f *portalLauncherFixture) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	f.calls = append(f.calls, request)
	switch request.Operation {
	case "package-state":
		installed := request.Package == portalTVLauncherPackage
		return strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable, Installed: installed, Version: "0.4.71", VersionCode: 89}, nil
	case "home-state":
		home := "com.google.android.apps.tv.launcherx/com.google.android.apps.tv.launcherx.home.HomeActivity"
		holders := []string{"com.google.android.apps.tv.launcherx"}
		if f.selected {
			home = "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity"
			holders = []string{portalTVLauncherPackage}
		}
		if f.roleHolder != "" {
			holders = []string{f.roleHolder}
		}
		return strategy.AppLifecycleResult{
			Operation: "home-state", Status: strategy.StatusAvailable, HomeComponent: home, HomeRoleHolders: &holders,
			HomeCandidates: []strategy.HomeCandidate{{Component: home}, {Component: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity"}, {Component: "com.google.android.apps.tv.launcherx/com.google.android.apps.tv.launcherx.home.HomeActivity"}},
		}, nil
	case "app-status":
		requested := "false"
		connected := "false"
		if f.requested {
			requested = "true"
		}
		if f.accessibilityEnabled {
			connected = "true"
		}
		allowed := "false"
		if f.accessibilityEnabled {
			allowed = "true"
		}
		values := map[string]string{
			"home.requested": requested, "home.allowed": allowed, "home.connected": connected,
			"home.pause_reason": "none", "home.previous": "com.google.android.apps.tv.launcherx/com.google.android.apps.tv.launcherx.home.HomeActivity",
			"home.selected": strconv.FormatBool(f.selected),
			"home.active":   strconv.FormatBool(f.selected || (f.requested && f.accessibilityEnabled)),
			"home.alert":    strconv.FormatBool(f.appAlert),
		}
		if f.appHealth != "" {
			values["home.health"] = f.appHealth
		}
		if f.bootSet {
			values["home.boot_seen"] = strconv.Itoa(f.bootSeen)
			values["home.connected_boot"] = strconv.Itoa(f.bootSeen)
		}
		if f.broadcastState != "" {
			values["home.broadcast_state"] = f.broadcastState
		}
		return strategy.AppLifecycleResult{Operation: "app-status", Status: strategy.StatusAvailable, ApplicationStatus: values}, nil
	case "home-set":
		if f.homeSetIgnored {
			return strategy.AppLifecycleResult{Operation: "home-set", Package: request.Package, Status: strategy.StatusUnavailable, HomeComponent: "com.google.android.apps.tv.launcherx/com.google.android.apps.tv.launcherx.home.HomeActivity"}, context.DeadlineExceeded
		}
		f.selected = request.Package == portalTVLauncherPackage
		return strategy.AppLifecycleResult{Operation: "home-set", Package: request.Package, Status: strategy.StatusAvailable, Outcome: "home_verified"}, nil
	case "accessibility-enable":
		if f.accessibilityFails {
			return strategy.AppLifecycleResult{Operation: "accessibility-enable", Package: request.Package, Status: strategy.StatusUnavailable}, fmt.Errorf("accessibility configuration is unavailable")
		}
		f.accessibilityEnabled = true
		enabled := true
		return strategy.AppLifecycleResult{Operation: "accessibility-enable", Package: request.Package, Status: strategy.StatusAvailable, Outcome: "accessibility_enabled", ServiceConfigured: &enabled, ServiceEnabled: &enabled}, nil
	case "deep-link":
		if request.Value == portalTVHomeDeepLink+"pause" {
			f.requested = false
			f.selected = false
		}
		if request.Value == portalTVHomeDeepLink+"resume" {
			f.requested = true
		}
		return strategy.AppLifecycleResult{Operation: "deep-link", Status: strategy.StatusAvailable, Outcome: "accepted"}, nil
	default:
		return strategy.AppLifecycleResult{Operation: request.Operation, Status: strategy.StatusUnavailable}, nil
	}
}

func portalLauncherService(t *testing.T, fixture *portalLauncherFixture) *Service {
	t.Helper()
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "tv", StrategyID: "android-adb", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, Capabilities: []strategy.Capability{{Name: strategy.CapAppLifecycle, Status: strategy.StatusAvailable}}})
	return svc
}

func TestPortalLauncherEnableDisableAndRepairUseTypedLifecycle(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle)}
	svc := portalLauncherService(t, fixture)
	ctx := context.Background()

	status, err := svc.PortalLauncherStatus(ctx, "tv", "operator")
	require.NoError(t, err)
	require.True(t, status.Detected)
	require.True(t, status.Installed)
	require.Equal(t, "fallback", status.Health)
	require.True(t, status.CanEnable)

	enabled, err := svc.ActOnPortalLauncher(ctx, "tv", "enable", "operator")
	require.NoError(t, err)
	require.Equal(t, "healthy", enabled.Health)
	require.True(t, enabled.Selected)

	disabled, err := svc.ActOnPortalLauncher(ctx, "tv", "disable", "operator")
	require.NoError(t, err)
	require.False(t, disabled.Selected)
	require.Equal(t, "fallback", disabled.Health)
	require.Contains(t, fixture.calls, strategy.AppLifecycleRequest{Operation: "home-set", Package: "com.google.android.apps.tv.launcherx", Value: "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeActivity"})
}

func TestPortalLauncherEnableFallsBackToOverrideWhenTVIgnoresHomeSet(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle), homeSetIgnored: true}
	svc := portalLauncherService(t, fixture)
	ctx := context.Background()

	enabled, err := svc.ActOnPortalLauncher(ctx, "tv", "enable", "operator")
	require.NoError(t, err)
	require.False(t, enabled.Selected)
	require.Equal(t, "override", enabled.Health)
	require.True(t, enabled.Override.Requested)
	require.True(t, enabled.Override.Allowed)
	require.True(t, enabled.Override.Connected)
	require.False(t, enabled.CanEnable)
	require.True(t, enabled.CanDisable)
	require.Contains(t, fixture.calls, strategy.AppLifecycleRequest{Operation: "accessibility-enable", Package: portalTVLauncherPackage, Value: portalTVHomeService})
	require.Contains(t, fixture.calls, strategy.AppLifecycleRequest{Operation: "deep-link", Package: portalTVLauncherPackage, Value: portalTVHomeDeepLink + "resume"})

	repaired, err := svc.ActOnPortalLauncher(ctx, "tv", "repair", "operator")
	require.NoError(t, err)
	require.Equal(t, "override", repaired.Health)

	disabled, err := svc.ActOnPortalLauncher(ctx, "tv", "disable", "operator")
	require.NoError(t, err)
	require.False(t, disabled.Override.Requested)
	require.Equal(t, "fallback", disabled.Health)
}

func TestPortalLauncherStatusAndRepairDoNotFightActiveControl(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle), homeSetIgnored: true}
	svc := portalLauncherService(t, fixture)
	ctx := context.Background()
	held, err := svc.AcquireContext(ctx, "tv", "operator-turn", time.Minute)
	require.NoError(t, err)
	defer func() { _, _ = svc.ReleaseContext(ctx, held.ID) }()

	status, err := svc.PortalLauncherStatus(ctx, "tv", "portal-launcher")
	require.NoError(t, err)
	require.Equal(t, "fallback", status.Health)

	action, err := svc.ActOnPortalLauncher(ctx, "tv", "repair", "portal-launcher")
	require.NoError(t, err)
	require.Equal(t, "override", action.Health)
	require.NotEmpty(t, action.Override)
	require.True(t, action.Override.Requested)
}

func TestPortalLauncherHomeSetRequiresUnlockedScreen(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle)}
	fixture.state = strategy.DeviceState{ScreenState: "off", LockState: "locked"}
	svc := portalLauncherService(t, fixture)
	_, err := svc.ActOnPortalLauncher(context.Background(), "tv", "enable", "operator")
	require.ErrorContains(t, err, "unlocked")
}

func TestPortalLauncherHealthWarnsWhenSelectedWithoutProtection(t *testing.T) {
	status := PortalLauncherStatus{Installed: true, Selected: true, Override: &PortalLauncherOverride{}}
	portalLauncherHealth(&status)
	require.Equal(t, "healthy", status.Health)
	require.Contains(t, status.Warning, "protection")
	require.True(t, status.CanRepair)
	require.True(t, status.CanDisable)
	require.False(t, status.CanEnable)
}

func TestPortalLauncherHealthDisclosesRoleHeldButNotEffectiveHome(t *testing.T) {
	status := PortalLauncherStatus{
		Installed:   true,
		Selected:    false,
		RoleHolders: []string{portalTVLauncherPackage},
		Override:    &PortalLauncherOverride{Requested: true, Allowed: true, Connected: true},
	}
	portalLauncherHealth(&status)
	require.Equal(t, "override", status.Health)
	require.Contains(t, status.Warning, "Google TV")
	require.Contains(t, status.Warning, "Home role")
	require.True(t, status.CanDisable)
	require.False(t, status.CanEnable)
}

func TestPortalLauncherEnableArmsHomeButtonProtectionWhenHomeAlreadySelected(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle), selected: true}
	svc := portalLauncherService(t, fixture)
	ctx := context.Background()

	status, err := svc.PortalLauncherStatus(ctx, "tv", "operator")
	require.NoError(t, err)
	require.True(t, status.Selected)
	require.Equal(t, "healthy", status.Health)
	require.Contains(t, status.Warning, "protection")
	require.True(t, status.CanRepair)

	armed, err := svc.ActOnPortalLauncher(ctx, "tv", "enable", "operator")
	require.NoError(t, err)
	require.True(t, armed.Selected)
	require.True(t, portalLauncherOverrideActive(armed.Override))
	require.Empty(t, armed.Warning)
	require.Contains(t, fixture.calls, strategy.AppLifecycleRequest{Operation: "accessibility-enable", Package: portalTVLauncherPackage, Value: portalTVHomeService})
	require.Contains(t, fixture.calls, strategy.AppLifecycleRequest{Operation: "deep-link", Package: portalTVLauncherPackage, Value: portalTVHomeDeepLink + "resume"})
}

func TestPortalLauncherEnableReportsFailureWhenHomeCannotBeProtected(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle), homeSetIgnored: true, accessibilityFails: true}
	svc := portalLauncherService(t, fixture)

	_, err := svc.ActOnPortalLauncher(context.Background(), "tv", "enable", "operator")
	require.ErrorIs(t, err, ErrPortalLauncherActionFailed)
}

func TestPortalLauncherStatusSurfacesAppAlertAndBootEvidence(t *testing.T) {
	fixture := &portalLauncherFixture{
		Strategy:             fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle),
		selected:             true,
		requested:            true,
		accessibilityEnabled: true,
		appHealth:            "disconnected",
		appAlert:             true,
		bootSeen:             7,
		bootSet:              true,
		broadcastState:       "observed",
	}
	svc := portalLauncherService(t, fixture)
	status, err := svc.PortalLauncherStatus(context.Background(), "tv", "operator")
	require.NoError(t, err)
	require.True(t, status.Selected)
	require.True(t, status.AppAlert)
	require.Equal(t, "disconnected", status.AppHealth)
	require.NotNil(t, status.Boot)
	require.Equal(t, int64(7), status.Boot.RouteAttemptedBoot)
	require.Equal(t, "observed", status.Boot.BroadcastState)
	require.Contains(t, status.Warning, "protection")
	require.True(t, status.CanRepair)
}

func TestPortalLauncherDoesNotTreatRoleHolderAsEffectiveHome(t *testing.T) {
	fixture := &portalLauncherFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapAppLifecycle), roleHolder: portalTVLauncherPackage}
	svc := portalLauncherService(t, fixture)
	status, err := svc.PortalLauncherStatus(context.Background(), "tv", "operator")
	require.NoError(t, err)
	require.False(t, status.Selected)
	require.Equal(t, "fallback", status.Health)
	require.True(t, status.CanEnable)
}
