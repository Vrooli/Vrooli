package resources

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/artifactlock"
	capacityengine "github.com/vrooli/vrooli/internal/capacity"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	"github.com/vrooli/vrooli/packages/capacity"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func newManagedDataTestController(t *testing.T, root string) (*Controller, *capacity.Broker) {
	t.Helper()
	floor := int64(0)
	store, err := capacityengine.NewSQLiteStore(t.Context(), capacityengine.Config{
		DBPath: filepath.Join(t.TempDir(), "capacity.db"), MinimumDiskFloorBytes: &floor,
	})
	if err != nil {
		t.Fatal(err)
	}
	broker := capacity.NewBrokerWithSource(store, nil)
	t.Cleanup(func() { _ = broker.Close() })
	controller := NewController(root, t.TempDir())
	controller.managedDataDiskAdmitter = broker
	return controller, broker
}

func TestDataArtifactCopyFailurePreservesInstalledBytes(t *testing.T) {
	directory := t.TempDir()
	destination := filepath.Join(directory, "weights.bin")
	if err := os.WriteFile(destination, []byte("verified installed weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory opens successfully but fails during the streamed read.
	if err := copyDataArtifact(t.Context(), t.TempDir(), destination, 10); err == nil {
		t.Fatal("expected the failed source read to reject publication")
	}
	got, err := os.ReadFile(destination)
	if err != nil || string(got) != "verified installed weights" {
		t.Fatalf("installed bytes changed after failure: %q, %v", got, err)
	}
	staging, err := filepath.Glob(filepath.Join(directory, ".data-artifact-*"))
	if err != nil || len(staging) != 0 {
		t.Fatalf("failed copy left temporary files: %v, %v", staging, err)
	}
}

func TestDataGroupsDoNotDownloadUnusedOrRetiredProfilesOnOrdinarySetup(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	root := t.TempDir()
	controller, broker := newManagedDataTestController(t, root)
	var mu sync.Mutex
	calls := map[string]int{}
	body := []byte("pinned-model-fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls[r.URL.Path]++
		mu.Unlock()
		w.Write(body)
	}))
	defer server.Close()
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	manifest.Name = "data-groups-fixture"
	manifest.ManagedService.MinimumDataGroups = 1
	manifest.ManagedService.ProviderPolicy.AllowedModes = []resourcedeployment.ProviderMode{resourcedeployment.ProviderManagedPrivate}
	manifest.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	for _, group := range []string{"first", "second"} {
		manifest.ManagedService.DataArtifacts = append(manifest.ManagedService.DataArtifacts, resourcedeployment.ManagedServiceDataArtifact{Name: group, SizeBytes: int64(len(body)), Path: "models/" + group + "/weights.bin", Group: group, AcquisitionMode: "on-demand", Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: server.URL + "/" + group, SHA256: fmt.Sprintf("%x", sha256.Sum256(body)), Layout: "file"}}}})
	}
	writeResourceManifest(t, root, manifest.Name, manifest)
	if err := verifyManagedServiceDataGroupAvailability(t.Context(), manifest); err == nil || !strings.Contains(err.Error(), "resource acquisition data") {
		t.Fatalf("missing group did not fail promptly: %v", err)
	}
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatal("ordinary setup downloaded optional data", calls)
	}
	count, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "first")
	if err != nil || count != 1 {
		t.Fatalf("acquire first=%d %v", count, err)
	}
	receipts, err := broker.ListDiskJobs(t.Context(), "resource:"+manifest.Name, false)
	if err != nil || len(receipts) != 1 || !receipts[0].CleanupVerified || len(receipts[0].Paths) != 1 || receipts[0].Paths[0].PeakBytes != int64(len(body))+managedDataFileOverhead {
		t.Fatalf("data disk receipts = %+v, %v", receipts, err)
	}
	if err := verifyManagedServiceDataGroupAvailability(t.Context(), manifest); err != nil {
		t.Fatal("acquired group unavailable", err)
	}
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(paths.DataDir, "models/first/weights.bin")
	if _, err := os.Stat(first); err != nil {
		t.Fatal(err)
	}
	if calls["/first"] != 1 || calls["/second"] != 0 {
		t.Fatal("downloaded unselected group", calls)
	}
	if err := verifyManagedRestartDataGroups(t.Context(), controller, manifest); err != nil {
		t.Fatalf("verified data failed restart preflight: %v", err)
	}
	if err := os.WriteFile(first, bytes.Repeat([]byte{'x'}, len(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyManagedRestartDataGroups(t.Context(), controller, manifest); err == nil || !strings.Contains(err.Error(), `verify data group "first" artifact "first": artifact checksum mismatch`) {
		t.Fatalf("same-size corruption did not identify the failing group and artifact: %v", err)
	}
	if err := os.WriteFile(first, []byte("truncated"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyManagedServiceDataGroupAvailability(t.Context(), manifest); err == nil {
		t.Fatal("truncated data group passed quick preflight")
	}

	// A retention sweep removes an unused bundle. The next normal start/install
	// must leave it absent rather than undoing the disk policy with a download.
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Fatal("ordinary setup restored retired data", err)
	}
	count, err = controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "second")
	if err != nil || count != 1 || calls["/first"] != 1 || calls["/second"] != 1 {
		t.Fatalf("selected acquisition=%d %v calls=%v", count, err, calls)
	}
	if _, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "unknown"); err == nil {
		t.Fatal("unknown group accepted")
	}
	release, err := artifactlock.AcquireContext(t.Context(), "resource-data:"+manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := controller.AcquireManagedServiceDataGroup(ctx, manifest.Name, "first"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("group bypassed shared data fence: %v", err)
	}
	lifecycleCtx, stopLifecycle := context.WithTimeout(t.Context(), time.Second)
	defer stopLifecycle()
	unlock, err := acquireManagedServiceLifecycleLock(lifecycleCtx, manifest.Name)
	if err != nil {
		t.Fatal("failed data acquisition stranded lifecycle ownership", err)
	}
	unlock()
}

func TestDataGroupDirectoryVerifiesArchiveAndExtractedTreeSeparately(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	want := bytes.Repeat([]byte("token fixture "), 200)
	archiveBytes := makeDataGroupTarGz(t, "kroko/tokens.txt", want)
	archiveSHA := fmt.Sprintf("%x", sha256.Sum256(archiveBytes))
	tree := t.TempDir()
	if err := os.WriteFile(filepath.Join(tree, "tokens.txt"), want, 0o644); err != nil {
		t.Fatal(err)
	}
	treeSHA, err := binaryfetch.TreeDigest(tree)
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write(archiveBytes)
	}))
	defer server.Close()

	root := t.TempDir()
	controller, _ := newManagedDataTestController(t, root)
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	manifest.Name = "data-tree-fixture"
	manifest.ManagedService.MinimumDataGroups = 1
	manifest.ManagedService.ProviderPolicy.AllowedModes = []resourcedeployment.ProviderMode{resourcedeployment.ProviderManagedPrivate}
	manifest.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	manifest.ManagedService.DataArtifacts = []resourcedeployment.ManagedServiceDataArtifact{{
		Name: "kroko-model", Path: "models/asr", Group: "kroko", AcquisitionMode: "on-demand",
		Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
			URL: server.URL, SHA256: archiveSHA, ArtifactSHA256: treeSHA, Archive: "tar.gz",
			Layout: "dir", BinPath: "kroko/tokens.txt", Mode: "0644",
			DownloadBytes: int64(len(archiveBytes)), MaxExpandedBytes: 4096, MaxEntries: 4,
		}}},
	}}
	writeResourceManifest(t, root, manifest.Name, manifest)
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	otherModelPath := filepath.Join(paths.DataDir, "models/asr/sherpa-onnx-streaming-zipformer-en-2023-06-26/tokens.txt")
	if err := os.MkdirAll(filepath.Dir(otherModelPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherModelPath, []byte("existing default model"), 0o600); err != nil {
		t.Fatal(err)
	}

	if count, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "kroko"); err != nil || count != 1 {
		t.Fatalf("first acquisition = %d, %v", count, err)
	}
	if count, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "kroko"); err != nil || count != 1 {
		t.Fatalf("repeat acquisition = %d, %v", count, err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("download requests after idempotent retry = %d, want 1", got)
	}
	if err := verifyManagedRestartDataGroups(t.Context(), controller, manifest); err != nil {
		t.Fatalf("valid extracted tree failed restart preflight: %v", err)
	}

	tokenPath := filepath.Join(paths.DataDir, "models/asr/kroko/tokens.txt")
	otherModel, err := os.ReadFile(otherModelPath)
	if err != nil || string(otherModel) != "existing default model" {
		t.Fatalf("co-located default model changed: %q, %v", otherModel, err)
	}
	if err := os.WriteFile(tokenPath, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyManagedRestartDataGroups(t.Context(), controller, manifest); err == nil {
		t.Fatal("corrupt extracted tree passed restart preflight")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("restart preflight initiated a download: %d requests, want 1", got)
	}
	if count, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, "kroko"); err != nil || count != 1 {
		t.Fatalf("repair acquisition = %d, %v", count, err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("download requests after tree corruption = %d, want 2", got)
	}
	got, err := os.ReadFile(tokenPath)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("extracted file after repair = %q, %v", got, err)
	}
	if err := verifyManagedRestartDataGroups(t.Context(), controller, manifest); err != nil {
		t.Fatalf("repaired tree failed restart preflight: %v", err)
	}
	if info, err := os.Stat(tokenPath); err != nil || info.Mode().Perm()&0o111 != 0 {
		t.Fatalf("installed model data must be non-executable: %v, %v", info, err)
	}
}

