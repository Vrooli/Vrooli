package forge

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant/worker"
)

func TestSplitNameVersion(t *testing.T) {
	name, version, err := splitNameVersion("torch=2.4.1")
	if err != nil || name != "torch" || version != "2.4.1" {
		t.Fatalf("splitNameVersion = %q,%q,%v", name, version, err)
	}
	for _, bad := range []string{"torch", "=2.4.1", "torch="} {
		if _, _, err := splitNameVersion(bad); err == nil {
			t.Fatalf("splitNameVersion(%q) accepted", bad)
		}
	}
}

func TestMergeCommandEnvReplacesWithoutDuplicates(t *testing.T) {
	base := []string{"PATH=/bin", "KEEP=1", "PATH=/bin"}
	merged := mergeCommandEnv(base, map[string]string{"PATH": "/runtime/bin", "NEW": "x"})
	counts := map[string]int{}
	for _, entry := range merged {
		key, _, _ := strings.Cut(entry, "=")
		counts[key]++
	}
	if counts["PATH"] != 1 || counts["KEEP"] != 1 || counts["NEW"] != 1 {
		t.Fatalf("merged env = %#v", merged)
	}
	if !strings.Contains(strings.Join(merged, "\n"), "PATH=/runtime/bin") {
		t.Fatalf("override not applied: %#v", merged)
	}
}

func TestPublishAndVerifyRuntimeBundle(t *testing.T) {
	dir := t.TempDir()
	tree := filepath.Join(dir, "tree")
	if err := os.MkdirAll(filepath.Join(tree, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(tree, "bin", "python3")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nif [ \"$1\" = \"-c\" ]; then\n  case \"$2\" in\n    *importlib.metadata*) echo '{\"torch\":\"2.4.1\",\"peft\":\"0.12.0\"}' ;;\n    *) echo 3.11.8 ;;\n  esac\n  exit 0\nfi\necho Python 3.11.8\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "runtime.tar.gz")
	writeRuntimeTar(t, tree, archive)
	coord := filepath.Join(dir, "coord")
	if err := os.MkdirAll(coord, 0o700); err != nil {
		t.Fatal(err)
	}
	bundlePath := filepath.Join(dir, "runtime-bundle.json")

	var stdout, stderr bytes.Buffer
	deps := defaultDeps(func(string) string { return "" }, &stdout, &stderr)
	deps.Now = func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) }
	if err := runWorkersPublishRuntime(deps, []string{
		"--python", script, "--archive", archive,
		"--package", "torch=2.4.1", "--engine", "peft=0.12.0", "--env", "HF_HUB_OFFLINE=1",
		"--out", bundlePath, "--root", coord, "--json",
	}); err != nil {
		t.Fatalf("publish-runtime: %v\nstderr: %s", err, stderr.String())
	}
	body, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	var bundle worker.RuntimeBundle
	if err := json.Unmarshal(body, &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.SHA256 == "" || bundle.Archive == nil || bundle.Python.Version != "3.11.8" {
		t.Fatalf("bundle = %+v", bundle)
	}
	if _, err := os.Stat(worker.BlobPath(coord, bundle.Archive.SHA256)); err != nil {
		t.Fatalf("archive was not published: %v", err)
	}

	runtimeRoot := filepath.Join(dir, "runtime")
	stdout.Reset()
	if err := runWorkersVerifyRuntime(deps, []string{
		"--bundle", bundlePath, "--root", coord, "--runtime-root", runtimeRoot, "--json",
	}); err != nil {
		t.Fatalf("verify-runtime: %v\nstderr: %s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "3.11.8") || !strings.Contains(stdout.String(), bundle.SHA256) {
		t.Fatalf("verify output = %s", stdout.String())
	}
	receiptBody, err := os.ReadFile(filepath.Join(runtimeRoot, "runtime-receipt.json"))
	if err != nil {
		t.Fatalf("receipt not written: %v", err)
	}
	var receipt worker.RuntimeReceipt
	if err := json.Unmarshal(receiptBody, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.ProbedPython != "3.11.8" || receipt.Environment["HF_HUB_OFFLINE"] != "1" {
		t.Fatalf("receipt = %+v", receipt)
	}
}

func writeRuntimeTar(t *testing.T, tree, dest string) {
	t.Helper()
	handle, err := os.Create(dest)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(handle)
	writer := tar.NewWriter(gz)
	err = filepath.Walk(tree, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(tree, path)
		if err != nil || relative == "." {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		body, err := os.ReadFile(path) // #nosec G304 -- test fixture tree.
		if err != nil {
			return err
		}
		_, err = writer.Write(body)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, closer := range []func() error{writer.Close, gz.Close, handle.Close} {
		if err := closer(); err != nil {
			t.Fatal(err)
		}
	}
}
