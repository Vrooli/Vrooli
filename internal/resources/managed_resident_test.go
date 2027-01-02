//go:build linux

package resources

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/capacity"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestManagedResidentLaunchRequiresFullGrant(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	t.Setenv(gpuOverrideEnvVar, "on")
	for _, resource := range []string{"whisper", "kokoro", "speaker-verification", "reranker"} {
		t.Run(resource, func(t *testing.T) {
			manifest, err := manifestpkg.Load(filepath.Join("..", "..", "resources", resource, "resource.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !hasManagedResident(manifest) {
				t.Fatalf("%s lacks a private admission boundary", resource)
			}
			if (resource == "kokoro" || resource == "speaker-verification") &&
				manifest.ManagedService.Artifact.EntryPath != "runtime/bin/python3.12" {
				t.Fatal("the managed launcher must use the pinned executable, since procfs resolves the python symlink")
			}
			controller := NewController(t.TempDir(), t.TempDir())
			refusal := &capacity.NoReclaimRefusal{}
			controller.admitCapacity = func(_ context.Context, opts capacity.AdmitOptions, _ func(context.Context) error) error {
				if !opts.NoReclaim || opts.ResourceName != resource {
					t.Fatalf("admission opts=%+v", opts)
				}
				return refusal
			}
			for _, action := range []string{brokerTransportStart, brokerTransportRestart} {
				err = controller.withManagedServiceCapacity(t.Context(), manifest, action, func(context.Context) error {
					t.Fatal("launched a GPU model without admission")
					return nil
				})
				if !errors.Is(err, refusal) {
					t.Fatalf("%s error=%v", action, err)
				}
			}
		})
	}
}

func TestManagedSpeakerCPUOverridesAutomaticCUDASelection(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	t.Setenv(gpuOverrideEnvVar, "off")
	manifest, err := manifestpkg.Load("../../resources/speaker-verification/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	controller := NewController(t.TempDir(), t.TempDir())
	controller.admitCapacity = func(context.Context, capacity.AdmitOptions, func(context.Context) error) error {
		t.Fatal("explicit CPU launch requested GPU admission")
		return nil
	}
	err = controller.withManagedServiceCapacity(t.Context(), manifest, brokerTransportRestart, func(ctx context.Context) error {
		backend, _, err := managedServiceSelectedBackend(ctx, manifest)
		if err != nil || backend != accel.BackendCPU {
			t.Fatalf("selected backend = %v, %v", backend, err)
		}
		env, err := managedServiceBackendEnvironment(ctx, manifest, []string{"SPEAKER_VERIFICATION_DEVICE=auto", "CUDA_VISIBLE_DEVICES=0"})
		if err != nil {
			return err
		}
		values := managedServiceEnvValues(env)
		if values["SPEAKER_VERIFICATION_DEVICE"] != "cpu" || values["CUDA_VISIBLE_DEVICES"] != "-1" {
			t.Fatalf("speaker CPU launch still permits CUDA: %v", env)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResidentCPUSwitchPreservesOnlyTheExactIdleRecord(t *testing.T) {
	ctx := t.Context()
	for _, state := range []string{"idle", "active", "protected", "ambiguous", "absent"} {
		t.Run(state, func(t *testing.T) {
			store, err := capacity.NewSQLiteStore(ctx, capacity.Config{DBPath: filepath.Join(t.TempDir(), "capacity.db")})
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			claim := capacity.CapacityClaim{
				OwnerKind: capacity.OwnerKindResource, OwnerID: "speaker-verification", ResourceKind: capacity.ResourceKindVRAM,
				AmountBytes: 2 << 30, PreferredBytes: 10 << 30, Protected: state == "protected",
				DegradeProfile: &capacity.DegradeProfile{Steps: []capacity.DegradeStep{{Label: "gpu", AmountBytes: 10 << 30}, {Label: "cpu"}}},
			}
			if state == "absent" {
				if err := recordResidentCPU(ctx, store, claim.OwnerID); err != nil {
					t.Fatal(err)
				}
				live, err := store.ListClaims(ctx, capacity.ClaimFilter{})
				if err != nil || len(live) != 0 {
					t.Fatalf("CPU created claims %+v, %v", live, err)
				}
				return
			}
			if state == "active" {
				claim.ActivityState = capacity.ActivityActive
			}
			before, err := store.CreateClaim(ctx, claim, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if state == "ambiguous" {
				if _, err := store.CreateClaim(ctx, claim, time.Minute); err != nil {
					t.Fatal(err)
				}
			}
			change := recordResidentCPU(ctx, store, claim.OwnerID)
			after, err := store.GetClaim(ctx, before.ClaimID)
			if err != nil {
				t.Fatal(err)
			}
			if state == "idle" {
				if change != nil || after.Status != capacity.StatusDegraded || after.AmountBytes != 0 || after.PreferredBytes != before.PreferredBytes || after.Generation != before.Generation+1 {
					t.Fatalf("verified placement did not retire GPU hold: %+v err=%v", after, change)
				}
			} else if change == nil || after.Generation != before.Generation || after.AmountBytes != before.AmountBytes {
				t.Fatalf("unsafe claim mutation: %+v err=%v", after, change)
			}
		})
	}
}

func TestRerankerCapacityUnloadKeepsWakeEdge(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "reranker-edge-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	defer withCompanionDir(t, func(string) (string, error) { return dir, nil })()
	ln, err := net.Listen("unix", filepath.Join(dir, "activity-edge.control.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var calls []string
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()
	manifest, err := manifestpkg.Load("../../resources/reranker/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range manifest.Companions {
		if err := os.WriteFile(filepath.Join(dir, c.Name+".pid"), []byte("999999999"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	err = unloadManagedResident(t.Context(), manifest, newManagedServiceSupervisor(filepath.Join(dir, "stopped.json"), filepath.Join(dir, "out.log")))
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(calls, []string{"/drain", "/resume"}) {
		t.Fatalf("edge calls=%v", calls)
	}
	if _, err := os.Stat(filepath.Join(dir, "activity-edge.pid")); err != nil {
		t.Fatalf("wake edge stopped: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "upstream-bridge.pid")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker bridge still tracked: %v", err)
	}
}
