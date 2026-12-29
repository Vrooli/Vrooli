//go:build linux

package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/accel"
	"github.com/vrooli/vrooli/internal/artifactlock"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestManagedKokoroVoiceCacheFollowsPlacement(t *testing.T) {
	manifest, err := manifestpkg.Load("../../resources/kokoro/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(home, "storage"))
	t.Setenv("VROOLI_RESOURCE_CACHE_ROOT", filepath.Join(home, "cache"))
	controller := NewController(t.TempDir(), home)
	paths, err := controller.StoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	root := paths.CacheDir
	if !strings.HasPrefix(root, home+string(filepath.Separator)) {
		t.Fatalf("cache must be inside test home, resolved %q", root)
	}
	manifest.ManagedService.Acquisition.Targets = manifest.ManagedService.Acquisition.Targets[:1]
	manifest.ManagedService.Acquisition.Targets[0].When = nil
	// The installed CUDA target's environment is the starting point for
	// both placements. The CPU override must also change the cached voice.
	render := func(backend accel.Backend) []string {
		t.Helper()
		ctx := context.WithValue(t.Context(), managedServiceBackendKey{}, managedServiceBackend{resource: manifest.Name, backend: backend})
		env, err := managedServiceRuntimeEnvironment(ctx, controller, manifest, filepath.Join(home, "artifact"), manifest.ManagedService.Artifact)
		if err != nil {
			t.Fatal(err)
		}
		return env
	}
	cuda, cpu := render(accel.BackendCUDA), render(accel.BackendCPU)
	gpuDir := managedServiceEnvValues(cuda)["TMPDIR"]
	values := managedServiceEnvValues(cpu)
	cpuDir := values["TMPDIR"]
	if gpuDir == cpuDir || filepath.Dir(gpuDir) != root || filepath.Dir(cpuDir) != root ||
		values["DEVICE_TYPE"] != "cpu" || values["USE_GPU"] != "false" || values["CUDA_VISIBLE_DEVICES"] != "-1" {
		t.Fatalf("unsafe Kokoro placement: GPU cache=%q CPU cache=%q device=%q useGPU=%q cuda=%q",
			gpuDir, cpuDir, values["DEVICE_TYPE"], values["USE_GPU"], values["CUDA_VISIBLE_DEVICES"])
	}
	const voice = "temp_voice_af_bella.pt"
	for _, env := range [][]string{cuda, cpu} {
		dir := managedServiceEnvValues(env)["TMPDIR"]
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rendering created %s: %v", dir, err)
		}
		if err := prepareManagedServiceTemp(manifest, env); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("directory %s: info=%v err=%v", dir, info, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("new placement inherited cached tensors or probes: entries=%v err=%v", entries, err)
		}
		if err := os.WriteFile(filepath.Join(dir, voice), []byte(managedServiceEnvValues(env)["DEVICE_TYPE"]), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareManagedServiceTemp(manifest, cuda); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(gpuDir, voice)); err != nil || string(got) != "cuda" {
		t.Fatalf("CPU placement altered the CUDA voice cache: %q err=%v", got, err)
	}
	if err := os.Rename(cpuDir, cpuDir+"-original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), cpuDir); err != nil {
		t.Fatal(err)
	}
	if err := prepareManagedServiceTemp(manifest, cpu); err == nil {
		t.Fatal("accepted a symlink as a private voice cache")
	}
	if _, err := managedServiceTempEnvironment(manifest, []string{"RESOURCE_CACHE_DIR=" + root}); err == nil {
		t.Fatal("accepted a voice cache without a resolved device")
	}
}

func TestManagedKokoroCapacityCallbackPreservesInstallation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(home, "storage"))
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(home, "artifacts"))
	t.Setenv("VROOLI_RESOURCE_DATA_ROOT", filepath.Join(home, "data"))
	t.Setenv("VROOLI_CAPACITY_DEGRADE", "1")
	t.Setenv("VROOLI_GPU", "off")
	controller := NewController(t.TempDir(), home)
	kokoro, err := manifestpkg.Load("../../resources/kokoro/resource.json")
	if err != nil {
		t.Fatal(err)
	}
	lock, err := artifactlock.LockPath("resource:" + kokoro.Name)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(lock, home+string(filepath.Separator)) {
		t.Skip("test requires an isolated user home for the artifact lock")
	}
	const installed = "CUDA installation"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(installed)))
	manifest := managedServiceTestManifest(digest)
	manifest.Name, manifest.ActivityNetwork = kokoro.Name, kokoro.ActivityNetwork
	manifest.ManagedService.Acquisition = &binaryfetch.Acquisition{
		Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
			URL: "https://example.invalid/never-fetch", SHA256: digest, ArtifactSHA256: digest, Layout: "file", Archive: "none",
		}},
	}
	path, err := managedServiceArtifactStorePath(controller, manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	paths, err := controller.StoragePaths(manifest.Name)
	if err != nil || !strings.HasPrefix(paths.DataDir, home+string(filepath.Separator)) {
		t.Fatalf("unisolated fixture data directory %q: %v", paths.DataDir, err)
	}
	manifest.ManagedService.DataArtifacts = kokoro.ManagedService.DataArtifacts[:1]
	data := &manifest.ManagedService.DataArtifacts[0]
	const weights = "model"
	data.Acquisition.Targets[0] = binaryfetch.AcquisitionTarget{
		URL: "https://example.invalid/never-fetch", Layout: "file", SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(weights))), DownloadBytes: int64(len(weights)),
	}
	model := filepath.Join(paths.DataDir, data.Path)
	if err := os.MkdirAll(filepath.Dir(model), 0o700); err != nil {
		t.Fatal(err)
	}
	contents := map[string]string{
		path: installed, managedServiceArtifactPendingPath(path): "pending update", installFactsPath(path): "original receipt",
		model: weights, model + ".sha256": "prior checksum receipt",
	}
	for name, data := range contents {
		if err := os.WriteFile(name, []byte(data), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []string{installed, "pending update"} {
		digest = fmt.Sprintf("%x", sha256.Sum256([]byte(target)))
		manifest.ManagedService.Acquisition.Targets[0].ArtifactSHA256 = digest
		err := ensureManagedServiceAcquiredArtifact(t.Context(), controller, manifest)
		if target == installed && err != nil {
			t.Fatalf("valid placement refused: %v", err)
		}
		if target != installed && (err == nil || !strings.Contains(err.Error(), "without replacing its installed artifact")) {
			t.Fatalf("callback must refuse a change of target: %v", err)
		}
		for name, want := range contents {
			if got, err := os.ReadFile(name); err != nil || string(got) != want {
				t.Fatalf("callback changed %s: %q, %v", name, got, err)
			}
		}
	}
	if err := os.Remove(model); err != nil {
		t.Fatal(err)
	}
	err = ensureManagedServiceDataArtifacts(t.Context(), controller, manifest)
	if err == nil || !strings.Contains(err.Error(), "without acquiring data artifact") {
		t.Fatalf("missing model must refuse CPU placement before draining: %v", err)
	}
	if _, err := os.Stat(model); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("callback acquired missing model: %v", err)
	}
}

