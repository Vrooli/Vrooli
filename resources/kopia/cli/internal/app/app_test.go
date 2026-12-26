package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	storage "github.com/vrooli/vrooli/internal/kopiastorage"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/maintenance"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/policy"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/repo"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/snapshot"
)

func TestNewBuildsResourceApp(t *testing.T) {
	a, err := New("fp", "ts", "")
	if err != nil {
		t.Fatalf("New error = %v", err)
	}
	if a == nil || a.CLI == nil {
		t.Fatal("expected non-nil app + CLI")
	}
	if a.StaleChecker == nil {
		t.Fatal("expected non-nil stale checker")
	}
}

func TestNewRequiresConsumerFilesystemUUID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	config := filepath.Join(home, "relocated")
	t.Setenv("KOPIA_CONFIG_DIR", config)
	t.Setenv("KOPIA_REQUIRE_FILESYSTEM_UUID", "external-uuid")

	if _, err := New("fp", "ts", ""); err == nil || !strings.Contains(err.Error(), "external-uuid") {
		t.Fatalf("missing storage policy must fail: %v", err)
	}
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	writePolicy := func(uuid string) {
		t.Helper()
		raw, err := json.Marshal(storage.Policy{FilesystemUUID: uuid, CacheRoot: filepath.Join(home, "cache")})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(config, storage.PolicyFilename), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writePolicy("wrong-uuid")
	if _, err := New("fp", "ts", ""); err == nil || !strings.Contains(err.Error(), "wrong-uuid") {
		t.Fatalf("conflicting storage policy must fail: %v", err)
	}
	writePolicy("EXTERNAL-UUID")
	if _, err := New("fp", "ts", ""); err != nil {
		t.Fatalf("matching storage policy must permit metadata access: %v", err)
	}
}

func TestSubcommandSurface(t *testing.T) {
	a, err := New("fp", "ts", "")
	if err != nil {
		t.Fatalf("New error = %v", err)
	}
	groups := subcommandGroups(a, repo.Service{}, snapshot.Service{}, policy.Service{}, maintenance.Service{})

	want := map[string][]string{
		"repo":        {"create", "connect", "status", "stats", "list", "inventory-filesystem", "disconnect", "delete", "validate", "damage-scan", "cache-probe", "repair-format-plan", "index-recovery-scan", "index-recovery-commit", "orphan-temp-blob-commit", "restore-from-temp", "quarantine-orphan-temp-blob"},
		"snapshot":    {"create", "list", "browse", "restore", "verify", "delete"},
		"policy":      {"set", "show", "list"},
		"maintenance": {"run", "set"},
	}
	got := map[string][]string{}
	for _, g := range groups {
		var subs []string
		for _, c := range g.Subcommands {
			if c.Run == nil {
				t.Errorf("subcommand %s %s has no Run handler", g.Name, c.Name)
			}
			subs = append(subs, c.Name)
		}
		got[g.Name] = subs
	}

	for group, subs := range want {
		gotSubs, ok := got[group]
		if !ok {
			t.Errorf("missing command group %q", group)
			continue
		}
		set := map[string]bool{}
		for _, s := range gotSubs {
			set[s] = true
		}
		for _, s := range subs {
			if !set[s] {
				t.Errorf("group %q missing subcommand %q (have %v)", group, s, gotSubs)
			}
		}
	}
}
