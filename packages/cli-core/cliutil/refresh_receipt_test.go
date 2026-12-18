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

func TestLegacyRefreshNegotiation(t *testing.T) {
	const usage = "Runtime error: cli-refresh requires kind, name, and running executable\n"
	for _, tc := range []struct {
		name, diagnostic, stdout string
		calls                    int
	}{
		{"verified", usage, "", 2},
		{"failed", usage, "", 2},
		{"missing", usage, "", 2},
		{"unbound", usage, "", 2},
		{"replaced", usage, "", 2},
		{"admission", "capacity unavailable", "", 1},
		{"nested", "installation failed: " + usage, "", 1},
		{"partial", usage, "partial output", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			image := filepath.Join(root, "demo")
			if err := os.WriteFile(image, []byte("published"), 0755); err != nil {
				t.Fatal(err)
			}
			sha, err := ImageSHA256(image)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Repeat("c", 64)
			manifest := FreshnessManifest{Version: freshnessManifestVersion, CheckType: "cli", Digest: want, ImageSHA256: sha}
			if tc.name == "unbound" {
				manifest.ImageSHA256 = ""
			}
			if tc.name == "replaced" {
				manifest.ImageSHA256 = strings.Repeat("a", 64)
			}
			request := exec.Command(os.Args[0], "cli-refresh", "resource", "demo", image)
			request.Dir, request.Env = root, []string{"TEST=1"}
			calls := 0
			c := NewStaleChecker("demo", "old", "", root)
			c.CommandRunner = func(cmd *exec.Cmd) error {
				calls++
				if calls == 1 {
					_, _ = cmd.Stderr.Write([]byte(tc.diagnostic))
					_, _ = cmd.Stdout.Write([]byte(tc.stdout))
					return errors.New("owner rejected")
				}
				if cmd.Path != request.Path || cmd.Dir != root || strings.Join(cmd.Env, ",") != "TEST=1" || strings.Join(cmd.Args[1:], " ") != "cli-refresh resource demo "+image {
					t.Fatalf("legacy request changed: %v", cmd)
				}
				if tc.name == "failed" {
					return errors.New("denied")
				}
				if tc.name == "missing" {
					return nil
				}
				return WriteFreshnessManifest(FreshnessManifestPath(image), manifest)
			}
			got, err := c.runRefresh(request, image)
			if calls != tc.calls || (tc.name == "verified" && (err != nil || got != want)) || (tc.name != "verified" && err == nil) {
				t.Fatalf("calls=%d digest=%q err=%v", calls, got, err)
			}
		})
	}
}
