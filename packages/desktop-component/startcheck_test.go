package desktopcomponent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopProofNeedsCompleteNativeSession(t *testing.T) {
	hex := func(s string) string { return strings.Repeat(s, 64) }
	valid := StartCheck{
		SchemaVersion: 2, Started: true, OS: "windows", Arch: "amd64", Isolation: DesktopIsolation("windows"),
		SHA256: hex("1"), TreeSHA256: hex("2"), CheckedAt: time.Unix(1, 0).UTC(),
		Windows: WindowsIsolation{HostBuild: 26100, CheckerSHA256: hex("3"),
			SandboxSHA256: hex("4"), ConfigurationSHA256: hex("5"), SessionSHA256: hex("6")},
	}
	entry := Entry{Kind: KindApp, Desktop: &DesktopLaunch{}, OS: valid.OS, Arch: valid.Arch,
		SHA256: valid.SHA256, TreeSHA256: valid.TreeSHA256}
	for name, mutate := range map[string]func(*StartCheck){
		"complete":       func(*StartCheck) {},
		"unknown worker": func(s *StartCheck) { s.Windows = WindowsIsolation{} },
		"older host":     func(s *StartCheck) { s.Windows.HostBuild = 26000 },
		"no checker":     func(s *StartCheck) { s.Windows.CheckerSHA256 = "" },
		"unknown cli":    func(s *StartCheck) { s.Windows.SandboxSHA256 = hex("z") },
		"unknown policy": func(s *StartCheck) { s.Windows.ConfigurationSHA256 = "invalid" },
		"no session":     func(s *StartCheck) { s.Windows.SessionSHA256 = "" },
		"other target":   func(s *StartCheck) { s.Arch = "arm64" },
		"emulated":       func(s *StartCheck) { s.Isolation = "wine" },
	} {
		t.Run(name, func(t *testing.T) {
			receipt := valid
			mutate(&receipt)
			current := entry
			current.Startup = &receipt
			if current.HasDesktopProof() != (name == "complete") {
				t.Fatal("incorrect platform proof acceptance")
			}
		})
	}
	if DesktopIsolation("unsupported") != "" {
		t.Fatal("unsupported isolation")
	}
	linux := valid
	linux.OS, linux.Isolation = "linux", DesktopIsolation("linux")
	entry.OS, entry.Startup = "linux", &linux
	if entry.HasDesktopProof() {
		t.Fatal("Windows worker evidence accepted for Linux")
	}
}

func TestReviewRejectsAmbiguousStartupResult(t *testing.T) {
	stage := t.TempDir()
	entry := Entry{SHA256: strings.Repeat("a", 64)}
	for _, suffix := range []string{",\"emulation\":true}", "} {}"} {
		data := `{"sha256":"` + entry.SHA256 + `","started":true` + suffix
		if err := os.WriteFile(filepath.Join(stage, StartCheckFile), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RequireStarted(stage, entry); err == nil {
			t.Fatal("ambiguous check qualified")
		}
	}
}

func TestOnlyAPackageThatStartedMayBeOffered(t *testing.T) {
	entry := Entry{SHA256: strings.Repeat("a", 64)}
	for _, test := range []struct {
		name  string
		check *StartCheck
		want  string
	}{
		{"started", &StartCheck{SHA256: entry.SHA256, Started: true}, ""},
		{"did not start", &StartCheck{SHA256: entry.SHA256, Reason: "it has no database driver"}, "it has no database driver"},
		{"another package", &StartCheck{SHA256: strings.Repeat("b", 64), Started: true}, "another package"},
		{"never tried", nil, "nobody has seen"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stage := t.TempDir()
			if test.check != nil {
				raw, err := json.Marshal(test.check)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(stage, StartCheckFile), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := RequireStarted(stage, entry)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("err = %v, want %q", err, test.want)
			}
		})
	}
}
