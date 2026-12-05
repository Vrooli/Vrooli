package resources

import (
	"path/filepath"
	"sync"
	"testing"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func browserRuntimeFixture() BrowserRuntimeArtifact {
	return NewBrowserRuntimeArtifact("browser-runtime-test", BrowserRuntimeChromium, "135.0.7049.84", "playwright", "1.51.1", updateTestDigest("chromium-and-driver-bundle"))
}

func browserRuntimeManifestFixture(a BrowserRuntimeArtifact) ResourceManifest {
	portName := "browser"
	return ResourceManifest{
		Name: a.Resource,
		ManagedService: &resourcedeployment.ManagedService{
			UpdatePolicy: &resourcedeployment.ServiceUpdatePolicy{Strategy: resourcedeployment.UpdateStrategyRollingStateless, CandidatePort: portName},
			Artifact:     resourcedeployment.ServiceArtifact{Path: "browser-runtime.tar", Version: a.Identity.BundleVersion, SHA256: a.Identity.SHA256},
		},
		HealthChecks: []manifestpkg.ResourceHealthCheck{{
			Type: manifestpkg.HealthCheckHTTP, Kind: manifestpkg.HealthCheckReadiness,
			Target: "http://127.0.0.1:${RESOURCE_PORT_BROWSER}" + a.HealthPath(), ExpectedStatus: []int{200},
		}},
	}
}

func browserRuntimeReady(a BrowserRuntimeArtifact) BrowserRuntimeHealth {
	return BrowserRuntimeHealth{
		SchemaVersion: browserRuntimeContractSchemaVersion,
		Resource:      a.Resource, Identity: a.Identity, Ready: true, Serving: true,
	}
}

func TestBrowserRuntimePairArtifactHealthAndReadinessContract(t *testing.T) {
	a := browserRuntimeFixture()
	if err := a.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := a.ValidateManagedArtifact(ManagedServiceArtifact{Resource: a.Resource, Path: filepath.Join(t.TempDir(), "browser-runtime.tar"), Version: a.Identity.BundleVersion, SHA256: a.Identity.SHA256}); err != nil {
		t.Fatalf("exact generic artifact rejected: %v", err)
	}
	if err := a.ValidateManifest(browserRuntimeManifestFixture(a)); err != nil {
		t.Fatalf("version-addressed readiness contract rejected: %v", err)
	}
	if err := a.ValidateHealth(browserRuntimeReady(a)); err != nil {
		t.Fatalf("exact serving health rejected: %v", err)
	}

	cases := map[string]func(*BrowserRuntimeArtifact){
		"unversioned browser": func(v *BrowserRuntimeArtifact) { v.Identity.BrowserVersion = "latest" },
		"changed driver pair": func(v *BrowserRuntimeArtifact) { v.Identity.DriverVersion = "1.52.0" },
		"changed bundle id":   func(v *BrowserRuntimeArtifact) { v.Identity.BundleVersion += "-other" },
		"invalid digest":      func(v *BrowserRuntimeArtifact) { v.Identity.SHA256 = "not-a-digest" },
		"unsupported engine":  func(v *BrowserRuntimeArtifact) { v.Identity.Engine = "unknown" },
	}
	for _, floating := range []string{"latest", "stable", "current", "nightly"} {
		if NewBrowserRuntimeArtifact(a.Resource, BrowserRuntimeEngine(a.Identity.Engine), floating, a.Identity.Driver, a.Identity.DriverVersion, a.Identity.SHA256).Validate() == nil {
			t.Errorf("floating browser version %q was accepted", floating)
		}
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			bad := a
			mutate(&bad)
			if err := bad.Validate(); err == nil {
				t.Fatal("invalid pair was accepted")
			}
		})
	}
	badManifest := browserRuntimeManifestFixture(a)
	badManifest.HealthChecks[0].Target += "-stale"
	if err := a.ValidateManifest(badManifest); err == nil {
		t.Fatal("generic update readiness without the exact runtime version path was accepted")
	}
	badHealth := browserRuntimeReady(a)
	badHealth.Identity = NewBrowserRuntimeArtifact(a.Resource, BrowserRuntimeEngine(a.Identity.Engine), a.Identity.BrowserVersion, a.Identity.Driver, "1.52.0", a.Identity.SHA256).Identity
	if err := a.ValidateHealth(badHealth); err == nil {
		t.Fatal("stale driver health passed the browser pair check")
	}
}

