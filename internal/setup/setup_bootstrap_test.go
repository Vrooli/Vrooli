//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreq"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/projectstate"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestMarkCompleteWritesSetupMarker(t *testing.T) {
	root := t.TempDir()
	home := testenv.RuntimeHome(t)

	if err := markComplete(home, root); err != nil {
		t.Fatalf("markComplete: %v", err)
	}

	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		t.Fatalf("NewLocator: %v", err)
	}
	setupMarker := locator.BootstrapCompletePath()
	payload := testkitgo.ReadJSONFile(t, setupMarker)
	if payload["setup_version"] != "2.0.0" {
		t.Fatalf("setup_version = %v", payload["setup_version"])
	}
	if payload["project_key"] != locator.ProjectKey() {
		t.Fatalf("project_key = %v, want %q", payload["project_key"], locator.ProjectKey())
	}
	if _, err := os.Stat(locator.ResourcesPopulatedPath()); !os.IsNotExist(err) {
		t.Fatalf("expected no resources marker, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "state")); !os.IsNotExist(err) {
		t.Fatalf("expected no repo-local setup state, got %v", err)
	}
}

func TestEnsureBootstrapPackageManagerInstallsHomebrewOnFreshDarwin(t *testing.T) {
	brewReady := false
	lookPath := func(name string) (string, error) {
		switch name {
		case "curl":
			return "/usr/bin/curl", nil
		case "brew":
			if brewReady {
				return "/opt/homebrew/bin/brew", nil
			}
		}
		return "", exec.ErrNotFound
	}
	var calls []shell.Spec
	run := func(spec shell.Spec) error {
		calls = append(calls, spec)
		switch spec.Name {
		case "curl":
			for index, arg := range spec.Args {
				if arg == "-o" && index+1 < len(spec.Args) {
					return os.WriteFile(spec.Args[index+1], []byte(shelltest.BashShebang()+""), 0o700)
				}
			}
			t.Fatal("curl did not receive an output path")
		case "/bin/bash":
			brewReady = true
			if !strings.Contains(strings.Join(spec.Env, "\n"), "NONINTERACTIVE=1") {
				t.Fatal("Homebrew installer was not made non-interactive")
			}
		}
		return nil
	}
	err := ensureBootstrapPackageManager(
		vrooliruntime.Host{OS: "darwin"}, t.TempDir(), vrooliruntime.EnsureOptions{}, lookPath, run,
	)
	if err != nil {
		t.Fatalf("ensureBootstrapPackageManager: %v", err)
	}
	if len(calls) != 2 || calls[0].Name != "curl" || calls[1].Name != "/bin/bash" {
		t.Fatalf("calls = %#v, want curl then /bin/bash", calls)
	}
}

func TestEnsureBootstrapPackageManagerLeavesLinuxPackageManagerAlone(t *testing.T) {
	calls := 0
	err := ensureBootstrapPackageManager(
		vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"}, t.TempDir(), vrooliruntime.EnsureOptions{},
		func(string) (string, error) { calls++; return "", exec.ErrNotFound },
		func(shell.Spec) error { calls++; return nil },
	)
	if err != nil {
		t.Fatalf("ensureBootstrapPackageManager: %v", err)
	}
	if calls != 0 {
		t.Fatalf("linux package-manager bootstrap made %d calls, want none", calls)
	}
}

func TestRepoMaintainsCanonicalInstallContract(t *testing.T) {
	repoRoot := testkitgo.ProjectRoot(t)

	makefileData, err := os.ReadFile(filepath.Join(repoRoot, "Makefile"))
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	makefileContents := string(makefileData)
	if !strings.Contains(makefileContents, "install: require-no-root-wildcard verify-supervisory-build ##") {
		t.Fatalf("Makefile missing build and supervisory qualification install contract")
	}
	if !strings.Contains(makefileContents, `--install-project-bundle "$$stage" "$(INSTALL_DIR)" "$(SOURCE_ROOT_POINTER)" "$(CURDIR)"`) {
		t.Fatal("Makefile must route installation through the project bundle transaction")
	}
	if !strings.Contains(makefileContents, `rebaseline: require-no-root-wildcard ##`) ||
		!strings.Contains(makefileContents, `--prepare-bundle "$$stage" "$$bundle"`) ||
		!strings.Contains(makefileContents, `runtime update rebaseline "$$bundle/vrooli"`) {
		t.Fatal("Makefile must resume retained work and rebaseline from the prepared project bundle")
	}
}

func TestInstallSelectedCLIsHonorsExplicitSelections(t *testing.T) {
	manager := &stubCLIInstallManager{}
	if err := installSelectedCLIs(manager, " postgres,redis ", "alpha, beta"); err != nil {
		t.Fatalf("installSelectedCLIs: %v", err)
	}
	if got := strings.Join(manager.installedResources, ","); got != "postgres,redis" {
		t.Fatalf("installed resources = %q", got)
	}
	if got := strings.Join(manager.installedScenarios, ","); got != "alpha,beta" {
		t.Fatalf("installed scenarios = %q", got)
	}
	if manager.installEnabledResourceCalls != 0 || manager.installAllScenarioCalls != 0 {
		t.Fatalf("bulk installers unexpectedly called: %#v", manager)
	}
}

