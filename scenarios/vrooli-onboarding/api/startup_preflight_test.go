package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
	repocontract "github.com/vrooli/repo-contract-go"
)

const startupStaleManifestLog = "lifecycle-managed binary is stale per freshness manifest"

func buildStartupProbe(t *testing.T, apiDir, ldflags string) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain is unavailable")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "vrooli-onboarding-api")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	args := []string{"build", "-buildvcs=false", "-o", out}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	args = append(args, ".")
	cmd := exec.Command(goBin, args...)
	cmd.Dir = apiDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build startup probe: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	return out
}

func writeStaleStartupManifest(t *testing.T, binary string) {
	t.Helper()
	source := filepath.Join(filepath.Dir(binary), "source.go")
	if err := os.WriteFile(source, []byte("package startupfixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := cliutil.FreshnessManifest{
		Version:     cliutil.FreshnessManifestVersion(),
		CheckType:   "api",
		WrittenAtNS: 1,
		Inputs:      []string{"source.go"},
		Files: []cliutil.FileManifestEntry{{
			Rel:      "source.go",
			Size:     1,
			MTimeNS:  1,
			Hash:     strings.Repeat("0", 64),
			Explicit: true,
		}},
	}
	if err := cliutil.WriteFreshnessManifest(cliutil.FreshnessManifestPath(binary), manifest); err != nil {
		t.Fatal(err)
	}
}

func startupProbeDirs(t *testing.T) (home, work, root, bundle, storage string) {
	t.Helper()
	return t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "storage")
}

func cleanStartupProbeEnv(home, work, root, bundle, storage string, managed bool) []string {
	env := make([]string, 0, len(os.Environ())+12)
	skipExact := map[string]bool{
		"HOME":              true,
		"USERPROFILE":       true,
		"PWD":               true,
		"OLDPWD":            true,
		"BUNDLE_ROOT":       true,
		"SCENARIO_DATA_DIR": true,
		"SCENARIO_NAME":     true,
	}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "VROOLI_") || skipExact[key] {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"HOME="+home,
		"USERPROFILE="+home,
		"TMPDIR="+work,
		"TMP="+work,
		"TEMP="+work,
		"PWD="+work,
		"VROOLI_DESKTOP_MODE=true",
		"VROOLI_ROOT="+root,
		"BUNDLE_ROOT="+bundle,
		"VROOLI_STORAGE_ROOT="+storage,
	)
	if managed {
		env = append(env, "VROOLI_LIFECYCLE_MANAGED=true")
	}
	return env
}

func runStartupProbe(t *testing.T, binary, work, home, root, bundle, storage string, managed bool, args ...string) string {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = work
	cmd.Env = cleanStartupProbeEnv(home, work, root, bundle, storage, managed)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if err == nil {
		t.Fatalf("startup probe unexpectedly exited 0\n%s", out.String())
	}
	if _, ok := err.(*exec.ExitError); !ok {
		t.Fatalf("run startup probe: %v\n%s", err, out.String())
	}
	return out.String()
}

