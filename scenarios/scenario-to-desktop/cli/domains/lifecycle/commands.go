// Package lifecycle exposes the reviewed disposable Windows attended lifecycle
// qualification. It validates already-recorded guest evidence and never runs
// installers, prompts, the desktop or arbitrary commands.
package lifecycle

import (
	"context"
	"fmt"
	"os"
	"strings"

	"scenario-to-desktop/cli/internal/support"
	"scenario-to-desktop/cli/internal/windowslifecycle"

	"github.com/vrooli/cli-core/cliapp"
)

func Register(deps support.Dependencies) cliapp.SubcommandGroup {
	_ = deps
	needsAPIFalse := false
	return cliapp.SubcommandGroup{
		Name:        "lifecycle",
		Description: "Validate attended synthetic Windows lifecycle evidence for a disposable lab or owner laptop existing-machine case",
		Subcommands: []cliapp.Command{
			(cliapp.Command{
				Name:             "qualify-windows",
				Description:      "Validate attended guest case, host kind, subject and recorded evidence; never executes an installer or lifecycle action",
				Args:             qualifyWindowsSchema(),
				NeedsAPIOverride: &needsAPIFalse,
			}).WithPrimitive(qualifyWindowsPrimitive()),
		},
	}
}

func qualifyWindowsSchema() cliapp.ArgSchema {
	return cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "installer", Required: true, Description: "Approved Windows installer.exe drive path with forward slashes", LocalOnly: true},
		{Name: "installer-digest", Required: true, Description: "Reviewed sha256:<64 lowercase hex> installer digest", LocalOnly: true},
		{Name: "scenario", Required: true, Description: "Lowercase scenario id", LocalOnly: true},
		{Name: "run-id", Required: true, Description: "Lowercase lifecycle run id", LocalOnly: true},
		{Name: "synthetic-profile", Required: true, Description: "Lowercase synthetic profile id", LocalOnly: true},
		{Name: "lifecycle-output", Required: true, Description: "New worker-owned lifecycle qualification tar.gz path", LocalOnly: true},
		{Name: "guest-case", Description: "Immutable approved guest case JSON path (or VROOLI_GUEST_CASE)", LocalOnly: true},
		{Name: "guest-case-digest", Description: "sha256 digest of exact guest case bytes (or VROOLI_GUEST_CASE_DIGEST)", LocalOnly: true},
		{Name: "guest-evidence", Description: "Completed attended guest evidence state directory (or VROOLI_GUEST_EVIDENCE)", LocalOnly: true},
		{Name: "guest-subject", Description: "Explicit approved guest subject id (or VROOLI_GUEST_SUBJECT)", LocalOnly: true},
	}}
}

func valueOrEnv(value, env string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv(env))
}

func qualifyWindowsPrimitive() cliapp.PrimitiveHandler {
	return cliapp.ActionWithExit(
		func(ctx cliapp.OperationContext) (windowslifecycle.Outcome, error) {
			return windowslifecycle.Run(context.Background(), windowslifecycle.Runtime{
				Host: windowslifecycle.DefaultPlatform(),
			}, windowslifecycle.Request{
				Installer:        ctx.Flag("installer"),
				InstallerDigest:  ctx.Flag("installer-digest"),
				Scenario:         ctx.Flag("scenario"),
				RunID:            ctx.Flag("run-id"),
				SyntheticProfile: ctx.Flag("synthetic-profile"),
				Output:           ctx.Flag("lifecycle-output"),
				GuestCase:        valueOrEnv(ctx.Flag("guest-case"), "VROOLI_GUEST_CASE"),
				GuestCaseDigest:  valueOrEnv(ctx.Flag("guest-case-digest"), "VROOLI_GUEST_CASE_DIGEST"),
				GuestEvidence:    valueOrEnv(ctx.Flag("guest-evidence"), "VROOLI_GUEST_EVIDENCE"),
				GuestSubject:     valueOrEnv(ctx.Flag("guest-subject"), "VROOLI_GUEST_SUBJECT"),
			})
		},
		func(_ cliapp.OperationContext, outcome windowslifecycle.Outcome) cliapp.MutationReport {
			report := cliapp.MutationReport{
				Result:  []string{fmt.Sprintf("Windows lifecycle qualification %s.", outcome.Result.Status)},
				Changes: []string{fmt.Sprintf("Scenario: %s; run: %s; phases: %d; proof authority: false", outcome.Result.Scenario, outcome.Result.RunID, len(outcome.Result.Phases))},
			}
			if outcome.HostKind != "" {
				report.Changes = append(report.Changes, fmt.Sprintf("Host kind: %s; disposable lab worker: %t; clean-install proof: %t", outcome.HostKind, outcome.HostKind == "disposable_lab", outcome.HostKind == "disposable_lab"))
			}
			if outcome.OutputPath != "" {
				report.Changes = append(report.Changes, "Lifecycle bundle: "+outcome.OutputPath)
			}
			if outcome.Failure != nil {
				report.Changes = append(report.Changes, "Failure: "+outcome.Failure.Error())
			}
			return report
		},
		func(_ cliapp.OperationContext, outcome windowslifecycle.Outcome) error {
			return outcome.Failure
		},
	)
}
