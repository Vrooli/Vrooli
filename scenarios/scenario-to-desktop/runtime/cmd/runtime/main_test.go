package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/chromesandbox"
)

func TestClassifyInvocation(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want invocationMode
	}{
		{name: "supervisor default", args: nil, want: invocationSupervisor},
		{name: "supervisor manifest", args: []string{"--manifest", "bundle.json"}, want: invocationSupervisor},
		{name: "supervisor dry-run", args: []string{"--dry-run"}, want: invocationSupervisor},
		{name: "supervisor api mode", args: []string{"api"}, want: invocationSupervisor},
		{name: "supervisor flag api mode", args: []string{"--api=true"}, want: invocationSupervisor},
		{name: "cli exact", args: []string{"cli"}, want: invocationCLI},
		{name: "cli with arguments", args: []string{"cli", "scenario", "port"}, want: invocationCLI},
		{name: "helper exact", args: []string{"--browser-sandbox-helper"}, want: invocationSandboxHelper},
		{name: "helper extra argument", args: []string{"--browser-sandbox-helper", "--dry-run"}, want: invocationSupervisor},
		{name: "flag before helper", args: []string{"--dry-run", "--browser-sandbox-helper"}, want: invocationSupervisor},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyInvocation(tc.args); got != tc.want {
				t.Fatalf("classifyInvocation(%q) = %v, want %v", tc.args, got, tc.want)
			}
		})
	}
}

func buildRuntimeProbe(t *testing.T) (binary, bundleRoot string) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain is unavailable")
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve runtime probe source path")
	}
	packageDir := filepath.Dir(file)
	bundleRoot = t.TempDir()
	binDir := filepath.Join(bundleRoot, "runtime", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(binDir, "runtime")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	cmd := exec.Command(goBin, "build", "-buildvcs=false", "-o", out, ".")
	cmd.Dir = packageDir
	cmd.Env = append(os.Environ(), "GOMAXPROCS=3", "GOPROXY=off", "GOWORK=off")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build runtime probe: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	return out, bundleRoot
}

func probeEnv(home, work, root string, managed bool) []string {
	env := make([]string, 0, len(os.Environ())+12)
	skipExact := map[string]bool{
		"HOME":                true,
		"USERPROFILE":         true,
		"PWD":                 true,
		"OLDPWD":              true,
		"TMPDIR":              true,
		"TMP":                 true,
		"TEMP":                true,
		"VROOLI_DESKTOP_MODE": true,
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
		"VROOLI_ROOT="+root,
		"VROOLI_DESKTOP_MODE=true",
	)
	if managed {
		env = append(env, "VROOLI_LIFECYCLE_MANAGED=true")
	}
	return env
}

type runtimeProbeResult struct {
	stdout   string
	stderr   string
	exitCode int
}

func runRuntimeProbe(t *testing.T, binary, work string, env []string, args ...string) runtimeProbeResult {
	t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Dir = work
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := runtimeProbeResult{stdout: stdout.String(), stderr: stderr.String()}
	if err == nil {
		return result
	}
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("run runtime probe: %v\nstdout:\n%s\nstderr:\n%s", err, result.stdout, result.stderr)
	}
	result.exitCode = exitErr.ExitCode()
	return result
}

func writeProbeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRuntimePreflightContract(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs startup probes")
	}
	binary, root := buildRuntimeProbe(t)
	writeProbeFile(t, filepath.Join(root, "bundle.json"), `{"app":{"name":"runtime-probe"}}`)

	// A compiled bundle in a customer directory must never discover source or
	// evaluate this manifest, even when an inherited root points elsewhere.
	staleManifest := binary + ".freshness.json"
	staleSource := filepath.Join(filepath.Dir(binary), "source.go")
	writeProbeFile(t, staleSource, "package startupfixture\n")
	staleManifestBytes := `{
  "version": 1,
  "check_type": "api",
  "written_at_ns": 1,
  "digest": "",
  "inputs": ["source.go"],
  "files": [{
    "rel": "source.go",
    "size": 1,
    "mtime_ns": 1,
    "sha256": "` + strings.Repeat("0", 64) + `",
    "explicit": true
  }]
}
`
	writeProbeFile(t, staleManifest, staleManifestBytes)

	dirs := func(t *testing.T) (home, work, inheritedRoot, appData string) {
		t.Helper()
		return t.TempDir(), t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "appdata")
	}

	t.Run("standalone_cli_unprivileged", func(t *testing.T) {
		home, work, inheritedRoot, _ := dirs(t)
		res := runRuntimeProbe(t, binary, work, probeEnv(home, work, inheritedRoot, false), "cli")
		if res.exitCode != 1 {
			t.Fatalf("cli exit code = %d, want 1; stdout=%q stderr=%q", res.exitCode, res.stdout, res.stderr)
		}
		if !strings.Contains(res.stderr, "usage: vrooli <command> [args...]") {
			t.Fatalf("cli did not dispatch to desktop CLI: %q", res.stderr)
		}
		if strings.Contains(res.stdout+res.stderr, "must be run through the Vrooli lifecycle system") {
			t.Fatalf("standalone cli was blocked by lifecycle guard: %q", res.stderr)
		}
	})

	t.Run("browser_sandbox_helper_unprivileged", func(t *testing.T) {
		home, work, inheritedRoot, _ := dirs(t)
		res := runRuntimeProbe(t, binary, work, probeEnv(home, work, inheritedRoot, false), "--browser-sandbox-helper")
		want := chromesandbox.Helper() + "\n"
		if res.exitCode != 0 || res.stdout != want {
			t.Fatalf("helper = exit %d stdout %q stderr %q, want exit 0 stdout %q", res.exitCode, res.stdout, res.stderr, want)
		}
	})

	t.Run("unprivileged_supervisor_is_guarded_for_all_modes", func(t *testing.T) {
		for _, args := range [][]string{
			{"--manifest", filepath.Join(root, "bundle.json"), "--dry-run"},
			{"--manifest", filepath.Join(root, "bundle.json")},
			{"--dry-run"},
			{"api"},
			{"--api"},
			{"--api=true"},
			{"serve"},
			{"--browser-sandbox-helper", "--dry-run"},
			{"--manifest", filepath.Join(root, "bundle.json"), "--browser-sandbox-helper"},
		} {
			t.Run(strings.Join(args, "_"), func(t *testing.T) {
				home, work, inheritedRoot, appData := dirs(t)
				env := append(probeEnv(home, work, inheritedRoot, false), "VROOLI_LIFECYCLE_MANAGED=false")
				res := runRuntimeProbe(t, binary, work, env, append(args, "--app-data", appData)...)
				if res.exitCode != 1 {
					t.Fatalf("args %q exit code = %d, want 1; stdout=%q stderr=%q", args, res.exitCode, res.stdout, res.stderr)
				}
				if !strings.Contains(res.stderr, "must be run through the Vrooli lifecycle system") {
					t.Fatalf("args %q did not fail lifecycle guard: %q", args, res.stderr)
				}
				if strings.Contains(res.stdout, "runtime ready") || strings.Contains(res.stderr, "load manifest") || strings.Contains(res.stderr, "validate manifest") {
					t.Fatalf("args %q continued past lifecycle guard: stdout=%q stderr=%q", args, res.stdout, res.stderr)
				}
				if _, err := os.Stat(appData); !os.IsNotExist(err) {
					t.Fatalf("args %q touched app data before lifecycle guard: %v", args, err)
				}
			})
		}
	})

	t.Run("managed_runtime_skips_source_scan_and_rebuild", func(t *testing.T) {
		home, work, inheritedRoot, appData := dirs(t)
		res := runRuntimeProbe(t, binary, work, probeEnv(home, work, inheritedRoot, true),
			"--manifest", filepath.Join(root, "bundle.json"), "--app-data", appData, "--dry-run")
		if res.exitCode != 1 {
			t.Fatalf("managed runtime exit code = %d, want validation failure; stdout=%q stderr=%q", res.exitCode, res.stdout, res.stderr)
		}
		combined := res.stdout + res.stderr
		if !strings.Contains(res.stderr, "validate manifest") {
			t.Fatalf("managed runtime did not pass preflight to manifest validation: %q", combined)
		}
		if strings.Contains(combined, "api-core:") || strings.Contains(combined, "freshness") || strings.Contains(combined, "lifecycle-managed binary is stale") {
			t.Fatalf("managed runtime evaluated source staleness: %q", combined)
		}
		if strings.Contains(combined, "must be run through the Vrooli lifecycle system") {
			t.Fatalf("managed runtime failed lifecycle guard: %q", combined)
		}
		manifestAfter, err := os.ReadFile(staleManifest)
		if err != nil {
			t.Fatal(err)
		}
		if string(manifestAfter) != staleManifestBytes {
			t.Fatal("runtime probe rewrote the freshness manifest")
		}
		sourceAfter, err := os.ReadFile(staleSource)
		if err != nil {
			t.Fatal(err)
		}
		if string(sourceAfter) != "package startupfixture\n" {
			t.Fatal("runtime probe changed source next to the compiled binary")
		}
	})
}
