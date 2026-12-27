package fetch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"image-tools/internal/modelenv"

	"github.com/vrooli/vrooli/packages/capacity"

	"github.com/stretchr/testify/require"
)

func TestProbeSourceSizeUsesBoundedMetadataWithoutDownloadingArtifact(t *testing.T) {
	bodyBytes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "7340032")
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodGet {
			if got := r.Header.Get("Range"); got != "bytes=0-0" {
				t.Errorf("GET Range=%q", got)
			}
			w.Header().Set("Content-Range", "bytes 0-0/7340032")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write([]byte("x"))
			bodyBytes++
			return
		}
		t.Errorf("unexpected probe method %s", r.Method)
		w.WriteHeader(http.StatusMethodNotAllowed)
	}))
	defer server.Close()

	got, err := ProbeSourceSize(context.Background(), Source{DownloadURL: server.URL + "/weights.bin"})
	require.NoError(t, err)
	if got != 7340032 {
		t.Fatalf("size=%d, want 7340032", got)
	}
	if bodyBytes != 0 {
		t.Fatalf("probe read artifact bytes after successful HEAD: %d", bodyBytes)
	}
}

type growthTestLease struct {
	extended []capacity.DiskJobPath
	reject   bool
}

func (l *growthTestLease) Heartbeat(context.Context) error { return nil }
func (l *growthTestLease) Observe(context.Context) (capacity.DiskJobHeadroom, error) {
	return capacity.DiskJobHeadroom{}, nil
}

func (l *growthTestLease) Extend(_ context.Context, paths []capacity.DiskJobPath) (capacity.DiskJobReceipt, error) {
	if l.reject {
		return capacity.DiskJobReceipt{}, errors.New("floor would be violated")
	}
	l.extended = append([]capacity.DiskJobPath(nil), paths...)
	return capacity.DiskJobReceipt{}, nil
}

func (l *growthTestLease) SamplePath(context.Context, string, int64, int64) (capacity.DiskJobReceipt, error) {
	return capacity.DiskJobReceipt{}, nil
}

func (l *growthTestLease) Complete(context.Context) (capacity.DiskJobReceipt, error) {
	return capacity.DiskJobReceipt{}, nil
}
func (l *growthTestLease) Release(ctx context.Context) error { _, err := l.Complete(ctx); return err }
func (l *growthTestLease) Reservation() capacity.DiskJobReceipt {
	return capacity.DiskJobReceipt{Status: "active"}
}

func TestDiskGrowthObserverExtendsOrRefusesBeforeAdditionalWrites(t *testing.T) {
	request := capacity.DiskJobRequest{Paths: []capacity.DiskJobPath{{Path: t.TempDir(), Role: "model-adapter-staging-and-final", PeakBytes: 4096}, {Path: t.TempDir(), Role: "installer-and-model-tool-temporary", PeakBytes: 128 << 20}}}
	lease := &growthTestLease{}
	guard, err := NewDiskGrowthGuard(lease, request, 1, InstallOwnerCeilingBytes)
	require.NoError(t, err)
	if err := guard.Observe(context.Background(), "artifact", 4097, -1); err != nil {
		t.Fatal(err)
	}
	if len(lease.extended) != 2 || lease.extended[0].PeakBytes <= 4096 {
		t.Fatalf("expected an extension before continued writes, got %+v", lease.extended)
	}
	lease.reject = true
	if err := guard.Observe(context.Background(), "artifact", 2<<30, -1); err == nil || !strings.Contains(err.Error(), "extension denied") {
		t.Fatalf("denied extension error=%v", err)
	}
}

func TestObservedHTTPDownloaderRefusesChunkBeforePersistingIt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(strings.Repeat("x", 64<<10))) }))
	defer server.Close()
	dest := t.TempDir() + "/blocked.bin"
	denied := errors.New("disk lease extension denied")
	err := (HTTPDownloader{}).DownloadObserved(context.Background(), server.URL, dest, func(done, total int64) error {
		if done > 0 {
			return denied
		}
		return nil
	})
	if !errors.Is(err, denied) {
		t.Fatalf("download error=%v", err)
	}
	info, statErr := os.Stat(dest)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if info.Size() != 0 {
		t.Fatalf("refused chunk was persisted: %d bytes", info.Size())
	}
}

