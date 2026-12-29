package installation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestJoinReleaseOnlyOffersThisInstalledSource(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "installed")
	t.Setenv("VROOLI_ROOT", root)
	// A generic shell override must never select what another computer downloads.
	t.Setenv("VROOLI_VERSION", "v9.9.9")
	if got := JoinRelease(); got != "" {
		t.Fatalf("offered %q without a receipt", got)
	}
	path := repocontract.ReleaseReceiptPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(raw []byte) {
		t.Helper()
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write([]byte("{"))
	if got := JoinRelease(); got != "" {
		t.Fatalf("offered %q from an unreadable receipt", got)
	}
	release := repocontract.ReleaseReceipt{
		SchemaVersion: repocontract.ReleaseReceiptSchemaVersion, Channel: repocontract.ChannelRelease, Version: "v1.2.3",
		Revision: strings.Repeat("a", 40), SourceDigest: strings.Repeat("b", 64), SourceRoot: root, RunsFrom: root,
	}
	for name, change := range map[string]func(*repocontract.ReleaseReceipt){
		"installed":         nil,
		"different runtime": func(r *repocontract.ReleaseReceipt) { r.RunsFrom = home },
		"another tree":      func(r *repocontract.ReleaseReceipt) { r.SourceRoot = home },
		"edge":              func(r *repocontract.ReleaseReceipt) { r.Channel = repocontract.ChannelEdge },
		"mutable":           func(r *repocontract.ReleaseReceipt) { r.Version = "latest" },
		"wrong version":     func(r *repocontract.ReleaseReceipt) { r.Version = "v1.2" },
		"dirty":             func(r *repocontract.ReleaseReceipt) { r.Dirty = true },
		"command only":      func(r *repocontract.ReleaseReceipt) { r.CLIOnly = true },
		"no digest":         func(r *repocontract.ReleaseReceipt) { r.SourceDigest = "" },
		"no revision":       func(r *repocontract.ReleaseReceipt) { r.Revision = "" },
	} {
		t.Run(name, func(t *testing.T) {
			receipt, want := release, ""
			if change == nil {
				want = release.Version
			} else {
				change(&receipt)
			}
			data, err := json.Marshal(receipt)
			if err != nil {
				t.Fatal(err)
			}
			write(data)
			if got := JoinRelease(); got != want {
				t.Fatalf("offered %q, want %q", got, want)
			}
		})
	}
}
