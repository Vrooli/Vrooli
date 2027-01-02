package scenariohandlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/agentscope"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/appinstall/appruntime"
	"github.com/vrooli/vrooli/internal/apppackage"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	scenariomodel "github.com/vrooli/vrooli/internal/scenario"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

func buildAppHandlers[C any](deps rootcli.HandlerDeps[C]) map[scenariocli.CommandID]rootcli.Handler[C] {
	handlers := map[scenariocli.CommandID]rootcli.Handler[C]{
		scenariocli.CommandOffers: func(ctx C, args []string) error {
			request, err := scenariocli.ParseOffersRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			apps, err := openApps(deps, ctx)
			if err != nil {
				return err
			}
			operation := rootcli.ResolveOperationContext(deps, ctx)
			if request.Refresh {
				if _, err := apps.Refresh(operation); err != nil {
					return err
				}
			}
			library, err := apps.Library(operation)
			if err != nil {
				return err
			}
			if request.JSON {
				return json.NewEncoder(deps.Stdout(ctx)).Encode(library)
			}
			return scenariocli.RenderOffers(deps.Stdout(ctx), library)
		},
		scenariocli.CommandPackage: func(ctx C, args []string) error {
			request, err := scenariocli.ParsePackageRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			return packageApp(deps, ctx, request)
		},
		scenariocli.CommandSourceInspect: func(ctx C, args []string) error {
			request, err := scenariocli.ParseSourceInspectRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			apps, err := openApps(deps, ctx)
			if err != nil {
				return err
			}
			operation := rootcli.ResolveOperationContext(deps, ctx)
			offer, err := apps.InspectSource(operation, request.App, request.Location)
			if err != nil {
				if request.JSON {
					failure := appinstall.NewFailure(err)
					if encodeErr := json.NewEncoder(deps.Stdout(ctx)).Encode(appinstall.Line{Failure: &failure}); encodeErr != nil {
						return encodeErr
					}
					return rootcli.ExitCodeError{Code: 1, Silent_: true}
				}
				return err
			}
			if request.JSON {
				return json.NewEncoder(deps.Stdout(ctx)).Encode(appinstall.Line{Source: &offer})
			}
			return scenariocli.RenderSourceOffer(deps.Stdout(ctx), offer)
		},
		scenariocli.CommandSourceProvenance: func(ctx C, args []string) error {
			request, err := scenariocli.ParseSourceProvenanceRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			apps, err := openApps(deps, ctx)
			if err != nil {
				return err
			}
			operation := rootcli.ResolveOperationContext(deps, ctx)
			provenance, err := apps.Provenance(operation, request.App)
			if err != nil {
				if request.JSON {
					failure := appinstall.NewFailure(err)
					if encodeErr := json.NewEncoder(deps.Stdout(ctx)).Encode(appinstall.Line{Failure: &failure}); encodeErr != nil {
						return encodeErr
					}
					return rootcli.ExitCodeError{Code: 1, Silent_: true}
				}
				return err
			}
			if request.JSON {
				return json.NewEncoder(deps.Stdout(ctx)).Encode(appinstall.Line{Provenance: &provenance})
			}
			return scenariocli.RenderSourceProvenance(deps.Stdout(ctx), provenance)
		},
	}
	for id := range scenariocli.AppChangeCommands {
		handlers[id] = func(ctx C, args []string) error {
			request, err := scenariocli.ParseAppChangeRequest(id, deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			apps, err := openApps(deps, ctx)
			if err != nil {
				return err
			}
			err = changeApp(deps, ctx, id, apps, request)
			if err != nil && request.JSON {
				failure := appinstall.NewFailure(err)
				if err := json.NewEncoder(deps.Stdout(ctx)).Encode(appinstall.Line{Failure: &failure}); err != nil {
					return err
				}
				return rootcli.ExitCodeError{Code: 1, Silent_: true}
			}
			var more *appinstall.DetailError
			if errors.As(err, &more) && more.Detail != nil {
				fmt.Fprintln(deps.Stdout(ctx), "Details: "+more.Detail.Error())
			}
			return err
		}
	}
	return handlers
}

func helpOr(w io.Writer, err error) error {
	if commandtree.HandleHelp(w, err) {
		return nil
	}
	return err
}

func openApps[C any](deps rootcli.HandlerDeps[C], ctx C) (*appinstall.Apps, error) {
	home, err := deps.HomeDir(ctx)
	if err != nil {
		return nil, err
	}
	phases, err := deps.LifecycleRunner(ctx)
	if err != nil {
		return nil, err
	}
	runner, ok := phases.(appruntime.Runner)
	if !ok {
		return nil, errors.New("this lifecycle cannot try a release before it is used")
	}
	root := filepath.Clean(deps.Root(ctx))
	return appinstall.Open(appinstall.Options{Root: root, Home: home, Runtime: appruntime.New(root, home, runner)})
}

// changeApp shows the plan, or carries it out when it was agreed to.
func changeApp[C any](deps rootcli.HandlerDeps[C], ctx C, id scenariocli.CommandID, apps appinstall.Operator, request scenariocli.AppChangeRequest) error {
	operation := rootcli.ResolveOperationContext(deps, ctx)
	out, lines := deps.Stdout(ctx), json.NewEncoder(deps.Stdout(ctx))
	if request.Yes || request.Digest != "" {
		if err := refuseAgent(operation, id, apps, request.Wish); err != nil {
			return err
		}
	}
	digest := request.Digest
	if digest == "" {
		plan, err := apps.Plan(operation, request.Wish)
		if err != nil {
			return err
		}
		if !request.Yes || plan.Blocked != "" {
			if request.JSON {
				return lines.Encode(appinstall.Line{Plan: &plan})
			}
			return scenariocli.RenderAppPlan(out, id, plan)
		}
		digest = plan.Digest
	}
	outcome, err := apps.Apply(operation, request.Wish, digest, func(p appinstall.Progress) {
		switch {
		case request.JSON:
			_ = lines.Encode(appinstall.Line{Progress: &p})
		case p.Done > 0:
			fmt.Fprintf(out, "  %.1f of %.1f MB\n", float64(p.Done)/1e6, float64(p.Total)/1e6)
		default:
			fmt.Fprintln(out, p.Sentence)
		}
	})
	if err != nil {
		return err
	}
	if request.JSON {
		return lines.Encode(appinstall.Line{Outcome: &outcome})
	}
	fmt.Fprintln(out, outcome.Sentence)
	if outcome.Detail != "" {
		fmt.Fprintln(out, "Details: "+outcome.Detail)
	}
	return nil
}

// callerIsAgent is why the caller counts as an agent, or empty for a person. The
// library refuses the same callers for the same reason: whoever approves is
// never whoever acts.
var callerIsAgent = agentscope.CallerSessionEvidence

// refuseAgent stops an agent that says yes to a plan that only a person may agree
// to, and tells it what to give to the person.
func refuseAgent(ctx context.Context, id scenariocli.CommandID, apps appinstall.Operator, wish appinstall.Wish) error {
	why := callerIsAgent()
	if why == "" {
		return nil
	}
	plan, err := apps.Plan(ctx, wish)
	if err != nil || !plan.NeedsPerson {
		return err
	}
	var text strings.Builder
	if err := scenariocli.RenderAppPlan(&text, id, plan); err != nil {
		return err
	}
	return fmt.Errorf("%w, because it touches what they made (%s). Show them this plan. They can say yes in their own terminal, or in Vrooli on the page of this app:\n%s", appinstall.ErrNeedsPerson, why, strings.TrimSpace(text.String()))
}

func packageApp[C any](deps rootcli.HandlerDeps[C], ctx C, request scenariocli.PackageRequest) error {
	root := filepath.Clean(deps.Root(ctx))
	// Packages are made from the repository's own source, never from an app
	// that was added.
	app, err := scenariomodel.LoadFrom(root, "", request.App, scenariomodel.SandboxEnv{})
	if err != nil {
		return err
	}
	runner, err := deps.LifecycleRunner(ctx)
	if err != nil {
		return err
	}
	report, err := runner.FreshnessReportByName(request.App, app.Path)
	if err != nil {
		return err
	}
	for _, check := range report.Checks {
		if check.CheckType == "ui-bundle" && check.Stale {
			return fmt.Errorf("the screens of %s are older than their source (%s); run vrooli scenario setup %s first", request.App, check.File, request.App)
		}
	}
	if request.Publisher == "" {
		request.Publisher = component.VrooliPublisher
	}
	if request.License == "" {
		request.License = app.Manifest.Service.License
	}
	stage, err := filepath.Abs(request.Stage)
	if err != nil {
		return err
	}
	entry, err := apppackage.Build(rootcli.ResolveOperationContext(deps, ctx), apppackage.Request{Root: root, App: app, Stage: stage,
		OS: request.OS, Arch: request.Arch, Desktop: request.Desktop,
		Publisher: request.Publisher, License: request.License, ReleasedAt: time.Now(), Log: func(text string) { fmt.Fprint(deps.Stderr(ctx), text) }})
	if err != nil {
		return err
	}
	if request.StageOnly {
		if request.JSON {
			return json.NewEncoder(deps.Stdout(ctx)).Encode(entry)
		}
		_, err := fmt.Fprintf(deps.Stdout(ctx), "Staged unsigned %s for %s/%s in %s. Publication requires an isolated start check on that target.\n", entry.ID, entry.OS, entry.Arch, stage)
		return err
	}
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	started, err := apppackage.CheckStart(rootcli.ResolveOperationContext(deps, ctx), apppackage.StartRequest{Root: root, Binary: binary, App: app, Stage: stage, Entry: entry})
	if err != nil {
		return err
	}
	if !started.Started {
		return fmt.Errorf("%s was packaged in %s, but nobody can be offered it. It did not start from its package: %s", entry.ID, stage, started.Reason)
	}
	if request.JSON {
		return json.NewEncoder(deps.Stdout(ctx)).Encode(entry)
	}
	_, err = fmt.Fprintf(deps.Stdout(ctx), "Packaged %s as release %s for %s/%s (%.1f MB) in %s. It started from the package and is not signed yet.\n", entry.ID, entry.Release(), entry.OS, entry.Arch, float64(entry.Size)/1e6, stage)
	return err
}
