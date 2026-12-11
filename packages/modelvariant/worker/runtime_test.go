package worker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

type runtimeFetcher struct {
	data  []byte
	calls int
}

func (f *runtimeFetcher) FetchTool(_ context.Context, _ string, _ int64, dest string) error {
	f.calls++
	return os.WriteFile(dest, f.data, 0o600)
}

func TestRuntimeBundleDigestIsStableAndSensitive(t *testing.T) {
	at := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	base := RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11.8", Executable: "bin/python3"},
		Packages: []RuntimePackage{{Name: "torch", Version: "2.4.1"}},
		Engines:  []RuntimeEngine{{Name: "transformers", Version: "4.44.0"}},
		Env:      map[string]string{"HF_HUB_OFFLINE": "1"},
	}
	first, err := BuildRuntimeBundle(base, at)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildRuntimeBundle(base, at)
	if err != nil {
		t.Fatal(err)
	}
	if first.SHA256 == "" || first.SHA256 != second.SHA256 {
		t.Fatalf("digest is not stable: %q vs %q", first.SHA256, second.SHA256)
	}
	later, err := BuildRuntimeBundle(base, at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if later.SHA256 != first.SHA256 {
		t.Fatalf("creation time changed the semantic digest: %q vs %q", later.SHA256, first.SHA256)
	}
	changed := base
	changed.Packages = append([]RuntimePackage(nil), base.Packages...)
	changed.Packages[0].Version = "2.4.0"
	third, err := BuildRuntimeBundle(changed, at)
	if err != nil {
		t.Fatal(err)
	}
	if third.SHA256 == first.SHA256 {
		t.Fatal("package change did not change the digest")
	}
	equivalent := base
	equivalent.CreatedAt = at.Add(48 * time.Hour)
	equivalent.Notes = []string{"cataloged from another host"}
	equivalent.Packages = []RuntimePackage{{Name: "torch", Version: "2.4.1"}}
	equivalent.Archive = &modelvariant.FilePin{Path: "/different/host/runtime.tar.gz", SHA256: strings.Repeat("b", 64), Bytes: 99}
	withArchive := base
	withArchive.Archive = equivalent.Archive
	withArchive.Packages = equivalent.Packages
	firstArchive, err := BuildRuntimeBundle(withArchive, at)
	if err != nil {
		t.Fatal(err)
	}
	withArchive.Archive = &modelvariant.FilePin{Path: "/other/path/runtime.tar.gz", SHA256: strings.Repeat("b", 64), Bytes: 99}
	withArchive.Notes = []string{"different note"}
	withArchive.CreatedAt = at.Add(72 * time.Hour)
	secondArchive, err := BuildRuntimeBundle(withArchive, at)
	if err != nil {
		t.Fatal(err)
	}
	if firstArchive.SHA256 != secondArchive.SHA256 {
		t.Fatalf("local path/notes/time changed the semantic digest: %q vs %q", firstArchive.SHA256, secondArchive.SHA256)
	}
}

func TestMaterializeRuntimeFetchesExtractsAndProbes(t *testing.T) {
	archive := runtimeArchive(t, map[string]runtimeEntry{
		"bin/python3":  {Body: "#!/bin/sh\nif [ \"$1\" = \"-c\" ]; then\n  case \"$2\" in\n    *importlib.metadata*) echo '{\"torch\":\"2.4.1\",\"peft\":\"0.12.0\"}' ;;\n    *) echo 3.11.8 ;;\n  esac\n  exit 0\nfi\necho \"Python 3.11.8\"\n", Mode: 0o755},
		"lib/keep.txt": {Body: "keep\n", Mode: 0o644},
	})
	bundle, err := BuildRuntimeBundle(RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11.8", Executable: "bin/python3"},
		Packages: []RuntimePackage{{Name: "torch", Version: "2.4.1"}},
		Engines:  []RuntimeEngine{{Name: "peft", Version: "0.12.0"}},
		Env:      map[string]string{"HF_HUB_OFFLINE": "1"},
		Archive:  &modelvariant.FilePin{Path: "runtime.tar.gz", SHA256: sha256Hex(archive), Bytes: int64(len(archive))},
	}, time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	fetcher := &runtimeFetcher{data: archive}
	root := filepath.Join(t.TempDir(), "runtime")
	receipt, err := MaterializeRuntime(context.Background(), fetcher, bundle, root)
	if err != nil {
		t.Fatal(err)
	}
	if fetcher.calls != 1 {
		t.Fatalf("fetch calls = %d", fetcher.calls)
	}
	if receipt.ProbedPython != "3.11.8" || receipt.SourceSHA256 != bundle.SHA256 {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.Interpreter != filepath.Join(root, "bin", "python3") {
		t.Fatalf("interpreter = %q", receipt.Interpreter)
	}
	if !strings.HasPrefix(receipt.Environment["PATH"], filepath.Join(root, "bin")+string(os.PathListSeparator)) {
		t.Fatalf("PATH = %q", receipt.Environment["PATH"])
	}
	if receipt.Environment["HF_HUB_OFFLINE"] != "1" || receipt.Environment["MODEL_FORGE_RUNTIME_ROOT"] != root {
		t.Fatalf("environment = %#v", receipt.Environment)
	}
	if receipt.Archive == nil || receipt.Archive.SHA256 != bundle.Archive.SHA256 {
		t.Fatalf("archive receipt = %+v", receipt.Archive)
	}
	if len(receipt.Packages) != 1 || receipt.Packages[0] != "torch==2.4.1" {
		t.Fatalf("packages = %#v", receipt.Packages)
	}
	info, err := os.Stat(receipt.Interpreter)
	if err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("interpreter is not executable: %v %v", err, info)
	}
}

