package shell

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A stand-in leaves the same private tree cmd/go leaves when CommandContext
// kills the driver before its builder's deferred cleanup.
func TestManagedGoWorkLifecycle(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process group observation")
	}
	home := t.TempDir()
	root := filepath.Join(home, "tmp", "go-work")
	if err := os.MkdirAll(filepath.Join(root, "go-build-neighbor"), 0700); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(home, "go")
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
set -eu
mkdir "$GOTMPDIR/go-build123"
printf 'compiled' > "$GOTMPDIR/go-build123/_pkg_.a"
printf '%s' "$GOTMPDIR" > "$READY"
case "$MODE" in
  timeout|cancel) sleep 60 & wait ;;
  failure) echo 'compile failed' >&2; exit 1 ;;
  success) rm "$GOTMPDIR/go-build123/_pkg_.a"; rmdir "$GOTMPDIR/go-build123" ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"timeout", "cancel", "failure", "success"} {
		t.Run(mode, func(t *testing.T) {
			ready := filepath.Join(home, mode)
			timeout := 10 * time.Second
			if mode == "timeout" {
				timeout = 500 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			if mode == "cancel" {
				go func() {
					for ctx.Err() == nil {
						if _, err := os.Stat(ready); err == nil {
							cancel()
							return
						}
						time.Sleep(5 * time.Millisecond)
					}
				}()
			}
			env := []string{"PATH=" + os.Getenv("PATH"), "VROOLI_HOME=" + home, "GOTMPDIR=" + root, "GOFLAGS=-p=3", "GOENV=off", "READY=" + ready, "MODE=" + mode}
			var diagnostic strings.Builder
			err := Run(Spec{Context: ctx, Name: driver, Args: []string{"build", "-mod=readonly", "."}, Env: env, Stderr: &diagnostic})
			if mode == "success" && err != nil || mode != "success" && err == nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if mode == "failure" && !strings.Contains(diagnostic.String(), "compile failed") {
				t.Fatal(diagnostic.String())
			}
			path, readErr := os.ReadFile(ready)
			if readErr != nil || filepath.Dir(string(path)) != root {
				t.Fatalf("GOTMPDIR = %q, expected distinct child of %s (%v)", path, root, readErr)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 1 || entries[0].Name() != "go-build-neighbor" {
				t.Fatalf("remaining: %v err=%v", entries, err)
			}
			if env[2] != "GOTMPDIR="+root {
				t.Fatal("changed caller environment")
			}
		})
	}
}

func TestManagedGoWorkHonorsExplicitWorkAndUnrelatedCommands(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "tmp", "go-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tool, arg, flags, parent string }{
		{"go", "build", "-work", root},
		{"go", "list", "-p=1 -work=true", root},
		{"go", "build", "", home},
		{"go", "run", "", root},
		{"go", "env", "", root},
		{"node", "build", "", root},
	} {
		cmd := exec.CommandContext(t.Context(), tc.tool, tc.arg)
		cmd.Env = []string{"VROOLI_HOME=" + home, "GOTMPDIR=" + tc.parent, "GOFLAGS=" + tc.flags}
		release, err := prepareGoWork(cmd)
		if err != nil {
			t.Fatal(err)
		}
		release()
		if envValue(cmd.Env, "GOTMPDIR") != tc.parent {
			t.Errorf("modified %+v", tc)
		}
	}
}

func TestGoWorkStartFailure(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "tmp", "go-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	err := Run(Spec{Context: t.Context(), Name: filepath.Join(home, "go"), Args: []string{"build"}, Env: []string{"VROOLI_HOME=" + home, "GOTMPDIR=" + root}})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("start error lost: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("remaining %v: %v", entries, err)
	}
}

// Exercise the actual pinned Go driver, interrupting it after $WORK exists
// and before the compiler returns. The helper stalls only this test's source.
func TestGoWorkCancellationWhileCompiling(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process group observation")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("requires Go")
	}
	home := t.TempDir()
	root := filepath.Join(home, "tmp", "go-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(home, "stall")
	for name, body := range map[string]string{
		"go.mod":     "module example.test/fixture\n\ngo 1.24\n",
		"fixture.go": "package fixture\nconst Value=42\n",
		"stall": `#!/bin/sh
if [ "$TOOLEXEC_IMPORTPATH" = "example.test/fixture" ] && [ "$2" != "-V=full" ]; then
 printf '%s' "$GOTMPDIR" > "$READY"
 exec sleep 60
fi
exec "$@"
`,
	} {
		if err := os.WriteFile(filepath.Join(home, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	ready := filepath.Join(home, "ready")
	var stderr strings.Builder
	env := append(os.Environ(), "VROOLI_HOME="+home, "GOTMPDIR="+root, "GOENV=off", "GOWORK=off", "GOFLAGS=-p=1", "GOPROXY=off", "GOTOOLCHAIN=local", "READY="+ready)
	done := make(chan error, 1)
	go func() {
		done <- Run(Spec{Context: ctx, Name: goBin, Args: []string{"build", "-toolexec=" + helper, "-o", filepath.Join(home, "out.a"), "."}, Env: env, Dir: home, Stderr: &stderr})
	}()
	for {
		select {
		case err := <-done:
			t.Fatalf("compiler exited before cancellation: %v %s", err, stderr.String())
		case <-time.After(10 * time.Millisecond):
		}
		marker, err := os.ReadFile(ready)
		if err != nil || len(marker) == 0 {
			continue
		}
		work, err := filepath.Glob(filepath.Join(string(marker), "go-build*"))
		cancel()
		if runErr := <-done; runErr == nil {
			t.Fatal("canceled compilation succeeded")
		}
		if err != nil || len(work) == 0 || filepath.Dir(string(marker)) != root {
			t.Fatalf("no isolated Go work in %s: %v %v", marker, work, err)
		}
		break
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("canceled compilation left %v: %v", entries, err)
	}
}

func TestGoListKeepsPinnedEnvironmentAndDiagnostics(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux process group observation")
	}
	home := t.TempDir()
	root := filepath.Join(home, "tmp", "go-work")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	driver := filepath.Join(home, "go")
	if err := os.WriteFile(driver, []byte(`#!/bin/sh
set -eu
mkdir "$GOTMPDIR/go-build1"
printf 'preserve me' > "$GOTMPDIR/report"
printf '%s' "$GOTMPDIR"
printf '%s' "$GOFLAGS:$GOENV:$GOTOOLCHAIN:$GOPROXY" >&2
exit 1
`), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), driver, "list", "-deps", ".")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "VROOLI_HOME=" + home, "GOTMPDIR=" + root, "GOFLAGS=-p=2", "GOENV=/private/config", "GOTOOLCHAIN=local", "GOPROXY=off"}
	out, err := CommandOutput(cmd)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || string(exit.Stderr) != "-p=2:/private/config:local:off" {
		t.Fatalf("lost compiler diagnostics: %v %v", err, exit)
	}
	entries, err := os.ReadDir(string(out))
	if filepath.Dir(string(out)) != root || err != nil || len(entries) != 1 || entries[0].Name() != "report" {
		t.Fatalf("unexpected work tree %q: %v %v", out, entries, err)
	}
}
