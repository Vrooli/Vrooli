package resources

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorstate"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestKokoroAcquisitionFollowsOperatorCPUPreference(t *testing.T) {
	manifest, err := manifestpkg.Load("../../resources/kokoro/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ preference, compute, wantDevice string }{
		{operatorstate.AccelPreferenceForceCPU, "8.9", "cpu"},
		{operatorstate.AccelPreferenceAuto, "8.9", "cuda"},
		{operatorstate.AccelPreferencePreferGPU, "8.6", "cpu"},
		{operatorstate.AccelPreferenceAuto, "", "cpu"},
	} {
		t.Run(tc.preference+"/"+tc.compute, func(t *testing.T) {
			facts := binaryfetch.Facts{"os": "linux", "arch": "amd64", binaryfetch.FactOperatorAccelPreference: tc.preference}
			if tc.compute != "" {
				facts["gpu.cuda_compute"] = tc.compute
			}
			target, err := manifest.ManagedService.Acquisition.Resolve(facts)
			if err != nil || target.RuntimeEnv["DEVICE_TYPE"] != tc.wantDevice {
				t.Fatalf("selected device = %q, error = %v, want %q", target.RuntimeEnv["DEVICE_TYPE"], err, tc.wantDevice)
			}
		})
	}
}

func TestManagedKokoroOperatorCPUStartSkipsVRAMAndUsesCPUArtifact(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("Kokoro executable targets Linux amd64")
	}
	t.Setenv(gpuOverrideEnvVar, "auto")
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	manifest, err := manifestpkg.Load("../../resources/kokoro/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	root := projectRootForResourcesTest(t)
	statePath := filepath.Join(t.TempDir(), operatorstate.StateFile)
	controller := NewController(root, t.TempDir())
	controller.operatorState = operatorstate.New(operatorstate.Config{RepoRoot: root,
		StatePath: func(context.Context) (string, error) { return statePath, nil },
	})
	if _, err := controller.operatorState.Apply(t.Context(), []byte(`{"accel_preference":"force_cpu"}`)); err != nil {
		t.Fatal(err)
	}
	controller.admitCapacity = func(context.Context, capacity.AdmitOptions, func(context.Context) error) error {
		t.Fatal("CPU start requested VRAM admission")
		return nil
	}
	launches := 0
	err = controller.withManagedServiceCapacity(t.Context(), manifest, brokerTransportStart, func(ctx context.Context) error {
		launches++
		backend, _, err := managedServiceSelectedBackend(ctx, manifest)
		if err != nil || backend != accel.BackendCPU {
			t.Fatalf("launch backend = %v, err = %v", backend, err)
		}
		target, facts, err := controller.managedServiceAcquisitionTargetWithFacts(ctx, manifest)
		if err != nil || target.RuntimeEnv["DEVICE_TYPE"] != "cpu" || facts[binaryfetch.FactOperatorAccelPreference] != operatorstate.AccelPreferenceForceCPU {
			t.Fatalf("launch artifact device = %q, preference = %q, err = %v", target.RuntimeEnv["DEVICE_TYPE"], facts[binaryfetch.FactOperatorAccelPreference], err)
		}
		return nil
	})
	if err != nil || launches != 1 {
		t.Fatalf("CPU start launches = %d, err = %v", launches, err)
	}
	if _, err := controller.operatorState.Apply(t.Context(), []byte(`{"accel_preference":"auto"}`)); err != nil {
		t.Fatal(err)
	}
	// An automatic fallback and an explicit one-shot CPU start must not
	// change the pinned installation or the facts autoheal sees later.
	fallback := context.WithValue(t.Context(), managedServiceBackendKey{}, managedServiceBackend{resource: manifest.Name, backend: accel.BackendCPU})
	for _, override := range []string{"auto", "off", "on"} {
		t.Setenv(gpuOverrideEnvVar, override)
		_, facts, err := controller.managedServiceAcquisitionTargetWithFacts(fallback, manifest)
		if err != nil || facts[binaryfetch.FactOperatorAccelPreference] != operatorstate.AccelPreferenceAuto {
			t.Fatalf("VROOLI_GPU=%s changed recorded preference to %q, err = %v", override, facts[binaryfetch.FactOperatorAccelPreference], err)
		}
		facts = controller.AcquisitionFactsWithOperatorPreference(fallback, binaryfetch.Facts{"os": "linux", "arch": "amd64", "gpu.cuda_compute": "8.9"})
		target, err := manifest.ManagedService.Acquisition.Resolve(facts)
		if err != nil || target.RuntimeEnv["DEVICE_TYPE"] != "cuda" {
			t.Fatalf("VROOLI_GPU=%s changed eligible installation to %q, err = %v", override, target.RuntimeEnv["DEVICE_TYPE"], err)
		}
	}
}

