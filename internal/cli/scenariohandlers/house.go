package scenariohandlers

import (
	"encoding/json"
	"io"

	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cli/scenariocli"
	"github.com/vrooli/vrooli/internal/controlplane"
)

func buildHouseHandlers[C any](deps rootcli.HandlerDeps[C]) map[scenariocli.CommandID]rootcli.Handler[C] {
	return map[scenariocli.CommandID]rootcli.Handler[C]{
		scenariocli.CommandMode: func(ctx C, args []string) error {
			request, err := scenariocli.ParseModeRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			home, err := deps.HomeDir(ctx)
			if err != nil {
				return err
			}
			door := controlplane.Open(deps.Root(ctx), home)
			if request.MoveOver {
				return moveOver(deps, ctx, door, request)
			}
			operation := rootcli.ResolveOperationContext(deps, ctx)
			if request.App == "" {
				apps, err := door.Apps(operation)
				if err != nil {
					return err
				}
				return show(deps.Stdout(ctx), request.JSON, map[string]any{"apps": apps}, func(w io.Writer) error { return scenariocli.RenderModes(w, apps) })
			}
			if request.Mode != "" {
				if err := door.SetMode(operation, request.App, request.Mode); err != nil {
					return err
				}
			}
			app, err := door.App(operation, request.App)
			if err != nil {
				return err
			}
			return show(deps.Stdout(ctx), request.JSON, app, func(w io.Writer) error { return scenariocli.RenderModes(w, []controlplane.App{app}) })
		},
		scenariocli.CommandWake: func(ctx C, args []string) error {
			request, err := scenariocli.ParseWakeRequest(deps.Globals(ctx).JSON, args)
			if err != nil {
				return helpOr(deps.Stdout(ctx), err)
			}
			home, err := deps.HomeDir(ctx)
			if err != nil {
				return err
			}
			woken, err := controlplane.Open(deps.Root(ctx), home).Wake(rootcli.ResolveOperationContext(deps, ctx), request.App)
			if err != nil {
				return err
			}
			return show(deps.Stdout(ctx), request.JSON, woken, func(w io.Writer) error { return scenariocli.RenderWoken(w, woken) })
		},
	}
}

func moveOver[C any](deps rootcli.HandlerDeps[C], ctx C, door *controlplane.Door, request scenariocli.ModeRequest) error {
	operation, out := rootcli.ResolveOperationContext(deps, ctx), deps.Stdout(ctx)
	switch {
	case request.Undo:
		undone, err := door.UndoMove(operation)
		if err != nil {
			return err
		}
		return show(out, request.JSON, undone, func(w io.Writer) error { return scenariocli.RenderUndone(w, undone) })
	case request.DryRun:
		plan, err := door.PlanMove(operation)
		if err != nil {
			return err
		}
		plan, err = plan.Keeping(request.KeepOn)
		if err != nil {
			return err
		}
		if !plan.Current && plan.MovedAt == "" {
			if err := door.RememberPlan(plan); err != nil {
				return err
			}
		}
		return show(out, request.JSON, plan, func(w io.Writer) error { return scenariocli.RenderMove(w, plan) })
	}
	done, err := door.MoveOver(operation, request.Plan, request.KeepOn)
	if err != nil {
		return err
	}
	return show(out, request.JSON, done, func(w io.Writer) error { return scenariocli.RenderMove(w, done) })
}

func show(w io.Writer, asJSON bool, value any, render func(io.Writer) error) error {
	if asJSON {
		return json.NewEncoder(w).Encode(value)
	}
	return render(w)
}
