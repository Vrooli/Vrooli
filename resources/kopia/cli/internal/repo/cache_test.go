package repo_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	storage "github.com/vrooli/vrooli/internal/kopiastorage"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/kexec"
	"github.com/vrooli/vrooli/resources/kopia/cli/internal/registry"
)

// connecting writes the config that kopia leaves when it connects.
type connecting struct{ args []string }

func (c *connecting) Run(_ context.Context, call kexec.Call) ([]byte, error) {
	c.args = call.Args
	config := map[string]any{
		"storage": map[string]any{"type": "filesystem", "config": map[string]any{"path": c.after("--path")}},
		"caching": map[string]any{"cacheDirectory": c.after("--cache-directory")},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	return nil, os.WriteFile(c.after("--config-file"), raw, 0o600)
}

func (c *connecting) after(flag string) string {
	if i := slices.Index(c.args, flag); i >= 0 && i+1 < len(c.args) {
		return c.args[i+1]
	}
	return ""
}

// needsConnect is what `repo list` tells its callers.
func needsConnect(t *testing.T, h harness) bool {
	t.Helper()
	var out bytes.Buffer
	h.svc.Out = &out
	if err := h.svc.List(t.Context(), []string{"--json"}); err != nil {
		t.Fatal(err)
	}
	var listed []struct {
		Name      string
		Reconnect bool
	}
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil || len(listed) != 1 || listed[0].Name != "nightly" {
		t.Fatalf("list = %s (%v)", out.Bytes(), err)
	}
	return listed[0].Reconnect
}

func registered(t *testing.T, h harness, path string) {
	t.Helper()
	h.store.SeedPassphrase("nightly", "existing-repository-passphrase")
	if err := h.reg.Upsert(registry.Entry{
		Name: "nightly", Backend: registry.BackendFilesystem, Path: path,
		ConfigFile: h.rt.RepoConfigFile("nightly"), CacheDir: h.rt.RepoCacheDir("nightly"),
	}); err != nil {
		t.Fatal(err)
	}
}

// Every command looks through the whole cache first. On the repository's own
// disk that costs more than the cache ever saves.
func TestACacheOnTheRepositorysDiskIsSmallAndStartsEmpty(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a storage policy asks findmnt, which this test replaces by a shell script")
	}
	h, disk, tools := newHarness(t), t.TempDir(), t.TempDir()
	// The host's own disk is another one than everything below disk.
	script := "#!/bin/sh\ncase \"$3\" in \"" + disk + "\"*) id=usb ;; *) id=host ;; esac\nprintf '{\"filesystems\":[{\"uuid\":\"%s\"}]}' $id\n"
	if err := os.WriteFile(filepath.Join(tools, "findmnt"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	h.rt.CacheRoot = filepath.Join(disk, "cache")
	h.svc.Env.CacheRoot = h.rt.CacheRoot
	h.svc.Env.StoragePolicy = storage.Policy{FilesystemUUID: "usb", CacheRoot: h.rt.CacheRoot}
	h.svc.Resolver.StoragePolicy = h.svc.Env.StoragePolicy
	kopia := &connecting{}
	h.svc.Runner = kopia
	path := filepath.Join(disk, "nightly.kopia")
	registered(t, h, path)
	full := filepath.Join(h.rt.RepoCacheDir("nightly"), "contents", "old")
	if err := os.MkdirAll(full, 0o700); err != nil {
		t.Fatal(err)
	}

	if !needsConnect(t, h) {
		t.Fatal("nobody is told that this repository still uses its old cache")
	}
	if err := h.svc.Connect(t.Context(), []string{"--name", "nightly", "--backend", "filesystem", "--path", path}); err != nil {
		t.Fatal(err)
	}
	cache := kopia.after("--cache-directory")
	if kopia.after("--content-cache-size-mb") != "1" || kopia.after("--metadata-cache-size-mb") == "" {
		t.Fatalf("connected with %v", kopia.args)
	}
	if _, err := os.Stat(cache); filepath.Dir(cache) == filepath.Dir(h.rt.RepoCacheDir("nightly")) || !os.IsNotExist(err) {
		t.Fatalf("the cache %s is not a new one: %v", cache, err)
	}
	if _, err := os.Stat(full); err != nil {
		t.Fatalf("connecting removed the old cache, which can take hours: %v", err)
	}
	if needsConnect(t, h) {
		t.Fatal("it would be connected anew before every backup")
	}
}

// Without a policy the cache is on the host's disk, where it saves reading from
// a slower or a paid one. That holds on every system.
func TestACacheElsewhereKeepsItsSizeAndItsPlace(t *testing.T) {
	h := newHarness(t)
	kopia := &connecting{}
	h.svc.Runner = kopia
	path := filepath.Join(t.TempDir(), "nightly.kopia")
	registered(t, h, path)
	if needsConnect(t, h) {
		t.Fatal("it has to be connected anew")
	}
	if err := h.svc.Connect(t.Context(), []string{"--name", "nightly", "--backend", "filesystem", "--path", path}); err != nil {
		t.Fatal(err)
	}
	if kopia.after("--cache-directory") != h.rt.RepoCacheDir("nightly") || kopia.after("--content-cache-size-mb") != "" || kopia.after("--metadata-cache-size-mb") != "" {
		t.Fatalf("connected with %v", kopia.args)
	}
}
