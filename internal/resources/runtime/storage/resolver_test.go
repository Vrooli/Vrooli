package storage

import (
	"path/filepath"
	"strings"
	"testing"
)

func newLinuxTestResolver(t *testing.T, values map[string]string) *Resolver {
	t.Helper()
	r, err := NewResolver(ResolverConfig{
		RuntimeOS: "linux",
		EnvGet:    func(key string) string { return values[key] },
		UserHomeDir: func() (string, error) {
			return "/home/tester", nil
		},
		UserConfigDir: func() (string, error) {
			return "/home/tester/.config", nil
		},
		UserCacheDir: func() (string, error) {
			return "/home/tester/.cache", nil
		},
	})
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}
	return r
}

func TestResolveUsesResourceScopedPaths(t *testing.T) {
	r := newLinuxTestResolver(t, nil)
	paths, err := r.Resolve(Options{ResourceID: "postgres"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if paths.DataDir != filepath.Join("/home/tester/.local/share", "vrooli", "resources", "postgres") {
		t.Fatalf("DataDir = %q", paths.DataDir)
	}
	if paths.ConfigDir != filepath.Join("/home/tester/.config", "vrooli", "resources", "postgres") {
		t.Fatalf("ConfigDir = %q", paths.ConfigDir)
	}
	if paths.CredentialDir != filepath.Join("/home/tester/.local/share", "vrooli", "credentials", "resources", "postgres") {
		t.Fatalf("CredentialDir = %q", paths.CredentialDir)
	}
}

func TestResourcesRootUsesTheSameStateAuthorityAsResolve(t *testing.T) {
	home := t.TempDir()
	r, err := NewResolver(ResolverConfig{
		AppID:       "vrooli",
		UserHomeDir: func() (string, error) { return home, nil },
		EnvGet:      func(string) string { return "" },
	})
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}

	root, err := r.ResourcesRoot(ClassState, "")
	if err != nil {
		t.Fatalf("ResourcesRoot: %v", err)
	}
	paths, err := r.Resolve(Options{ResourceID: "redis"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got, want := paths.StateDir, filepath.Join(root, "redis"); got != want {
		t.Fatalf("StateDir = %q, want %q", got, want)
	}
}

func TestPathRejectsEscapes(t *testing.T) {
	r := newLinuxTestResolver(t, nil)
	if _, err := r.Path(Options{ResourceID: "postgres"}, ClassData, "../escape"); err == nil {
		t.Fatal("expected escape rejection")
	}
}

func TestResolveHonorsRootOverride(t *testing.T) {
	r, err := NewResolver(ResolverConfig{})
	if err != nil {
		t.Fatalf("NewResolver: %v", err)
	}
	paths, err := r.Resolve(Options{ResourceID: "redis", RootOverride: "/tmp/vrooli-res"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if paths.LogsDir != filepath.Join("/tmp/vrooli-res", "logs", "vrooli", "resources", "redis") {
		t.Fatalf("LogsDir = %q", paths.LogsDir)
	}
}

func TestResolveUsesPerClassRootOverrides(t *testing.T) {
	values := map[string]string{
		envConfigRoot:     "/custom/config",
		envDataRoot:       "/custom/data",
		envCredentialRoot: "/custom/credential",
		envCacheRoot:      "/custom/cache",
		envLogsRoot:       "/custom/logs",
		envStateRoot:      "/custom/state",
	}
	r := newLinuxTestResolver(t, values)
	paths, err := r.Resolve(Options{ResourceID: "redis"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	for class, got := range map[Class]string{
		ClassConfig:     paths.ConfigDir,
		ClassData:       paths.DataDir,
		ClassCredential: paths.CredentialDir,
		ClassCache:      paths.CacheDir,
		ClassLogs:       paths.LogsDir,
		ClassState:      paths.StateDir,
	} {
		want := filepath.Join("/custom", string(class), "vrooli", "resources", "redis")
		if class == ClassCredential {
			want = filepath.Join("/custom", string(class), "resources", "redis")
		}
		if got != want {
			t.Errorf("%s path = %q, want %q", class, got, want)
		}
	}
}

func TestResolveRejectsRelativePerClassRootOverride(t *testing.T) {
	values := map[string]string{envLogsRoot: "relative/logs"}
	r := newLinuxTestResolver(t, values)
	if _, err := r.Resolve(Options{ResourceID: "redis"}); err == nil || !strings.Contains(err.Error(), envLogsRoot+" must be absolute") {
		t.Fatalf("Resolve error = %v, want absolute-path error for %s", err, envLogsRoot)
	}
}
