package openemr

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/kopiastorage"
)

func TestKopiaBackupStoragePolicyRejectsOtherFilesystem(t *testing.T) {
	owner, _, _ := fixtureOwner(t)
	volume := t.TempDir()
	writeKopiaStoragePolicy(t, owner.Home, volume)
	destination := filepath.Join(t.TempDir(), "repository")
	p, err := owner.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	_, err = owner.backupKopiaSnapshot(context.Background(), "demo", p.Snapshots, destination)
	if err == nil || !strings.Contains(err.Error(), "requires mounted filesystem UUID") {
		t.Fatalf("expected storage policy refusal, got %v", err)
	}
	for _, path := range []string{destination, p.KopiaSecret, p.KopiaRoot, filepath.Join(volume, "cache")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("refused backup created %s or encountered unexpected error: %v", path, err)
		}
	}
}

func TestKopiaCredentialMigrationCopiesForwardWithoutDeletingLegacyMaterial(t *testing.T) {
	owner, _, _ := fixtureOwner(t)
	owner.CredentialRoot = filepath.Join(t.TempDir(), "credentials")
	p, err := owner.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	repoKey := "kopia-test-repository"
	legacyConfig := filepath.Join(p.LegacyKopiaRoot, repoKey+".config")
	if err := os.MkdirAll(filepath.Dir(legacyConfig), 0o700); err != nil {
		t.Fatal(err)
	}
	configBytes := []byte("synthetic private repository config\n")
	if err := os.WriteFile(legacyConfig, configBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p.LegacyKopiaSecret), 0o700); err != nil {
		t.Fatal(err)
	}
	passwordBytes := []byte("synthetic-old-password\n")
	if err := os.WriteFile(p.LegacyKopiaSecret, passwordBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(p.KopiaRoot, repoKey+".config")
	if err := owner.migrateKopiaConfig(p, repoKey, destination, filepath.Join(p.Root, repoKey+".config")); err != nil {
		t.Fatal(err)
	}
	password, err := owner.ensureKopiaSecret(p.KopiaSecret, p.LegacyKopiaSecret)
	if err != nil {
		t.Fatal(err)
	}
	if password != strings.TrimSpace(string(passwordBytes)) {
		t.Fatalf("Kopia password = %q, want copied fixture", password)
	}
	for source, target := range map[string]string{legacyConfig: destination, p.LegacyKopiaSecret: p.KopiaSecret} {
		sourceBytes, err := os.ReadFile(source)
		if err != nil {
			t.Fatalf("legacy source %s not preserved: %v", source, err)
		}
		targetBytes, err := os.ReadFile(target)
		if err != nil || string(sourceBytes) != string(targetBytes) {
			t.Errorf("copied target %s = %q, err=%v; source remains %q", target, targetBytes, err, sourceBytes)
		}
		info, err := os.Stat(target)
		if err != nil {
			t.Errorf("target %s: %v", target, err)
		} else if info.Mode().Perm() != 0o600 {
			t.Errorf("target %s mode=%v, want 0600", target, info.Mode().Perm())
		}
	}
	for _, dir := range []string{p.KopiaRoot, filepath.Dir(p.KopiaSecret)} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Errorf("credential dir %s: %v", dir, err)
		} else if info.Mode().Perm() != 0o700 {
			t.Errorf("credential dir %s mode=%v, want 0700", dir, info.Mode().Perm())
		}
	}
}

func TestKopiaBackupReconnectsWithApprovedCache(t *testing.T) {
	if _, err := exec.LookPath("kopia"); err != nil {
		t.Skip("Kopia is required for native repository integration")
	}
	owner, _, _ := fixtureOwner(t)
	t.Setenv("HOME", owner.Home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(owner.Home, ".cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(owner.Home, ".config"))
	t.Setenv("KOPIA_CONFIG_DIR", "")
	p, err := owner.paths("demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{p.Snapshots, filepath.Dir(p.KopiaSecret)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p.Snapshots, "fixture.txt"), []byte("synthetic fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	volume := t.TempDir()
	destination := filepath.Join(volume, "repository")
	ctx := context.Background()
	if receipt, err := owner.backupKopiaSnapshot(ctx, "demo", p.Snapshots, destination); err != nil || receipt.Status != "backup-verified" {
		t.Fatalf("initialize repository without policy: %+v, %v", receipt, err)
	}
	configs, err := filepath.Glob(filepath.Join(p.KopiaRoot, "*.config"))
	if err != nil || len(configs) != 1 {
		t.Fatalf("expected one OpenEMR Kopia config, got %v, %v", configs, err)
	}
	connection, err := kopiastorage.ReadNativeConnection(configs[0])
	if err != nil || connection.CachePath != filepath.Join(p.KopiaRoot, "cache") {
		t.Fatalf("unexpected legacy cache: %+v, %v", connection, err)
	}

	writeKopiaStoragePolicy(t, owner.Home, volume)
	// An override must never hide the installed host policy.
	t.Setenv("KOPIA_CONFIG_DIR", filepath.Join(owner.Home, "alternate-config"))
	if receipt, err := owner.backupKopiaSnapshot(ctx, "demo", p.Snapshots, destination); err != nil || receipt.Status != "backup-verified" {
		t.Fatalf("reconnect repository with policy: %+v, %v", receipt, err)
	}
	connection, err = kopiastorage.ReadNativeConnection(configs[0])
	cacheRoot := filepath.Join(volume, "cache")
	expected := filepath.Join(cacheRoot, "openemr", "demo", strings.TrimSuffix(filepath.Base(configs[0]), ".config"))
	if err != nil || connection.RepositoryPath != destination || connection.CachePath != expected || connection.ReadOnly {
		t.Fatalf("Kopia did not rebind its cache to the approved volume: %+v, %v", connection, err)
	}
	for _, path := range []string{expected, filepath.Join(cacheRoot, "logs"), filepath.Join(cacheRoot, "tmp")} {
		if info, err := os.Stat(path); err != nil || !info.IsDir() {
			t.Errorf("missing on-volume runtime directory %s: %v", path, err)
		}
	}
}

func writeKopiaStoragePolicy(t *testing.T, home, volume string) {
	t.Helper()
	config := filepath.Join(home, ".config", "vrooli", "resources", "kopia")
	if err := os.MkdirAll(config, 0o700); err != nil {
		t.Fatal(err)
	}
	policy, err := json.Marshal(kopiastorage.Policy{FilesystemUUID: "backup-volume", CacheRoot: filepath.Join(volume, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, kopiastorage.PolicyFilename), policy, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	findmnt := `#!/bin/sh
while [ "$#" -gt 0 ]; do
  if [ "$1" = --target ]; then
    shift
    target=$1
    break
  fi
  shift
done
case "$target" in
  "$OPENEMR_TEST_KOPIA_VOLUME"|"$OPENEMR_TEST_KOPIA_VOLUME"/*) uuid=backup-volume ;;
  *) uuid=root-volume ;;
esac
printf '{"filesystems": [{"target": "%s", "uuid": "%s"}]}\n' "$target" "$uuid"
`
	if err := os.WriteFile(filepath.Join(bin, "findmnt"), []byte(findmnt), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPENEMR_TEST_KOPIA_VOLUME", volume)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