// useManagedRoot gives a test an isolated managed model root; library caches
// are pinned beneath it, never to an inherited HF_HOME or the home directory.
func useManagedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Cleanup(modelenv.SwapRoot(root))
	return root
}

func admittedPath(t *testing.T, paths []capacity.DiskJobPath, role string) capacity.DiskJobPath {
	t.Helper()
	for _, p := range paths {
		if diskJobPathHasRole(p.Role, role) {
			return p
		}
	}
	t.Fatalf("disk plan omitted %s", role)
	return capacity.DiskJobPath{}
}

func TestInstallPlanChargesTheManagedHubCacheNotAnInheritedOne(t *testing.T) {
	managed := useManagedRoot(t)
	// An operator's shell exporting its own cache must not move the charge.
	t.Setenv("HF_HOME", filepath.Join(t.TempDir(), "operator-cache"))
	t.Setenv("HF_HUB_CACHE", filepath.Join(t.TempDir(), "operator-hub"))
	request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-1", t.TempDir(), 8, Source{DownloadURL: "https://models.example/weights.bin"}, 1)
	require.NoError(t, err)
	wantHub := filepath.Join(managed, "cache", "huggingface", "hub")
	require.Equal(t, wantHub, HuggingFaceCachePath(request))
	for _, role := range []string{"huggingface-home-cache", "huggingface-hub-cache"} {
		require.True(t, strings.HasPrefix(admittedPath(t, request.Paths, role).Path, managed), role)
	}
	fetcher, ok := PinHuggingFaceCache(&HFSnapshotFetcher{Python: "python3"}, wantHub).(*HFSnapshotFetcher)
	require.True(t, ok)
	require.Contains(t, fetcher.Env, "HF_HUB_CACHE="+wantHub)
	require.Contains(t, fetcher.Env, "HUGGINGFACE_HUB_CACHE="+wantHub)
}

func TestInstallPlanGrowthExtendsTheManagedHubCacheBound(t *testing.T) {
	managed := useManagedRoot(t)
	request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-growth", managed, 8, Source{DownloadURL: "https://models.example/weights.bin"}, 1)
	require.NoError(t, err)
	hub := filepath.Join(managed, "cache", "huggingface", "hub")
	lease := &growthTestLease{}
	guard, err := NewDiskGrowthGuard(lease, request, 1, InstallOwnerCeilingBytes)
	require.NoError(t, err)
	// Writing past the planned root peak (8 MiB + 64 MiB slack) extends before the next chunk.
	if err := guard.Observe(context.Background(), "artifact", 80<<20, -1); err != nil {
		t.Fatal(err)
	}
	cache := admittedPath(t, lease.extended, "huggingface-hub-cache")
	require.Equal(t, hub, cache.Path)
	require.Greater(t, cache.PeakBytes, int64(8<<20))
	require.GreaterOrEqual(t, admittedPath(t, lease.extended, "model-adapter-staging-and-final").PeakBytes, int64(80<<20))
}

// The extension follows what was actually written (a quarter beyond, at least
// 1 GiB) rather than jumping to a multiple of it.
func TestGrowthExtensionTracksObservedBytes(t *testing.T) {
	managed := useManagedRoot(t)
	request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-track", managed, 100, Source{DownloadURL: "https://models.example/weights.bin"}, 1)
	require.NoError(t, err)
	lease := &growthTestLease{}
	guard, err := NewDiskGrowthGuard(lease, request, 1, InstallOwnerCeilingBytes)
	require.NoError(t, err)
	observed := int64(10 << 30)
	require.NoError(t, guard.Observe(t.Context(), "artifact", observed, -1))
	peak := admittedPath(t, lease.extended, "model-adapter-staging-and-final").PeakBytes
	require.GreaterOrEqual(t, peak, observed)
	require.LessOrEqual(t, peak, observed+observed/4+(1<<30))
}

