package nodebootstrap

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOSExecerResolvesCommandFromOverriddenPATH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	t.Setenv("PATH", "/nonexistent")
	dir := t.TempDir()
	tool := filepath.Join(dir, "test-tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf 'from-override'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := OSExecer{}.Run(context.Background(), ExecSpec{
		Name: "test-tool",
		Env:  []string{"PATH=" + dir},
	})
	if err != nil {
		t.Fatalf("OSExecer.Run: %v", err)
	}
	if result.ExitCode != 0 || result.Stdout != "from-override" {
		t.Fatalf("result = %+v", result)
	}
}

func TestDefaultRuntimeHonorsNonInteractiveEnv(t *testing.T) {
	t.Setenv("VROOLI_NONINTERACTIVE", "true")
	if DefaultRuntime().Interactive {
		t.Fatal("DefaultRuntime stayed interactive with VROOLI_NONINTERACTIVE=true")
	}
}
