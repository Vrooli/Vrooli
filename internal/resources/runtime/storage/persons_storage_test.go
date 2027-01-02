package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useAccount gives a test an account with a home of its own, so that nothing
// here ever names the real one.
func useAccount(t *testing.T) string {
	t.Helper()
	home, previous := t.TempDir(), accountHome
	accountHome = func() string { return home }
	t.Cleanup(func() { accountHome = previous })
	return home
}

func resolverFor(t *testing.T, home string, set map[string]string) *Resolver {
	t.Helper()
	resolver, err := NewResolver(ResolverConfig{
		RuntimeOS:     "linux",
		EnvGet:        func(key string) string { return set[key] },
		UserHomeDir:   func() (string, error) { return home, nil },
		UserConfigDir: func() (string, error) { return filepath.Join(home, ".config"), nil },
		UserCacheDir:  func() (string, error) { return filepath.Join(home, ".cache"), nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return resolver
}

func TestATestNeverGetsThePersonsEngineData(t *testing.T) {
	home := useAccount(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(home, link); err != nil {
		t.Skip("this system has no links here")
	}
	for name, resolver := range map[string]*Resolver{
		"the account's home":          resolverFor(t, home, nil),
		"a link to it":                resolverFor(t, link, nil),
		"only the data folder's name": resolverFor(t, t.TempDir(), map[string]string{envDataRoot: filepath.Join(home, ".local", "share")}),
	} {
		if paths, err := resolver.Resolve(Options{ResourceID: "store"}); err == nil || !strings.Contains(err.Error(), "a test may not") {
			t.Errorf("%s: got %+v, %v; want a refusal", name, paths, err)
		}
		if root, err := resolver.ResourcesRoot(ClassLogs, ""); err == nil {
			t.Errorf("%s: got the folder of all engines, %s", name, root)
		}
	}
	for name, resolver := range map[string]*Resolver{
		"another home":        resolverFor(t, t.TempDir(), nil),
		"a folder of its own": resolverFor(t, home, map[string]string{envStorageRoot: t.TempDir()}),
	} {
		if _, err := resolver.Resolve(Options{ResourceID: "store"}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An installed program is not a test, so what decides there is tested by itself.
func TestOnlyAnotherVrooliHomeCountsAsItsOwn(t *testing.T) {
	home := useAccount(t)
	for own, want := range map[string]bool{
		"":                              false,
		filepath.Join(home, ".vrooli"):  false,
		filepath.Join(t.TempDir(), "x"): true,
	} {
		t.Setenv("VROOLI_HOME", own)
		if got := hasOwnHome(); got != want && os.Geteuid() != 0 {
			t.Errorf("VROOLI_HOME=%q: own home = %v, want %v", own, got, want)
		}
	}
}

func TestATestNeverGetsThePersonsEngineFiles(t *testing.T) {
	home := useAccount(t)
	for folder, refused := range map[string]bool{
		filepath.Join(home, ".vrooli", "artifacts"):        true,
		filepath.Join(home, ".vrooli", "tmp", "go-work/x"): false,
		filepath.Join(t.TempDir(), "artifacts"):            false,
	} {
		if err := RefusePersonsRuntimeFolder(folder); (err != nil) != refused {
			t.Errorf("%s: %v, want refused = %v", folder, err, refused)
		}
	}
}
