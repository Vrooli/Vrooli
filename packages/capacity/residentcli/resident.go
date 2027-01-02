// Package residentcli wires single-model resources to the same verified
// request gate whether a controller or the resource owner enrolls the worker.
package residentcli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/internal/resources"
	"github.com/vrooli/vrooli/packages/capacity/activityedge"
	"github.com/vrooli/vrooli/packages/capacity/companion"
)

func Edge(name string) (*activityedge.Handlers, error) {
	h, err := activityedge.ForResource(name)
	if err != nil {
		return nil, err
	}
	h.ResolveResident = func(ctx context.Context) (activityedge.ResidentPlacement, error) {
		return resources.ResolveResidentPlacement(ctx, name)
	}
	return h, nil
}

func Commands(name string, guard companion.StepHandler) cliapp.SubcommandGroup {
	g := companion.ResidentCapacityCommandsWithGuard(name, guard)
	g.Subcommands = append(g.Subcommands, cliapp.Command{
		Name:        "reconcile",
		Description: "Verify resident admission and refresh an outdated request edge without restarting the worker",
		Usage:       "resource-" + name + " capacity reconcile [--check] [--json]",
		Run:         func(args []string) error { return reconcile(name, args, os.Stdout, resources.ReconcileResident) },
	})
	return g
}

type reconcileFunc func(context.Context, string, bool) (resources.ResidentReconciliation, error)

func reconcile(name string, args []string, out io.Writer, run reconcileFunc) error {
	fs := flag.NewFlagSet("capacity reconcile", flag.ContinueOnError)
	check := fs.Bool("check", false, "Inspect the current worker and preview a required refresh")
	asJSON := fs.Bool("json", false, "Print a structured receipt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("capacity reconcile accepts --check and --json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	result, err := run(ctx, name, *check)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(result)
	}
	_, err = fmt.Fprintf(out, "%s %s, worker %d, edge %d, admission verified %t, holding %d of %d bytes\n", name, result.Action, result.OwnerPID, result.EdgePID, result.Verified, result.HeldBytes, result.WorkBytes)
	return err
}
