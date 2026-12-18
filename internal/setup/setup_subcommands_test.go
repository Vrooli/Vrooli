package setup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/scenario"
)

// statusReport is the canned report returned by inspectRequirements for both
// the status and explain subcommand tests. It mirrors the shape of a real
// inspection so the printer + lookup paths are exercised end-to-end.
func statusReport() hostreqkit.Report {
	prov := []hostreqspec.Provenance{{Kind: "root", Name: "vrooli", Source: ".vrooli/service.json"}}
	return hostreqkit.Report{
		Environment: "development",
		Host:        hostreqkit.Host{OS: "linux", PackageManager: "apt-get"},
		Tools: []hostreqkit.ToolStatus{
			{
				Name: "mcelog", Kind: hostreqspec.KindTool, Required: true,
				ExecutionState: hostreqkit.ExecutionAlreadyPresent,
				Reasons:        []string{"Capture MCEs as a fallback for rasdaemon"},
				Notes:          []string{"superseded by rasdaemon (no mcelog package available on this distribution)"},
				Provenance:     prov,
			},
			{
				Name: "rasdaemon", Kind: hostreqspec.KindTool, Required: true,
				ExecutionState: hostreqkit.ExecutionAlreadyPresent,
				Provenance:     prov,
			},
		},
	}
}

func TestRunSetupStatusPrintsGroupedAndDoesNotMutate(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	inspectCalls := 0
	svc.deps.inspectRequirements = func(string, hostreq.Resolution) (hostreqkit.Report, error) {
		inspectCalls++
		return statusReport(), nil
	}
	svc.deps.ensureRequirements = func(hostreqkit.EnsureOptions, hostreq.Resolution) (hostreqkit.Report, error) {
		t.Fatal("ensureRequirements must not run during `setup status`")
		return hostreqkit.Report{}, nil
	}
	svc.deps.inspectPrivilegeBroker = func() privilegebroker.SetupStatus {
		return privilegebroker.SetupStatus{Supported: true, Reason: "setup was not elevated", Recovery: "Re-run `" + privilegebroker.SetupRecoveryCommand + "`"}
	}
	svc.deps.bootRecoveryStatus = func(context.Context) (BootRecoveryStatus, error) {
		return BootRecoveryStatus{}, errors.New("dial tcp 127.0.0.1:0: connection refused")
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "status"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions(status): %v", err)
	}
	if inspectCalls != 1 {
		t.Fatalf("inspectRequirements calls = %d, want 1", inspectCalls)
	}

	out := stdout.String()
	for _, expected := range []string{
		"Host requirements status",
		"Already present (2): mcelog, rasdaemon",
		"Run 'vrooli setup explain <name>'",
		"Privilege broker: unavailable — setup was not elevated",
		"Configuration: pending (.configuration-complete absent)",
		"boot recovery: unknown (autoheal API not reachable",
	} {
		if !strings.Contains(out, expected) {
			t.Fatalf("status output missing %q:\n%s", expected, out)
		}
	}

	if err := writeSetupCompleteMarker(t, home, root); err != nil {
		t.Fatalf("write bootstrap marker: %v", err)
	}
	if err := projectstate.MarkConfigurationComplete(home, root, "status-selection"); err != nil {
		t.Fatalf("mark configuration complete: %v", err)
	}
	stdout.Reset()
	if err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "status"}, stdout, io.Discard); err != nil {
		t.Fatalf("configured RunSetupWithOptions(status): %v", err)
	}
	configured := stdout.String()
	if !strings.Contains(configured, "Configuration: complete") || !strings.Contains(configured, "selection_digest=status-selection") {
		t.Fatalf("configured status output = %q", configured)
	}
}

func TestRunSetupExplainPrintsVerboseBlock(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(string, hostreq.Resolution) (hostreqkit.Report, error) {
		return statusReport(), nil
	}

	stdout := &strings.Builder{}
	if err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "explain", ExplainName: "mcelog"}, stdout, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions(explain): %v", err)
	}
	out := stdout.String()
	for _, expected := range []string{
		"mcelog [required]",
		"reasons: Capture MCEs as a fallback for rasdaemon",
		"superseded by rasdaemon",
		"declared by root:vrooli",
	} {
		if !strings.Contains(out, expected) {
			t.Fatalf("explain output missing %q:\n%s", expected, out)
		}
	}
}

func TestRunSetupExplainAppliesProfileSelection(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	var got hostreq.ResolveOptions
	svc.deps.resolveHostRequirements = func(_, _ string, opts hostreq.ResolveOptions) (hostreq.Resolution, error) {
		got = opts
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(string, hostreq.Resolution) (hostreqkit.Report, error) {
		return statusReport(), nil
	}

	if err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "explain", ExplainName: "mcelog", Profile: "presence"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("RunSetupWithOptions(explain profile): %v", err)
	}
	if got.Environment != "minimal" || got.Resources != "none" || got.Scenarios != "none" {
		t.Fatalf("explain profile resolution = %+v", got)
	}
}

func TestRunSetupExplainErrorsOnUnknownName(t *testing.T) {
	svc := stubSetupDeps(t)
	root := t.TempDir()
	home := t.TempDir()
	projectScenario := writeProjectFixture(t, root)

	svc.deps.currentHost = func() hostreqkit.Host {
		return hostreqkit.Host{OS: "linux", PackageManager: "apt-get", SupportsSetup: true, SupportsDevelop: true}
	}
	svc.deps.loadProject = func(string) (scenario.Scenario, error) { return projectScenario, nil }
	svc.deps.resolveHostRequirements = func(string, string, hostreq.ResolveOptions) (hostreq.Resolution, error) {
		return hostreq.Resolution{}, nil
	}
	svc.deps.inspectRequirements = func(string, hostreq.Resolution) (hostreqkit.Report, error) {
		return statusReport(), nil
	}

	err := svc.RunSetupWithOptions(root, home, Options{Subcommand: "explain", ExplainName: "nope"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no host requirement") {
		t.Fatalf("expected unknown-name error, got %v", err)
	}
}