func makeDataGroupTarGz(t *testing.T, name string, contents []byte) []byte {
	t.Helper()
	var archive bytes.Buffer
	compressed := gzip.NewWriter(&archive)
	writer := tar.NewWriter(compressed)
	if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(contents)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(contents); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}

type managedDataAdmissionFunc func(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)

func (f managedDataAdmissionFunc) ReserveDiskJob(ctx context.Context, req capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
	return f(ctx, req)
}

func TestManagedDataAdmitsWholeGroupBeforeDownloading(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	body := []byte("bundle shard")
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			return
		}
		gets.Add(1)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	controller, broker := newManagedDataTestController(t, t.TempDir())
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	for _, filename := range []string{"one.bin", "two.bin"} {
		manifest.ManagedService.DataArtifacts = append(manifest.ManagedService.DataArtifacts, resourcedeployment.ManagedServiceDataArtifact{
			Name: filename, Path: "models/bundle/" + filename,
			Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: server.URL, SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}}},
		})
	}
	// One shard declares its size, and the legacy shard uses the read-only HEAD.
	manifest.ManagedService.DataArtifacts[0].SizeBytes = int64(len(body))
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(paths.DataDir, "models", "bundle")
	controller.managedDataDiskAdmitter = managedDataAdmissionFunc(func(_ context.Context, req capacity.DiskJobRequest) (capacity.DiskJobLease, error) {
		if len(req.Paths) != 1 || req.Paths[0].Path != parent || req.Paths[0].PeakBytes != 2*(int64(len(body))+managedDataFileOverhead) {
			t.Fatalf("group admission paths = %+v", req.Paths)
		}
		return nil, capacity.ErrDiskAdmissionDenied
	})
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); !errors.Is(err, capacity.ErrDiskAdmissionDenied) {
		t.Fatalf("expected shared disk denial, got %v", err)
	}
	if _, err := os.Lstat(parent); !os.IsNotExist(err) || gets.Load() != 0 {
		t.Fatalf("denied group began staging: parent error %v, GET count %d", err, gets.Load())
	}
	controller.managedDataDiskAdmitter = broker
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); err != nil {
		t.Fatal(err)
	}
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); err != nil || gets.Load() != 2 {
		t.Fatalf("verified retry fetched model bytes: err %v, GET count %d", err, gets.Load())
	}
}