// The ledger holds every install to the host floor, so no install plan names
// one, small or bulk.
func TestInstallPlanNamesNoFloor(t *testing.T) {
	managed := useManagedRoot(t)
	for name, sizeMB := range map[string]int{"small": 8, "bulk": 17 << 10} {
		request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-floor-"+name, managed, sizeMB, Source{DownloadURL: "https://models.example/weights.bin"}, 1)
		if err != nil {
			t.Fatal(err)
		}
		if request.Class != "" || request.FloorBytes != 0 {
			t.Fatalf("%s install: class=%q floor=%d, want an ordinary job with no floor", name, request.Class, request.FloorBytes)
		}
	}
}

func TestProbeSourceSizeRejectsUnboundedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(3<<20))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 2<<20))
	}))
	defer server.Close()
	if _, err := ProbeSourceSize(context.Background(), Source{DownloadURL: server.URL + "/weights.bin"}); err == nil {
		t.Fatal("probe without a bounded range/content length was accepted")
	}
}

// A catalog-declared size above the probe ceiling is planned (and left to the
// shared host disk admission), while an undeclared probed estimate stays capped.
func TestInstallPlanBoundsDeclaredSizesByHostAdmissionNotTheProbeCeiling(t *testing.T) {
	useManagedRoot(t)
	const declaredMB = 23000 // a large diffusers tree
	request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-large", t.TempDir(), declaredMB,
		Source{Repo: RepoSpec{RepoID: "org/large", Revision: strings.Repeat("a", 40)}}, 1)
	require.NoError(t, err)
	var total int64
	for _, path := range request.Paths {
		total += path.PeakBytes
	}
	require.Greater(t, total, InstallOwnerCeilingBytes)
	require.Zero(t, request.FloorBytes)

	oversized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", strconv.FormatInt(InstallOwnerCeilingBytes+1, 10))
	}))
	defer oversized.Close()
	if _, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-probed", t.TempDir(), 0,
		Source{DownloadURL: oversized.URL + "/weights.bin"}, 1); err == nil || !strings.Contains(err.Error(), "owner planning ceiling") {
		t.Fatalf("undeclared probed estimate above the ceiling must be refused, got %v", err)
	}
}

func TestInstallPlanUsesPinnedSnapshotBytesBeforeCatalogEstimate(t *testing.T) {
	useManagedRoot(t)
	const bytes = int64(15_980_141_329)
	root := t.TempDir()
	source := Source{Repo: RepoSpec{RepoID: "org/model", Revision: strings.Repeat("a", 40), SnapshotBytes: bytes}}
	request, err := PlanInstallDiskJob(t.Context(), "image-tools:model-install", "job-exact", root, 16000, source, 1)
	require.NoError(t, err)
	require.Equal(t, bytes+bytes/10, admittedPath(t, request.Paths, "model-adapter-staging-and-final").PeakBytes)
	source.Repo.Revision = "main"
	if _, err := PlanInstallDiskJob(t.Context(), "image-tools:model-install", "job-unpinned", root, 16000, source, 1); err == nil {
		t.Fatal("accepted snapshot bytes without an immutable revision")
	}
}

func TestInstallPlanChargesOneStagedCopyAndBoundedHubCache(t *testing.T) {
	useManagedRoot(t)
	const declaredMB = 7350 // instruct-pix2pix diffusers tree (~7.7 GB)
	size := int64(declaredMB) << 20
	request, err := PlanInstallDiskJob(context.Background(), "image-tools:model-install", "job-ip2p", t.TempDir(), declaredMB,
		Source{Repo: RepoSpec{RepoID: "org/ip2p", Revision: strings.Repeat("b", 40)}}, 1)
	require.NoError(t, err)
	var total int64
	for _, path := range request.Paths {
		total += path.PeakBytes
	}
	require.LessOrEqual(t, admittedPath(t, request.Paths, "huggingface-hub-cache").PeakBytes, HuggingFaceCacheAllowanceBytes)
	require.Equal(t, size+size/10, admittedPath(t, request.Paths, "model-adapter-staging-and-final").PeakBytes)
	require.LessOrEqual(t, total, size*125/100)
	require.Equal(t, max(InstallOwnerCeilingBytes, 2*total), GrowthCeilingBytes(request))
	for _, tc := range []struct{ initial, want int64 }{{1 << 30, InstallOwnerCeilingBytes}, {30_000_000_000, 60_000_000_000}} {
		req := capacity.DiskJobRequest{Paths: []capacity.DiskJobPath{{PeakBytes: tc.initial}}}
		require.Equal(t, tc.want, GrowthCeilingBytes(req))
	}
}