func TestInstallSelectedCLIsPreservesEnabledAndAllSelectors(t *testing.T) {
	manager := &stubCLIInstallManager{}
	if err := installSelectedCLIs(manager, "enabled", "all"); err != nil {
		t.Fatalf("installSelectedCLIs: %v", err)
	}
	if manager.installEnabledResourceCalls != 1 || manager.installAllScenarioCalls != 1 {
		t.Fatalf("bulk installer calls = resources:%d scenarios:%d", manager.installEnabledResourceCalls, manager.installAllScenarioCalls)
	}
}

func TestBootstrapAwareRequirementsRequiresGitAndGoButNotDocker(t *testing.T) {
	resolution := bootstrapAwareRequirements(hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{
		{Name: "docker", Kind: hostreqspec.KindTool, Required: true},
		{Name: "tmux", Kind: hostreqspec.KindTool, Required: true},
		{Name: "go", Kind: hostreqspec.KindTool, Required: false, Environments: []string{"development"}},
	}}, []string{"git", "go"})
	if got := len(resolution.Tools); got != 3 {
		t.Fatalf("tool count = %d, want git/go/tmux", got)
	}
	if resolution.Tools[0].Name != "git" || resolution.Tools[1].Name != "go" {
		t.Fatalf("bootstrap tools are not first: %#v", resolution.Tools)
	}
	for _, name := range []string{"git", "go"} {
		item := findResolvedRequirement(resolution.Tools, name)
		if item == nil || !item.Required {
			t.Fatalf("%s is not required: %#v", name, item)
		}
		if got := strings.Join(item.Environments, ","); got != "development,production,minimal" {
			t.Fatalf("%s environments = %q", name, got)
		}
	}
	if findResolvedRequirement(resolution.Tools, "docker") != nil {
		t.Fatal("Docker remained a global bootstrap requirement")
	}
}

func TestBootstrapOnlyRequirementsExcludeFinalSetupToolsAndSafeguards(t *testing.T) {
	resolution := bootstrapOnlyRequirements(hostreq.Resolution{
		Tools: []hostreqspec.ResolvedRequirement{
			{Name: "k6", Required: true},
			{Name: "go", Required: false},
			{Name: "git", Required: false},
		},
		Safeguards: []hostreqspec.ResolvedRequirement{{Name: "onboarding_apply_privileges", Required: true}},
	})
	if len(resolution.Safeguards) != 0 {
		t.Fatalf("safeguards = %v, want none", resolution.Safeguards)
	}
	if len(resolution.Tools) != 2 || resolution.Tools[0].Name != "go" || resolution.Tools[1].Name != "git" {
		t.Fatalf("tools = %v, want only go and git", resolution.Tools)
	}
	for _, requirement := range resolution.Tools {
		if !requirement.Required {
			t.Errorf("%s is not required in bootstrap-only mode", requirement.Name)
		}
	}
}

func TestBootstrapAwareRequirementsOrdersRasdaemonBeforeMcelog(t *testing.T) {
	resolution := bootstrapAwareRequirements(hostreq.Resolution{Tools: []hostreqspec.ResolvedRequirement{
		{Name: "mcelog", Kind: hostreqspec.KindTool, Required: true},
		{Name: "rasdaemon", Kind: hostreqspec.KindTool, Required: true},
	}}, []string{"git", "go"})

	rasdaemonIndex := -1
	mcelogIndex := -1
	for i, requirement := range resolution.Tools {
		switch requirement.Name {
		case "rasdaemon":
			rasdaemonIndex = i
		case "mcelog":
			mcelogIndex = i
		}
	}
	if rasdaemonIndex == -1 || mcelogIndex == -1 {
		t.Fatalf("requirements missing from ordered result: %#v", resolution.Tools)
	}
	if rasdaemonIndex >= mcelogIndex {
		t.Fatalf("rasdaemon index %d must precede mcelog index %d: %#v", rasdaemonIndex, mcelogIndex, resolution.Tools)
	}
}

func TestRecoverHostToolPATHFindsOffPathGo(t *testing.T) {
	home := t.TempDir()
	goBin := filepath.Join(home, "go", "bin")
	if err := os.MkdirAll(goBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goBin, "go"), []byte(shelltest.POSIXShebang()+"exit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	recoverHostToolPATH(home)
	resolved, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("go remains off PATH: %v", err)
	}
	if resolved == "" {
		t.Fatal("go resolved to an empty path")
	}
	if !strings.Contains(os.Getenv("PATH"), goBin) {
		t.Fatalf("recovered PATH does not include %q: %s", goBin, os.Getenv("PATH"))
	}
}

func TestRecoverHostToolPATHDoesNotDuplicateVrooliBin(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(home, "go", "bin"))

	recoverHostToolPATH(home)
	first := os.Getenv("PATH")
	recoverHostToolPATH(home)
	second := os.Getenv("PATH")
	if first != second {
		t.Fatalf("repeated PATH recovery changed PATH: first=%q second=%q", first, second)
	}
	if got := strings.Count(second, bin); got != 1 {
		t.Fatalf("~/.vrooli/bin appears %d times in PATH %q, want once", got, second)
	}
}

func TestConfigurationMarkerIsTheOnlyCompletionAuthority(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	if configurationAlreadyComplete(home, root) {
		t.Fatal("configuration must be pending before its marker exists")
	}
	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write bootstrap marker: %v", err)
	}
	if err := projectstate.MarkConfigurationComplete(home, root, "selection-digest"); err != nil {
		t.Fatalf("mark configuration complete: %v", err)
	}
	if !configurationAlreadyComplete(home, root) {
		t.Fatal("configuration marker was not recognized")
	}
}