func TestManagedServiceBackendArgumentsFollowSelectedBackend(t *testing.T) {
	manifest, err := manifestpkg.Load("../../resources/whisper/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_GPU", "off")
	got, err := managedServiceBackendArguments(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, []string{"--no-gpu"}) {
		t.Fatalf("CPU backend argv = %#v", got)
	}
	t.Setenv("VROOLI_GPU", "on")
	got, err = managedServiceBackendArguments(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("Vulkan backend inherited CPU argv: %#v", got)
	}
}

func TestManagedWhisperCPUPlacementAfterNoReclaimRefusal(t *testing.T) {
	manifest, err := manifestpkg.Load("../../resources/whisper/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	manifest.Name += "-admission-fixture"
	previousFacts := accelFactSource
	accelFactSource = accel.StaticFactSource{Inventory: hostinventory.Snapshot{VulkanICDs: []string{"vulkan.json"}}}
	t.Cleanup(func() { accelFactSource = previousFacts })
	controller := NewController(t.TempDir(), t.TempDir())
	controller.NoReclaim = true
	for _, tc := range []struct {
		name       string
		override   string
		admission  error
		wantAdmits int
		wantLaunch bool
	}{
		{name: "explicit CPU", override: "off", wantLaunch: true},
		{name: "automatic fallback", admission: &capacity.NoReclaimRefusal{Verdict: capacity.Verdict{Reason: "no matching GPU"}}, wantAdmits: 1, wantLaunch: true},
		{name: "forced GPU refusal", override: "on", admission: &capacity.NoReclaimRefusal{}, wantAdmits: 1},
		{name: "ledger failure", admission: errors.New("claim ledger unavailable"), wantAdmits: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gpuOverrideEnvVar, tc.override)
			admits, launches := 0, 0
			controller.admitCapacity = func(_ context.Context, opts capacity.AdmitOptions, _ func(context.Context) error) error {
				admits++
				if !opts.NoReclaim {
					t.Error("GPU admission lost no-reclaim request")
				}
				return tc.admission
			}
			err := controller.withManagedServiceCapacity(t.Context(), manifest, brokerTransportStart, func(ctx context.Context) error {
				launches++
				args, err := managedServiceLaunchArguments(ctx, manifest, []string{"WHISPER_MODEL_PATH=/models/small.bin", "RESOURCE_PORT_UPSTREAM=18090"})
				if err != nil || !reflect.DeepEqual(args, []string{"-m", "/models/small.bin", "-t", "12", "--suppress-nst", "--host", "127.0.0.1", "--port", "18090", "--inference-path", "/inference", "--no-gpu"}) {
					t.Fatalf("rendered CPU launch argv = %v, error = %v", args, err)
				}
				return nil
			})
			if admits != tc.wantAdmits || (launches == 1) != tc.wantLaunch || (!tc.wantLaunch && !errors.Is(err, tc.admission)) || (tc.wantLaunch && err != nil) {
				t.Fatalf("admission calls = %d, launches = %d, error = %v", admits, launches, err)
			}
		})
	}
	t.Setenv(gpuOverrideEnvVar, "off")
	ctx := context.WithValue(t.Context(), reuseCapacityClaimContextKey{}, "exact-owner-reservation")
	err = controller.withManagedServiceCapacity(ctx, manifest, brokerTransportStart, func(context.Context) error {
		t.Fatal("CPU placement accepted a VRAM claim")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "cannot reuse a VRAM claim") {
		t.Fatalf("CPU claim reuse = %v", err)
	}
}