func TestManagedDataOversizedResponsePreservesInstalledBytesAndCompletesCleanup(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	t.Setenv("TMPDIR", t.TempDir())
	controller, broker := newManagedDataTestController(t, t.TempDir())
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	parent := filepath.Join(paths.DataDir, "models")
	file := filepath.Join(parent, "weights.bin")
	if err := os.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("previous weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if dirs, err := filepath.Glob(filepath.Join(parent, ".managed-data-*", "binaryfetch-*")); err != nil || len(dirs) != 1 {
			t.Errorf("download temp is outside admitted destination: %v, %v", dirs, err)
		}
		w.(http.Flusher).Flush() // omit Content-Length to exercise the bounded stream
		_, _ = w.Write([]byte("weights followed by unexpected additional data"))
	}))
	defer server.Close()
	manifest.ManagedService.DataArtifacts = []resourcedeployment.ManagedServiceDataArtifact{{
		Name: "weights", Path: "models/weights.bin", SizeBytes: 7,
		Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: server.URL, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("weights")))}}},
	}}
	if err := ensureManagedServiceDataArtifacts(t.Context(), controller, manifest); err == nil || !strings.Contains(err.Error(), "exceeds 7 bytes") {
		t.Fatalf("oversized response = %v", err)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "previous weights" {
		t.Fatalf("installed weights after failed acquisition = %q, %v", got, err)
	}
	if dirs, err := filepath.Glob(filepath.Join(parent, ".managed-data-*")); err != nil || len(dirs) != 0 {
		t.Fatalf("failed acquisition left scratch: %v, %v", dirs, err)
	}
	receipts, err := broker.ListDiskJobs(t.Context(), "resource:"+manifest.Name, false)
	if err != nil || len(receipts) != 1 || !receipts[0].CleanupVerified {
		t.Fatalf("cleanup receipt = %+v, %v", receipts, err)
	}
}

