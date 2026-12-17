//nolint:goconst // test data deliberately reuses stable command fixtures.
package setup

import (
	"context"
	"io"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreq"
	hostreqspec "github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/resources"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
)

type resourceRunnerFunc func(name string, args []string, stdout, stderr io.Writer) error

func (fn resourceRunnerFunc) Run(name string, args []string, stdout, stderr io.Writer) error {
	return fn(name, args, stdout, stderr)
}

func reportFromResolution(environment string, resolution hostreq.Resolution, executed bool) vrooliruntime.Report {
	report := vrooliruntime.Report{
		Environment: environment,
		Host:        vrooliruntime.Host{OS: "linux", PackageManager: "apt-get"},
		Tools:       make([]vrooliruntime.ToolStatus, 0, len(resolution.Tools)),
		Safeguards:  make([]vrooliruntime.SafeguardStatus, 0, len(resolution.Safeguards)),
	}
	for _, requirement := range resolution.Tools {
		state := vrooliruntime.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if executed {
			if requirement.Manual {
				state = vrooliruntime.ExecutionManualActionRequired
			} else {
				state = vrooliruntime.ExecutionWouldInstall
				notes = append(notes, "dry-run: would run apt-get install -y "+requirement.Name)
			}
		}
		if requirement.Name == "git" {
			state = vrooliruntime.ExecutionAlreadyPresent
		}
		report.Tools = append(report.Tools, vrooliruntime.ToolStatus{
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
		state := vrooliruntime.ExecutionPending
		notes := append([]string(nil), requirement.Notes...)
		if requirement.Manual {
			state = vrooliruntime.ExecutionManualActionRequired
		} else if executed {
			state = vrooliruntime.ExecutionWouldApply
			notes = append(notes, "dry-run: would apply "+requirement.Name)
		}
		report.Safeguards = append(report.Safeguards, vrooliruntime.SafeguardStatus{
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
	deps.ensureBootstrapTools = func(string, vrooliruntime.EnsureOptions, []string) error { return nil }
	deps.newCLIInstallManager = func(root, home string) (cliInstallManager, error) { return &stubCLIInstallManager{}, nil }
	deps.recordProjectInstall = func(string, string) error { return nil }
	// These tests exercise setup orchestration with isolated temporary homes;
	// credential backend readiness is covered by the securestore tests and is
	// deliberately not allowed to probe the developer's real keyring here.
	deps.configureCredentialBackend = func(context.Context, io.Writer, io.Writer, string) error { return nil }
	// Setup orchestration fixtures must never install real resources or probe
	// operator capability owners. Individual boundary tests replace these seams.
	deps.resourceController = func(string, string) resourceRunner {
		return resourceRunnerFunc(func(string, []string, io.Writer, io.Writer) error { return nil })
	}
	deps.discoverCapabilities = func(context.Context, string, string) ([]operatorcapability.Status, error) { return nil, nil }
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
