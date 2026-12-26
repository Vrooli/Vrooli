package resources

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/internal/resources/manifest"
)

func TestCopyManagedComposeSourceBounded(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "server.py")
	if err := os.WriteFile(source, []byte("print('ok')"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(root, "stage", "server.py")
	if err := copyManagedComposeSourceBounded(source, dest, 32); err != nil {
		t.Fatalf("bounded copy: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "print('ok')" {
		t.Fatalf("copied content = %q, %v", got, err)
	}
	tooSmall := filepath.Join(root, "stage", "small.py")
	if err := copyManagedComposeSourceBounded(source, tooSmall, 2); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("oversize source error = %v", err)
	}
	if _, err := os.Stat(tooSmall); !os.IsNotExist(err) {
		t.Fatalf("failed copy left destination: %v", err)
	}
}

func TestCopyManagedComposeSourceBoundedRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	actual := filepath.Join(root, "actual.py")
	if err := os.WriteFile(actual, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked.py")
	if err := os.Symlink(actual, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := copyManagedComposeSourceBounded(link, filepath.Join(root, "out.py"), 10); err == nil {
		t.Fatal("symlink source was copied")
	}
}

func TestMergeWheelModuleFilesOnlyOmitsPinnedRuntimeIrrelevantManpage(t *testing.T) {
	root, dest := t.TempDir(), t.TempDir()
	allowed := filepath.Join(root, "sympy-1.14.0.data", "data", "share", "man", "man1", "isympy.1")
	if err := os.MkdirAll(filepath.Dir(allowed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(allowed, []byte("manual"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mergeWheelModuleFiles(context.Background(), root, dest); err != nil {
		t.Fatalf("pinned manpage omission: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "share", "man", "man1", "isympy.1")); !os.IsNotExist(err) {
		t.Fatalf("manual was installed: %v", err)
	}
	other := filepath.Join(root, "sympy-1.14.0.data", "data", "etc", "unexpected")
	if err := os.MkdirAll(filepath.Dir(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("runtime data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mergeWheelModuleFiles(context.Background(), root, dest); err == nil || !strings.Contains(err.Error(), "unsupported .data section") {
		t.Fatalf("arbitrary data scheme entry error = %v", err)
	}
}

func TestMergeWheelModuleFilesAllowsOnlyIdenticalNamespaceOverlap(t *testing.T) {
	dest := t.TempDir()
	first, second := t.TempDir(), t.TempDir()
	writeNamespace := func(root, value string) {
		t.Helper()
		path := filepath.Join(root, "nvidia", "__init__.py")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeNamespace(first, "")
	writeNamespace(second, "")
	if err := mergeWheelModuleFiles(context.Background(), first, dest); err != nil {
		t.Fatalf("install first namespace marker: %v", err)
	}
	if err := mergeWheelModuleFiles(context.Background(), second, dest); err != nil {
		t.Fatalf("identical namespace marker collision: %v", err)
	}

	conflicting := t.TempDir()
	writeNamespace(conflicting, "raise RuntimeError('shadowed package')\n")
	if err := mergeWheelModuleFiles(context.Background(), conflicting, dest); err == nil || !strings.Contains(err.Error(), "collision with different contents") {
		t.Fatalf("conflicting package collision = %v, want fail-closed content mismatch", err)
	}
}

func TestComposeManagedWheelCatalogUsesBoundedVerifiedZIP(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "fixture.whl")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	entry, err := w.Create("fixture_pkg/__init__.py")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("VALUE = 7\n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(raw) }))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "wheels")
	composeStep := binaryfetch.ComposeStep{Role: "wheels", Kind: "python-wheels", Dest: "wheels", Lockfile: "requirements.lock", ModuleOnly: true, Wheels: []binaryfetch.WheelArtifact{{URL: server.URL + "/fixture.whl", SHA256: hex.EncodeToString(sum[:]), DownloadBytes: int64(len(raw)), MaxExpandedBytes: int64(len("VALUE = 7\n")), MaxEntries: 1}}}
	if err := composeManagedWheelCatalog(context.Background(), composeStep, dest); err != nil {
		t.Fatalf("catalog install: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "fixture_pkg", "__init__.py"))
	if err != nil || string(got) != "VALUE = 7\n" {
		t.Fatalf("installed module = %q, %v", got, err)
	}
}

func TestValidateWheelCatalogLockBindsCompletePackageClosure(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	lock := "alpha_pkg==1.2.3 \\\n    --hash=sha256:" + a + "\n" +
		"beta==4.5.6 \\\n    --hash=sha256:" + b + "\n"
	wheels := []binaryfetch.WheelArtifact{
		{URL: "https://files.example/alpha_pkg-1.2.3-py3-none-any.whl", SHA256: a},
		{URL: "https://files.example/beta-4.5.6-py3-none-any.whl", SHA256: b},
	}
	if err := validateWheelCatalogLock(lock, wheels); err != nil {
		t.Fatalf("complete catalog rejected: %v", err)
	}
	if err := validateWheelCatalogLock(lock, wheels[:1]); err == nil {
		t.Fatal("catalog missing locked package was accepted")
	}
	wheels[0].SHA256 = b
	if err := validateWheelCatalogLock(lock, wheels); err == nil {
		t.Fatal("digest from another package was accepted")
	}
}

func TestSpeechActivityCapacityUsesExecutedCatalogAndLocalBounds(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "resources", "speech-activity", "resource.json")
	resource, err := manifest.Load(path)
	if err != nil {
		t.Fatalf("load speech-activity manifest: %v", err)
	}
	steps := resource.ManagedService.Acquisition.Targets[0].Compose
	plan, err := binaryfetch.PlanCompositionCapacity(steps)
	if err != nil {
		t.Fatalf("plan speech-activity composition: %v", err)
	}
	var download, expanded, entries int64
	for _, step := range steps {
		switch step.Kind {
		case "url":
			download += step.DownloadBytes
			expanded += step.MaxExpandedBytes
			entries += step.MaxEntries
		case "local":
			expanded += step.MaxExpandedBytes
			entries += step.MaxEntries
		case "python-wheels":
			for _, wheel := range step.Wheels {
				download += wheel.DownloadBytes
				expanded += wheel.MaxExpandedBytes
				entries += wheel.MaxEntries
			}
		}
	}
	if plan.DownloadBytes != download || plan.ExpandedBytes != expanded || plan.Entries != entries {
		t.Fatalf("capacity plan = %+v, want derived download=%d expanded=%d entries=%d", plan, download, expanded, entries)
	}
	wantPeak := int64(3*(download+expanded) + (1 << 20))
	if plan.PeakBytes != wantPeak {
		t.Fatalf("peak = %d, want %d", plan.PeakBytes, wantPeak)
	}
	lock, err := os.ReadFile(filepath.Join(filepath.Dir(path), "requirements.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWheelCatalogLock(string(lock), steps[1].Wheels); err != nil {
		t.Fatalf("catalog no longer closes the checked-in lock: %v", err)
	}
}

func TestSpeakerVerificationCapacityUsesExactGPUWheelCatalog(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "resources", "speaker-verification", "resource.json")
	resource, err := manifest.Load(path)
	if err != nil {
		t.Fatalf("load speaker-verification manifest: %v", err)
	}
	steps := resource.ManagedService.Acquisition.Targets[0].Compose
	if len(steps) != 4 || steps[0].Kind != "url" || steps[1].Kind != "python-wheels" || steps[2].Kind != "local" || steps[3].Kind != "local" {
		t.Fatalf("compose recipe changed unexpectedly: %+v", steps)
	}
	if steps[1].IndexURL != "" || len(steps[1].ExtraIndexURLs) != 0 || !steps[1].ModuleOnly || len(steps[1].Wheels) != 81 {
		t.Fatalf("GPU wheel recipe is not a complete immutable module catalog: %+v", steps[1])
	}
	lock, err := os.ReadFile(filepath.Join(filepath.Dir(path), "requirements-gpu.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := validateWheelCatalogLock(string(lock), steps[1].Wheels); err != nil {
		t.Fatalf("catalog does not exactly close requirements-gpu.lock: %v", err)
	}
	wheelDownload, wheelExpanded, wheelEntries := int64(0), int64(0), int64(0)
	for _, wheel := range steps[1].Wheels {
		wheelDownload += wheel.DownloadBytes
		wheelExpanded += wheel.MaxExpandedBytes
		wheelEntries += wheel.MaxEntries
	}
	if wheelDownload != 3_486_431_487 || wheelExpanded != 6_162_025_710 || wheelEntries != 20_934 {
		t.Fatalf("wheel catalog totals = %d/%d/%d", wheelDownload, wheelExpanded, wheelEntries)
	}
	if steps[0].DownloadBytes != 109_169_709 || steps[0].MaxExpandedBytes != 349_862_406 || steps[0].MaxEntries != 4_533 {
		t.Fatalf("runtime archive limits = %d/%d/%d", steps[0].DownloadBytes, steps[0].MaxExpandedBytes, steps[0].MaxEntries)
	}
	if steps[2].MaxExpandedBytes != 42_000 || steps[2].MaxEntries != 1 || steps[3].MaxExpandedBytes != 14_000 || steps[3].MaxEntries != 1 {
		t.Fatalf("local source bounds = %+v / %+v", steps[2], steps[3])
	}
	plan, err := binaryfetch.PlanCompositionCapacity(steps)
	if err != nil {
		t.Fatalf("plan bounded speaker-verification composition: %v", err)
	}
	wantDownload, wantExpanded, wantEntries := int64(3_595_601_196), int64(6_511_944_116), int64(25_469)
	wantPeak := int64(3*(wantDownload+wantExpanded) + (1 << 20))
	if plan.DownloadBytes != wantDownload || plan.ExpandedBytes != wantExpanded || plan.Entries != wantEntries || plan.PeakBytes != wantPeak {
		t.Fatalf("speaker-verification plan = %+v; want download=%d expanded=%d entries=%d peak=%d", plan, wantDownload, wantExpanded, wantEntries, wantPeak)
	}
}