func TestManagedDataSonggenGroupsPlanFromDeclaredSizesWithoutNetwork(t *testing.T) {
	manifest, err := manifestpkg.Load(filepath.Join("..", "..", "resources", "songgen", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	priorClient := binaryfetch.HTTPClient
	binaryfetch.HTTPClient = &http.Client{Transport: gatedRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("Songgen planning must use declared sizes")
	})}
	t.Cleanup(func() { binaryfetch.HTTPClient = priorClient })
	for _, group := range []string{"minimax-music3-nf4", "heartmula-3b", "yue2-q8"} {
		t.Run(group, func(t *testing.T) {
			declared := selectDataArtifacts(manifest, group)
			if len(declared) == 0 {
				t.Fatal("empty model group")
			}
			planned, err := planManagedDataArtifacts(t.Context(), t.TempDir(), manifest, t.TempDir(), declared, nil)
			if err != nil || len(planned) != len(declared) {
				t.Fatalf("size plan includes %d of %d artifacts: %v", len(planned), len(declared), err)
			}
			paths, err := managedDataDiskPaths(planned)
			if err != nil {
				t.Fatal(err)
			}
			var reserved, expected int64
			for _, path := range paths {
				reserved += path.PeakBytes
			}
			for _, artifact := range declared {
				expected += artifact.SizeBytes + managedDataFileOverhead
			}
			if reserved != expected {
				t.Fatalf("model peak = %d bytes, want %d", reserved, expected)
			}
		})
	}
}

type lapsedManagedDataLease struct{ capacity.DiskJobLease }

func (lapsedManagedDataLease) Heartbeat(context.Context) error { return capacity.ErrDiskLeaseLapsed }

func (lapsedManagedDataLease) Reservation() capacity.DiskJobReceipt {
	return capacity.DiskJobReceipt{ID: "lapsed-fixture"}
}

func TestManagedDataLeaseFailureCancelsWrites(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	workCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	done := make(chan struct{})
	go heartbeatManagedDataLease(workCtx, lapsedManagedDataLease{}, stop, done, time.Millisecond)
	<-done
	if err := context.Cause(workCtx); !errors.Is(err, capacity.ErrDiskLeaseLapsed) || !strings.Contains(err.Error(), "lapsed-fixture") {
		t.Fatalf("lost lease left producer active: %v", err)
	}
}

