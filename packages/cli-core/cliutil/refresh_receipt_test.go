package cliutil

import (
	"errors"
	"github.com/vrooli/envkit-go"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Run a real second process. Its embedded identity is fixed independently
// of the before-lock source and any subsequently published sidecar.
func TestRefreshChildReceipt(t *testing.T) {
	digest := strings.Repeat("a", 64)
	if os.Getenv("CLI_TEST_CHILD") == "1" {
		c := NewStaleChecker("fixture", digest, "", "")
		if _, err := c.CheckCommand(false); err != nil {
			os.Exit(42)
		}
		if RefreshPending() {
			os.Exit(43)
		}
		os.Exit(0)
	}
	for _, test := range []struct {
		expected string
		code     int
	}{
		{"v1:" + digest, 0}, {"v1:" + strings.Repeat("b", 64), 42}, {"v1:bad", 42},
	} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRefreshChildReceipt$")
		cmd.Env = append(selfReexecEnv(envkit.Env(os.Environ()), test.expected), "CLI_TEST_CHILD=1")
		err := cmd.Run()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != test.code {
			t.Fatalf("receipt %q: want exit %d, got %v", test.expected, test.code, err)
		}
	}
}

func TestInvalidRefreshReceiptStopsBeforeLaunch(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packages", "cli-core"), 0755); err != nil {
		t.Fatal(err)
	}
	c := NewStaleChecker("demo", "old", "", root)
	c.InstallKind, c.InstallName = "scenario", "demo"
	c.LookPathFunc = func(string) (string, error) { return os.Args[0], nil }
	c.Reexec = func(string, []string) error { t.Fatal("unexpected launch"); return nil }
	for _, output := range []string{"", "not a digest", strings.Repeat("a", 64) + "\nextra"} {
		c.CommandRunner = func(cmd *exec.Cmd) error { _, err := cmd.Stdout.Write([]byte(output)); return err }
		if restarted, err := c.autoRebuild(FreshnessSpec{SourceRoot: root}); err == nil || restarted || !strings.Contains(err.Error(), "invalid receipt") {
			t.Fatalf("output %q: %v %v", output, restarted, err)
		}
	}
}

func TestFailedSourceReadBlocksOnlyForeground(t *testing.T) {
	c := NewStaleChecker("demo", "old", "", t.TempDir())
	c.InstalledManifest = filepath.Join(t.TempDir(), "missing")
	c.FingerprintFunc = func(FreshnessSpec) (string, error) { return "", os.ErrPermission }
	if _, err := c.CheckCommand(false); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("foreground: %v", err)
	}
	if restarted, err := c.CheckCommand(true); restarted || err != nil {
		t.Fatalf("hook: %v %v", restarted, err)
	}
}
