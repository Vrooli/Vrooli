package installation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestSuggestedReleaseTagUsesTheInstalledReleaseWithoutSourceRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Desktop app bundles do not receive VROOLI_ROOT or a source root.
	t.Setenv("VROOLI_ROOT", "")
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(receipt repocontract.ReleaseReceipt) {
		t.Helper()
		data, err := json.Marshal(receipt)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	release := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease, Version: "v1.2.3",
		Revision: strings.Repeat("a", 40), InstallDir: filepath.Join(home, "release"), BinaryPath: filepath.Join(home, "release", "vrooli"),
		RunsFrom: filepath.Join(home, "release"),
	}
	if got := SuggestedReleaseTag(); got != "" {
		t.Fatalf("suggested %q without a receipt", got)
	}
	for name, want := range map[string]string{
		"release":           "v1.2.3",
		"range":             "",
		"cli only":          "",
		"dirty":             "",
		"no revision":       "",
		"floating latest":   "",
		"floating main":     "",
		"short semver":      "",
	} {
		t.Run(name, func(t *testing.T) {
			receipt := release
			switch name {
			case "range":
				receipt.Channel = repocontract.ChannelEdge
			case "cli only":
				receipt.CLIOnly = true
			case "dirty":
				receipt.Dirty = true
			case "no revision":
				receipt.Revision = ""
			case "floating latest":
				receipt.Version = "latest"
			case "floating main":
				receipt.Version = "main"
			case "short semver":
				receipt.Version = "v1.2"
			}
			write(receipt)
			if got := SuggestedReleaseTag(); got != want {
				t.Fatalf("suggested tag = %q, want %q", got, want)
			}
		})
	}
	t.Run("unreadable", func(t *testing.T) {
		if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := SuggestedReleaseTag(); got != "" {
			t.Fatalf("suggested %q from unreadable receipt", got)
		}
	})
}