func TestManagedDataTTSFreshDataPlansWithoutNetwork(t *testing.T) {
	priorClient := binaryfetch.HTTPClient
	binaryfetch.HTTPClient = &http.Client{Transport: gatedRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("TTS fresh data planning must use declared sizes")
	})}
	t.Cleanup(func() { binaryfetch.HTTPClient = priorClient })
	for _, resource := range []string{"kale-tts", "kokoro"} {
		t.Run(resource, func(t *testing.T) {
			manifest, err := manifestpkg.Load(filepath.Join("..", "..", "resources", resource, "resource.json"))
			if err != nil {
				t.Fatal(err)
			}
			declarations := selectDataArtifacts(manifest, "")
			if len(declarations) == 0 {
				t.Fatal("no required TTS data")
			}
			plans, err := planManagedDataArtifacts(t.Context(), t.TempDir(), manifest, t.TempDir(), declarations, nil)
			if err != nil || len(plans) != len(declarations) {
				t.Fatalf("planned %d of %d artifacts: %v", len(plans), len(declarations), err)
			}
			paths, err := managedDataDiskPaths(plans)
			if err != nil {
				t.Fatal(err)
			}
			var estimated, reserved int64
			for _, declaration := range declarations {
				target, err := declaration.Acquisition.Resolve(nil)
				if err != nil || target.DownloadBytes <= 0 {
					t.Fatalf("%s lacks a pinned size: %v", declaration.Name, err)
				}
				estimated += target.DownloadBytes + managedDataFileOverhead
			}
			for _, path := range paths {
				reserved += path.PeakBytes
			}
			if reserved != estimated {
				t.Fatalf("reservation = %d bytes, want %d", reserved, estimated)
			}
		})
	}
}

func TestManagedDataWhisperVariantsPlanOffline(t *testing.T) {
	manifest, err := manifestpkg.Load(filepath.Join("..", "..", "resources", "whisper", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	priorClient := binaryfetch.HTTPClient
	binaryfetch.HTTPClient = &http.Client{Transport: gatedRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("Whisper model planning must use declared sizes")
	})}
	t.Cleanup(func() { binaryfetch.HTTPClient = priorClient })

	for _, variant := range []struct {
		group string
		name  string
		bytes int64
	}{
		{"", "small-model", 487601967},
		{"small-q5-1-model", "small-q5-1-model", 190085487},
		{"base-model", "base-model", 147951465},
		{"base-q5-1-model", "base-q5-1-model", 59707625},
		{"tiny-model", "tiny-model", 77691713},
		{"medium-model", "medium-model", 1533763059},
		{"turbo-model", "turbo-model", 1624555275},
	} {
		t.Run(variant.name, func(t *testing.T) {
			declared := selectDataArtifacts(manifest, variant.group)
			if len(declared) != 1 || declared[0].Name != variant.name {
				t.Fatalf("unexpected data group %q: %+v", variant.group, declared)
			}
			plans, err := planManagedDataArtifacts(t.Context(), t.TempDir(), manifest, t.TempDir(), declared, nil)
			if err != nil {
				t.Fatal(err)
			}
			paths, err := managedDataDiskPaths(plans)
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) != 1 || paths[0].PeakBytes != variant.bytes+managedDataFileOverhead {
				t.Fatalf("unexpected reservation for %d payload bytes: %+v", variant.bytes, paths)
			}
		})
	}
}

func TestManagedDataOrukeetIsOnDemandAndPlansOffline(t *testing.T) {
	manifest, err := manifestpkg.Load(filepath.Join("..", "..", "resources", "sherpa-onnx", "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, artifact := range selectDataArtifacts(manifest, "") {
		if artifact.Name == "orukeet-r3-int8" {
			t.Fatal("ordinary setup must not select Orukeet")
		}
	}
	priorClient := binaryfetch.HTTPClient
	binaryfetch.HTTPClient = &http.Client{Transport: gatedRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("Orukeet must plan from declared bounds")
	})}
	t.Cleanup(func() { binaryfetch.HTTPClient = priorClient })

	declared := selectDataArtifacts(manifest, "orukeet-r3-int8")
	if len(declared) != 1 {
		t.Fatalf("Orukeet data group has %d artifacts, want one", len(declared))
	}
	planned, err := planManagedDataArtifacts(t.Context(), t.TempDir(), manifest, t.TempDir(), declared, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := managedDataDiskPaths(planned)
	if err != nil {
		t.Fatal(err)
	}
	var reservation int64
	for _, path := range paths {
		reservation += path.PeakBytes
	}
	if reservation != 1158558457 {
		t.Fatalf("Orukeet reservation = %d bytes, want 1158558457", reservation)
	}
}

