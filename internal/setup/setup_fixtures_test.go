//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/hostreqkit"

	"github.com/vrooli/vrooli/internal/hostreq"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/internal/shell/shelltest"
)

type resourceRunnerFunc func(name string, args []string, stdout, stderr io.Writer) error

func (fn resourceRunnerFunc) Run(name string, args []string, stdout, stderr io.Writer) error {
	return fn(name, args, stdout, stderr)
}

func reportFromResolution(environment string, resolution hostreq.Resolution, executed bool) hostreqkit.Report {
	report := hostreqkit.Report{
		Environment: environment,
		Host:        hostreqkit.Host{OS: "linux", PackageManager: "apt-get"},
		Tools:       make([]hostreqkit.ToolStatus, 0, len(resolution.Tools)),
		Safeguards:  make([]hostreqkit.SafeguardStatus, 0, len(resolution.Safeguards)),
	}
	for _, requirement := range resolution.Tools {
		state := hostreqkit.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if executed {
			if requirement.Manual {
				state = hostreqkit.ExecutionManualActionRequired
			} else {
				state = hostreqkit.ExecutionWouldInstall
				notes = append(notes, "dry-run: would run apt-get install -y "+requirement.Name)
			}
		}
		if requirement.Name == "git" {
			state = hostreqkit.ExecutionAlreadyPresent
		}
		report.Tools = append(report.Tools, hostreqkit.ToolStatus{
			Name:           requirement.Name,
			Kind:           requirement.Kind,
			Required:       requirement.Required,
			ExecutionState: state,
			Reasons:        append([]string(nil), requirement.Reasons...),
			Notes:          notes,
			Provenance:     append([]hostreqspec.Provenance(nil), requirement.Provenance...),
		})
	}
	for _, requirement := range resolution.Safeguards {
		state := hostreqkit.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if requirement.Manual {
			state = hostreqkit.ExecutionManualActionRequired
		} else if executed {
			state = hostreqkit.ExecutionWouldApply
			notes = append(notes, "dry-run: would apply "+requirement.Name)
		}
		report.Safeguards = append(report.Safeguards, hostreqkit.SafeguardStatus{
			Name:           requirement.Name,
			Kind:           requirement.Kind,
			Required:       requirement.Required,
			ExecutionState: state,
			Reasons:        append([]string(nil), requirement.Reasons...),
			Notes:          notes,
			Provenance:     append([]hostreqspec.Provenance(nil), requirement.Provenance...),
		})
	}
	return report
}

func stubSetupDeps(t *testing.T) *setupService {
	t.Helper()
	deps := defaultSetupDeps()
	deps.syncResourceSchema = func(root string) error { return nil }
	deps.ensureBootstrapTools = func(string, hostreqkit.EnsureOptions, []string) error { return nil }
	deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) { return &stubCLIInstallManager{}, nil }
	deps.recordProjectInstall = func(string, string) error { return nil }
	// The real ones look at the computer's own API on its port and stop it when it
	// calls itself unhealthy. A test run took down the live API that way.
	deps.askAPI = func(int) apiState { return apiGone }
	deps.stopProjectAPI = func(int) []int { return nil }
	deps.outdatedAPI = func(int, string, string) string { return "" }
	// These tests exercise setup orchestration with isolated temporary homes;
	// credential backend readiness is covered by the securestore tests and is
	// deliberately not allowed to probe the developer's real keyring here.
	deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error { return nil }
	// Setup orchestration fixtures must never install real resources or probe
	// operator capability owners. Individual boundary tests replace these seams.
	deps.resourceController = func(string, string) resourceRunner {
		return resourceRunnerFunc(func(string, []string, io.Writer, io.Writer) error { return nil })
	}
	return newSetupService(deps)
}

type stubCLIInstallManager struct {
	root                        string
	home                        string
	installAllScenarioCalls     int
	installEnabledResourceCalls int
	installedScenarios          []string
	installedResources          []string
	ensuredScenarios            []string
	onEnsure                    func(string)
}

func (s *stubCLIInstallManager) InstallScenarioCLI(name string) error {
	s.installedScenarios = append(s.installedScenarios, name)
	return nil
}

func (s *stubCLIInstallManager) EnsureScenarioCLI(name string) error {
	s.ensuredScenarios = append(s.ensuredScenarios, name)
	if s.onEnsure != nil {
		s.onEnsure(name)
	}
	return nil
}

func (s *stubCLIInstallManager) InstallResourceCLI(name string) error {
	s.installedResources = append(s.installedResources, name)
	return nil
}

func (s *stubCLIInstallManager) InstallAllScenarioCLIs() error {
	s.installAllScenarioCalls++
	return nil
}

func (s *stubCLIInstallManager) InstallEnabledResourceCLIs() error {
	s.installEnabledResourceCalls++
	return nil
}

func findResolvedRequirement(items []hostreqspec.ResolvedRequirement, name string) *hostreqspec.ResolvedRequirement {
	for i := range items {
		if items[i].Name == name {
			return &items[i]
		}
	}
	return nil
}

var _ resourceRunner = (*resources.Controller)(nil)

func intPtr(value int) *int {
	return &value
}

// writeAPIProgram puts a stand-in where the built vrooli-api is looked for.
func writeAPIProgram(t *testing.T, root string) {
	t.Helper()
	testkitgo.WriteExecutable(t, filepath.Join(root, ".vrooli", "build", "vrooli-api"), shelltest.BashShebang()+"exit 0\n")
}
