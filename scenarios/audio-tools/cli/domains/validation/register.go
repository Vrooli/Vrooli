// Package validation owns the scenario-local, deliberately out-of-band audio
// qualification commands. They are not Connect-RPC methods because their
// responsibility is to coordinate multiple product paths and persist durable
// evidence for the requirements business phase.
package validation

import (
	"time"

	"github.com/vrooli/cli-core/cliapp"
)

const GroupName = "validation"

func Register(core *cliapp.ScenarioApp, now func() time.Time, newTicker func(time.Duration) *time.Ticker, getenv func(string) string, getwd func() (string, error)) cliapp.SubcommandGroup {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if getwd == nil {
		getwd = func() (string, error) { return "", nil }
	}
	return cliapp.SubcommandGroup{
		Name:        GroupName,
		Description: "Expensive out-of-band audio validation and evidence freshness",
		NeedsAPI:    false,
		Subcommands: []cliapp.Command{
			{
				Name:        "device-matrix",
				Description: "Enumerate D1-D6 browser/device qualification cells and optionally validate product-path receipts",
				Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
					{Name: "matrix-path", Description: "Optional device matrix declaration JSON path"},
					{Name: "receipt-path", Description: "Optional JSON file containing versioned per-cell qualification receipts"},
				}},
				RunCtx: newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runDeviceMatrix,
			},
			{
				Name:        "run-expensive",
				Description: "Run the hour-scale TTS and continuous synthetic-dictation qualification and record evidence",
				NeedsAPI:    true,
				Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
					{Name: "duration-minutes", Description: "Qualification duration; must be at least 60 minutes"},
					{Name: "evidence-path", Description: "Optional evidence JSON path"},
				}},
				RunCtx: newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runExpensive,
			},
			{
				Name:        "check-freshness",
				Description: "Fail when any out-of-band audio validation is missing or stale",
				Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
					{Name: "requirements-path", Description: "Optional requirements directory"},
				}},
				RunCtx: newHandlersWithDependencies(core, now, newTicker, getenv, getwd).checkFreshness,
			},
			{
				Name:        "run-simulated",
				Description: "Run local policy fixtures and save a simulation to a new archive or the lab",
				NeedsAPI:    true,
				Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
					{Name: "evidence-path", Description: "Save a new private archive locally without a lab write"},
					{Name: "device-profile", Description: "Observed host profile for the simulated receipt (for example D1 or D2)"},
				}},
				RunCtx: newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runSimulated,
			},
			{
				Name:        "run-speaker-policy",
				Description: "Exercise live batch/native speaker policy and fail-closed controls, then record owner evidence through the lab API; use --instance lab",
				NeedsAPI:    true,
				Args: cliapp.ArgSchema{Flags: []cliapp.Flag{
					{Name: "file", Description: "WAV fixture used for the owner-backed policy probe"},
					{Name: "device-profile", Description: "Observed host profile for the receipt (defaults to D1)"},
				}},
				RunCtx: newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runSpeakerPolicy,
			},
			{
				Name:        "run-host-portability",
				Description: "Measure D1 CPU and D2 streaming inference and save observations to a new archive or the lab",
				NeedsAPI:    true,
				Args:        cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "evidence-path", Description: "Save a new private archive locally without a lab write"}}},
				RunCtx:      newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runHostPortability,
			},
			{
				Name:        "run-acceptance-join",
				Description: "Inspect a local archive or assess fresh lab receipts for the running build",
				NeedsAPI:    true,
				Args:        cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "receipt-path", Description: "Inspect a local evidence archive without publishing or qualifying it"}}},
				RunCtx:      newHandlersWithDependencies(core, now, newTicker, getenv, getwd).runAcceptanceJoin,
			},
		},
	}
}