func TestInstallPlanReservesAllKnownAssetsBeforeFetching(t *testing.T) {
	useManagedRoot(t)
	root := t.TempDir()
	const checkpoints = int64(14_326_856_736)
	const companions = int64(11_429_865_710)
	request, err := PlanInstallDiskJob(t.Context(), "image-tools:model-install", "bundle", root, 14000,
		Source{Assets: []Asset{{Filename: "model.gguf", MinBytes: checkpoints}, {Filename: "companion", MinBytes: companions}}}, 1)
	require.NoError(t, err)
	const total = checkpoints + companions
	require.GreaterOrEqual(t, admittedPath(t, request.Paths, "model-adapter-staging-and-final").PeakBytes, total+total/10)
}

func TestCombinedDiskPlanIncludesPinnedSnapshotAndAllAssets(t *testing.T) {
	root := useManagedRoot(t)
	s := Source{Repo: RepoSpec{RepoID: "org/name", Revision: companionSHA, SnapshotBytes: 4 << 30}, Assets: []Asset{{MinBytes: 2 << 30}}}
	req, err := PlanInstallDiskJob(t.Context(), "owner", "job", root, 0, s, 1)
	require.NoError(t, err)
	require.GreaterOrEqual(t, admittedPath(t, req.Paths, "model-adapter-staging-and-final").PeakBytes, int64(6<<30))
	s.Assets[0].MinBytes = math.MaxInt64
	_, err = PlanInstallDiskJob(t.Context(), "owner", "job", root, 0, s, 1)
	require.Error(t, err)
}

func TestDiskEstimateCannotWrapToTheMinimum(t *testing.T) {
	require.EqualValues(t, 256<<20, RequiredBytes(0))
	require.EqualValues(t, 1150<<20, RequiredBytes(1000))
	if int64(math.MaxInt) > math.MaxInt64>>20 {
		require.Equal(t, int64(math.MaxInt64), RequiredBytes(math.MaxInt))
	}
}

func TestDiskGrowthCountsUnexpandedBytesAndIgnoresReplays(t *testing.T) {
	root := useManagedRoot(t)
	request, err := PlanInstallDiskJob(t.Context(), "owner", "job", root, 8, Source{}, 2)
	require.NoError(t, err)
	lease := &growthTestLease{}
	guard, err := NewDiskGrowthGuard(lease, request, 2, 0)
	require.NoError(t, err)
	observe := DiskGrowthObserver(guard)
	require.NoError(t, observe(t.Context(), "primary", 72<<20, -1))
	require.NoError(t, observe(t.Context(), "primary", 71<<20, -1))
	require.Empty(t, lease.extended)
	require.NoError(t, observe(t.Context(), "aux", 1, -1))
	require.NotEmpty(t, lease.extended)
	require.Error(t, observe(t.Context(), "aux", -1, -1))
	require.Error(t, observe(t.Context(), "aux", math.MaxInt64, -1))
	require.Nil(t, DiskGrowthObserver(nil))
}

func TestDeclaredInstallPreviewMatchesAdmissionAndNeverProbes(t *testing.T) {
	source := Source{DownloadURL: "https://example.invalid/no-network"}
	for _, expansion := range []int{1, 2} {
		size, peak := source.DeclaredInstallBytes(123, expansion)
		require.Equal(t, int64(123<<20), size)
		plan, err := PlanInstallDiskJob(t.Context(), "owner", "job", t.TempDir(), 123, source, expansion)
		require.NoError(t, err)
		var actual int64
		for _, path := range plan.Paths {
			actual += path.PeakBytes
		}
		require.InDelta(t, actual, peak, 1) // the Hub and home cache can share a path
	}
	for _, unknown := range []Source{source, {LocalPath: "/external"}} {
		size, peak := unknown.DeclaredInstallBytes(0, 1)
		require.Zero(t, size)
		require.Zero(t, peak)
	}
}
