package resources

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/binaryfetch"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func TestVerifyManagedServiceRunningDirectoryRejectsAdapterDrift(t *testing.T) {
	root := t.TempDir()
	entry := filepath.Join(root, "interpreter")
	adapter := filepath.Join(root, "server.py")
	entryBytes := []byte("unchanged interpreter")
	if err := os.WriteFile(entry, entryBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(adapter, []byte("original adapter"), 0o644); err != nil {
		t.Fatal(err)
	}
	digest, err := binaryfetch.TreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	state := ManagedServiceState{ArtifactPath: root, ArtifactSHA256: digest}
	if err := verifyManagedServiceRunningArtifact(context.Background(), state); err != nil {
		t.Fatalf("verified launch tree rejected: %v", err)
	}
	if err := os.WriteFile(adapter, []byte("changed adapter"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyManagedServiceRunningArtifact(context.Background(), state); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("changed adapter with unchanged entry produced %v, want checksum mismatch", err)
	}
}

func TestManagedServiceArtifactOwnerStagesVerifiesAndNeverStarts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "runtime"))
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	body, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; _, _ = w.Write(body) }))
	defer server.Close()
	m := managedServiceTestManifest(fmt.Sprintf("%x", sha256.Sum256(body)))
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: server.URL, SHA256: m.ManagedService.Artifact.SHA256, DownloadBytes: int64(len(body)), Layout: "file", Archive: "none"}}}
	m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
	m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	writeResourceManifest(t, root, m.Name, m)
	c := NewController(root, filepath.Join(root, "home"))
	ctx := context.Background()
	raw, err := os.ReadFile(filepath.Join(root, "resources", m.Name, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := c.PlanManagedServiceArtifactStage(ctx, m.Name, "1.0.0", fmt.Sprintf("%x", sha256.Sum256(raw)))
	if err != nil || plan.DownloadBytes != int64(len(body)) {
		t.Fatalf("exact raw byte bound missing from capacity plan: %+v %v", plan, err)
	}
	missing, err := c.InspectManagedServiceArtifact(ctx, m.Name)
	if err == nil || missing.Version != "1.0.0" {
		t.Fatalf("missing artifact must retain target intent: %+v %v", missing, err)
	}
	if _, err := c.StageManagedServiceArtifact(ctx, m.Name, "0.9.0"); err == nil || calls != 0 {
		t.Fatalf("changed admitted release had effects: calls=%d err=%v", calls, err)
	}
	staged, err := c.StageManagedServiceArtifact(ctx, m.Name, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if staged.Version != "1.0.0" || staged.SHA256 != m.ManagedService.Artifact.SHA256 || calls != 1 {
		t.Fatalf("staging: %+v calls=%d", staged, calls)
	}
	if _, err := c.StageManagedServiceArtifact(ctx, m.Name, "1.0.0"); err != nil || calls != 1 {
		t.Fatalf("valid reuse: calls=%d err=%v", calls, err)
	}
	sup, _, err := managedServiceSupervisorFor(m.Name)
	if err != nil {
		t.Fatal(err)
	}
	if state, running, err := sup.Status(); err != nil || running || state.PID != 0 {
		t.Fatalf("staging changed process lifetime: %+v running=%v err=%v", state, running, err)
	}
	if err := os.WriteFile(staged.Path, []byte("corrupt"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InspectManagedServiceArtifact(ctx, m.Name); err == nil {
		t.Fatal("tampered staged artifact accepted")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.StageManagedServiceArtifact(canceled, m.Name, "1.0.0"); err != context.Canceled || calls != 1 {
		t.Fatalf("canceled staging had effects: calls=%d err=%v", calls, err)
	}
	for _, name := range []string{"../escape", "/escape", "..", "a\\b"} {
		if _, err := c.StageManagedServiceArtifact(ctx, name, "1.0.0"); err == nil {
			t.Fatalf("unsafe resource name accepted: %q", name)
		}
	}
}

func TestAdmittedArtifactStageLeavesDeclaredDataToDataOwner(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "runtime"))
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	body, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/runtime" {
			t.Errorf("artifact stage made an unexpected acquisition request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	m := managedServiceTestManifest(digest)
	m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
	m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{
		{URL: server.URL + "/runtime", SHA256: digest, DownloadBytes: int64(len(body)), Layout: "file", Archive: "none"},
	}}
	m.ManagedService.DataArtifacts = []resourcedeployment.ManagedServiceDataArtifact{{
		Name: "model", Path: "model.bin",
		Acquisition: &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{
			{URL: server.URL + "/model", SHA256: digest, DownloadBytes: int64(len(body)), Layout: "file", Archive: "none"},
		}},
	}}
	writeResourceManifest(t, root, m.Name, m)
	raw, err := os.ReadFile(filepath.Join(root, "resources", m.Name, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	controller := NewController(root, filepath.Join(root, "home"))
	plan, err := controller.PlanManagedServiceArtifactStage(t.Context(), m.Name, "1.0.0", hash)
	if err != nil || plan.DownloadBytes != int64(len(body)) {
		t.Fatalf("runtime plan: %+v %v", plan, err)
	}
	staged, err := controller.StageManagedServiceArtifactSnapshot(t.Context(), m.Name, "1.0.0", hash)
	if err != nil || staged.SHA256 != digest {
		t.Fatalf("runtime stage: %+v %v", staged, err)
	}
}

func TestArchiveStagePlanCarriesCompressedExpandedAndPeakBounds(t *testing.T) {
	root := t.TempDir()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture artifact")))
	m := managedServiceTestManifest(digest)
	m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
	m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	m.ManagedService.Artifact.Layout = "dir"
	m.ManagedService.Artifact.EntryPath = "bin/service"
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
		URL: "https://example.test/release.tar.gz", SHA256: digest, ArtifactSHA256: digest,
		DownloadBytes: 2 << 20, MaxExpandedBytes: 8 << 20, MaxEntries: 1000,
		Archive: "tar.gz", Layout: "dir", BinPath: "bin/service",
	}}}
	writeResourceManifest(t, root, m.Name, m)
	raw, err := os.ReadFile(filepath.Join(root, "resources", m.Name, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewController(root, filepath.Join(root, "home")).PlanManagedServiceArtifactStage(context.Background(), m.Name, "1.0.0", fmt.Sprintf("%x", sha256.Sum256(raw)))
	wantPeak := int64(3*(10<<20) + (1 << 20))
	if err != nil || plan.DownloadBytes != 2<<20 || plan.ExpandedBytes != 8<<20 || plan.PeakBytes != wantPeak {
		t.Fatalf("archive bounds not carried to stage plan: %+v err=%v wantPeak=%d", plan, err, wantPeak)
	}
	preview, err := NewController(root, filepath.Join(root, "home")).PreviewManagedRuntimeDisk(t.Context(), m.Name, true, false)
	if err != nil || preview.Reused || preview.PeakBytes == nil || *preview.PeakBytes != wantPeak || preview.Path != plan.Path {
		t.Fatalf("runtime preview without installed bundle: %+v, %v", preview, err)
	}
}

func TestRuntimeDiskPreviewOnlyReusesVerifiedBytes(t *testing.T) {
	root := t.TempDir()
	payload := []byte("fixture runtime")
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	m := managedServiceTestManifest(digest)
	m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
	m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{
		URL: "https://example.test/runtime", SHA256: digest, DownloadBytes: int64(len(payload)),
	}}}
	writeResourceManifest(t, root, m.Name, m)
	c := NewController(root, filepath.Join(root, "home"))
	fresh, err := c.PreviewManagedRuntimeDisk(t.Context(), m.Name, false, false)
	if err != nil || fresh.PeakBytes == nil || *fresh.PeakBytes <= 0 || fresh.ArtifactSHA256 != digest {
		t.Fatalf("fresh runtime preview: %+v, %v", fresh, err)
	}
	if err := os.MkdirAll(filepath.Dir(fresh.Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fresh.Path, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	reuse, err := c.PreviewManagedRuntimeDisk(t.Context(), m.Name, true, false)
	if err != nil || !reuse.Reused || reuse.PeakBytes == nil || *reuse.PeakBytes != 0 || reuse.ArtifactSHA256 != digest {
		t.Fatalf("verified runtime preview: %+v, %v", reuse, err)
	}
	payload[0] ^= 1
	if err := os.WriteFile(fresh.Path, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	reuse, err = c.PreviewManagedRuntimeDisk(t.Context(), m.Name, true, false)
	if err != nil || reuse.Reused || reuse.PeakBytes == nil || *reuse.PeakBytes != *fresh.PeakBytes {
		t.Fatalf("corrupt runtime preview: %+v, %v", reuse, err)
	}
}

func TestComposedURLCapacityPlanSumsStepsAndKeepsAcquisitionIdle(t *testing.T) {
	root := t.TempDir()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture composed artifact")))
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; _, _ = w.Write([]byte("unexpected")) }))
	defer server.Close()
	m := managedServiceTestManifest(digest)
	m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
	m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
	m.ManagedService.Artifact.Layout = "dir"
	m.ManagedService.Artifact.EntryPath = "runtime/bin/service"
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "composed", Targets: []binaryfetch.AcquisitionTarget{{
		Kind: "composed", Layout: "dir", ArtifactSHA256: digest,
		Compose: []binaryfetch.ComposeStep{
			{Role: "runtime", Kind: "url", Dest: "runtime", URL: server.URL + "/runtime.tar.gz", SHA256: digest, Archive: "tar.gz", DownloadBytes: 3 << 20, MaxExpandedBytes: 9 << 20, MaxEntries: 500},
			{Role: "source", Kind: "url", Dest: "source", URL: server.URL + "/source.tar.gz", SHA256: digest, Archive: "tar.gz", DownloadBytes: 2 << 20, MaxExpandedBytes: 7 << 20, MaxEntries: 1000},
		},
	}}}
	writeResourceManifest(t, root, m.Name, m)
	raw, err := os.ReadFile(filepath.Join(root, "resources", m.Name, "resource.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := NewController(root, filepath.Join(root, "home")).PlanManagedServiceArtifactStage(context.Background(), m.Name, "1.0.0", fmt.Sprintf("%x", sha256.Sum256(raw)))
	wantPeak := int64(3*(5<<20+16<<20) + 1<<20)
	if err != nil || plan.DownloadBytes != 5<<20 || plan.ExpandedBytes != 16<<20 || plan.PeakBytes != wantPeak {
		t.Fatalf("composed plan=%+v err=%v wantPeak=%d", plan, err, wantPeak)
	}
	if calls != 0 {
		t.Fatalf("capacity planning acquired composed inputs: calls=%d", calls)
	}
}

func TestComposedCapacityRejectsUnboundedAndChangedManifestBeforeAcquisition(t *testing.T) {
	for _, changed := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", changed), func(t *testing.T) {
			root := t.TempDir()
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture composed artifact")))
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls++; _, _ = w.Write([]byte("unexpected")) }))
			defer server.Close()
			m := managedServiceTestManifest(digest)
			m.ManagedService.ProviderPolicy.AllowedModes = m.ManagedService.ProviderPolicy.AllowedModes[:1]
			m.ManagedService.ProviderPolicy.ExternalAccessCapabilities = nil
			m.ManagedService.Artifact.Layout = "dir"
			m.ManagedService.Artifact.EntryPath = "runtime/bin/service"
			step := binaryfetch.ComposeStep{Role: "runtime", Kind: "url", Dest: "runtime", URL: server.URL + "/runtime.tar.gz", SHA256: digest, Archive: "tar.gz", DownloadBytes: 3 << 20, MaxExpandedBytes: 9 << 20, MaxEntries: 500}
			m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "composed", Targets: []binaryfetch.AcquisitionTarget{{Kind: "composed", Layout: "dir", ArtifactSHA256: digest, Compose: []binaryfetch.ComposeStep{step}}}}
			writeResourceManifest(t, root, m.Name, m)
			manifestPath := filepath.Join(root, "resources", m.Name, "resource.json")
			raw, err := os.ReadFile(manifestPath)
			if err != nil {
				t.Fatal(err)
			}
			admittedHash := fmt.Sprintf("%x", sha256.Sum256(raw))
			controller := NewController(root, filepath.Join(root, "home"))
			if changed {
				if _, err := controller.PlanManagedServiceArtifactStage(context.Background(), m.Name, "1.0.0", admittedHash); err != nil {
					t.Fatalf("valid source plan failed: %v", err)
				}
				m.ManagedService.Acquisition.Targets[0].Compose[0].MaxEntries++
				writeResourceManifest(t, root, m.Name, m)
				_, err = controller.StageManagedServiceArtifactSnapshot(context.Background(), m.Name, "1.0.0", admittedHash)
				if err == nil {
					t.Fatal("changed manifest was accepted after capacity plan")
				}
			} else {
				m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "composed", Targets: []binaryfetch.AcquisitionTarget{{Kind: "composed", Layout: "dir", ArtifactSHA256: digest, Compose: []binaryfetch.ComposeStep{
					step,
					{Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock"},
				}}}}
				writeResourceManifest(t, root, m.Name, m)
				_, err = controller.PlanManagedServiceArtifactStage(context.Background(), m.Name, "1.0.0", admittedHash)
				if err == nil {
					t.Fatal("accepted unsupported python-wheels step")
				}
			}
			if calls != 0 {
				t.Fatalf("rejected plan acquired composed input: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestManagedServiceStatusPreservesVerifiedRunningReleaseWhenDesiredChanges(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", filepath.Join(root, "runtime"))
	t.Setenv("VROOLI_RESOURCE_ARTIFACT_DIR", filepath.Join(root, "artifacts"))
	t.Setenv("VROOLI_MANAGED_SERVICE_FIXTURE", "1")
	body, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(body))
	m := managedServiceTestManifest(sum)
	binary := filepath.Join(root, "resources", m.Name, "bin", "service")
	if err := os.MkdirAll(filepath.Dir(binary), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, body, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := NewController(root, filepath.Join(root, "home"))
	d := managedServiceDriver{}
	item := Resource{Name: m.Name}
	if err := d.Run(ctx, c, item, m, "start", nil, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Run(context.Background(), c, item, m, "stop", nil, io.Discard, io.Discard) })
	sup, _, err := managedServiceSupervisorFor(m.Name)
	if err != nil {
		t.Fatal(err)
	}
	before, running, err := sup.Status()
	if err != nil || !running {
		t.Fatalf("fixture not running: %v", err)
	}
	// A new declared version with no acquired bytes is update intent, not downtime.
	m.ManagedService.Artifact.Version = "2.0.0"
	m.ManagedService.Acquisition = &binaryfetch.Acquisition{Kind: "url", Targets: []binaryfetch.AcquisitionTarget{{URL: "https://example.invalid/new-release", SHA256: sum, Layout: "file", Archive: "none"}}}
	for _, fast := range []bool{true, false} {
		got, err := d.Status(ctx, c, item, m, fast)
		if err != nil || !got.Running || got.Healthy == nil || !*got.Healthy || got.Serving == nil || !*got.Serving || got.StatusCode != StatusCodeOK {
			t.Fatalf("working old release hidden: %+v %v", got, err)
		}
		if got.DeclaredArtifactVersion != "2.0.0" || got.RunningArtifactVersion != "1.0.0" || got.StagedArtifactVersion != "" || !got.ArtifactUpdateAvailable || got.ArtifactStagingError == "" {
			t.Fatalf("update evidence lost: %+v", got)
		}
	}
	after, running, err := sup.Status()
	if err != nil || !running || after.PID != before.PID || after.InstanceID != before.InstanceID {
		t.Fatalf("status changed serving identity: %+v %v", after, err)
	}
	// A failed integrity proof of the retained image must still be visible.
	changed := before
	changed.ArtifactSHA256 = fmt.Sprintf("%064x", 1)
	if err := sup.writeState(changed); err != nil {
		t.Fatal(err)
	}
	got, err := d.Status(ctx, c, item, m, true)
	if err != nil || got.Healthy == nil || *got.Healthy || got.ProbeError == "" {
		t.Fatalf("unverified running image accepted: %+v %v", got, err)
	}
	if err := sup.writeState(before); err != nil {
		t.Fatal(err)
	}
}

