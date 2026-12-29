package wiring

import (
	"context"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
)

// WorkBackup joins saving app data to Data Backup Manager's existing targets,
// plans and runs. The app data folder comes from the repository contract, never
// from a caller.
func WorkBackup(computer func() *libraryv1.Computer) *workbackup.Service {
	appsRoot, _ := config.VrooliPath(repocontract.HomeKeyApps)
	stateDir, _ := installation.StateDir(context.Background())
	owner := setup.WordsFor("copy").Owner
	return &workbackup.Service{
		Backend:  neighbours.WorkBackup{App: neighbour(owner)},
		AppsRoot: appsRoot, StateDir: stateDir, Computer: computer,
		ManagePage: func(ctx context.Context, path string) string { return pageOf(ctx, owner, path) },
	}
}
