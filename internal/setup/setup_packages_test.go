package setup

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/packagegov"
	packagefixture "github.com/vrooli/vrooli/internal/packagegov/packagegovtest"
)

// A production join with no UI used to exhaust Node's heap building a library
// for an absent consumer. A required contract must still be generated there.
func TestSetupPackagesWithoutAUIConsumer(t *testing.T) {
	for _, tc := range []struct {
		name      string
		profile   string
		mode      onboardinghandoff.Mode
		scenarios string
		deferUI   bool
	}{
		{"bridge join", ProfileProduction, onboardinghandoff.ModeNone, "", true},
		{"no scenarios", ProfileProduction, onboardinghandoff.ModeNone, "none", true},
		{"chosen workload", ProfileProduction, onboardinghandoff.ModeNone, "fixture", false},
		{"browser", ProfileProduction, onboardinghandoff.ModeBrowser, "", false},
		{"development", ProfileDevelopment, onboardinghandoff.ModeNone, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home := packagePreflightFixture(t)
			opts := Options{Profile: tc.profile, Onboarding: tc.mode, Scenarios: tc.scenarios}
			if err := applyProfile(&opts); err != nil {
				t.Fatal(err)
			}
			flow := setupFlow{root: root, home: home, opts: opts, stdout: io.Discard}
			err := flow.provisionSetupPackages()
			if tc.deferUI {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(root, "packages", "contract", "generated.txt")); err != nil {
					t.Fatal(err)
				}
				return
			}
			var build *lifecycle.SharedPackageProvisioningError
			if !errors.As(err, &build) || build.PackageName != uiPackageName {
				t.Fatalf("expected the UI owner failure, got %v", err)
			}
		})
	}
}

const uiPackageName = "generated-ui"

func packagePreflightFixture(t *testing.T) (string, string) {
	t.Helper()
	f := repocontracttest.NewRepoFixture(t)
	f.WriteRepoContract(t)
	packagefixture.WritePackageManifest(t, f.Root, "contract", packagefixture.PackageManifest(
		"contract",
		packagefixture.WithPackageKind(packagegov.KindSchemaOrContract),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{Name: "native-contract"}),
		packagefixture.WithPackageGenerateCommands(packagegov.CommandSpec{
			Name: "generate", Run: []string{"sh", "-c", "echo contract > generated.txt"}, Outputs: []string{"generated.txt"},
		}),
	))
	const library = uiPackageName
	const module = "@vrooli/" + library
	packagefixture.WritePackageManifest(t, f.Root, library, packagefixture.PackageManifest(
		library,
		packagefixture.WithPackageModuleIdentifiers(module),
		packagefixture.WithPackageGeneratedOutputs(packagegov.GeneratedOutput{
			Name: "runtime", Identifiers: []string{module}, Consumers: []packagegov.ConsumerClass{packagegov.ConsumerScenarioUI},
		}),
		packagefixture.WithPackageBuildCommands(packagegov.CommandSpec{
			Name: "build", Run: []string{"sh", "-c", "exit 42"}, Outputs: []string{"dist/index.js"},
		}),
	))
	return f.Root, f.Home
}

// Bridge builds the project binaries after pairing. That second preflight
// must also leave UI packages to the scenarios that actually use them.
func TestProjectBinaryBuildAfterPairing(t *testing.T) {
	root, home := packagePreflightFixture(t)
	// Stop at the staging directory, before a real compiler is needed.
	stop := filepath.Join(home, "not-a-build-directory")
	if err := os.WriteFile(stop, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_BUILD_DIR", stop)
	err := RunBuild(root, home, io.Discard, io.Discard)
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != stop {
		t.Fatalf("project build did not reach staging: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "packages", "contract", "generated.txt")); err != nil {
		t.Fatal(err)
	}
}