func TestFreshManagedDataPreviewRejectsUnpinnedSizeBeforeNetwork(t *testing.T) {
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	priorClient := binaryfetch.HTTPClient
	var requests atomic.Int32
	binaryfetch.HTTPClient = &http.Client{Transport: gatedRoundTrip(func(*http.Request) (*http.Response, error) {
		requests.Add(1)
		return nil, errors.New("fresh preview must stay offline")
	})}
	t.Cleanup(func() { binaryfetch.HTTPClient = priorClient })
	directory := t.TempDir()
	artifact := resourcedeployment.ManagedServiceDataArtifact{
		Name: "unpinned", Path: "models/unpinned",
		Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
			URL: "https://example.com/data", SHA256: strings.Repeat("a", 64), Layout: "file",
		}}},
	}
	_, err := planManagedDataArtifactsWithMode(t.Context(), directory, manifest, directory,
		[]resourcedeployment.ManagedServiceDataArtifact{artifact}, nil, managedDataFreshPreview)
	if err == nil || !strings.Contains(err.Error(), "requires a declared download size") || requests.Load() != 0 {
		t.Fatalf("fresh preview error %v, HTTP requests %d", err, requests.Load())
	}
}

func TestManagedCompressedDataGroupResumesVerifiedFiles(t *testing.T) {
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", t.TempDir())
	root := t.TempDir()
	controller, _ := newManagedDataTestController(t, root)
	manifest := managedServiceTestManifest(strings.Repeat("a", 64))
	manifest.Name = "compressed-model-fixture"
	manifest.ManagedService.ProviderPolicy.AllowedModes = []resourcedeployment.ProviderMode{resourcedeployment.ProviderManagedPrivate}
	manifest.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	const group = "offline"
	encoder, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()

	graph, tokens := []byte("synthetic graph data"), []byte("a 0\n")
	graphWire, tokensWire := encoder.EncodeAll(graph, nil), encoder.EncodeAll(tokens, nil)
	var graphGets, tokenGets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/graph":
			graphGets.Add(1)
			_, _ = w.Write(graphWire)
		case "/tokens":
			if tokenGets.Add(1) == 1 {
				// Keep the declared size while violating the compressed digest.
				_, _ = w.Write(make([]byte, len(tokensWire)))
				return
			}
			_, _ = w.Write(tokensWire)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	for _, fixture := range []struct {
		name        string
		plain, wire []byte
	}{
		{"graph", graph, graphWire},
		{"tokens", tokens, tokensWire},
	} {
		manifest.ManagedService.DataArtifacts = append(manifest.ManagedService.DataArtifacts, resourcedeployment.ManagedServiceDataArtifact{
			Name: fixture.name, Path: "models/offline/" + fixture.name, Group: group, AcquisitionMode: "on-demand",
			Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
				URL: server.URL + "/" + fixture.name, Archive: binaryfetch.SingleZstdFile, Layout: "file",
				SHA256: fmt.Sprintf("%x", sha256.Sum256(fixture.wire)), ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(fixture.plain)),
				DownloadBytes: int64(len(fixture.wire)), MaxExpandedBytes: int64(len(fixture.plain)), MaxEntries: 1,
			}}},
		})
	}
	writeResourceManifest(t, root, manifest.Name, manifest)
	paths, err := resourceStoragePaths(manifest.Name)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := controller.PreviewManagedServiceDataGroup(t.Context(), manifest.Name, group)
	if err != nil || preview.Artifacts != 2 || len(preview.Paths) != 1 || preview.Paths[0].PeakBytes <= 0 {
		t.Fatalf("fresh compressed data preview: %+v, %v", preview, err)
	}
	if _, err := os.Stat(preview.Paths[0].Path); !os.IsNotExist(err) || graphGets.Load() != 0 || tokenGets.Load() != 0 {
		t.Fatalf("fresh preview wrote data or accessed network: %v, counts %d/%d", err, graphGets.Load(), tokenGets.Load())
	}
	if _, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, group); !errors.Is(err, binaryfetch.ErrChecksumMismatch) {
		t.Fatalf("first acquisition got %v, want compressed checksum failure", err)
	}
	modelDir := filepath.Join(paths.DataDir, "models", "offline")
	if _, err := os.Stat(filepath.Join(modelDir, "tokens")); !os.IsNotExist(err) {
		t.Fatalf("unverified tokenizer was published: %v", err)
	}
	graphReceipt := filepath.Join(modelDir, "graph.sha256")
	if err := os.Remove(graphReceipt); err != nil {
		t.Fatal(err)
	}
	reuse, err := controller.PreviewManagedServiceDataGroupReuse(t.Context(), manifest.Name, group)
	if err != nil || reuse.Artifacts != 1 || len(reuse.Paths) != 1 || reuse.Paths[0].PeakBytes >= preview.Paths[0].PeakBytes {
		t.Fatalf("partial reuse preview: %+v, %v", reuse, err)
	}
	if _, err := os.Stat(graphReceipt); !os.IsNotExist(err) || graphGets.Load() != 1 || tokenGets.Load() != 1 {
		t.Fatalf("reuse preview wrote a receipt or accessed network: %v, counts %d/%d", err, graphGets.Load(), tokenGets.Load())
	}
	if count, err := controller.AcquireManagedServiceDataGroup(t.Context(), manifest.Name, group); err != nil || count != 2 {
		t.Fatalf("retry acquired %d artifacts: %v", count, err)
	}
	reuse, err = controller.PreviewManagedServiceDataGroupReuse(t.Context(), manifest.Name, group)
	if err != nil || reuse.Artifacts != 0 || len(reuse.Paths) != 0 {
		t.Fatalf("complete reuse preview: %+v, %v", reuse, err)
	}
	for name, expected := range map[string][]byte{"graph": graph, "tokens": tokens} {
		got, err := os.ReadFile(filepath.Join(modelDir, name))
		if err != nil || !bytes.Equal(got, expected) {
			t.Fatalf("installed %s = %q, %v", name, got, err)
		}
	}
	if graphGets.Load() != 1 || tokenGets.Load() != 2 {
		t.Fatalf("GET counts graph=%d tokens=%d", graphGets.Load(), tokenGets.Load())
	}
}