func TestMaterializeRuntimeRejectsDigestMismatch(t *testing.T) {
	archive := runtimeArchive(t, map[string]runtimeEntry{
		"bin/python3": {Body: "#!/bin/sh\necho 3.11.8\n", Mode: 0o755},
	})
	bundle, err := BuildRuntimeBundle(RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11.8", Executable: "bin/python3"},
		Archive:  &modelvariant.FilePin{Path: "runtime.tar.gz", SHA256: sha256Hex(archive), Bytes: int64(len(archive))},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	bundle.SHA256 = strings.Repeat("0", 64)
	_, err = MaterializeRuntime(context.Background(), &runtimeFetcher{data: archive}, bundle, filepath.Join(t.TempDir(), "runtime"))
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("expected digest mismatch, got %v", err)
	}
}

func TestMaterializeRuntimeRejectsArchiveTraversal(t *testing.T) {
	archive := runtimeArchive(t, map[string]runtimeEntry{
		"../escape.txt": {Body: "escape\n", Mode: 0o644},
	})
	bundle, err := BuildRuntimeBundle(RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11.8", Executable: "bin/python3"},
		Archive:  &modelvariant.FilePin{Path: "runtime.tar.gz", SHA256: sha256Hex(archive), Bytes: int64(len(archive))},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "runtime")
	_, err = MaterializeRuntime(context.Background(), &runtimeFetcher{data: archive}, bundle, root)
	if err == nil || !strings.Contains(err.Error(), "escapes") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
}

func TestMaterializeRuntimeRejectsVersionMismatch(t *testing.T) {
	archive := runtimeArchive(t, map[string]runtimeEntry{
		"bin/python3": {Body: "#!/bin/sh\necho 3.10.0\n", Mode: 0o755},
	})
	bundle, err := BuildRuntimeBundle(RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11.8", Executable: "bin/python3"},
		Archive:  &modelvariant.FilePin{Path: "runtime.tar.gz", SHA256: sha256Hex(archive), Bytes: int64(len(archive))},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	_, err = MaterializeRuntime(context.Background(), &runtimeFetcher{data: archive}, bundle, filepath.Join(t.TempDir(), "runtime"))
	if err == nil || !strings.Contains(err.Error(), "does not satisfy") {
		t.Fatalf("expected version mismatch, got %v", err)
	}
}

func TestMaterializeRuntimeAcceptsHostInterpreterWithoutArchive(t *testing.T) {
	dir := t.TempDir()
	interpreter := filepath.Join(dir, "python3")
	if err := os.WriteFile(interpreter, []byte("#!/bin/sh\necho 3.11.8\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundle, err := BuildRuntimeBundle(RuntimeBundle{
		Platform: "linux/amd64",
		Python:   RuntimePython{Version: "3.11", Executable: interpreter},
	}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := MaterializeRuntime(context.Background(), nil, bundle, filepath.Join(t.TempDir(), "runtime"))
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ProbedPython != "3.11.8" || receipt.Archive != nil {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func TestRequirementsRuntimeMatching(t *testing.T) {
	now := time.Now().UTC()
	base := Worker{ID: "w1", Platform: "linux/amd64", State: "ready", ExpiresAt: now.Add(time.Hour)}
	base.Runtime = strings.Repeat("a", 64)
	if !(Requirements{Runtime: base.Runtime}).Matches(base, now) {
		t.Fatal("matching runtime did not match")
	}
	if (Requirements{Runtime: strings.Repeat("b", 64)}).Matches(base, now) {
		t.Fatal("different runtime matched")
	}
	labeled := base
	labeled.Runtime = ""
	labeled.Labels = []string{RuntimeLabel(base.Runtime)}
	if !(Requirements{Runtime: base.Runtime}).Matches(labeled, now) {
		t.Fatal("runtime label did not match")
	}
	if !(Requirements{}).Matches(Worker{ID: "w2", Platform: "linux/amd64", State: "ready", ExpiresAt: now.Add(time.Hour)}, now) {
		t.Fatal("empty runtime requirement should not constrain")
	}
}

type runtimeEntry struct {
	Body string
	Mode int64
}

func runtimeArchive(t *testing.T, entries map[string]runtimeEntry) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	writer := tar.NewWriter(gz)
	for name, entry := range entries {
		header := &tar.Header{Name: name, Mode: entry.Mode, Size: int64(len(entry.Body))}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.Body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func sha256Hex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
