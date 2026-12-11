package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func governedInputs(t *testing.T) GovernedRootInputs {
	t.Helper()
	base := t.TempDir()
	return GovernedRootInputs{
		Home:        filepath.Join(base, "home"),
		RuntimeHome: filepath.Join(base, "home", ".vrooli"),
		RepoRoot:    filepath.Join(base, "repo"),
		TempDir:     filepath.Join(base, "tmp"),
		CacheDir:    filepath.Join(base, "home", ".cache"),
		GoCache:     filepath.Join(base, "gocache"),
		GoModCache:  filepath.Join(base, "gomodcache"),
	}
}

// Every variable the three storage-manager expansions used to handle resolves
// the same way through the one shared function.
func TestResolveGovernedRootExpandsEveryDeclaredVariable(t *testing.T) {
	in := governedInputs(t)
	cases := map[string]string{
		"$USER_HOME/.cache/go-build": filepath.Join(in.Home, ".cache", "go-build"),
		"$USER_CACHE_DIR/go-build":   filepath.Join(in.CacheDir, "go-build"),
		"$HOME/cache":                filepath.Join(in.Home, "cache"),
		"${HOME}/cache":              filepath.Join(in.Home, "cache"),
		"~/cache":                    filepath.Join(in.Home, "cache"),
		"$VROOLI_HOME/tmp/go-work":   filepath.Join(in.RuntimeHome, "tmp", "go-work"),
		"${VROOLI_HOME}/cache":       filepath.Join(in.RuntimeHome, "cache"),
		"$REPO_ROOT/scratch":         filepath.Join(in.RepoRoot, "scratch"),
		"$XDG_CACHE_HOME/uv":         filepath.Join(in.CacheDir, "uv"),
		"$TMPDIR/go-build*":          filepath.Join(in.TempDir, "go-build*"),
		"$GOCACHE":                   in.GoCache,
		"$GOMODCACHE/cache":          filepath.Join(in.GoModCache, "cache"),
	}
	for raw, want := range cases {
		if got := ResolveGovernedRoot(raw, in); got != want {
			t.Errorf("ResolveGovernedRoot(%q) = %q, want %q", raw, got, want)
		}
	}
}

// An unknown or unconfigured variable stays literal, and the strict form
// refuses it rather than returning a guessed path.
func TestResolveGovernedRootLeavesUnknownVariablesVisible(t *testing.T) {
	in := governedInputs(t)
	in.GoCache = ""
	if got := ResolveGovernedRoot("$GOCACHE", in); got != "$GOCACHE" {
		t.Fatalf("unconfigured $GOCACHE resolved to %q", got)
	}
	if _, err := ResolveGovernedRootStrict("$GOCACHE", in); !errors.Is(err, ErrGovernedRootUnresolved) {
		t.Fatalf("strict resolution of an unknown variable: err = %v", err)
	}
	if _, err := ResolveGovernedRootStrict("relative/path", in); !errors.Is(err, ErrGovernedRootUnresolved) {
		t.Fatalf("strict resolution of a relative path: err = %v", err)
	}
	if got, err := ResolveGovernedRootStrict("$USER_HOME/.cache", in); err != nil || got != filepath.Join(in.Home, ".cache") {
		t.Fatalf("strict resolution of a known root = %q, %v", got, err)
	}
}

// VROOLI_HOME, when set, is the runtime home; otherwise the contract decides.
func TestHostGovernedRootInputsHonoursRuntimeHomeOverride(t *testing.T) {
	override := t.TempDir()
	t.Setenv("VROOLI_HOME", override)
	in, err := HostGovernedRootInputs("")
	if err != nil {
		t.Fatalf("HostGovernedRootInputs: %v", err)
	}
	if in.RuntimeHome != override {
		t.Fatalf("RuntimeHome = %q, want %q", in.RuntimeHome, override)
	}
}

func TestHostGovernedRootInputsUsesEffectiveGoCacheFromGOENV(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "custom-cache")
	if err := os.Mkdir(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(envFile, []byte("\nGOCACHE="+cache+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	t.Setenv("GOCACHE", "")
	t.Setenv("VROOLI_HOME", t.TempDir())
	in, err := HostGovernedRootInputs("")
	if err != nil {
		t.Fatalf("HostGovernedRootInputs: %v", err)
	}
	if in.GoCache != cache {
		t.Fatalf("GoCache = %q, want selected GOENV value %q", in.GoCache, cache)
	}
}

func TestResolveGoSettingsPrecedenceAndPlatformDefault(t *testing.T) {
	cache := t.TempDir()
	envFile := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(envFile, []byte("\nGOCACHE=/from-file\nGOCACHEPROG=/file-program\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirs := GoDirs{
		Config: func() (string, error) { return filepath.Dir(envFile), nil },
		Cache:  func() (string, error) { return cache, nil },
	}
	lookup := func(key string) string {
		if key == "GOENV" {
			return envFile
		}
		if key == "GOCACHE" {
			return "/from-process"
		}
		return ""
	}
	settings := ResolveGoSettings(lookup, dirs)
	if settings.Cache != "/from-process" || !settings.CacheFromEnv || settings.Program != "/file-program" {
		t.Fatalf("settings = %+v, want process cache and file program", settings)
	}
	settings = ResolveGoSettings(func(key string) string {
		if key == "GOENV" {
			return "off"
		}
		return ""
	}, dirs)
	if settings.EnvFile != "" || settings.Cache != filepath.Join(cache, "go-build") {
		t.Fatalf("GOENV=off settings = %+v, want platform default %q", settings, filepath.Join(cache, "go-build"))
	}
}

func TestValidateGoCacheFailsClosed(t *testing.T) {
	for _, value := range []string{"", "off", "relative/cache", "$UNRESOLVED/cache", filepath.Join(t.TempDir(), "missing-cache")} {
		if _, err := ValidateGoCache(value); err == nil {
			t.Errorf("ValidateGoCache(%q) succeeded", value)
		}
	}
	file := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateGoCache(file); err == nil {
		t.Fatal("ValidateGoCache accepted a regular file")
	}
}

func TestHostGoCacheFailsClosedForDisabledAndUnresolvedValues(t *testing.T) {
	t.Setenv("GOENV", "off")
	for _, value := range []string{"off", "$NOT_EXPANDED/cache", "relative/cache"} {
		t.Setenv("GOCACHE", value)
		if _, err := HostGoCache(); err == nil {
			t.Errorf("HostGoCache accepted GOCACHE=%q", value)
		}
	}
	in, err := HostGovernedRootInputs("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveGovernedRootStrict("$GOCACHE", in); !errors.Is(err, ErrGovernedRootUnresolved) {
		t.Fatalf("strict disabled-cache root resolution error = %v", err)
	}
}

func TestGovernedGoCacheRootFailsClosedWhenCacheIsUnusable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-cache-directory")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", "off")
	t.Setenv("GOCACHE", file)
	t.Setenv("VROOLI_HOME", t.TempDir())
	in, err := HostGovernedRootInputs("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveGovernedRootStrict("$GOCACHE", in); !errors.Is(err, ErrGovernedRootUnresolved) {
		t.Fatalf("strict unusable-cache root resolution error = %v", err)
	}
	t.Setenv("GOCACHE", filepath.Join(t.TempDir(), "missing-cache"))
	in, err = HostGovernedRootInputs("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveGovernedRootStrict("$GOCACHE", in); !errors.Is(err, ErrGovernedRootUnresolved) {
		t.Fatalf("strict missing-cache root resolution error = %v", err)
	}
}
