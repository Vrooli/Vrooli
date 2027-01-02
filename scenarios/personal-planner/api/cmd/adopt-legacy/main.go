// Command adopt-legacy explicitly assigns a stopped Planner's legacy database
// to one verified identity under the active scenario storage configuration.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"personal-planner/internal/portability/legacyadoption"
	"personal-planner/internal/workspaceaccess"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	exitCode := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(exitCode)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("adopt-legacy", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var owner legacyadoption.Owner
	flags.StringVar(&owner.Source, "owner-source", "", "verified identity source (personal_local, scenario_authenticator, cloudflare_access, or bound)")
	flags.StringVar(&owner.Issuer, "owner-issuer", "", "exact verified issuer for an unbound identity")
	flags.StringVar(&owner.Subject, "owner-subject", "", "exact verified subject (canonical subject for a bound identity)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		flags.Usage()
		return 2
	}

	path, err := workspaceaccess.LegacyDatabasePath()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	receipt, err := legacyadoption.Adopt(ctx, path, owner)
	if receipt.WorkspaceKey != "" {
		if printErr := json.NewEncoder(stdout).Encode(receipt); printErr != nil {
			err = errors.Join(err, fmt.Errorf("workspace %s was published, but receipt output failed: %w", receipt.WorkspaceKey, printErr))
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
