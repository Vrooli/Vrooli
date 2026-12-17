package control

import (
	"context"
	"errors"
	"strings"
	"testing"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// lifecycleFixture answers package-state and foreground-state like a device
// with one installed app.
type lifecycleFixture struct {
	*fakes.Strategy
	installed  string
	foreground string
	// installVersion is the version code package-state reports after an install;
	// installRefused makes the install a silent no-op (accepted, nothing installed).
	installVersion      int64
	installVersionName  string
	packageStatePackage string
	installRefused      bool
	installErr          error
	applyInstallError   bool
	packageStateErr     error
	installs            int
	launchErr           error
	applyLaunchError    bool
	launchCalls         int
	foregroundReads     int
}

func (f *lifecycleFixture) Actuate(ctx context.Context, action strategy.Actuation) error {
	if action.Action == "install" {
		f.installs++
		if !f.installRefused && (f.installErr == nil || f.applyInstallError) {
			f.installed = action.Package
		}
		return f.installErr
	}
	return f.Strategy.Actuate(ctx, action)
}

func (f *lifecycleFixture) AppLifecycle(_ context.Context, request strategy.AppLifecycleRequest) (strategy.AppLifecycleResult, error) {
	result := strategy.AppLifecycleResult{Operation: request.Operation, Package: request.Package, Status: strategy.StatusAvailable}
	switch request.Operation {
	case "package-state":
		result.Installed = request.Package == f.installed
		if f.packageStatePackage != "" {
			result.Package = f.packageStatePackage
		}
		result.VersionCode = f.installVersion
		result.Version = f.installVersionName
		return result, f.packageStateErr
	case "launch":
		f.launchCalls++
		if f.launchErr == nil || f.applyLaunchError {
			f.foreground = request.Package
		}
		return result, f.launchErr
	case "foreground-state":
		f.foregroundReads++
		result.ForegroundPackage = f.foreground
	}
	return result, nil
}

func launchService(t *testing.T, installed string) (*Service, *lifecycleFixture) {
	t.Helper()
	fixture := &lifecycleFixture{Strategy: fakes.New("launch-fixture", strategy.StatusAvailable, strategy.CapAppLifecycle), installed: installed}
	svc := New(strategyregistry.New(fixture))
	svc.devices.Upsert(devicedomain.Record{ID: "target", Name: "Living room", Kind: "physical", StrategyID: fixture.ID(), Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable})
	return svc, fixture
}

func TestLaunchVerifiesCurrentForegroundAfterAdapterErrorWithoutReplay(t *testing.T) {
	service, fixture := launchService(t, "com.example.app")
	fixture.foreground = "com.example.home"
	fixture.launchErr = errors.New("transport closed after launch dispatch")
	fixture.applyLaunchError = true

	result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
	if err != nil {
		t.Fatalf("LaunchApp returned infrastructure error: %v", err)
	}
	if result.Status != "foreground_verified" {
		t.Fatalf("status=%q detail=%q, want foreground_verified", result.Status, result.Detail)
	}
	if result.ForegroundPackage != "com.example.app" {
		t.Fatalf("foreground=%q, want requested package", result.ForegroundPackage)
	}
	if fixture.launchCalls != 1 {
		t.Fatalf("launch calls=%d, want one-shot dispatch", fixture.launchCalls)
	}
	if fixture.foregroundReads != 1 {
		t.Fatalf("foreground reads=%d, want immediate typed readback", fixture.foregroundReads)
	}
	if !strings.Contains(result.Detail, "transport closed after launch dispatch") || !strings.Contains(result.Detail, "acceptance remains uncertain") {
		t.Fatalf("adapter uncertainty not preserved in detail: %q", result.Detail)
	}
	if result.Outcome.DispatchStatus != "adapter_error" || result.Outcome.ObservationStatus != "matching" || result.Outcome.PostconditionStatus != "verified" || result.Outcome.CausalityStatus != "unproven" {
		t.Fatalf("typed outcome=%+v, want separate error, matching state, verified postcondition and unproven causality", result.Outcome)
	}
}

func TestLaunchDoesNotVerifyPriorForegroundAfterAdapterError(t *testing.T) {
	service, fixture := launchService(t, "com.example.app")
	fixture.foreground = "com.example.home"
	fixture.launchErr = errors.New("transport closed before launch")

	result, err := service.LaunchApp(context.Background(), LaunchAppRequest{Device: "target", App: "com.example.app"})
	if err != nil {
		t.Fatalf("LaunchApp returned infrastructure error: %v", err)
	}
	if result.Status != "failed" {
		t.Fatalf("status=%q, want failed when requested foreground is absent", result.Status)
	}
	if result.ForegroundPackage != "com.example.home" {
		t.Fatalf("foreground=%q, want observed prior package", result.ForegroundPackage)
	}
	if fixture.launchCalls != 1 {
		t.Fatalf("launch calls=%d, want one-shot dispatch", fixture.launchCalls)
	}
	if fixture.foregroundReads != launchVerifyAttempts {
		t.Fatalf("foreground reads=%d, want bounded attempts %d", fixture.foregroundReads, launchVerifyAttempts)
	}
	if !strings.Contains(result.Detail, "transport closed before launch") {
		t.Fatalf("adapter error missing from detail: %q", result.Detail)
	}
	if result.Outcome.DispatchStatus != "adapter_error" || result.Outcome.ObservationStatus != "mismatching" || result.Outcome.PostconditionStatus != "failed" {
		t.Fatalf("typed outcome=%+v, want one failed dispatch and mismatching readback", result.Outcome)
	}
}
