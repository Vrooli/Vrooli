package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/vrooli/resources/postgres/cli/internal/content"

	"github.com/vrooli/cli-core/cliapp"
	repocontract "github.com/vrooli/repo-contract-go"
)

const (
	appName    = "postgres"
	appVersion = "0.1.0"

	sourceRootEnv = "VROOLI_SOURCE_ROOT"
	repoRootEnv   = "VROOLI_ROOT"
)

var (
	buildFingerprint = "unknown"
	buildTimestamp   = "unknown"
	buildSourceRoot  = ""
)

// findSourceRoot names the Vrooli folder when the caller did not. Run by hand
// from anywhere, this program finds its password and its psql client through
// the installation, not through the folder it was called in.
func findSourceRoot() {
	if os.Getenv(sourceRootEnv) != "" || os.Getenv(repoRootEnv) != "" {
		return
	}
	recorded := ""
	if home, err := os.UserHomeDir(); err == nil {
		if raw, err := os.ReadFile(repocontract.SourceRootPointerPath(home)); err == nil {
			recorded = strings.TrimSpace(string(raw))
		}
	}
	for _, candidate := range []string{recorded, buildSourceRoot} {
		if candidate == "" {
			continue
		}
		if root, err := repocontract.FindRepoRoot(candidate); err == nil {
			_ = os.Setenv(sourceRootEnv, root)
			return
		}
	}
}

func main() {
	findSourceRoot()
	app, err := newApp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	if err := app.CLI.Run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func newApp() (*cliapp.ResourceApp, error) {
	env := cliapp.StandardResourceEnv(appName, cliapp.ResourceEnvOptions{})
	app, err := cliapp.NewResourceApp(cliapp.ResourceOptions{
		Name:                appName,
		Version:             appVersion,
		Description:         "PostgreSQL resource CLI",
		SourceRootEnvVars:   env.SourceRootEnvVars,
		ControlPlaneEnvVars: env.ControlPlaneEnvVars,
		BuildFingerprint:    buildFingerprint,
		BuildTimestamp:      buildTimestamp,
		BuildSourceRoot:     buildSourceRoot,
	})
	if err != nil {
		return nil, err
	}
	groups := append(app.StandardLifecycleCommands(), content.EnsureCommandGroup(nil), content.BackupCommandGroup(nil))
	app.SetCommandsWithSubgroups(
		groups,
		[]cliapp.SubcommandGroup{content.Commands(nil)},
	)
	return app, nil
}