func TestManagedDataRejectsPrivateRunnerStorageBeforeAcquisition(t *testing.T) {
	runtimeRoot := filepath.Join(t.TempDir(), "runtime")
	t.Setenv("VROOLI_AGENT_RUNTIME_ROOT", runtimeRoot)
	dataRoot := filepath.Join(runtimeRoot, "opencode-data", "vrooli", "resources", "speech")
	// Missing acquisition data would otherwise reach the artifact planner.
	declarations := []resourcedeployment.ManagedServiceDataArtifact{{Name: "weights"}}
	for _, mode := range []managedDataPlanMode{managedDataFreshPreview, managedDataReusePreview, managedDataAcquire} {
		for _, bad := range []string{runtimeRoot, dataRoot} {
			_, err := planManagedDataArtifactsWithMode(t.Context(), "", ResourceManifest{Name: "speech"}, bad, declarations, nil, mode)
			if err == nil || !strings.Contains(err.Error(), "private agent runtime") {
				t.Fatalf("mode %d root %q: %v", mode, bad, err)
			}
		}
		for _, good := range []string{runtimeRoot + "-fixture", t.TempDir()} {
			_, err := planManagedDataArtifactsWithMode(t.Context(), "", ResourceManifest{Name: "speech"}, good, declarations, nil, mode)
			if err == nil || !strings.Contains(err.Error(), "missing its acquisition") {
				t.Fatalf("independent storage did not reach planner: %v", err)
			}
		}
	}
	if _, err := os.Stat(runtimeRoot); !os.IsNotExist(err) {
		t.Fatalf("private runtime unexpectedly touched: %v", err)
	}
}
