// Package app registers the Mathlib resource's lifecycle and profile commands.
package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/resources/mathlib/cli/internal/profile"
)

const name = "mathlib"

func New(ctx context.Context, fingerprint, timestamp, sourceRoot string) (*cliapp.ResourceApp, error) {
	env := cliapp.StandardResourceEnv(name, cliapp.ResourceEnvOptions{})
	app, err := cliapp.NewResourceApp(cliapp.ResourceOptions{
		Name: name, Version: "0.1.0",
		Description:         "Pinned Lean and Mathlib proof environment",
		SourceRootEnvVars:   env.SourceRootEnvVars,
		ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint:    fingerprint,
		BuildTimestamp:      timestamp,
		BuildSourceRoot:     sourceRoot,
		FreshnessInputs:     []string{"cli/**", "README.md", "resource.json", "../../packages/cli-core", "../../packages/proto/gen/.vrooli-proto-artifact.json"},
	})
	if err != nil {
		return nil, err
	}
	profileArgs := cliapp.ArgSchema{Flags: []cliapp.Flag{{
		Name: "profile", Description: "Pinned Lean and Mathlib version", Default: profile.DefaultVersion,
		Values: []string{profile.DefaultVersion, profile.ComparatorVersion},
	}}}
	inspect := func(call cliapp.RunContext) error {
		report, err := inspectProfile(ctx, call.Flag("profile"), false)
		if err != nil {
			return err
		}
		return renderReport(call.Stdout(), report, call.JSON())
	}
	install := func(call cliapp.RunContext) error {
		svc, err := profile.New(call.Flag("profile"))
		if err != nil {
			return err
		}
		report, err := svc.Install(ctx, call.Stderr(), func() error {
			return app.DelegateToControlPlane("host", "install", "elan", "--sudo-mode", "error")
		})
		if err != nil {
			return err
		}
		return renderReport(call.Stdout(), report, call.JSON())
	}
	app.SetCommandsWithSubgroups(append(app.StandardLifecycleCommands(), cliapp.CommandGroup{
		Title: "Mathlib",
		Commands: []cliapp.Command{
			{
				Name: "health", Description: "Verify that Lean elaborates and replays a Mathlib proof",
				Args: profileArgs,
				RunCtx: func(call cliapp.RunContext) error {
					report, err := inspectProfile(ctx, call.Flag("profile"), true)
					if err != nil {
						return err
					}
					if !report.Ready {
						return fmt.Errorf("%s", report.Reason)
					}
					return renderReport(call.Stdout(), report, call.JSON())
				},
			},
			{
				Name: "install-direct", Description: "Provision the pinned Lean toolchain and Mathlib cache",
				Args:   profileArgs,
				RunCtx: install,
			},
		},
	}), []cliapp.SubcommandGroup{
		{
			Name: "profile", Description: "Pinned proof environment",
			Subcommands: []cliapp.Command{
				{Name: "inspect", Description: "Resolve the pinned Lean proof environment", Args: profileArgs, RunCtx: inspect},
				{Name: "install", Description: "Provision the selected Lean and Mathlib profile", Args: profileArgs, RunCtx: install},
			},
		},
	})
	return app, nil
}

func inspectProfile(ctx context.Context, version string, checkProof bool) (profile.Report, error) {
	svc, err := profile.New(version)
	if err != nil {
		return profile.Report{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if checkProof {
		return svc.Health(probeCtx), nil
	}
	return svc.Inspect(probeCtx), nil
}

func renderReport(w io.Writer, report profile.Report, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(report)
	}
	if !report.Ready {
		_, err := fmt.Fprintf(w, "Mathlib is unavailable at %s\n%s\n", report.Workspace, report.Reason)
		return err
	}
	_, err := fmt.Fprintf(w, "%s with Mathlib %s ready at %s\n", report.LeanToolchain, report.MathlibCommit, report.Workspace)
	return err
}