// TestAPIStartupPreflightOrderAndPackagedAuthority proves the real API entrypoint:
// preflight runs first, lifecycle supervision remains enforced, packaged
// processes skip source staleness discovery even with inherited roots, missing
// or malformed compiled authority fails closed before state/runner work, and a
// trusted compiled pin reaches runner dispatch.
func TestAPIStartupPreflightOrderAndPackagedAuthority(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs startup probes")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve startup test path")
	}
	apiDir := filepath.Dir(file)
	repoRoot, err := filepath.Abs(filepath.Join(apiDir, "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	validFlag, err := repocontract.RuntimeHomeBuildFlag(repoRoot)
	if err != nil {
		t.Fatalf("runtime home build flag: %v", err)
	}
	const pinFlag = "-X github.com/vrooli/vrooli/internal/applist.DesktopLayoutSHA256=startup-probe-layout"

	source := buildStartupProbe(t, apiDir, "")
	trusted := buildStartupProbe(t, apiDir, validFlag+" "+pinFlag)
	missing := buildStartupProbe(t, apiDir, pinFlag)
	malformed := buildStartupProbe(t, apiDir, "-X github.com/vrooli/vrooli/internal/buildinfo.RuntimeHomeSnapshotBase64=not-base64 "+pinFlag)

	for _, tc := range []struct {
		name   string
		binary string
	}{
		{name: "missing", binary: missing},
		{name: "malformed", binary: malformed},
	} {
		t.Run("packaged_"+tc.name+"_compiled_authority_fails_before_state", func(t *testing.T) {
			home, work, root, bundle, storage := startupProbeDirs(t)
			out := runStartupProbe(t, tc.binary, work, home, root, bundle, storage, true, "--apply-run=bad/id")
			if !strings.Contains(out, "STARTUP_STAGE=runtime_home\n") {
				t.Fatalf("packaged startup did not fail at runtime_home: %q", out)
			}
			if strings.Contains(out, "apply runner:") || strings.Contains(out, "state_roots") {
				t.Fatalf("packaged startup reached runner/state before compiled pin: %q", out)
			}
			for _, path := range []string{storage, filepath.Join(home, ".vrooli")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("packaged startup touched state path %s before compiled pin: %v", path, err)
				}
			}
		})
	}

	t.Run("packaged_trusted_pin_skips_source_discovery", func(t *testing.T) {
		home, work, root, bundle, storage := startupProbeDirs(t)
		writeStaleStartupManifest(t, trusted)
		out := runStartupProbe(t, trusted, work, home, root, bundle, storage, true, "--apply-run=bad/id")
		if strings.Contains(out, startupStaleManifestLog) || strings.Contains(out, "api-core:") {
			t.Fatalf("packaged startup searched source/staleness even with VROOLI_ROOT set: %q", out)
		}
		if !strings.Contains(out, "apply runner: --apply-run requires an apply run id") {
			t.Fatalf("trusted packaged startup did not reach runner dispatch: %q", out)
		}
	})

	t.Run("source_build_keeps_lifecycle_staleness_check", func(t *testing.T) {
		home, work, root, bundle, storage := startupProbeDirs(t)
		writeStaleStartupManifest(t, source)
		out := runStartupProbe(t, source, work, home, root, bundle, storage, true, "--apply-run=bad/id")
		if !strings.Contains(out, startupStaleManifestLog) {
			t.Fatalf("source startup did not run lifecycle staleness check: %q", out)
		}
		if !strings.Contains(out, "apply runner: --apply-run requires an apply run id") {
			t.Fatalf("source startup did not continue to runner dispatch: %q", out)
		}
	})

	t.Run("source_build_keeps_lifecycle_guard", func(t *testing.T) {
		home, work, root, bundle, storage := startupProbeDirs(t)
		out := runStartupProbe(t, source, work, home, root, bundle, storage, false, "--apply-run=bad/id")
		if !strings.Contains(out, "must be run through the Vrooli lifecycle system") {
			t.Fatalf("source startup did not enforce lifecycle guard: %q", out)
		}
		if strings.Contains(out, "apply runner:") || strings.Contains(out, "STARTUP_STAGE=") {
			t.Fatalf("source startup continued past lifecycle guard: %q", out)
		}
	})

	t.Run("packaged_trusted_pin_keeps_lifecycle_guard", func(t *testing.T) {
		home, work, root, bundle, storage := startupProbeDirs(t)
		out := runStartupProbe(t, trusted, work, home, root, bundle, storage, false, "--apply-run=bad/id")
		if !strings.Contains(out, "must be run through the Vrooli lifecycle system") {
			t.Fatalf("packaged startup did not enforce lifecycle guard: %q", out)
		}
		if strings.Contains(out, "apply runner:") || strings.Contains(out, "STARTUP_STAGE=") {
			t.Fatalf("packaged startup continued past lifecycle guard: %q", out)
		}
		for _, path := range []string{storage, filepath.Join(home, ".vrooli")} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("packaged startup touched state path %s before lifecycle guard: %v", path, err)
			}
		}
	})
}