func TestRequireManagedResidentEdgeChecksControllerAndPeer(t *testing.T) {
	for _, tc := range []struct {
		name, resource string
		pid            int
		accept         bool
	}{
		{"legacy", "", os.Getpid(), false},
		{"wrong resource", "whisper", os.Getpid(), false},
		{"unrelated peer", "kokoro", os.Getppid(), false},
		{"upgraded", "kokoro", os.Getpid(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "koko-edge-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			defer withCompanionDir(t, func(string) (string, error) { return dir, nil })()
			if err := os.WriteFile(filepath.Join(dir, "activity-edge.pid"), []byte(strconv.Itoa(tc.pid)), 0o600); err != nil {
				t.Fatal(err)
			}
			ln, err := net.Listen("unix", filepath.Join(dir, "activity-edge.control.sock"))
			if err != nil {
				t.Fatal(err)
			}
			server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/ready" {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				w.Header().Set("X-Vrooli-Resident-Admission", tc.resource)
				w.WriteHeader(http.StatusNoContent)
			})}
			go func() { _ = server.Serve(ln) }()
			defer server.Close()
			err = RequireManagedResidentEdge(t.Context(), "kokoro")
			if (err == nil) != tc.accept {
				t.Fatalf("edge admission allowed=%v err=%v", tc.accept, err)
			}
		})
	}
}
