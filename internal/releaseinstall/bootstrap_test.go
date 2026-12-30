package releaseinstall

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

const bootstrapHelperEnv = "VROOLI_RELEASEINSTALL_BOOTSTRAP_HELPER"

// TestBootstrapHelperProcess is the subprocess body for the source-free startup
// proof. It runs only when the parent test sets bootstrapHelperEnv.
func TestBootstrapHelperProcess(t *testing.T) {
	mode := os.Getenv(bootstrapHelperEnv)
	if mode == "" {
		return
	}
	home := os.Getenv("VROOLI_BOOTSTRAP_TEST_HOME")
	if home == "" {
		t.Fatal("bootstrap helper requires a clean test home")
	}
	owned := filepath.Join(home, ".vrooli", "bin", "vrooli")
	entry := cliinstall.InstallEntry{
		Scope:  cliinstall.ScopeRuntime,
		Kind:   cliinstall.EntryBinary,
		Path:   owned,
		Prefix: filepath.Dir(owned),
	}
	switch mode {
	case "record-without-bootstrap":
		err := cliinstall.RecordInstallEntries(home, entry)
		if err == nil || !strings.Contains(err.Error(), "repo-contract not_found") {
			t.Fatalf("expected repo-contract not_found without pinned authority, got %v", err)
		}
		fmt.Println("EXPECTED_REPO_CONTRACT_NOT_FOUND")
	case "bootstrap-required-then-record":
		if err := BootstrapRuntimeHome(true); err != nil {
			t.Fatalf("bootstrap compiled runtime home: %v", err)
		}
		if err := cliinstall.RecordInstallEntries(home, entry); err != nil {
			t.Fatalf("record install entries: %v", err)
		}
		record, err := cliinstall.LoadInstallRecord(home)
		if err != nil {
			t.Fatalf("load install record: %v", err)
		}
		if len(record.Entries) != 1 || filepath.Clean(record.Entries[0].Path) != filepath.Clean(owned) {
			t.Fatalf("install record entries = %+v", record.Entries)
		}
		fmt.Println("REGISTERED")
	case "bootstrap-malformed":
		if err := BootstrapRuntimeHome(false); err == nil {
			t.Fatal("malformed compiled authority was accepted without requirement")
		}
		if err := BootstrapRuntimeHome(true); err == nil {
			t.Fatal("malformed compiled authority was accepted with requirement")
		}
		fmt.Println("REJECTED")
	case "bootstrap-missing-required":
		if err := BootstrapRuntimeHome(true); err == nil {
			t.Fatal("missing compiled authority was accepted for a source-free process")
		}
		fmt.Println("REJECTED")
	case "bootstrap-missing-optional":
		if err := BootstrapRuntimeHome(false); err != nil {
			t.Fatalf("source/developer build should not require compiled authority: %v", err)
		}
		fmt.Println("NOOP")
	default:
		t.Fatalf("unknown bootstrap helper mode %q", mode)
	}
}

func buildBootstrapProbe(t *testing.T, repoRoot, ldflags string) string {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain is unavailable")
	}
	out := filepath.Join(t.TempDir(), "releaseinstall-probe.test")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	args := []string{"test", "-c", "-buildvcs=false", "-o", out}
	if ldflags != "" {
		args = append(args, "-ldflags", ldflags)
	}
	args = append(args, "./internal/releaseinstall")
	cmd := exec.Command(goBin, args...)
	cmd.Dir = repoRoot
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("build bootstrap probe: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	return out
}

func cleanBootstrapProbeEnv(home, work, mode string) []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "VROOLI_") || key == "HOME" || key == "USERPROFILE" || key == "PWD" || key == "OLDPWD" {
			continue
		}
		env = append(env, entry)
	}
	return append(env,
		"HOME="+home,
		"USERPROFILE="+home,
		"TMPDIR="+work,
		"TMP="+work,
		"TEMP="+work,
		"PWD="+work,
		bootstrapHelperEnv+"="+mode,
		"VROOLI_BOOTSTRAP_TEST_HOME="+home,
	)
}

func runBootstrapProbe(t *testing.T, binary, mode, wantOutput string) {
	t.Helper()
	home := t.TempDir()
	work := t.TempDir()
	owned := filepath.Join(home, ".vrooli", "bin", "vrooli")
	if err := os.MkdirAll(filepath.Dir(owned), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, []byte("probe\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(binary, "-test.run", "^TestBootstrapHelperProcess$", "-test.v", "-test.timeout=30s")
	cmd.Dir = work
	cmd.Env = cleanBootstrapProbeEnv(home, work, mode)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("bootstrap probe %s failed: %v\n%s", mode, err, out.String())
	}
	if !strings.Contains(out.String(), wantOutput) {
		t.Fatalf("bootstrap probe %s output missing %q:\n%s", mode, wantOutput, out.String())
	}
}

// TestBootstrapRuntimeHomeSourceFreeRegistration reproduces the source-free
// startup failure with the exact cliinstall.RecordInstallEntries owner and
// proves that a compiled Go probe carrying buildinfo.RuntimeHomeBuildFlag can
// pin its authority and register ownership from a clean temp home outside the
// checkout.
func TestBootstrapRuntimeHomeSourceFreeRegistration(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles and runs subprocess probes")
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	validFlag, err := buildinfo.RuntimeHomeBuildFlag(repoRoot)
	if err != nil {
		t.Fatalf("runtime home build flag: %v", err)
	}
	valid := buildBootstrapProbe(t, repoRoot, validFlag)
	malformed := buildBootstrapProbe(t, repoRoot, "-X github.com/vrooli/vrooli/internal/buildinfo.RuntimeHomeSnapshotBase64=not-base64")
	missing := buildBootstrapProbe(t, repoRoot, "")

	// Diagnosis: with a clean home, no repo root and no pinned authority, the
	// exact ownership writer fails closed instead of guessing a source tree.
	runBootstrapProbe(t, missing, "record-without-bootstrap", "EXPECTED_REPO_CONTRACT_NOT_FOUND")
	// Fix: the compiled authority pins the canonical runtime home and the same
	// ownership writer succeeds.
	runBootstrapProbe(t, valid, "bootstrap-required-then-record", "REGISTERED")
	// Malformed embedded authority always fails closed.
	runBootstrapProbe(t, malformed, "bootstrap-malformed", "REJECTED")
	// Missing authority fails closed for source-free packaged consumers and is
	// a no-op for existing source/developer builds.
	runBootstrapProbe(t, missing, "bootstrap-missing-required", "REJECTED")
	runBootstrapProbe(t, missing, "bootstrap-missing-optional", "NOOP")
}
