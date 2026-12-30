package setup

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/scenario"
)

func forbidSetupHostEffects(t *testing.T, svc *setupService) {
	t.Helper()
	fail := func(name string) {
		t.Helper()
		t.Fatalf("account setup called host setup effect %s", name)
	}
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		fail("resolveHostRequirements")
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(string, hostreq.Resolution) (hostreqkit.Report, error) {
		fail("inspectRequirements")
		return hostreqkit.Report{}, nil
	}
	svc.deps.ensureRequirements = func(hostreqkit.EnsureOptions, hostreq.Resolution) (hostreqkit.Report, error) {
		fail("ensureRequirements")
		return hostreqkit.Report{}, nil
	}
	svc.deps.ensureBootstrapTools = func(string, hostreqkit.EnsureOptions, []string) error {
		fail("ensureBootstrapTools")
		return nil
	}
	svc.deps.installPrivilegeBroker = func(context.Context, string, Options, io.Writer, io.Writer) (privilegebroker.SetupStatus, error) {
		fail("installPrivilegeBroker")
		return privilegebroker.SetupStatus{}, nil
	}
	svc.deps.newSetupPrivilegeSession = func(context.Context, string, io.Writer, io.Writer) setupPrivilegeSession {
		fail("newSetupPrivilegeSession")
		return nil
	}
	svc.deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error {
		fail("configureCredentialBackend")
		return nil
	}
	svc.deps.newCLIInstallManager = func(string, string) (cliInstallManager, error) {
		fail("newCLIInstallManager")
		return nil, nil
	}
	svc.deps.recordProjectInstall = func(string, string) error {
		fail("recordProjectInstall")
		return nil
	}
	svc.deps.markComplete = func(string, string, string) error {
		fail("markComplete")
		return nil
	}
	svc.deps.syncResourceSchema = func(string) error {
		fail("syncResourceSchema")
		return nil
	}
	svc.deps.resourceController = func(string, string) resourceRunner {
		fail("resourceController")
		return nil
	}
	svc.deps.onboardingPortCommandRunner = func(context.Context, string, ...string) ([]byte, error) {
		fail("onboardingPortCommandRunner")
		return nil, nil
	}
	svc.deps.openOnboardingURL = func(string) error {
		fail("openOnboardingURL")
		return nil
	}
	svc.deps.onboardingCLIExecutable = func() (string, error) {
		fail("onboardingCLIExecutable")
		return "", nil
	}
	svc.deps.runOnboardingCLI = func(context.Context, string, string, io.Reader, io.Writer, io.Writer) error {
		fail("runOnboardingCLI")
		return nil
	}
}

func assertDirEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("account setup wrote into %s: %v", dir, names)
	}
}

func TestSetupAccountRejectsMinimalBeforeSideEffects(t *testing.T) {
	svc := stubSetupDeps(t)
	forbidSetupHostEffects(t, svc)
	hostCalled, loadCalled := false, false
	svc.deps.currentHost = func() hostreqkit.Host {
		hostCalled = true
		return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) {
		loadCalled = true
		return scenario.Scenario{}, nil
	}
	root, home := t.TempDir(), t.TempDir()
	err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "account", Profile: ProfileMinimal}, io.Discard, io.Discard)
	if err == nil {
		t.Fatal("account setup accepted minimal profile")
	}
	if hostCalled || loadCalled {
		t.Fatalf("minimal account setup touched host=%t load=%t", hostCalled, loadCalled)
	}
	assertDirEmpty(t, root)
	assertDirEmpty(t, home)
}