func browserRuntimeUpdateFixture(t *testing.T) ManagedServiceUpdate {
	t.Helper()
	u := updateTestInitial(t)
	resource := "browser-runtime-test"
	target := NewBrowserRuntimeArtifact(resource, BrowserRuntimeChromium, "135.0.7049.84", "playwright", "1.51.1", updateTestDigest("target-browser-pair"))
	rollback := NewBrowserRuntimeArtifact(resource, BrowserRuntimeChromium, "134.0.6998.35", "playwright", "1.50.0", updateTestDigest("rollback-browser-pair"))
	baseManifest := u.Target.Manifest
	manifestFor := func(a BrowserRuntimeArtifact) ManagedUpdateContract {
		m := baseManifest
		m.Name = resource
		m.ManagedService.Artifact.Version = a.Identity.BundleVersion
		m.ManagedService.Artifact.SHA256ByPlatform = nil
		m.ManagedService.Artifact.SHA256 = a.Identity.SHA256
		portName := m.ManagedService.UpdatePolicy.CandidatePort
		m.HealthChecks = []manifestpkg.ResourceHealthCheck{{
			Type: manifestpkg.HealthCheckHTTP, Kind: manifestpkg.HealthCheckReadiness,
			Target: "http://127.0.0.1:${" + resourcedeployment.ServicePortEnvironmentName(portName) + "}" + a.HealthPath(), ExpectedStatus: []int{200},
		}}
		artifact := ManagedServiceArtifact{Resource: resource, Path: filepath.Join(t.TempDir(), a.Identity.BundleVersion+".tar"), Version: a.Identity.BundleVersion, SHA256: a.Identity.SHA256}
		contract, err := newManagedUpdateContract(m, artifact)
		if err != nil {
			t.Fatalf("contract for %s: %v; resource=%q manifest=%q version=%q declared=%q path=%q abs=%t digest=%q valid=%t", a.Identity.BundleVersion, err, artifact.Resource, m.Name, artifact.Version, m.ManagedService.Artifact.Version, artifact.Path, filepath.IsAbs(artifact.Path), artifact.SHA256, updateDigest(artifact.SHA256))
		}
		return contract
	}
	u.Resource = resource
	u.Target = manifestFor(target)
	u.Rollback = manifestFor(rollback)
	u.Original.ArtifactPath = u.Rollback.Artifact.Path
	u.Original.ArtifactVersion = u.Rollback.Artifact.Version
	u.Original.ArtifactSHA256 = u.Rollback.Artifact.SHA256
	if err := u.Validate(); err != nil {
		t.Fatalf("browser compound update fixture invalid: %v", err)
	}
	return u
}

func TestBrowserRuntimeCompoundVersionSurvivesDurablePromotionAndRecovery(t *testing.T) {
	for name, trace := range map[string][]updateTraceStep{
		"stage verify drain switch":     updateSuccessTrace(),
		"failure and recovery rollback": updateRetryRestorationTrace(true),
	} {
		t.Run(name, func(t *testing.T) {
			initial := browserRuntimeUpdateFixture(t)
			states := updateRunTrace(t, initial, trace)
			last := states[len(states)-1]
			if err := last.Validate(); err != nil {
				t.Fatal(err)
			}
			if name == "stage verify drain switch" {
				if last.Phase != UpdateSucceeded || last.Primary.State == nil || last.Primary.State.ArtifactVersion != last.Target.Artifact.Version || last.Primary.State.ArtifactSHA256 != last.Target.Artifact.SHA256 {
					t.Fatalf("promoted runtime lost its compound serving identity: phase=%s state=%+v", last.Phase, last.Primary.State)
				}
			} else if last.Phase != UpdateFailedRestored || last.Restored.State == nil || last.Restored.State.ArtifactVersion != last.Rollback.Artifact.Version || last.Restored.State.ArtifactSHA256 != last.Rollback.Artifact.SHA256 {
				t.Fatalf("recovered runtime lost its pinned rollback identity: phase=%s state=%+v", last.Phase, last.Restored.State)
			}
		})
	}
}

func TestBrowserRuntimeDurableSelectionIsFencedBeforeLifecycleEffects(t *testing.T) {
	selected := browserRuntimeUpdateFixture(t)
	target := NewBrowserRuntimeArtifact(selected.Resource, BrowserRuntimeChromium, "135.0.7049.84", "playwright", "1.51.1", selected.Target.Artifact.SHA256)
	if err := validateBrowserRuntimeUpdateSelection(target, selected); err != nil {
		t.Fatalf("exact durable browser operation rejected: %v", err)
	}

	mutations := map[string]func(*ManagedServiceUpdate){
		"artifact version": func(u *ManagedServiceUpdate) { u.Target.Artifact.Version += "-stale" },
		"artifact digest":  func(u *ManagedServiceUpdate) { u.Target.Artifact.SHA256 = updateTestDigest("foreign-browser") },
		"readiness path": func(u *ManagedServiceUpdate) {
			u.Target.Manifest.HealthChecks[0].Target += "-stale"
		},
		"readiness status": func(u *ManagedServiceUpdate) {
			u.Target.Manifest.HealthChecks[0].ExpectedStatus = []int{204}
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			forged := updateTestClone(t, selected)
			mutate(&forged)
			if err := validateBrowserRuntimeUpdateSelection(target, forged); err == nil {
				t.Fatal("mismatched durable selection passed the browser fence")
			}
		})
	}

	foreign := target
	foreign.Identity.DriverVersion = "1.52.0"
	if err := validateBrowserRuntimeUpdateSelection(foreign, selected); err == nil {
		t.Fatal("stale caller identity passed the durable operation fence")
	}
}

func TestBrowserRuntimeHealthRejectsConcurrentStaleReports(t *testing.T) {
	a := browserRuntimeFixture()
	want := browserRuntimeReady(a)
	stale := want
	stale.Identity = NewBrowserRuntimeArtifact(a.Resource, BrowserRuntimeEngine(a.Identity.Engine), a.Identity.BrowserVersion, a.Identity.Driver, "1.52.0", a.Identity.SHA256).Identity
	const callers = 64
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted, rejected := 0, 0
	for i := 0; i < callers; i++ {
		report := want
		shouldAccept := i%2 == 0
		if !shouldAccept {
			report = stale
		}
		wg.Add(1)
		go func(report BrowserRuntimeHealth, shouldAccept bool) {
			defer wg.Done()
			<-start
			err := a.ValidateHealth(report)
			mu.Lock()
			defer mu.Unlock()
			if (err == nil) != shouldAccept {
				t.Errorf("health result err=%v, shouldAccept=%t", err, shouldAccept)
			}
			if err == nil {
				accepted++
			} else {
				rejected++
			}
		}(report, shouldAccept)
	}
	close(start)
	wg.Wait()
	if accepted != callers/2 || rejected != callers/2 {
		t.Fatalf("accepted=%d rejected=%d", accepted, rejected)
	}
}
