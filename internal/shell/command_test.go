package shell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOSRunnerLookPath(t *testing.T) {
	runner := OSRunner{}
	path, err := runner.LookPath("go")
	if err != nil || path == "" {
		t.Fatalf("LookPath(go) = %q, %v", path, err)
	}

	if _, err := runner.LookPath("vrooli-command-that-does-not-exist"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPath(missing) error = %v, want exec.ErrNotFound", err)
	}
}

func TestOSRunnerRun(t *testing.T) {
	runner := OSRunner{}

	output, err := runner.Run(context.Background(), "sh", "-c", "printf success")
	if err != nil || string(output) != "success" {
		t.Fatalf("Run(success) = %q, %v", output, err)
	}

	output, err = runner.Run(context.Background(), "sh", "-c", "printf failure >&2; exit 7")
	if err == nil || !strings.Contains(string(output), "failure") {
		t.Fatalf("Run(failure) = %q, %v; want non-zero error and stderr", output, err)
	}
}

func TestOSRunnerRunHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	started := time.Now()
	_, err := (OSRunner{}).Run(ctx, "sh", "-c", "exec sleep 30")
	if err == nil {
		t.Fatal("Run should return an error when its context is cancelled")
	}
	if ctx.Err() == nil {
		t.Fatal("Run returned before the cancellation deadline")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("cancelled Run took %s; want prompt termination", elapsed)
	}
}

func TestCommandConstructorsPreserveInvocation(t *testing.T) {
	plain := NewCommand("tool", "one", "two")
	if plain.Path != "tool" || strings.Join(plain.Args, " ") != "tool one two" {
		t.Fatalf("NewCommand = path %q args %#v", plain.Path, plain.Args)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	contextual := NewCommandContext(ctx, "tool", "three")
	if contextual.Path != "tool" || strings.Join(contextual.Args, " ") != "tool three" {
		t.Fatalf("NewCommandContext = path %q args %#v", contextual.Path, contextual.Args)
	}
}

// Two folders hold a program with one name: the one the program will run with
// counts, not the one of this process.
func TestLookPathInUsesTheEnvironmentTheProgramRunsIn(t *testing.T) {
	ours, theirs := t.TempDir(), t.TempDir()
	for _, dir := range []string{ours, theirs} {
		if err := os.WriteFile(filepath.Join(dir, "tool.exe"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", ours)
	got, err := LookPathIn("tool.exe", []string{"PATH=relative" + string(os.PathListSeparator) + theirs})
	if err != nil || got != filepath.Join(theirs, "tool.exe") {
		t.Fatalf("LookPathIn = %q, %v; want the one in %s", got, err, theirs)
	}
	if got, err := LookPathIn("tool.exe", []string{"PATH=" + t.TempDir()}); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("LookPathIn = %q, %v; it must not fall back to this process's PATH", got, err)
	}
}
