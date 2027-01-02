package main

import (
	"os"
	"path/filepath"
	"testing"

	portfolioReadH "personal-planner/handlers/portfolioread"
)

func TestPlannerPortfolioReaderAtHomeResolvesLocalInstall(t *testing.T) {
	home := t.TempDir()
	install := filepath.Join(home, ".vrooli", "portfolio", "steward", "bin")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(install, "steward.py")
	if err := os.WriteFile(entry, []byte("# synthetic fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reader, err := plannerPortfolioReaderAtHome(home, home)
	if err != nil {
		t.Fatalf("plannerPortfolioReaderAtHome returned error: %v", err)
	}
	got, ok := reader.(portfolioReadH.ExecReader)
	if !ok {
		t.Fatalf("reader type = %T, want ExecReader", reader)
	}
	want := portfolioReadH.ExecReader{"python3", entry}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("argv = %#v, want %#v", got, want)
	}
}

func TestPlannerPortfolioReaderAtHomeRejectsInvalidOrOtherHome(t *testing.T) {
	home := t.TempDir()
	install := filepath.Join(home, ".vrooli", "portfolio", "steward", "bin")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(install, "steward.py"), []byte("# synthetic fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	otherHome := t.TempDir()
	for _, tc := range []struct {
		name, home, accountHome string
	}{
		{name: "missing HOME"},
		{name: "relative HOME", home: "~/.vrooli", accountHome: home},
		{name: "different OS user", home: home, accountHome: otherHome},
		{name: "missing home", home: filepath.Join(home, "missing"), accountHome: filepath.Join(home, "missing")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, err := plannerPortfolioReaderAtHome(tc.home, tc.accountHome)
			if err != nil || reader != nil {
				t.Fatalf("reader = %#v, err = %v; want no reader and no startup error", reader, err)
			}
		})
	}
}

func TestPlannerPortfolioReaderAtHomeRejectsLocatorSymlinkOutsideHome(t *testing.T) {
	home := t.TempDir()
	otherHome := t.TempDir()
	install := filepath.Join(home, ".vrooli", "portfolio", "steward", "bin")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(otherHome, "steward.py")
	if err := os.WriteFile(outside, []byte("# synthetic fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(install, "steward.py")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	reader, err := plannerPortfolioReaderAtHome(home, home)
	if err != nil || reader != nil {
		t.Fatalf("reader = %#v, err = %v; want no reader and no startup error", reader, err)
	}
}

func TestPlannerPortfolioReaderImplicitDiscoveryRequiresLiveVariant(t *testing.T) {
	home := t.TempDir()
	install := filepath.Join(home, ".vrooli", "portfolio", "steward", "bin")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(install, "steward.py")
	if err := os.WriteFile(entry, []byte("# synthetic fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		variant string
		want    bool
	}{
		{variant: "", want: true},
		{variant: "live", want: true},
		{variant: " LIVE ", want: true},
		{variant: "shadow"},
		{variant: "presentation"},
	} {
		t.Run("variant="+tc.variant, func(t *testing.T) {
			env := map[string]string{"HOME": home, "VROOLI_VARIANT": tc.variant}
			reader, err := plannerPortfolioReaderFor(func(key string) string { return env[key] }, home)
			if err != nil {
				t.Fatalf("plannerPortfolioReaderFor returned error: %v", err)
			}
			if !tc.want {
				if reader != nil {
					t.Fatalf("named variant discovered host reader %#v", reader)
				}
				return
			}
			got, ok := reader.(portfolioReadH.ExecReader)
			if !ok || len(got) != 2 || got[0] != "python3" || got[1] != entry {
				t.Fatalf("reader = %#v, want discovered %q", reader, entry)
			}
		})
	}
}

// An explicit deployment argv wins in every variant, including named ones.
func TestPlannerPortfolioReaderAcceptsExplicitArgv(t *testing.T) {
	for _, variant := range []string{"", "shadow"} {
		t.Run("variant="+variant, func(t *testing.T) {
			env := map[string]string{
				"VROOLI_VARIANT":                    variant,
				"HOME":                              "/nonexistent/fixture",
				"PERSONAL_PLANNER_PORTFOLIO_READER": `["python3","/deployment/steward.py"]`,
			}
			reader, err := plannerPortfolioReaderFor(func(key string) string { return env[key] }, "/nonexistent/account")
			if err != nil {
				t.Fatalf("explicit argv returned error: %v", err)
			}
			got, ok := reader.(portfolioReadH.ExecReader)
			if !ok || len(got) != 2 || got[0] != "python3" || got[1] != "/deployment/steward.py" {
				t.Fatalf("explicit reader = %#v, want argv-only configured reader", reader)
			}
			env["PERSONAL_PLANNER_PORTFOLIO_READER"] = "not json"
			if _, err := plannerPortfolioReaderFor(func(key string) string { return env[key] }, "/nonexistent/account"); err == nil {
				t.Fatal("invalid argv was accepted")
			}
		})
	}
}