func TestSetupAccountHonorsContextAndValidatesCheckout(t *testing.T) {
	t.Run("canceled context", func(t *testing.T) {
		svc := stubSetupDeps(t)
		forbidSetupHostEffects(t, svc)
		hostCalled := false
		svc.deps.currentHost = func() hostreqkit.Host {
			hostCalled = true
			return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := svc.RunSetupWithOptions(t.TempDir(), t.TempDir(), Options{
			Context: ctx, Subcommand: "account", Profile: ProfileProduction,
		}, io.Discard, io.Discard)
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		if hostCalled {
			t.Fatal("canceled account setup validated host")
		}
	})

	t.Run("host validation", func(t *testing.T) {
		svc := stubSetupDeps(t)
		forbidSetupHostEffects(t, svc)
		svc.deps.currentHost = func() hostreqkit.Host {
			return hostreqkit.Host{SupportsSetup: false}
		}
		err := svc.RunSetupWithOptions(t.TempDir(), t.TempDir(), Options{
			Subcommand: "account", Profile: ProfileProduction,
		}, io.Discard, io.Discard)
		if err == nil {
			t.Fatal("account setup accepted unsupported host")
		}
	})

	t.Run("live checkout validation", func(t *testing.T) {
		svc := stubSetupDeps(t)
		forbidSetupHostEffects(t, svc)
		svc.deps.currentHost = func() hostreqkit.Host {
			return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
		}
		svc.deps.loadProject = func(string) (scenario.Scenario, error) {
			return scenario.Scenario{}, errors.New("live checkout is not a Vrooli project")
		}
		err := svc.RunSetupWithOptions(t.TempDir(), t.TempDir(), Options{
			Subcommand: "account", Profile: ProfileProduction,
		}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "live checkout is not a Vrooli project") {
			t.Fatalf("err = %v, want loadProject failure", err)
		}
	})
}

func TestSetupAccountSuccessStillWritesNothing(t *testing.T) {
	for _, profileName := range []string{ProfileDevelopment, ProfileProduction} {
		t.Run(profileName, func(t *testing.T) {
			svc := stubSetupDeps(t)
			forbidSetupHostEffects(t, svc)
			root, home := t.TempDir(), t.TempDir()
			loaded := false
			checkCalls := 0
			checkHome := ""
			var checkTools []string
			svc.deps.currentHost = func() hostreqkit.Host {
				return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
			}
			svc.deps.loadProject = func(string) (scenario.Scenario, error) {
				loaded = true
				return scenario.Scenario{}, nil
			}
			svc.deps.checkAccountTools = func(ctx context.Context, gotHome string, tools []string, stdout io.Writer) error {
				if ctx == nil {
					t.Fatal("checkAccountTools received nil context")
				}
				if stdout == nil {
					t.Fatal("checkAccountTools received nil stdout")
				}
				checkCalls++
				checkHome = gotHome
				checkTools = append([]string(nil), tools...)
				return nil
			}
			stdout := &strings.Builder{}
			err := svc.RunSetupWithOptions(root, home, Options{
				Subcommand: "account", Profile: profileName,
			}, stdout, io.Discard)
			if err != nil {
				t.Fatalf("account setup: %v\n%s", err, stdout.String())
			}
			if !loaded {
				t.Fatal("account setup did not validate the live checkout")
			}
			if checkCalls != 1 || checkHome != home || !slices.Equal(checkTools, []string{"git", "go", "node", "pnpm"}) {
				t.Fatalf("tool check = calls:%d home:%q tools:%v", checkCalls, checkHome, checkTools)
			}
			assertDirEmpty(t, root)
			assertDirEmpty(t, home)
		})
	}
}

func TestSetupAccountMissingToolsFailWithoutHostWrites(t *testing.T) {
	for _, profileName := range []string{ProfileDevelopment, ProfileProduction} {
		t.Run(profileName, func(t *testing.T) {
			svc := stubSetupDeps(t)
			forbidSetupHostEffects(t, svc)
			root, home := t.TempDir(), t.TempDir()
			loaded := false
			checkCalls := 0
			checkHome := ""
			var checkTools []string
			svc.deps.currentHost = func() hostreqkit.Host {
				return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
			}
			svc.deps.loadProject = func(string) (scenario.Scenario, error) {
				loaded = true
				return scenario.Scenario{}, nil
			}
			svc.deps.checkAccountTools = func(_ context.Context, gotHome string, tools []string, _ io.Writer) error {
				checkCalls++
				checkHome = gotHome
				checkTools = append([]string(nil), tools...)
				return errors.New("account tools missing: go")
			}
			err := svc.RunSetupWithOptions(root, home, Options{
				Subcommand: "account", Profile: profileName,
			}, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), "account tools missing") {
				t.Fatalf("err = %v, want missing-tool failure", err)
			}
			if !loaded {
				t.Fatal("account setup did not validate the live checkout")
			}
			if checkCalls != 1 || checkHome != home || !slices.Equal(checkTools, []string{"git", "go", "node", "pnpm"}) {
				t.Fatalf("tool check = calls:%d home:%q tools:%v", checkCalls, checkHome, checkTools)
			}
			assertDirEmpty(t, root)
			assertDirEmpty(t, home)
		})
	}
}

func TestSetupAccountFailsClosedWithoutToolChecker(t *testing.T) {
	svc := stubSetupDeps(t)
	forbidSetupHostEffects(t, svc)
	root, home := t.TempDir(), t.TempDir()
	loaded := false
	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) {
		loaded = true
		return scenario.Scenario{}, nil
	}
	svc.deps.checkAccountTools = nil
	err := svc.RunSetupWithOptions(root, home, Options{
		Subcommand: "account", Profile: ProfileProduction,
	}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("err = %v, want fail-closed missing checker", err)
	}
	if !loaded {
		t.Fatal("account setup did not validate the live checkout")
	}
	assertDirEmpty(t, root)
	assertDirEmpty(t, home)
}
