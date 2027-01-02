package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"data-backup-manager/internal/livedata"
	"data-backup-manager/internal/plans"
	runsint "data-backup-manager/internal/runs"
	"data-backup-manager/internal/safety"
	"data-backup-manager/internal/sources"
	"data-backup-manager/internal/targets"

	"github.com/stretchr/testify/require"
)

// answers makes the Postgres server have these databases, and the look at the
// apps' files find nothing.
func (b *liveDataBench) answers(t *testing.T, databases ...string) {
	t.Helper()
	b.server.Databases = func(context.Context) ([]string, error) { return databases, nil }
	require.NoError(t, os.MkdirAll(filepath.Join(b.repo, "scenarios"), 0o755))
	require.NoError(t, b.server.Round(t.Context()))
	require.NoError(t, b.keeper.Round(t.Context()))
}

func (b *liveDataBench) agree(t *testing.T) targets.Target {
	t.Helper()
	proposed, err := postgresScanner{server: b.server, targets: b.targets}.Scan(t.Context())
	require.NoError(t, err)
	require.Len(t, proposed, 1)
	require.Equal(t, sources.PostgresUsers, proposed[0].Locator, "the standing rule registers what is proposed, so it must not be more than the users without passwords")
	require.True(t, proposed[0].Sensitive, "nobody has said what is in the databases")
	whole, err := b.targets.Register(t.Context(), targets.RegisterInput{Owner: proposed[0].Owner, Name: proposed[0].Name, SourceKind: proposed[0].SourceKind, Locator: proposed[0].Locator})
	require.NoError(t, err)
	return whole
}

func (b *liveDataBench) whole(t *testing.T) livedata.Target {
	t.Helper()
	all, err := liveDataCatalog{svc: b.targets}.List(t.Context())
	require.NoError(t, err)
	whole, agreed := livedata.PostgresServer(all)
	require.True(t, agreed)
	return whole
}

// locators is what a plan saves of the Postgres server, with the owner of each.
func (b *liveDataBench) locators(t *testing.T, plan plans.Plan) map[string]string {
	t.Helper()
	plan, err := b.plans.Get(t.Context(), plan.ID)
	require.NoError(t, err)
	out := map[string]string{}
	for _, id := range plan.TargetIDs {
		target, err := b.targets.Get(t.Context(), id)
		require.NoError(t, err)
		out[target.Locator] = target.Owner
	}
	return out
}

func TestEveryPostgresDatabaseFollowsOneDecision(t *testing.T) {
	b := newLiveDataBench(t)
	require.NoError(t, os.MkdirAll(filepath.Join(b.repo, "scenarios", "secrets-manager"), 0o755))
	b.answers(t, "keycloak", "vrooli_secrets_manager", "vrooli_restoring_abc")
	require.Equal(t, "2 Postgres databases are not backed up: nobody has agreed to it yet", b.unsaved(t))

	here, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "here", TargetSelector: plans.SelectRegistered, DestinationIDs: []string{"disk"}, Schedule: "24h", Enabled: true})
	require.NoError(t, err)
	there, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "there", TargetSelector: plans.SelectRegistered, DestinationIDs: []string{"disk", "other"}, Schedule: "24h", Enabled: true})
	require.NoError(t, err)

	b.agree(t)
	require.Contains(t, b.locators(t, here), sources.PostgresUsers)
	require.Empty(t, b.locators(t, there), "a run that starts right after the decision takes the server elsewhere")
	b.answers(t, "keycloak", "vrooli_secrets_manager", "vrooli_restoring_abc")
	b.answers(t, "keycloak", "vrooli_secrets_manager", "made-today")
	require.Equal(t, map[string]string{
		sources.PostgresUsers: "postgres", "keycloak": "postgres", "vrooli_secrets_manager": "secrets-manager", "made-today": "postgres",
	}, b.locators(t, here))
	require.Empty(t, b.locators(t, there), "a rule took a database to another store")
	named, err := b.plans.Create(t.Context(), plans.CreateInput{Name: "named", TargetIDs: []string{b.whole(t).ID}, DestinationIDs: []string{"other"}, Enabled: true})
	require.NoError(t, err)
	require.Len(t, b.locators(t, named), 4, "a person who names the server may take it anywhere")
	require.Contains(t, b.unsaved(t), "4 Postgres databases are not backed up: never saved so far")

	all, err := b.targets.List(t.Context(), "", 100)
	require.NoError(t, err)
	for _, target := range all {
		b.runs.StatusOut = append(b.runs.StatusOut, runsint.TargetStatus{TargetID: target.ID, LastSuccessAt: time.Now()})
	}
	require.Empty(t, b.unsaved(t))
	proposed, err := postgresScanner{server: b.server, targets: b.targets}.Scan(t.Context())
	require.NoError(t, err)
	require.Empty(t, proposed)
}

