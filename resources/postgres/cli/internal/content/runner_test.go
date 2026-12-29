package content

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRunnerUsesStagedLibraryContractOnlyForBundledClient(t *testing.T) {
	if runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("the pinned Linux artifact carries libpq")
	}
	repo, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_SOURCE_ROOT", repo)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("LD_PRELOAD", "")
	t.Setenv(psqlExecutableEnv, "")
	dir := t.TempDir()
	t.Setenv("RESOURCE_ARTIFACT_DIR", dir)
	manifest, err := postgresManifest()
	if err != nil {
		t.Fatal(err)
	}
	target, err := manifest.ManagedService.Acquisition.Resolve(map[string]string{"os": runtime.GOOS, "arch": runtime.GOARCH})
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "16", "staged")
	bin := filepath.Join(root, filepath.Dir(target.BinPath))
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{psqlName(), serverName(), "pg_dump"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf '%s' \"$LD_PRELOAD\"\nprintf '%s' \"$LD_PRELOAD\" >&2\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	run := func() string {
		t.Helper()
		out, _, err := NewProcessRunner().Run(context.Background(), Endpoint{}, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	want := strings.ReplaceAll(target.RuntimeEnv["LD_PRELOAD"], "${RESOURCE_ARTIFACT_DIR}", root)
	if got := run(); got != want || !strings.Contains(got, "/libpq.so.5") {
		t.Fatalf("bundled psql missing its target libraries, LD_PRELOAD = %q", got)
	}
	if got, err := runStagedTool(t.Context(), "pg_dump", nil, nil); err != nil || !strings.HasSuffix(got, want) {
		t.Fatalf("bundled pg_dump missing its target libraries, LD_PRELOAD = %q, %v", got, err)
	}
	t.Setenv(psqlExecutableEnv, filepath.Join(bin, psqlName()))
	if got := run(); got != "" {
		t.Fatalf("unexpected preload on override %q", got)
	}
}