func TestAdmittedComposeStagesWithoutWritingBulkCache(t *testing.T) {
	root := t.TempDir()
	cacheRoot := filepath.Join(root, "separate-cache")
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	data := []byte("managed runtime fixture")
	archive := makeDataGroupTarGz(t, "runtime-file", data)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	ctx := context.WithValue(context.Background(), admittedArtifactStageKey{}, true)
	target := binaryfetch.AcquisitionTarget{Compose: []binaryfetch.ComposeStep{{
		Kind: "url", Role: "runtime", Dest: "runtime", URL: server.URL,
		SHA256: fmt.Sprintf("%x", sha256.Sum256(archive)), Archive: "tar.gz",
		DownloadBytes: int64(len(archive)), MaxExpandedBytes: int64(len(data)), MaxEntries: 1,
	}}}
	artifact := filepath.Join(root, "stage")
	if err := composeManagedServiceArtifactWithCache(ctx, "fixture", target, root, artifact); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(artifact, "runtime", "runtime-file"))
	if err != nil || string(got) != string(data) {
		t.Fatalf("staged runtime = %q, %v", got, err)
	}
	if _, err := os.Stat(cacheRoot); !os.IsNotExist(err) {
		t.Fatalf("admitted composition wrote to the cache root: %v", err)
	}

	target.Compose[0].DownloadBytes = 0
	target.Compose[0].MaxExpandedBytes = 0
	target.Compose[0].MaxEntries = 0
	if err := composeManagedServiceArtifactWithCache(ctx, "fixture", target, root, artifact); err == nil {
		t.Fatal("admitted staging accepted an unbounded recipe")
	}
	if calls != 1 {
		t.Fatalf("HTTP requests = %d, want 1", calls)
	}
}

func TestComposePreviewReportsDeclaredArchivePayloadWithoutFetching(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("fixture")))
	const size = 1024
	bounded := binaryfetch.ComposeStep{
		Role: "runtime", Kind: "url", Dest: "runtime", URL: "https://example.invalid/archive",
		Archive: "tar.gz", SHA256: digest, DownloadBytes: size, MaxExpandedBytes: 4096, MaxEntries: 10,
	}
	unbounded := bounded
	unbounded.Role = "source"
	unbounded.DownloadBytes, unbounded.MaxExpandedBytes, unbounded.MaxEntries = 0, 0, 0
	parts, err := PreviewComposeCache(context.Background(), "fixture", binaryfetch.AcquisitionTarget{
		Compose: []binaryfetch.ComposeStep{bounded, unbounded},
	}, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0].CacheState != "miss" || parts[0].ArchiveDownloadBytes == nil ||
		*parts[0].ArchiveDownloadBytes != size || parts[0].NetworkBytes != nil || parts[1].ArchiveDownloadBytes != nil {
		t.Fatalf("unexpected archive previews: %+v", parts)
	}
}