func TestAPostgresDatabaseThatSomebodyTookOutStaysOutAndIsNamed(t *testing.T) {
	b := newLiveDataBench(t)
	b.answers(t, "keycloak", "wikijs", "notes")
	b.agree(t)
	b.server.Excluded = func(_ context.Context, owner, name string) (bool, error) {
		return owner == "postgres" && name == "wikijs", nil
	}
	b.answers(t, "keycloak", "wikijs", "notes")
	_, err := b.targets.Deregister(t.Context(), "postgres", "notes")
	require.NoError(t, err)
	b.answers(t, "keycloak", "wikijs", "notes")

	require.Contains(t, b.parts(t, "postgres"), "keycloak")
	require.Len(t, b.parts(t, "postgres"), 1)
	require.Contains(t, b.unsaved(t), "2 Postgres databases are not backed up: somebody took them out of the backups (notes, wikijs)")
}

// Registering under a name that exists changes that target, so its next backup
// would be of something else.
func TestAPostgresDatabaseTakesNoOtherTargetsName(t *testing.T) {
	b := newLiveDataBench(t)
	b.answers(t, "main_data")
	b.agree(t)
	before := b.register(t, "postgres", "main_data", t.TempDir())
	b.answers(t, "main_data", livedata.PostgresAll)
	after, err := b.targets.Get(t.Context(), before.ID)
	require.NoError(t, err)
	require.Equal(t, before.Locator, after.Locator)
	require.Len(t, b.parts(t, "postgres"), 2)
}

func TestAPostgresServerThatDoesNotAnswer(t *testing.T) {
	b := newLiveDataBench(t)
	require.NoError(t, b.keeper.Round(t.Context()))
	require.NoError(t, b.server.Round(t.Context()), "a computer without Postgres is no problem")
	require.Empty(t, b.unsaved(t))

	b.answers(t, "keycloak")
	b.agree(t)
	b.answers(t, "keycloak")
	b.server.Databases = func(context.Context) ([]string, error) { return nil, errors.New("refused") }
	require.Error(t, b.server.Round(t.Context()))
	require.Contains(t, b.parts(t, "postgres"), "keycloak", "a server that is off has lost nothing")
	later := liveDatabases{keeper: b.keeper, postgres: b.server, plans: b.plans, runs: b.runs, targets: b.targets, now: func() time.Time { return time.Now().Add(3 * time.Hour) }}
	_, detail, err := later.OverdueOrFailed(t.Context())
	require.NoError(t, err)
	require.Contains(t, detail, "The Postgres server has not answered for 3 hours")
}

type haveSafety struct{ safety.Destinations }

func (haveSafety) List(context.Context) ([]safety.DestinationRef, error) {
	return []safety.DestinationRef{{ID: "disk", Name: safety.SafetyDestinationName}}, nil
}

type startsRuns struct{ safety.Runs }

func (startsRuns) TriggerManual(_ context.Context, plan string) (safety.RunRef, error) {
	return safety.RunRef{PlanID: plan}, nil
}

// Before an app is changed, everything of it is saved, whatever each thing is a
// part of.
func TestASafetyBackupOfAnAppHasItsPostgresDatabase(t *testing.T) {
	b := newLiveDataBench(t)
	require.NoError(t, os.MkdirAll(filepath.Join(b.repo, "scenarios", "secrets-manager"), 0o755))
	folder := b.register(t, "secrets-manager", "data", t.TempDir())
	b.answers(t, "vrooli_secrets_manager", "keycloak")
	b.agree(t)
	b.answers(t, "vrooli_secrets_manager", "keycloak")
	database := b.parts(t, "secrets-manager")["postgres"]

	backups := safety.NewService(safety.Deps{
		Destinations: haveSafety{}, Targets: safetyTargets{svc: b.targets, postgres: b.server},
		Plans: safetyPlans{svc: b.plans}, Runs: startsRuns{},
	})
	for range 2 { // The second one takes the plan of the first.
		backup, err := backups.BackupScenarioNow(t.Context(), "secrets-manager", 1)
		require.NoError(t, err)
		plan, err := b.plans.Get(t.Context(), backup.Run.PlanID)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{folder.ID, database.ID}, plan.TargetIDs)
	}
}

func TestADatabaseMadeAfterTheServerWasKeptOutStaysOut(t *testing.T) {
	b := newLiveDataBench(t)
	b.answers(t, "keycloak")
	b.agree(t)
	b.answers(t, "keycloak")
	b.server.Excluded = func(_ context.Context, owner, name string) (bool, error) {
		return owner == livedata.PostgresOwner && name == livedata.PostgresAll, nil
	}
	b.answers(t, "keycloak", "made-today")
	require.Len(t, b.parts(t, "postgres"), 1)
	require.Contains(t, b.unsaved(t), "1 Postgres database is not backed up: somebody took them out of the backups (made-today)")
}
